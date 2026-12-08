package main

import (
	"embed"
	"fmt"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// InstallLog 安装过程事件负载（前端实时日志弹窗消费）。
type InstallLog struct {
	Session string `json:"session"` // install / cleanup / reboot
	Line    string `json:"line"`
	Kind    string `json:"kind"` // info / cmd / out / ok / fail
	TS      string `json:"ts"`
}

//go:embed all:embed
var embeddedFiles embed.FS

// InstallService 把内置的 abox 二进制装到设备唯一落点 /data/local/abox/bin/abox。
//
// 不再走 root 管理器的模块安装：落点在 /data 上（重启保留），PATH 靠把同名软链接
// 进管理器的持久 bin 目录，装完当场就能用，不需要重启。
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
	SuOK      bool `json:"suOk"`
	Installed bool `json:"installed"` // 唯一落点上的二进制可执行
	// 旧版是 Magisk 模块：模块目录只读探测，装过就该清一次；装完新落点后仍在会让
	// 管理器列表里多出一个空转模块，两个版本互相冒充「已装」。
	LegacyModulePresent bool `json:"legacyModulePresent"`
	// /system/bin/abox 是旧模块 bind mount 上来的副本：状态页只报告，摘掉它归清理流程做。
	SystemBinPresent bool     `json:"systemBinPresent"`
	LinkDirs         []string `json:"linkDirs"`      // PATH 里已指向唯一落点的目录
	StaleLinkDirs    []string `json:"staleLinkDirs"` // PATH 里指向历史落点的链接
	Managers         []string `json:"managers"`      // magisk / apatch / kernelsu（仅作环境信息）
	AboxVersion      string   `json:"aboxVersion"`
	HasEmbedded      bool     `json:"hasEmbedded"` // App 里打包了 abox 二进制
	SuResolved       string   `json:"suResolved"`  // 实际生效的 su 路径（空 = 不可用）
	SuProbeLog       string   `json:"suProbeLog"`  // 探测失败记录，便于排障
	Error            string   `json:"error"`       // 检查失败原因（有数据也可能不完整）
}

func embeddedBinary() []byte {
	b, err := embeddedFiles.ReadFile("embed/abox")
	if err != nil {
		return nil
	}
	return b
}

// Status 检查 root、唯一落点上的二进制、PATH 软链接与旧模块残留。
func (i *InstallService) Status() Result {
	script := `
[ -x ` + shellQuote(aboxBin) + ` ] && echo BIN
for d in ` + strings.Join(pathLinkDirs, " ") + `; do
  [ -L "$d/abox" ] || continue
  t=$(readlink "$d/abox" 2>/dev/null)
  [ "$t" = ` + shellQuote(aboxBin) + ` ] && { echo "LINK $d"; continue; }
`
	// 指向历史落点的链接：装完新落点就该改掉，界面单独提示一行。
	for _, legacy := range legacyAboxPaths {
		script += "  [ \"$t\" = " + shellQuote(legacy) + " ] && { echo \"STALE $d\"; continue; }\n"
	}
	script += "done\n"
	script += "[ -d " + shellQuote(legacyModuleDir) + " ] && echo LEGACY_MOD\n"
	script += "[ -e " + shellQuote(legacySystemBin) + " ] && echo SYSBIN\n"
	script += `
command -v magisk >/dev/null 2>&1 && echo MGR magisk
command -v apd >/dev/null 2>&1 && echo MGR apatch
command -v ksud >/dev/null 2>&1 && echo MGR kernelsu
echo "UID $(id -u)"
`
	status := InstallStatus{HasEmbedded: embeddedBinary() != nil}
	st := i.r.settings.load()
	status.SuResolved, status.SuProbeLog = i.r.su(st)
	stdout, stderr, code, err := i.r.runShell(script, 30*time.Second)
	if err != nil {
		status.Error = i.r.T("install.su_exec_failed", err)
		return partialResult(status, i.r.T("install.su_exec_failed_detail", err, i.r.suErrHint(st)))
	}
	if code != 0 && !strings.Contains(stdout, "UID") {
		status.Error = i.r.T("install.root_check_failed")
		return partialResult(status, i.r.T("install.root_check_failed_detail", firstLine(stderr)))
	}
	for _, line := range strings.Split(stdout, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "BIN":
			status.Installed = true
		case strings.HasPrefix(line, "LINK "):
			status.LinkDirs = append(status.LinkDirs, strings.TrimSpace(strings.TrimPrefix(line, "LINK ")))
		case strings.HasPrefix(line, "STALE "):
			status.StaleLinkDirs = append(status.StaleLinkDirs, strings.TrimSpace(strings.TrimPrefix(line, "STALE ")))
		case line == "LEGACY_MOD":
			status.LegacyModulePresent = true
		case line == "SYSBIN":
			status.SystemBinPresent = true
		case strings.HasPrefix(line, "MGR "):
			status.Managers = append(status.Managers, strings.TrimPrefix(line, "MGR "))
		case strings.HasPrefix(line, "UID "):
			status.SuOK = strings.TrimPrefix(line, "UID ") == "0"
		}
	}
	if i.r.detect() != "" {
		if res := i.r.runJSON(15*time.Second, "version"); res.OK {
			status.AboxVersion = parseVersion(firstLine(res.Message))
		}
	}
	if !status.SuOK {
		return Result{OK: false, Error: i.r.T("install.no_root_grant"), Data: status}
	}
	return okResult(status)
}

// linkIntoPath 把唯一落点软链接进 root shell 的 PATH 目录（只写 /data 上的持久目录）。
// 别的程序建的、指向别处的同名链接不抢；指向 abox 历史落点的则改成新落点。
func (i *InstallService) linkIntoPath(st Settings) []string {
	script := "for d in " + strings.Join(pathLinkDirs, " ") + "; do\n"
	script += "  [ -d \"$d\" ] || continue\n"
	script += "  if [ -L \"$d/abox\" ]; then\n"
	script += "    t=$(readlink \"$d/abox\" 2>/dev/null)\n"
	script += "    case \"$t\" in\n"
	script += "      " + shellQuote(aboxBin) + ") ;;\n"
	for _, legacy := range legacyAboxPaths {
		script += "      " + shellQuote(legacy) + ") ;;\n"
	}
	script += "      *) echo \"SKIP $d\"; continue ;;\n"
	script += "    esac\n"
	script += "  fi\n"
	script += "  ln -sf " + shellQuote(aboxBin) + " \"$d/abox\" 2>/dev/null && echo \"LINKED $d\"\n"
	script += "done"
	stdout, _, _, err := i.r.runShell(script, 15*time.Second)
	if err != nil {
		return nil
	}
	var linked []string
	for _, line := range strings.Split(stdout, "\n") {
		if dir, ok := strings.CutPrefix(strings.TrimSpace(line), "LINKED "); ok {
			linked = append(linked, dir)
		}
	}
	return linked
}

// Install 把内置 abox 二进制装到唯一落点，随后补 PATH 软链接并清一次旧模块残留。
//
// 装完不需要重启：落点和链接目录都在 /data 上。
func (i *InstallService) Install() Result {
	const session = "install"
	st := i.r.settings.load()
	su, _ := i.r.su(st)
	suText := su
	if suText == "" {
		suText = i.r.T("install.su_unavailable")
	}
	i.logf(session, "info", i.r.T("install.start", aboxBin, suText))
	bin := embeddedBinary()
	if bin == nil {
		i.logf(session, "fail", i.r.T("install.no_embedded_binary"))
		return errResult(i.r.T("install.no_embedded_binary_hint"))
	}
	i.logf(session, "info", i.r.T("install.embedded_binary_bytes", len(bin)))

	// 先落到 root 读得到的暂存文件，再 rename 进落点：落点上的二进制可能正被
	// abox 常驻进程执行，cp 原地覆盖会让它的 /proc/self/exe 变成「...(deleted)」，
	// 换出来的 daemon 起不来（见 internal/daemon/holder.go 的 selfPath）。
	writeCmd := "cat > " + shellQuote(stageBin) + " && chmod 644 " + shellQuote(stageBin)
	i.logf(session, "cmd", "su -c '"+writeCmd+"'")
	_, stderr, code, err := i.r.runShellWithInput(writeCmd, bin, 120*time.Second)
	if err != nil {
		i.logf(session, "fail", i.r.T("install.run_failed", err, i.r.suErrHint(st)))
		return errResult(i.r.T("install.run_failed", err, i.r.suErrHint(st)))
	}
	if code != 0 {
		i.logf(session, "fail", i.r.T("install.stage_write_failed", code, firstLine(stderr)))
		return failResult(i.r.T("common.write_failed", firstLine(stderr)), code)
	}
	i.logf(session, "ok", i.r.T("install.staged", stageBin))

	if _, eOut, eCode, eErr := i.r.runShell("mkdir -p "+shellQuote(aboxBinDir), 15*time.Second); eErr != nil || eCode != 0 {
		i.logf(session, "fail", i.r.T("install.mkdir_failed_detail", aboxBinDir, firstLine(eOut)))
		return failResult(i.r.T("install.mkdir_failed_detail", aboxBinDir, firstLine(eOut)), eCode)
	}
	moveCmd := "mv -f " + shellQuote(stageBin) + " " + shellQuote(aboxBin) + " && chmod 755 " + shellQuote(aboxBin)
	i.logf(session, "cmd", "su -c '"+moveCmd+"'")
	if _, mErrOut, mCode, mErr := i.r.runShell(moveCmd, 30*time.Second); mErr != nil || mCode != 0 {
		i.r.runShell("rm -f "+shellQuote(stageBin), 10*time.Second)
		msg := i.r.T("install.move_failed", aboxBin, strings.TrimSpace(fmt.Sprint(mErr)+" "+mErrOut))
		i.logf(session, "fail", msg)
		return errResult(msg)
	}

	i.logf(session, "ok", i.r.T("install.written_verify", aboxBin))
	vOut, vErrOut, vCode, verr := i.r.runShell(shellQuote(aboxBin)+" version", 15*time.Second)
	if verr != nil || vCode != 0 {
		i.logf(session, "fail", i.r.T("install.version_check_failed_detail", firstLine(vOut), firstLine(vErrOut)))
		return failResult(i.r.T("install.written_but_exec_failed", aboxBin), vCode)
	}
	for _, line := range strings.Split(strings.TrimSpace(vOut), "\n") {
		if strings.TrimSpace(line) != "" {
			i.logf(session, "out", line)
		}
	}

	// 历史落点只可能是老版本留下的第二份；删掉，避免两个版本互相冒充「已装」。
	// /data/local/tmp/abox 只删文件：它现在也可能是用户自己的目录。
	i.r.runShell("rm -f "+shellQuote(legacyPersistBin)+"; if [ -f "+shellQuote(legacyTmpBin)+" ]; then rm -f "+shellQuote(legacyTmpBin)+"; fi", 15*time.Second)

	msg := i.r.T("install.installed", aboxBin, parseVersion(firstLine(vOut)))
	if linked := i.linkIntoPath(st); len(linked) > 0 {
		i.logf(session, "ok", i.r.T("install.linked_to_path", strings.Join(linked, ", ")))
		msg += i.r.T("install.linked_suffix", strings.Join(linked, ", "))
	} else {
		i.logf(session, "info", i.r.T("install.no_path_dir_log"))
		msg += i.r.T("install.abs_path_suffix", aboxBin)
	}
	if legacy := i.cleanupLegacyModule(session); legacy.Message != "" {
		msg += legacy.Message
	}
	i.installBootScript(session)
	i.logf(session, "ok", msg)
	return Result{OK: true, Message: msg}
}

// installBootScript 把开机补 PATH 链接的脚本写到 /data/adb/service.d/abox-path.sh。
//
// 没有模块就没有开机脚本，只靠 App 启动时补一次不够：链接可能被清过，或者用户压根没开 App
// 就从终端 App 进了 root shell，照样敲不到 abox。装不上不算安装失败——这次链接已经补好了，
// 只是重启后可能要再补，所以只记一条 info。
func (i *InstallService) installBootScript(session string) bool {
	script := "#!/system/bin/sh\n"
	script += "BIN=" + shellQuote(aboxBin) + "\n"
	script += "[ -x \"$BIN\" ] || exit 0\n"
	script += "for d in " + strings.Join(pathLinkDirs, " ") + "; do\n"
	script += "  [ -d \"$d\" ] || continue\n"
	script += "  if [ -L \"$d/abox\" ] && [ \"$(readlink \"$d/abox\")\" = \"$BIN\" ]; then continue; fi\n"
	script += "  ln -sf \"$BIN\" \"$d/abox\" 2>/dev/null\n"
	script += "done\nexit 0\n"

	write := "mkdir -p " + shellQuote(serviceDDir) + " && cat > " + shellQuote(bootScript) +
		" && chmod 755 " + shellQuote(bootScript)
	i.logf(session, "cmd", "su -c '"+write+"'")
	_, stderr, code, err := i.r.runShellWithInput(write, []byte(script), 20*time.Second)
	if err != nil || code != 0 {
		i.logf(session, "info", i.r.T("install.boot_script_failed", firstLine(stderr)))
		return false
	}
	i.logf(session, "ok", i.r.T("install.boot_script_ok", bootScript))
	return true
}

// legacyViewScript 处理旧模块在 /system/bin 留下的那一份。
//
// APatch 11289 实测：那份不是「投影」，是被**逐个 bind mount** 上来的（/proc/mounts 里
// 一条 dm-45 → /system/bin/abox），所以直接 rm 会报 Device or resource busy；umount 之后
// 露出 tmpfs 里的 0 字节占位文件，再 rm 才真的没有。留着它就一直挡在新落点前面——
// /system/bin 在 root shell 的 PATH 里排在 /data/adb/ap/bin 之前，用户敲到的永远是旧副本。
// 模块目录还在就说明是本次开机挂上的，不由我们拆，只报告。
func legacyViewScript() string {
	return "if [ -e " + shellQuote(legacySystemBin) + " ]; then\n" +
		"  if [ -d " + shellQuote(legacyModuleDir) + " ]; then echo SYSBIN\n" +
		"  else umount " + shellQuote(legacySystemBin) + " 2>/dev/null; rm -f " + shellQuote(legacySystemBin) + " 2>/dev/null\n" +
		"    if [ -e " + shellQuote(legacySystemBin) + " ]; then echo SYSBIN; else echo SYSUNMOUNTED; fi\n" +
		"  fi\n" +
		"fi\n"
}

// CleanupLegacyModule 单独清一次旧模块残留（模块目录 + 指向历史落点的 PATH 链接）。
// Install 末尾本来就带上这一步，这里是「只想清残留、不想重装二进制」的入口。
func (i *InstallService) CleanupLegacyModule() Result {
	return i.cleanupLegacyModule("cleanup")
}

// cleanupLegacyModule 清掉旧版模块残留：模块目录 + PATH 里指向历史落点的软链接。
//
// /system/bin/abox 那份旧模块的 bind mount 副本由 legacyViewScript 摘掉：umount 之后
// 本次开机内还在，只能报告（重启后自己消失）。
// Message 是给界面追加的说明，无残留时为空串；session 决定日志落进哪个实时窗口。
func (i *InstallService) cleanupLegacyModule(session string) Result {
	script := "if [ -d " + shellQuote(legacyModuleDir) + " ]; then\n"
	script += "  rm -rf " + shellQuote(legacyModuleDir) + "\n"
	script += "  if [ -d " + shellQuote(legacyModuleDir) + " ]; then echo \"MODFAIL\"; else echo \"MODREMOVED\"; fi\n"
	script += "fi\n"
	script += "for d in " + strings.Join(pathLinkDirs, " ") + "; do\n"
	script += "  [ -L \"$d/abox\" ] || continue\n"
	script += "  case \"$(readlink \"$d/abox\" 2>/dev/null)\" in\n"
	for _, legacy := range legacyAboxPaths {
		script += "    " + shellQuote(legacy) + ") rm -f \"$d/abox\" && echo \"UNLINK $d\" ;;\n"
	}
	script += "  esac\n"
	script += "done\n"
	script += legacyViewScript()
	script += "exit 0"

	i.logf(session, "cmd", "su -c '<清理旧模块残留>'")
	stdout, _, _, err := i.r.runShell(script, 20*time.Second)
	if err != nil {
		msg := i.r.T("install.legacy_clean_failed", err)
		i.logf(session, "info", msg)
		return errResult(msg)
	}
	var note string
	for _, line := range strings.Split(stdout, "\n") {
		switch strings.TrimSpace(line) {
		case "MODREMOVED":
			i.logf(session, "ok", i.r.T("install.legacy_module_removed_log", legacyModuleDir))
			note += i.r.T("install.legacy_module_removed", legacyModuleDir)
		case "MODFAIL":
			i.logf(session, "fail", i.r.T("install.legacy_module_blocked", legacyModuleDir))
			note += i.r.T("install.legacy_module_blocked", legacyModuleDir)
		case "SYSBIN":
			i.logf(session, "info", i.r.T("install.systembin_kept_log", legacySystemBin))
			note += i.r.T("install.systembin_kept", legacySystemBin)
		case "SYSUNMOUNTED":
			i.logf(session, "ok", i.r.T("install.systembin_unmounted_log", legacySystemBin))
			note += i.r.T("install.systembin_unmounted", legacySystemBin)
		default:
			if dir, ok := strings.CutPrefix(line, "UNLINK "); ok {
				i.logf(session, "ok", i.r.T("install.legacy_unlinked_log", strings.TrimSpace(dir)))
			}
		}
	}
	return Result{OK: true, Message: note}
}

// Cleanup 清掉本 App 装的东西：唯一落点的二进制、我们建的 PATH 链接、旧模块目录。
//
// 绝不删 /data/adb/abox——那是 ABOX_HOME，用户的实例和 ext4 磁盘都在里面。
func (i *InstallService) Cleanup() Result {
	const session = "cleanup"
	script := "found=0\n"
	script += "if [ -e " + shellQuote(aboxBin) + " ]; then found=1; rm -f " + shellQuote(aboxBin) + ";\n"
	script += "  [ -e " + shellQuote(aboxBin) + " ] && echo \"BINFAIL\" || echo BINGONE; fi\n"
	script += "for d in " + strings.Join(pathLinkDirs, " ") + "; do\n"
	script += "  [ -L \"$d/abox\" ] || continue\n"
	script += "  case \"$(readlink \"$d/abox\" 2>/dev/null)\" in\n"
	for _, p := range append([]string{aboxBin}, legacyAboxPaths...) {
		script += "    " + shellQuote(p) + ") found=1; rm -f \"$d/abox\" && echo \"UNLINK $d\" ;;\n"
	}
	script += "  esac\n"
	script += "done\n"
	// 开机补链接脚本是本 App 放的，移除时一起清掉，否则下次开机它还会去补没人要的链接。
	script += "if [ -f " + shellQuote(bootScript) + " ]; then found=1; rm -f " + shellQuote(bootScript) + "; fi\n"
	script += "if [ -d " + shellQuote(legacyModuleDir) + " ]; then found=1; rm -rf " + shellQuote(legacyModuleDir) + ";\n"
	script += "  [ -d " + shellQuote(legacyModuleDir) + " ] && echo \"MODFAIL\" || echo MODGONE; fi\n"
	// 落点目录空了就一并删掉，非空（用户自己放了东西）就留着。
	script += "[ -d " + shellQuote(aboxBinDir) + " ] && rmdir " + shellQuote(aboxBinDir) + " 2>/dev/null && echo DIRGONE\n"
	script += legacyViewScript()
	script += "[ \"$found\" = 0 ] && echo NOTHING\n"
	// 结尾必须显式 0 退出：上面最后一条测试在「什么都没找到」时返回 1，
	// 整段脚本非零退出会让界面把成功报成失败。
	script += "exit 0"

	i.logf(session, "cmd", "su -c '<清理 abox 落点与 PATH 链接>'")
	stdout, _, code, err := i.r.runShell(script, 30*time.Second)
	if err != nil {
		return errResult(i.r.T("install.cleanup_failed", err, i.r.suErrHint(i.r.settings.load())))
	}
	if code != 0 {
		return errResult(i.r.T("install.cleanup_failed_detail", firstLine(stdout)))
	}
	for _, line := range strings.Split(stdout, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "BINGONE":
			i.logf(session, "ok", i.r.T("install.bin_removed_log", aboxBin))
		case line == "BINFAIL":
			return errResult(i.r.T("install.bin_remove_blocked", aboxBin))
		case line == "MODGONE":
			i.logf(session, "ok", i.r.T("install.legacy_module_removed_log", legacyModuleDir))
		case line == "MODFAIL":
			i.logf(session, "fail", i.r.T("install.legacy_module_blocked", legacyModuleDir))
		case strings.HasPrefix(line, "UNLINK "):
			i.logf(session, "ok", i.r.T("install.legacy_unlinked_log", strings.TrimPrefix(line, "UNLINK ")))
		}
	}
	if strings.Contains(stdout, "NOTHING") {
		return errResult(i.r.T("install.nothing_to_clean", aboxBin))
	}
	msg := i.r.T("install.cleanup_done", aboxBin, legacyModuleDir)
	if strings.Contains(stdout, "SYSBIN") {
		i.logf(session, "info", i.r.T("install.systembin_kept_log", legacySystemBin))
		msg += i.r.T("install.systembin_kept", legacySystemBin)
	}
	i.logf(session, "ok", msg)
	return Result{OK: true, Message: msg}
}

// Reboot 按用户选的级别重启设备，用于清理旧模块残留后那个二选一弹窗。
//
// soft = `stop; sleep 2; start`：只重启 Android runtime，kernel 不动。
//
//	它的价值不在「让新落点生效」——落点和 PATH 链接都在 /data 上，装完就用得上；
//	它的价值是**保住临时 root**：APatch/KernelSU 这类打内存补丁的
//	root 只在本次内核存活期间有效，完整重启就得重新 patch/授权。
//
// hard = `reboot`：完整冷启，所有进程重新读 PATH，代价是临时 root 掉掉。
//
// 两条命令都会把 App 自己带走（框架重启会杀掉所有应用），所以是发出即返回。
func (i *InstallService) Reboot(kind string) Result {
	switch kind {
	case "hard":
		return i.hardReboot()
	case "soft":
		return i.softReboot()
	default:
		return errResult(i.r.T("install.reboot_bad_kind", kind))
	}
}

// hardReboot 硬件级重启也必须等命令真给出结果，不能发完就当成功。
//
// 之前这里用 startDetached：su 被拒、reboot 不存在或权限不够时进程照样「启动成功」，
// 界面关掉弹窗却什么都没发生——用户看到的就是「点了硬件级重启没反应」。
// 现在先确认 su 解析得出来，再按可用性逐条试，每条的失败原因写进安装日志。
func (i *InstallService) hardReboot() Result {
	st := i.r.settings.load()
	su, probeLog := i.r.su(st)
	if su == "" {
		i.logf("reboot", "fail", probeLog)
		return errResult(i.r.T("install.reboot_no_su", probeLog))
	}
	steps := []string{
		"reboot",
		"/system/bin/reboot",
		"setprop sys.powerctl reboot",
	}
	i.logf("reboot", "info", i.r.T("install.reboot_hard_sent"))
	last := ""
	for _, step := range steps {
		i.logf("reboot", "cmd", "su -c '"+step+"'")
		_, errOut, code, err := i.r.runShell(step, 20*time.Second)
		switch {
		case err != nil:
			last = err.Error()
		case code != 0:
			last = fmt.Sprintf("exit %d: %s", code, firstLine(errOut))
		default:
			last = ""
		}
		if last == "" {
			// 命令被 init 接受；设备真倒下的话这条就是日志里最后一条。
			i.logf("reboot", "ok", i.r.T("install.reboot_hard_step_ok", step))
			return okResult(map[string]any{"kind": "hard", "step": step})
		}
		i.logf("reboot", "fail", i.r.T("install.reboot_hard_step_failed", step, last))
	}
	return errResult(i.r.T("install.reboot_hard_failed", last))
}

// softReboot 按可用性依次退让，不区分 Magisk / KernelSU / APatch：
// 各 root 方案给的 SELinux 上下文不一样，`stop`/`start` 在有的机器上直接被拒
// （写不了 ctl.* 属性），所以不能只押一条命令。
//
// 判据很硬也很简单：真跑成功的话框架就倒了、App 跟着被带走，这里根本不会返回；
// 能拿到返回就说明这一步没成，继续退到下一条。
func (i *InstallService) softReboot() Result {
	steps := []string{
		"stop; sleep 2; start",
		"apd soft-reboot",
		"setprop ctl.restart zygote",
		"kill -9 $(pidof system_server)",
	}
	i.logf("reboot", "info", i.r.T("install.reboot_soft_sent"))
	last := ""
	for _, step := range steps {
		i.logf("reboot", "cmd", "su -c '"+step+"'")
		_, errOut, code, err := i.r.runShell(step, 10*time.Second)
		switch {
		case err != nil:
			last = err.Error()
		case code != 0:
			last = fmt.Sprintf("exit %d: %s", code, firstLine(errOut))
		default:
			last = ""
		}
		if last == "" {
			i.logf("reboot", "ok", i.r.T("install.reboot_soft_step_ok", step))
			return okResult(map[string]any{"kind": "soft", "step": step})
		}
		i.logf("reboot", "fail", i.r.T("install.reboot_soft_step_failed", step, last))
	}
	return errResult(i.r.T("install.reboot_soft_failed", last))
}

func (i *InstallService) ServiceName() string { return "InstallService" }
