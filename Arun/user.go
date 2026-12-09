package main

import (
	"os"
	"os/user"
	"strconv"
	"syscall"
)

// runAs 是一个服务自己的运行账号。
//
// 容器里以 root 跑一切是 ABox 的现状，但「用户级程序」（比如只服务某个账号的守护进程）
// 本来就该掉到普通用户：换身份必须在 chroot 之后、exec 之前，且只有 root 做得到。
type runAs struct {
	UID    uint32
	GID    uint32
	Groups []uint32
	Home   string
	Name   string
}

// lookupUser 读容器视角的 /etc/passwd 与 /etc/group。
//
// 用 os/user 而不是自己解析：CGO_ENABLED=0 时它走纯 Go 的读文件分支，
// 而 arun 已经在 chroot 后的容器文件系统里，看到的正是容器自己的那份。
func lookupUser(name string) (*runAs, error) {
	u, err := user.Lookup(name)
	if err != nil {
		return nil, err
	}
	uid, err1 := strconv.ParseUint(u.Uid, 10, 32)
	gid, err2 := strconv.ParseUint(u.Gid, 10, 32)
	if err1 != nil || err2 != nil {
		return nil, err1
	}
	out := &runAs{UID: uint32(uid), GID: uint32(gid), Home: u.HomeDir, Name: u.Username}
	if ids, gerr := u.GroupIds(); gerr == nil {
		for _, g := range ids {
			if n, cerr := strconv.ParseUint(g, 10, 32); cerr == nil {
				out.Groups = append(out.Groups, uint32(n))
			}
		}
	}
	return out, nil
}

// credential 换成 exec.Cmd 要的形态
func (r *runAs) credential() *syscall.Credential {
	c := &syscall.Credential{Uid: r.UID, Gid: r.GID}
	if len(r.Groups) > 0 {
		c.Groups = r.Groups
	}
	return c
}

// env 只覆盖与身份有关的三项，其余环境留给定义里的 environment
func (r *runAs) env() []string {
	if r == nil {
		return nil
	}
	return []string{"HOME=" + r.Home, "USER=" + r.Name, "LOGNAME=" + r.Name}
}

// safeUserName 判断用户名能不能写进定义文件（不查存在性，那是 lookupUser 的事）
func safeUserName(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == '-', r == '_', r == '.', r == '@', r == '\\':
		default:
			return false
		}
	}
	return true
}

func currentUID() int { return os.Geteuid() }
