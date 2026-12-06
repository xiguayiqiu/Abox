package main

import (
	"archive/zip"
	"bytes"
	"embed"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// InstallLog 安装过程事件负载（前端实时日志弹窗消费）。
type InstallLog struct {
	Session string `json:"session"` // quick / module
	Line    string `json:"line"`
	Kind    string `json:"kind"` // info / cmd / out / ok / fail
	TS      string `json:"ts"`
}

//go:embed all:embed
var embeddedFiles embed.FS

// InstallService 把内置的 abox 二进制 / Magisk 模块装到设备。
type InstallService struct {
	r   *runner
	app *application.App
}

func (i *InstallService) logf(session, kind, line string) {
	if i.app != nil {
		i.app.Event.Emit("install:log", InstallLog{
			Session: session, Line: line, Kind: kind,
			TS: time.Now().Format("15:04:05"),
		})
	}
}

// InstallStatus 安装页所需的环境状态。
type InstallStatus struct {
	SuOK                bool     `json:"suOk"`
	ModulePaths         []string `json:"modulePaths"` // 找到的模块目录
	ModuleDisabled      bool     `json:"moduleDisabled"`
	ModuleVersion       string   `json:"moduleVersion"`
	Managers            []string `json:"managers"`            // magisk / apatch / kernelsu
	TmpInstalled        bool     `json:"tmpInstalled"`        // 旧位置（重启会被清）
	PersistentInstalled bool     `json:"persistentInstalled"` // /data/adb/abox/bin/abox
	SystemInstalled     bool     `json:"systemInstalled"`
	SystemVersion       string   `json:"systemVersion"`
	EmbeddedVersion     string   `json:"embeddedVersion"` // 内置模块 zip 的 version
	HasEmbedded         bool     `json:"hasEmbedded"`
	SuResolved          string   `json:"suResolved"` // 实际生效的 su 路径（空 = 不可用）
	SuProbeLog          string   `json:"suProbeLog"` // 探测失败记录，便于排障
	Error               string   `json:"error"`      // 检查失败原因（有数据也可能不完整）
}

func embeddedBinary() []byte {
	b, err := embeddedFiles.ReadFile("embed/abox")
	if err != nil {
		return nil
	}
	return b
}

func embeddedModuleZip() []byte {
	b, err := embeddedFiles.ReadFile("embed/abox-module.zip")
	if err != nil {
		return nil
	}
	return b
}

// e2fsTools 是随 App 自带的 e2fsprogs 二进制（embed/e2fs/ 下）。
var e2fsTools = []string{"mke2fs", "e2fsck", "resize2fs", "tune2fs", "debugfs", "dumpe2fs"}

// embeddedE2fs 返回内置 e2fsprogs 的 name->bytes；缺失返回空。
func embeddedE2fs() map[string][]byte {
	out := map[string][]byte{}
	entries, err := embed.FS.ReadDir(embeddedFiles, "embed/e2fs")
	if err != nil {
		return out
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if b, err := embeddedFiles.ReadFile("embed/e2fs/" + e.Name()); err == nil {
			out[e.Name()] = b
		}
	}
	return out
}

func embeddedE2fsVersion() string {
	if b, err := embeddedFiles.ReadFile("embed/e2fs/VERSION"); err == nil {
		return strings.TrimSpace(string(b))
	}
	return ""
}

// E2fsStatus 检查设备上 e2fsprogs 是否就位（供安装卡片与 doctor 用）。
func (i *InstallService) E2fsStatus() Result {
	script := `
v=""
if [ -x ` + e2fsBinDir + `/mke2fs ]; then
  v=$(` + e2fsBinDir + `/mke2fs -V 2>&1 | head -1)
fi
for t in mke2fs e2fsck resize2fs debugfs dumpe2fs tune2fs; do
  p=$(command -v "$t" 2>/dev/null)
  [ -n "$p" ] && echo "HAVE $t $p"
done
echo "VER $v"
`
	stdout, _, _, err := i.r.runShell(script, 20*time.Second)
	res := map[string]any{
		"embeddedVersion": embeddedE2fsVersion(),
		"hasEmbedded":     len(embeddedE2fs()) >= 4,
		"installed":       false,
		"found":           []string{},
		"dir":             e2fsBinDir,
	}
	if err != nil {
		return Result{OK: false, Error: "检查失败: " + err.Error(), Data: res}
	}
	var found []string
	for _, line := range strings.Split(stdout, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "HAVE ") {
			fields := strings.Fields(line)
			if len(fields) >= 3 {
				found = append(found, fields[1])
				if strings.Contains(fields[2], e2fsBinDir) {
					res["installed"] = true
				}
			}
		} else if strings.HasPrefix(line, "VER ") {
			res["version"] = strings.TrimSpace(strings.TrimPrefix(line, "VER "))
		}
	}
	res["found"] = found
	return okResult(res)
}

// InstallE2fs 把内置 e2fsprogs 逐个通过 su stdin 写入自带目录（见 e2fsBinDir）。
func (i *InstallService) InstallE2fs() Result {
	const session = "e2fs"
	tools := embeddedE2fs()
	if len(tools) < 4 {
		i.logf(session, "fail", "App 内未打包 e2fsprogs")
		return errResult("App 内未打包 e2fsprogs：请在仓库根目录执行 make e2fsprogs 后重新 make app")
	}
	i.logf(session, "info", "开始安装 e2fsprogs（内置 v"+embeddedE2fsVersion()+"）到 "+e2fsBinDir)
	if _, _, code, err := i.r.runShell("mkdir -p "+e2fsBinDir, 15*time.Second); err != nil || code != 0 {
		i.logf(session, "fail", "创建目录失败")
		return errResult("创建 " + e2fsBinDir + " 失败" + i.r.suErrHint(i.r.settings.load()))
	}
	var ok int
	for _, name := range e2fsTools {
		data, has := tools[name]
		if !has {
			i.logf(session, "info", "跳过 "+name+"（未打包）")
			continue
		}
		i.logf(session, "cmd", "su -c 'cat > "+e2fsBinDir+"/"+name+" ('"+fmt.Sprint(len(data))+" 字节)')")
		_, stderr, code, err := i.r.runShellWithInput("cat > "+e2fsBinDir+"/"+name, data, 30*time.Second)
		if err != nil || code != 0 {
			i.logf(session, "fail", name+" 写入失败: "+strings.TrimSpace(fmt.Sprint(err)+" "+stderr))
			continue
		}
		ok++
		i.logf(session, "ok", name+" 已写入")
	}
	if conf, has := tools["mke2fs.conf"]; has {
		i.r.runShellWithInput("cat > "+e2fsBinDir+"/mke2fs.conf", conf, 15*time.Second)
		i.logf(session, "ok", "mke2fs.conf 已写入")
	}
	if _, _, code, err := i.r.runShell("chmod 755 "+e2fsBinDir+"/* 2>/dev/null; chmod 644 "+e2fsBinDir+"/mke2fs.conf 2>/dev/null; true", 15*time.Second); err != nil || code != 0 {
		i.logf(session, "info", "chmod 提示失败（可忽略，逐个已 755）")
	}
	if ok < 4 {
		i.logf(session, "fail", "只写入 "+fmt.Sprint(ok)+" 个工具")
		return errResult("e2fsprogs 安装不完整（仅 " + fmt.Sprint(ok) + " 个）")
	}
	i.logf(session, "ok", "e2fsprogs 已安装 "+fmt.Sprint(ok)+" 个工具到 "+e2fsBinDir)
	return Result{OK: true, Message: "e2fsprogs 已安装到 " + e2fsBinDir + "（" + fmt.Sprint(ok) + " 个工具）"}
}

// UninstallE2fs 移除 App 自带安装到 e2fsBinDir 的 e2fsprogs 工具与配置。
// 只删我们自己放进去的已知文件，目录空了再 rmdir；不动别处（如系统/发行版里的 e2fsprogs）。
func (i *InstallService) UninstallE2fs() Result {
	const session = "e2fs"
	i.logf(session, "info", "开始卸载 e2fsprogs（"+e2fsBinDir+"）")
	names := append(append([]string{}, e2fsTools...), "mke2fs.conf")
	quoted := ""
	for _, n := range names {
		quoted += " " + shellQuote(e2fsBinDir+"/"+n)
	}
	script := "rm -f" + quoted + "; rmdir " + shellQuote(e2fsBinDir) + " 2>/dev/null; true"
	i.logf(session, "cmd", "su -c 'rm -f <tools>; rmdir "+e2fsBinDir+"'")
	stdout, stderr, code, err := i.r.runShell(script, 30*time.Second)
	_ = stdout
	if err != nil {
		i.logf(session, "fail", "执行失败: "+err.Error()+i.r.suErrHint(i.r.settings.load()))
		return errResult("卸载失败: " + err.Error() + i.r.suErrHint(i.r.settings.load()))
	}
	if code != 0 {
		i.logf(session, "fail", "卸载失败（退出码 "+fmt.Sprint(code)+"）: "+firstLine(stderr))
		return failResult("卸载失败: "+firstLine(stderr), code)
	}
	// 复核：确认自带目录里的工具已不在
	res := i.E2fsStatus()
	if st, ok := res.Data.(map[string]any); ok {
		if inst, has := st["installed"]; has && inst == true {
			i.logf(session, "fail", "复核仍显示已安装，可能路径异常")
			return Result{OK: false, Error: "卸载后仍检测到自带工具", Data: res.Data}
		}
	}
	i.logf(session, "ok", "e2fsprogs 已卸载")
	return Result{OK: true, Message: "e2fsprogs 已从 " + e2fsBinDir + " 卸载"}
}

// embeddedModuleVersion 从内置 zip 的 module.prop 里读 version=。
func embeddedModuleVersion() string {
	b := embeddedModuleZip()
	if b == nil {
		return ""
	}
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return ""
	}
	for _, f := range zr.File {
		if f.Name != "module.prop" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return ""
		}
		defer rc.Close()
		data, _ := io.ReadAll(rc)
		for _, line := range strings.Split(string(data), "\n") {
			if v := strings.TrimPrefix(line, "version="); v != line {
				return strings.TrimSpace(v)
			}
		}
	}
	return ""
}

// Status 检查 root、模块安装情况与二进制位置。
func (i *InstallService) Status() Result {
	script := `
for p in /data/adb/modules/abox /data/adb/ap/modules/abox /data/adb/ksu/modules/abox /data/adb/apatch/modules/abox; do
  [ -d "$p" ] || continue
  echo "MODDIR $p"
  [ -f "$p/remove" ] && echo "MODREMOVE"
  [ -f "$p/disabled" ] && echo "MODDISABLED"
  [ -f "$p/module.prop" ] && grep '^version=' "$p/module.prop" | head -1
done
command -v magisk >/dev/null 2>&1 && echo MGR magisk
command -v apd >/dev/null 2>&1 && echo MGR apatch
command -v ksud >/dev/null 2>&1 && echo MGR kernelsu
[ -x /data/adb/abox/bin/abox ] && echo ADB_OK
[ -x /data/local/tmp/abox ] && echo TMP_OK
[ -x /system/bin/abox ] && echo SYS_OK && /system/bin/abox version 2>/dev/null
echo "UID $(id -u)"
`
	status := InstallStatus{EmbeddedVersion: embeddedModuleVersion(), HasEmbedded: embeddedBinary() != nil && embeddedModuleZip() != nil}
	st := i.r.settings.load()
	status.SuResolved, status.SuProbeLog = i.r.su(st)
	stdout, stderr, code, err := i.r.runShell(script, 30*time.Second)
	if err != nil {
		status.Error = "无法执行 su：" + err.Error()
		return partialResult(status, "无法执行 su："+err.Error()+i.r.suErrHint(st)+"（请在 Root 管理器中授权，或在设置里指定 su 路径）")
	}
	if code != 0 && !strings.Contains(stdout, "UID") {
		status.Error = "root 检查失败"
		return partialResult(status, "root 检查失败："+firstLine(stderr))
	}
	for _, line := range strings.Split(stdout, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "MODDIR "):
			status.ModulePaths = append(status.ModulePaths, strings.TrimPrefix(line, "MODDIR "))
		case line == "MODREMOVE" || line == "MODDISABLED":
			status.ModuleDisabled = true
		case strings.HasPrefix(line, "version="):
			status.ModuleVersion = strings.TrimSpace(strings.TrimPrefix(line, "version="))
		case strings.HasPrefix(line, "MGR "):
			status.Managers = append(status.Managers, strings.TrimPrefix(line, "MGR "))
		case line == "TMP_OK":
			status.TmpInstalled = true
		case line == "ADB_OK":
			status.PersistentInstalled = true
		case line == "SYS_OK":
			status.SystemInstalled = true
		case strings.HasPrefix(line, "UID "):
			status.SuOK = strings.TrimPrefix(line, "UID ") == "0"
		}
	}
	if status.SystemInstalled || status.PersistentInstalled || status.TmpInstalled {
		if res := i.r.runJSON(15*time.Second, "version"); res.OK {
			status.SystemVersion = firstLine(res.Message)
		}
	}
	if !status.SuOK {
		return Result{OK: false, Error: "未获得 root 授权（id -u != 0）。请在 Magisk/APatch/KernelSU 弹窗中允许", Data: status}
	}
	return okResult(status)
}

// installerSpec 一种 root 管理器的模块安装方式：候选二进制（PATH 名 + 绝对路径）
// 与安装参数模板。APatch/KernelSU 的 apd/ksud 通常不在应用进程 PATH 里，
// 必须带绝对路径兜底。
type installerSpec struct {
	name    string
	binArgs string // 参数模板，%s 填 zip 路径
	cands   []string
}

var moduleInstallers = []installerSpec{
	{"magisk", "--install-module %s", []string{"magisk", "/sbin/magisk", "/data/adb/magisk/magisk", "/debug_ramdisk/magisk"}},
	{"apd", "module install %s", []string{"apd", "/data/adb/ap/bin/apd", "/data/adb/apd"}},
	{"ksud", "module install %s", []string{"ksud", "/data/adb/ksu/bin/ksud"}},
}

// findInstaller 返回该管理器可用的二进制路径（root 视角），找不到返回空。
func (i *InstallService) findInstaller(spec installerSpec) string {
	quoted := ""
	for _, c := range spec.cands {
		quoted += shellQuote(c) + " "
	}
	script := fmt.Sprintf(`for b in %s; do
  if command -v "$b" >/dev/null 2>&1; then echo "$b"; exit 0; fi
  case "$b" in /*) [ -x "$b" ] && { echo "$b"; exit 0; } ;; esac
done
exit 1`, quoted)
	stdout, _, code, err := i.r.runShell(script, 15*time.Second)
	if err != nil || code != 0 {
		return ""
	}
	return firstLine(stdout)
}

// QuickInstall 把内置二进制装到持久目录 /data/adb/abox/bin/abox（免重启，立即可用），
// 并在 root shell 的 PATH 里补一个软链接，让 `su -c abox` 直接能敲。
//
// 为什么不再写 /data/local/tmp/abox：Android 11+ 会在开机（以及文件闲置一段时间后）
// 清理那里，用户看到的现象是「重启之后 abox 就没了」。/data/adb 由
// Magisk/APatch/KernelSU 共用，重启保留；PATH 链接是 tmpfs 里的，
// 重启后由模块的 service.sh 补回来。
func (i *InstallService) QuickInstall() Result {
	const session = "quick"
	dst := persistentBinDir + "/abox"
	i.logf(session, "info", "开始快速安装 abox（"+embeddedModuleVersionOrBin()+"）到 "+dst)
	bin := embeddedBinary()
	if bin == nil {
		i.logf(session, "fail", "App 内未打包 abox 二进制")
		return errResult("App 内未打包 abox 二进制：请在仓库根目录执行 make app（会自动嵌入最新产物）")
	}
	st := i.r.settings.load()
	mkdir := "mkdir -p " + persistentBinDir + " && chmod 755 " + persistentBinDir
	i.logf(session, "cmd", "su -c '"+mkdir+"'")
	if _, stderr, code, err := i.r.runShell(mkdir, 15*time.Second); err != nil || code != 0 {
		i.logf(session, "fail", "创建 "+persistentBinDir+" 失败: "+firstLine(stderr))
		return errResult("创建 " + persistentBinDir + " 失败" + i.r.suErrHint(st))
	}
	i.logf(session, "info", fmt.Sprintf("内置二进制 %d 字节，通过 su stdin 写入", len(bin)))
	writeCmd := "cat > " + dst + " && chmod 755 " + dst
	i.logf(session, "cmd", "su -c '"+writeCmd+"'")
	_, stderr, code, err := i.r.runShellWithInput(writeCmd, bin, 60*time.Second)
	if err != nil {
		i.logf(session, "fail", "执行失败: "+err.Error()+i.r.suErrHint(st))
		return errResult("执行失败: " + err.Error() + i.r.suErrHint(st))
	}
	if code != 0 {
		i.logf(session, "fail", "写入失败（退出码 "+fmt.Sprint(code)+"）: "+firstLine(stderr))
		return failResult("写入失败: "+firstLine(stderr), code)
	}
	i.logf(session, "ok", "已写入 "+dst+"，校验版本")
	vOut, vErrOut, vCode, verr := i.r.runShell(dst+" version", 15*time.Second)
	if verr != nil || vCode != 0 {
		i.logf(session, "fail", "版本校验失败: "+firstLine(vOut)+firstLine(vErrOut))
		return failResult("二进制已写入但执行失败（"+dst+"）：可能是 SELinux 上下文，建议改装 Magisk 模块", vCode)
	}
	for _, line := range strings.Split(strings.TrimSpace(vOut), "\n") {
		if strings.TrimSpace(line) != "" {
			i.logf(session, "out", line)
		}
	}
	// 旧位置只可能是当年快速安装留下的二进制；删掉它，避免 abox 有两个版本互相冒充。
	// 只删文件：/data/local/tmp/abox 现在也可能是用户自己的目录，rm -f 不会碰目录。
	i.r.runShell("if [ -f "+legacyTmpBin+" ]; then rm -f "+legacyTmpBin+"; echo OLD_CLEANED; fi", 15*time.Second)
	msg := "已安装到 " + dst + "，版本 " + firstLine(vOut)
	if where := i.linkIntoPath(dst, st); where != "" {
		i.logf(session, "ok", "已链接到 "+where+"/abox，su 里可直接执行 abox")
		msg += "；" + where + " 已加入链接（su -c abox 可用）"
	} else {
		i.logf(session, "info", "PATH 里没找到可写目录，暂时只能用绝对路径；安装 Magisk 模块会由 magic mount 提供 /system/bin/abox")
		msg += "；调用请用绝对路径 " + dst + "（或安装 Magisk 模块进 /system/bin）"
	}
	i.logf(session, "ok", msg)
	return Result{OK: true, Message: msg}
}

// linkIntoPath 把二进制软链接进 root shell 的 PATH 目录。
// 模块装好的设备已经有 /system/bin/abox（magic mount），这时不用再折腾 tmpfs。
func (i *InstallService) linkIntoPath(dst string, st Settings) string {
	script := "if [ -x /system/bin/abox ]; then echo SYS; else\n"
	script += "for d in " + strings.Join(pathLinkDirs, " ") + "; do\n"
	script += "  if [ -d \"$d\" ] && ln -sf " + shellQuote(dst) + " \"$d/abox\" 2>/dev/null; then echo \"LINKED $d\"; break; fi\n"
	script += "done\nfi"
	stdout, _, _, err := i.r.runShell(script, 15*time.Second)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(stdout, "\n") {
		if dir, ok := strings.CutPrefix(strings.TrimSpace(line), "LINKED "); ok {
			return dir
		}
	}
	return ""
}

// InstallModule 把内置 Magisk 模块 zip 安装到 root 管理器（装完需重启）。
// 全程通过 install:log 事件输出步骤与输出；找不到可用的安装命令则把 zip
// 放到内部存储并给出手动安装路径。
func (i *InstallService) InstallModule() Result {
	const session = "module"
	st := i.r.settings.load()
	su, _ := i.r.su(st)
	i.logf(session, "info", "开始安装 Magisk 模块（内置 v"+embeddedModuleVersion()+"）；su = "+orNone(su))
	zipBytes := embeddedModuleZip()
	if zipBytes == nil {
		i.logf(session, "fail", "App 内未打包模块 zip")
		return errResult("App 内未打包模块 zip：请在仓库根目录执行 make app")
	}
	i.logf(session, "info", fmt.Sprintf("模块 zip %d 字节，通过 su stdin 写入", len(zipBytes)))

	dst := "/data/local/tmp/abox-module.zip"
	writeCmd := "cat > " + dst + " && chmod 644 " + dst
	i.logf(session, "cmd", "su -c '"+writeCmd+"'")
	_, wErrOut, wCode, werr := i.r.runShellWithInput(writeCmd, zipBytes, 60*time.Second)
	if werr != nil || wCode != 0 {
		msg := "把 zip 写入 /data/local/tmp 失败: " + strings.TrimSpace(fmt.Sprint(werr)+" "+wErrOut)
		i.logf(session, "fail", msg)
		return errResult(msg)
	}
	i.logf(session, "ok", "zip 已就位 "+dst)

	var tried []string
	for _, spec := range moduleInstallers {
		bin := i.findInstaller(spec)
		if bin == "" {
			i.logf(session, "info", "未找到 "+spec.name+"（跳过）")
			continue
		}
		cmdline := bin + " " + fmt.Sprintf(spec.binArgs, dst)
		i.logf(session, "cmd", "su -c "+shellQuote(cmdline))
		stdout, stderr, code, rerr := i.r.runShell(cmdline, 180*time.Second)
		out := strings.TrimSpace(stdout + "\n" + stderr)
		for _, line := range strings.Split(out, "\n") {
			if strings.TrimSpace(line) != "" {
				i.logf(session, "out", spec.name+": "+line)
			}
		}
		if rerr == nil && code == 0 {
			i.logf(session, "ok", "模块已安装（"+spec.name+"），重启后 /system/bin/abox 生效")
			return Result{OK: true, Message: "模块已安装（" + spec.name + "），重启后 /system/bin/abox 生效。" + firstLine(out)}
		}
		tried = append(tried, spec.name+" 退出码 "+fmt.Sprint(code))
		i.logf(session, "fail", spec.name+" 安装失败（退出码 "+fmt.Sprint(code)+"），尝试下一个")
	}
	// 全部失败：放到内部存储供管理器 App 手动安装（zip 已在 /data/local/tmp，直接 cp）
	manual := "/data/media/0/Download/abox-module.zip"
	i.logf(session, "cmd", "su -c 'mkdir -p /data/media/0/Download && cp "+dst+" "+manual+"'")
	_, _, mcode, merr := i.r.runShell("mkdir -p /data/media/0/Download && cp "+dst+" "+manual, 30*time.Second)
	hint := "自动安装失败：" + strings.Join(tried, "; ")
	if merr == nil && mcode == 0 {
		hint += "。已把 zip 放到内部存储 Download/abox-module.zip，请在 Magisk/APatch/KernelSU App 里「从本地安装」"
	} else {
		hint += "。zip 已在 /data/local/tmp/abox-module.zip，可用文件管理器或 `adb pull` 取出后手动安装"
	}
	i.logf(session, "fail", hint)
	return Result{OK: false, Error: hint}
}

func orNone(s string) string {
	if s == "" {
		return "不可用"
	}
	return s
}

func embeddedModuleVersionOrBin() string {
	if v := embeddedModuleVersion(); v != "" {
		return "模块 v" + v
	}
	return "二进制未打包"
}

// UninstallModule 移除已安装的 abox 模块（下次重启生效）。
func (i *InstallService) UninstallModule() Result {
	script := `
removed=0
for p in /data/adb/modules/abox /data/adb/ap/modules/abox /data/adb/ksu/modules/abox /data/adb/apatch/modules/abox; do
  if [ -d "$p" ]; then rm -rf "$p"; echo "REMOVED $p"; removed=1; fi
done
[ "$removed" = 0 ] && echo NOTHING
`
	stdout, _, code, err := i.r.runShell(script, 30*time.Second)
	if err != nil {
		return errResult("卸载失败: " + err.Error() + i.r.suErrHint(i.r.settings.load()))
	}
	if code != 0 {
		return errResult("卸载失败: " + firstLine(stdout))
	}
	if strings.Contains(stdout, "NOTHING") {
		return errResult("没有找到已安装的 abox 模块")
	}
	return Result{OK: true, Message: "已移除模块目录，重启后生效"}
}

func (i *InstallService) ServiceName() string { return "InstallService" }
