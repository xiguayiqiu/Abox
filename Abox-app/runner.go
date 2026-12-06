package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Settings 应用持久化设置。
type Settings struct {
	AboxPath    string `json:"aboxPath"`    // 空 = 自动探测
	UseSu       bool   `json:"useSu"`       // 通过 su 提权执行 abox
	SuPath      string `json:"suPath"`      // 空 = 自动探测（su、/system/bin/su 等）
	ABOXHome    string `json:"aboxHome"`    // 覆盖 ABOX_HOME（空 = abox 默认）
	Theme       string `json:"theme"`       // system / light / dark
	DefaultNet  bool   `json:"defaultNet"`  // 新建容器默认共享网络
	DefaultDNS  string `json:"defaultDns"`  // 新建容器默认 DNS
	WelcomeDone bool   `json:"welcomeDone"` // 欢迎页已完成

	// 终端设置
	TerminalPTY     bool   `json:"terminalPty"`     // 用 script 分配 PTY
	TermFontSize    int    `json:"termFontSize"`    // 字号 px
	TermFontFamily  string `json:"termFontFamily"`  // 字体族
	TermTheme       string `json:"termTheme"`       // auto / dark / light
	TermCursorBlink bool   `json:"termCursorBlink"` // 光标闪烁
	TermScrollback  int    `json:"termScrollback"`  // 回滚行数
	TermBell        bool   `json:"termBell"`        // 响铃提示
}

func defaultSettings() Settings {
	return Settings{
		UseSu:           true,
		Theme:           "system",
		DefaultNet:      true,
		TerminalPTY:     true,
		TermFontSize:    13,
		TermFontFamily:  "monospace",
		TermTheme:       "auto",
		TermCursorBlink: true,
		TermScrollback:  1000,
		TermBell:        false,
	}
}

// Result 所有服务方法的统一返回结构。
type Result struct {
	OK       bool   `json:"ok"`
	Data     any    `json:"data,omitempty"`
	Message  string `json:"message,omitempty"`
	Error    string `json:"error,omitempty"`
	ExitCode int    `json:"exitCode"`
}

func okResult(data any) Result { return Result{OK: true, Data: data} }

// partialResult 失败但带上已获得的数据与诊断信息。
func partialResult(data any, msg string) Result {
	return Result{OK: false, Data: data, Error: msg, ExitCode: -1}
}

func errResult(msg string) Result { return Result{OK: false, Error: msg, ExitCode: -1} }

func failResult(msg string, code int) Result {
	return Result{OK: false, Error: msg, ExitCode: code}
}

type settingsStore struct {
	mu      sync.Mutex
	path    string
	resolve func() string // 惰性解析路径：移动端 bridge 就绪后才可靠
	cur     Settings
}

// ensurePath 首次使用时解析并缓存落盘路径。
func (s *settingsStore) ensurePath() string {
	if s.path == "" && s.resolve != nil {
		s.path = s.resolve()
	}
	return s.path
}

// 设备上的安装位置。
//
// persistentHomeDir 用 /data/adb：Magisk/APatch/KernelSU 都认这个目录，重启保留，
// root 域可读写可执行。旧版把二进制写到 /data/local/tmp/abox，而 Android 11+
// 会在开机（以及文件闲置后）清理 /data/local/tmp，表现就是「重启之后 abox 没了」。
// 旧路径继续留在候选列表里，是为了兼容还装着旧版的设备，不再是写入目标。
const (
	persistentHomeDir = "/data/adb/abox"
	persistentBinDir  = "/data/adb/abox/bin"
	legacyTmpBin      = "/data/local/tmp/abox"
)

// pathLinkDirs 是 root shell 的 PATH 里可能可写的目录，快速安装后把 abox 软链接进去，
// 让 `su -c abox` 立刻可用（开机后由模块的 service.sh 重新补）。
var pathLinkDirs = []string{"/sbin", "/debug_ramdisk"}

var aboxCandidates = []string{
	"/system/bin/abox",
	persistentBinDir + "/abox",
	legacyTmpBin,
	legacyTmpBin + "/bin/abox",
	"/data/abox/abox",
}

// suCandidates 依次尝试；不同 Root 方案给普通应用的 su 入口不一样
// （Magisk/KernelSU 走 PATH 里的 su，APatch 常见 /data/adb/ap/bin/su，
// 部分 ROM 只在 /debug_ramdisk 或 /system/xbin 提供）。
var suCandidates = []string{
	"su",
	"/system/bin/su",
	"/system/xbin/su",
	"/debug_ramdisk/su",
	"/sbin/su",
	"/data/adb/ap/bin/su",
	"/data/adb/ksu/bin/su",
}

func (s *settingsStore) load() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cur == (Settings{}) {
		s.cur = defaultSettings()
		if p := s.ensurePath(); p != "" {
			if b, err := os.ReadFile(p); err == nil {
				var st Settings
				if json.Unmarshal(b, &st) == nil {
					def := defaultSettings()
					if st.Theme == "" {
						st.Theme = def.Theme
					}
					if st.TermFontSize <= 0 {
						st.TermFontSize = def.TermFontSize
					}
					if st.TermFontFamily == "" {
						st.TermFontFamily = def.TermFontFamily
					}
					if st.TermTheme == "" {
						st.TermTheme = def.TermTheme
					}
					if st.TermScrollback <= 0 {
						st.TermScrollback = def.TermScrollback
					}
					s.cur = st
				}
			}
		}
	}
	return s.cur
}

func (s *settingsStore) save(st Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cur = st
	p := s.ensurePath()
	if p == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(st, "", "  ")
	return os.WriteFile(p, b, 0o644)
}

func settingsFile() string {
	// 移动端：应用私有内部存储目录（getFilesDir），始终存在且可写。
	if application.System.IsMobile() {
		if p := application.Mobile.StoragePath(); p != "" {
			return filepath.Join(p, "settings.json")
		}
	}
	if dir, err := os.UserConfigDir(); err == nil && dir != "" {
		return filepath.Join(dir, "aboxapp", "settings.json")
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".aboxapp", "settings.json")
	}
	return filepath.Join(os.TempDir(), "aboxapp-settings.json")
}

// shellQuote 单引号安全包裹，供 su -c 拼装命令。
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

type runner struct {
	settings *settingsStore

	suMu    sync.Mutex
	suCache string
	suLog   string

	binMu    sync.Mutex
	binCache string
	binAt    time.Time
}

// su 解析可用的 su 可执行文件；返回路径与探测日志。
// 显式设置过 SuPath 时直接采用，不探测。
func (r *runner) su(st Settings) (string, string) {
	if st.SuPath != "" {
		return st.SuPath, ""
	}
	r.suMu.Lock()
	defer r.suMu.Unlock()
	if r.suCache != "" {
		return r.suCache, r.suLog
	}
	var logs []string
	for _, c := range suCandidates {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		cmd := exec.CommandContext(ctx, c, "-c", "id -u")
		out, err := cmd.Output()
		cancel()
		if err == nil && strings.TrimSpace(string(out)) == "0" {
			r.suCache = c
			r.suLog = strings.Join(logs, "; ")
			return r.suCache, r.suLog
		}
		if err != nil {
			logs = append(logs, c+" → "+err.Error())
		} else {
			logs = append(logs, c+" → 非 root（uid="+firstLine(string(out))+"）")
		}
	}
	r.suLog = strings.Join(logs, "; ")
	return "", r.suLog
}

// ResetSuCache 设置变更后强制重新探测。
func (r *runner) ResetSuCache() {
	r.suMu.Lock()
	r.suCache, r.suLog = "", ""
	r.suMu.Unlock()
	r.ResetBinCache()
}

func (r *runner) ResetBinCache() {
	r.binMu.Lock()
	r.binCache, r.binAt = "", time.Time{}
	r.binMu.Unlock()
}

func (r *runner) env(st Settings) []string {
	env := os.Environ()
	if st.ABOXHome != "" {
		env = append(env, "ABOX_HOME="+st.ABOXHome)
	}
	return env
}

// e2fsBinDir 是 App 自带 e2fsprogs 二进制在设备上的安装目录。
// 新版 abox 已经把工具 embed 进本体（internal/e2fs），PATH 只是兜底；
// 这里继续前置，是为了设备上还装着旧版 abox 的情况。
const e2fsBinDir = persistentBinDir

// withE2fsPath 给一段 shell 命令前置 PATH，使其能找到自带 e2fsprogs。
// 旧版写到 /data/local/tmp/abox/bin（重启会被清掉），排在后面仅作兼容。
func withE2fsPath(shellCmd string) string {
	return "export PATH=" + e2fsBinDir + ":" + legacyTmpBin + "/bin:$PATH; " + shellCmd
}

// shellCommand 依据设置构造执行一段 shell 的命令（su -c 或 sh -c）。
// 统一前置 e2fsprogs 的 PATH，su 重置环境也不受影响。
func (r *runner) shellCommand(st Settings, shellCmd string) (string, []string) {
	shellCmd = withE2fsPath(shellCmd)
	if st.UseSu {
		su, _ := r.su(st)
		if su == "" {
			su = "su"
		}
		return su, []string{"-c", shellCmd}
	}
	return "sh", []string{"-c", shellCmd}
}

// aboxLine 把 bin + args 拼成一条 shell 命令串。
func aboxLine(bin string, args []string) string {
	full := shellQuote(bin)
	for _, a := range args {
		full += " " + shellQuote(a)
	}
	return full
}

// shellLine 返回裸 abox 调用的 shell 片段（后接子命令用）。
func (r *runner) shellLine(bin string) string { return shellQuote(bin) }

// runShell 以配置的执行上下文（su 或直接 sh）运行一段 shell 命令。
func (r *runner) runShell(shellCmd string, timeout time.Duration) (string, string, int, error) {
	st := r.settings.load()
	name, cmdArgs := r.shellCommand(st, shellCmd)
	cmd := exec.Command(name, cmdArgs...)
	cmd.Env = r.env(st)
	var outBuf, errBuf strings.Builder
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	if timeout > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		cmd = exec.CommandContext(ctx, name, cmdArgs...)
		cmd.Env = r.env(st)
		cmd.Stdout = &outBuf
		cmd.Stderr = &errBuf
	}
	err := cmd.Run()
	code := 0
	if err != nil {
		var ee *exec.ExitError
		if asExitError(err, &ee) {
			code = ee.ExitCode()
			err = nil
		}
	}
	return outBuf.String(), errBuf.String(), code, err
}

// runShellWithInput 以配置的上下文执行一段 shell，并把 input 通过 stdin 喂进去。
// 用于把内置字节直接管道进 `su -c 'cat > 目标'`，避免依赖应用可写暂存目录，
// 也不要求 root 去读应用私有目录。
func (r *runner) runShellWithInput(shellCmd string, input []byte, timeout time.Duration) (string, string, int, error) {
	st := r.settings.load()
	name, cmdArgs := r.shellCommand(st, shellCmd)
	var outBuf, errBuf strings.Builder
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, cmdArgs...)
	cmd.Env = r.env(st)
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	stdin, perr := cmd.StdinPipe()
	if perr != nil {
		return "", "", -1, perr
	}
	if err := cmd.Start(); err != nil {
		return "", "", -1, err
	}
	go func() {
		_, _ = stdin.Write(input)
		_ = stdin.Close()
	}()
	err := cmd.Wait()
	code := 0
	if err != nil {
		var ee *exec.ExitError
		if asExitError(err, &ee) {
			code = ee.ExitCode()
			err = nil
		}
	}
	return outBuf.String(), errBuf.String(), code, err
}

func asExitError(err error, target **exec.ExitError) bool {
	ee, ok := err.(*exec.ExitError)
	if ok {
		*target = ee
	}
	return ok
}

// resolveBin 当前要调用的 abox 路径：设置 > 30s 缓存 > 候选探测 > 裸 abox（PATH）。
func (r *runner) resolveBin(st Settings) string {
	if st.AboxPath != "" {
		// 设置里的路径也要探一次：旧版把二进制装在 /data/local/tmp，
		// 重启后被系统清掉，抱着死路径不放会一直报「找不到 abox」。
		if r.probeBin(st, st.AboxPath) {
			return st.AboxPath
		}
		st.AboxPath = ""
	}
	r.binMu.Lock()
	defer r.binMu.Unlock()
	if r.binCache != "" && time.Since(r.binAt) < 30*time.Second {
		return r.binCache
	}
	for _, cand := range aboxCandidates {
		if r.probeBin(st, cand) {
			r.binCache, r.binAt = cand, time.Now()
			// 持久化探测结果，后续启动/调用直接命中，避免重复 su 探测触发系统弹窗
			st.AboxPath = cand
			_ = r.settings.save(st)
			return cand
		}
	}
	return "abox"
}

// probeBin 用 `abox version` 判断这个路径在当前设备上真能跑。
func (r *runner) probeBin(st Settings, cand string) bool {
	name, cmdArgs := r.shellCommand(st, aboxLine(cand, []string{"version"}))
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	cmd := exec.CommandContext(ctx, name, cmdArgs...)
	cmd.Env = r.env(st)
	err := cmd.Run()
	cancel()
	return err == nil
}

// detect 返回实际可用的 abox 路径；找不到返回空串。
func (r *runner) detect() string {
	st := r.settings.load()
	if st.AboxPath != "" {
		return st.AboxPath
	}
	bin := r.resolveBin(st)
	if bin == "abox" {
		// 裸 PATH 兜底：验证一次能否跑通
		name, cmdArgs := r.shellCommand(st, aboxLine("abox", []string{"version"}))
		cmd := exec.Command(name, cmdArgs...)
		cmd.Env = r.env(st)
		if err := cmd.Run(); err != nil {
			return ""
		}
	}
	return bin
}

// run 执行 abox 子命令并返回 (stdout, stderr, exitCode, err)。
func (r *runner) run(timeout time.Duration, args ...string) (string, string, int, error) {
	st := r.settings.load()
	bin := r.resolveBin(st)
	name, cmdArgs := r.shellCommand(st, aboxLine(bin, args))
	return r.execCmd(name, cmdArgs, timeout)
}

func (r *runner) execCmd(name string, cmdArgs []string, timeout time.Duration) (string, string, int, error) {
	st := r.settings.load()
	var outBuf, errBuf strings.Builder
	newCmd := func() *exec.Cmd {
		cmd := exec.Command(name, cmdArgs...)
		cmd.Env = r.env(st)
		cmd.Stdout = &outBuf
		cmd.Stderr = &errBuf
		return cmd
	}
	var err error
	if timeout > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		cmd := exec.CommandContext(ctx, name, cmdArgs...)
		cmd.Env = r.env(st)
		cmd.Stdout = &outBuf
		cmd.Stderr = &errBuf
		err = cmd.Run()
	} else {
		err = newCmd().Run()
	}
	code := 0
	if err != nil {
		var ee *exec.ExitError
		if asExitError(err, &ee) {
			code = ee.ExitCode()
			err = nil
		}
	}
	return outBuf.String(), errBuf.String(), code, err
}

// suErrHint 未解析出可用 su 时的诊断文案（自带探测日志）。
func (r *runner) suErrHint(st Settings) string {
	if !st.UseSu {
		return ""
	}
	_, log := r.su(st)
	if st.SuPath != "" {
		return "（配置的 su 路径 " + st.SuPath + " 不可用）"
	}
	if log == "" {
		return ""
	}
	return "（探测记录：" + log + "）"
}

// runJSON 执行带 -j 的 abox 命令，解析 stdout 为 any。
func (r *runner) runJSON(timeout time.Duration, args ...string) Result {
	stdout, stderr, code, err := r.run(timeout, args...)
	st := r.settings.load()
	if err != nil {
		return errResult(fmt.Sprintf("无法执行 abox：%v%s（检查设置中的二进制路径与 su 授权）", err, r.suErrHint(st)))
	}
	trimmed := strings.TrimSpace(stdout)
	if trimmed == "" {
		if code == 0 {
			return okResult(nil)
		}
		return failResult(firstLine(stderr), code)
	}
	var data any
	if jerr := json.Unmarshal([]byte(trimmed), &data); jerr != nil {
		// 有些命令（check）会带前后说明文字，截取第一个 { 或 [ 再试
		if i := strings.IndexAny(trimmed, "{["); i > 0 {
			if jerr2 := json.Unmarshal([]byte(trimmed[i:]), &data); jerr2 == nil {
				return okResult(data)
			}
		}
		if code == 0 {
			return Result{OK: true, Message: trimmed}
		}
		return failResult(trimmed+"\n"+stderr, code)
	}
	if code != 0 && !isStatusPayload(data) {
		return failResult(firstLine(stderr), code)
	}
	return Result{OK: code == 0 || isStatusPayload(data), Data: data, ExitCode: code}
}

// isStatusPayload：abox check/exec 即使失败也返回完整 JSON 结论，
// 退出码非 0 不代表调用失败。
func isStatusPayload(data any) bool {
	m, ok := data.(map[string]any)
	if !ok {
		return true // 数组等结构照常返回给前端判断
	}
	if _, has := m["runnable"]; has {
		return true
	}
	if _, has := m["ok"]; has {
		return true
	}
	if _, has := m["meta"]; has {
		return true
	}
	return false
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i > 0 {
		return s[:i]
	}
	return s
}
