package img

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFormatSize(t *testing.T) {
	for _, c := range []struct {
		in   int64
		want string
	}{
		{512, "512B"},
		{2048, "2.0K"},
		{3 << 20, "3.0M"},
		{5 << 30, "5.0G"},
	} {
		if got := FormatSize(c.in); got != c.want {
			t.Errorf("FormatSize(%d) = %q，期望 %q", c.in, got, c.want)
		}
	}
}

// 启动闸门靠这三个标志文件：解包一半的目录必须挡下来，否则 chroot 进去连 sh 都没有。
func TestDirLooksPopulated(t *testing.T) {
	dir := t.TempDir()
	if DirLooksPopulated(dir) {
		t.Fatal("空目录不该算装过发行版")
	}
	if err := os.MkdirAll(filepath.Join(dir, "etc"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "etc", "os-release"), []byte("NAME=\"Alpine Linux\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !DirLooksPopulated(dir) {
		t.Fatal("有 /etc/os-release 就该算装过发行版")
	}
	if DirHasShell(dir) {
		t.Fatal("还没有 /bin/sh")
	}
	// Alpine 的 /bin/sh 是指向 /bin/busybox 的绝对链接：从宿主 stat 会解析到宿主根目录。
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/bin/busybox", filepath.Join(dir, "bin", "sh")); err != nil {
		t.Fatal(err)
	}
	if !DirHasShell(dir) {
		t.Fatal("悬空的绝对链接也要认，chroot 里它是好的")
	}
}

func TestDirSummary(t *testing.T) {
	dir := t.TempDir()
	if got := DirSummary(dir); got != dir {
		t.Errorf("读不到 os-release 时应只回路径，得到 %q", got)
	}
	if err := os.MkdirAll(filepath.Join(dir, "etc"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "etc", "os-release"), []byte("ID=alpine\nNAME=\"Alpine Linux\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := DirSummary(dir); got != dir+"  Alpine Linux" {
		t.Errorf("DirSummary = %q", got)
	}
}
