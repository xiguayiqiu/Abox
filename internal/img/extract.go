package img

import (
	"abox/internal/i18n"
	"archive/tar"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

type syscallStat = syscall.Stat_t

// extractState 收集一次解包过程中的统计信息。
type extractState struct {
	skipped int // 跳过的设备节点/FIFO
	foreign int // 属主与当前用户不同的条目
}

// Extract 把 rootfs 来源（目录或 tar/tar.gz/tar.xz/tar.zst）解到 dst。
func Extract(src, dst string, opt BuildOptions) error {
	logf := opt.LogfOrDefault()
	st, err := os.Stat(src)
	if err != nil {
		return err
	}
	s := &extractState{}
	if st.IsDir() {
		n, skipped, err := copyTree(src, dst, s)
		_ = skipped
		logf(i18n.T("目录复制：条目 %d 个，跳过特殊文件 %d 个\n", "Directory copy: %d entries, skipped %d special files\n"), n, s.skipped)
		if err != nil {
			return err
		}
		return s.warn(logf)
	}
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	kind, err := detectKind(f)
	if err != nil {
		return err
	}
	logf(i18n.T("识别为 %s 归档\n", "Detected %s archive\n"), kind)
	total := st.Size()
	var srcReader io.Reader = f
	if opt.Progress != nil {
		srcReader = &progressReader{r: f, cb: func(n int64) { opt.Progress(n, total) }}
	}
	r, err := openReader(srcReader, kind)
	if err != nil {
		return err
	}
	if closer, ok := r.(io.Closer); ok {
		defer closer.Close()
	}
	n, err := walkTar(r, dst, s)
	if err != nil {
		return err
	}
	// 有些压缩流的尾部填充不会被 tar 读完，进度可能停在 99%；收尾补一次满值。
	if opt.Progress != nil {
		opt.Progress(total, total)
	}
	logf(i18n.T("解包完成：条目 %d 个，跳过特殊文件 %d 个\n", "Unpack complete: %d entries, skipped %d special files\n"), n, s.skipped)
	return s.warn(logf)
}

// progressReader 统计压缩流已读字节，供界面画进度条（解压是流式的，只能看输入侧）。
type progressReader struct {
	r  io.Reader
	n  int64
	cb func(int64)
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	if n > 0 {
		p.n += int64(n)
		if p.cb != nil {
			p.cb(p.n)
		}
	}
	return n, err
}

// warn 提醒非 root 解包会丢掉文件属主。
func (s *extractState) warn(logf func(string, ...any)) error {
	if unix.Geteuid() == 0 || s.foreign == 0 {
		return nil
	}
	logf(i18n.T("警告：有 %d 个条目的属主不是当前用户，而 %s。\n", "Warning: %d entries are not owned by the current user, but by %s.\n")+
		i18n.T("      请用 sudo 重跑，或在设备上以 root 制作；否则容器里 /etc/shadow、su、sudo 都会异常。\n", "       Re-run with sudo, or create as root on the device; otherwise /etc/shadow, su and sudo in the container will misbehave.\n"),
		s.foreign, i18n.T("无特权进程无法还原 uid/gid", "unprivileged process cannot restore uid/gid"))
	return nil
}

// detectKind 优先看魔数，再看扩展名。
func detectKind(f *os.File) (string, error) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	head := make([]byte, 6)
	n, _ := io.ReadFull(f, head)
	head = head[:n]
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	switch {
	case hasPrefix(head, []byte{0x1f, 0x8b}):
		return "tar.gz", nil
	case hasPrefix(head, []byte{0xfd, '7', 'z', 'X', 'Z', 0x00}):
		return "tar.xz", nil
	case hasPrefix(head, []byte{0x28, 0xb5, 0x2f, 0xfd}):
		return "tar.zst", nil
	case isTar(f):
		return "tar", nil
	}
	lower := strings.ToLower(f.Name())
	switch {
	case strings.HasSuffix(lower, ".gz"), strings.HasSuffix(lower, ".tgz"):
		return "tar.gz", nil
	case strings.HasSuffix(lower, ".xz"):
		return "tar.xz", nil
	case strings.HasSuffix(lower, ".zst"), strings.HasSuffix(lower, ".tzst"):
		return "tar.zst", nil
	case strings.HasSuffix(lower, ".tar"):
		return "tar", nil
	}
	return "", i18n.Errorf("无法识别归档格式：%s（支持 .tar/.tar.gz/.tgz/.tar.xz/.tar.zst）", "unrecognized archive format: %s (supports .tar/.tar.gz/.tgz/.tar.xz/.tar.zst)", lower)
}

func hasPrefix(b, p []byte) bool {
	if len(b) < len(p) {
		return false
	}
	for i := range p {
		if b[i] != p[i] {
			return false
		}
	}
	return true
}

// isTar 检查 ustar 魔数（偏移 257）。
func isTar(f *os.File) bool {
	buf := make([]byte, 6)
	if _, err := f.ReadAt(buf, 257); err != nil {
		return false
	}
	return strings.HasPrefix(string(buf), "ustar")
}

func walkTar(r io.Reader, dst string, s *extractState) (int, error) {
	tr := tar.NewReader(r)
	count := 0
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return count, nil
		}
		if err != nil {
			return count, err
		}
		// 直接 Join 后判界：../ 开头的条目会落到 dst 之外，绝对路径则被当作根内路径。
		target := filepath.Join(dst, hdr.Name)
		if !inside(dst, target) {
			return count, i18n.Errorf("归档里有越界路径：%s", "Archive contains out-of-bounds path: %s", hdr.Name)
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, os.FileMode(hdr.Mode)|0o700); err != nil {
				return count, err
			}
			// MkdirAll 受 umask 影响且不保证 setgid/sticky 位；显式补一次完整权限。
			if err := os.Chmod(target, unixModeToFileMode(hdr.Mode)); err != nil {
				return count, err
			}
			_ = s.own(target, hdr.Uid, hdr.Gid)
		case tar.TypeReg, tar.TypeRegA:
			if err := writeTarFile(target, hdr, tr, s); err != nil {
				return count, err
			}
		case tar.TypeSymlink:
			if err := relink(filepath.Dir(target), target, hdr.Linkname); err != nil {
				return count, i18n.Errorf("创建符号链接 %s: %w", "failed to create symlink %s: %w", hdr.Name, err)
			}
		case tar.TypeLink:
			if err := hardlink(dst, filepath.Dir(target), target, hdr.Linkname); err != nil {
				return count, err
			}
		default:
			s.skipped++
		}
		count++
	}
}

func writeTarFile(target string, hdr *tar.Header, r io.Reader, s *extractState) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	// 先按普通权限建文件（suid 位在 open(2) 里设不安全，内核与 umask 都可能干扰），
	// 写完再显式补上完整权限（含 setuid/setgid/sticky）。
	f, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, os.FileMode(hdr.Mode)&0o777)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, r); err != nil {
		f.Close()
		return err
	}
	if err := f.Chmod(unixModeToFileMode(hdr.Mode)); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return s.own(target, hdr.Uid, hdr.Gid)
}

// unixModeToFileMode 把 tar 头里的 unix 权限位（含 setuid/setgid/sticky）转成
// Go 的 os.FileMode。不能直接 os.FileMode(hdr.Mode)：Go 的 setuid/setgid/sticky
// 是高位的 ModeSetuid/ModeSetgid/ModeSticky 标志，直接转换会把 0o4000/0o2000/0o1000
// 当作普通权限位丢掉——sudo 的 0o4755 会变成 0o755，容器里 sudo 报
// "must be owned by uid 0 and have the setuid bit set"。
func unixModeToFileMode(m int64) os.FileMode {
	mode := os.FileMode(m & 0o777)
	if m&0o4000 != 0 {
		mode |= os.ModeSetuid
	}
	if m&0o2000 != 0 {
		mode |= os.ModeSetgid
	}
	if m&0o1000 != 0 {
		mode |= os.ModeSticky
	}
	return mode
}

// own 还原属主；无特权时记数并忽略，让文件按当前 uid 落盘。
func (s *extractState) own(path string, uid, gid int) error {
	if uid != os.Getuid() || gid != os.Getgid() {
		s.foreign++
	}
	err := os.Chown(path, uid, gid)
	if err != nil && (errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EINVAL)) {
		return nil
	}
	return err
}

func relink(dir, target, linkname string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	_ = os.RemoveAll(target)
	return os.Symlink(linkname, target)
}

func hardlink(root, dir, target, linkname string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	_ = os.RemoveAll(target)
	src := filepath.Join(root, strings.TrimPrefix(filepath.Clean("/"+linkname), "/"))
	if err := os.Link(src, target); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return copyPlain(src, target, 0o644)
		}
		// 某些归档的硬链接跨出目标根目录，退化成复制。
		if errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EXDEV) {
			return copyPlain(src, target, 0o644)
		}
		return err
	}
	return nil
}

// copyTree 递归复制目录，保留符号链接、权限与属主。
func copyTree(src, dst string, s *extractState) (int, int, error) {
	count, skipped := 0, 0
	err := filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if p == src {
			return os.MkdirAll(target, info.Mode())
		}
		switch {
		case info.IsDir():
			return os.MkdirAll(target, info.Mode())
		case info.Mode()&os.ModeSymlink != 0:
			link, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return relink(filepath.Dir(target), target, link)
		case info.Mode().IsRegular():
			if err := copyPlain(p, target, info.Mode()); err != nil {
				return err
			}
		default:
			skipped++
			s.skipped++
			return nil
		}
		count++
		if st, ok := info.Sys().(*syscallStat); ok && st != nil {
			return s.own(target, int(st.Uid), int(st.Gid))
		}
		return nil
	})
	return count, skipped, err
}

func copyPlain(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode.Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Chmod(mode.Perm()); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func inside(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
