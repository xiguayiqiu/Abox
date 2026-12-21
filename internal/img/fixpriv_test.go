package img

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 解包必须保留 setuid/setgid/sticky 位：sudo 的 0o4755 要是被剥成 0o755，
// 容器里 sudo 直接报 "must be owned by uid 0 and have the setuid bit set"。
func TestExtractKeepsSetuidBits(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("需要 root 才能验证 suid 位与属主")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "rootfs.tar.gz")
	f, err := os.Create(src)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	must := func(hdr *tar.Header, body string) {
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if body != "" {
			if _, err := tw.Write([]byte(body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	must(&tar.Header{Name: "./", Typeflag: tar.TypeDir, Mode: 0o755}, "")
	must(&tar.Header{Name: "./usr/", Typeflag: tar.TypeDir, Mode: 0o755}, "")
	must(&tar.Header{Name: "./usr/bin/", Typeflag: tar.TypeDir, Mode: 0o755}, "")
	// 模拟 sudo：root:root + setuid。tar.Header.Uid/Gid 是解包时还原属主的依据。
	must(&tar.Header{Name: "./usr/bin/sudo", Typeflag: tar.TypeReg, Mode: 0o4755, Uid: 0, Gid: 0,
		Size: int64(len("sudo"))}, "sudo")
	// 模拟带 setgid 位的目录（/var/mail 这类）：位必须保留。
	must(&tar.Header{Name: "./var/", Typeflag: tar.TypeDir, Mode: 0o755}, "")
	must(&tar.Header{Name: "./var/mail/", Typeflag: tar.TypeDir, Mode: 0o2755, Uid: 0, Gid: 12}, "")
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}

	dst := t.TempDir()
	if err := Extract(src, dst, BuildOptions{Log: &bytes.Buffer{}}); err != nil {
		t.Fatal(err)
	}

	st, err := os.Stat(filepath.Join(dst, "usr/bin/sudo"))
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode()&os.ModeSetuid == 0 {
		t.Fatalf("sudo 的 setuid 位丢了: %v", st.Mode())
	}
	if st.Mode().Perm() != 0o755 {
		t.Fatalf("sudo 权限位不对: %v", st.Mode())
	}
	if stat, ok := st.Sys().(*syscallStat); ok && int(stat.Uid) != 0 {
		t.Errorf("sudo 属主该是 root，实际 uid=%d", int(stat.Uid))
	}

	md, err := os.Stat(filepath.Join(dst, "var/mail"))
	if err != nil {
		t.Fatal(err)
	}
	if md.Mode()&os.ModeSetgid == 0 {
		t.Errorf("var/mail 的 setgid 位丢了: %v", md.Mode())
	}
}

// 启动修复：属主不对的 suid 文件归 root、丢了的 suid 位补回来、
// shadow/sudoers 属主与权限收敛。非 root 下 chown 做不到，跳过。
func TestFixRootfsPrivileges(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("需要 root 才能 chown")
	}
	root := t.TempDir()
	write := func(rel string, mode os.FileMode) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(p, mode); err != nil {
			t.Fatal(err)
		}
	}
	// 模拟非 root 解包的损坏现场：
	//  - sudo：属主成了 1234、suid 位丢了（0o755）
	//  - 一个 suid 位还在但属主错的程序（chsh 0o4755 uid=1234）
	//  - shadow/sudoers 属主错
	write("/usr/bin/sudo", 0o755)
	_ = os.Chown(filepath.Join(root, "usr/bin/sudo"), 1234, 1234)
	write("/usr/bin/chsh", 0o4755)
	_ = os.Chown(filepath.Join(root, "usr/bin/chsh"), 1234, 1234)
	write("/etc/shadow", 0o600)
	_ = os.Chown(filepath.Join(root, "etc/shadow"), 1234, 1234)
	write("/etc/sudoers", 0o440)
	_ = os.Chown(filepath.Join(root, "etc/sudoers"), 1234, 1234)

	fixed := FixRootfsPrivileges(root)
	joined := strings.Join(fixed, "\n")
	for _, want := range []string{"usr/bin/sudo", "usr/bin/chsh", "etc/shadow", "etc/sudoers"} {
		if !strings.Contains(joined, want) {
			t.Errorf("修复清单里没有 %s：\n%s", want, joined)
		}
	}

	st, _ := os.Stat(filepath.Join(root, "usr/bin/sudo"))
	if st.Mode()&os.ModeSetuid == 0 {
		t.Errorf("sudo 的 suid 位没补回来: %v", st.Mode())
	}
	if uid := uidOf(st); uid != 0 {
		t.Errorf("sudo 属主该是 root，实际 uid=%d", uid)
	}
	st, _ = os.Stat(filepath.Join(root, "usr/bin/chsh"))
	if st.Mode()&os.ModeSetuid == 0 || uidOf(st) != 0 {
		t.Errorf("chsh 没修回 root + suid: mode=%v uid=%d", st.Mode(), uidOf(st))
	}
	st, _ = os.Stat(filepath.Join(root, "etc/shadow"))
	if st.Mode().Perm() != 0o600 || uidOf(st) != 0 {
		t.Errorf("shadow 没收敛: mode=%v uid=%d", st.Mode().Perm(), uidOf(st))
	}
	st, _ = os.Stat(filepath.Join(root, "etc/sudoers"))
	if st.Mode().Perm() != 0o440 || uidOf(st) != 0 {
		t.Errorf("sudoers 没收敛: mode=%v uid=%d", st.Mode().Perm(), uidOf(st))
	}

	// 再跑一次：没东西可修，返回空。
	if again := FixRootfsPrivileges(root); len(again) != 0 {
		t.Errorf("修复过之后不该再有修复项: %v", again)
	}
}

// 权限位转换：Go 的 setuid/setgid/sticky 是高位的 ModeSetuid/ModeSetgid/ModeSticky
// 标志，直接 os.FileMode(m) 会把 0o4000/0o2000/0o1000 丢成普通位。这个转换是
// 解包保留 suid 位的关键，纯函数不需要 root。
func TestUnixModeToFileMode(t *testing.T) {
	cases := []struct {
		unix int64
		perm os.FileMode
		sid  os.FileMode // ModeSetuid/ModeSetgid/ModeSticky 的并集
	}{
		{0o4755, 0o755, os.ModeSetuid},
		{0o2755, 0o755, os.ModeSetgid},
		{0o1777, 0o777, os.ModeSticky},
		{0o6777, 0o777, os.ModeSetuid | os.ModeSetgid},
		{0o755, 0o755, 0},
	}
	for _, c := range cases {
		m := unixModeToFileMode(c.unix)
		if m.Perm() != c.perm {
			t.Errorf("mode %#o: perm = %v，期望 %v", c.unix, m.Perm(), c.perm)
		}
		if m&c.sid != c.sid {
			t.Errorf("mode %#o: 特殊位 %v 丢失，实际 %v", c.unix, c.sid, m)
		}
	}
}

// 空 rootfs 与没有特权文件的目录：修复必须无副作用、返回空。
func TestFixRootfsPrivilegesNoop(t *testing.T) {
	root := t.TempDir() // 空目录：什么都没有可修
	if fixed := FixRootfsPrivileges(root); len(fixed) != 0 {
		t.Errorf("空 rootfs 不该有修复项: %v", fixed)
	}
	// 目录里只有普通文件（无 suid、无敏感文件）：同样不该动
	if err := os.WriteFile(filepath.Join(root, "hello"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "usr", "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "usr", "bin", "tool"), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if fixed := FixRootfsPrivileges(root); len(fixed) != 0 {
		t.Errorf("无特权文件的 rootfs 不该有修复项: %v", fixed)
	}
}
