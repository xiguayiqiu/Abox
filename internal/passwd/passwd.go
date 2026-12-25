// Package passwd 读容器 rootfs 里的 /etc/passwd 与 /etc/group。
//
// abox 的二进制是 CGO_ENABLED=0 的静态构建，用不了 libc 的 NSS，标准库的
// user.Lookup 也会去读**宿主**的 passwd——而 `-u` 要的是**容器里**的用户。
// 所以这里自己解析这两个文件：只取需要的字段，不做命名服务、不查 NIS/LDAP。
package passwd

import (
	"abox/internal/i18n"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// User 是容器里的一个账号。
type User struct {
	Name  string
	UID   int
	GID   int
	Home  string
	Shell string
	// Groups 含主组，已去重并按数值排好，直接能喂给 setgroups。
	Groups []int
}

// Lookup 在 rootfs 目录里按用户名或数字 uid 找账号。
//
// 空名字交给调用方自己处理（约定是 root），这里不猜默认值。
func Lookup(rootfs, name string) (*User, error) {
	if name == "" {
		return nil, errors.New(i18n.T("用户名为空", "username is empty"))
	}
	byName := name
	asUID, uidErr := strconv.Atoi(name)
	if rootfs == "" {
		return nil, errors.New(i18n.T("需要 rootfs 目录才能查用户", "rootfs directory is required to look up users"))
	}
	data, err := os.ReadFile(filepath.Join(rootfs, "etc", "passwd"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, i18n.Errorf("%s 里没有 etc/passwd，这不是一个发行版目录", "%s has no etc/passwd; this is not a distribution directory", rootfs)
		}
		return nil, i18n.Errorf("读 %s/etc/passwd: %w", "failed to read %s/etc/passwd: %w", rootfs, err)
	}

	var found *User
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Split(strings.TrimSpace(line), ":")
		if len(f) < 7 {
			continue
		}
		if f[0] != byName && !(uidErr == nil && asUID == atoi(f[2])) {
			continue
		}
		found = &User{
			Name:  f[0],
			UID:   atoi(f[2]),
			GID:   atoi(f[3]),
			Home:  f[5],
			Shell: f[6],
		}
		break
	}
	if found == nil {
		return nil, i18n.Errorf("容器里没有用户 %q（%s/etc/passwd 找不到）", "no user %q in the container (not found in %s/etc/passwd)", name, rootfs)
	}
	found.Groups = append(found.Groups, found.GID)
	found.addGroups(rootfs)
	sort.Ints(found.Groups)
	found.Groups = dedup(found.Groups)
	if found.Home == "" {
		found.Home = "/"
	}
	return found, nil
}

// addGroups 把 /etc/group 里显式列了这个名字的附加组加进来。
//
// 读不到 group 文件不算失败：主组已经拿到了，最坏情况是少几个附加组，
// 而不是因为一个可选文件拒绝启动。
func (u *User) addGroups(rootfs string) {
	data, err := os.ReadFile(filepath.Join(rootfs, "etc", "group"))
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Split(strings.TrimSpace(line), ":")
		if len(f) < 4 {
			continue
		}
		gid := atoi(f[2])
		for _, m := range strings.Split(f[3], ",") {
			if strings.TrimSpace(m) == u.Name {
				u.Groups = append(u.Groups, gid)
				break
			}
		}
	}
}

func atoi(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return -1
	}
	return n
}

func dedup(in []int) []int {
	out := in[:0]
	for i, v := range in {
		if i > 0 && v == in[i-1] {
			continue
		}
		out = append(out, v)
	}
	return out
}
