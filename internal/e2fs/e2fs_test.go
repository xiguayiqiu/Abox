package e2fs

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
)

// TestLookupOrder 验证查找顺序：ABOX_E2FSDIR > 内置 > PATH。
func TestLookupOrder(t *testing.T) {
	dir := t.TempDir()
	mustTool(t, dir, "mke2fs")
	t.Setenv("ABOX_E2FSDIR", dir)

	if p, src := Lookup("mke2fs"); p != filepath.Join(dir, "mke2fs") || src != SourceDir {
		t.Fatalf("ABOX_E2FSDIR 应最优先，得到 %q/%q", p, src)
	}
	if Path("nonexistent-tool") != "" {
		t.Fatal("不存在的工具不该有路径")
	}
	if got := Missing("nonexistent-tool", "mke2fs"); len(got) != 1 || got[0] != "nonexistent-tool" {
		t.Fatalf("Missing = %v", got)
	}
}

func TestCmdFromDirKeepsOwnConfig(t *testing.T) {
	dir := t.TempDir()
	mustTool(t, dir, "mke2fs")
	if err := os.WriteFile(filepath.Join(dir, "mke2fs.conf"), []byte("[defaults]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ABOX_E2FSDIR", dir)

	cmd, err := Cmd("mke2fs", "-v")
	if err != nil {
		t.Fatal(err)
	}
	if envValue(cmd.Env, "MKE2FS_CONFIG") != "" {
		t.Fatal("非内置来源的工具不该被改写 MKE2FS_CONFIG")
	}
}

// TestExtract 用假的 embed FS 走一遍解包：二进制要可执行、conf 要带上、
// 文件被删后能重新解出来。
func TestExtract(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ABOX_HOME", home)
	t.Setenv("ABOX_E2FSDIR", "")

	restore := useFakeBuiltin(t, fstest.MapFS{
		"d/mke2fs.conf": &fstest.MapFile{Data: []byte("[defaults]\n")},
		"d/VERSION":     &fstest.MapFile{Data: []byte("9.9.9\n")},
	})
	defer restore()

	dir := ensureBuiltin()
	if want := filepath.Join(home, "e2fs"); dir != want {
		t.Fatalf("解包目录 = %q，期望 %q", dir, want)
	}
	if builtinErr != "" {
		t.Fatalf("解包失败: %s", builtinErr)
	}
	if Version() != "9.9.9" {
		t.Fatalf("Version = %q", Version())
	}
	for _, n := range Tools {
		st, err := os.Stat(filepath.Join(dir, n))
		if err != nil {
			t.Fatalf("%s 没解出来: %v", n, err)
		}
		if st.Mode()&0o111 == 0 {
			t.Fatalf("%s 没有执行位（mode %v）", n, st.Mode())
		}
	}
	if _, src := Lookup("mke2fs"); src != SourceBuiltin {
		t.Fatalf("来源应是 builtin，得到 %q", src)
	}

	if b, err := os.ReadFile(filepath.Join(dir, ".ready")); err != nil || !strings.Contains(string(b), "9.9.9") {
		t.Fatalf(".ready 没写对: %q %v", string(b), err)
	}
	if err := os.Remove(filepath.Join(dir, "mke2fs")); err != nil {
		t.Fatal(err)
	}
	once = sync.Once{}
	if d := ensureBuiltin(); d != dir || Path("mke2fs") == "" {
		t.Fatalf("删掉工具后应重新解包：dir=%q path=%q", d, Path("mke2fs"))
	}
}

// TestExtractCmdUsesBundledConfig 内置 mke2fs 必须带上随包的 mke2fs.conf，
// 否则不同设备的默认特性不一致。
func TestExtractCmdUsesBundledConfig(t *testing.T) {
	t.Setenv("ABOX_HOME", t.TempDir())
	t.Setenv("ABOX_E2FSDIR", "")
	restore := useFakeBuiltin(t, fstest.MapFS{
		"d/mke2fs.conf": &fstest.MapFile{Data: []byte("[defaults]\n")},
		"d/VERSION":     &fstest.MapFile{Data: []byte("9.9.9\n")},
	})
	defer restore()

	cmd, err := Cmd("mke2fs", "-F", "/dev/null")
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(CacheDir(), "mke2fs.conf")
	if got := envValue(cmd.Env, "MKE2FS_CONFIG"); got != want {
		t.Fatalf("MKE2FS_CONFIG = %q，期望 %q", got, want)
	}
}

// TestExtractUnwritable 解包目录建不出来时要给出原因，不能静默假装成功。
func TestExtractUnwritable(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "afile")
	if err := os.WriteFile(blocker, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ABOX_E2FSDIR", filepath.Join(blocker, "e2fs"))
	restore := useFakeBuiltin(t, nil)
	defer restore()

	if dir := ensureBuiltin(); dir != "" {
		t.Fatalf("解包失败时不该返回目录，得到 %q", dir)
	}
	if builtinErr == "" {
		t.Fatal("Problem 里要说明失败原因")
	}
	if !strings.Contains(Problem(), "e2fs") {
		t.Fatalf("Problem = %q", Problem())
	}
}

// useFakeBuiltin 把内置数据换成一份内存里的假工具，返回恢复函数。
func useFakeBuiltin(t *testing.T, extra fstest.MapFS) func() {
	t.Helper()
	oldFS, oldDir, oldArch := dataFS, dataDir, dataArch
	mapFS := fstest.MapFS{}
	for _, n := range Tools {
		mapFS["d/"+n] = &fstest.MapFile{Data: []byte("#!/bin/sh\nexit 0\n"), Mode: 0o755}
	}
	for name, file := range extra {
		mapFS[name] = file
	}
	dataFS, dataDir, dataArch = mapFS, "d", "arm64"
	builtinDir, builtinErr = "", ""
	once = sync.Once{}
	return func() {
		dataFS, dataDir, dataArch = oldFS, oldDir, oldArch
		builtinDir, builtinErr = "", ""
		once = sync.Once{}
	}
}

func envValue(env []string, key string) string {
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, key+"="); ok {
			return v
		}
	}
	return ""
}

func mustTool(t *testing.T, dir, name string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}
