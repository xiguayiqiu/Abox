package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMergeEnvExtraWins(t *testing.T) {
	base := []string{"PATH=/bin", "LANG=C", "A=1"}
	extra := []string{"PATH=/opt/bin", "A=2"}
	got := mergeEnv(base, extra)
	if len(got) != 3 {
		t.Fatalf("同名键应合并成一个: %v", got)
	}
	vals := map[string]string{}
	for _, kv := range got {
		k, v, ok := cutKV(kv)
		if !ok {
			continue
		}
		vals[k] = v
	}
	if vals["PATH"] != "/opt/bin" || vals["A"] != "2" || vals["LANG"] != "C" {
		t.Fatalf("服务自定义变量应覆盖继承值: %v", got)
	}
}

func TestEnvDefaultKeepsInherited(t *testing.T) {
	env := envDefault([]string{"PATH=/custom"}, "PATH", "/bin")
	if len(env) != 1 || env[0] != "PATH=/custom" {
		t.Fatalf("已有键不该被默认值覆盖: %v", env)
	}
	env = envDefault(env, "ARUN", "1")
	if len(env) != 2 {
		t.Fatalf("缺的键应补上: %v", env)
	}
}

// baseEnv 的 PATH 必须强制指向容器标准目录：父进程是 Android 的 abox/终端，
// 继承来的窄 PATH（/system/bin 等）会让脚本类服务（apache2ctl）报 code=127。
func TestBaseEnvForcesContainerPath(t *testing.T) {
	t.Setenv("PATH", "/data/local/abox/bin:/system/bin")
	l := newLayout(t.TempDir())
	env := baseEnv(l)
	got := ""
	for _, kv := range env {
		if k, v, ok := cutKV(kv); ok && k == "PATH" {
			got = v
		}
	}
	if got != "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin" {
		t.Fatalf("PATH 应被强制覆盖为容器标准目录，实际 %q", got)
	}
}

// ensureRuntimeDirs 补齐服务运行所需的基础目录（/run/lock、/run/openrc、/tmp），
// 容器 /run 挂 tmpfs 每次启动清空，supervisor 启动时兜底创建。
func TestEnsureRuntimeDirs(t *testing.T) {
	root := t.TempDir()
	l := newLayout(root)
	l.ensureRuntimeDirs()

	for _, d := range []string{"run/lock", "run/openrc", "tmp"} {
		st, err := os.Stat(filepath.Join(root, d))
		if err != nil {
			t.Fatalf("ensureRuntimeDirs 应创建 %s: %v", d, err)
		}
		if !st.IsDir() {
			t.Errorf("%s 应是目录", d)
		}
	}
	// /tmp 必须 1777（sticky + 全局可写），MkdirAll 受 umask 影响要显式保证
	tmpSt, _ := os.Stat(filepath.Join(root, "tmp"))
	if perm := tmpSt.Mode().Perm(); perm != 0o777 {
		t.Errorf("tmp 权限应为 1777，实际 %o", perm)
	}
	if tmpSt.Mode()&os.ModeSticky == 0 {
		t.Error("tmp 应带 sticky 位")
	}
	// OpenRC 的 softlevel 标记（rc-service 依赖它）
	soft := filepath.Join(root, "run", "openrc", "softlevel")
	if b, err := os.ReadFile(soft); err != nil || len(b) == 0 {
		t.Errorf("应创建 softlevel 标记: %v %q", err, b)
	}
}

func cutKV(kv string) (string, string, bool) {
	for i := 0; i < len(kv); i++ {
		if kv[i] == '=' {
			return kv[:i], kv[i+1:], true
		}
	}
	return "", "", false
}
