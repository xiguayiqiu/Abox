package img

import (
	"archive/tar"
	"errors"
	"fmt"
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
		logf("目录复制：条目 %d 个，跳过特殊文件 %d 个\n", n, s.skipped)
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
	logf("识别为 %s 归档\n", kind)
	r, err := openReader(f, kind)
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
	logf("解包完成：条目 %d 个，跳过特殊文件 %d 个\n", n, s.skipped)
	return s.warn(logf)
}

// warn 提醒非 root 制作镜像会丢掉文件属主。
func (s *extractState) warn(logf func(string, ...any)) error {
	if unix.Geteuid() == 0 || s.foreign == 0 {
		return nil
	}
	logf("警告：有 %d 个条目的属主不是当前用户，而 %s。\n"+
		"      请用 sudo 重跑，或在设备上以 root 制作；否则容器里 /etc/shadow、su、sudo 都会异常。\n",
		s.foreign, "无特权进程无法还原 uid/gid")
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
	return "", fmt.Errorf("无法识别归档格式：%s（支持 .tar/.tar.gz/.tgz/.tar.xz/.tar.zst）", lower)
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
			return count, fmt.Errorf("归档里有越界路径：%s", hdr.Name)
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, os.FileMode(hdr.Mode)|0o700); err != nil {
				return count, err
			}
			_ = s.own(target, hdr.Uid, hdr.Gid)
		case tar.TypeReg, tar.TypeRegA:
			if err := writeTarFile(target, hdr, tr, s); err != nil {
				return count, err
			}
		case tar.TypeSymlink:
			if err := relink(filepath.Dir(target), target, hdr.Linkname); err != nil {
				return count, fmt.Errorf("创建符号链接 %s: %w", hdr.Name, err)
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
	f, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, os.FileMode(hdr.Mode)&0o777)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, r); err != nil {
		f.Close()
		return err
	}
	if err := f.Chmod(os.FileMode(hdr.Mode) & 0o777); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return s.own(target, hdr.Uid, hdr.Gid)
}

// own 还原属主；无特权时记数并忽略，让 mke2fs 用当前 uid 落盘。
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

// copySparse 按 SEEK_DATA/SEEK_HOLE 复制，避免把稀疏镜像写成实心大文件。
func copySparse(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer out.Close()
	size, err := in.Seek(0, io.SeekEnd)
	if err != nil {
		return err
	}
	if err := out.Truncate(size); err != nil {
		return err
	}
	pos := int64(0)
	for pos < size {
		data, err := unix.Seek(int(in.Fd()), pos, unix.SEEK_DATA)
		if err != nil || data >= size {
			break // 尾部全是洞
		}
		hole, err := unix.Seek(int(in.Fd()), data, unix.SEEK_HOLE)
		if err != nil || hole <= data {
			hole = size
		}
		if _, err := in.Seek(data, io.SeekStart); err != nil {
			return err
		}
		if _, err := out.Seek(data, io.SeekStart); err != nil {
			return err
		}
		if _, err := io.CopyN(out, in, hole-data); err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		pos = hole
	}
	return out.Sync()
}
