package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeRun(t *testing.T, l Layout, name, body string, mode os.FileMode) {
	t.Helper()
	dir := filepath.Join(l.DefDir, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "run"), []byte(body), mode); err != nil {
		t.Fatal(err)
	}
}

// 定义校验的每条规则都要能被警告说清：服务没被拉起来却没有原因，是最难查的。
func TestLoadServicesRules(t *testing.T) {
	root := t.TempDir()
	l := newLayout(root)
	writeRun(t, l, "good", "#!/bin/sh\nsleep 60\n", 0o755)
	writeRun(t, l, "noexec", "#!/bin/sh\nsleep 60\n", 0o644)
	writeRun(t, l, "disabled", "#!/bin/sh\nsleep 60\n", 0o755)
	if err := os.WriteFile(filepath.Join(l.DefDir, "disabled", "down"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	writeRun(t, l, "badpolicy", "#!/bin/sh\nsleep 60\n", 0o755)
	if err := os.WriteFile(filepath.Join(l.DefDir, "badpolicy", "restart"), []byte("sometimes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeRun(t, l, "badtimeout", "#!/bin/sh\nsleep 60\n", 0o755)
	if err := os.WriteFile(filepath.Join(l.DefDir, "badtimeout", "timeout"), []byte("soon\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(l.DefDir, "no-run-file"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(l.DefDir, ".hidden"), 0o755); err != nil {
		t.Fatal(err)
	}

	svcs, warn := loadServices(l)
	if len(svcs) != 2 {
		t.Fatalf("只剩两个可用定义: %+v / 警告 %v", svcs, warn)
	}
	// 断言只盯「谁被跳过」，不盯措辞：文案这轮刚瘦过身，绑死字句的测试
	// 只会逼下次改文案的人连测试一起改，而真正要保证的是每条规则都有交代
	joined := strings.Join(warn, "\n")
	for _, who := range []string{"noexec", "badpolicy", "badtimeout", "no-run-file"} {
		if !strings.Contains(joined, who) {
			t.Errorf("跳过列表里没有 %q：\n%s", who, joined)
		}
	}
	for _, w := range warn {
		if strings.TrimSpace(w) == "" {
			t.Error("有条跳过原因是空的，等于没交代")
		}
	}

	for _, sv := range svcs {
		if sv.Name == "disabled" && !sv.Down {
			t.Error("down 文件没被认成停用")
		}
		if sv.Name == "good" && (sv.Timeout != defaultStopGrace || sv.Restart != restartAlways) {
			t.Errorf("缺省值不对: %+v", sv)
		}
	}
	if strings.Contains(joined, ".hidden") {
		t.Error("点开头的目录不该刷屏")
	}
}

func TestOrderServices(t *testing.T) {
	root := t.TempDir()
	l := newLayout(root)
	writeRun(t, l, "web", "#!/bin/sh\nsleep 60\n", 0o755)
	writeRun(t, l, "db", "#!/bin/sh\nsleep 60\n", 0o755)
	writeRun(t, l, "loop-a", "#!/bin/sh\nsleep 60\n", 0o755)
	writeRun(t, l, "loop-b", "#!/bin/sh\nsleep 60\n", 0o755)
	for name, body := range map[string]string{
		"web":    "db\n",
		"loop-a": "loop-b\n",
		"loop-b": "loop-a\n",
	} {
		if err := os.WriteFile(filepath.Join(l.DefDir, name, "depends"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// 依赖一个不存在的名字：只告警，不拦启动
	writeRun(t, l, "lonely", "#!/bin/sh\nsleep 60\n", 0o755)
	if err := os.WriteFile(filepath.Join(l.DefDir, "lonely", "depends"), []byte("ghost\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	svcs, _ := loadServices(l)
	ordered, warn := orderServices(svcs)
	pos := map[string]int{}
	for i, sv := range ordered {
		pos[sv.Name] = i
	}
	if pos["db"] > pos["web"] {
		t.Errorf("db 该排在 web 前面: %v", pos)
	}
	joined := strings.Join(warn, "\n")
	if !strings.Contains(joined, "成环") || !strings.Contains(joined, "ghost 不存在") {
		t.Errorf("告警缺项：\n%s", joined)
	}
	if len(ordered) != len(svcs) {
		t.Errorf("排完不该丢服务: %d vs %d", len(ordered), len(svcs))
	}
}

func TestBackoffAndPolicy(t *testing.T) {
	if backoffFor(1) != time.Second || backoffFor(3) != 5*time.Second {
		t.Error("退避阶梯不对")
	}
	if backoffFor(99) != backoffSteps[len(backoffSteps)-1] {
		t.Error("超出阶梯该停在最长一级，不能无限指数增长")
	}
	if !wantRestart(restartAlways, 0, 0) {
		t.Error("always 该无条件再拉")
	}
	if wantRestart(restartOnFailure, 0, 0) || !wantRestart(restartOnFailure, 1, 0) {
		t.Error("on-failure 只该在失败时再拉")
	}
	if wantRestart(restartNo, 2, 0) {
		t.Error("no 不该再拉")
	}
}

func TestSafeNameAndSanitize(t *testing.T) {
	for _, bad := range []string{"", ".", "..", "/abs", "a b", "a/b"} {
		if safeName(bad) {
			t.Errorf("safeName(%q) 该是 false", bad)
		}
	}
	for _, good := range []string{"nginx", "a.b-c_1"} {
		if !safeName(good) {
			t.Errorf("safeName(%q) 该是 true", good)
		}
	}
	// 日志名净化：定义目录可能被手建，名字不能把日志写出 LogDir
	l := newLayout(t.TempDir())
	if p := l.logPath("../../etc/evil"); strings.Contains(p, "/etc/evil") {
		t.Errorf("日志路径逃出目录: %s", p)
	}
}

func TestTailLinesAndRotate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "x.log")
	var b strings.Builder
	for i := 1; i <= 500; i++ {
		b.WriteString("line")
		b.WriteString(strings.Repeat("p", 40))
		b.WriteString(strings.Repeat("0", i%7))
		b.WriteString("\n")
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	lines, err := tailLines(path, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 3 || !strings.HasPrefix(lines[2], "line") {
		t.Fatalf("尾部行数不对: %d", len(lines))
	}
	// 轮转只保留 keep 份，且当前文件重新从零开始
	w := newLogWriter(path, 1, 2)
	if err := w.open(); err != nil {
		t.Fatal(err)
	}
	w.writeOnce([]byte(strings.Repeat("z", 2048)))
	w.close()
	for _, want := range []string{"x.log", "x.log.1"} {
		if _, err := os.Stat(filepath.Join(dir, want)); err != nil {
			t.Errorf("轮转后该有 %s: %v", want, err)
		}
	}
}

// 真起子进程跑一遍启停与崩溃再拉：状态机光靠单测的假数据测不出来，
// 尤其是「Stop 之后 watch 不能再把服务拉回来」这条竞态。
func TestSuperviseStartStopAndRestart(t *testing.T) {
	if testing.Short() {
		t.Skip("要等真实子进程与退避窗口")
	}
	root := t.TempDir()
	l := newLayout(root)
	writeRun(t, l, "keep", "#!/bin/sh\nsleep 30\n", 0o755)
	writeRun(t, l, "flaky", "#!/bin/sh\nexit 7\n", 0o755)

	s := newSupervisor(l, os.Stderr)
	go s.janitor() // 自动再拉靠它，测试里不启就只剩显式启停
	if warn := s.Reload(); len(warn) != 0 {
		t.Fatalf("定义不该有警告: %v", warn)
	}
	if err := s.Start("keep"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	info, ok := s.Get("keep")
	if !ok || info.State != string(stRunning) || info.Pid <= 0 {
		t.Fatalf("keep 没在跑: %+v", info)
	}
	// 已在跑时再 Start 必须幂等，不能起出第二个
	before := info.Pid
	if err := s.Start("keep"); err != nil {
		t.Fatal(err)
	}
	if again, _ := s.Get("keep"); again.Pid != before {
		t.Errorf("重复 start 起了第二个进程: %d -> %d", before, again.Pid)
	}

	if err := s.Start("flaky"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if fi, _ := s.Get("flaky"); fi.Exits >= 2 && fi.State == string(stBackoff) {
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	if fi, _ := s.Get("flaky"); fi.Exits < 2 {
		t.Errorf("崩溃的服务没被自动再拉: %+v", fi)
	}

	if err := s.Stop("keep"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(600 * time.Millisecond)
	if fi, _ := s.Get("keep"); fi.State != string(stStopped) {
		t.Errorf("stop 之后状态不对: %+v", fi)
	}
	// Stop 之后 watch 收尾不能把它拉回来
	time.Sleep(1200 * time.Millisecond)
	if fi, _ := s.Get("keep"); fi.State == string(stRunning) {
		t.Error("显式停止后又被拉起来了")
	}
	s.Shutdown()
}

// 周期扫描只补新增：后装的服务被纳入并拉起，用户停掉的旧服务保持 stopped。
func TestRunitRescanDiscoversNewService(t *testing.T) {
	if testing.Short() {
		t.Skip("要等真实子进程")
	}
	root := t.TempDir()
	l := newLayout(root)
	// 启动前就有的服务，reload 之后手动 stop 掉：周期扫描不能把它拉回来
	writeRun(t, l, "old", "#!/bin/sh\nsleep 30\n", 0o755)
	s := newSupervisor(l, os.Stderr)
	if warn := s.Reload(); len(warn) != 0 {
		t.Fatalf("定义不该有警告: %v", warn)
	}
	if err := s.Start("old"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if err := s.Stop("old"); err != nil {
		t.Fatal(err)
	}

	// 容器运行中后装的「服务」（模拟 apt install ssh 后写了定义）
	writeRun(t, l, "ssh", "#!/bin/sh\nsleep 30\n", 0o755)
	fresh, warn := s.reloadNew()
	if len(warn) != 0 {
		t.Fatalf("加载警告: %v", warn)
	}
	if len(fresh) != 1 || fresh[0] != "ssh" {
		t.Fatalf("新发现的定义不对: %v", fresh)
	}
	// 再扫一次：已纳入的不重复报
	if again, _ := s.reloadNew(); len(again) != 0 {
		t.Fatalf("同一服务不该被重复报为新增: %v", again)
	}

	s.StartNew(fresh)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if fi, _ := s.Get("ssh"); fi.State == string(stRunning) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if fi, _ := s.Get("ssh"); fi.State != string(stRunning) {
		t.Errorf("新发现的服务没被自动拉起: %+v", fi)
	}
	if fi, _ := s.Get("old"); fi.State != string(stStopped) {
		t.Errorf("周期扫描不该重启用户停掉的旧服务: %+v", fi)
	}
	s.Shutdown()
}

// 周期扫描发现带 listen 的新服务：握起监听进入 waiting，不直接起进程。
func TestRunitRescanArmsNewListenService(t *testing.T) {
	root := t.TempDir()
	l := newLayout(root)
	s := newSupervisor(l, os.Stderr)
	s.Reload()
	writeRun(t, l, "proxy", "#!/bin/sh\nsleep 30\n", 0o755)
	if err := os.WriteFile(filepath.Join(l.DefDir, "proxy", "listen"), []byte("127.0.0.1:0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(l.DefDir, "proxy", "forward"), []byte("127.0.0.1:22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fresh, _ := s.reloadNew()
	s.StartNew(fresh)
	fi, ok := s.Get("proxy")
	if !ok || fi.State != string(stWaiting) || len(fi.Listen) == 0 {
		t.Fatalf("带 listen 的新服务该进入 waiting 并握监听: %+v", fi)
	}
	// waiting 状态不能又被 StartNew 拉起成进程
	s.StartNew(fresh)
	if fi, _ := s.Get("proxy"); fi.State != string(stWaiting) {
		t.Errorf("waiting 服务不该被 StartNew 拉成进程: %+v", fi)
	}
	s.Shutdown()
}
