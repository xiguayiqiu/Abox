package main

import (
	"encoding/json"
	"os"
	"strings"
	"time"
)

// AboxService 容器与宿主环境管理，前端主要绑定对象。
type AboxService struct {
	r *runner
}

// EnvSummary 环境总览，供欢迎页与状态首页使用。
type EnvSummary struct {
	AboxPath   string `json:"aboxPath"`
	Found      bool   `json:"found"`
	Version    string `json:"version,omitempty"`
	Error      string `json:"error,omitempty"`
	Runnable   *bool  `json:"runnable,omitempty"`
	Suggest    string `json:"suggest,omitempty"`
	Running    int    `json:"running"`
	Total      int    `json:"total"`
	AndroidApp bool   `json:"androidApp"`
}

// StartRequest 新建容器请求。App 只支持目录模式（-r）；压缩包来源先经
// UnpackRootfs 解成目录再进来。
type StartRequest struct {
	Name   string   `json:"name"`
	Source string   `json:"source"` // rootfs 目录（解包由前端完成后传入）
	Net    bool     `json:"net"`
	Shares []string `json:"shares"` // 宿主路径或 宿主:容器
	DNS    string   `json:"dns"`
	Shell  string   `json:"shell"` // 容器内交互 shell，如 bash / zsh
}

func (a *AboxService) Info() Result {
	st := a.r.settings.load()
	sum := EnvSummary{AboxPath: st.AboxPath, AndroidApp: isAndroid()}
	bin := a.r.detect()
	if bin == "" {
		sum.Error = a.r.T("abox.bin_not_found")
		return okResult(sum)
	}
	sum.Found = true
	sum.AboxPath = bin

	// 单次 su 调用取 version + check + ps，减少 Root 管理器的系统授权弹窗
	line := a.r.shellLine(bin)
	script := "echo @@VER@@; " + line + " version 2>/dev/null; " +
		"echo @@CHK@@; " + line + " check -j 2>/dev/null; " +
		"echo @@PS@@; " + line + " ps -j 2>/dev/null"
	stdout, _, _, err := a.r.runShell(script, 90*time.Second)
	if err != nil {
		return errResult(a.r.T("abox.info_failed", err))
	}
	ver, chk, ps := splitMarks(stdout)
	sum.Version = firstLine(ver)
	var checkMap map[string]any
	if json.Unmarshal([]byte(strings.TrimSpace(chk)), &checkMap) == nil {
		if v, ok := checkMap["runnable"].(bool); ok {
			sum.Runnable = &v
		}
		if v, ok := checkMap["suggest"].(string); ok {
			sum.Suggest = v
		}
	}
	var list []any
	if json.Unmarshal([]byte(strings.TrimSpace(ps)), &list) == nil {
		sum.Total = len(list)
		for _, it := range list {
			if m, ok := it.(map[string]any); ok {
				if s, _ := m["state"].(string); s == "running" {
					sum.Running++
				}
			}
		}
	}
	return okResult(sum)
}

// splitMarks 按 @@VER@@/@@CHK@@/@@PS@@ 切分批量输出。
func splitMarks(out string) (string, string, string) {
	i1 := strings.Index(out, "@@CHK@@")
	i2 := strings.Index(out, "@@PS@@")
	if i1 < 0 || i2 < 0 {
		return out, "", ""
	}
	ver := strings.TrimSpace(out[:i1])
	ver = strings.TrimSpace(strings.TrimPrefix(ver, "@@VER@@"))
	return ver,
		strings.TrimSpace(out[i1+len("@@CHK@@") : i2]),
		strings.TrimSpace(out[i2+len("@@PS@@"):])
}

func isAndroid() bool {
	_, err := os.Stat("/system/bin/getprop")
	return err == nil
}

// Check abox check -j：能不能跑、以什么方式跑。
func (a *AboxService) Check() Result {
	return a.r.runJSON(60*time.Second, "check", "-j")
}

// Doctor abox doctor -j：逐项自检。
func (a *AboxService) Doctor() Result {
	return a.r.runJSON(60*time.Second, "doctor", "-j")
}

// Instances abox ps -j（all=true 时含保留条目）。
func (a *AboxService) Instances(all bool) Result {
	args := []string{"ps", "-j"}
	if all {
		args = append(args, "-a")
	}
	return a.r.runJSON(30*time.Second, args...)
}

// InstanceDetail abox status -n <name> -j。
func (a *AboxService) InstanceDetail(name string) Result {
	if name == "" {
		return errResult(a.r.T("abox.missing_alias"))
	}
	return a.r.runJSON(30*time.Second, "status", "-n", name, "-j")
}

// Start 启动容器。
func (a *AboxService) Start(req StartRequest) Result {
	if req.Name == "" || req.Source == "" {
		return errResult(a.r.T("abox.name_source_required"))
	}
	if strings.ContainsAny(req.Name, " \t/\"'") {
		return errResult(a.r.T("abox.name_invalid_chars"))
	}
	if strings.HasSuffix(strings.ToLower(req.Source), ".ext4") {
		return errResult(a.r.T("abox.ext4_unsupported"))
	}
	args := []string{"start", "-r", req.Source, "-n", req.Name}
	if req.Net {
		args = append(args, "--net")
	}
	for _, s := range req.Shares {
		if s != "" {
			args = append(args, "-s", s)
		}
	}
	if req.DNS != "" {
		args = append(args, "--dns", req.DNS)
	}
	if req.Shell != "" {
		args = append(args, "--shell", req.Shell)
	}
	stdout, stderr, code, err := a.r.run(120*time.Second, args...)
	if err != nil {
		return errResult(a.r.T("abox.exec_failed", err))
	}
	msg := strings.TrimSpace(stdout)
	if msg == "" {
		msg = strings.TrimSpace(stderr)
	}
	if code != 0 {
		return failResult(msg, code)
	}
	return Result{OK: true, Message: msg}
}

// Stop 停止容器。
func (a *AboxService) Stop(name string, force bool, keep bool) Result {
	if name == "" {
		return errResult(a.r.T("abox.missing_alias"))
	}
	args := []string{"stop", "-n", name}
	if force {
		args = append(args, "--force")
	}
	if keep {
		args = append(args, "--keep")
	}
	return a.runText(args...)
}

// StopAll abox stop all。
func (a *AboxService) StopAll() Result {
	return a.runText("stop", "all")
}

// Exec 在容器里执行一条命令（exec=... -j）。
func (a *AboxService) Exec(name string, command string) Result {
	if name == "" || command == "" {
		return errResult(a.r.T("abox.name_command_required"))
	}
	return a.r.runJSON(120*time.Second, "-n", name, "exec="+command, "-j")
}

// ListDir 浏览设备目录，用于容器来源选择。
func (a *AboxService) ListDir(path string) Result {
	if path == "" {
		path = "/data/local/tmp"
	}
	stdout, _, code, err := a.r.runShell("ls -p "+shellQuote(path), 15*time.Second)
	if err != nil {
		return Result{OK: false, Error: a.r.T("abox.listdir_failed", err)}
	}
	if code != 0 {
		return Result{OK: false, Error: a.r.T("abox.listdir_failed", strings.TrimSpace(stdout))}
	}
	type Entry struct {
		Name  string `json:"name"`
		IsDir bool   `json:"isDir"`
	}
	entries := []Entry{}
	for _, line := range strings.Split(stdout, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "total") {
			continue
		}
		isDir := strings.HasSuffix(line, "/")
		name := strings.TrimSuffix(line, "/")
		if name == "" || name == "." || name == ".." {
			continue
		}
		entries = append(entries, Entry{Name: name, IsDir: isDir})
	}
	base := strings.TrimSuffix(path, "/")
	if base == "" {
		base = "/"
	}
	return Result{OK: true, Data: map[string]any{"path": base, "entries": entries}}
}

// RoofsRoot 是目录模式 rootfs 的解包区：容器安装把压缩包解到 RoofsRoot/<别名>/。
// 标识符沿用旧名（这是对照用的旧版框架），取值与原生 App 的 Paths.ROOTFS_ROOT 对齐：
// 目录本来叫 Roofs 是拼错的，0.2.1 起改成 Rootfs，两个 App 必须解到同一个地方。
const RoofsRoot = "/data/local/Abox/Rootfs"

// isArchivePath 认 tar 家族压缩包（与 abox rootfs 的口径一致）。
func isArchivePath(p string) bool {
	l := strings.ToLower(p)
	for _, ext := range []string{".tar", ".tar.gz", ".tgz", ".tar.xz", ".txz", ".tar.zst", ".tzst"} {
		if strings.HasSuffix(l, ext) {
			return true
		}
	}
	return false
}

// validAliasName 只允许字母数字与 . _ -，杜绝路径穿越（解包目标由别名拼出）。
func validAliasName(s string) bool {
	if s == "" || strings.HasPrefix(s, ".") {
		return false
	}
	for _, r := range s {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
			r == '.' || r == '_' || r == '-'
		if !ok {
			return false
		}
	}
	return true
}

// UnpackRootfs 把 rootfs 压缩包解到 RoofsRoot/<name>，Data 返回目标目录（目录模式来源）。
// 源不是压缩包（.ext4 磁盘或已是目录）时原样返回，调用方无需分支判断。
// 重复安装按覆盖处理（--force），大压缩包解包耗时较长。
func (a *AboxService) UnpackRootfs(src, name string) Result {
	if src == "" {
		return errResult(a.r.T("abox.pick_source"))
	}
	if !isArchivePath(src) {
		return okResult(src)
	}
	if !validAliasName(name) {
		return errResult(a.r.T("abox.alias_rule"))
	}
	dst := RoofsRoot + "/" + name
	// 选一个真的带 rootfs 子命令的 abox：设置里持久化的路径可能指向旧模块二进制
	st := a.r.settings.load()
	bin := a.r.detect()
	if bin != "" && !a.r.aboxSupportsUnpack(bin) {
		bin = ""
		for _, c := range aboxCandidates {
			if a.r.aboxSupportsUnpack(c) {
				bin = c
				break
			}
		}
		if bin == "" {
			return errResult(a.r.T("abox.rootfs_cmd_missing"))
		}
	}
	if bin == "" {
		return errResult(a.r.T("abox.bin_unavailable"))
	}
	name2, cmdArgs := a.r.shellCommand(st, aboxLine(bin, []string{"rootfs", src, dst, "--force"}))
	_, stderr, code, err := a.r.execCmd(name2, cmdArgs, 40*time.Minute)
	if err != nil {
		return errResult(a.r.T("abox.abox_exec_failed", err))
	}
	if code != 0 {
		return failResult(firstLine(stderr), code)
	}
	return Result{OK: true, Data: dst, Message: a.r.T("abox.unpacked", dst)}
}

// runText 执行并返回纯文本输出。
func (a *AboxService) runText(args ...string) Result {
	stdout, stderr, code, err := a.r.run(120*time.Second, args...)
	if err != nil {
		return errResult(a.r.T("abox.exec_failed", err))
	}
	msg := strings.TrimSpace(stdout)
	if msg == "" {
		msg = strings.TrimSpace(stderr)
	}
	if code != 0 {
		return failResult(msg, code)
	}
	return Result{OK: true, Message: msg}
}
