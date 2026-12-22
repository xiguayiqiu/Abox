package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 写一个假的 OpenRC 初始化脚本：用 state 目录里的 on 文件模拟服务在跑，
// pidfile 指向 state/pid。status 按 OpenRC 惯例输出 started/stopped 并回 0/3。
func writeOpenrcScript(t *testing.T, l Layout, name, stateDir string) {
	t.Helper()
	body := fmt.Sprintf(`#!/bin/sh
STATE=%q
pidfile=%q
case "$1" in
  start)
    mkdir -p "$STATE"
    : > "$STATE/on"
    echo 42 > "$STATE/pid"
    ;;
  stop)
    rm -f "$STATE/on" "$STATE/pid"
    ;;
  status)
    if [ -f "$STATE/on" ]; then echo " * status: started"; exit 0; fi
    echo " * status: stopped"; exit 3
    ;;
  restart)
    rm -f "$STATE/on"
    ;;
esac
`, stateDir, filepath.Join(stateDir, "pid"))
	dir := l.openrcInitDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

// 加载只认可执行脚本，跳过 rcS/functions.sh 这类框架文件与不可执行文件。
func TestOpenrcLoadServices(t *testing.T) {
	root := t.TempDir()
	l := newLayout(root)
	writeOpenrcScript(t, l, "sshd", filepath.Join(root, "st"))
	writeOpenrcScript(t, l, "rcS", filepath.Join(root, "st2")) // 框架文件，跳过
	// 不可执行的普通文件，跳过
	if err := os.WriteFile(filepath.Join(l.openrcInitDir(), "README"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	svcs := loadOpenrcServices(l)
	if len(svcs) != 1 || svcs[0].name != "sshd" {
		t.Fatalf("该只剩 sshd: %+v", svcs)
	}
	if svcs[0].pidFile == "" || !strings.Contains(svcs[0].pidFile, "st/pid") {
		t.Errorf("pidfile 没从脚本里解析出来: %q", svcs[0].pidFile)
	}
}

func TestParseOpenrcScript(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sshd")
	body := "#!/sbin/openrc-run\ncommand=\"/usr/sbin/sshd\"\npidfile=\"/run/sshd.pid\"\ncommand_args=\"-D\"\n"
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	pidFile, command := parseOpenrcScript(path)
	if pidFile != "/run/sshd.pid" || command != "/usr/sbin/sshd" {
		t.Errorf("解析不对: pidfile=%q command=%q", pidFile, command)
	}
}

// OpenRC 监督器的启停与实时状态：状态按脚本 status 问，不存期望态。
func TestOpenrcSupervisorStartStopStatus(t *testing.T) {
	if testing.Short() {
		t.Skip("要跑子进程脚本")
	}
	root := t.TempDir()
	l := newLayout(root)
	state := filepath.Join(root, "state")
	writeOpenrcScript(t, l, "sshd", state)

	s := newOpenrcSupervisor(l, os.Stderr)
	if warn := s.Reload(); len(warn) != 0 {
		t.Fatalf("不该有警告: %v", warn)
	}
	if err := s.Start("sshd"); err != nil {
		t.Fatal(err)
	}
	info, ok := s.Get("sshd")
	if !ok || info.State != string(stRunning) {
		t.Fatalf("start 后该 running: %+v", info)
	}
	// 幂等：已在跑再 start 不报错
	if err := s.Start("sshd"); err != nil {
		t.Fatalf("重复 start 该幂等: %v", err)
	}
	if err := s.Stop("sshd"); err != nil {
		t.Fatal(err)
	}
	info, _ = s.Get("sshd")
	if info.State != string(stStopped) {
		t.Errorf("stop 后该 stopped: %+v", info)
	}
	// 不存在的服务要报错
	if err := s.Start("ghost"); err == nil {
		t.Error("启动不存在的服务该报错")
	}
}

// OpenRC 的 enable/disable 是 runlevel symlink（默认 default 级）。
func TestOpenrcEnableDisable(t *testing.T) {
	root := t.TempDir()
	l := newLayout(root)
	writeOpenrcScript(t, l, "sshd", filepath.Join(root, "state"))
	s := newOpenrcSupervisor(l, os.Stderr)
	s.Reload()

	if err := s.SetEnabled("sshd", true); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(l.openrcRunlevelDir(), "default", "sshd")
	if _, err := os.Lstat(link); err != nil {
		t.Errorf("enable 该建 runlevel symlink: %v", err)
	}
	if info, _ := s.Get("sshd"); info.Down {
		t.Errorf("enable 后不该标 down: %+v", info)
	}
	if err := s.SetEnabled("sshd", false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(link); err == nil {
		t.Error("disable 该删掉 symlink")
	}
	if info, _ := s.Get("sshd"); !info.Down {
		t.Errorf("disable 后该标 down: %+v", info)
	}
}

// openrc 模式周期重扫：后装的 /etc/init.d 脚本会被动态纳入管理（与 runit/systemd 一致），
// 已有服务不受影响，没有新服务时静默。
func TestOpenrcRescanDiscoversNewService(t *testing.T) {
	root := t.TempDir()
	l := newLayout(root)
	state := filepath.Join(root, "state")
	writeOpenrcScript(t, l, "sshd", state)
	s := newOpenrcSupervisor(l, os.Stderr)
	if warn := s.Reload(); len(warn) != 0 {
		t.Fatalf("不该有警告: %v", warn)
	}
	if _, ok := s.Get("sshd"); !ok {
		t.Fatal("初始该有 sshd")
	}
	if _, ok := s.Get("newsvc"); ok {
		t.Fatal("新服务不该提前存在")
	}
	// 后装的脚本：周期扫描只把它纳入，不碰已有服务
	writeOpenrcScript(t, l, "newsvc", state)
	fresh, warn := s.reloadNew()
	if len(warn) != 0 {
		t.Fatalf("不该有警告: %v", warn)
	}
	if len(fresh) != 1 || fresh[0] != "newsvc" {
		t.Fatalf("该只报新增 newsvc: %v", fresh)
	}
	if _, ok := s.Get("newsvc"); !ok {
		t.Error("newsvc 没被纳入管理")
	}
	if _, ok := s.Get("sshd"); !ok {
		t.Error("已有服务不该被丢掉")
	}
	// 再扫一次：没有新服务，fresh 应为空
	if fresh, _ := s.reloadNew(); len(fresh) != 0 {
		t.Errorf("没有新服务时不该报新增: %v", fresh)
	}
}

// openrc add 生成原生初始化脚本 + conf.d 环境文件，映射 systemd 风格的参数。
func TestOpenrcAddWritesScript(t *testing.T) {
	root := t.TempDir()
	l := newLayout(root)
	if err := openrcAdd(l, []string{"sshd", "--cmd", "/usr/sbin/sshd -D",
		"--env", "A=1,B=2", "--no-start"}); err != nil {
		t.Fatalf("add 失败: %v", err)
	}
	path := filepath.Join(l.openrcInitDir(), "sshd")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("脚本没写: %v", err)
	}
	txt := string(b)
	for _, want := range []string{`command="/usr/sbin/sshd"`, `command_args="-D"`,
		"pidfile=\"/run/sshd.pid\"", "respawn_delay=1"} {
		if !strings.Contains(txt, want) {
			t.Errorf("脚本缺 %s:\n%s", want, txt)
		}
	}
	conf, err := os.ReadFile(filepath.Join(l.openrcConfDir(), "sshd"))
	if err != nil || !strings.Contains(string(conf), "A=1") {
		t.Errorf("conf.d 环境文件没写: %v", err)
	}
	if st, _ := os.Stat(path); st.Mode()&0o111 == 0 {
		t.Error("脚本该可执行")
	}
	// rm 删除脚本 + conf.d
	if err := openrcRm(l, "sshd"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("rm 后脚本还在: %v", err)
	}
}
