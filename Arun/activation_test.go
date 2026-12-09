package main

import (
	"io"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestParseListen(t *testing.T) {
	for _, c := range []struct {
		in     string
		net    string
		addr   string
		fdMode bool
		bad    bool
	}{
		{in: "/run/x.sock", net: "unix", addr: "/run/x.sock"},
		{in: "unix:/run/x.sock", net: "unix", addr: "/run/x.sock"},
		{in: ":8080", net: "tcp", addr: ":8080"},
		{in: "8080", net: "tcp", addr: ":8080"},
		{in: "127.0.0.1:8080", net: "tcp", addr: "127.0.0.1:8080"},
		{in: "tcp:0.0.0.0:9", net: "tcp", addr: "0.0.0.0:9"},
		{in: "fd:/run/x.sock", net: "unix", addr: "/run/x.sock", fdMode: true},
		{in: "fd:127.0.0.1:9", net: "tcp", addr: "127.0.0.1:9", fdMode: true},
		{in: "", bad: true},
		{in: "not-an-address", bad: true},
	} {
		got, err := parseListen(c.in)
		if c.bad {
			if err == nil {
				t.Errorf("parseListen(%q) 该报错", c.in)
			}
			continue
		}
		if err != nil {
			t.Errorf("parseListen(%q): %v", c.in, err)
			continue
		}
		if got.Net != c.net || got.Addr != c.addr || got.FdMode != c.fdMode {
			t.Errorf("parseListen(%q) = %+v，期望 %s/%s fd=%v", c.in, got, c.net, c.addr, c.fdMode)
		}
	}
}

func TestHasFdPrefix(t *testing.T) {
	if !hasFdPrefix([]string{"fd:/a.sock", "fd:127.0.0.1:9"}) {
		t.Error("全带前缀该算 fd 模式")
	}
	// 混着写不算：同一个端口一半交给服务、一半由 arun 代理，是最难复现的行为
	if hasFdPrefix([]string{"fd:/a.sock", "/b.sock"}) {
		t.Error("混写不该算 fd 模式")
	}
	if hasFdPrefix(nil) {
		t.Error("空列表不该算 fd 模式")
	}
}

// 代理模式的端到端：连接进来才拉起服务，数据要真的能来回。
//
// 服务由测试自己在 goroutine 里 bind forward，避免为了验证转发逻辑去依赖一个
// 真能跑的子进程——那会把测试变成对 shell 和二进制的依赖。
func TestActivationProxyStartsOnDemand(t *testing.T) {
	root := t.TempDir()
	public := filepath.Join(root, "public.sock")
	inner := filepath.Join(root, "inner.sock")

	s := newSupervisor(newLayout(root), os.Stderr)
	a := &activation{sup: s, name: "echo", forward: inner}
	started := make(chan struct{}, 1)
	a.start = func() error {
		ln, err := net.Listen("unix", inner)
		if err != nil {
			return err
		}
		go func() {
			started <- struct{}{}
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				go func(c net.Conn) {
					defer c.Close()
					_, _ = io.Copy(c, c)
				}(c)
			}
		}()
		return nil
	}
	ln, err := net.Listen("unix", public)
	if err != nil {
		t.Fatal(err)
	}
	a.lis = []net.Listener{ln}
	go a.loop()
	defer a.close()

	conn, err := net.Dial("unix", public)
	if err != nil {
		t.Fatalf("连 arun 持有的监听失败: %v", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := conn.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(conn, buf); err != nil {
		t.Fatalf("等回显失败: %v", err)
	}
	if string(buf) != "ping" {
		t.Errorf("转发内容不对: %q", buf)
	}
	select {
	case <-started:
	default:
		t.Error("服务没被第一个连接拉起来")
	}
	if !activationStarted(a) {
		t.Error("激活状态没记下来")
	}
	// 第二个连接不该再触发一次启动：started 已经置上
	a.start = func() error { t.Error("重复拉起"); return nil }
	c2, err := net.Dial("unix", public)
	if err == nil {
		_, _ = c2.Write([]byte("po"))
		b2 := make([]byte, 2)
		_, _ = io.ReadFull(c2, b2)
		if string(b2) != "po" {
			t.Errorf("第二条连接转发不对: %q", b2)
		}
		c2.Close()
	}
}

func activationStarted(a *activation) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.started
}

func TestUserLookupOrSkip(t *testing.T) {
	u, err := user.Current()
	if err != nil {
		t.Skip("读不到当前用户")
	}
	ra, err := lookupUser(u.Username)
	if err != nil {
		t.Skipf("这台机器上查不到 %s（容器里才有 /etc/passwd）", u.Username)
	}
	if strconv.Itoa(int(ra.UID)) != u.Uid {
		t.Errorf("uid 对不上: %d vs %s", ra.UID, u.Uid)
	}
	if !safeUserName("www-data") || !safeUserName("u1_2") {
		t.Error("常见用户名被判不合法")
	}
	for _, bad := range []string{"", "a b", "../x", "u;rm"} {
		if safeUserName(bad) {
			t.Errorf("safeUserName(%q) 该是 false", bad)
		}
	}
	if ra.credential() == nil {
		t.Error("credential 不该为空")
	}
	if len(ra.env()) != 3 {
		t.Errorf("env 该有 HOME/USER/LOGNAME 三项: %v", ra.env())
	}
}

// down 必须同时管住「进程」和「监听」：只挡进程的话，被停用的服务照样会被一个连接拉起来，
// 而 enable 之后不重新握监听的话，服务就永远激活不了。这两条都是这轮补上的。
func TestDisabledServiceHoldsNoListener(t *testing.T) {
	root := t.TempDir()
	l := newLayout(root)
	public := filepath.Join(root, "public.sock")

	writeRun(t, l, "oncall", "#!/bin/sh\nexec sleep 30\n", 0o755)
	dir := filepath.Join(l.DefDir, "oncall")
	// fd 交接模式：不需要 forward
	if err := os.WriteFile(filepath.Join(dir, "listen"), []byte("fd:"+public+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	down := filepath.Join(dir, "down")
	if err := os.WriteFile(down, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	s := newSupervisor(l, os.Stderr)
	defer s.Shutdown()
	if warn := s.Reload(); len(warn) != 0 {
		t.Fatalf("定义不该有警告: %v", warn)
	}
	p := s.procs["oncall"]
	if p.state != stDisabled {
		t.Errorf("带 down 该是已停用: %s", p.state)
	}
	if p.act != nil {
		t.Error("已停用的服务不该握着监听")
	}
	if c, err := net.Dial("unix", public); err == nil {
		c.Close()
		t.Error("已停用的服务却连得上")
	}
	s.StartAll()
	if info, _ := s.Get("oncall"); info.State == string(stRunning) {
		t.Error("StartAll 把停用的服务起来了")
	}

	// enable：重新握起监听，但不该现在就启动进程
	if err := os.Remove(down); err != nil {
		t.Fatal(err)
	}
	s.Reload()
	if err := s.SetEnabled("oncall", true); err != nil {
		t.Fatal(err)
	}
	p = s.procs["oncall"]
	if p.act == nil {
		t.Fatal("enable 之后没重新握监听，这个服务再也激活不了")
	}
	if p.state != stWaiting {
		t.Errorf("enable 之后该回到等待激活: %s", p.state)
	}
	c, err := net.Dial("unix", public)
	if err != nil {
		t.Fatalf("enable 之后连不上监听: %v", err)
	}
	_ = c.Close()
	// 激活在 accept 的 goroutine 里发生，等它落地再断言
	deadline := time.Now().Add(6 * time.Second)
	var info Info
	for time.Now().Before(deadline) {
		if got, ok := s.Get("oncall"); ok && got.State == string(stRunning) {
			info = got
			break
		}
		time.Sleep(80 * time.Millisecond)
	}
	if info.State != string(stRunning) {
		t.Errorf("第一个连接该把服务拉起: %+v", info)
	}
	if info.Pid <= 0 {
		t.Error("激活了却没有 pid")
	}
}

// disable 只管自动启动，不拦人的明确动作；而 reload 不许把人手动起的服务杀掉。
// 这两条是同一个 bug 的两面：以前 Start 见 down 就报错，用户只能去手改文件。
func TestDisabledServiceCanStillBeStartedByHand(t *testing.T) {
	root := t.TempDir()
	l := newLayout(root)
	writeRun(t, l, "manual", "#!/bin/sh\nexec sleep 40\n", 0o755)
	if err := os.WriteFile(filepath.Join(l.DefDir, "manual", "down"), nil, 0o644); err != nil {
		t.Fatal(err)
	}

	s := newSupervisor(l, os.Stderr)
	go s.janitor()
	defer s.Shutdown()
	s.Reload()
	if got, _ := s.Get("manual"); got.State != string(stDisabled) {
		t.Fatalf("带 down 的定义初始该是已停用: %+v", got)
	}
	s.StartAll()
	if got, _ := s.Get("manual"); got.State == string(stRunning) {
		t.Error("StartAll 把停用的服务自动起来了——down 至少该拦住自动启动")
	}

	// 明确的手动启动必须成功，而且不能悄悄把 down 清掉
	if err := s.Start("manual"); err != nil {
		t.Fatalf("手动 start 被拒了（这就是用户报的那个 bug）: %v", err)
	}
	deadline := time.Now().Add(6 * time.Second)
	var got Info
	for time.Now().Before(deadline) {
		if info, ok := s.Get("manual"); ok && info.State == string(stRunning) {
			got = info
			break
		}
		time.Sleep(80 * time.Millisecond)
	}
	if got.State != string(stRunning) {
		t.Fatalf("手动起之后没跑起来: %+v", got)
	}
	if !got.Down {
		t.Error("手动启动悄悄清了 down 标记——下次 init 会把它变成自动启动，那不是用户要的")
	}

	// reload 不该杀掉这个被手动起着的停用服务
	s.Reload()
	time.Sleep(300 * time.Millisecond)
	if info, _ := s.Get("manual"); info.State != string(stRunning) {
		t.Errorf("reload 把人手动起的服务停了: %+v", info)
	}

	// 显式停一次，例外就作废：之后 reload 按 down 处理
	if err := s.Stop("manual"); err != nil {
		t.Fatal(err)
	}
	s.Reload()
	if info, _ := s.Get("manual"); info.State != string(stDisabled) {
		t.Errorf("停过之后 reload 该认 down: %+v", info)
	}
}
