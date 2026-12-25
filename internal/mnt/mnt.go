// Package mnt 封装挂载相关系统调用，并保证卸载时按由深到浅的顺序处理嵌套挂载。
package mnt

import (
	"abox/internal/i18n"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"golang.org/x/sys/unix"
)

// EnsureDir 保证目录存在。
func EnsureDir(path string, mode os.FileMode) error {
	if path == "" {
		return errors.New(i18n.T("空路径", "empty path"))
	}
	return os.MkdirAll(path, mode)
}

// Bind 把 source 绑定到 target；rec 为真时连带子挂载一起绑。
func Bind(source, target string, rec bool) error {
	if err := EnsureDir(target, 0o755); err != nil {
		return err
	}
	flags := uintptr(unix.MS_BIND)
	if rec {
		flags |= unix.MS_REC
	}
	if err := unix.Mount(source, target, "", flags, ""); err != nil {
		return fmt.Errorf("bind %s -> %s: %w", source, target, err)
	}
	return nil
}

// BindFile 绑定单个文件（bind 目标必须已存在）。
func BindFile(source, target string) error {
	if err := ensureFile(target); err != nil {
		return err
	}
	if err := unix.Mount(source, target, "", unix.MS_BIND, ""); err != nil {
		return fmt.Errorf("bind %s -> %s: %w", source, target, err)
	}
	return nil
}

func ensureFile(path string) error {
	if err := EnsureDir(strings.TrimSuffix(path, "/"+baseName(path)), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	return f.Close()
}

func baseName(p string) string {
	i := strings.LastIndexByte(p, '/')
	if i < 0 {
		return p
	}
	return p[i+1:]
}

// Mount 挂载一个文件系统。
func Mount(source, target, fstype string, flags uintptr, data string) error {
	if err := EnsureDir(target, 0o755); err != nil {
		return err
	}
	if err := unix.Mount(source, target, fstype, flags, data); err != nil {
		return fmt.Errorf("mount -t %s %s -> %s: %w", fstype, source, target, err)
	}
	return nil
}

// MakePrivate 把挂载点及其子树设为 private，避免容器内的挂载泄漏回宿主。
func MakePrivate(target string) error {
	return unix.Mount("", target, "", uintptr(unix.MS_REC|unix.MS_PRIVATE), "")
}

// Mounted 返回 target 是否已经是挂载点。
func Mounted(target string) bool {
	infos, err := MountInfos()
	if err != nil {
		return false
	}
	for _, m := range infos {
		if m.MountPoint == target {
			return true
		}
	}
	return false
}

// MountedUnder 返回 target 自身或它下面的子树里有没有挂载点。
//
// rootfs 目录模式下目录本身不是挂载点，但 dev/proc/sys/tmp 都挂在它下面，
// 判断残留状态得看整棵子树。
func MountedUnder(target string) bool {
	infos, err := MountInfos()
	if err != nil {
		return false
	}
	return len(ForPrefix(infos, target)) > 0
}

// MountInfo 是 /proc/self/mountinfo 里我们关心的字段。
type MountInfo struct {
	MountPoint string
	Source     string
	FSType     string
}

// MountInfos 解析 mountinfo。
func MountInfos() ([]MountInfo, error) {
	b, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return nil, err
	}
	var out []MountInfo
	for _, line := range strings.Split(string(b), "\n") {
		if line == "" {
			continue
		}
		// 分隔符字段之后是 fstype source superoptions
		head, tail, ok := strings.Cut(line, " - ")
		if !ok {
			continue
		}
		fields := strings.Fields(head)
		if len(fields) < 6 {
			continue
		}
		rest := strings.Fields(tail)
		if len(rest) < 2 {
			continue
		}
		out = append(out, MountInfo{MountPoint: unescape(fields[4]), Source: unescape(rest[1]), FSType: rest[0]})
	}
	return out, nil
}

// ForPrefix 返回挂载点位于 root 之下（含 root 自身）的所有挂载。
func ForPrefix(infos []MountInfo, root string) []MountInfo {
	var out []MountInfo
	for _, m := range infos {
		if m.MountPoint == root || strings.HasPrefix(m.MountPoint, strings.TrimRight(root, "/")+"/") {
			out = append(out, m)
		}
	}
	// 深的先卸载。
	sort.Slice(out, func(i, j int) bool { return len(out[i].MountPoint) > len(out[j].MountPoint) })
	return out
}

// Unmount 卸载单个挂载点，失败时用 MNT_DETACH 兜底。
func Unmount(target string, force bool) error {
	flags := unix.MNT_DETACH
	if !force {
		flags = 0
	}
	if err := unix.Unmount(target, flags); err != nil && !errors.Is(err, unix.EINVAL) {
		if !errors.Is(err, unix.ENOENT) && !errors.Is(err, unix.EINVAL) {
			return i18n.Errorf("卸载 %s: %w", "unmount %s: %w", target, err)
		}
	}
	return nil
}

// UnmountTree 卸载 root 下的所有挂载（含 root 自身）。
func UnmountTree(root string) error {
	infos, err := MountInfos()
	if err != nil {
		return err
	}
	var firstErr error
	for _, m := range ForPrefix(infos, root) {
		if err := Unmount(m.MountPoint, true); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if !Mounted(root) {
		return firstErr
	}
	if err := Unmount(root, true); err != nil && firstErr == nil {
		firstErr = err
	}
	return firstErr
}

func unescape(s string) string {
	return strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`).Replace(s)
}
