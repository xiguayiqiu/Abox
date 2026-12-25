package img

import (
	"abox/internal/i18n"
	"os"
	"path/filepath"
	"sort"
	"syscall"
)

// 本文件是启动前的特权文件体检：非 root 解包（或旧版解包剥了 suid 位）的 rootfs，
// 容器里的 sudo / su / passwd 会报 "must be owned by uid 0 and have the setuid bit set"，
// 因为 suid 位丢了或属主变成了解包时的那个 uid。启动时按这里兜底修一次，
// 而不是让用户把容器删掉重新解。

// privilegedPaths 是容器里常见 setuid-root 程序的相对路径（跨发行版路径都列上，
// 不存在的自动跳过）。解包时 suid 位被剥掉、或属主不是 root 时，sudo/su/passwd
// 这些程序直接没法用；把它们修回 root:root + setuid。
var privilegedPaths = []string{
	// Debian / Ubuntu
	"/usr/bin/sudo", "/usr/bin/sudoedit",
	"/usr/bin/su", "/bin/su",
	"/usr/bin/passwd", "/usr/bin/chsh", "/usr/bin/chfn",
	"/usr/bin/gpasswd", "/usr/bin/newgrp", "/usr/bin/expiry", "/usr/bin/chage",
	"/usr/bin/crontab", "/usr/bin/at",
	"/usr/bin/mount", "/usr/bin/umount", "/bin/mount", "/bin/umount",
	"/usr/bin/pkexec",
	"/usr/lib/openssh/ssh-keysign",
	// Alpine 的 busybox 一体式 setuid root
	"/bin/busybox", "/usr/bin/busybox",
}

// sensitiveFiles 是必须归 root 的敏感文件：属主错了 su 读不到 shadow、sudo 读不到
// sudoers。权限按发行版惯例收敛（Debian 的 shadow 是 root:shadow 0640，
// 收紧成 root:root 0600 不影响 su/sudo 正常读）。
var sensitiveFiles = []struct {
	path string
	mode os.FileMode
}{
	{"/etc/shadow", 0o600},
	{"/etc/gshadow", 0o600},
	{"/etc/sudoers", 0o440},
	{"/etc/passwd", 0o644},
	{"/etc/group", 0o644},
}

// FixRootfsPrivileges 检查并修复 rootfs 里特权文件的属主与 setuid 位。
//
// 三件事：
//  1. 已知 setuid-root 程序：属主不是 root 或 suid 位缺失 → chown 0:0 + 补 suid；
//  2. 全树扫描带 suid 位的文件：属主不是 root → 归 root（suid 位还在但属主错了的情况）；
//  3. 敏感文件（shadow/sudoers/passwd/group）：属主归 root、权限收敛。
//
// 返回修复过的路径清单（按字典序，供启动时打印）。单个文件的修复失败不中断，
// 写 stderr 警告后继续——启动失败比留一个坏文件难排查。
func FixRootfsPrivileges(rootfs string) []string {
	if rootfs == "" {
		return nil
	}
	fixed := make(map[string]bool)

	// 1) 已知 setuid-root 程序
	for _, rel := range privilegedPaths {
		p := filepath.Join(rootfs, rel)
		st, err := os.Lstat(p)
		if err != nil || st.Mode()&os.ModeSymlink != 0 {
			continue // 不存在或符号链接（sudoedit 常是指向 sudo 的链接）跳过
		}
		if uidOf(st) == 0 && st.Mode()&os.ModeSetuid != 0 {
			continue // 已经对了
		}
		if err := fixPrivileged(p, st); err != nil {
			os.Stderr.WriteString(i18n.T("abox: 修复 ", "abox: fixing ") + rel + i18n.T(" 权限失败: ", " permissions failed: ") + err.Error() + "\n")
			continue
		}
		fixed[rel] = true
	}

	// 2) 全树扫带 suid 位的文件，属主归 root
	_ = filepath.WalkDir(rootfs, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if info.Mode()&os.ModeSetuid == 0 {
			return nil
		}
		if uidOf(info) == 0 {
			return nil
		}
		if err := os.Chown(p, 0, 0); err != nil {
			os.Stderr.WriteString(i18n.T("abox: 修复 ", "abox: fixing ") + p + i18n.T(" 属主失败: ", " ownership failed: ") + err.Error() + "\n")
			return nil
		}
		rel, _ := filepath.Rel(rootfs, p)
		fixed[rel] = true
		return nil
	})

	// 3) 敏感文件
	for _, sf := range sensitiveFiles {
		p := filepath.Join(rootfs, sf.path)
		st, err := os.Lstat(p)
		if err != nil || st.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if uidOf(st) == 0 && st.Mode().Perm() == sf.mode {
			continue
		}
		if err := os.Chown(p, 0, 0); err != nil {
			os.Stderr.WriteString(i18n.T("abox: 修复 ", "abox: fixing ") + sf.path + i18n.T(" 属主失败: ", " ownership failed: ") + err.Error() + "\n")
			continue
		}
		if err := os.Chmod(p, sf.mode); err != nil {
			os.Stderr.WriteString(i18n.T("abox: 修复 ", "abox: fixing ") + sf.path + i18n.T(" 权限失败: ", " permissions failed: ") + err.Error() + "\n")
			continue
		}
		fixed[sf.path] = true
	}

	if len(fixed) == 0 {
		return nil
	}
	out := make([]string, 0, len(fixed))
	for k := range fixed {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// fixPrivileged 把单个已知特权程序修回 root:root + setuid。
func fixPrivileged(p string, st os.FileInfo) error {
	if uidOf(st) != 0 {
		if err := os.Chown(p, 0, 0); err != nil {
			return err
		}
	}
	if st.Mode()&os.ModeSetuid == 0 {
		mode := st.Mode().Perm() | os.ModeSetuid
		if err := os.Chmod(p, mode); err != nil {
			return err
		}
	}
	return nil
}

// uidOf 取文件属主 uid；读不到就当非 root，触发修复分支。
func uidOf(st os.FileInfo) int {
	if stat, ok := st.Sys().(*syscall.Stat_t); ok {
		return int(stat.Uid)
	}
	return -1
}
