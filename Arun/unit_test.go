package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 一个完整 service 单元的解析：引号命令行、默认值、多值、systemd 时间别名。
func TestParseServiceUnit(t *testing.T) {
	root := t.TempDir()
	l := newLayout(root)
	body := `# 注释行
[Unit]
Description=My nginx
After=network.target
Wants=logrotate.service

[Service]
Type=simple
ExecStart=/usr/sbin/nginx -c "/etc/nginx/nginx.conf" -g 'daemon off;'
Restart=on-failure
RestartSec=3
TimeoutStopSec=5min
User=www-data
Environment=FOO=bar BAZ=qux
EnvironmentFile=-/etc/default/nginx
KillMode=mixed
WorkingDirectory=/srv

[Install]
WantedBy=multi-user.target
`
	writeUnit(t, l, "nginx.service", body)
	u, err := parseUnitFile(l, "nginx.service", filepath.Join(l.systemdWantsDir(), "nginx.service"))
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if u.Desc != "My nginx" || u.Kind != "service" {
		t.Errorf("Unit 段没解析对: %+v", u)
	}
	if u.ExecStart != "/usr/sbin/nginx -c \"/etc/nginx/nginx.conf\" -g 'daemon off;'" {
		t.Errorf("ExecStart 没保留引号原样: %q", u.ExecStart)
	}
	if args := splitSystemdArgs(u.ExecStart); len(args) != 5 || args[2] != "/etc/nginx/nginx.conf" || args[4] != "daemon off;" {
		t.Errorf("splitSystemdArgs 拆错了: %v", args)
	}
	if u.Restart != "on-failure" || u.RestartSec != 3*time.Second {
		t.Errorf("Restart 段没解析对: %+v", u)
	}
	if u.TimeoutStopSec != 5*time.Minute {
		t.Errorf("TimeoutStopSec=5min 该是 5 分钟: %v", u.TimeoutStopSec)
	}
	if u.User != "www-data" || u.WorkingDirectory != "/srv" || u.KillMode != "mixed" {
		t.Errorf("Service 段字段没解析对: %+v", u)
	}
	if len(u.Environment) != 2 || u.Environment[0] != "FOO=bar" {
		t.Errorf("Environment 多值没解析对: %v", u.Environment)
	}
	if len(u.EnvironmentFiles) != 1 || u.EnvironmentFiles[0] != "/etc/default/nginx" {
		t.Errorf("EnvironmentFile 没解析对: %v", u.EnvironmentFiles)
	}
	if len(u.WantedBy) != 1 || u.WantedBy[0] != "multi-user.target" {
		t.Errorf("Install 段没解析对: %v", u.WantedBy)
	}
	// 默认值对齐 systemd：Restart 缺省 no、KillMode 缺省 control-group
	writeUnit(t, l, "min.service", "[Service]\nExecStart=/bin/sleep 1\n")
	m, err := parseUnitFile(l, "min.service", filepath.Join(l.systemdWantsDir(), "min.service"))
	if err != nil {
		t.Fatal(err)
	}
	if m.Restart != "no" || m.KillMode != "control-group" || m.ServiceType != "simple" {
		t.Errorf("systemd 默认值不对: %+v", m)
	}
}

// 「-」前缀（systemd 的失败不致命 / 文件不存在不报错）要剥掉：
// ExecStart=-/usr/sbin/sshd 不能把「-/usr/sbin/sshd」当可执行文件名去 fork。
func TestUnitStripNegatePrefix(t *testing.T) {
	root := t.TempDir()
	l := newLayout(root)
	body := `[Unit]
Description=sshd template

[Service]
EnvironmentFile=-/etc/default/ssh
ExecStart=-/usr/sbin/sshd -i $SSHD_OPTS
`
	writeUnit(t, l, "sshd@.service", body)
	u, err := parseUnitFile(l, "sshd@.service", filepath.Join(l.systemdWantsDir(), "sshd@.service"))
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if u.ExecStart != "/usr/sbin/sshd -i $SSHD_OPTS" {
		t.Errorf("ExecStart 的「-」前缀该剥掉: %q", u.ExecStart)
	}
	if len(u.EnvironmentFiles) != 1 || u.EnvironmentFiles[0] != "/etc/default/ssh" {
		t.Errorf("EnvironmentFile 的「-」前缀该剥掉: %v", u.EnvironmentFiles)
	}
	// 双横线开头的正常参数不能剥（如 --daemon）
	if got := stripNegatePrefix("--daemon"); got != "--daemon" {
		t.Errorf("-- 开头参数不该剥: %q", got)
	}
}

// RuntimeDirectory 要解析进 Unit，并能在启动时把 /run/<名> 建出来。
func TestRuntimeDirectory(t *testing.T) {
	root := t.TempDir()
	l := newLayout(root)
	body := `[Unit]
Description=sshd

[Service]
RuntimeDirectory=sshd
RuntimeDirectoryMode=0755
ExecStart=/usr/sbin/sshd -D
`
	writeUnit(t, l, "sshd.service", body)
	u, err := parseUnitFile(l, "sshd.service", filepath.Join(l.systemdWantsDir(), "sshd.service"))
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if u.RuntimeDirectory != "sshd" || u.RuntimeDirectoryMode != "0755" {
		t.Errorf("RuntimeDirectory 没解析对: %q %q", u.RuntimeDirectory, u.RuntimeDirectoryMode)
	}

	// 启动时建目录：prepareRuntimeDir 按 layout.Root 前缀建 <Root>/run/sshd
	s := newSdSupervisor(l, os.Stderr)
	s.prepareRuntimeDir(u)
	st, err := os.Stat(filepath.Join(root, "run", "sshd"))
	if err != nil {
		t.Fatalf("prepareRuntimeDir 应建 <Root>/run/sshd: %v", err)
	}
	if !st.IsDir() {
		t.Error("<Root>/run/sshd 应是目录")
	}
}

// Exec* 里的 $VAR/${VAR} 从服务环境展开；未定义或值为空时整个参数删掉。
func TestExpandExecArgs(t *testing.T) {
	env := []string{"SSHD_OPTS=", "PORT=22", "NAME=web", "RAW=$100"}
	cases := []struct {
		in   []string
		want []string
	}{
		// SSHD_OPTS 空 → $SSHD_OPTS 参数删掉
		{[]string{"/usr/sbin/sshd", "-D", "$SSHD_OPTS"}, []string{"/usr/sbin/sshd", "-D"}},
		// 有值展开
		{[]string{"/bin/echo", "$PORT"}, []string{"/bin/echo", "22"}},
		// ${} 形式
		{[]string{"/bin/echo", "${NAME}-x"}, []string{"/bin/echo", "web-x"}},
		// 混合：非变量参数原样保留
		{[]string{"-D", "$SSHD_OPTS", "-p", "$PORT"}, []string{"-D", "-p", "22"}},
		// $$ 转义为字面 $
		{[]string{"/bin/echo", "$$100"}, []string{"/bin/echo", "$100"}},
	}
	for _, c := range cases {
		got := expandExecArgs(c.in, env)
		if len(got) != len(c.want) {
			t.Errorf("expandExecArgs(%v) = %v，期望 %v", c.in, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("expandExecArgs(%v) = %v，期望 %v", c.in, got, c.want)
				break
			}
		}
	}
}

// 续行、分号注释、% 占位符。
func TestUnitScanContinuation(t *testing.T) {
	root := t.TempDir()
	l := newLayout(root)
	body := "; 分号注释\n[Service]\nExecStart=/bin/echo one \\\n two \\\n three\n"
	writeUnit(t, l, "x.service", body)
	u, err := parseUnitFile(l, "x.service", filepath.Join(l.systemdWantsDir(), "x.service"))
	if err != nil {
		t.Fatal(err)
	}
	if args := splitSystemdArgs(u.ExecStart); len(args) != 4 || args[1] != "one" || args[3] != "three" {
		t.Errorf("续行没接上: %q（拆成 %v）", u.ExecStart, args)
	}
}

func TestSpecifierExpansion(t *testing.T) {
	root := t.TempDir()
	l := newLayout(root)
	writeUnit(t, l, "nginx.service", "[Service]\nExecStart=/bin/echo %n %p %i\n")
	u, err := parseUnitFile(l, "nginx.service", filepath.Join(l.systemdWantsDir(), "nginx.service"))
	if err != nil {
		t.Fatal(err)
	}
	if u.ExecStart != "/bin/echo nginx.service nginx " {
		t.Errorf("占位符没展开: %q", u.ExecStart)
	}
}

func TestParseSocketAndTimerUnits(t *testing.T) {
	root := t.TempDir()
	l := newLayout(root)
	writeUnit(t, l, "nginx.socket", `[Unit]
Description=nginx socket

[Socket]
ListenStream=8080
ListenStream=/run/nginx.sock
Accept=no
`)
	u, err := parseUnitFile(l, "nginx.socket", filepath.Join(l.systemdWantsDir(), "nginx.socket"))
	if err != nil {
		t.Fatal(err)
	}
	if u.Kind != "socket" || len(u.Listen) != 2 || u.Listen[0] != "8080" || u.Accept {
		t.Errorf("socket 单元没解析对: %+v", u)
	}
	writeUnit(t, l, "backup.timer", `[Unit]
Description=backup timer

[Timer]
OnCalendar=*-*-* 02:00:00
OnBootSec=5min
OnUnitActiveSec=1h
Persistent=true
Unit=backup.service

[Install]
WantedBy=timers.target
`)
	tu, err := parseUnitFile(l, "backup.timer", filepath.Join(l.systemdWantsDir(), "backup.timer"))
	if err != nil {
		t.Fatal(err)
	}
	if tu.Kind != "timer" || len(tu.OnCalendar) != 1 || tu.OnCalendar[0] != "*-*-* 02:00:00" {
		t.Errorf("timer 单元没解析对: %+v", tu)
	}
	if tu.OnBootSec != 5*time.Minute || tu.OnUnitActiveSec != time.Hour || !tu.Persistent {
		t.Errorf("timer 字段没解析对: %+v", tu)
	}
	if tu.TimerUnit != "backup.service" || len(tu.WantedBy) != 1 {
		t.Errorf("timer Unit/Install 没解析对: %+v", tu)
	}
}

// loadUnits 的覆盖规则与 enable 状态：/etc 覆盖 /usr/lib，.wants symlink 标 enabled。
func TestLoadUnitsPrecedenceAndEnabled(t *testing.T) {
	root := t.TempDir()
	l := newLayout(root)
	etc := filepath.Join(l.systemdWantsDir())
	usr := filepath.Join(l.Root, "usr", "lib", "systemd", "system")
	if err := os.MkdirAll(etc, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(usr, 0o755); err != nil {
		t.Fatal(err)
	}
	// /etc 与 /usr/lib 各放一个同名单元：/etc 赢
	if err := os.WriteFile(filepath.Join(usr, "dup.service"), []byte("[Service]\nExecStart=/bin/usr\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(etc, "dup.service"), []byte("[Service]\nExecStart=/bin/etc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 一个带 [Install] 的单元 + 一个 enable symlink
	if err := os.WriteFile(filepath.Join(usr, "app.service"), []byte("[Service]\nExecStart=/bin/app\n[Install]\nWantedBy=multi-user.target\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wants := filepath.Join(etc, "multi-user.target.wants")
	if err := os.MkdirAll(wants, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(usr, "app.service"), filepath.Join(wants, "app.service")); err != nil {
		t.Fatal(err)
	}

	units, warn := loadUnits(l)
	if len(warn) != 0 {
		t.Fatalf("不该有警告: %v", warn)
	}
	byName := map[string]*Unit{}
	for _, u := range units {
		byName[u.Name] = u
	}
	if dup := byName["dup.service"]; dup == nil || !strings.HasSuffix(dup.ExecStart, "/bin/etc") {
		t.Errorf("/etc 没覆盖 /usr/lib 的同名单元: %+v", dup)
	}
	if app := byName["app.service"]; app == nil || !app.Enabled {
		t.Errorf("有 .wants symlink 的单元该标 enabled: %+v", app)
	}
	if stat := byName["dup.service"]; stat != nil && stat.Enabled {
		t.Error("没有 Install 段也没有 symlink 的单元不该被误标 enabled")
	}
}
