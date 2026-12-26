//go:build linux

package uml

import (
	"abox/internal/i18n"
	"bufio"
	"encoding/json"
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

	"abox/internal/environ"
	"abox/internal/inst"
	"abox/internal/passwd"
	"abox/internal/ptyx"
	"abox/internal/shellinit"
	"abox/internal/unbuf"
	"abox/internal/wire"

	"golang.org/x/sys/unix"
)

// RunGuestInit 在 UML 客户机里以 PID 1 运行。
//
// 默认路径下 abox 自己占着 PID 1，在 GuestMuxDev（/dev/tty9，对应 con2）上按复用
// 通道协议处理 exec / shell / list / kill / resize；con0 留给内核与 shell 控制台。
// 通道复用层为每个客户端分配独立虚拟通道，客户机这一端因此对 abox CLI/App 呈现的
// 是和类 chroot 模式 holder 一样的每连接协议。
//
// 开启原生服务管理器（native-init）时，abox 先拉起一个同二进制的普通守护进程
// （__uml-agent）接管 /dev/tty9，再用 unix.Exec 把发行版 /sbin/init 推上 PID 1：
// exec 不创建新进程，systemd / busybox-openrc / runit-init 直接继承 PID 1，
// 从而 `systemctl status` 不再报 "System has not been booted with systemd as init system"。
func RunGuestInit() error {
	// 客户机代理模式：由 PID 1 在 exec 发行版 init 之前拉起，只服务复用通道。
	if len(os.Args) > 1 && os.Args[1] == GuestAgentArg {
		return serveGuestMux(loadGuestConfig(), true)
	}
	// Go 的 exec.Command 用当前进程的 PATH 找相对命令；UML 内核传下来的宿主持有
	// Android 的 PATH（/system/bin:...），不先切到容器 PATH 会让 `abox exec ls` 这类
	// 命令报 "executable file not found in $PATH"，/etc/profile 里调用 run-parts 也会失败。
	_ = os.Setenv("PATH", shellinit.DefaultPath)
	mountGuestFS()
	cfg := loadGuestConfig()
	setupGuestIdentity(cfg.Hostname)
	setupGuestNetwork(cfg)
	if cfg.NativeInit && len(cfg.Init) == 0 && !cfg.NoInit {
		return execNativeInit(cfg)
	}
	return serveGuestMux(cfg, false)
}

// serveGuestMux 在 GuestMuxDev 上收发复用帧；agent=true 表示 abox 不是 PID 1，
// 不负责自启（发行版原生 init 已接管），只做会话与命令代理。
func serveGuestMux(cfg GuestConfig, agent bool) error {
	resolver := shellinit.Resolver{Rootfs: "/", Shell: cfg.Shell, DefaultUser: cfg.User}
	bootEnv, pamEnv, envShell := loadBootEnv(resolver)
	fd, err := unix.Open(GuestMuxDev, unix.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		return i18n.Errorf("打开 %s 失败: %w", "failed to open %s: %w", GuestMuxDev, err)
	}
	console := os.NewFile(uintptr(fd), GuestMuxDev)
	defer console.Close()
	if err := makeRaw(int(console.Fd())); err != nil {
		i18n.Fprintf(os.Stderr, "abox uml-init: 控制台切换原始模式失败: %v\n", "abox uml-init: failed to set console raw mode: %v\n", err)
	}
	// 同步标记必须在任何帧之前，宿主据此丢弃内核 boot 日志。
	if _, err := io.WriteString(console, GuestReadyMarker+"\n"); err != nil {
		return i18n.Errorf("发送就绪标记失败: %w", "failed to send ready marker: %w", err)
	}
	g := &guest{
		sessions:   make(map[string]*guestSession),
		channels:   make(map[uint32]*guestChannel),
		console:    console,
		newCh:      make(chan *wire.Conn, 16),
		reaper:     newGuestReaper(),
		resolver:   resolver,
		hostname:   cfg.Hostname,
		bootEnv:    bootEnv,
		pamEnv:     pamEnv,
		envShell:   envShell,
		init:       cfg.Init,
		noInit:     cfg.NoInit,
		nativeInit: cfg.NativeInit,
	}
	if agent {
		_ = os.WriteFile(AgentReadyPath, []byte("ready\n"), 0o644)
	} else {
		go g.runInit()
	}
	go g.reaper.run()
	go g.readGuestMux()
	for {
		select {
		case c := <-g.newCh:
			go g.handleConn(c)
		case <-g.done:
			return nil
		}
	}
}

type guestChannel struct {
	mc *muxConn
}

// readGuestMux 是客户机 con0 的单一读 goroutine，按通道号分发帧。
func (g *guest) readGuestMux() {
	r := bufio.NewReader(g.console)
	for {
		f, err := readMuxFrame(r)
		if err != nil {
			g.stop()
			return
		}
		if f.Type == muxTypeClose {
			g.closeChannel(f.Channel)
			continue
		}
		g.chMu.Lock()
		ch := g.channels[f.Channel]
		g.chMu.Unlock()
		if ch == nil {
			mc := newMuxConn(f.Channel, g.console, &g.muxMu)
			ch = &guestChannel{mc: mc}
			g.chMu.Lock()
			g.channels[f.Channel] = ch
			g.chMu.Unlock()
			// deliver 非阻塞，这里可以安全地阻塞投递 handler，避免丢失通道。
			g.newCh <- wire.NewConn(mc)
		}
		if !ch.mc.deliver(f.Payload) {
			g.closeChannel(f.Channel)
		}
	}
}

func (g *guest) closeChannel(id uint32) {
	g.chMu.Lock()
	ch := g.channels[id]
	delete(g.channels, id)
	g.chMu.Unlock()
	if ch != nil {
		ch.mc.closeLocal()
	}
}

// handleConn 处理一个客户端连接的请求（与 holder.handleConn 同构）。
func (g *guest) handleConn(c *wire.Conn) {
	defer c.Close()
	req, err := c.ReadRequest()
	if err != nil {
		_ = c.WriteEvent(wire.Event{Kind: wire.KindError, Message: err.Error()})
		return
	}
	switch req.Op {
	case wire.OpExec:
		g.opExec(c, req)
	case wire.OpShell:
		g.opShell(c, req)
	case wire.OpList:
		g.opList(c)
	case wire.OpKill:
		g.opKill(c, req)
	case wire.OpResize:
		g.opResize(c, req)
	case wire.OpStatus:
		g.opStatus(c)
	case wire.OpStop, "shutdown":
		_ = c.WriteEvent(wire.Event{Kind: wire.KindOK})
		g.stop()
	default:
		_ = c.WriteEvent(wire.Event{Kind: wire.KindError, Message: i18n.T("未知操作 ", "Unknown operation ") + req.Op})
	}
}

// mountGuestFS 在 UML 客户机内准备与类 chroot 模式一致的最小文件系统视图。
//
// /dev 必须盖一份干净的 tmpfs 再重建节点，不能直接沿用 hostfs 里 rootfs 自带的 /dev：
//   - /dev/pts 挂 devpts（不是 tmpfs），否则 ptyx.Open 打开 /dev/ptmx 时内核
//     devpts_ptmx_path 找不到 devpts 挂载会返回 ENODEV（「no such device」）；
//   - /dev/ptmx 必须是指向 pts/ptmx 的符号链接（Unix98 ptmx）。rootfs 里可能带
//     旧式 BSD ptmx 设备节点，对它们做 TIOCGPTN 会得到 EINVAL（「invalid argument」）。
//
// 步骤与 internal/daemon/holder.go 的 prepareFS / mountMinimalDev 对齐。
func mountGuestFS() {
	for _, m := range [][3]string{
		{"proc", "/proc", "proc"},
		{"sysfs", "/sys", "sysfs"},
	} {
		_ = os.MkdirAll(m[1], 0o755)
		_ = unix.Mount(m[0], m[1], m[2], 0, "")
	}
	// 盖住 rootfs 自带的 /dev，避免沿用里面的旧式设备节点与 Android 硬件节点。
	if err := unix.Mount("tmpfs", "/dev", "tmpfs", uintptr(unix.MS_NOSUID), "mode=755"); err != nil {
		i18n.Fprintf(os.Stderr, "abox uml-init: 挂载 /dev 失败: %v\n", "abox uml-init: failed to mount /dev: %v\n", err)
	}
	for _, d := range []string{"/dev/pts", "/dev/shm"} {
		_ = os.MkdirAll(d, 0o755)
	}
	// console 是 UML 客户机的控制台（init 随后要打开 /dev/console），必须重建。
	for _, n := range []struct {
		name         string
		major, minor uint32
		mode         uint32
	}{
		{"null", 1, 3, 0o666},
		{"zero", 1, 5, 0o666},
		{"full", 1, 7, 0o666},
		{"random", 1, 8, 0o666},
		{"urandom", 1, 9, 0o666},
		{"tty", 5, 0, 0o666},
		{"console", 5, 1, 0o600},
		// con9=fd:3,fd:3 对应的 /dev/tty9（4,9；UML console 驱动主设备号是 4），
		// abox 客户机代理独占。
		{"tty9", 4, 9, 0o600},
		// systemd 优先往 /dev/kmsg 写日志；缺失时会回退到 /dev/console（con0）。
		{"kmsg", 1, 11, 0o600},
	} {
		target := "/dev/" + n.name
		if err := unix.Mknod(target, unix.S_IFCHR|n.mode,
			int(unix.Mkdev(n.major, n.minor))); err != nil {
			i18n.Fprintf(os.Stderr, "abox uml-init: 创建设备 /dev/%s 失败: %v\n", "abox uml-init: failed to create device /dev/%s: %v\n", n.name, err)
			continue
		}
		_ = os.Chmod(target, os.FileMode(n.mode))
	}
	if err := unix.Mount("devpts", "/dev/pts", "devpts", 0,
		"mode=620,ptmxmode=0666,newinstance"); err != nil {
		i18n.Fprintf(os.Stderr, "abox uml-init: 挂载 devpts 失败: %v\n", "abox uml-init: failed to mount devpts: %v\n", err)
	}
	_ = unix.Mount("tmpfs", "/dev/shm", "tmpfs",
		uintptr(unix.MS_NOSUID|unix.MS_NODEV), "")
	for name, target := range map[string]string{
		"ptmx":   "pts/ptmx",
		"fd":     "/proc/self/fd",
		"stdin":  "/proc/self/fd/0",
		"stdout": "/proc/self/fd/1",
		"stderr": "/proc/self/fd/2",
	} {
		if err := os.Symlink(target, "/dev/"+name); err != nil {
			i18n.Fprintf(os.Stderr, "abox uml-init: 创建 /dev/%s 失败: %v\n", "abox uml-init: failed to create /dev/%s: %v\n", name, err)
		}
	}
	for _, d := range []string{"/tmp", "/run"} {
		_ = os.MkdirAll(d, 0o755)
		_ = unix.Mount("tmpfs", d, "tmpfs", 0, "mode=1777")
	}
	// 交互提示符无缓冲 shim 落到 /run（tmpfs），不污染 rootfs；见 internal/unbuf。
	if _, err := unbuf.Install("/run"); err != nil {
		i18n.Fprintf(os.Stderr, "abox uml-init: 安装 stdout 无缓冲 shim 失败: %v\n", "abox uml-init: failed to install stdout unbuffered shim: %v\n", err)
	}
	// 交互 bash 的启动脚本（/etc/profile + ~/.profile + ~/.bashrc 各读一次），
	// 与类 chroot 模式一致；/run 是新挂的 tmpfs，停止实例即消失，不污染 rootfs。
	if err := shellinit.WriteBashStartup("/run"); err != nil {
		i18n.Fprintf(os.Stderr, "abox uml-init: 写入 bash 启动脚本失败: %v\n", "abox uml-init: failed to write bash startup script: %v\n", err)
	}
}

func makeRaw(fd int) error {
	t, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		return err
	}
	t.Iflag &^= unix.IGNBRK | unix.BRKINT | unix.PARMRK | unix.ISTRIP |
		unix.INLCR | unix.IGNCR | unix.ICRNL | unix.IXON
	t.Oflag &^= unix.OPOST
	t.Lflag &^= unix.ECHO | unix.ECHONL | unix.ICANON | unix.ISIG | unix.IEXTEN
	t.Cflag &^= unix.CSIZE | unix.PARENB
	t.Cflag |= unix.CS8
	t.Cc[unix.VMIN] = 1
	t.Cc[unix.VTIME] = 0
	return unix.IoctlSetTermios(fd, unix.TCSETS, t)
}

type guest struct {
	mu       sync.Mutex
	sessions map[string]*guestSession
	execSeq  int

	console  *os.File
	muxMu    sync.Mutex
	chMu     sync.Mutex
	channels map[uint32]*guestChannel
	newCh    chan *wire.Conn
	done     chan struct{}
	stopOnce sync.Once
	reaper   *guestReaper

	resolver   shellinit.Resolver
	hostname   string
	bootEnv    []string
	pamEnv     []string
	envShell   string
	init       []string
	noInit     bool
	nativeInit bool
}

func (g *guest) stop() { g.stopOnce.Do(func() { close(g.done) }) }

type guestSession struct {
	id        string
	pid       int
	tty       bool
	pty       *ptyx.Pty
	inW       *os.File
	outR      *os.File
	errR      *os.File
	buf       []byte
	errBuf    []byte
	final     *wire.Event
	done      chan struct{}
	ready     chan struct{} // KindStarted/KindAttached 写出后才放行 stdout 帧，避免乱序
	pumps     sync.WaitGroup
	once      sync.Once
	readyOnce sync.Once
	mu        sync.Mutex
	out       *wire.Conn // 当前附着的客户端连接；重连后指向新连接
	cmd       *exec.Cmd
	created   time.Time
}

func (s *guestSession) markReady() { s.readyOnce.Do(func() { close(s.ready) }) }

func (g *guest) opExec(c *wire.Conn, req wire.Request) {
	if len(req.Argv) == 0 {
		_ = c.WriteEvent(wire.Event{Kind: wire.KindError, Message: i18n.T("exec 需要至少一条命令", "exec needs at least one command")})
		return
	}
	g.mu.Lock()
	g.execSeq++
	id := req.Session
	if id == "" {
		id = "exec-" + strconv.Itoa(g.execSeq)
	}
	g.mu.Unlock()
	s, err := g.start(c, guestSpec{
		ID: id, Argv: req.Argv, Cwd: req.Cwd, Env: req.Env, User: req.User,
		Tty: req.Tty, Cols: req.Cols, Rows: req.Rows, Term: req.Term, LoginEnv: true,
	})
	if err != nil {
		_ = c.WriteEvent(wire.Event{Kind: wire.KindError, Message: err.Error()})
		return
	}
	_ = c.WriteEvent(wire.Event{Kind: wire.KindStarted, Session: s.id, Pid: s.pid})
	s.markReady()
	g.handleClient(c, s)
}

func (g *guest) opShell(c *wire.Conn, req wire.Request) {
	id := req.Session
	if id == "" {
		id = "0"
	}
	if req.User != "" {
		g.mu.Lock()
		g.execSeq++
		id = "u-" + strconv.Itoa(g.execSeq)
		g.mu.Unlock()
	}
	g.mu.Lock()
	existing := g.sessions[id]
	g.mu.Unlock()
	if existing != nil && existing.finished() {
		g.drop(id)
		existing = nil
	}
	if existing != nil {
		existing.mu.Lock()
		existing.out = c
		existing.mu.Unlock()
		_ = c.WriteEvent(wire.Event{Kind: wire.KindAttached, Session: existing.id,
			Pid: existing.pid, Replay: existing.buffered()})
		g.handleClient(c, existing)
		return
	}
	argv, acct, err := g.resolver.ShellArgv(req.Shell, req.User)
	if err != nil {
		_ = c.WriteEvent(wire.Event{Kind: wire.KindError, Message: err.Error()})
		return
	}
	s, err := g.start(c, guestSpec{
		ID: id, Argv: argv, Cwd: req.Cwd, Env: req.Env, User: req.User, Acct: acct,
		Tty: true, Cols: req.Cols, Rows: req.Rows, Term: req.Term,
	})
	if err != nil {
		_ = c.WriteEvent(wire.Event{Kind: wire.KindError, Message: err.Error()})
		return
	}
	_ = c.WriteEvent(wire.Event{Kind: wire.KindStarted, Session: s.id, Pid: s.pid})
	s.markReady()
	g.handleClient(c, s)
}

func (g *guest) opList(c *wire.Conn) {
	g.mu.Lock()
	items := make([]wire.SessionInfo, 0, len(g.sessions))
	for _, s := range g.sessions {
		items = append(items, s.info())
	}
	g.mu.Unlock()
	data, _ := json.Marshal(items)
	_ = c.WriteEvent(wire.Event{Kind: wire.KindData, Message: "sessions", Data: data})
}

func (g *guest) opKill(c *wire.Conn, req wire.Request) {
	g.mu.Lock()
	s := g.sessions[req.Session]
	g.mu.Unlock()
	if s == nil {
		_ = c.WriteEvent(wire.Event{Kind: wire.KindError, Message: i18n.T("会话 ", "Session ") + req.Session + i18n.T(" 不存在", " does not exist")})
		return
	}
	s.kill(unix.SIGHUP)
	for i := 0; i < 15 && !s.finished(); i++ {
		time.Sleep(100 * time.Millisecond)
	}
	s.kill(unix.SIGKILL)
	for i := 0; i < 5 && !s.finished(); i++ {
		time.Sleep(100 * time.Millisecond)
	}
	g.drop(s.id)
	_ = c.WriteEvent(wire.Event{Kind: wire.KindOK, Session: s.id})
}

func (g *guest) opResize(c *wire.Conn, req wire.Request) {
	id := req.Session
	if id == "" {
		id = "0"
	}
	g.mu.Lock()
	s := g.sessions[id]
	g.mu.Unlock()
	if s == nil || s.finished() {
		_ = c.WriteEvent(wire.Event{Kind: wire.KindError, Message: i18n.T("会话 ", "Session ") + id + i18n.T(" 不存在", " does not exist")})
		return
	}
	if err := s.resize(req.Cols, req.Rows); err != nil {
		_ = c.WriteEvent(wire.Event{Kind: wire.KindError, Message: err.Error()})
		return
	}
	_ = c.WriteEvent(wire.Event{Kind: wire.KindOK, Session: id})
}

func (g *guest) opStatus(c *wire.Conn) {
	g.mu.Lock()
	n := len(g.sessions)
	g.mu.Unlock()
	data, _ := json.Marshal(map[string]any{
		"name": "uml", "pid": os.Getpid(), "sessions": n, "mode": "uml",
	})
	_ = c.WriteEvent(wire.Event{Kind: wire.KindData, Message: "holder", Data: data})
}

func (g *guest) drop(id string) {
	g.mu.Lock()
	delete(g.sessions, id)
	g.mu.Unlock()
}

type guestSpec struct {
	ID       string
	Argv     []string
	Cwd      string
	Env      []string
	User     string
	Acct     *passwd.User
	Tty      bool
	Cols     int
	Rows     int
	Term     string
	LoginEnv bool
}

func (g *guest) start(c *wire.Conn, spec guestSpec) (*guestSession, error) {
	s := &guestSession{
		id: spec.ID, tty: spec.Tty, done: make(chan struct{}),
		ready: make(chan struct{}), out: c, created: time.Now(),
	}
	acct := spec.Acct
	if acct == nil && spec.User != "" && spec.User != "root" {
		u, err := passwd.Lookup("/", spec.User)
		if err != nil {
			return nil, i18n.Errorf("会话默认用户不可用: %w", "Session default user unavailable: %w", err)
		}
		acct = u
	}
	var cred *syscall.SysProcAttr
	if acct != nil && acct.UID != 0 {
		cred = &syscall.SysProcAttr{
			Credential: &syscall.Credential{
				Uid: uint32(acct.UID), Gid: uint32(acct.GID),
				Groups: uint32Slice(acct.Groups),
			},
		}
	}
	// 优先级与类 chroot 模式一致：身份/终端底线 < 客户端语言 < /etc/environment
	// < 登录快照 < 显式 -e；shell 用 passwd 登录 shell（或实例指定 shell）。
	shell := g.envShell
	if spec.Acct != nil && g.resolver.PasswdShell(spec.Acct) != "" {
		shell = g.resolver.PasswdShell(spec.Acct)
	}
	if shell == "" {
		shell = g.resolver.PasswdShell(acct)
	}
	env := shellinit.SeedEnv(acct, spec.Term, shell, spec.Tty)
	if g.hostname != "" {
		env = shellinit.OverlayEnv(env, []string{"HOSTNAME=" + g.hostname})
	}
	env = shellinit.OverlayEnv(env, environ.From(os.Environ()))
	// 交互会话加上 stdout 无缓冲 shim：musl 下 vncpasswd 这类「fputs 提示 + 无换行 +
	// 不 fflush」的程序才能及时把 Password: 显示出来。显式 -e LD_PRELOAD 仍可覆盖。
	if spec.Tty {
		env = shellinit.OverlayEnv(env, unbuf.PreloadEnvFor(env))
	}
	env = shellinit.OverlayEnv(env, g.pamEnv)
	if spec.LoginEnv {
		// 交互式 shell 自己会读 profile/rc，登录快照只给 exec / 自启。
		env = shellinit.OverlayEnv(env, g.bootEnv)
	}
	env = shellinit.OverlayEnv(env, spec.Env)
	argv := append([]string(nil), spec.Argv...)
	argv[0] = resolveCommand(argv[0], env)
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.SysProcAttr = cred
	cmd.Env = env
	if spec.Cwd != "" {
		cmd.Dir = spec.Cwd
	}
	if spec.Tty {
		p, err := ptyx.Open(spec.Cols, spec.Rows)
		if err != nil {
			return nil, err
		}
		s.pty = p
		cmd.Stdin, cmd.Stdout, cmd.Stderr = p.Slave, p.Slave, p.Slave
		// Ctty 是子进程里的 fd 编号（stdin=0），不是父进程 p.Slave.Fd()。
		cmd.SysProcAttr = mergeSysProc(cmd.SysProcAttr)
		if err := cmd.Start(); err != nil {
			_ = p.Close()
			return nil, err
		}
		s.pid = cmd.Process.Pid
		s.cmd = cmd
		_ = cmd.Process.Release()
		_ = p.CloseSlave()
		s.pumps.Add(1)
		go func() {
			defer s.pumps.Done()
			s.pumpPty(c)
		}()
	} else {
		inR, inW, err := os.Pipe()
		if err != nil {
			return nil, err
		}
		outR, outW, err := os.Pipe()
		if err != nil {
			return nil, err
		}
		errR, errW, err := os.Pipe()
		if err != nil {
			return nil, err
		}
		cmd.Stdin, cmd.Stdout, cmd.Stderr = inR, outW, errW
		if err := cmd.Start(); err != nil {
			for _, f := range []*os.File{inR, inW, outR, outW, errR, errW} {
				_ = f.Close()
			}
			return nil, err
		}
		s.pid = cmd.Process.Pid
		s.cmd = cmd
		s.inW, s.outR, s.errR = inW, outR, errR
		_ = cmd.Process.Release()
		for _, f := range []*os.File{inR, outW, errW} {
			_ = f.Close()
		}
		s.pumps.Add(2)
		go func() {
			defer s.pumps.Done()
			s.pumpPipe(c, s.outR, wire.FrameStdout)
		}()
		go func() {
			defer s.pumps.Done()
			s.pumpPipe(c, s.errR, wire.FrameStderr)
		}()
	}
	go s.wait(c, g.reaper.watch(s.pid))
	g.mu.Lock()
	g.sessions[s.id] = s
	g.mu.Unlock()
	return s, nil
}

// handleClient 转发输入帧直到会话结束或客户端断开。
func (g *guest) handleClient(c *wire.Conn, s *guestSession) {
	s.mu.Lock()
	s.out = c
	s.mu.Unlock()
	for {
		if s.finished() {
			return
		}
		t, payload, err := c.ReadFrame()
		if err != nil {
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
				s.kill(unix.SIGHUP)
			}
		}
	}
}

func (s *guestSession) emit(c *wire.Conn, t wire.FrameType, p []byte) {
	<-s.ready
	s.mu.Lock()
	dst := &s.buf
	if t == wire.FrameStderr {
		dst = &s.errBuf
	}
	*dst = append(*dst, p...)
	if len(*dst) > 256<<10 {
		*dst = append((*dst)[:0], (*dst)[len(*dst)-256<<10:]...)
	}
	out := s.out
	if out == nil {
		out = c
	}
	s.mu.Unlock()
	_ = out.WriteFrame(t, p)
}

func (s *guestSession) pumpPty(c *wire.Conn) {
	buf := make([]byte, 32<<10)
	for {
		n, err := s.pty.Master.Read(buf)
		if n > 0 {
			s.emit(c, wire.FrameStdout, buf[:n])
		}
		if err != nil {
			return
		}
	}
}

func (s *guestSession) pumpPipe(c *wire.Conn, r *os.File, t wire.FrameType) {
	buf := make([]byte, 32<<10)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			s.emit(c, t, buf[:n])
		}
		if err != nil {
			return
		}
	}
}

func (s *guestSession) wait(c *wire.Conn, codeCh chan int) {
	code := <-codeCh
	// 等输出泵排空再发 KindExit，避免客户端收到退出事件就丢弃还在路上的 stdout。
	done := make(chan struct{})
	go func() { s.pumps.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
	}
	<-s.ready
	s.mu.Lock()
	s.buf = append(s.buf, s.errBuf...)
	ev := wire.Event{Kind: wire.KindExit, Session: s.id, Pid: s.pid, Code: code}
	s.final = &ev
	out := s.out
	if out == nil {
		out = c
	}
	s.mu.Unlock()
	_ = out.WriteEvent(ev)
	s.once.Do(func() { close(s.done) })
}

func (s *guestSession) finished() bool {
	select {
	case <-s.done:
		return true
	default:
		return false
	}
}

func (s *guestSession) buffered() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.buf)
}

func (s *guestSession) info() wire.SessionInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	return wire.SessionInfo{
		ID: s.id, Pid: s.pid, Tty: s.tty, Persist: true,
		Command: strings.Join(s.cmd.Args, " "), Clients: 1,
		CreatedAt: s.created, Finished: s.final != nil,
		Code: codeOf(s.final), Buffered: len(s.buf),
	}
}

func (s *guestSession) writeInput(p []byte) {
	if s.tty && s.pty != nil {
		if len(p) > 0 {
			_, _ = s.pty.Master.Write(p)
		}
		return
	}
	s.mu.Lock()
	w := s.inW
	s.mu.Unlock()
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

func (s *guestSession) resize(cols, rows int) error {
	if s.pty == nil || cols <= 0 || rows <= 0 {
		return nil
	}
	return s.pty.Resize(cols, rows)
}

func (s *guestSession) kill(sig unix.Signal) {
	if s.pid > 0 {
		_ = unix.Kill(s.pid, sig)
	}
}

// resolveCommand 按会话自己的 PATH 找相对命令，避免 Go exec.Command 落到父进程
// （UML 内核继承的 Android 宿主）PATH 上找命令。
func resolveCommand(argv0 string, env []string) string {
	if strings.ContainsRune(argv0, '/') {
		return argv0
	}
	path := shellinit.DefaultPath
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok && k == "PATH" {
			path = v
			break
		}
	}
	for _, dir := range filepath.SplitList(path) {
		if dir == "" {
			dir = "."
		}
		p := filepath.Join(dir, argv0)
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return p
		}
	}
	return argv0
}

// AgentReadyPath 是客户机代理就绪后落下的标记，PID 1 等它出现再 exec 发行版 init。
const AgentReadyPath = "/run/abox-agent.ready"

// execNativeInit 在 native-init 模式下把发行版自己的 init 推上 PID 1。
//
// 先拉起同二进制的 abox 客户机代理（__uml-agent，接管 /dev/tty9 与宿主通信），
// 再用 unix.Exec 替换当前 PID 1 进程；exec 不创建新进程，因此 /sbin/init 直接
// 成为 PID 1：
//   - systemd（Debian / Rocky）：需要 cgroup 层级，先挂 cgroup2；
//   - busybox init + OpenRC（Alpine）：/etc/inittab 自己跑 openrc sysinit/boot/default；
//   - runit-init（Void）：/etc/runit/1、2、3 自己拉起 runsvdir，
//     这里把活动 runlevel 经 /etc/service 暴露给 APP 的 sv 命令。
//
// 任何一步失败都直接返回（PID 1 退出 -> UML 内核结束 -> 宿主标记启动失败），
// 避免留出「PID 1 不是发行版 init、但宿主还在等就绪标记」的悬空状态。
func execNativeInit(cfg GuestConfig) error {
	const initPath = "/sbin/init"
	if !shellinit.Exists("/", initPath) {
		return i18n.Errorf("找不到发行版 init %s", "distribution init %s not found", initPath)
	}
	if isSystemdInit(initPath) {
		_ = os.MkdirAll("/sys/fs/cgroup", 0o755)
		if err := unix.Mount("cgroup2", "/sys/fs/cgroup", "cgroup2", 0, ""); err != nil {
			i18n.Fprintf(os.Stderr, "abox uml-init: 挂载 cgroup2 失败: %v\n", "abox uml-init: failed to mount cgroup2: %v\n", err)
		}
		_ = os.MkdirAll("/run/systemd/system", 0o755)
		// UML 的 eth0 由 abox 自己配好静态地址与路由，networkd-wait-online 会一直等
		// DHCP/载波，把 multi-user.target 和依赖 network-online.target 的服务卡住 90s。
		// 用 /run 下的临时 drop-in 直接放行，不改动 rootfs。
		const dropin = "/run/systemd/system/systemd-networkd-wait-online.service.d"
		if err := os.MkdirAll(dropin, 0o755); err == nil {
			_ = os.WriteFile(dropin+"/abox.conf",
				[]byte("[Service]\nExecStart=\nExecStart=/bin/true\n"), 0o644)
		}
		// Debian / Rocky 等镜像自带 /etc/systemd/network/eth0.network 默认 DHCP=true，
		// systemd-networkd 一旦启动就会抹掉 abox 预配的静态 IP 与默认路由（vec0 上
		// 没有 DHCP 服务器），外网随即断开、DNS 报 "Temporary failure in name resolution"。
		// 在 /run 下屏蔽 networkd 的 service/socket，并放一份静态 .network 兜底；
		// 全部落在 tmpfs，不改动 rootfs。
		for _, u := range []string{"systemd-networkd.service", "systemd-networkd.socket"} {
			mask := "/run/systemd/system/" + u
			_ = os.Remove(mask)
			_ = os.Symlink("/dev/null", mask)
		}
		const netdir = "/run/systemd/network"
		if err := os.MkdirAll(netdir, 0o755); err == nil {
			_ = os.WriteFile(netdir+"/10-abox.network",
				[]byte("[Match]\nName=eth0\n\n[Network]\nAddress="+GuestIPStr+"/24\nGateway="+GatewayIPStr+"\n"),
				0o644)
		}
	}
	if shellinit.Exists("/", "/etc/runit/runsvdir/current") {
		_ = os.Remove("/etc/service")
		_ = os.Symlink("/etc/runit/runsvdir/current", "/etc/service")
	}
	resolver := shellinit.Resolver{Rootfs: "/", Shell: cfg.Shell, DefaultUser: cfg.User}
	bootEnv, pamEnv, envShell := loadBootEnv(resolver)
	if err := startGuestAgent(bootEnv, pamEnv, envShell); err != nil {
		return err
	}
	env := shellinit.SeedEnv(nil, "", envShell, false)
	env = shellinit.OverlayEnv(env, environ.From(os.Environ()))
	env = shellinit.OverlayEnv(env, pamEnv)
	env = shellinit.OverlayEnv(env, bootEnv)
	env = shellinit.OverlayEnv(env, []string{"PATH=" + shellinit.DefaultPath})
	if err := unix.Exec(initPath, []string{initPath}, env); err != nil {
		return i18n.Errorf("exec %s 失败: %w", "failed to exec %s: %w", initPath, err)
	}
	return nil
}

// isSystemdInit 判断 /sbin/init 是否是 systemd（可能是符号链接）。
func isSystemdInit(path string) bool {
	target, err := os.Readlink(path)
	if err != nil {
		target = path
	}
	return strings.Contains(target, "systemd")
}

// startGuestAgent 以普通守护进程启动 abox 客户机代理，并等它发出就绪标记。
func startGuestAgent(bootEnv, pamEnv []string, envShell string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	_ = os.Remove(AgentReadyPath)
	env := shellinit.SeedEnv(nil, "", envShell, false)
	env = shellinit.OverlayEnv(env, environ.From(os.Environ()))
	env = shellinit.OverlayEnv(env, pamEnv)
	env = shellinit.OverlayEnv(env, bootEnv)
	env = shellinit.OverlayEnv(env, []string{"PATH=" + shellinit.DefaultPath})
	cmd := exec.Command(self, GuestAgentArg)
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	logf, err := os.OpenFile("/run/abox-agent.log", os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err == nil {
		cmd.Stdout, cmd.Stderr = logf, logf
		defer logf.Close()
	}
	if err := cmd.Start(); err != nil {
		return i18n.Errorf("启动客户机代理失败: %w", "failed to start guest agent: %w", err)
	}
	_ = cmd.Process.Release()
	for i := 0; i < 100; i++ {
		if _, err := os.Stat(AgentReadyPath); err == nil {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return i18n.Errorf("等待客户机代理就绪超时（日志：%s）", "timed out waiting for guest agent to be ready (log: %s)", tail("/run/abox-agent.log", 4000))
}

// runInit 与客户机就绪后执行自启，与类 chroot 模式 holder.startInit 对齐。
// 只在 abox 自己是 PID 1 时运行；native-init 下由发行版原生 init 接管。
func (g *guest) runInit() {
	if g.noInit {
		return
	}
	var items [][]string
	if len(g.init) > 0 {
		for _, c := range g.init {
			items = append(items, []string{"/bin/sh", "-c", c})
		}
	} else {
		entries, err := os.ReadDir(inst.InitDirInContainer)
		if err == nil {
			for _, e := range entries {
				name := e.Name()
				if e.IsDir() || strings.HasPrefix(name, ".") ||
					strings.HasSuffix(name, ".disabled") || strings.HasSuffix(name, "~") {
					continue
				}
				rel := inst.InitDirInContainer + "/" + name
				st, serr := os.Stat(rel)
				if serr != nil || st.IsDir() || st.Mode()&0o111 == 0 {
					continue
				}
				items = append(items, []string{rel})
			}
		}
	}
	if len(items) > inst.MaxInitEntries {
		items = items[:inst.MaxInitEntries]
	}
	env := shellinit.SeedEnv(nil, "", g.envShell, false)
	env = shellinit.OverlayEnv(env, g.pamEnv)
	env = shellinit.OverlayEnv(env, g.bootEnv)
	for i, argv := range items {
		argv[0] = resolveCommand(argv[0], env)
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Env = env
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		logPath := fmt.Sprintf("/run/abox-init-%d.log", i+1)
		logf, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err == nil {
			cmd.Stdout, cmd.Stderr = logf, logf
		} else {
			cmd.Stdout, cmd.Stderr = nil, nil
		}
		if err := cmd.Start(); err != nil {
			i18n.Fprintf(os.Stderr, "abox uml-init: 自启 %d) %s 起不来: %v\n", "abox uml-init: init %d) %s failed to start: %v\n", i+1, argv[0], err)
		} else {
			_ = cmd.Process.Release()
		}
		if logf != nil {
			_ = logf.Close()
		}
	}
}

func mergeSysProc(base *syscall.SysProcAttr) *syscall.SysProcAttr {
	if base == nil {
		base = &syscall.SysProcAttr{}
	}
	base.Setsid = true
	base.Setctty = true
	base.Ctty = 0 // 子进程 fd 0 = pty 从端
	return base
}

func uint32Slice(in []int) []uint32 {
	out := make([]uint32, 0, len(in))
	for _, v := range in {
		out = append(out, uint32(v))
	}
	return out
}

func codeOf(ev *wire.Event) int {
	if ev == nil {
		return 0
	}
	return ev.Code
}
