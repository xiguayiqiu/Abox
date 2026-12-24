package daemon

import (
	"os"
	"path/filepath"
	"strings"

	"abox/internal/passwd"
)

// bashStartupPath 是 abox 写进容器 /run 的 bash 启动脚本（容器内路径）。
//
// bash 只有作为「交互非登录」shell 才读 ~/.bashrc；abox 以前用 `bash -l` 起会话，
// 登录 bash 只读 ~/.bash_profile / ~/.bash_login / ~/.profile——不少发行版（Alpine、
// 极简 rootfs、Arch 默认等）并没有在 profile 里 source ~/.bashrc，于是用户写在
// ~/.bashrc 里的别名、PATH、提示符全都不生效。
//
// 这里不再靠 `-l`，而是用 `bash --rcfile /run/abox-bashrc -i` 起交互 shell，由这份
// 脚本按标准登录顺序把 /etc/profile、~/.profile 等读一遍，最后补上 ~/.bashrc。
// 放在 /run（每次启动挂的新 tmpfs）里，不污染 rootfs，容器停止即消失。
const bashStartupPath = "/run/abox-bashrc"

// bashStartupScript 等价于「登录 bash 再读 ~/.bashrc」，每个文件只读一次。
//
// 关键点：
//   - 先读 /etc/profile，再按 bash 登录 shell 的顺序读第一个存在的
//     ~/.bash_profile / ~/.bash_login / ~/.profile；
//   - profile 自己已经 source 过 ~/.bashrc（Ubuntu/Debian 的 ~/.profile 就是这样）时
//     不再重复读，避免 PATH 被追加两遍、PROMPT_COMMAND 叠两份；
//   - /etc/bash.bashrc 同理：/etc/profile 已引用它就不重复。
const bashStartupScript = `# abox: bash 启动文件（等价于登录 shell + ~/.bashrc，只读一遍）
__abox_prof=
if [ -r /etc/profile ]; then . /etc/profile; fi
if [ -r /etc/bash.bashrc ]; then
  __abox_sys=0
  if [ -r /etc/profile ] && grep -q 'bash\.bashrc' /etc/profile 2>/dev/null; then __abox_sys=1; fi
  if [ "$__abox_sys" = 0 ]; then . /etc/bash.bashrc; fi
fi
if [ -r "$HOME/.bash_profile" ]; then __abox_prof="$HOME/.bash_profile"
elif [ -r "$HOME/.bash_login" ]; then __abox_prof="$HOME/.bash_login"
elif [ -r "$HOME/.profile" ]; then __abox_prof="$HOME/.profile"
fi
if [ -n "$__abox_prof" ]; then . "$__abox_prof"; fi
if [ -r "$HOME/.bashrc" ]; then
  __abox_has=0
  for __abox_f in /etc/profile /etc/bash.bashrc "$__abox_prof"; do
    if [ -n "$__abox_f" ] && [ -r "$__abox_f" ] && grep -qE '(^|[^[:alnum:]_.-])\.bashrc' "$__abox_f" 2>/dev/null; then
      __abox_has=1
    fi
  done
  if [ "$__abox_has" = 0 ]; then . "$HOME/.bashrc"; fi
fi
unset __abox_prof __abox_sys __abox_has __abox_f
`

// shellSearchDirs 是容器内查找 shell 名字时按顺序试的目录。
var shellSearchDirs = []string{"/usr/local/bin", "/usr/bin", "/bin", "/usr/local/sbin", "/usr/sbin", "/sbin"}

// writeBashStartup 把 bash 启动脚本写进容器的 /run（调用前 /run 已挂 tmpfs）。
// 写不进去只影响 bash 的 rc 加载方式，调用方记日志后退回 `bash -l`。
func writeBashStartup(rootRunDir string) error {
	if err := os.MkdirAll(rootRunDir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(rootRunDir, filepath.Base(bashStartupPath)),
		[]byte(bashStartupScript), 0o644)
}

// lookupAccount 解析会话要用的容器账号：空名或 "root" 沿用实例默认。
// 与 accountFor 不同，这里查不到只返回 nil，由 newSession 去报错。
func (h *holder) lookupAccount(user string) *passwd.User {
	if user == "" {
		return h.acct
	}
	u, err := passwd.Lookup(h.rootfs, user)
	if err != nil {
		return nil
	}
	return u
}

// passwdShell 取账号在容器 /etc/passwd 里配置的登录 shell（绝对路径且确实存在）。
// root 账号在没有显式 -u 时 h.acct 为 nil，这里补查一次，保证 chsh 改成 zsh 的 root
// 也能进 zsh。
func (h *holder) passwdShell(acct *passwd.User) string {
	if acct == nil {
		u, err := passwd.Lookup(h.rootfs, "root")
		if err != nil {
			return ""
		}
		acct = u
	}
	sh := acct.Shell
	if sh == "" || !strings.HasPrefix(sh, "/") {
		return ""
	}
	switch filepath.Base(sh) {
	case "nologin", "false", "sync", "shutdown", "halt":
		return ""
	}
	if !existsInRootfs(h.rootfs, sh) {
		return ""
	}
	return sh
}

// resolveShell 把请求里的 shell 名或路径落到容器内的绝对路径；找不到返回空。
func (h *holder) resolveShell(cand string) string {
	if strings.HasPrefix(cand, "/") {
		if existsInRootfs(h.rootfs, cand) {
			return cand
		}
		return ""
	}
	for _, dir := range shellSearchDirs {
		if p := dir + "/" + cand; existsInRootfs(h.rootfs, p) {
			return p
		}
	}
	return ""
}

// interactiveArgv 给出以交互方式启动该 shell 的参数。
//
// bash 走 --rcfile 加载 abox 的启动脚本（登录 profile + ~/.bashrc 一次读全）；
// 其它 shell 用 -l：zsh 登录交互会依次读 .zshenv/.zprofile/.zshrc/.zlogin，
// POSIX sh/dash/ash 登录读 /etc/profile 与 ~/.profile，fish 登录同样读自己的配置。
func (h *holder) interactiveArgv(path string) []string {
	if filepath.Base(path) == "bash" && existsInRootfs(h.rootfs, bashStartupPath) {
		return []string{path, "--rcfile", bashStartupPath, "-i"}
	}
	return []string{path, "-l"}
}

// captureCapableShell 判断该 shell 能否用来抓登录环境（POSIX 语法 + `env -0`）。
// passwd 里的登录 shell 可能是 fish/csh 之类，抓环境时退回常见的 POSIX shell。
func captureCapableShell(path string) bool {
	switch filepath.Base(path) {
	case "bash", "zsh", "sh", "dash", "ash", "ksh", "mksh":
		return true
	}
	return false
}

// shellArgv 决定交互会话用哪个 shell：请求指定 > 实例元数据 > 容器账号的登录 shell > 探测。
func (h *holder) shellArgv(prefer, user string) []string {
	for _, cand := range []string{prefer, h.shell} {
		if cand == "" {
			continue
		}
		if p := h.resolveShell(cand); p != "" {
			return h.interactiveArgv(p)
		}
		if strings.HasPrefix(cand, "/") {
			continue
		}
		// 给了名字但在常见目录里找不到：交给容器自己的 PATH 去找。
		return []string{"/bin/sh", "-lc", "exec " + shQuote(cand) + " -l"}
	}
	if p := h.passwdShell(h.lookupAccount(user)); p != "" {
		return h.interactiveArgv(p)
	}
	for _, cand := range []string{"/bin/bash", "/usr/bin/bash", "/bin/zsh", "/usr/bin/zsh", "/bin/sh"} {
		if existsInRootfs(h.rootfs, cand) {
			return h.interactiveArgv(cand)
		}
	}
	return []string{"/bin/sh", "-l"}
}

func shQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
