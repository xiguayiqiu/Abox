package daemon

import (
	"abox/internal/i18n"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"abox/internal/audio"
	"abox/internal/environ"
	"abox/internal/passwd"
	"abox/internal/ptyx"
	"abox/internal/shellinit"
	"abox/internal/unbuf"
	"abox/internal/wire"

	"golang.org/x/sys/unix"
)

// maxReplay 是持久会话保留的最近输出字节数，供重新接入时回放。
const maxReplay = 256 << 10

// sessionSpec 描述一次会话的创建参数。
type sessionSpec struct {
	ID      string
	Argv    []string
	Cwd     string
	Env     []string
	Tty     bool
	Cols    int
	Rows    int
	Term    string
	Persist bool
	// LoginEnv 为 true 时把容器启动时抓到的登录环境（/etc/environment 与
	// profile/rc 导出的变量）并进基础环境。交互式 shell 自己会读 profile，
	// 这里保持 false 免得同一套 profile 跑两遍。
	LoginEnv bool
	// EnvFallback 是客户端语言之类的兜底值：容器自己的配置（pamEnv、bootEnvs）
	// 优先，客户端只在容器没配置时生效；Env 才是 -e 给的显式值，压过一切。
	EnvFallback []string
	// User 是这次会话要用的容器账号（enter 的 -u）；空表示用实例默认用户。
	User string
	// acct 是会话实际生效的账号：User 非空时由 newSession 解析出来，
	// 否则沿用实例默认（h.acct）。entryArgs / seedEnv 以它为准。
	acct *passwd.User
	// LogFile 非空时把 stdout/stderr 另抄一份到这个宿主路径：自启会话没有客户端连着，
	// 光靠内存里的回放缓冲，停一次实例就什么都没留下了。
	LogFile string
	// guardFD 非 0 时把该 fd 作为进程隔离通知通道传给 __entry（只在 holder 启用 cgroup 隔离时设置）。
	guardFD int
}

// session 是容器内一个运行中的进程，stdio 由 holder 转发给若干客户端。
type session struct {
	id      string
	argv    []string
	tty     bool
	pid     int
	persist bool
	started time.Time

	h *holder

	pty  *ptyx.Pty
	inW  *os.File // 非 tty 时写子进程 stdin
	outR *os.File // 非 tty 时读 stdout
	errR *os.File
	logf *os.File // LogFile 打开后的落盘句柄

	mu      sync.Mutex
	pumps   sync.WaitGroup
	buf     []byte
	errBuf  []byte
	final   *wire.Event
	clients []*wire.Conn
	closed  bool
	code    int
	signal_ int
	done    chan struct{}
}

// newSession 在容器命名空间里拉起一个进程并接管它的 stdio。
func (h *holder) newSession(spec sessionSpec) (*session, error) {
	if len(spec.Argv) == 0 {
		return nil, errors.New(i18n.T("会话缺少命令", "session is missing a command"))
	}
	// 会话级 -u：覆盖实例默认用户。解析放这里而不是 entryArgs，
	// 失败就能在会话创建时直接报「容器里没有用户 X」，而不是等 exec 时才暴露。
	// 空 User 沿用实例默认（h.acct）。
	if err := h.accountFor(&spec); err != nil {
		return nil, err
	}
	s := &session{
		id: spec.ID, argv: spec.Argv, tty: spec.Tty, persist: spec.Persist,
		started: time.Now(), h: h, done: make(chan struct{}),
	}
	if s.id == "" {
		s.id = "s-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	if err := s.start(spec); err != nil {
		// 半路上失败也要把已经打开的管道与日志句柄收掉，否则每失败一次漏一批 fd。
		s.closeFDs()
		return nil, err
	}
	h.mu.Lock()
	h.sessions[s.id] = s
	h.mu.Unlock()
	go s.watchExit()
	return s, nil
}

// accountFor 定出会话实际生效的账号：User 非空时在容器里查这个人（或数字 uid），
// 否则沿用实例默认（h.acct）。结果写进 spec.acct，供 entryArgs / seedEnv 使用。
func (h *holder) accountFor(spec *sessionSpec) error {
	spec.acct = h.acct
	if spec.User == "" {
		return nil
	}
	u, err := passwd.Lookup(h.rootfs, spec.User)
	if err != nil {
		return err
	}
	spec.acct = u
	return nil
}

// entryArgs 组装 __entry 的参数：chroot 与终端设置都在子进程里完成。
func (h *holder) entryArgs(spec sessionSpec) []string {
	args := []string{h.self, "__entry", "--rootfs", h.rootfs}
	if a := spec.acct; a != nil {
		args = append(args, "--uid", strconv.Itoa(a.UID), "--gid", strconv.Itoa(a.GID),
			"--groups", strings.Join(ints(a.Groups), ","))
	}
	if spec.Cwd != "" {
		args = append(args, "--cwd", spec.Cwd)
	}
	if spec.Tty {
		args = append(args, "--tty")
	}
	if spec.Env != nil {
		for _, kv := range spec.Env {
			args = append(args, "--env", kv)
		}
	}
	if spec.guardFD > 0 {
		args = append(args, "--guard-fd", strconv.Itoa(spec.guardFD))
	}
	args = append(args, "--")
	return append(args, spec.Argv...)
}

func (h *holder) baseEnv(spec sessionSpec) []string {
	env := h.seedEnv(spec)
	// 优先级：身份/终端底线 < 客户端兜底（语言） < /etc/environment < 登录快照 < 显式 env。
	// 容器自己配的 locale 必须能压过 App 终端进程里的 LANG=C.UTF-8，否则用户设的 zh_CN 永远不生效。
	env = overlayEnv(env, spec.EnvFallback)
	env = overlayEnv(env, h.pamEnv)
	if spec.LoginEnv && len(h.bootEnv) > 0 {
		env = overlayEnv(env, h.bootEnv)
	}
	// 交互会话加上 stdout 无缓冲 shim，让 musl 下 vncpasswd 这类无换行提示能及时显示。
	if spec.Tty {
		env = overlayEnv(env, unbuf.PreloadEnvFor(env))
	}
	// 仅当本实例确实装好了 libasound.so.2 包装库时，才预加载并前置其目录；
	// 未装 alsa-lib 的 rootfs（如 rocky）若仍注入 LD_PRELOAD，每条命令都会被
	// ld.so 报 "cannot be preloaded (cannot open shared object file)"。
	if h.audioWrapReady {
		env = overlayEnv(env, audio.PreloadEnvFor(env))
		env = overlayEnv(env, audio.WrapLibraryPathEnv(env))
	}
	// 会话显式给的变量最后盖：`abox exec -e FOO=bar` 就是最终值，LANG 也不例外
	return overlayEnv(env, spec.Env)
}

// seedEnv 是任何会话都有的底线环境：账号、默认 PATH、终端与宿主语言。
// /etc/environment 不在这里，由 baseEnv 按优先级覆盖。
func (h *holder) seedEnv(spec sessionSpec) []string {
	term := spec.Term
	if term == "" {
		term = "xterm-256color"
	}
	home, account := "/root", "root"
	if a := spec.acct; a != nil {
		home, account = a.Home, a.Name
	}
	shell := h.passwdShell(spec.acct)
	if shell == "" {
		shell = h.envShell
	}
	if shell == "" {
		shell = "/bin/sh"
	}
	env := []string{
		"PATH=" + defaultContainerPath,
		"HOME=" + home,
		"USER=" + account,
		"LOGNAME=" + account,
		"SHELL=" + shell,
		"ABOX_AUDIO_ADDR=" + audio.DefaultAddr,
		"SDL_AUDIODRIVER=alsa",
	}
	if spec.Tty {
		env = append(env, "TERM="+term)
	}
	// 语言变量整组带过去（ARUN_LANG / LC_ALL / LC_MESSAGES / LANGUAGE / LANG）：
	// 只传 LANG 的话，容器里 `export LC_ALL=en_US.UTF-8` 这类写法就等于没设
	env = append(env, environ.From(os.Environ())...)
	return env
}

// overlayEnv 合并两份 KEY=VALUE 环境，extra 覆盖 base；每个键只保留一个值。
func overlayEnv(base, extra []string) []string {
	return shellinit.OverlayEnv(base, extra)
}

func (s *session) start(spec sessionSpec) error {
	if spec.LogFile != "" {
		if err := os.MkdirAll(filepath.Dir(spec.LogFile), 0o755); err != nil {
			return i18n.Errorf("建自启日志目录: %w", "failed to create init log directory: %w", err)
		}
		f, err := os.OpenFile(spec.LogFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			return i18n.Errorf("打开自启日志 %s: %w", "failed to open init log %s: %w", spec.LogFile, err)
		}
		s.logf = f
	}
	// cgroup 可用时给会话入口一条通知通道：__entry 装 user_notif 过滤器后把
	// listener fd 交给 holder，之后跨 cgroup 的进程操作由 holder 判定。
	var guardChild *os.File
	if s.h.cgIdentity != nil {
		fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_SEQPACKET|unix.SOCK_CLOEXEC, 0)
		if err != nil {
			i18n.Fprintf(os.Stderr, "abox holder(%s): 创建进程隔离通道失败，会话退回原有行为: %v\n", "abox holder(%s): failed to create process isolation channel, session falls back to original behavior: %v\n", s.h.name, err)
		} else {
			guardChild = os.NewFile(uintptr(fds[1]), "abox-guard")
			go s.h.collectGuardLink(fds[0], s.id)
			spec.guardFD = 3 // cmd.ExtraFiles 的第一个 fd 固定是 3
		}
	}
	defer func() {
		if guardChild != nil {
			_ = guardChild.Close()
		}
	}()
	closeGuardChild := func() {
		if guardChild != nil {
			_ = guardChild.Close()
			guardChild = nil
		}
	}
	args := s.h.entryArgs(spec)
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Env = s.h.baseEnv(spec)
	if guardChild != nil {
		cmd.ExtraFiles = []*os.File{guardChild}
	}
	// 关键：子进程由 holder 克隆出来，天然继承容器的一整套 namespace。

	if spec.Tty {
		p, err := ptyx.Open(spec.Cols, spec.Rows)
		if err != nil {
			return err
		}
		s.pty = p
		cmd.Stdin, cmd.Stdout, cmd.Stderr = p.Slave, p.Slave, p.Slave
		if err := cmd.Start(); err != nil {
			p.Close()
			return err
		}
		closeGuardChild()
		s.pid = cmd.Process.Pid
		cmd.Process.Release()
		_ = p.CloseSlave()
		s.pumps.Add(1) // holder 不再持有从端，子进程退出后 master 才会 EOF
		go s.pumpPty()
		return nil
	}

	inR, inW, err := os.Pipe()
	if err != nil {
		return err
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		return err
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		return err
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = inR, outW, errW
	if err := cmd.Start(); err != nil {
		inR.Close()
		inW.Close()
		outR.Close()
		outW.Close()
		errR.Close()
		errW.Close()
		return err
	}
	closeGuardChild()
	s.pid = cmd.Process.Pid
	s.inW, s.outR, s.errR = inW, outR, errR
	cmd.Process.Release()
	for _, f := range []*os.File{inR, outW, errW} {
		_ = f.Close()
	}
	s.pumps.Add(2)
	go s.pumpPipe(s.outR, wire.FrameStdout)
	go s.pumpPipe(s.errR, wire.FrameStderr)
	return nil
}

// pumpPty 读取伪终端输出，缓冲并广播；子进程全部退出后 master 读返回 EIO。
func (s *session) pumpPty() {
	defer s.pumps.Done()
	buf := make([]byte, 32<<10)
	for {
		n, err := s.pty.Master.Read(buf)
		if n > 0 {
			s.emit(wire.FrameStdout, buf[:n])
		}
		if err != nil {
			if !isTerminalGone(err) {
				s.noteError(err)
			}
			return
		}
	}
}

func (s *session) pumpPipe(r *os.File, t wire.FrameType) {
	defer s.pumps.Done()
	buf := make([]byte, 32<<10)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			s.emit(t, buf[:n])
		}
		if err != nil {
			return
		}
	}
}

// emit 先落缓冲再广播：客户端可能在进程启动后才接上，回放保证不丢输出。
func (s *session) emit(t wire.FrameType, p []byte) {
	s.mu.Lock()
	dst := &s.buf
	if t == wire.FrameStderr {
		dst = &s.errBuf
	}
	*dst = append(*dst, p...)
	if len(*dst) > maxReplay {
		*dst = append((*dst)[:0], (*dst)[len(*dst)-maxReplay:]...)
	}
	clients := append([]*wire.Conn(nil), s.clients...)
	logf := s.logf
	s.mu.Unlock()
	if logf != nil {
		_, _ = logf.Write(p)
	}
	for _, c := range clients {
		_ = c.WriteFrame(t, p)
	}
}

func (s *session) noteError(err error) {
	i18n.Fprintf(os.Stderr, "abox holder: 会话 %s 读取出错: %v\n", "abox holder: error reading session %s: %v\n", s.id, err)
}

// isTerminalGone 判断 pty 是否已无占用者（子进程退出）。
func isTerminalGone(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, unix.EIO) ||
		errors.Is(err, os.ErrClosed) || errors.Is(err, unix.ENXIO)
}

// addClient 接管一个连接：回放历史输出，若进程已结束还要补发退出事件，
// 否则客户端只能等到连接被关而拿不到退出码。
func (s *session) addClient(c *wire.Conn) int {
	s.mu.Lock()
	s.clients = append(s.clients, c)
	replay := append([]byte(nil), s.buf...)
	errReplay := append([]byte(nil), s.errBuf...)
	final := s.final
	s.mu.Unlock()
	if len(replay) > 0 {
		_ = c.WriteFrame(wire.FrameStdout, replay)
	}
	if len(errReplay) > 0 {
		_ = c.WriteFrame(wire.FrameStderr, errReplay)
	}
	if final != nil {
		_ = c.WriteEvent(*final)
	}
	return len(replay)
}

func (s *session) removeClient(c *wire.Conn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, x := range s.clients {
		if x == c {
			s.clients = append(s.clients[:i], s.clients[i+1:]...)
			return
		}
	}
}

func (s *session) buffered() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.buf)
}

// pumpClientInput 转发客户端输入；连接结束只代表分离，不代表会话结束。
func (s *session) pumpClientInput(c *wire.Conn) {
	for {
		if s.finished() {
			// 会话已结束（退出事件已发），不用再读输入。
			return
		}
		t, payload, err := c.ReadFrame()
		if err != nil {
			s.removeClient(c)
			if !s.persist {
				// 非持久会话（exec）没人看输出就没意义了，直接终止。
				s.kill(unix.SIGHUP)
			}
			return
		}
		switch t {
		case wire.FrameStdin:
			s.writeInput(payload)
		case wire.FrameWinch:
			var w wire.Winch
			if json.Unmarshal(payload, &w) == nil {
				_ = s.resize(w.Cols, w.Rows)
			}
		case wire.FrameReq:
			var req wire.Request
			if json.Unmarshal(payload, &req) == nil && req.Op == wire.OpKill {
				// 交互式 shell 对 SIGTERM 是「忽略」（怕被误杀），关终端用的是 HUP。
				s.kill(unix.SIGHUP)
			}
		}
	}
}

// writeInput 转发输入；空帧表示客户端输入结束，给子进程真正的 EOF。
func (s *session) writeInput(p []byte) {
	s.mu.Lock()
	w := s.inW
	s.mu.Unlock()
	if s.tty && s.pty != nil {
		if len(p) > 0 {
			_, _ = s.pty.Master.Write(p)
		}
		return
	}
	if w == nil {
		return
	}
	if len(p) == 0 {
		_ = w.Close()
		s.mu.Lock()
		s.inW = nil
		s.mu.Unlock()
		return
	}
	_, _ = w.Write(p)
}

func (s *session) resize(cols, rows int) error {
	if s.pty != nil {
		return s.pty.Resize(cols, rows)
	}
	return nil
}

func (s *session) kill(sig unix.Signal) {
	if s.pid <= 0 {
		return
	}
	// 只打进程组不够：交互式 shell 开了作业控制，前台命令自己占一个进程组，
	// `sleep 120` 这类会躲过信号变成孤儿。entry 里 setsid 过，会话进程就是组长，
	// 按 session id 扫 /proc 才能把它和子孙一起收掉。
	hit := false
	for _, pid := range s.tree() {
		if unix.Kill(pid, sig) == nil {
			hit = true
		}
	}
	if !hit {
		_ = unix.Kill(-s.pid, sig)
	}
}

// tree 列出这个会话名下的全部进程（含会话进程自己）。
func (s *session) tree() []int {
	leader := s.pid
	out := []int{leader}
	dir, err := os.Open("/proc")
	if err != nil {
		return out
	}
	defer dir.Close()
	names, err := dir.Readdirnames(-1)
	if err != nil {
		return out
	}
	for _, n := range names {
		pid, err := strconv.Atoi(n)
		if err != nil || pid == leader {
			continue
		}
		if fields, ok := procStatFields(pid); ok && len(fields) >= 4 {
			if sid, err := strconv.Atoi(fields[3]); err == nil && sid == leader {
				out = append(out, pid)
			}
		}
	}
	return out
}

// pumpWait 有界等待输出泵收尾。
//
// 子进程一退出就发 exit 事件会把管道里还没读完的输出截掉（客户端收到事件就走）。
// 上限是为了兜住“后台进程继承了同一个管道”这种永远读不完的情况。
const pumpWait = 400 * time.Millisecond

func (s *session) waitPumps() {
	done := make(chan struct{})
	go func() {
		s.pumps.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(pumpWait):
	}
}

// watchExit 等 reaper 报告子进程状态，然后收尾。
func (s *session) watchExit() {
	st := <-s.h.reaper.watch(s.pid)
	s.waitPumps()
	ev := wire.Event{Kind: wire.KindExit, Session: s.id, Code: exitCode(st), Message: exitMessage(st)}
	s.mu.Lock()
	s.code = st.Code
	s.signal_ = int(st.Signal)
	s.closed = true
	s.final = &ev
	clients := append([]*wire.Conn(nil), s.clients...)
	s.mu.Unlock()

	for _, c := range clients {
		_ = c.WriteEvent(ev)
	}
	s.closeFDs()
	s.h.dropSession(s.id)
}

func (s *session) closeFDs() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pty != nil {
		_ = s.pty.Close()
		s.pty = nil
	}
	for _, f := range []*os.File{s.inW, s.outR, s.errR, s.logf} {
		if f != nil {
			_ = f.Close()
		}
	}
	s.inW, s.outR, s.errR, s.logf = nil, nil, nil, nil
}

func (s *session) info() wire.SessionInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	return wire.SessionInfo{
		ID: s.id, Pid: s.pid, Tty: s.tty, Persist: s.persist,
		Command: strings.Join(s.argv, " "), Clients: len(s.clients),
		CreatedAt: s.started, Finished: s.closed, Code: s.code, Buffered: len(s.buf),
	}
}

// ints 把组号列表变成可以拼进参数的字符串列表。
func ints(in []int) []string {
	out := make([]string, 0, len(in))
	for _, v := range in {
		out = append(out, strconv.Itoa(v))
	}
	return out
}

func (s *session) finished() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

// processGone 判断会话进程是否已经不在了（僵尸也算不在）。
//
// holder 判会话结束只靠 SIGCHLD + waitpid 那一条路：那条一旦没走到（信号没来、
// 状态被别处收走），死会话就一直挂在 sessions 里，之后每次 shell 连接都附到它上面——
// 用户看到的就是「按了 Ctrl+D 终端就废了，非得重启实例不可」。
// 这里不只看 kill(pid,0)：没被回收的僵尸进程照样收得到信号 0，
// 而卡住的情形正是「退了但没人收」，所以认 /proc/<pid>/stat 的状态位。
func (s *session) processGone() bool {
	s.mu.Lock()
	pid := s.pid
	s.mu.Unlock()
	if pid <= 0 {
		return false
	}
	if err := unix.Kill(pid, 0); err != nil {
		return errors.Is(err, unix.ESRCH) // 查无此进程；EPERM 那种是还活着
	}
	fields, ok := procStatFields(pid)
	if !ok || len(fields) == 0 {
		return true
	}
	if fields[0] != "Z" {
		return false
	}
	// 僵尸：顺手问一次 reaper。状态其实已经收到的话，正常收尾路径会自己跑完，
	// 巡检就不必插手（abandon 只该用在「信号没来」那种情况）。
	select {
	case <-s.h.reaper.watch(pid):
		return false
	default:
	}
	return true
}

// procStatFields 读 /proc/<pid>/stat 里从状态位开始的那串字段。
// 命令名（第二个字段）可能带空格和括号，所以必须从最后一个 ')' 之后取。
func procStatFields(pid int) ([]string, bool) {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return nil, false
	}
	rest := data[strings.LastIndexByte(string(data), ')')+1:]
	return strings.Fields(string(rest)), true
}

// abandon 把「进程已经没了但没人报退出」的会话收尾：标记结束、关掉 fd、从表里摘掉。
//
// 只由 attach 前的巡检调用；watchExit 自己收到状态时不会走这里（那边已经做过一遍）。
func (s *session) abandon() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.code = 0
	s.final = &wire.Event{Kind: wire.KindExit, Session: s.id}
	clients := append([]*wire.Conn(nil), s.clients...)
	s.mu.Unlock()
	for _, c := range clients {
		_ = c.WriteEvent(*s.final)
	}
	s.closeFDs()
	s.h.dropSession(s.id)
}
