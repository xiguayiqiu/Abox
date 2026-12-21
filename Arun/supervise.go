package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type state string

const (
	stRunning  state = "running"  // 进程在
	stBackoff  state = "backoff"  // 挂了，等退避时间到再拉
	stStopped  state = "stopped"  // 正常停着（显式 stop 或退出后不再拉）
	stDisabled state = "disabled" // 定义里有 down 文件
	stFailed   state = "failed"   // 起都起不来（脚本不可执行、fork 失败）
	stWaiting  state = "waiting"  // 按需拉起：监听已就绪，等第一个连接
)

// stableAfter 之后算「这个服务站住了」：退出计数归零，下次崩了从最短退避重新开始。
// 没有这条，一个跑了两天的服务偶发崩一次会从前几次的退避继续累加。
const stableAfter = 30 * time.Second

// rescanInterval 是周期扫描间隔：容器里后来装的服务（如 apt install ssh）不用重启
// arun 就会被发现。装包后最多等这么久，新服务就被纳入管理并建立监听。
const rescanInterval = 3 * time.Second

// backoffSteps 是连续崩溃的重启间隔；超出最后一级就一直用它，
// 避免起不来的服务把 CPU 打成全速 fork 循环。
var backoffSteps = []time.Duration{time.Second, 2 * time.Second, 5 * time.Second, 10 * time.Second, 30 * time.Second}

// startService 是按需拉起的入口：连接到了才真正 fork 进程。
//
// 复用 Start 是有意的——日志、fd 交接、watch、退避全都走同一条路径；
// 另开一条「激活专用」的启动分支迟早会和正常路径行为不一致。
func (s *Supervisor) startService(name string) error { return s.Start(name) }

// Info 是一个服务的对外视图（ctl / ls / -j 都用它）
type Info struct {
	Name      string   `json:"name"`
	State     string   `json:"state"`
	Pid       int      `json:"pid,omitempty"`
	Up        string   `json:"up,omitempty"`
	Exits     int      `json:"exits"`
	LastCode  int      `json:"last_code"`
	LastSig   string   `json:"last_signal,omitempty"`
	LastError string   `json:"last_error,omitempty"`
	User      string   `json:"user,omitempty"`
	Down      bool     `json:"down,omitempty"`
	Listen    []string `json:"listen,omitempty"`
	NextRetry string   `json:"next_retry,omitempty"`
	Restart   string   `json:"restart"`
	Depends   []string `json:"depends,omitempty"`
	LogPath   string   `json:"log,omitempty"`
}

type proc struct {
	svc       Service
	state     state
	cmd       *exec.Cmd
	pid       int
	startedAt time.Time
	exits     int
	lastCode  int
	lastSig   syscall.Signal
	lastErr   string
	nextRetry time.Time
	log       *logWriter
	// manualOnce = 带着 down 标记被人手动起来的：照常监督，但下次 init 不会自动起
	manualOnce bool
	act        *activation // 非空 = 这个服务是按需拉起的，监听握在 arun 手里
	busy       bool        // 正在 start/stop 中，挡并发重入
	// watchDone 由 watch 在收尾时关闭：stop 等它而不自己调 cmd.Wait，
	// 两个 goroutine 并发 Wait 同一个 exec.Cmd 是数据竞争（runit 版，对齐 systemd）
	watchDone chan struct{}
}

// Supervisor 是常驻的那个进程：持有全部服务状态，接受 ctl 指令。
//
// 子进程一律 Setpgid：停止时按进程组发信号，才不会留下 nginx 那种
// 「master 死了 worker 还在」的半死状态。
type Supervisor struct {
	layout  Layout
	out     io.Writer
	baseEnv []string

	mu    sync.Mutex
	procs map[string]*proc
	order []string

	stopping bool
	done     chan struct{}
}

func newSupervisor(l Layout, out io.Writer) *Supervisor {
	return &Supervisor{
		layout:  l,
		out:     out,
		baseEnv: baseEnv(l),
		procs:   make(map[string]*proc),
		done:    make(chan struct{}),
	}
}

func baseEnv(l Layout) []string {
	// 继承 arun 自己的启动环境：它由 abox 的自启会话拉起，容器登录环境（/etc/environment、
	// profile/rc 导出的变量）要能传到服务进程。旧版在这里重拼一套最小环境，全丢掉了。
	env := append([]string(nil), os.Environ()...)
	// PATH 例外：必须指向容器标准目录。arun 跑在容器里，但它的父进程是
	// 宿主的 abox/终端（PATH 是 Android 的 /system/bin 等，不含 /usr/sbin:/usr/bin），
	// 直接继承会让脚本类服务（如 apache2ctl）找不到 id/mkdir/env，报 code=127。
	env = mergeEnv(env, []string{"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"})
	env = envDefault(env, "HOME", "/root")
	env = envDefault(env, "SHELL", "/bin/sh")
	env = envDefault(env, "ARUN", "1")
	return env
}

// envDefault 只在键不存在时补默认值，不覆盖从父进程继承来的同一变量。
func envDefault(env []string, key, val string) []string {
	for _, kv := range env {
		if k, _, ok := strings.Cut(kv, "="); ok && k == key {
			return env
		}
	}
	return append(env, key+"="+val)
}

// mergeEnv 合并两份环境，extra 覆盖 base 且每个键只保留一个值。
// 服务的 env/用户 HOME/监听 fd 这些都必须真正盖掉继承来的同名变量。
func mergeEnv(base, extra []string) []string {
	out := make([]string, 0, len(base)+len(extra))
	idx := make(map[string]int, len(base)+len(extra))
	put := func(kv string) {
		k, _, ok := strings.Cut(kv, "=")
		if !ok || k == "" {
			return
		}
		if i, seen := idx[k]; seen {
			out[i] = kv
			return
		}
		idx[k] = len(out)
		out = append(out, kv)
	}
	for _, kv := range base {
		put(kv)
	}
	for _, kv := range extra {
		put(kv)
	}
	return out
}

// Reload 重新扫描定义目录。
//
// 只增不删：被删掉定义的服务继续跑（并标注 orphan），因为「rm 了定义就把正在跑的服务杀了」
// 不是 reload 该干的事——`arun rm` 会显式停。改 run 脚本内容也不重启现有服务，
// 那该由人决定（`arun restart`）。
func (s *Supervisor) Reload() []string {
	svcs, warn := loadServices(s.layout)
	ordered, orderWarn := orderServices(svcs)
	warn = append(warn, orderWarn...)

	s.mu.Lock()
	defer s.mu.Unlock()
	keep := make(map[string]bool, len(ordered))
	for _, svc := range ordered {
		keep[svc.Name] = true
		if p, ok := s.procs[svc.Name]; ok {
			p.svc = svc // 参数改了（restart 策略、timeout、down）就地生效
			if svc.Down && !p.manualOnce {
				if p.state != stDisabled {
					s.stopLocked(p, "down marker")
				}
				// 停用是明确意图：状态要说得出「已停用」，而不是含糊的「已停止」
				if p.state == stStopped {
					p.state = stDisabled
				}
				continue
			}
			// enable 回来之后，按需拉起的服务要重新把监听握起来——
			// 只在「新建 proc」时 arm 的话，disable/enable 一轮之后服务就再也激活不了
			if len(svc.Listen) > 0 && p.act == nil && p.state != stRunning {
				if err := s.armLocked(p); err != nil {
					warn = append(warn, err.Error())
				}
			}
			continue
		}
		p := &proc{svc: svc, state: stStopped}
		if svc.Down {
			p.state = stDisabled
		}
		s.procs[svc.Name] = p
		if len(svc.Listen) > 0 && p.state == stStopped {
			if err := s.armLocked(p); err != nil {
				warn = append(warn, err.Error())
			}
		}
	}
	s.order = make([]string, 0, len(ordered))
	for _, svc := range ordered {
		s.order = append(s.order, svc.Name)
	}
	return warn
}

// armLocked 建监听并交给 accept 循环。Reload 已持锁，这里只标记状态。
func (s *Supervisor) armLocked(p *proc) error {
	if p.act != nil {
		return nil
	}
	if err := s.arm(p); err != nil {
		return err
	}
	go p.act.loop()
	s.say(msg(kWaiting, p.svc.Name, strings.Join(p.svc.Listen, ",")))
	return nil
}

// reloadNew 是周期扫描专用：只把新出现的服务纳入管理，不重扫现有服务。
//
// 与 Reload 的区别：Reload（SIGHUP / 手动 reload）会把「停掉的按需拉起服务」重新握起
// 监听——那是用户明确要求重扫时的语义；周期扫描不该替用户收回「arun stop」的决定，
// 所以只补新增：新服务照常按需拉起（listen 非空就握监听等第一个连接）。
// 返回新纳入的服务名与加载警告。
func (s *Supervisor) reloadNew() (fresh []string, warn []string) {
	svcs, warn := loadServices(s.layout)
	ordered, orderWarn := orderServices(svcs)
	warn = append(warn, orderWarn...)

	s.mu.Lock()
	defer s.mu.Unlock()
	for _, svc := range ordered {
		if _, ok := s.procs[svc.Name]; ok {
			continue
		}
		p := &proc{svc: svc, state: stStopped}
		if svc.Down {
			p.state = stDisabled
		}
		s.procs[svc.Name] = p
		if len(svc.Listen) > 0 && p.state == stStopped {
			if err := s.armLocked(p); err != nil {
				warn = append(warn, err.Error())
			}
		}
		fresh = append(fresh, svc.Name)
	}
	s.order = make([]string, 0, len(ordered))
	for _, svc := range ordered {
		s.order = append(s.order, svc.Name)
	}
	return fresh, warn
}

// StartNew 只拉起新发现的、没被停用的服务（周期扫描用）。
// 与 StartAll 的区别：只处理传入的名字，不会碰用户显式停掉的旧服务。
func (s *Supervisor) StartNew(names []string) {
	for _, n := range names {
		s.mu.Lock()
		p, ok := s.procs[n]
		var state state
		if ok {
			state = p.state
		}
		s.mu.Unlock()
		if !ok {
			continue
		}
		// 等连接/退避/停用的不抢跑（与 StartAll 同一原则）；
		// 已在跑的重进入 Start 会幂等短路
		if state == stBackoff || state == stWaiting || state == stDisabled {
			continue
		}
		if err := s.Start(n); err != nil {
			s.logf("%s: %v", n, err)
		}
	}
}

// rescanLoop 周期性重扫定义目录：容器里后来装的服务（如 apt install ssh）不用重启
// arun 就会被发现、拉起或按需建立监听。没有新服务时静默，不重复刷加载警告。
func (s *Supervisor) rescanLoop() {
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
			s.StartNew(fresh)
		}
	}
}

// StartAll 按依赖顺序拉起所有没被停用的服务。已在跑/在退避/等激活的跳过。
func (s *Supervisor) StartAll() {
	s.mu.Lock()
	names := append([]string(nil), s.order...)
	procs := make([]*proc, 0, len(names))
	for _, n := range names {
		if p, ok := s.procs[n]; ok {
			procs = append(procs, p)
		}
	}
	s.mu.Unlock()
	for _, p := range procs {
		s.mu.Lock()
		state := p.state
		s.mu.Unlock()
		// 退避中的交给 janitor 按点拉起，这里抢跑会把退避抹平；
		// 等激活的服务本来就该由连接来拉起，抢跑等于把按需拉起变成开机自启；
		// 停用（down）是明确意图，不启动也不抱怨一句
		if state == stBackoff || state == stWaiting || state == stDisabled {
			continue
		}
		if err := s.Start(p.svc.Name); err != nil {
			s.logf("%s: %v", p.svc.Name, err)
		}
	}
}

// Start 起一个服务。已在跑就原样返回（幂等：脚本里 `arun start x` 不该因为已在跑而失败退出）
func (s *Supervisor) Start(name string) error {
	s.mu.Lock()
	p, ok := s.procs[name]
	if !ok {
		s.mu.Unlock()
		return newErr(codeNoService, name)
	}
	// down 只管「自动启动」，不拦人的明确动作：`arun start x` 是此刻有人要它跑，
	// 把它一起挡下来只会让人去手改文件（那更容易和 enable/disable 的状态打架）。
	// 这里不改 down 标记——所以下次 arun init 仍然不会自动起它。
	if p.svc.Down {
		p.manualOnce = true
	}
	// 只在「已经在跑」或「正在操作」时短路。backoff 不能算已跑：
	// janitor 就是靠 Start 把到点的服务再拉起来的，一起拦等于自动重启形同虚设。
	if p.state == stRunning || p.busy {
		s.mu.Unlock()
		return nil
	}
	p.busy = true
	svc := p.svc
	s.mu.Unlock()

	w := newLogWriter(s.layout.logPath(name), svc.LogMaxKB, svc.LogKeep)
	if err := w.open(); err != nil {
		s.mu.Lock()
		p.busy, p.state, p.lastErr = false, stFailed, err.Error()
		s.mu.Unlock()
		return fmt.Errorf("open log: %w", err)
	}
	if err := s.spawn(p, svc, w); err != nil {
		w.close()
		s.mu.Lock()
		p.busy, p.state, p.lastErr = false, stFailed, err.Error()
		s.mu.Unlock()
		return err
	}
	s.mu.Lock()
	p.busy = false
	if p.act != nil {
		p.act.markStarted()
	}
	s.mu.Unlock()
	return nil
}

func (s *Supervisor) spawn(p *proc, svc Service, w *logWriter) error {
	cmd := exec.Command(svc.Run)
	cmd.Dir = "/"
	env := mergeEnv(s.baseEnv, svc.Env)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if svc.User != "" {
		// 换身份只有 root 做得到；不是 root 就明确说清，而不是留一句 EPERM 让人猜
		if currentUID() != 0 {
			return newErr(codeNeedRoot, svc.Name, svc.User, strconv.Itoa(currentUID()))
		}
		ra, uerr := lookupUser(svc.User)
		if uerr != nil {
			return newErr(codeBadUser, svc.Name, svc.User)
		}
		cmd.SysProcAttr.Credential = ra.credential()
		env = mergeEnv(env, ra.env())
	}
	if p.act != nil && p.act.fdMode {
		// fd 交接：Go 把 ExtraFiles 从 fd 3 开始放，正是 sd_listen_fds 的起始号。
		// 不设 LISTEN_PID——fork 之后才知道子进程 pid，那时环境变量已经定了。
		// 所以严格认 systemd 的程序请走代理模式。
		files, ferr := p.act.listenFiles()
		if ferr != nil {
			return fmt.Errorf("take over listen fd: %w", ferr)
		}
		cmd.ExtraFiles = files
		env = mergeEnv(env,
			[]string{
				"ARUN_LISTEN_FDS=" + strconv.Itoa(len(files)),
				"ARUN_LISTEN_FD_START=3",
				"LISTEN_FDS=" + strconv.Itoa(len(files)),
			},
		)
	}
	cmd.Env = env
	// 走 io.Writer 而不是直接把 *os.File 交给 exec：后者会复制 fd，轮转 rename 之后
	// 老 fd 还指着上一个文件，日志就写飞了。多一次拷贝换轮转正确。
	cmd.Stdout = &lockedWriter{w: w}
	cmd.Stderr = &lockedWriter{w: w}
	w.note("starting " + svc.Run) // 落盘行：恒为英文
	if err := cmd.Start(); err != nil {
		w.note("start failed: " + err.Error())
		return fmt.Errorf("exec %s: %w", svc.Run, err)
	}
	s.mu.Lock()
	wd := make(chan struct{})
	p.watchDone = wd
	p.cmd, p.pid, p.log, p.state, p.startedAt, p.lastErr = cmd, cmd.Process.Pid, w, stRunning, time.Now(), ""
	s.mu.Unlock()
	s.say(msg(kStartOK, svc.Name, cmd.Process.Pid))
	go s.watch(p, cmd, w, wd)
	return nil
}

// watch 等子进程退出并决定要不要再拉。
func (s *Supervisor) watch(p *proc, cmd *exec.Cmd, w *logWriter, wd chan struct{}) {
	defer close(wd) // stop 侧（waitOrKill）靠它收尾，不自己调 cmd.Wait
	err := cmd.Wait()
	code, sig := exitOf(err)
	uptime := time.Since(p.startedAt)

	s.mu.Lock()
	if s.stopping || p.state == stStopped {
		// 显式停止：把结果记下来就不再拉
		p.state, p.lastCode, p.lastSig = stStopped, code, sig
		w.note(fmt.Sprintf("stopped code=%d signal=%s", code, sigName(sig)))
		s.mu.Unlock()
		w.close()
		s.mu.Lock()
		if p.log == w {
			p.log = nil
		}
		s.mu.Unlock()
		return
	}
	p.exits++
	p.lastCode, p.lastSig = code, sig
	should := wantRestart(p.svc.Restart, code, sig)
	if uptime >= stableAfter {
		p.exits = 1
	}
	if !should {
		p.state = stStopped
		w.note(fmt.Sprintf("exited code=%d signal=%s（restart=%s，不再拉起）", code, sigName(sig), p.svc.Restart))
		p.log = nil
		s.mu.Unlock()
		w.close()
		s.say(msg(kExitedNoRetry, p.svc.Name, code, p.svc.Restart))
		return
	}
	delay := backoffFor(p.exits)
	p.state, p.nextRetry = stBackoff, time.Now().Add(delay)
	w.note(fmt.Sprintf("exited code=%d signal=%s，%s 后重试（第 %d 次）", code, sigName(sig), delay, p.exits))
	p.log = nil
	s.mu.Unlock()
	w.close()
	s.say(msg(kCrashRetry, p.svc.Name, code, sigSuffix(sig), delay))
}

func (s *Supervisor) Stop(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.procs[name]
	if !ok {
		return newErr(codeNoService, name)
	}
	// 人明确说了停，「带 down 手动起过一次」这条例外就作废：
	// 否则下次 reload 会因为 manualOnce 而不敢动它，停掉的服务反而比没停过的更难处理
	p.manualOnce = false
	if p.state != stRunning && p.state != stBackoff {
		return nil // 幂等
	}
	s.stopLocked(p, "arun stop")
	return nil
}

// stopLocked 做真正的停止：清理脚本 → TERM 整组 → 宽限 → KILL 整组。
func (s *Supervisor) stopLocked(p *proc, reason string) {
	p.state = stStopped
	if p.act != nil {
		// 关监听即停止按需拉起：之后的连接归服务自己管
		p.act.close()
		p.act = nil
	}
	svc := p.svc
	pid := p.pid
	cmd := p.cmd
	wd := p.watchDone
	w := p.log
	p.pid, p.cmd, p.watchDone = 0, nil, nil
	if w != nil {
		w.note("stopping (" + reason + ")")
	}
	if svc.Stop != "" {
		stopCmd := exec.Command(svc.Stop)
		stopCmd.Dir = "/"
		stopCmd.Env = mergeEnv(s.baseEnv, svc.Env)
		if err := stopCmd.Run(); err != nil {
			msg := msg(kStopScriptFailed, svc.Name, err)
			fmt.Fprintln(s.out, "[arun] "+msg)
			if w != nil {
				w.note(msg)
			}
		}
	}
	if cmd != nil && pid > 0 {
		go func(wd chan struct{}, pid int, grace time.Duration, w *logWriter) {
			signalGroup(pid, syscall.SIGTERM)
			waitOrKill(wd, pid, grace)
			if w != nil {
				w.note("stopped")
				w.close()
			}
		}(wd, pid, svc.Timeout, w)
	}
	if w != nil {
		p.log = nil
	}
	s.say(msg(kStoppedBy, svc.Name))
}

func (s *Supervisor) Restart(name string) error {
	if err := s.Stop(name); err != nil {
		return err
	}
	s.mu.Lock()
	p := s.procs[name]
	s.mu.Unlock()
	if p == nil {
		return newErr(codeNoService, name)
	}
	// 等 stop 真的落地再起，否则新进程会和大限未到的旧进程抢端口——那是最难查的一种「起不来」
	deadline := time.Now().Add(p.svc.Timeout + 2*time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		running := p.state == stRunning
		cmd := p.cmd
		s.mu.Unlock()
		if cmd != nil && running {
			break // 已经被别处重新起掉了
		}
		if cmd == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	return s.Start(name)
}

// EnableDisable 只管定义里的 down 文件，配合 Reload 生效。
func (s *Supervisor) SetEnabled(name string, on bool) error {
	s.mu.Lock()
	p, ok := s.procs[name]
	s.mu.Unlock()
	if !ok {
		return newErr(codeNoService, name)
	}
	target := filepath.Join(p.svc.Dir, "down")
	if on {
		if err := os.Remove(target); err != nil && !os.IsNotExist(err) {
			return err
		}
	} else if err := os.WriteFile(target, []byte("disabled by arun\n"), 0o644); err != nil {
		return err
	}
	s.Reload()
	s.mu.Lock()
	p.manualOnce = false // 明确 enable/disable 之后，「手动例外」这条理由就作废了
	s.mu.Unlock()
	if !on {
		if err := s.Stop(name); err != nil {
			return err
		}
		s.mu.Lock() // 停完仍是停用态，别让 status 说「stopped」让人以为再 start 就有了
		if p.state == stStopped {
			p.state = stDisabled
		}
		s.mu.Unlock()
		return nil
	}
	// 按需拉起的服务：enable 之后回到「握着监听等连接」，而不是现在就起进程
	if len(p.svc.Listen) > 0 {
		s.mu.Lock()
		needArm := p.act == nil && p.state != stRunning
		s.mu.Unlock()
		if needArm {
			s.mu.Lock()
			err := s.armLocked(p)
			s.mu.Unlock()
			return err
		}
		return nil
	}
	return s.Start(name)
}

// janitor 到点就把退避中的服务再拉起来。用固定 tick 而不是每个服务一个 timer：
// 服务数量小，tick 简单且不会漏（timer 在 Reload 换定义时要重新对齐）。
func (s *Supervisor) janitor() {
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-tick.C:
			s.mu.Lock()
			var due []string
			for name, p := range s.procs {
				if p.state == stBackoff && !p.busy && time.Now().After(p.nextRetry) {
					due = append(due, name)
				}
			}
			s.mu.Unlock()
			for _, name := range due {
				if err := s.Start(name); err != nil {
					s.logf("retry %s: %v", name, err)
				}
			}
		}
	}
}

// Shutdown 停掉全部服务并退出监督循环。
func (s *Supervisor) Shutdown() {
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
	// 给正在收尾的组留出时间，别让容器里留下一堆孤儿
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		alive := false
		for _, p := range s.procs {
			if p.cmd != nil {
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

// List / Get 给 ctl 与渲染用
func (s *Supervisor) List() []Info {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Info, 0, len(s.procs))
	for _, name := range s.order {
		if p, ok := s.procs[name]; ok {
			out = append(out, s.infoLocked(p))
		}
	}
	// 定义被删掉但还在跑的（orphan）也要能看见，否则变成隐形进程
	for name, p := range s.procs {
		if !contains(s.order, name) {
			out = append(out, s.infoLocked(p))
		}
	}
	return out
}

func (s *Supervisor) Get(name string) (Info, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.procs[name]
	if !ok {
		return Info{}, false
	}
	return s.infoLocked(p), true
}

func (s *Supervisor) infoLocked(p *proc) Info {
	i := Info{
		Name: p.svc.Name, State: string(p.state), Pid: p.pid, Exits: p.exits,
		LastCode: p.lastCode, Restart: p.svc.Restart, Depends: p.svc.Depends,
		LastError: p.lastErr, LogPath: s.layout.logPath(p.svc.Name),
		User: p.svc.User, Listen: p.svc.Listen, Down: p.svc.Down,
	}
	if p.lastSig != 0 {
		i.LastSig = sigName(p.lastSig)
	}
	if p.state == stRunning && !p.startedAt.IsZero() {
		i.Up = humanDur(time.Since(p.startedAt))
	}
	if p.state == stBackoff && time.Now().Before(p.nextRetry) {
		i.NextRetry = time.Until(p.nextRetry).Round(time.Second).String()
	}
	return i
}

func (s *Supervisor) logf(format string, a ...any) {
	fmt.Fprintf(s.out, "[arun] "+format+"\n", a...)
}

// say 输出一句已经渲染好的本地化文案。
// 与 logf 分开是因为 i18n 的译文是「已经拼好的串」，当 format 再用一次
// 会让 vet 报非常量格式，也可能被译文里的 % 咬一口。
func (s *Supervisor) say(msg string) {
	fmt.Fprintln(s.out, "[arun] "+msg)
}

// ---- 进程工具 ----

func signalGroup(pid int, sig syscall.Signal) {
	// 负号 = 发给进程组；子进程都是 Setpgid 起的，组号就是它自己的 pid
	_ = syscall.Kill(-pid, sig)
}

// waitOrKill 等子进程退出，超时后 KILL。watchDone 由 watch 在收尾时关闭：
// 这里只等 channel，绝不自己调 cmd.Wait（两个 goroutine 并发 Wait 是数据竞争）。
// wd 为 nil 时退回「睡满宽限期」——没有 watch 兜底就只能按时间估。
func waitOrKill(wd chan struct{}, pid int, grace time.Duration) {
	if wd == nil {
		time.Sleep(grace)
		signalGroup(pid, syscall.SIGKILL)
		return
	}
	select {
	case <-wd:
	case <-time.After(grace):
		signalGroup(pid, syscall.SIGKILL)
		<-wd
	}
}

func exitOf(err error) (int, syscall.Signal) {
	if err == nil {
		return 0, 0
	}
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		return -1, 0
	}
	if st, ok := ee.Sys().(syscall.WaitStatus); ok {
		if st.Signaled() {
			return -1, st.Signal()
		}
		return st.ExitStatus(), 0
	}
	return ee.ExitCode(), 0
}

// sigSuffix 只在真有信号时补一段，否则日志里会留下「code=3 ，」这种怪标点
func sigSuffix(sig syscall.Signal) string {
	if sig == 0 {
		return ""
	}
	return " " + sigName(sig)
}

func sigName(sig syscall.Signal) string {
	if sig == 0 {
		return ""
	}
	if n := sig.String(); n != "" && !strings.HasPrefix(n, "signal") {
		return n
	}
	return strconv.Itoa(int(sig))
}

// wantRestart 按服务的 restart 策略决定这次退出要不要再拉。
func wantRestart(policy string, code int, sig syscall.Signal) bool {
	switch policy {
	case restartAlways:
		return true
	case restartOnFailure:
		return code != 0 || sig != 0
	default:
		return false
	}
}

func backoffFor(exits int) time.Duration {
	if exits <= 0 {
		return backoffSteps[0]
	}
	if exits > len(backoffSteps) {
		return backoffSteps[len(backoffSteps)-1]
	}
	return backoffSteps[exits-1]
}

func humanDur(d time.Duration) string {
	d = d.Round(time.Second)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm%ds", int(d.Minutes()), int(d.Seconds())%60)
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh%dm", int(d.Hours()), int(d.Minutes())%60)
	default:
		return fmt.Sprintf("%dd%dh", int(d.Hours())/24, int(d.Hours())%24)
	}
}

type lockedWriter struct{ w *logWriter }

func (l *lockedWriter) Write(p []byte) (int, error) { l.w.writeOnce(p); return len(p), nil }

func contains(list []string, want string) bool {
	for _, x := range list {
		if x == want {
			return true
		}
	}
	return false
}
