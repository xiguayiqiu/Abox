package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallCreatesLayout(t *testing.T) {
	root := t.TempDir()
	l := newLayout(root)
	if err := runInstall(l, nil); err != nil {
		t.Fatalf("install 失败: %v", err)
	}

	bin := filepath.Join(l.Root, installBinSub)
	if !isExecutable(bin) {
		t.Fatalf("%s 不存在或不可执行", bin)
	}
	if got := readTrim(bin + ".version"); got != VERSION {
		t.Errorf("版本标记 = %q，期望 %q", got, VERSION)
	}
	for _, d := range []string{l.DefDir, l.LogDir, filepath.Dir(filepath.Join(l.Root, installInitSub))} {
		if st, err := os.Stat(d); err != nil || st.IsDir() == false {
			t.Errorf("目录 %s 没建出来: %v", d, err)
		}
	}
	initPath := filepath.Join(l.Root, installInitSub)
	b, err := os.ReadFile(initPath)
	if err != nil {
		t.Fatalf("自启脚本没写: %v", err)
	}
	if !strings.Contains(string(b), "exec arun init") {
		t.Errorf("自启脚本内容不对: %q", string(b))
	}
	if st, _ := os.Stat(initPath); st.Mode()&0o111 == 0 {
		t.Error("自启脚本没有可执行位")
	}

	// 幂等：再跑一次不该报错
	if err := runInstall(l, nil); err != nil {
		t.Fatalf("重复 install 失败: %v", err)
	}
}

// 旧版自启脚本里写的是 exec arun supervise：安装时迁移成 init。
func TestInstallMigratesOldInitScript(t *testing.T) {
	root := t.TempDir()
	l := newLayout(root)
	initPath := filepath.Join(l.Root, installInitSub)
	if err := os.MkdirAll(filepath.Dir(initPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(initPath, []byte("#!/bin/sh\nexec arun supervise\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := runInstall(l, nil); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(initPath)
	if !strings.Contains(string(b), "exec arun init") || strings.Contains(string(b), "supervise") {
		t.Errorf("旧脚本没迁移: %q", string(b))
	}
}

// 手改过的 00-arun 一律不碰：那是用户的文件。
func TestInstallKeepsCustomInitScript(t *testing.T) {
	root := t.TempDir()
	l := newLayout(root)
	initPath := filepath.Join(l.Root, installInitSub)
	if err := os.MkdirAll(filepath.Dir(initPath), 0o755); err != nil {
		t.Fatal(err)
	}
	custom := "#!/bin/sh\nexec arun init --my-flag\n"
	if err := os.WriteFile(initPath, []byte(custom), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := runInstall(l, nil); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(initPath); string(b) != custom {
		t.Errorf("手改的脚本被覆盖了: %q", string(b))
	}
}

// 二进制已是最新、但目录结构被清掉（用户只拷了个二进制进来）：
// install 仍须把结构补齐，且不重装二进制。
func TestInstallRepairsLayoutWhenBinaryCurrent(t *testing.T) {
	root := t.TempDir()
	l := newLayout(root)
	bin := filepath.Join(l.Root, installBinSub)
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		t.Fatal(err)
	}
	dummy := "#!/bin/sh\necho old\n"
	if err := os.WriteFile(bin, []byte(dummy), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin+".version", []byte(VERSION+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := runInstall(l, nil); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{l.DefDir, l.LogDir, filepath.Dir(filepath.Join(l.Root, installInitSub))} {
		if st, err := os.Stat(d); err != nil || !st.IsDir() {
			t.Errorf("目录 %s 没补齐: %v", d, err)
		}
	}
	initPath := filepath.Join(l.Root, installInitSub)
	if b, err := os.ReadFile(initPath); err != nil || !strings.Contains(string(b), "exec arun init") {
		t.Errorf("自启脚本没补齐: %v", err)
	}
	if b, _ := os.ReadFile(bin); string(b) != dummy {
		t.Error("版本一致时不该覆盖二进制")
	}
}

// App 装的那份版本标记带载荷后缀（0.1.0+p6）：同一版本线不该被打回无后缀。
func TestInstallKeepsPayloadMarker(t *testing.T) {
	root := t.TempDir()
	l := newLayout(root)
	bin := filepath.Join(l.Root, installBinSub)
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	marker := VERSION + "+p6"
	if err := os.WriteFile(bin+".version", []byte(marker+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := runInstall(l, nil); err != nil {
		t.Fatal(err)
	}
	if got := readTrim(bin + ".version"); got != marker {
		t.Errorf("载荷后缀被抹掉了: %q，期望 %q", got, marker)
	}

	// --force 才强制覆盖回纯版本号
	if err := runInstall(l, []string{"--force"}); err != nil {
		t.Fatal(err)
	}
	if got := readTrim(bin + ".version"); got != VERSION {
		t.Errorf("--force 后版本标记 = %q，期望 %q", got, VERSION)
	}
}
