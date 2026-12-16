package main

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// 按需拉起（socket activation）。
//
// arun 先替服务把监听握在手里，第一个连接到来才启动进程。手机上的意义很直接：
// 不常用的服务平时不占内存与 CPU，一连上就有响应；端口被占着，客户端也不会
// 把「服务没起」误读成「这台机器没网」。
//
// 两种交接方式，按 listen 行的写法选：
//
//	fd:前缀    把监听 fd 交给服务自己 accept（LISTEN_FDS / LISTEN_PID，sd_listen_fds 兼容），
//	          arun 交出后就不再插手。服务必须认这套约定。
//	没有前缀  arun 一直做代理：连接进来 → 需要时拉起服务 → 双向转发到 forward。
//	          普通程序（nginx、sshd、数据库）都能用，代价是多一次用户态转发、
//	          以及服务看到的是 arun 而不是真实对端。

// listenSpec 是一条 listen 行解析出来的结果
type listenSpec struct {
	Raw    string
	Net    string // unix / tcp
	Addr   string
	FdMode bool
}

// parseListen 认三种写法：/path.sock、:8080、host:port；fd: 前缀表示交给服务自己 accept。
func parseListen(raw string) (listenSpec, error) {
	s := listenSpec{Raw: raw}
	rest := strings.TrimSpace(raw)
	if before, after, ok := strings.Cut(rest, "fd:"); ok && before == "" {
		s.FdMode = true
		rest = after
	} else if after, ok := strings.CutPrefix(rest, "fd:"); ok {
		s.FdMode = true
		rest = after
	}
	switch {
	case rest == "":
		return s, errors.New("empty")
	case strings.HasPrefix(rest, "/"):
		s.Net, s.Addr = "unix", rest
	case strings.HasPrefix(rest, "unix:"):
		s.Net, s.Addr = "unix", strings.TrimPrefix(rest, "unix:")
	case strings.HasPrefix(rest, "tcp:"):
		s.Net, s.Addr = "tcp", strings.TrimPrefix(rest, "tcp:")
	default:
		s.Net = "tcp"
		host, port, splitErr := net.SplitHostPort(rest)
		if splitErr != nil {
			// 只写一个数字端口（8080）也接受
			if _, err := strconv.Atoi(rest); err == nil {
				s.Addr = ":" + rest
				break
			}
			return s, splitErr
		}
		s.Addr = host + ":" + port
	}
	return s, nil
}

// sayer 是监督器对外发言的接口：runit 与 systemd 两个监督器都实现它。
type sayer interface{ say(string) }

// activation 是一个服务的按需拉起状态机
type activation struct {
	sup     sayer
	name    string // 属于哪个服务
	forward string // 代理模式的目标地址（fd 模式为空）
	fdMode  bool
	spec    []listenSpec
	lis     []net.Listener
	files   []*os.File // fd 模式下交给子进程的监听 fd

	// start 是「把这个服务拉起来」的动作。默认走 Supervisor.Start；
	// 留成字段是为了让代理逻辑能在测试里被驱动，而不用真 fork 一个进程。
	start func() error

	mu        sync.Mutex
	started   bool
	lastTry   time.Time
	closing   bool
	handedOff bool // fd 交接完成：accept 循环已停，listener 留着不关
}

// newActivation 构造一个按需拉起状态机。runit 与 systemd 两个监督器共用它：
// 差别只在 start 回调与 fdMode 怎么定（systemd 的 socket 单元天然是 fd 交接）。
func newActivation(sup sayer, name, forward string, specs []listenSpec, start func() error) *activation {
	return &activation{
		sup:     sup,
		name:    name,
		forward: forward,
		spec:    specs,
		fdMode:  len(specs) > 0 && specs[0].FdMode,
		start:   start,
	}
}

const activationDialWait = 5 * time.Second
const activationRetryGap = time.Second

// arm 把监听建起来但不启动进程。监听建不起来（端口被占）直接算失败：
// 那说明别人已经在服务这个地址，悄悄再开一个只会有两个答案。
func (s *Supervisor) arm(p *proc) error {
	specs := make([]listenSpec, 0, len(p.svc.Listen))
	for _, line := range p.svc.Listen {
		sp, err := parseListen(line)
		if err != nil {
			return fmt.Errorf("%s", msg(kListenBad, p.svc.Name, line))
		}
		specs = append(specs, sp)
	}
	name := p.svc.Name // 闭包只捕获名字：Reload 会换 p.svc，抓 p 指针会读到新旧混合
	a := newActivation(s, name, p.svc.Forward, specs, func() error { return s.Start(name) })
	for _, sp := range specs {
		ln, err := openListener(sp)
		if err != nil {
			a.close()
			return fmt.Errorf("%s", msg(kListenFail, p.svc.Name, sp.Raw, err))
		}
		a.lis = append(a.lis, ln)
	}
	p.act = a
	p.state = stWaiting
	return nil
}

func openListener(sp listenSpec) (net.Listener, error) {
	if sp.Net == "unix" {
		_ = os.Remove(sp.Addr)
		if err := os.MkdirAll(filepath.Dir(sp.Addr), 0o755); err != nil {
			return nil, err
		}
	}
	return net.Listen(sp.Net, sp.Addr)
}

// loop 收连接；每条连接一个 goroutine，主循环只管 accept。
func (a *activation) loop() {
	for _, ln := range a.lis {
		go func(ln net.Listener) {
			for {
				c, err := ln.Accept()
				if err != nil {
					return // 关掉监听（停止/重启服务）即退出
				}
				go a.handle(c)
			}
		}(ln)
	}
}

// handle 负责一条外来连接：先确保服务在跑，再把它接到 forward 上。
//
// 注意顺序：**不先读**外来数据。启动期间客户端发的字节留在内核缓冲里，
// 等真转发时一起过去，省掉一层自己攒的队列。
func (a *activation) handle(c net.Conn) {
	defer c.Close()
	if err := a.ensureStarted(); err != nil {
		a.sup.say(msg(kProxyFail, a.name, err))
		return
	}
	if a.fdMode {
		// fd 交接：服务已经拿到监听 fd 自己 accept，arun 不再 accept。
		// 注意这里**不关** listener：Unix 的 listener Close 会把 socket 文件也删掉，
		// 新连接靠路径连不上；留着自己的 fd 让内核 socket 活着（服务那份 dup 在 accept），
		// 只是用 deadline 把 accept 循环停掉。
		c.Close()
		a.stopAccepting()
		return
	}
	target, err := parseListen(a.forward)
	if err != nil {
		return
	}
	rc, err := a.dialTarget(target)
	if err != nil {
		a.sup.say(msg(kProxyNoTarget, a.name, target.Addr))
		return
	}
	defer rc.Close()
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(rc, c); done <- struct{}{} }()
	go func() { _, _ = io.Copy(c, rc); done <- struct{}{} }()
	<-done
	_ = c.SetDeadline(time.Now().Add(50 * time.Millisecond))
	_ = rc.SetDeadline(time.Now().Add(50 * time.Millisecond))
	<-done
}

// ensureStarted 保证服务进程在跑。同一时刻多个首连接进来也只启动一次；
// 启动失败后 activationRetryGap 内不再重试，避免每次连接都 fork 一个必死的进程。
func (a *activation) ensureStarted() error {
	a.mu.Lock()
	if a.closing {
		a.mu.Unlock()
		return errors.New("closed")
	}
	if a.started {
		a.mu.Unlock()
		return nil
	}
	if time.Since(a.lastTry) < activationRetryGap {
		last := a.lastTry
		a.mu.Unlock()
		return fmt.Errorf("retry throttled since %v", last)
	}
	a.lastTry = time.Now()
	a.mu.Unlock()

	err := a.start()
	a.mu.Lock()
	if err == nil {
		a.started = true
	}
	a.mu.Unlock()
	return err
}

// dialTarget 等 forward 可用：进程起来了不等于端口就绪，这里等的是后者。
func (a *activation) dialTarget(sp listenSpec) (net.Conn, error) {
	deadline := time.Now().Add(activationDialWait)
	for {
		c, err := net.DialTimeout(sp.Net, sp.Addr, 500*time.Millisecond)
		if err == nil {
			return c, nil
		}
		if time.Now().After(deadline) {
			return nil, err
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// closeListeners 关掉本服务的全部监听（不再有新连接能触发拉起）
func (a *activation) close() {
	a.mu.Lock()
	a.closing = true
	a.mu.Unlock()
	for _, ln := range a.lis {
		_ = ln.Close()
	}
	a.lis = nil
}

// stopAccepting 让 accept 循环退出，但不关 listener。
// 用途：fd 交接完成后 arun 不该再替服务 accept；但 Unix listener 的 Close
// 会删掉 socket 文件，所以这里用 SetDeadline 把阻塞中的 Accept 打断，
// 自己的 fd 留着让内核 socket 保持存活（服务那份 dup 继续 accept）。
// 只生效一次：handedOff 之后再次调用直接返回。
func (a *activation) stopAccepting() {
	a.mu.Lock()
	if a.handedOff {
		a.mu.Unlock()
		return
	}
	a.handedOff = true
	for _, ln := range a.lis {
		if d, ok := ln.(interface{ SetDeadline(time.Time) error }); ok {
			_ = d.SetDeadline(time.Now())
		}
	}
	a.mu.Unlock()
}

// listenFiles 取监听 fd，交给子进程（sd_listen_fds 约定：从 3 开始计数）
func (a *activation) listenFiles() ([]*os.File, error) {
	out := make([]*os.File, 0, len(a.lis))
	for _, ln := range a.lis {
		switch l := ln.(type) {
		case *net.TCPListener:
			f, err := l.File()
			if err != nil {
				return nil, err
			}
			out = append(out, f)
		case *net.UnixListener:
			f, err := l.File()
			if err != nil {
				return nil, err
			}
			out = append(out, f)
		default:
			return nil, errors.New("unsupported listener")
		}
	}
	return out, nil
}

// markStarted 由正常启动路径调用：进程已经在跑了，第一个连接就不该再拉起一次
func (a *activation) markStarted() {
	a.mu.Lock()
	a.started = true
	a.mu.Unlock()
}
