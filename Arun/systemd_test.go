package main

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 把 .service 单元写进 /etc/systemd/system（测试用 --root 隔离）。
func writeServiceUnit(t *testing.T, l Layout, name, execStart, rest string) {
	t.Helper()
	var b strings.Builder
	b.WriteString("[Unit]\nDescription=" + name + "\n")
	b.WriteString("[Service]\nType=simple\nExecStart=" + execStart + "\n")
	if rest != "" {
		b.WriteString(rest)
	}
	b.WriteString("\n[Install]\nWantedBy=multi-user.target\n")
	writeUnit(t, l, name, b.String())
}

func writeSocketUnit(t *testing.T, l Layout, name, listen string) {
	t.Helper()
	body := "[Unit]\nDescription=" + name + "\n\n[Socket]\nListenStream=" + listen + "\nAccept=no\n"
	writeUnit(t, l, name, body)
}

func writeTimerUnit(t *testing.T, l Layout, name, timerSection string) {
	t.Helper()
	body := "[Unit]\nDescription=" + name + "\n\n[Timer]\n" + timerSection + "\n"
	writeUnit(t, l, name, body)
}

// 真实子进程跑一遍 systemd 模式的启停、重启、崩溃再拉：
// 状态机光靠假数据测不出来，这里和 runit 的 TestSuperviseStartStopAndRestart 对位。
func TestSystemdStartStopAndRestart(t *testing.T) {
	if testing.Short() {
		t.Skip("要等真实子进程与退避窗口")
	}
	root := t.TempDir()
	l := newLayout(root)
	writeServiceUnit(t, l, "keep.service", "/bin/sh -c 'while true; do sleep 0.1; done'", "Restart=no\n")
	writeServiceUnit(t, l, "flaky.service", "/bin/sh -c 'exit 7'", "Restart=on-failure\nRestartSec=1s\n")

	s := newSdSupervisor(l, os.Stderr)
	go s.janitor()
	if warn := s.Reload(); len(warn) != 0 {
		t.Fatalf("不该有加载警告: %v", warn)
	}
	if err := s.Start("keep.service"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	info, ok := s.Get("keep.service")
	if !ok || info.State != string(sdActive) || info.Pid <= 0 {
		t.Fatalf("keep.service 没在跑: %+v", info)
	}
	// 已在跑再 start 必须幂等
	before := info.Pid
	if err := s.Start("keep.service"); err != nil {
		t.Fatal(err)
	}
	if again, _ := s.Get("keep.service"); again.Pid != before {
		t.Errorf("重复 start 起了第二个进程: %d -> %d", before, again.Pid)
	}

	if err := s.Start("flaky.service"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if fi, _ := s.Get("flaky.service"); fi.Exits >= 2 && fi.State == string(sdFailed) {
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	if fi, _ := s.Get("flaky.service"); fi.Exits < 2 {
		t.Errorf("崩溃的服务没被按 Restart=on-failure 再拉: %+v", fi)
	}

	if err := s.Stop("keep.service"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(600 * time.Millisecond)
	if fi, _ := s.Get("keep.service"); fi.State != string(sdInactive) {
		t.Errorf("stop 之后状态该是 inactive: %+v", fi)
	}
	// 显式停止后不能又被拉起来
	time.Sleep(1500 * time.Millisecond)
	if fi, _ := s.Get("keep.service"); fi.State == string(sdActive) {
		t.Error("显式停止后又被拉起来了")
	}

	// restart：旧的停了、新 pid 不同，且旧进程的收尾不能把新进程标成 failed
	if err := s.Restart("keep.service"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	fi, _ := s.Get("keep.service")
	if fi.State != string(sdActive) || fi.Pid == before {
		t.Errorf("restart 后状态/pid 不对: %+v（旧 pid %d）", fi, before)
	}
	// 等旧进程的 watch 收尾跑完，确认它没把新进程误标 failed
	time.Sleep(1200 * time.Millisecond)
	fi, _ = s.Get("keep.service")
	if fi.State != string(sdActive) {
		t.Errorf("restart 后旧 watch 不该把新进程标成 %s（应为 active）: %+v", fi.State, fi)
	}
	s.Shutdown()
}

// Type=oneshot + RemainAfterExit：跑完即终，成功后保持 active。
func TestSystemdOneshot(t *testing.T) {
	root := t.TempDir()
	l := newLayout(root)
	writeServiceUnit(t, l, "setup.service", "/bin/true", "Type=oneshot\nRemainAfterExit=yes\n")
	s := newSdSupervisor(l, os.Stderr)
	if warn := s.Reload(); len(warn) != 0 {
		t.Fatal(warn)
	}
	if err := s.Start("setup.service"); err != nil {
		t.Fatal(err)
	}
	info, _ := s.Get("setup.service")
	if info.State != string(sdActive) {
		t.Errorf("RemainAfterExit=yes 的 oneshot 成功后该保持 active: %+v", info)
	}
	// 失败的 oneshot 该标 failed
	writeServiceUnit(t, l, "bad.service", "/bin/false", "Type=oneshot\n")
	s.Reload()
	if err := s.Start("bad.service"); err == nil {
		t.Fatal("失败的 oneshot 该返回错误")
	}
	if fi, _ := s.Get("bad.service"); fi.State != string(sdFailed) {
		t.Errorf("失败 oneshot 该 failed: %+v", fi)
	}
}

// enable / disable 走 systemd 的 symlink 语义。
func TestSystemdEnableDisable(t *testing.T) {
	root := t.TempDir()
	l := newLayout(root)
	writeServiceUnit(t, l, "app.service", "/bin/sleep 60", "Restart=no\n")
	s := newSdSupervisor(l, os.Stderr)
	if warn := s.Reload(); len(warn) != 0 {
		t.Fatal(warn)
	}
	if err := s.SetEnabled("app.service", true); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(l.systemdWantsDir(), "multi-user.target.wants", "app.service")
	if _, err := os.Lstat(link); err != nil {
		t.Errorf("enable 该建 symlink: %v", err)
	}
	info, _ := s.Get("app.service")
	if info.Down {
		t.Errorf("enable 后该不是 down: %+v", info)
	}
	if err := s.SetEnabled("app.service", false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(link); err == nil {
		t.Error("disable 该删掉 symlink")
	}
	if info, _ := s.Get("app.service"); !info.Down {
		t.Errorf("disable 后该标 down: %+v", info)
	}
}

// 套接字激活的端到端：socket 单元握着监听，连接到来拉起 service，
// 服务通过 LISTEN_FDS（fd 3）自己 accept。
func TestSystemdSocketActivation(t *testing.T) {
	if testing.Short() {
		t.Skip("要真拉子进程")
	}
	root := t.TempDir()
	l := newLayout(root)
	sock := filepath.Join(root, "echo.sock")
	writeSocketUnit(t, l, "echo.socket", sock)
	writeServiceUnit(t, l, "echo.service",
		os.Args[0]+" -test.run=TestSockHelper",
		"Environment=ARUN_SOCK_HELPER=1\nRestart=no\n")

	s := newSdSupervisor(l, os.Stderr)
	if warn := s.Reload(); len(warn) != 0 {
		t.Fatalf("加载警告: %v", warn)
	}
	if err := s.Start("echo.socket"); err != nil {
		t.Fatal(err)
	}
	info, _ := s.Get("echo.socket")
	if info.State != string(sdWaiting) {
		t.Fatalf("socket 单元该是 waiting: %+v", info)
	}

	// 第一次连接触发拉起（arun 会丢第一条连接，那是交接设计的已知行为）
	if c, err := net.DialTimeout("unix", sock, 2*time.Second); err == nil {
		_ = c.Close()
	}
	// 等服务真的跑起来
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if fi, _ := s.Get("echo.service"); fi.State == string(sdActive) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if fi, _ := s.Get("echo.service"); fi.State != string(sdActive) {
		t.Fatalf("连接没把 service 拉起来: %+v", fi)
	}
	// 第二条连接由服务自己在 fd 上 accept 并回话
	pong, err := dialRead(sock, 3*time.Second)
	if err != nil {
		t.Fatalf("服务没在自己的 fd 上响应: %v", err)
	}
	if !strings.Contains(pong, "pong") {
		t.Errorf("响应不对: %q", pong)
	}
	if err := s.Stop("echo.socket"); err != nil {
		t.Fatal(err)
	}
	if err := s.Stop("echo.service"); err != nil {
		t.Fatal(err)
	}
}

// 被 arun 以 fd 3 + LISTEN_FDS=1 拉起来的辅助进程：自己 accept 并回一句 pong。
// 以子测试进程的方式跑（-test.run=TestSockHelper + ARUN_SOCK_HELPER=1）。
func TestSockHelper(t *testing.T) {
	if os.Getenv("ARUN_SOCK_HELPER") != "1" {
		return
	}
	if fds := os.Getenv("LISTEN_FDS"); fds != "1" {
		t.Fatalf("LISTEN_FDS 该是 1，实际 %q", fds)
	}
	ln, err := net.FileListener(os.NewFile(3, "listen-fd"))
	if err != nil {
		t.Fatalf("FileListener: %v", err)
	}
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		go func(c net.Conn) {
			_, _ = fmt.Fprintf(c, "pong from fd3\n")
			_ = c.Close()
		}(c)
	}
}

func dialRead(sock string, timeout time.Duration) (string, error) {
	deadline := time.Now().Add(timeout)
	var lastErr error
	for time.Now().Before(deadline) {
		c, err := net.DialTimeout("unix", sock, 500*time.Millisecond)
		if err != nil {
			lastErr = err
			time.Sleep(100 * time.Millisecond)
			continue
		}
		buf := make([]byte, 64)
		n, err := c.Read(buf)
		_ = c.Close()
		if err == nil && n > 0 {
			return string(buf[:n]), nil
		}
		lastErr = err
	}
	return "", lastErr
}

// timer 单元：OnActiveSec 一次性触发拉起目标 service，触发后不再循环发。
func TestSystemdTimerFires(t *testing.T) {
	if testing.Short() {
		t.Skip("要等定时窗口")
	}
	root := t.TempDir()
	l := newLayout(root)
	writeServiceUnit(t, l, "backup.service", "/bin/sh -c 'while true; do sleep 0.1; done'", "Restart=no\n")
	writeTimerUnit(t, l, "backup.timer", "OnActiveSec=500ms\nUnit=backup.service\n")

	s := newSdSupervisor(l, os.Stderr)
	if warn := s.Reload(); len(warn) != 0 {
		t.Fatalf("加载警告: %v", warn)
	}
	go s.janitor()
	if err := s.Start("backup.timer"); err != nil {
		t.Fatal(err)
	}
	info, _ := s.Get("backup.timer")
	if info.State != string(sdWaiting) {
		t.Fatalf("timer 该是 waiting: %+v", info)
	}
	// 到点触发 → backup.service 被拉起
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if fi, _ := s.Get("backup.service"); fi.State == string(sdActive) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if fi, _ := s.Get("backup.service"); fi.State != string(sdActive) {
		t.Fatalf("timer 没把 service 拉起来: %+v", fi)
	}
	// OnActiveSec 是一次性触发：发过之后不再排班
	time.Sleep(1500 * time.Millisecond)
	tm, _ := s.Get("backup.timer")
	if tm.State != string(sdWaiting) {
		t.Fatalf("timer 该保持 waiting: %+v", tm)
	}
	if info, _ := s.Get("backup.timer"); info.NextRetry != "" {
		t.Errorf("一次性触发后不该再排班: %+v", info)
	}
	s.Shutdown()
}

// 单元文件改了 reload 就地生效：新增单元能被扫到。
func TestSystemdReloadPicksUpNewUnit(t *testing.T) {
	root := t.TempDir()
	l := newLayout(root)
	s := newSdSupervisor(l, os.Stderr)
	if warn := s.Reload(); len(warn) != 0 || len(s.List()) != 0 {
		t.Fatalf("空盘上不该有单元: %v / %d", warn, len(s.List()))
	}
	writeServiceUnit(t, l, "late.service", "/bin/sleep 60", "Restart=no\n")
	if warn := s.Reload(); len(warn) != 0 {
		t.Fatalf("reload 警告: %v", warn)
	}
	if _, ok := s.Get("late.service"); !ok {
		t.Error("reload 后新单元没被扫到")
	}
}

// 周期扫描只拉起新发现的单元：已 enable 的新单元被 start，旧的停用单元不受影响。
func TestSystemdRescanDiscoversAndStartsNewUnit(t *testing.T) {
	root := t.TempDir()
	l := newLayout(root)
	// 启动前就有的单元，reload 之后手动 stop 掉：周期扫描不能把它拉回来
	writeServiceUnit(t, l, "old.service", "/bin/sleep 60", "Restart=no\n")
	enableUnit(t, l, "old.service")
	s := newSdSupervisor(l, os.Stderr)
	if warn := s.Reload(); len(warn) != 0 {
		t.Fatalf("reload 警告: %v", warn)
	}
	s.takeNewNames() // 初始扫到 old.service 算「已有」，清掉记录只盯之后新增的
	if err := s.Stop("old.service"); err != nil {
		t.Fatal(err)
	}

	// 容器运行中后装的单元（模拟 apt install ssh）：Enable=true
	writeServiceUnit(t, l, "ssh.service", "/bin/sleep 60", "Restart=no\n")
	enableUnit(t, l, "ssh.service")
	warn := s.Reload()
	if len(warn) != 0 {
		t.Fatalf("reload 警告: %v", warn)
	}
	fresh := s.takeNewNames()
	if len(fresh) != 1 || fresh[0] != "ssh.service" {
		t.Fatalf("新发现的单元不对: %v", fresh)
	}
	// 取走后记录清空：再 reload 不会重复返回同一批
	s.Reload()
	if again := s.takeNewNames(); len(again) != 0 {
		t.Fatalf("同一单元不该被重复报为新增: %v", again)
	}

	// StartNew 只拉新单元：ssh.service 起来，用户停掉的 old.service 保持 inactive
	s.StartNew(fresh)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if fi, _ := s.Get("ssh.service"); fi.State == string(sdActive) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if fi, _ := s.Get("ssh.service"); fi.State != string(sdActive) {
		t.Errorf("新发现的单元没被自动拉起: %+v", fi)
	}
	if fi, _ := s.Get("old.service"); fi.State != string(sdInactive) {
		t.Errorf("周期扫描不该重启用户停掉的旧单元: %+v", fi)
	}
	s.Shutdown()
}

// 没有 [Install] 也没 enable 的新单元：被发现但不自动拉起（等待用户 enable）。
func TestSystemdRescanLeavesDisabledNewUnit(t *testing.T) {
	root := t.TempDir()
	l := newLayout(root)
	s := newSdSupervisor(l, os.Stderr)
	s.Reload()
	writeServiceUnit(t, l, "opt.service", "/bin/sleep 60", "Restart=no\n")
	if warn := s.Reload(); len(warn) != 0 {
		t.Fatalf("reload 警告: %v", warn)
	}
	fresh := s.takeNewNames()
	s.StartNew(fresh)
	if fi, ok := s.Get("opt.service"); !ok || fi.State != string(sdInactive) {
		t.Errorf("未 enable 的新单元不该被自动拉起: %+v", fi)
	}
}

// 带 ListenStream 的 socket 单元：周期扫描发现后按需拉起（waiting 握监听，不起进程）。
func TestSystemdRescanArmsNewSocket(t *testing.T) {
	root := t.TempDir()
	l := newLayout(root)
	s := newSdSupervisor(l, os.Stderr)
	s.Reload()
	// socket 单元要有 [Install] 才能被 enable 并按需拉起；监听路径落在测试根里（/run 只读）
	body := "[Unit]\nDescription=ssh.socket\n\n[Socket]\nListenStream=" + filepath.Join(root, "run", "ssh-test.sock") + "\nAccept=no\n[Install]\nWantedBy=multi-user.target\n"
	writeUnit(t, l, "ssh.socket", body)
	enableUnit(t, l, "ssh.socket")
	s.Reload()
	fresh := s.takeNewNames()
	s.StartNew(fresh)
	fi, ok := s.Get("ssh.socket")
	if !ok || fi.State != string(sdWaiting) {
		t.Fatalf("新 socket 单元该进入 waiting 并握监听: %+v", fi)
	}
	s.Shutdown()
}

func enableUnit(t *testing.T, l Layout, name string) {
	t.Helper()
	dir := filepath.Join(l.systemdWantsDir(), "multi-user.target.wants")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(l.systemdUnitDirs()[0], name), filepath.Join(dir, name)); err != nil {
		t.Fatal(err)
	}
}

// systemd 模式的 ctl socket 探活：resolveMode 该优先认 systemd。
func TestResolveModeWithRunningSupervisor(t *testing.T) {
	root := t.TempDir()
	l := newLayout(root)
	writeServiceUnit(t, l, "a.service", "/bin/sleep 60", "Restart=no\n")
	s := newSdSupervisor(l, os.Stderr)
	ln, err := listenCtl(l, ModeSystemd)
	if err != nil {
		t.Fatal(err)
	}
	go serveCtl(ln, s)
	defer ln.Close()
	defer os.Remove(l.ctlSockFor(ModeSystemd))

	m, err := resolveMode(l, "")
	if err != nil {
		t.Fatal(err)
	}
	if m != ModeSystemd {
		t.Errorf("有 systemd 监督进程在跑时该认 systemd，实际 %s", m)
	}
}

// 数字解析放这里只是为了 strconv 覆盖（readPidFile 的 Atoi）
func TestReadPidFile(t *testing.T) {
	root := t.TempDir()
	pidPath := filepath.Join(root, "pid")
	if err := os.WriteFile(pidPath, []byte("  42  \n"), 0o644); err != nil {
		t.Fatal(err)
	}
	l := newLayout(root)
	s := newSdSupervisor(l, os.Stderr)
	if got := s.readPidFile(pidPath); got != 42 {
		t.Errorf("readPidFile = %d，期望 42", got)
	}
	if got := s.readPidFile(filepath.Join(root, "missing")); got != 0 {
		t.Errorf("读不到的 pidfile 该返回 0，实际 %d", got)
	}
}

// 单元名解析：后缀补全、模板实例化、相近建议（对齐 systemctl 的单元名规则）。
func TestResolveUnit(t *testing.T) {
	root := t.TempDir()
	l := newLayout(root)
	// 普通单元 + 模板单元 + socket
	writeServiceUnit(t, l, "nginx.service", "/bin/sleep 60", "Restart=no\n")
	writeSocketUnit(t, l, "nginx.socket", "/run/nginx.sock")
	// 模板单元：%i 是实例名占位
	writeUnit(t, l, "sshd@.service", "[Unit]\nDescription=sshd template\n[Service]\nExecStart=/bin/echo inst=%i\n")

	s := newSdSupervisor(l, os.Stderr)
	if warn := s.Reload(); len(warn) != 0 {
		t.Fatalf("reload 警告: %v", warn)
	}

	cases := []struct {
		in   string
		want string
	}{
		{"nginx", "nginx.service"},         // 后缀补全 .service
		{"nginx.service", "nginx.service"}, // 精确
		{"nginx.socket", "nginx.socket"},   // socket 精确
		{"sshd@main", "sshd@main.service"}, // 模板实例化
	}
	for _, c := range cases {
		got, err := s.resolveUnit(c.in)
		if err != nil {
			t.Errorf("resolveUnit(%q) 意外报错: %v", c.in, err)
			continue
		}
		if got != c.want {
			t.Errorf("resolveUnit(%q) = %q，期望 %q", c.in, got, c.want)
		}
	}

	// 实例化后单元真实存在，且 %i 展开成实例名
	got, err := s.resolveUnit("sshd@main")
	if err != nil {
		t.Fatalf("resolveUnit(sshd@main) 报错: %v", err)
	}
	if got != "sshd@main.service" {
		t.Fatalf("模板实例名不对: %s", got)
	}
	if !strings.Contains(s.procs[got].unit.ExecStart, "inst=main") {
		t.Errorf("%%i 没展开成实例名: ExecStart=%q", s.procs[got].unit.ExecStart)
	}

	// 找不到时给相近建议，而不是干巴巴的 no_service
	_, err = s.resolveUnit("sshd")
	if err == nil {
		t.Fatal("resolveUnit(sshd) 该报错（只有模板，没有 sshd.service）")
	}
	code, args, ok := codedOf(err)
	if !ok || code != codeUnitSuggest {
		t.Fatalf("该返回相近建议错误码，实际 code=%q args=%v", code, args)
	}
	if len(args) < 2 || !strings.Contains(args[1], "sshd@.service") {
		t.Errorf("建议列表该包含模板单元 sshd@.service: %v", args)
	}
	// 完全无关的名字仍是 no_service
	_, err = s.resolveUnit("totally-missing")
	if err == nil {
		t.Fatal("resolveUnit(totally-missing) 该报错")
	}
	if code, _, ok := codedOf(err); !ok || code != codeNoService {
		t.Errorf("无关名字该回 no_service，实际 %q", code)
	}

	// 磁盘回退：supervisor 启动后新装的单元，无需 reload 也能被 resolveUnit 找到
	// （模拟 apache2 在 supervisor 运行期间被 apt 安装）
	writeServiceUnit(t, l, "apache2.service", "/bin/sleep 60", "Restart=no\n")
	got2, err := s.resolveUnit("apache2")
	if err != nil {
		t.Fatalf("resolveUnit(apache2) 磁盘回退该找到，实际报错: %v", err)
	}
	if got2 != "apache2.service" {
		t.Errorf("磁盘回退命中结果 = %q，期望 apache2.service", got2)
	}
	if _, ok := s.procs["apache2.service"]; !ok {
		t.Error("磁盘回退后 apache2.service 该进入 procs 表")
	}
}
