package backup

import (
	"archive/tar"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"abox/internal/img"
)

func fixture(t *testing.T) string {
	t.Helper()
	src := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(src, "etc", "conf.d"), 0o755))
	must(os.WriteFile(filepath.Join(src, "etc", "os-release"), []byte("NAME=Test\n"), 0o644))
	must(os.WriteFile(filepath.Join(src, "etc", "conf.d", "a.conf"), []byte("hello world\n"), 0o600))
	must(os.Symlink("/bin/busybox", filepath.Join(src, "bin-sh")))
	return src
}

func TestBackupImportRoundTrip(t *testing.T) {
	for _, gz := range []bool{false, true} {
		src := fixture(t)
		out := filepath.Join(t.TempDir(), "box.tar.xz")
		if gz {
			out = strings.TrimSuffix(out, ".xz") + ".gz"
		}
		mf, err := Create(CreateOptions{
			Alias: "box", Image: "/data/local/Abox/Rootfs/box", Source: src, Out: out, Gzip: gz,
		})
		if err != nil {
			t.Fatalf("backup gz=%v: %v", gz, err)
		}
		if mf.Entries != 5 {
			t.Fatalf("entries=%d want 5", mf.Entries)
		}
		// 只读 manifest 也必须通过指纹校验
		got, _, err := ReadManifest(out)
		if err != nil {
			t.Fatalf("ReadManifest: %v", err)
		}
		if got.SHA256 != mf.SHA256 || got.Alias != "box" {
			t.Fatalf("manifest mismatch: %+v", got)
		}
		dst := filepath.Join(t.TempDir(), "restored")
		res, err := Import(ImportOptions{Archive: out, Dest: dst})
		if err != nil {
			t.Fatalf("import gz=%v: %v", gz, err)
		}
		if res.Manifest.Alias != "box" {
			t.Fatalf("alias=%s", res.Manifest.Alias)
		}
		b, err := os.ReadFile(filepath.Join(dst, "etc", "os-release"))
		if err != nil || string(b) != "NAME=Test\n" {
			t.Fatalf("os-release = %q, %v", b, err)
		}
		link, err := os.Readlink(filepath.Join(dst, "bin-sh"))
		if err != nil || link != "/bin/busybox" {
			t.Fatalf("symlink = %q, %v", link, err)
		}
		if _, err := os.Stat(filepath.Join(dst, ManifestName)); !os.IsNotExist(err) {
			t.Fatalf("backup.txt 不应该落在 rootfs 里")
		}
	}
}

func TestImportRejectsPlainRootfs(t *testing.T) {
	// 普通 rootfs 压缩包：没有 backup.txt
	p := filepath.Join(t.TempDir(), "rootfs.tar.gz")
	f, _ := os.Create(p)
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	body := []byte("x")
	_ = tw.WriteHeader(&tar.Header{Name: "etc/os-release", Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg})
	_, _ = tw.Write(body)
	_ = tw.Close()
	_ = gz.Close()
	_ = f.Close()

	if _, err := Import(ImportOptions{Archive: p, Dest: filepath.Join(t.TempDir(), "dst")}); err == nil ||
		!strings.Contains(err.Error(), "没有校验文件") {
		t.Fatalf("expected missing checksum-file error, got %v", err)
	}
}

func TestImportRejectsForgedFingerprint(t *testing.T) {
	src := fixture(t)
	out := filepath.Join(t.TempDir(), "box.tar.gz")
	if _, err := Create(CreateOptions{Alias: "box", Image: "/x", Source: src, Out: out, Gzip: true}); err != nil {
		t.Fatal(err)
	}
	// 把归档里的 backup.txt 改成别的容器名，指纹就对不上了
	f, _ := os.Open(out)
	rc, _, err := img.OpenArchive(f)
	if err != nil {
		t.Fatal(err)
	}
	tmpOut := filepath.Join(t.TempDir(), "bad.tar.gz")
	gf, _ := os.Create(tmpOut)
	gz := gzip.NewWriter(gf)
	tw := tar.NewWriter(gz)
	tr := tar.NewReader(rc)
	for {
		hdr, err := tr.Next()
		if err != nil {
			break
		}
		data := make([]byte, hdr.Size)
		_, _ = io.ReadFull(tr, data)
		if hdr.Name == ManifestName {
			data = []byte(strings.ReplaceAll(string(data), "alias=box", "alias=evil"))
			hdr.Size = int64(len(data))
		}
		_ = tw.WriteHeader(hdr)
		_, _ = tw.Write(data)
	}
	_ = tw.Close()
	_ = gz.Close()
	_ = gf.Close()
	_ = f.Close()
	if _, err := Import(ImportOptions{Archive: tmpOut, Dest: filepath.Join(t.TempDir(), "dst")}); err == nil {
		t.Fatal("expected fingerprint mismatch error")
	} else if !strings.Contains(err.Error(), "校验失败") {
		t.Fatalf("unexpected error: %v", err)
	}
}
