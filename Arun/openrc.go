package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// openrc.go —— OpenRC 模式的监督器。
//
// 直接复用 /etc/init.d/<名字> 的原生 OpenRC 初始化脚本，行为对齐 rc-service：
// start / stop / restart 全部交给脚本自己的对应函数（OpenRC 脚本被直接执行时会
// 经 /sbin/openrc-run 的框架处理这些参数），enable / disable 建删
// /etc/runlevels/<级>/<名字> 的 symlink。
//
// 与 systemd / runit 模式不同，OpenRC 没有「arun 自己 fork 进程」的监督——
// 进程由 start-stop-daemon / supervise-daemon 拉起并自我监督（OpenRC 原生规范，
// respawn 由脚本的 respawn_delay 控制）。arun 只做命令分发与状态查询：
// 状态永远按脚本的 status 实时问、不存期望态，所以 arun 停了、服务还活着也报得对。

type openrcProc struct {
	name    string
	path    string // /etc/init.d/<name>
	confDir string // /etc/conf.d/<name>（可能不存在）
	pidFile string // 从脚本里解析出的 pidfile=（可选）
	command string // 从脚本里解析出的 command=（可选）

	mu      sync.Mutex // 护住 lastErr：并发 List 会同时问状态
	lastErr string
	busy    bool
}

type openrcSupervisor struct {
	layout Layout
	out    io.Writer

	mu    sync.Mutex
	procs map[string]*openrcProc
	order []string
	done  chan struct{}
}

func newOpenrcSupervisor(l Layout, out io.Writer) *openrcSupervisor {
	return &openrcSupervisor{
		layout: l,
		out:    out,
		procs:  make(map[string]*openrcProc),
		done:   make(chan struct{}),
	}
}

// ---- 入口：arun init 的 openrc 分支 ----

func runOpenrcInit(l Layout) error {
	l.ensureRuntimeDirs()
	s := newOpenrcSupervisor(l, os.Stderr)
	ln, err := listenCtl(l, ModeOpenrc)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(l.RunDir, "init.pid"),
		[]byte(fmt.Sprint(os.Getpid())), 0o644); err != nil {
		_ = ln.Close()
		return err
	}
	warn := s.Reload()
	for _, w := range warn {
		s.say(msg(kSkipPrefix, w))
	}
	go serveCtl(ln, s)
	go s.rescanLoop() // 周期重扫：容器里后装的服务不用重启 arun 也会被发现（与 runit/systemd 一致）

	sigs := make(chan os.Signal, 4)
	signal.Notify(sigs, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	s.say(msg(kOpenrcSupervising, len(s.List())))

	for sig := range sigs {
		switch sig {
		case syscall.SIGHUP:
			for _, w := range s.Reload() {
				s.say(msg(kSkipPrefix, w))
			}
		default:
			s.logf(msg(kGotSignal, sig))
			s.Shutdown()
			_ = ln.Close()
			_ = os.Remove(l.ctlSockFor(ModeOpenrc))
			return nil
		}
	}
	return nil
}

// ---- 加载 ----

// Reload 重扫 /etc/init.d。OpenRC 的服务集合由发行版脚本目录决定，
// 这里的动作只是把新增脚本纳入管理、给现有 proc 更新解析出的 pidfile/command。
func (s *openrcSupervisor) Reload() []string {
	svcs := loadOpenrcServices(s.layout)
	var warn []string
	s.mu.Lock()
	names := make([]string, 0, len(svcs))
	for _, svc := range svcs {
		names = append(names, svc.name)
		if p, ok := s.procs[svc.name]; ok {
			p.path, p.pidFile, p.command = svc.path, svc.pidFile, svc.command
			continue
		}
		s.procs[svc.name] = svc
	}
	s.order = names
	s.mu.Unlock()
	return warn
}

// reloadNew 是周期扫描专用：只把新出现的脚本纳入管理，不重扫现有服务。
//
// OpenRC 不存期望态、状态永远按脚本实时问，Reload 本来也只做「新增 + 更新解析字段」，
// 不会替用户收回任何决定——但周期扫描只补新增，避免反复刷同一批加载警告。
// 返回新纳入的服务名。
func (s *openrcSupervisor) reloadNew() (fresh []string, warn []string) {
	svcs := loadOpenrcServices(s.layout)
	s.mu.Lock()
	defer s.mu.Unlock()
	names := make([]string, 0, len(svcs))
	for _, svc := range svcs {
		names = append(names, svc.name)
		if p, ok := s.procs[svc.name]; ok {
			// 已纳入：脚本可能被改过（pidfile=/command= 变了），就地更新解析结果
			p.path, p.pidFile, p.command = svc.path, svc.pidFile, svc.command
			continue
		}
		s.procs[svc.name] = svc
		fresh = append(fresh, svc.name)
	}
	s.order = names
	return fresh, nil
}

// rescanLoop 周期性重扫 /etc/init.d：容器里后装的服务（如 apk add openssh）不用重启
// arun 就会被发现并纳入管理。没有新服务时静默，不重复刷加载警告。
func (s *openrcSupervisor) rescanLoop() {
	tick := time.NewTicker(rescanInterval)
	defer tick.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-tick.C:
			fresh, warn := s.reloadNew()
			if len(fresh) == 0 {
				continue
			}
			for _, w := range warn {
				s.say(msg(kSkipPrefix, w))
			}
			for _, n := range fresh {
				s.say(msg(kNewService, n))
			}
		}
	}
}

// loadOpenrcServices 扫 /etc/init.d：可执行、非目录、非框架脚本都算服务。
func loadOpenrcServices(l Layout) []*openrcProc {
	dir := l.openrcInitDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []*openrcProc
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if openrcHelperScripts[e.Name()] {
			continue
		}
		name := e.Name()
		if !safeName(name) {
			continue
		}
		st, err := e.Info()
		if err != nil || st.Mode()&0o111 == 0 {
			continue
		}
		path := filepath.Join(dir, name)
		p := &openrcProc{name: name, path: path, confDir: filepath.Join(l.openrcConfDir(), name)}
		p.pidFile, p.command = parseOpenrcScript(path)
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out
}

// openrcVarRx 从脚本里挑出 pidfile= / command= / command_args= 的简单字面量赋值。
var openrcVarRx = regexp.MustCompile(`(?m)^\s*(pidfile|command|command_args)\s*=\s*["']?([^"'\n]+)["']?\s*$`)

// parseOpenrcScript 从初始化脚本里解析 pidfile 与 command（只认字面量赋值，
// 变量展开的值解析不到就算了——状态仍按 status 命令为准）。
func parseOpenrcScript(path string) (pidFile, command string) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", ""
	}
	for _, m := range openrcVarRx.FindAllStringSubmatch(string(b), -1) {
		if len(m) < 3 {
			continue
		}
		switch m[1] {
		case "pidfile":
			if pidFile == "" {
				pidFile = m[2]
			}
		case "command":
			if command == "" {
				command = m[2]
			}
		}
	}
	return pidFile, command
}

func (p *openrcProc) setErr(e string) {
	p.mu.Lock()
	p.lastErr = e
	p.mu.Unlock()
}

func (p *openrcProc) err() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.lastErr
}

// ---- 查询 ----

// liveInfo 按脚本的 status 实时问服务状态，不依赖我们自己记的期望态。
func (s *openrcSupervisor) liveInfo(p *openrcProc) Info {
	i := Info{Name: p.name, State: string(stStopped), Down: !s.enabled(p),
		LogPath: s.layout.logPath(p.name)}
	running, pid := s.statusOf(p)
	if running {
		i.State = string(stRunning)
		i.Pid = pid
		if t := pidStartTime(pid); !t.IsZero() {
			i.Up = humanDur(time.Since(t))
		}
	}
	if p.err() != "" {
		i.LastError = p.err()
	}
	return i
}

// statusOf 跑脚本的 status 并判读：退出码 0 或输出含 "status: started"/"running"
// 都算在跑；pid 从 pidfile 读。
func (s *openrcSupervisor) statusOf(p *openrcProc) (running bool, pid int) {
	out, code, err := runScript(p.path, "status")
	low := strings.ToLower(out)
	running = code == 0 || strings.Contains(low, "status: started") || strings.Contains(low, "running")
	if err != nil {
		// 脚本都不在了：服务名还在盘上但没法问，按失败处理并留下原因
		p.setErr(err.Error())
		return false, 0
	}
	p.setErr("")
	if !running {
		return false, 0
	}
	return true, s.pidOf(p)
}

// pidOf 从脚本声明的 pidfile 读 pid；读不到或进程已死返回 0。
func (s *openrcSupervisor) pidOf(p *openrcProc) int {
	if p.pidFile == "" {
		return 0
	}
	if n, err := strconv.Atoi(strings.TrimSpace(readTrim(p.pidFile))); err == nil && n > 0 && pidAlive(n) {
		return n
	}
	return 0
}

// enabled 判断服务有没有在某个 runlevel 里（OpenRC 的 enable 就是建 symlink）。
func (s *openrcSupervisor) enabled(p *openrcProc) bool {
	base := s.layout.openrcRunlevelDir()
	entries, err := os.ReadDir(base)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if _, err := os.Lstat(filepath.Join(base, e.Name(), p.name)); err == nil {
			return true
		}
	}
	return false
}

// ---- 启停（都交给脚本） ----

// dispatch 执行脚本的某个命令，输出同时写进 /var/log/arun/<名字>.log。
func (s *openrcSupervisor) dispatch(p *openrcProc, arg string) error {
	cmd := exec.Command(p.path, arg)
	cmd.Dir = "/"
	w := newLogWriter(s.layout.logPath(p.name), defaultLogMaxKB, defaultLogKeep)
	if err := w.open(); err != nil {
		return err
	}
	w.note("openrc " + arg)
	cmd.Stdout = &lockedWriter{w: w}
	cmd.Stderr = &lockedWriter{w: w}
	err := cmd.Run()
	code, sig := exitOf(err)
	w.note(fmt.Sprintf("exit code=%d signal=%s", code, sigName(sig)))
	w.close()
	return err
}

func (s *openrcSupervisor) Start(name string) error {
	p, err := s.acquire(name)
	if err != nil {
		return err
	}
	if p == nil {
		return nil // 正在派发中，幂等
	}
	defer s.release(p)
	if err := s.dispatch(p, "start"); err != nil {
		p.setErr(err.Error())
		return fmt.Errorf("%s start: %w", name, err)
	}
	p.setErr("")
	pid := s.pidOf(p)
	s.say(msg(kStartOK, name, pid))
	return nil
}

func (s *openrcSupervisor) Stop(name string) error {
	p, err := s.acquire(name)
	if err != nil {
		return err
	}
	if p == nil {
		return nil
	}
	defer s.release(p)
	if err := s.dispatch(p, "stop"); err != nil {
		p.setErr(err.Error())
		return fmt.Errorf("%s stop: %w", name, err)
	}
	p.setErr("")
	s.say(msg(kStoppedBy, name))
	return nil
}

func (s *openrcSupervisor) Restart(name string) error {
	p, err := s.acquire(name)
	if err != nil {
		return err
	}
	if p == nil {
		return nil
	}
	defer s.release(p)
	if err := s.dispatch(p, "restart"); err != nil {
		p.setErr(err.Error())
		return fmt.Errorf("%s restart: %w", name, err)
	}
	p.setErr("")
	pid := s.pidOf(p)
	s.say(msg(kStartOK, name, pid))
	return nil
}

// acquire 取 proc 并挡并发重入。
func (s *openrcSupervisor) acquire(name string) (*openrcProc, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.procs[name]
	if !ok {
		return nil, newErr(codeNoService, name)
	}
	if p.busy {
		return nil, nil // 幂等：正在操作时不重复派发
	}
	p.busy = true
	return p, nil
}

func (s *openrcSupervisor) release(p *openrcProc) {
	s.mu.Lock()
	p.busy = false
	s.mu.Unlock()
}

// ---- enable / disable（runlevel symlink，OpenRC 原样） ----

func (s *openrcSupervisor) SetEnabled(name string, on bool) error {
	s.mu.Lock()
	p, ok := s.procs[name]
	s.mu.Unlock()
	if !ok {
		return newErr(codeNoService, name)
	}
	if on {
		dir := filepath.Join(s.layout.openrcRunlevelDir(), "default")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		link := filepath.Join(dir, p.name)
		if _, err := os.Lstat(link); os.IsNotExist(err) {
			if err := os.Symlink(p.path, link); err != nil {
				return err
			}
		}
		return nil
	}
	// disable：把服务从所有 runlevel 里摘掉（OpenRC 的做法）
	base := s.layout.openrcRunlevelDir()
	if entries, err := os.ReadDir(base); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				_ = os.Remove(filepath.Join(base, e.Name(), p.name))
			}
		}
	}
	return nil
}

// ---- 开机与关闭 ----

// StartAll 是 no-op：OpenRC 的开机由 rc 按 runlevel 拉起，arun 不抢跑，
// 否则会跟系统自己的启动重复派发 start（那是 OpenRC 原生规范）。
func (s *openrcSupervisor) StartAll() {}

// Shutdown 只退出管理接口，不停服务：服务归 OpenRC 管，arun 不在场时
// 状态照样能问（status 是实时查询）。
func (s *openrcSupervisor) Shutdown() {
	close(s.done)
}

// ---- ctl 视图 ----

func (s *openrcSupervisor) List() []Info {
	s.mu.Lock()
	names := append([]string(nil), s.order...)
	procs := make([]*openrcProc, 0, len(names))
	for _, n := range names {
		if p, ok := s.procs[n]; ok {
			procs = append(procs, p)
		}
	}
	s.mu.Unlock()
	out := make([]Info, 0, len(procs))
	for _, p := range procs {
		out = append(out, s.liveInfo(p))
	}
	return out
}

func (s *openrcSupervisor) Get(name string) (Info, bool) {
	s.mu.Lock()
	p, ok := s.procs[name]
	s.mu.Unlock()
	if !ok {
		return Info{}, false
	}
	return s.liveInfo(p), true
}

func (s *openrcSupervisor) logf(format string, a ...any) {
	fmt.Fprintf(s.out, "[arun] "+format+"\n", a...)
}

func (s *openrcSupervisor) say(msg string) {
	fmt.Fprintln(s.out, "[arun] "+msg)
}

// ---- 工具 ----

// runScript 跑一条脚本命令，返回合并输出、退出码。
func runScript(path, arg string) (string, int, error) {
	cmd := exec.Command(path, arg)
	cmd.Dir = "/"
	out, err := cmd.CombinedOutput()
	code := 0
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitCode()
		} else {
			return string(out), -1, err
		}
	}
	return string(out), code, nil
}

// pidStartTime 从 /proc/<pid>/stat 的 starttime 字段（相对启动的 jiffies）
// 推算出进程启动时刻，用于 openrc 服务的在线时长（外部拉起的服务也算得准）。
func pidStartTime(pid int) time.Time {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return time.Time{}
	}
	i := strings.LastIndexByte(string(b), ')')
	if i < 0 {
		return time.Time{}
	}
	fields := strings.Fields(string(b)[i+1:])
	if len(fields) < 20 {
		return time.Time{}
	}
	jiff, err := strconv.Atoi(fields[19]) // 字段 22：comm 后第 3 个起数
	if err != nil {
		return time.Time{}
	}
	bt := bootTime()
	if bt.IsZero() {
		return time.Time{}
	}
	return bt.Add(time.Duration(jiff) * time.Second / time.Duration(userHZ))
}

var userHZ = 100

// bootTime 从 /proc/stat 的 btime 行取系统启动时刻。
func bootTime() time.Time {
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return time.Time{}
	}
	for _, line := range strings.Split(string(b), "\n") {
		if !strings.HasPrefix(line, "btime ") {
			continue
		}
		if n, err := strconv.ParseInt(strings.TrimSpace(strings.TrimPrefix(line, "btime ")), 10, 64); err == nil {
			return time.Unix(n, 0)
		}
	}
	return time.Time{}
}
