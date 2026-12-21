package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// systemd.go —— systemd 模式的监督器。
//
// 直接消费 systemd 单元文件（.service / .socket / .timer），行为对齐 systemctl 的直觉：
// start 幂等、stop 先 ExecStop 再按 KillMode 发信号、restart 等旧的真正落地、
// 崩溃按 Restart/RestartSec 再拉、状态报 active/inactive/failed/waiting。
// 与 runit 模式共用 ctl socket 协议、Info 视图与日志落盘，但状态机完全独立——
// 切换模式只换监督器，不碰另一套模式留在盘上的任何东西。

type sdState string

const (
	sdActive     sdState = "active"     // 在跑 / 处于激活态
	sdInactive   sdState = "inactive"   // 停着（systemd 的 dead）
	sdFailed     sdState = "failed"     // 起不来或异常退出
	sdWaiting    sdState = "waiting"    // socket 等连接 / timer 等触发
	sdActivating sdState = "activating" // 启动中
)

type sdProc struct {
	unit      *Unit
	state     sdState
	cmd       *exec.Cmd
	pid       int
	pgid      int
	startedAt time.Time
	lastStart time.Time // OnUnitActiveSec 的锚点
	exits     int
	lastCode  int
	lastSig   syscall.Signal
	lastErr   string
	nextRetry time.Time // 服务崩溃后到点再拉
	nextFire  time.Time // timer：下次触发
	log       *logWriter
	act       *activation
	busy      bool
	caughtUp  bool          // Persistent 的追跑只补一次
	fired     bool          // 一次性触发（OnBootSec/OnActiveSec/OnStartupSec）是否已发过
	waitDone  chan struct{} // watch 收尾时关闭：stop 等它而不自己调 cmd.Wait
}

type sdSupervisor struct {
	layout  Layout
	out     io.Writer
	baseEnv []string

	mu     sync.Mutex
	procs  map[string]*sdProc
	order  []string
	bootAt time.Time
	// newNames 是最近一次 Reload 里新发现的单元（周期扫描据此只拉起新增的）。
	// 与 runit 的 reloadNew 同理：周期扫描不该碰用户显式停掉的旧服务。
	newNames []string

	stopping bool
	done     chan struct{}
}

func newSdSupervisor(l Layout, out io.Writer) *sdSupervisor {
	return &sdSupervisor{
		layout:  l,
		out:     out,
		baseEnv: baseEnv(l),
		procs:   make(map[string]*sdProc),
		bootAt:  time.Now(),
		done:    make(chan struct{}),
	}
}

// ---- 入口：arun init 的 systemd 分支 ----

func runSdInit(l Layout) error {
	l.ensureRuntimeDirs()
	s := newSdSupervisor(l, os.Stderr)
	ln, err := listenCtl(l, ModeSystemd)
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
	go s.janitor()
	go s.rescanLoop() // 周期重扫：容器里后装的单元不用重启 arun 也会被发现
	go serveCtl(ln, s)

	sigs := make(chan os.Signal, 4)
	signal.Notify(sigs, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	s.say(msg(kSdSupervising, len(s.List())))
	s.StartAll()

	for sig := range sigs {
		switch sig {
		case syscall.SIGHUP:
			for _, w := range s.Reload() {
				s.say(msg(kSkipPrefix, w))
			}
			s.StartAll()
		default:
			s.logf(msg(kGotSignal, sig))
			s.Shutdown()
			_ = ln.Close()
			_ = os.Remove(l.ctlSockFor(ModeSystemd))
			return nil
		}
	}
	return nil
}

// ---- 加载 ----

// Reload 重新扫描单元文件。只增不删：删掉的单元继续跑（与 runit 同一原则）。
func (s *sdSupervisor) Reload() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reloadLocked()
}

// reloadLocked 重新扫描磁盘并把新发现的单元合并进 procs。
// 调用方必须已持有 s.mu。supervisor 启动后新装的单元（如 apache2）
// 会在这里被补进内存表，供 resolveUnit 的磁盘回退使用。
func (s *sdSupervisor) reloadLocked() []string {
	units, warn := loadUnits(s.layout)
	for _, u := range units {
		if p, ok := s.procs[u.Name]; ok {
			p.unit = u
			if u.Kind == "timer" && p.state == sdWaiting {
				p.nextFire = s.nextTimerFireLocked(p) // 改了 schedule 就地重排
			}
			continue
		}
		s.procs[u.Name] = &sdProc{unit: u, state: sdInactive}
		s.newNames = append(s.newNames, u.Name)
	}
	s.order = make([]string, 0, len(units))
	for _, u := range units {
		s.order = append(s.order, u.Name)
	}
	// Persistent 追跑要等全部 proc 建好（要看目标服务在不在跑）
	for _, u := range units {
		if u.Kind != "timer" || !u.Persistent {
			continue
		}
		p := s.procs[u.Name]
		if p.caughtUp || p.state != sdInactive {
			continue
		}
		specs, _ := parseTimerCalendars(u)
		if len(specs) == 0 {
			continue
		}
		now := time.Now()
		for _, sp := range specs {
			if _, ok := sp.prevBefore(now, time.Local); ok {
				if tp, ok2 := s.procs[serviceNameOf(u.Name)]; !ok2 || tp.state != sdActive {
					p.nextFire = now
					p.caughtUp = true
				}
				break
			}
		}
	}
	return warn
}

// ---- 单元名解析 ----

// resolveUnit 把用户输入的名字解析成 procs 里真实存在的单元键。
// 对齐 systemctl 的三个行为：
//
//  1. 后缀补全：`systemctl start sshd` 会自动试 sshd.service / sshd.socket / sshd.timer，
//     输入不带后缀时也一样逐个试，命中一个就返回它。
//  2. 模板实例化：`sshd@0` 这种「模板 + 实例」写法，会把 sshd@.service 模板
//     实例化成 sshd@0.service（%i 展开成 0）。实例单元动态创建，不落盘。
//  3. 相近提示：都找不到时列出候选（如 sshd-keygen.service、sshd@.service），
//     而不是干巴巴一句「没有」——模板单元尤其容易让人困惑。
func (s *sdSupervisor) resolveUnit(name string) (string, error) {
	key, err := s.matchUnitLocked(name)
	if err != nil || key != "" {
		return key, err
	}
	// 磁盘回退：内存表没有 → 重新扫一遍磁盘，把 supervisor 启动后新装的
	// 单元（如 apache2）补进 procs 再匹配一次。这样新装服务无需先 reload
	// 就能被 start/stop 管理。
	s.reloadLocked()
	key, err = s.matchUnitLocked(name)
	if err != nil || key != "" {
		return key, err
	}
	// 相近建议：前缀或包含匹配，模板单元也列出来（提醒它需要实例名）
	var cand []string
	for k := range s.procs {
		if strings.HasPrefix(k, name) || strings.Contains(k, name) {
			cand = append(cand, k)
		}
	}
	if len(cand) > 0 {
		sort.Strings(cand)
		return "", newErr(codeUnitSuggest, name, strings.Join(cand, ", "))
	}
	return "", newErr(codeNoService, name)
}

// matchUnitLocked 在 procs 里按 systemctl 语义找单元：精确 → 后缀补全 → 模板实例化。
// 调用方必须已持有 s.mu。
func (s *sdSupervisor) matchUnitLocked(name string) (string, error) {
	// 精确命中
	if _, ok := s.procs[name]; ok {
		return name, nil
	}
	// 后缀补全：service / socket / timer，与 systemctl 的单元名解析一致
	if !strings.Contains(name, ".") {
		for _, suf := range []string{".service", ".socket", ".timer"} {
			if _, ok := s.procs[name+suf]; ok {
				return name + suf, nil
			}
		}
	}
	// 模板实例化：base@inst → base@inst.service（用 base@.service 模板）
	if at := strings.Index(name, "@"); at > 0 {
		base, inst := name[:at], name[at+1:]
		if inst != "" {
			full := base + "@" + inst + ".service"
			if _, ok := s.procs[full]; ok {
				return full, nil
			}
			tplName := base + "@.service"
			if tpl, ok := s.procs[tplName]; ok {
				u, err := parseUnitFile(s.layout, full, tpl.unit.Path)
				if err != nil {
					return "", err
				}
				s.procs[full] = &sdProc{unit: u, state: sdInactive}
				return full, nil
			}
		}
	}
	return "", nil
}

// ---- 启停 ----

// Start 起一个单元。service → 起进程；socket → 握监听等连接；timer → 排班。
// 已在对应激活态时幂等返回（systemctl start 的语义）。
func (s *sdSupervisor) Start(name string) error {
	s.mu.Lock()
	key, err := s.resolveUnit(name)
	if err != nil {
		s.mu.Unlock()
		return err
	}
	p, ok := s.procs[key]
	if !ok {
		s.mu.Unlock()
		return newErr(codeNoService, name)
	}
	if p.busy {
		s.mu.Unlock()
		return nil
	}
	switch p.unit.Kind {
	case "socket":
		defer s.mu.Unlock()
		if p.state == sdWaiting {
			return nil
		}
		return s.armSocketLocked(p)
	case "timer":
		defer s.mu.Unlock()
		if p.state == sdWaiting {
			return nil
		}
		p.state = sdWaiting
		p.startedAt = time.Now() // OnActiveSec 的锚点
		p.caughtUp = true
		p.nextFire = s.nextTimerFireLocked(p)
		if !p.nextFire.IsZero() {
			s.say(msg(kTimerScheduled, p.unit.Name, p.nextFire.Format("2006-01-02 15:04:05")))
		}
		return nil
	default:
		if p.state == sdActive {
			s.mu.Unlock()
			return nil
		}
		p.busy = true
		s.mu.Unlock()
		err := s.startService(p)
		s.mu.Lock()
		p.busy = false
		s.mu.Unlock()
		return err
	}
}

// prepareRuntimeDir 按单元的 RuntimeDirectory 声明建 /run/<名> 目录。
// systemd 的语义：RuntimeDirectory=sshd → /run/sshd（0755 root），
// RuntimeDirectoryMode 可覆盖权限。容器 /run 是 tmpfs 每次清空，
// 不建的话 sshd 这类服务直接报 Missing privilege separation directory。
// 多个名字用空格分隔（RuntimeDirectory=a b → /run/a /run/b）。建失败不致命，
// 记到日志继续，服务自己启动时才知道缺不缺。
func (s *sdSupervisor) prepareRuntimeDir(u *Unit) {
	if u.RuntimeDirectory == "" {
		return
	}
	mode := os.FileMode(0o755)
	if u.RuntimeDirectoryMode != "" {
		if m, err := strconv.ParseUint(u.RuntimeDirectoryMode, 8, 32); err == nil {
			mode = os.FileMode(m)
		}
	}
	for _, name := range strings.Fields(u.RuntimeDirectory) {
		// 用 layout.Root 前缀：运行时 Root="/" 就是 /run/<名>；测试时指到临时目录，不污染真实 /run
		dir := filepath.Join(s.layout.Root, "run", name)
		if err := os.MkdirAll(dir, mode); err != nil {
			s.logf("RuntimeDirectory %s: %v", dir, err)
			continue
		}
		_ = os.Chmod(dir, mode) // umask 会吃掉写位，显式保证
	}
}

// startService 走完整启动流程：RuntimeDirectory → ExecStartPre → 主进程 → ExecStartPost。
func (s *sdSupervisor) startService(p *sdProc) error {
	u := p.unit
	// RuntimeDirectory：systemd 会在启动前把 /run/<名> 建好（容器 /run 是 tmpfs，
	// 每次启动清空），sshd 这类服务没有它直接拒绝启动。默认 0755 root。
	s.prepareRuntimeDir(u)
	for _, pre := range u.ExecStartPre {
		if err := s.runAuxCmd(pre, u); err != nil {
			return s.failStart(p, fmt.Errorf("ExecStartPre: %w", err))
		}
	}
	if u.ServiceType == "oneshot" {
		return s.runOneshot(p)
	}
	if u.ServiceType == "forking" {
		s.say(msg(kForkingNote, u.Name))
	}
	if err := s.spawnService(p); err != nil {
		return s.failStart(p, err)
	}
	for _, post := range u.ExecStartPost {
		if err := s.runAuxCmd(post, u); err != nil {
			s.logf("ExecStartPost for %s failed: %v", u.Name, err)
		}
	}
	return nil
}

// spawnService 起受监督的主进程（Type=simple/exec/idle/forking 的父进程）。
func (s *sdSupervisor) spawnService(p *sdProc) error {
	u := p.unit
	args := splitSystemdArgs(u.ExecStart)
	if len(args) == 0 {
		return fmt.Errorf("%s: ExecStart is empty", u.Name)
	}
	env := mergeEnv(s.baseEnv, expandEnvFiles(u.EnvironmentFiles))
	env = mergeEnv(env, u.Environment)
	// $VAR 展开在拆参之后做，且要在 env 定型后（EnvironmentFile/Environment 都并入）
	args = expandExecArgs(args, env)
	if len(args) == 0 {
		return fmt.Errorf("%s: ExecStart 展开后为空", u.Name)
	}
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = "/"
	if u.WorkingDirectory != "" {
		cmd.Dir = u.WorkingDirectory
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if u.User != "" {
		if currentUID() != 0 {
			return newErr(codeNeedRoot, u.Name, u.User, strconv.Itoa(currentUID()))
		}
		ra, uerr := lookupUser(u.User)
		if uerr != nil {
			return newErr(codeBadUser, u.Name, u.User)
		}
		cmd.SysProcAttr.Credential = ra.credential()
		env = mergeEnv(env, ra.env())
	}
	// 配套 socket 单元已 armed：把监听 fd 交给服务（sd_listen_fds 约定，fd 从 3 起）
	if sock := s.socketFor(u.Name); sock != nil && sock.act != nil {
		files, ferr := sock.act.listenFiles()
		if ferr != nil {
			return fmt.Errorf("take over listen fd: %w", ferr)
		}
		cmd.ExtraFiles = files
		names := make([]string, 0, len(files))
		for i := range files {
			names = append(names, fmt.Sprintf("%s-fd%d", u.Name, i))
		}
		env = mergeEnv(env, []string{
			"LISTEN_FDS=" + strconv.Itoa(len(files)),
			"LISTEN_FDNAMES=" + strings.Join(names, ":"),
			"ARUN_LISTEN_FDS=" + strconv.Itoa(len(files)),
			"ARUN_LISTEN_FD_START=3",
		})
	}
	cmd.Env = env
	w := newLogWriter(s.layout.logPath(u.Name), defaultLogMaxKB, defaultLogKeep)
	if err := w.open(); err != nil {
		return err
	}
	cmd.Stdout = &lockedWriter{w: w}
	cmd.Stderr = &lockedWriter{w: w}
	w.note("starting " + strings.Join(args, " "))
	if err := cmd.Start(); err != nil {
		w.note("start failed: " + err.Error())
		w.close()
		return fmt.Errorf("exec %s: %w", args[0], err)
	}
	s.mu.Lock()
	p.cmd, p.pid, p.pgid, p.log = cmd, cmd.Process.Pid, cmd.Process.Pid, w
	p.state, p.startedAt, p.lastStart, p.lastErr, p.nextRetry = sdActive, time.Now(), time.Now(), "", time.Time{}
	p.waitDone = make(chan struct{})
	wd := p.waitDone // 每个 watch 拿自己的通道：restart 会换新通道，旧 watch 不能去关新的
	s.mu.Unlock()
	s.say(msg(kStartOK, u.Name, cmd.Process.Pid))
	go s.watch(p, cmd, w, wd)
	return nil
}

// watch 等进程退出。Type=forking 的父进程退出是 daemon 化，不是服务退出。
// cmd.Wait 只有这里调用；stop 那边靠 wd 等收尾，不会并发 Wait。
func (s *sdSupervisor) watch(p *sdProc, cmd *exec.Cmd, w *logWriter, wd chan struct{}) {
	werr := cmd.Wait()
	defer close(wd)
	if p.unit.ServiceType == "forking" {
		s.daemonized(p, cmd, werr, w)
		return
	}
	code, sig := exitOf(werr)
	s.handleExit(p, code, sig, w, cmd)
}

// handleExit 统一处理「进程没了」：记退出码，按 Restart 策略决定是否再拉。
// cmd 是本次退出的那个进程；forking 的 daemon 没有 cmd（传 nil，永远走崩溃决策）。
// 普通服务用 `p.cmd != cmd` 判断「是不是被显式停掉/已被新进程替换」：
// stop 会先把 p.cmd 置 nil，restart 会换成新进程，这两种情况都不该再拉。
func (s *sdSupervisor) handleExit(p *sdProc, code int, sig syscall.Signal, w *logWriter, cmd *exec.Cmd) {
	s.mu.Lock()
	if cmd != nil && (s.stopping || p.cmd != cmd) {
		// 被显式停掉，或已被更新的进程替换：这次退出是旧实例的收尾
		p.lastCode, p.lastSig = code, sig
		if p.log == w {
			p.log = nil
		}
		if w != nil {
			w.note(fmt.Sprintf("stopped code=%d signal=%s", code, sigName(sig)))
		}
		s.mu.Unlock()
		if w != nil {
			w.close()
		}
		return
	}
	p.exits++
	p.lastCode, p.lastSig = code, sig
	p.cmd, p.pid, p.pgid, p.log = nil, 0, 0, nil
	clean := code == 0 && sig == 0
	if sdWantRestart(p.unit.Restart, code, sig) {
		delay := p.unit.RestartSec
		if delay < 100*time.Millisecond {
			delay = 100 * time.Millisecond
		}
		if time.Since(p.startedAt) >= stableAfter {
			p.exits = 1
		}
		p.state, p.nextRetry = sdFailed, time.Now().Add(delay)
		if w != nil {
			w.note(fmt.Sprintf("exited code=%d signal=%s, restarting after %s (attempt %d)",
				code, sigName(sig), delay, p.exits))
		}
		s.mu.Unlock()
		if w != nil {
			w.close()
		}
		s.say(msg(kCrashRetry, p.unit.Name, code, sigSuffix(sig), delay))
		return
	}
	if clean {
		p.state = sdInactive
	} else {
		p.state = sdFailed
	}
	p.nextRetry = time.Time{}
	if w != nil {
		w.note(fmt.Sprintf("exited code=%d signal=%s", code, sigName(sig)))
	}
	s.mu.Unlock()
	if w != nil {
		w.close()
	}
	s.say(msg(kExitedNoRetry, p.unit.Name, code, p.unit.Restart))
}

// daemonized 处理 forking 服务：父进程退出 = daemon 化完成。
// 有 PIDFile 就盯主进程 pid，没有就盯进程组；父进程非零退出视为启动失败。
func (s *sdSupervisor) daemonized(p *sdProc, cmd *exec.Cmd, werr error, w *logWriter) {
	code, sig := exitOf(werr)
	s.mu.Lock()
	if s.stopping || p.state == sdInactive {
		s.mu.Unlock()
		return
	}
	// 父进程已退出，cmd 不再指向活进程：Stop 必须走进程组分支
	// （否则 waitOrKill 一回来就 KILL，等不到 TERM 的宽限期）
	p.cmd = nil
	pgid := cmd.Process.Pid
	s.mu.Unlock()
	if w != nil {
		w.note(fmt.Sprintf("daemonized (parent exit code=%d signal=%s)", code, sigName(sig)))
	}
	if code != 0 {
		// 父进程失败退出 = 服务没起来：走崩溃决策（cmd 传 nil，forking 没有可看的主进程）
		s.handleExit(p, code, sig, w, nil)
		return
	}
	mainPid := 0
	if p.unit.PIDFile != "" {
		mainPid = s.readPidFile(p.unit.PIDFile)
	}
	if mainPid > 0 {
		s.mu.Lock()
		p.pid, p.state, p.startedAt, p.lastStart = mainPid, sdActive, time.Now(), time.Now()
		s.mu.Unlock()
		s.say(msg(kStartOK, p.unit.Name, mainPid))
		go s.watchDaemon(p, mainPid, 0, w)
		return
	}
	if p.unit.PIDFile != "" {
		// 有 PIDFile 但还没写出来：给 daemon 一点时间，读不到就标 failed
		s.mu.Lock()
		p.state = sdActivating
		s.mu.Unlock()
		go func() {
			time.Sleep(2 * time.Second)
			if mp := s.readPidFile(p.unit.PIDFile); mp > 0 {
				s.mu.Lock()
				p.pid, p.state, p.startedAt, p.lastStart = mp, sdActive, time.Now(), time.Now()
				s.mu.Unlock()
				s.say(msg(kStartOK, p.unit.Name, mp))
				s.watchDaemon(p, mp, 0, w)
				return
			}
			s.mu.Lock()
			p.state, p.lastErr = sdFailed, "no pidfile after daemonize"
			s.mu.Unlock()
			if w != nil {
				w.note("failed: no pidfile after daemonize")
				w.close()
			}
		}()
		return
	}
	// 没有 PIDFile：盯整个进程组
	s.mu.Lock()
	p.state, p.startedAt, p.lastStart = sdActive, time.Now(), time.Now()
	s.mu.Unlock()
	s.say(msg(kStartOK, p.unit.Name, pgid))
	go s.watchDaemon(p, 0, pgid, w)
}

// watchDaemon 盯 forking 服务的主进程：mainPid>0 盯 pid，否则盯进程组 pgid。
func (s *sdSupervisor) watchDaemon(p *sdProc, mainPid, pgid int, w *logWriter) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for range tick.C {
		s.mu.Lock()
		stopping := s.stopping || p.state == sdInactive
		s.mu.Unlock()
		if stopping {
			if w != nil {
				w.note("daemon stopped")
				w.close()
			}
			return
		}
		if mainPid > 0 {
			if !pidAlive(mainPid) {
				s.handleExit(p, 0, 0, w, nil)
				return
			}
		} else if !pgidAlive(pgid) {
			s.handleExit(p, 0, 0, w, nil)
			return
		}
	}
}

func pidAlive(pid int) bool {
	return syscall.Kill(pid, 0) == nil
}

// pgidAlive 扫 /proc 看进程组里还有没有活口。
func pgidAlive(pgid int) bool {
	if pgid <= 0 {
		return false
	}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return true // 读不到 /proc 就当作还活着，别误判成挂了
	}
	for _, e := range entries {
		if _, err := strconv.Atoi(e.Name()); err != nil {
			continue
		}
		b, err := os.ReadFile("/proc/" + e.Name() + "/stat")
		if err != nil {
			continue
		}
		if pgrpOfStat(b) == pgid {
			return true
		}
	}
	return false
}

// pgrpOfStat 从 /proc/<pid>/stat 里取出进程组号。
func pgrpOfStat(stat []byte) int {
	i := strings.LastIndexByte(string(stat), ')')
	if i < 0 {
		return -1
	}
	fields := strings.Fields(string(stat[i+1:]))
	if len(fields) < 3 {
		return -1
	}
	n, err := strconv.Atoi(fields[2])
	if err != nil {
		return -1
	}
	return n
}

func (s *sdSupervisor) readPidFile(path string) int {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		return 0
	}
	return n
}

// runOneshot 跑 Type=oneshot：阻塞等结束，退出码决定成败。
// RemainAfterExit=yes 时成功后保持 active，否则回 inactive（systemd 语义）。
func (s *sdSupervisor) runOneshot(p *sdProc) error {
	u := p.unit
	args := splitSystemdArgs(u.ExecStart)
	if len(args) == 0 {
		return s.failStart(p, fmt.Errorf("%s: ExecStart is empty", u.Name))
	}
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = "/"
	if u.WorkingDirectory != "" {
		cmd.Dir = u.WorkingDirectory
	}
	env := mergeEnv(s.baseEnv, expandEnvFiles(u.EnvironmentFiles))
	env = mergeEnv(env, u.Environment)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if u.User != "" {
		if currentUID() != 0 {
			return s.failStart(p, newErr(codeNeedRoot, u.Name, u.User, strconv.Itoa(currentUID())))
		}
		if ra, err := lookupUser(u.User); err == nil {
			cmd.SysProcAttr.Credential = ra.credential()
			env = mergeEnv(env, ra.env())
		}
	}
	cmd.Env = env
	w := newLogWriter(s.layout.logPath(u.Name), defaultLogMaxKB, defaultLogKeep)
	if err := w.open(); err != nil {
		return s.failStart(p, err)
	}
	cmd.Stdout, cmd.Stderr = &lockedWriter{w: w}, &lockedWriter{w: w}
	w.note("oneshot: " + strings.Join(args, " "))
	err := cmd.Run()
	code, sig := exitOf(err)
	w.note(fmt.Sprintf("oneshot exit code=%d signal=%s", code, sigName(sig)))
	w.close()
	s.mu.Lock()
	p.exits++
	p.lastCode, p.lastSig = code, sig
	if err != nil {
		p.state = sdFailed
		p.lastErr = err.Error()
		s.mu.Unlock()
		return fmt.Errorf("oneshot %s: %w", u.Name, err)
	}
	if u.RemainAfterExit {
		p.state, p.startedAt = sdActive, time.Now()
	} else {
		p.state = sdInactive
	}
	s.mu.Unlock()
	return nil
}

// Stop 停一个单元：service → ExecStop + 按 KillMode 发信号；socket → 关监听；timer → 撤班。
func (s *sdSupervisor) Stop(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key, err := s.resolveUnit(name)
	if err != nil {
		return err
	}
	p, ok := s.procs[key]
	if !ok {
		return newErr(codeNoService, name)
	}
	switch p.unit.Kind {
	case "socket":
		if p.act != nil {
			p.act.close()
			p.act = nil
		}
		p.state = sdInactive
		s.say(msg(kStoppedBy, name))
		return nil
	case "timer":
		p.state = sdInactive
		p.nextFire = time.Time{}
		s.say(msg(kStoppedBy, name))
		return nil
	}
	if p.state != sdActive && p.state != sdFailed {
		return nil // 幂等
	}
	s.stopServiceLocked(p)
	return nil
}

// stopServiceLocked 真正停一个服务：ExecStop → TERM → TimeoutStopSec → KILL。
func (s *sdSupervisor) stopServiceLocked(p *sdProc) {
	p.state = sdInactive
	p.nextRetry = time.Time{}
	u := p.unit
	pid, cmd, w, pgid := p.pid, p.cmd, p.log, p.pgid
	waitDone := p.waitDone
	p.pid, p.cmd, p.pgid, p.waitDone = 0, nil, 0, nil
	if w != nil {
		w.note("stopping")
	}
	if u.ExecStop != "" {
		if err := s.runAuxCmd(u.ExecStop, u); err != nil {
			s.logf("ExecStop for %s failed: %v", u.Name, err)
			if w != nil {
				w.note("ExecStop failed: " + err.Error())
			}
		}
	}
	if cmd != nil && pid > 0 {
		// 等 watch 收尾（waitDone），不自己调 cmd.Wait：两个并发 Wait 是数据竞争
		go func() {
			stopWithKillMode(waitDone, pid, u.TimeoutStopSec, u.KillMode)
			if w != nil {
				w.note("stopped")
			}
		}()
	} else if pgid > 0 {
		// forking 服务：父进程已走，只能按进程组发信号
		go func() {
			signalGroup(pgid, syscall.SIGTERM)
			time.Sleep(u.TimeoutStopSec)
			signalGroup(pgid, syscall.SIGKILL)
			if w != nil {
				w.note("stopped")
			}
		}()
	}
	if w != nil {
		p.log = nil
	}
	s.say(msg(kStoppedBy, u.Name))
}

// stopWithKillMode 按 systemd 的 KillMode 停进程：
// control-group（默认）TERM/KILL 整组；process 只动主进程；mixed TERM 主进程、KILL 整组。
// waitDone 由 watch 在收尾时关闭：TERM 之后等它，宽限期到还没结束就 KILL，再等它。
func stopWithKillMode(waitDone chan struct{}, pid int, grace time.Duration, mode string) {
	group := func(sig syscall.Signal) { signalGroup(pid, sig) }
	main := func(sig syscall.Signal) { _ = syscall.Kill(pid, sig) }
	var term, kill func(syscall.Signal)
	switch mode {
	case "process":
		term, kill = main, main
	case "mixed":
		term, kill = main, group
	default:
		term, kill = group, group
	}
	term(syscall.SIGTERM)
	if waitDone == nil {
		return
	}
	select {
	case <-waitDone:
	case <-time.After(grace):
		kill(syscall.SIGKILL)
		<-waitDone
	}
}

// Restart 先停再起，等旧的真正落地（否则新进程会和将死未死的旧进程抢端口）。
func (s *sdSupervisor) Restart(name string) error {
	if err := s.Stop(name); err != nil {
		return err
	}
	s.mu.Lock()
	key, err := s.resolveUnit(name)
	if err != nil {
		s.mu.Unlock()
		return err
	}
	p := s.procs[key]
	s.mu.Unlock()
	if p == nil {
		return newErr(codeNoService, name)
	}
	if p.unit.Kind == "socket" || p.unit.Kind == "timer" {
		return s.Start(name)
	}
	deadline := time.Now().Add(p.unit.TimeoutStopSec + 2*time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		running := p.state == sdActive
		cmd := p.cmd
		s.mu.Unlock()
		if cmd != nil && running {
			break
		}
		if cmd == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	return s.Start(name)
}

// ---- enable / disable（symlink 管理，systemd 原生行为） ----

func (s *sdSupervisor) SetEnabled(name string, on bool) error {
	s.mu.Lock()
	key, err := s.resolveUnit(name)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	p, ok := s.procs[key]
	if !ok {
		return newErr(codeNoService, name)
	}
	u := p.unit
	base := s.layout.systemdWantsDir()
	if on {
		targets := u.WantedBy
		if len(targets) == 0 {
			targets = []string{"multi-user.target"}
		}
		for _, t := range targets {
			dir := filepath.Join(base, t+".wants")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return err
			}
			link := filepath.Join(dir, u.Name)
			if _, err := os.Lstat(link); os.IsNotExist(err) {
				if err := os.Symlink(u.Path, link); err != nil {
					return err
				}
			}
		}
	} else {
		targets := append(append([]string{}, u.WantedBy...), u.RequiredBy...)
		for _, t := range targets {
			_ = os.Remove(filepath.Join(base, t+".wants", u.Name))
			_ = os.Remove(filepath.Join(base, t+".requires", u.Name))
		}
		_ = os.Remove(filepath.Join(base, "multi-user.target.wants", u.Name))
	}
	for _, w := range s.Reload() {
		s.say(msg(kSkipPrefix, w))
	}
	return nil
}

// ---- 开机与定时 ----

// StartAll 按 systemd 的开机直觉拉起 enabled 的单元：socket 先握监听、timer 先排班、最后 service。
func (s *sdSupervisor) StartAll() {
	s.mu.Lock()
	names := append([]string(nil), s.order...)
	s.mu.Unlock()
	for _, kind := range []string{"socket", "timer", "service"} {
		for _, n := range names {
			s.mu.Lock()
			var goStart bool
			if p, ok := s.procs[n]; ok {
				// 静态单元（没有 [Install]）也当 enabled：容器里没人去 enable，写了就是想跑
				goStart = p.unit.Kind == kind && p.unit.Enabled && p.state == sdInactive && !p.busy
			}
			s.mu.Unlock()
			if goStart {
				if err := s.Start(n); err != nil {
					s.logf("%s: %v", n, err)
				}
			}
		}
	}
}

// takeNewNames 取走最近一次 Reload 里新发现的单元名并清空记录。
// 周期扫描据此只拉起新增的单元，不碰用户显式停掉的旧服务。
func (s *sdSupervisor) takeNewNames() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.newNames
	s.newNames = nil
	return out
}

// StartNew 只启动新发现的单元（周期扫描用）。语义与 StartAll 对单个单元一致：
// socket 握监听、timer 排班、service 起进程，静态单元与 [Install] 单元一视同仁。
func (s *sdSupervisor) StartNew(names []string) {
	for _, kind := range []string{"socket", "timer", "service"} {
		for _, n := range names {
			s.mu.Lock()
			var goStart bool
			if p, ok := s.procs[n]; ok {
				goStart = p.unit.Kind == kind && p.unit.Enabled && p.state == sdInactive && !p.busy
			}
			s.mu.Unlock()
			if goStart {
				if err := s.Start(n); err != nil {
					s.logf("%s: %v", n, err)
				}
			}
		}
	}
}

// rescanLoop 周期性重扫单元目录：容器里后来装的服务（如 apt install ssh）不用重启
// arun 就会被发现、拉起或按需建立监听。没有新单元时静默，不重复刷加载警告。
func (s *sdSupervisor) rescanLoop() {
	tick := time.NewTicker(rescanInterval)
	defer tick.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-tick.C:
			warn := s.Reload()
			fresh := s.takeNewNames()
			if len(fresh) == 0 {
				continue
			}
			for _, w := range warn {
				s.say(msg(kSkipPrefix, w))
			}
			for _, n := range fresh {
				s.say(msg(kNewService, n))
			}
			s.StartNew(fresh)
		}
	}
}

// janitor 到点拉起崩溃重试中的服务、触发到点的定时器。
func (s *sdSupervisor) janitor() {
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-tick.C:
			s.mu.Lock()
			var due, timers []string
			for name, p := range s.procs {
				if p.unit.Kind == "service" && p.state == sdFailed && !p.busy &&
					!p.nextRetry.IsZero() && time.Now().After(p.nextRetry) {
					due = append(due, name)
				}
				if p.unit.Kind == "timer" && p.state == sdWaiting && !p.busy &&
					!p.nextFire.IsZero() && time.Now().After(p.nextFire) {
					timers = append(timers, name)
				}
			}
			s.mu.Unlock()
			for _, n := range due {
				if err := s.Start(n); err != nil {
					s.logf("retry %s: %v", n, err)
				}
			}
			for _, n := range timers {
				s.fireTimer(n)
			}
		}
	}
}

// fireTimer 触发一个定时器：拉起配套 service，再重排下次触发。
// 一次性触发（OnBootSec/OnActiveSec/OnStartupSec）发过之后就不再算，
// 剩下 OnCalendar / OnUnitActiveSec 保持周期性。
func (s *sdSupervisor) fireTimer(name string) {
	s.mu.Lock()
	p, ok := s.procs[name]
	if !ok || p.unit.Kind != "timer" || p.state != sdWaiting {
		s.mu.Unlock()
		return
	}
	target := p.unit.TimerUnit
	if target == "" {
		target = serviceNameOf(name)
	}
	p.nextFire = time.Time{}
	p.fired = true
	s.mu.Unlock()
	s.say(msg(kTimerFired, name, target))
	if err := s.Start(target); err != nil {
		s.logf("timer %s: start %s: %v", name, target, err)
	}
	s.mu.Lock()
	if p2, ok := s.procs[name]; ok && p2.state == sdWaiting {
		p2.nextFire = s.nextTimerFireLocked(p2)
	}
	s.mu.Unlock()
}

// nextTimerFireLocked 计算定时器的下一次触发（须持锁）。
// OnCalendar / OnBootSec / OnStartupSec / OnActiveSec / OnUnitActiveSec 取最早者；
// 一次性触发（Boot/Startup/Active）只在第一次发。
func (s *sdSupervisor) nextTimerFireLocked(p *sdProc) time.Time {
	u := p.unit
	now := time.Now()
	var earliest time.Time
	add := func(t time.Time, ok bool) {
		if !ok {
			return
		}
		if earliest.IsZero() || t.Before(earliest) {
			earliest = t
		}
	}
	specs, _ := parseTimerCalendars(u)
	for _, sp := range specs {
		add(sp.nextAfter(now, time.Local))
	}
	if !p.fired {
		if u.OnBootSec > 0 {
			add(s.bootAt.Add(u.OnBootSec), true)
		}
		if u.OnStartupSec > 0 {
			add(s.bootAt.Add(u.OnStartupSec), true)
		}
		if u.OnActiveSec > 0 {
			add(p.startedAt.Add(u.OnActiveSec), true)
		}
	}
	if u.OnUnitActiveSec > 0 {
		if tp, ok := s.procs[serviceNameOf(u.Name)]; ok && !tp.lastStart.IsZero() {
			add(tp.lastStart.Add(u.OnUnitActiveSec), true)
		} else {
			add(now.Add(u.OnUnitActiveSec), true)
		}
	}
	return earliest
}

// ---- 关闭 ----

func (s *sdSupervisor) Shutdown() {
	close(s.done)
	s.mu.Lock()
	s.stopping = true
	names := append([]string(nil), s.order...)
	s.mu.Unlock()
	for _, n := range names {
		if err := s.Stop(n); err != nil {
			s.say(msg(kSupStopFailed, n, err))
		}
	}
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		alive := false
		for _, p := range s.procs {
			if p.cmd != nil || p.pgid > 0 {
				alive = true
			}
		}
		s.mu.Unlock()
		if !alive {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// ---- 查询 ----

func (s *sdSupervisor) List() []Info {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Info, 0, len(s.procs))
	for _, name := range s.order {
		if p, ok := s.procs[name]; ok {
			out = append(out, s.infoLocked(p))
		}
	}
	return out
}

func (s *sdSupervisor) Get(name string) (Info, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key, err := s.resolveUnit(name)
	if err != nil {
		return Info{}, false
	}
	p, ok := s.procs[key]
	if !ok {
		return Info{}, false
	}
	return s.infoLocked(p), true
}

func (s *sdSupervisor) infoLocked(p *sdProc) Info {
	u := p.unit
	i := Info{
		Name: u.Name, State: string(p.state), Pid: p.pid, Exits: p.exits,
		LastCode: p.lastCode, Restart: u.Restart, User: u.User,
		LogPath: s.layout.logPath(u.Name), Down: !u.Enabled,
	}
	if p.lastSig != 0 {
		i.LastSig = sigName(p.lastSig)
	}
	if p.lastErr != "" {
		i.LastError = p.lastErr
	}
	switch u.Kind {
	case "socket":
		i.Listen = u.Listen
	case "timer":
		if !p.nextFire.IsZero() {
			i.NextRetry = "next " + p.nextFire.Format("2006-01-02 15:04:05")
		}
	}
	if p.state == sdActive && !p.startedAt.IsZero() {
		i.Up = humanDur(time.Since(p.startedAt))
	}
	if p.state == sdFailed && !p.nextRetry.IsZero() && time.Now().Before(p.nextRetry) {
		i.NextRetry = time.Until(p.nextRetry).Round(time.Second).String()
	}
	return i
}

func (s *sdSupervisor) logf(format string, a ...any) {
	fmt.Fprintf(s.out, "[arun] "+format+"\n", a...)
}

func (s *sdSupervisor) say(msg string) {
	fmt.Fprintln(s.out, "[arun] "+msg)
}

func (s *sdSupervisor) failStart(p *sdProc, err error) error {
	s.mu.Lock()
	p.state, p.lastErr = sdFailed, err.Error()
	s.mu.Unlock()
	return err
}

// ---- 工具 ----

// socketFor 找某个 service 的配套 socket 单元（须已 armed）。
func (s *sdSupervisor) socketFor(svcName string) *sdProc {
	s.mu.Lock()
	defer s.mu.Unlock()
	base := strings.TrimSuffix(svcName, ".service")
	if p, ok := s.procs[base+".socket"]; ok && p.act != nil {
		return p
	}
	return nil
}

// armSocketLocked 给 socket 单元握监听（须持锁）。systemd 的 socket 是 fd 交接：
// 服务要认 sd_listen_fds；连接到来才拉起配套 service。
func (s *sdSupervisor) armSocketLocked(p *sdProc) error {
	if p.act != nil {
		return nil
	}
	if p.unit.Accept {
		return fmt.Errorf("%s: Accept=yes 暂不支持（arun 只做 fd 交接）", p.unit.Name)
	}
	var specs []listenSpec
	for _, line := range p.unit.Listen {
		sp, err := parseListen(line)
		if err != nil {
			return fmt.Errorf("%s: listen %q: %v", p.unit.Name, line, err)
		}
		specs = append(specs, sp)
	}
	if len(specs) == 0 {
		return fmt.Errorf("%s: socket unit 没有 Listen* 行", p.unit.Name)
	}
	a := newActivation(s, p.unit.Name, "", specs, func() error { return s.Start(serviceNameOf(p.unit.Name)) })
	a.fdMode = true // systemd socket 天然是 fd 交接，不需要 fd: 前缀
	for _, sp := range specs {
		ln, err := openListener(sp)
		if err != nil {
			a.close()
			return fmt.Errorf("%s: listen %s: %v", p.unit.Name, sp.Raw, err)
		}
		a.lis = append(a.lis, ln)
	}
	p.act = a
	p.state = sdWaiting
	go a.loop()
	s.say(msg(kSdSocketWaiting, p.unit.Name, strings.Join(p.unit.Listen, ",")))
	return nil
}

// runAuxCmd 跑一条不常驻的 Exec* 命令（ExecStartPre/Post、ExecStop），阻塞等结束。
func (s *sdSupervisor) runAuxCmd(line string, u *Unit) error {
	args := splitSystemdArgs(line)
	if len(args) == 0 {
		return nil
	}
	env := mergeEnv(s.baseEnv, expandEnvFiles(u.EnvironmentFiles))
	env = mergeEnv(env, u.Environment)
	args = expandExecArgs(args, env)
	if len(args) == 0 {
		return nil
	}
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = "/"
	if u.WorkingDirectory != "" {
		cmd.Dir = u.WorkingDirectory
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if u.User != "" {
		if ra, err := lookupUser(u.User); err == nil {
			cmd.SysProcAttr.Credential = ra.credential()
			env = mergeEnv(env, ra.env())
		}
	}
	cmd.Env = env
	return cmd.Run()
}

// expandEnvFiles 读 EnvironmentFile 指向的文件（- 前缀表示文件缺失不报错）。
func expandEnvFiles(paths []string) []string {
	var out []string
	for _, p := range paths {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if strings.HasPrefix(p, "-") {
			p = strings.TrimSpace(strings.TrimPrefix(p, "-"))
		}
		if !strings.HasPrefix(p, "/") {
			p = "/etc/" + p
		}
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			out = append(out, line)
		}
	}
	return out
}

// sdWantRestart 按 systemd 的 Restart 策略决定这次退出要不要再拉。
func sdWantRestart(policy string, code int, sig syscall.Signal) bool {
	clean := code == 0 && sig == 0
	switch policy {
	case "always":
		return true
	case "on-success":
		return clean
	case "on-failure":
		return !clean
	case "on-abnormal", "on-abort", "on-watchdog":
		return sig != 0
	default: // "no"
		return false
	}
}
