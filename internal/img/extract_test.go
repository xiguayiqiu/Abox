package img

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
)

// makeTarGz 造一个包含普通文件、脚本、符号链接与目录的归档。
func makeTarGz(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(dir, "rootfs.tar.gz")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	write := func(hdr *tar.Header, body string) {
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if body != "" {
			if _, err := tw.Write([]byte(body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	write(&tar.Header{Name: "./", Typeflag: tar.TypeDir, Mode: 0o755}, "")
	write(&tar.Header{Name: "./bin/", Typeflag: tar.TypeDir, Mode: 0o755}, "")
	write(&tar.Header{Name: "./bin/hello", Typeflag: tar.TypeReg, Mode: 0o755, Size: int64(len("hi"))}, "hi")
	write(&tar.Header{Name: "./etc/passwd", Typeflag: tar.TypeReg, Mode: 0o600, Size: int64(len("root:x:0"))}, "root:x:0")
	write(&tar.Header{Name: "./bin/link", Typeflag: tar.TypeSymlink, Linkname: "hello"}, "")
	// 设备节点应被跳过而不是失败。
	write(&tar.Header{Name: "./dev/null", Typeflag: tar.TypeChar, Mode: 0o666, Devmajor: 1, Devminor: 3}, "")
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestExtractTarGz(t *testing.T) {
	src := makeTarGz(t, t.TempDir())
	dst := t.TempDir()
	if err := Extract(src, dst, BuildOptions{Log: &bytes.Buffer{}}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dst, "bin/hello"))
	if err != nil || string(b) != "hi" {
		t.Fatalf("bin/hello: %q %v", b, err)
	}
	st, err := os.Stat(filepath.Join(dst, "bin/hello"))
	if err != nil || st.Mode().Perm() != 0o755 {
		t.Fatalf("权限没保留: %v %v", st, err)
	}
	if st, err := os.Stat(filepath.Join(dst, "etc/passwd")); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("etc/passwd 权限不对: %v %v", st, err)
	}
	link, err := os.Readlink(filepath.Join(dst, "bin/link"))
	if err != nil || link != "hello" {
		t.Fatalf("符号链接不对: %q %v", link, err)
	}
	if _, err := os.Stat(filepath.Join(dst, "dev/null")); err == nil {
		t.Error("设备节点不该被创建")
	}
}

func TestExtractRejectsEscape(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.tar")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	tw := tar.NewWriter(f)
	_ = tw.WriteHeader(&tar.Header{Name: "../../escape.txt", Typeflag: tar.TypeReg, Mode: 0o644, Size: 2})
	_, _ = tw.Write([]byte("x\n"))
	_ = tw.Close()
	_ = f.Close()

	dst := filepath.Join(dir, "out")
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Extract(path, dst, BuildOptions{Log: &bytes.Buffer{}}); err == nil {
		t.Fatal("越界路径应被拒绝")
	}
	if _, err := os.Stat(filepath.Join(dir, "escape.txt")); err == nil {
		t.Fatal("越界文件被写出去了")
	}
}

func TestExtractPlainTarAndDir(t *testing.T) {
	// 目录来源
	src := t.TempDir()
	if err := os.MkdirAll(filepath.Join(src, "usr/bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "usr/bin/tool"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	dst := t.TempDir()
	if err := Extract(src, dst, BuildOptions{Log: &bytes.Buffer{}}); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(filepath.Join(dst, "usr/bin/tool"))
	if err != nil || st.Mode().Perm() != 0o755 {
		t.Fatalf("目录复制结果不对: %v %v", st, err)
	}

	// 裸 tar
	tarPath := filepath.Join(t.TempDir(), "plain.tar")
	f, err := os.Create(tarPath)
	if err != nil {
		t.Fatal(err)
	}
	tw := tar.NewWriter(f)
	body := "abc"
	_ = tw.WriteHeader(&tar.Header{Name: "etc/hosts", Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(body))})
	_, _ = tw.Write([]byte(body))
	_ = tw.Close()
	_ = f.Close()
	dst2 := t.TempDir()
	if err := Extract(tarPath, dst2, BuildOptions{Log: &bytes.Buffer{}}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dst2, "etc/hosts")); string(b) != "abc" {
		t.Fatalf("裸 tar 解包内容不对: %q", b)
	}
}

func TestBuildRootfsFromDir(t *testing.T) {
	if err := RequireTools("mke2fs"); err != nil {
		t.Skip(err.Error())
	}
	src := t.TempDir()
	if err := os.MkdirAll(filepath.Join(src, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "bin/sh"), []byte("#!/bin/sh\necho ok\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	disk := filepath.Join(dir, "t.ext4")
	if err := Create(disk, 64<<20, true); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "built.ext4")
	log := &bytes.Buffer{}
	target, err := BuildRootfs(src, disk, out, BuildOptions{Log: log, Label: "unit"})
	if err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}
	if target != out {
		t.Fatalf("应返回输出副本路径，得到 %s", target)
	}
	if !HasFS(out) {
		t.Fatal("输出应有 ext4 超级块")
	}
	// 复制出来的磁盘不应覆盖原始空盘
	if HasFS(disk) {
		t.Error("原磁盘被改动了")
	}
	u := DiskUsage(out)
	if u == nil || u.Used == 0 {
		t.Fatalf("内容没写进去: %+v", u)
	}
}
