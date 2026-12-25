package daemon

import (
	"abox/internal/passwd"
	"abox/internal/shellinit"
)

// 与 internal/uml 共用的 shell 解析与启动脚本（见 internal/shellinit）。
// 这里保留薄包装，让类 chroot 模式的调用方与单测保持原接口。
const (
	bashStartupPath = shellinit.BashStartupPath
)

var shellSearchDirs = shellinit.SearchDirs()

func writeBashStartup(rootRunDir string) error {
	return shellinit.WriteBashStartup(rootRunDir)
}

func (h *holder) resolver() shellinit.Resolver {
	return shellinit.Resolver{Rootfs: h.rootfs, Shell: h.shell, DefaultUser: h.user}
}

// lookupAccount 解析会话要用的容器账号：空名或 "root" 沿用实例默认。
func (h *holder) lookupAccount(user string) *passwd.User {
	if user == "" {
		user = h.user
	}
	if user == "" || user == "root" {
		return h.acct
	}
	u, err := passwd.Lookup(h.rootfs, user)
	if err != nil {
		return nil
	}
	return u
}

// passwdShell 取账号在容器 /etc/passwd 里配置的登录 shell（绝对路径且确实存在）。
func (h *holder) passwdShell(acct *passwd.User) string {
	r := h.resolver()
	return r.PasswdShell(acct)
}

// resolveShell 把请求里的 shell 名或路径落到容器内的绝对路径；找不到返回空。
func (h *holder) resolveShell(cand string) string {
	r := h.resolver()
	return r.Resolve(cand)
}

// interactiveArgv 给出以交互方式启动该 shell 的参数。
func (h *holder) interactiveArgv(path string) []string {
	r := h.resolver()
	return r.InteractiveArgv(path)
}

// captureCapableShell 判断该 shell 能否用来抓登录环境（POSIX 语法 + `env -0`）。
func captureCapableShell(path string) bool {
	return shellinit.CaptureCapableShell(path)
}

// shellArgv 决定交互会话用哪个 shell：请求指定 > 实例元数据 > 容器账号的登录 shell > 探测。
func (h *holder) shellArgv(prefer, user string) []string {
	r := h.resolver()
	argv, _, _ := r.ShellArgv(prefer, user)
	return argv
}
