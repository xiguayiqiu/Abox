package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseMode(t *testing.T) {
	for _, c := range []struct {
		in, want string
		bad      bool
	}{
		{"systemd", "systemd", false},
		{"runit", "runit", false},
		{"SD", "systemd", false},
		{"sv", "runit", false},
		{"", "", true},
		{"foo", "", true},
	} {
		got, err := parseMode(c.in)
		if c.bad {
			if err == nil {
				t.Errorf("parseMode(%q) 该报错", c.in)
			}
			continue
		}
		if err != nil || string(got) != c.want {
			t.Errorf("parseMode(%q) = %v/%v，期望 %s", c.in, got, err, c.want)
		}
	}
}

// 三种盘上布局的自动判断，优先级 systemd → openrc → runit：
// 有 systemd 单元 → systemd；只有 openrc 脚本 → openrc；只有 runit 定义 → runit；
// 一个都不占 → systemd（默认）。
func TestDetectMode(t *testing.T) {
	cases := []struct {
		name    string
		prepare func(l Layout)
		want    Mode
	}{
		{"empty → systemd 默认", func(l Layout) {}, ModeSystemd},
		{"只有 runit 定义", func(l Layout) {
			writeRun(t, l, "nginx", "#!/bin/sh\nsleep 60\n", 0o755)
		}, ModeRunit},
		{"只有 openrc 脚本", func(l Layout) {
			writeOpenrcScript(t, l, "sshd", filepath.Join(t.TempDir(), "st"))
		}, ModeOpenrc},
		{"原生 runit /etc/sv", func(l Layout) {
			svDir := filepath.Join(l.Root, "etc", "sv", "sshd")
			if err := os.MkdirAll(svDir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(svDir, "run"), []byte("#!/bin/sh\nexec sleep 60\n"), 0o755); err != nil {
				t.Fatal(err)
			}
		}, ModeRunit},
		{"只有 systemd 单元", func(l Layout) {
			writeUnit(t, l, "nginx.service", "[Unit]\nDescription=n\n[Service]\nExecStart=/bin/sleep 60\n")
		}, ModeSystemd},
		{"runit + openrc → openrc 优先", func(l Layout) {
			writeRun(t, l, "old", "#!/bin/sh\nsleep 60\n", 0o755)
			writeOpenrcScript(t, l, "sshd", filepath.Join(t.TempDir(), "st"))
		}, ModeOpenrc},
		{"openrc + systemd → systemd 优先", func(l Layout) {
			writeOpenrcScript(t, l, "sshd", filepath.Join(t.TempDir(), "st"))
			writeUnit(t, l, "new.service", "[Unit]\nDescription=n\n[Service]\nExecStart=/bin/sleep 60\n")
		}, ModeSystemd},
		{"/usr/lib 单元但无 systemd 二进制 → 不算 systemd", func(l Layout) {
			// Alpine / Void 也往 /usr/lib/systemd/system 塞兼容单元；没有 systemd 本体不算
			dir := filepath.Join(l.Root, "usr", "lib", "systemd", "system")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "compat.service"),
				[]byte("[Service]\nExecStart=/bin/true\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}, ModeSystemd}, // 没有 openrc / runit 环境 → 回落到 systemd 默认
		{"/usr/lib 单元 + systemd 二进制 → systemd", func(l Layout) {
			dir := filepath.Join(l.Root, "usr", "lib", "systemd", "system")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "compat.service"),
				[]byte("[Service]\nExecStart=/bin/true\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			binDir := filepath.Join(l.Root, "usr", "lib", "systemd")
			if err := os.WriteFile(filepath.Join(binDir, "systemd"), []byte("#!/bin/sh\n"), 0o755); err != nil {
				t.Fatal(err)
			}
		}, ModeSystemd},
	}
	for _, c := range cases {
		root := t.TempDir()
		l := newLayout(root)
		c.prepare(l)
		if got := detectMode(l); got != c.want {
			t.Errorf("%s: detectMode = %s，期望 %s", c.name, got, c.want)
		}
	}
}

func TestCtlSockFor(t *testing.T) {
	l := newLayout(t.TempDir())
	if l.ctlSockFor(ModeRunit) != l.CtlSock {
		t.Errorf("runit 该沿用历史 socket 路径 %s，实际 %s", l.CtlSock, l.ctlSockFor(ModeRunit))
	}
	if l.ctlSockFor(ModeSystemd) == l.CtlSock {
		t.Error("systemd 的 socket 不能和 runit 共用，否则两个监督进程会互相踩")
	}
	if l.ctlSockFor(ModeOpenrc) == l.CtlSock || l.ctlSockFor(ModeOpenrc) == l.ctlSockFor(ModeSystemd) {
		t.Error("openrc 的 socket 要独立，三个监督进程不能共用")
	}
}

// loadServices 要把原生 runit（/etc/sv）的定义也收进来，且 /etc/arun.d 同名优先。
func TestLoadServicesIncludesNativeRunit(t *testing.T) {
	root := t.TempDir()
	l := newLayout(root)
	writeRun(t, l, "mine", "#!/bin/sh\nsleep 60\n", 0o755)
	// 原生 runit：/etc/sv/nginx 带 run、down、conf
	svDir := filepath.Join(root, "etc", "sv", "nginx")
	if err := os.MkdirAll(svDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(svDir, "run"), []byte("#!/bin/sh\nexec sleep 60\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(svDir, "down"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(svDir, "conf"), []byte("FOO=bar\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	svcs, warn := loadServices(l)
	if len(warn) != 0 {
		t.Fatalf("不该有警告: %v", warn)
	}
	byName := map[string]Service{}
	for _, sv := range svcs {
		byName[sv.Name] = sv
	}
	if sv, ok := byName["nginx"]; !ok {
		t.Fatalf("原生 runit 的 nginx 没被收进来: %v", byName)
	} else {
		if !sv.Down {
			t.Errorf("/etc/sv 的 down 文件没认: %+v", sv)
		}
		if len(sv.Env) != 1 || sv.Env[0] != "FOO=bar" {
			t.Errorf("/etc/sv 的 conf 没映射成环境: %+v", sv)
		}
	}
	if _, ok := byName["mine"]; !ok {
		t.Error("/etc/arun.d 的定义不该丢")
	}
}

func TestUnitKindAndServiceName(t *testing.T) {
	for _, c := range []struct{ name, kind string }{
		{"nginx.service", "service"},
		{"nginx.socket", "socket"},
		{"backup.timer", "timer"},
		{"readme.txt", ""},
	} {
		if got := unitKind(c.name); got != c.kind {
			t.Errorf("unitKind(%q) = %q，期望 %q", c.name, got, c.kind)
		}
	}
	for _, c := range []struct{ in, want string }{
		{"nginx.service", "nginx.service"},
		{"nginx.socket", "nginx.service"},
		{"backup.timer", "backup.service"},
	} {
		if got := serviceNameOf(c.in); got != c.want {
			t.Errorf("serviceNameOf(%q) = %q，期望 %q", c.in, got, c.want)
		}
	}
}

func writeUnit(t *testing.T, l Layout, name, body string) {
	t.Helper()
	dir := filepath.Join(l.systemdWantsDir())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}
