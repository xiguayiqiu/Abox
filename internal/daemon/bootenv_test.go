package daemon

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseShellEnvSkipsVolatileAndMarkerPrefix(t *testing.T) {
	out := "welcome to alpine\n" + bootEnvMark +
		"PATH=/bin\x00HOME=/root\x00_=/bin/sh\x00SHLVL=1\x00ABOX_X=1\x00EMPTY=\x00"
	env := parseShellEnv([]byte(out))
	got := map[string]string{}
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		got[k] = v
	}
	if got["PATH"] != "/bin" || got["ABOX_X"] != "1" {
		t.Fatalf("登录环境没解析对: %v", env)
	}
	if _, ok := got["HOME"]; ok {
		t.Fatalf("HOME 属于身份变量，应由会话自己给: %v", env)
	}
	if _, ok := got["_"]; ok {
		t.Fatalf("_ 是当时进程的变量，不该继承: %v", env)
	}
}

func TestParseShellEnvWithoutMarkerIsIgnored(t *testing.T) {
	if env := parseShellEnv([]byte("PATH=/bin\x00A=1\x00")); env != nil {
		t.Fatalf("没有标记的横幅输出不该当环境: %v", env)
	}
}

func TestReadPamEnv(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "etc"), 0o755); err != nil {
		t.Fatal(err)
	}
	body := "# comment\nPATH=\"/opt/bin:$PATH\"\nEMPTY=\nBAD LINE\nLANG=zh_CN.UTF-8\n"
	if err := os.WriteFile(filepath.Join(root, "etc/environment"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	env := readPamEnv(root)
	got := map[string]string{}
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		got[k] = v
	}
	if got["PATH"] != "/opt/bin:$PATH" {
		t.Fatalf("引号应去掉且不做展开: %v", env)
	}
	if got["LANG"] != "zh_CN.UTF-8" || got["EMPTY"] != "" {
		t.Fatalf("解析结果不对: %v", env)
	}
	if _, ok := got["BAD LINE"]; ok {
		t.Fatalf("非法键不该进来: %v", env)
	}
}

func TestOverlayEnvLastWins(t *testing.T) {
	base := []string{"PATH=/bin", "A=1", "B=old"}
	extra := []string{"A=2", "PATH=/opt/bin"}
	got := overlayEnv(base, extra)
	if len(got) != 3 {
		t.Fatalf("同名键应合并成一个: %v", got)
	}
	vals := map[string]string{}
	for _, kv := range got {
		k, v, _ := strings.Cut(kv, "=")
		vals[k] = v
	}
	if vals["PATH"] != "/opt/bin" || vals["A"] != "2" || vals["B"] != "old" {
		t.Fatalf("后者应覆盖前者: %v", got)
	}
}

func TestBaseEnvPrecedenceForLocale(t *testing.T) {
	// 容器 /etc/environment 必须压过客户端兜底（App 终端会塞 LANG=C.UTF-8）
	h := &holder{envShell: "/bin/sh", pamEnv: []string{"LANG=zh_CN.UTF-8"}}
	env := h.baseEnv(sessionSpec{EnvFallback: []string{"LANG=C.UTF-8"}})
	if got := envValue(env, "LANG"); got != "zh_CN.UTF-8" {
		t.Fatalf("/etc/environment 应压过客户端兜底，得到 %q", got)
	}

	// 登录快照（profile/rc）也压过兜底
	h.bootEnv = []string{"LANG=zh_CN.UTF-8", "ABOX_PROFILE=1"}
	env = h.baseEnv(sessionSpec{LoginEnv: true, EnvFallback: []string{"LANG=C.UTF-8"}})
	if got := envValue(env, "LANG"); got != "zh_CN.UTF-8" || envValue(env, "ABOX_PROFILE") != "1" {
		t.Fatalf("登录快照应生效: %v", env)
	}

	// 显式 --env 仍然最后压过一切，LANG 也不例外
	env = h.baseEnv(sessionSpec{
		LoginEnv:    true,
		EnvFallback: []string{"LANG=C.UTF-8"},
		Env:         []string{"LANG=en_US.UTF-8"},
	})
	if got := envValue(env, "LANG"); got != "en_US.UTF-8" {
		t.Fatalf("显式 env 应最高优先级，得到 %q", got)
	}

	// 容器没配置时，客户端语言才作为兜底使用
	h2 := &holder{envShell: "/bin/sh"}
	env = h2.baseEnv(sessionSpec{EnvFallback: []string{"LANG=C.UTF-8"}})
	if got := envValue(env, "LANG"); got != "C.UTF-8" {
		t.Fatalf("没有容器配置时应落到兜底，得到 %q", got)
	}
}
