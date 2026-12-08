package main

import (
	"context"
	"encoding/json"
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
	Language    string `json:"language"`    // 界面语言偏好：system / zh / en（system = 跟随系统）
	UiLang      string `json:"uiLang"`      // 前端解析后的实际语言（zh / en）；Go 侧文案按它出，空 = zh
	DefaultNet  bool   `json:"defaultNet"`  // 新建容器默认共享网络
	DefaultDNS  string `json:"defaultDns"`  // 新建容器默认 DNS
	WelcomeDone bool   `json:"welcomeDone"` // 欢迎页已完成
	AgreedAt    string `json:"agreedAt"`    // 同意协议的时间（RFC3339）；空 = 未同意，不探测、不执行任何 abox/su
}

func defaultSettings() Settings {
	return Settings{
		UseSu:      true,
		Theme:      "system",
		Language:   "system",
		DefaultNet: true,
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
// 本项目不再提供 Magisk/APatch/KernelSU 模块：abox 二进制只有一个落点
// /data/local/abox/bin/abox，在 /data 上所以随重启保留，root shell 里能直接敲 abox
// 靠把它软链接进管理器的持久 bin 目录。装完不需要重启。
// 旧模块目录、它在 /system/bin 留下的 bind mount 副本、/data/adb/abox/bin/abox、/data/local/tmp/abox
// 一律不再写入，只继续当只读探测候选，免得装着旧版的设备升级后突然报「找不到 abox」。
const (
	spHomeDir          = "/data/adb/abox" // 状态目录（ABOX_HOME），只读探测，安装流程绝不删它
	aboxBinDir         = "/data/local/abox/bin"
	aboxBin            = "/data/local/abox/bin/abox"
	stageBin           = "/data/local/tmp/abox.new" // 换二进制先写这里再 rename，见 Install
	legacyModuleDir    = "/data/adb/modules/abox"
	legacyModuleBin    = "/data/adb/modules/abox/system/bin/abox"
	legacyModuleBinAlt = "/data/adb/modules/abox/bin/abox"
	legacySystemBin    = "/system/bin/abox" // 旧模块 bind mount 上来的副本：模块目录没了就该摘掉它，否则它挡在新落点前面
	legacyPersistBin   = "/data/adb/abox/bin/abox"
	legacyTmpBin       = "/data/local/tmp/abox"
	// 开机重补 PATH 链接的脚本位置。/data/adb/service.d 里的脚本 Magisk/APatch/KernelSU
	// 都会开机以 root 跑，它是原来模块 service.sh 的替身，而且不是模块，
	// 不受管理器 metamodule 的安装拦截。内容以仓库 scripts/abox-path.sh 为准。
	serviceDDir = "/data/adb/service.d"
	bootScript  = "/data/adb/service.d/abox-path.sh"
)

// pathLinkDirs 是 root shell 的 PATH 里可写且**重启后仍在**的目录，装完二进制把软链接补进去。
// 只留 /data 上的两个：/sbin 在很多 ROM 上是 tmpfs（或根本不存在），
// /debug_ramdisk 虽然存在但 root 建链接会被 SELinux 拒——写进去也是白写。
var pathLinkDirs = []string{"/data/adb/ap/bin", "/data/adb/ksu/bin"}

// abox 二进制候选，按「谁更新鲜」排序：
// aboxBin 由 App 写入唯一落点，始终跟 App 内置版本一致；后面全是历史落点，
// 只可能是旧版模块或旧版 App 留下的，可能落后于 App。
var aboxCandidates = []string{
	aboxBin,
	legacyModuleBin,
	legacyModuleBinAlt,
	legacySystemBin,
	legacyPersistBin,
	legacyTmpBin,
	legacyTmpBin + "/bin/abox",
	"/data/abox/abox",
}

// legacyAboxPaths 是 aboxBin 之外那些「本 App 曾经装过」的位置：探测候选去掉唯一落点就是它，
// 清理 PATH 软链接时也只认这些目标（别的程序建的链接不抢）。
var legacyAboxPaths = append([]string(nil), aboxCandidates[1:]...)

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
			logs = append(logs, r.T("runner.su_probe_not_root", c, firstLine(string(out))))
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

// withAboxPath 给一段 shell 命令前置 PATH，让 root shell / 终端里直接敲 `abox` 就能用。
// 唯一落点排最前，后面是历史位置（旧机器上升级后仍能命中）。
// （磁盘工具不需要单独装：新版 abox 把 e2fsprogs embed 进了本体，见 internal/e2fs。）
func withAboxPath(shellCmd string) string {
	return "export PATH=" + aboxBinDir + ":" + spHomeDir + "/bin:" + legacyTmpBin + "/bin:$PATH; " + shellCmd
}

// shellCommand 依据设置构造执行一段 shell 的命令（su -c 或 sh -c）。
// 统一前置 abox 的 PATH，su 重置环境也不受影响。
func (r *runner) shellCommand(st Settings, shellCmd string) (string, []string) {
	shellCmd = withAboxPath(shellCmd)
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
//
// 候选一次 su 调用问完：逐个起 su 探测的话，没装 abox 的设备上要连打 6 次，
// 每次都可能在 Root 管理器里弹一次授权，界面就卡在「正在检查设备状态」。
// 返回空串表示这台设备上跑不起来任何 abox。
func (r *runner) resolveBin(st Settings) string {
	r.binMu.Lock()
	defer r.binMu.Unlock()
	if r.binCache != "" && time.Since(r.binAt) < 30*time.Second {
		return r.binCache
	}

	candidates := aboxCandidates
	if st.AboxPath != "" {
		// 设置里的路径也要探一次：旧版把二进制装在 /data/local/tmp，重启后被系统清掉，
		// 抱着死路径不放会一直报「找不到 abox」。放在最前面，尊重用户的手动选择。
		candidates = append([]string{st.AboxPath}, aboxCandidates...)
	}
	if found := r.probeBins(candidates); found != "" {
		r.binCache, r.binAt = found, time.Now()
		if found != st.AboxPath {
			// 持久化探测结果，后续启动/调用直接命中，避免重复 su 探测触发系统弹窗
			st.AboxPath = found
			_ = r.settings.save(st)
		}
		return found
	}
	// 裸 PATH 兜底：su 的 PATH 里可能已经有管理器补的软链接
	if found := r.probeBins([]string{"abox"}); found != "" {
		r.binCache, r.binAt = found, time.Now()
		return found
	}
	return "abox"
}

// probeBins 用一条 shell 依次试候选（每个都真的跑一次 version），返回第一个能用的。
func (r *runner) probeBins(candidates []string) string {
	quoted := ""
	for _, c := range candidates {
		quoted += shellQuote(c) + " "
	}
	// 解包丢了执行位的情况很常见（zip 里 0755、落地 0644）：补一次再判，
	// 否则「文件在、App 却说找不到 abox」。
	script := `for p in ` + quoted + `; do
  [ -f "$p" ] && [ ! -x "$p" ] && chmod 0755 "$p" 2>/dev/null
  [ -x "$p" ] || continue
  "$p" version >/dev/null 2>&1 && { echo "$p"; exit 0; }
done
exit 1`
	stdout, _, code, err := r.runShell(script, 30*time.Second)
	if err != nil || code != 0 {
		return ""
	}
	line := firstLine(stdout)
	// 只认路径形状的输出，别把 version 文本或告警当成路径返回。
	if line == "abox" || strings.HasPrefix(line, "/") {
		return line
	}
	return ""
}

// aboxSupportsUnpack 用 `abox rootfs --help` 探测 rootfs 子命令是否存在。
// 旧二进制没有该命令，--help 会走到 unknown command 而非 0 退出。
func (r *runner) aboxSupportsUnpack(bin string) bool {
	st := r.settings.load()
	name, cmdArgs := r.shellCommand(st, aboxLine(bin, []string{"rootfs", "--help"}))
	_, _, code, err := r.execCmd(name, cmdArgs, 15*time.Second)
	return err == nil && code == 0
}

// detect 返回实际可用的 abox 路径；找不到返回空串。
func (r *runner) detect() string {
	st := r.settings.load()
	if st.AboxPath != "" {
		return st.AboxPath
	}
	bin := r.resolveBin(st)
	if bin == "abox" && r.probeBins([]string{"abox"}) == "" {
		return ""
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
		return r.T("runner.su_hint_config_path", st.SuPath)
	}
	if log == "" {
		return ""
	}
	return r.T("runner.su_hint_probe_log", log)
}

// runJSON 执行带 -j 的 abox 命令，解析 stdout 为 any。
func (r *runner) runJSON(timeout time.Duration, args ...string) Result {
	stdout, stderr, code, err := r.run(timeout, args...)
	st := r.settings.load()
	if err != nil {
		return errResult(r.T("runner.abox_exec_failed", err, r.suErrHint(st)))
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
