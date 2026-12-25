// Package shellinit 集中处理容器内交互 shell 的选择与 profile/rc 加载。
//
// 类 chroot 模式（internal/daemon）与 UML 模式（internal/uml）共用这一份逻辑：
// 两者都是「在容器文件系统里启动一个交互会话」，差别只在进程进入容器的方式，
// 因此 shell 优先级、HOME/SHELL 环境变量、bash 的 rcfile 启动脚本必须完全一致，
// 否则在 UML 下就会出现 profile/.zshrc/.bashrc 不生效、指定 shell 被忽略的问题。
package shellinit

import (
	"abox/internal/i18n"
	"os"
	"path/filepath"
	"strings"

	"abox/internal/passwd"
)

const (
	// DefaultPath 是容器会话的底线 PATH，与类 chroot 模式的 seedEnv 一致。
	DefaultPath = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

	// BashStartupPath 是 abox 写进容器 /run 的 bash 启动脚本（容器内路径）。
	//
	// bash 只有作为「交互非登录」shell 才读 ~/.bashrc；abox 以前用 `bash -l` 起会话，
	// 登录 bash 只读 ~/.bash_profile / ~/.bash_login / ~/.profile——不少发行版（Alpine、
	// 极简 rootfs、Arch 默认等）并没有在 profile 里 source ~/.bashrc，于是用户写在
	// ~/.bashrc 里的别名、PATH、提示符全都不生效。
	//
	// 这里不再靠 `-l`，而是用 `bash --rcfile /run/abox-bashrc -i` 起交互 shell，由这份
	// 脚本按标准登录顺序把 /etc/profile、~/.profile 等读一遍，最后补上 ~/.bashrc。
	// 放在 /run（每次启动挂的新 tmpfs）里，不污染 rootfs，容器停止即消失。
	BashStartupPath = "/run/abox-bashrc"
)

// BashStartupScript 等价于「登录 bash 再读 ~/.bashrc」，每个文件只读一次。
//
// 关键点：
//   - 先读 /etc/profile，再按 bash 登录 shell 的顺序读第一个存在的
//     ~/.bash_profile / ~/.bash_login / ~/.profile；
//   - profile 自己已经 source 过 ~/.bashrc（Ubuntu/Debian 的 ~/.profile 就是这样）时
//     不再重复读，避免 PATH 被追加两遍、PROMPT_COMMAND 叠两份；
//   - /etc/bash.bashrc 同理：/etc/profile 已引用它就不重复。
func BashStartupScript() string {
	return i18n.T(`# abox: bash 启动文件（等价于登录 shell + ~/.bashrc，只读一遍）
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
`, "# abox: bash startup file (equivalent to login shell + ~/.bashrc, sourced once)\n__abox_prof=\nif [ -r /etc/profile ]; then . /etc/profile; fi\nif [ -r /etc/bash.bashrc ]; then\n  __abox_sys=0\n  if [ -r /etc/profile ] && grep -q 'bash\\.bashrc' /etc/profile 2>/dev/null; then __abox_sys=1; fi\n  if [ \"$__abox_sys\" = 0 ]; then . /etc/bash.bashrc; fi\nfi\nif [ -r \"$HOME/.bash_profile\" ]; then __abox_prof=\"$HOME/.bash_profile\"\nelif [ -r \"$HOME/.bash_login\" ]; then __abox_prof=\"$HOME/.bash_login\"\nelif [ -r \"$HOME/.profile\" ]; then __abox_prof=\"$HOME/.profile\"\nfi\nif [ -n \"$__abox_prof\" ]; then . \"$__abox_prof\"; fi\nif [ -r \"$HOME/.bashrc\" ]; then\n  __abox_has=0\n  for __abox_f in /etc/profile /etc/bash.bashrc \"$__abox_prof\"; do\n    if [ -n \"$__abox_f\" ] && [ -r \"$__abox_f\" ] && grep -qE '(^|[^[:alnum:]_.-])\\.bashrc' \"$__abox_f\" 2>/dev/null; then\n      __abox_has=1\n    fi\n  done\n  if [ \"$__abox_has\" = 0 ]; then . \"$HOME/.bashrc\"; fi\nfi\nunset __abox_prof __abox_sys __abox_has __abox_f\n")
}

// shellSearchDirs 是容器内查找 shell 名字时按顺序试的目录。
var shellSearchDirs = []string{"/usr/local/bin", "/usr/bin", "/bin", "/usr/local/sbin", "/usr/sbin", "/sbin"}

// SearchDirs 返回查找 shell 名字时依次尝试的目录。
func SearchDirs() []string {
	return append([]string(nil), shellSearchDirs...)
}

// WriteBashStartup 把 bash 启动脚本写进容器的 /run（调用前 /run 已挂 tmpfs）。
// 写不进去只影响 bash 的 rc 加载方式，调用方记日志后退回 `bash -l`。
func WriteBashStartup(rootRunDir string) error {
	if err := os.MkdirAll(rootRunDir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(rootRunDir, filepath.Base(BashStartupPath)),
		[]byte(BashStartupScript()), 0o644)
}

// Exists 判断容器内某个绝对路径是否存在。
func Exists(rootfs, p string) bool {
	if !filepath.IsAbs(p) {
		return false
	}
	_, err := os.Stat(filepath.Join(rootfs, p))
	return err == nil
}

// Resolver 描述一次容器会话的 shell 解析上下文。
//
// Rootfs 是容器根目录在调用方视角里的路径：类 chroot 模式是宿主上的 rootfs 目录，
// UML 模式是客户机里的 "/"。
type Resolver struct {
	Rootfs string
	// Shell 是实例元数据里的交互 shell（-s / --shell）。
	Shell string
	// DefaultUser 是实例默认用户（-u）；空或 root 都按 root 处理。
	DefaultUser string
}

// LookupAccount 解析会话要用的容器账号：空名沿用实例默认。
// 查不到只返回 nil，由调用方报错。
func (r *Resolver) LookupAccount(user string) *passwd.User {
	if user == "" {
		user = r.DefaultUser
	}
	if user == "" || user == "root" {
		return nil
	}
	u, err := passwd.Lookup(r.Rootfs, user)
	if err != nil {
		return nil
	}
	return u
}

// PasswdShell 取账号在容器 /etc/passwd 里配置的登录 shell（绝对路径且确实存在）。
// root 账号在没有显式 -u 时 acct 为 nil，这里补查一次，保证 chsh 改成 zsh 的 root
// 也能进 zsh。
func (r *Resolver) PasswdShell(acct *passwd.User) string {
	if acct == nil {
		u, err := passwd.Lookup(r.Rootfs, "root")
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
	if !Exists(r.Rootfs, sh) {
		return ""
	}
	return sh
}

// Resolve 把 shell 名或路径落到容器内的绝对路径；找不到返回空。
func (r *Resolver) Resolve(cand string) string {
	if strings.HasPrefix(cand, "/") {
		if Exists(r.Rootfs, cand) {
			return cand
		}
		return ""
	}
	for _, dir := range shellSearchDirs {
		if p := dir + "/" + cand; Exists(r.Rootfs, p) {
			return p
		}
	}
	return ""
}

// InteractiveArgv 给出以交互方式启动该 shell 的参数。
//
// bash 走 --rcfile 加载 abox 的启动脚本（登录 profile + ~/.bashrc 一次读全）；
// 其它 shell 用 -l：zsh 登录交互会依次读 .zshenv/.zprofile/.zshrc/.zlogin，
// POSIX sh/dash/ash 登录读 /etc/profile 与 ~/.profile，fish 登录同样读自己的配置。
func (r *Resolver) InteractiveArgv(path string) []string {
	if filepath.Base(path) == "bash" && Exists(r.Rootfs, BashStartupPath) {
		return []string{path, "--rcfile", BashStartupPath, "-i"}
	}
	return []string{path, "-l"}
}

// CaptureCapableShell 判断该 shell 能否用来抓登录环境（POSIX 语法 + `env -0`）。
// passwd 里的登录 shell 可能是 fish/csh 之类，抓环境时退回常见的 POSIX shell。
func CaptureCapableShell(path string) bool {
	switch filepath.Base(path) {
	case "bash", "zsh", "sh", "dash", "ash", "ksh", "mksh":
		return true
	}
	return false
}

// ShellArgv 决定交互会话用哪个 shell：请求指定 > 实例元数据 > 容器账号的登录 shell > 探测。
// 返回的 acct 是会话实际生效的账号，供 HOME/USER/SHELL 环境变量使用。
func (r *Resolver) ShellArgv(prefer, user string) ([]string, *passwd.User, error) {
	acct := r.LookupAccount(user)
	if user != "" && user != "root" && acct == nil {
		_, err := passwd.Lookup(r.Rootfs, user)
		return nil, nil, err
	}
	for _, cand := range []string{prefer, r.Shell} {
		if cand == "" {
			continue
		}
		if p := r.Resolve(cand); p != "" {
			return r.InteractiveArgv(p), acct, nil
		}
		if strings.HasPrefix(cand, "/") {
			continue
		}
		// 给了名字但在常见目录里找不到：交给容器自己的 PATH 去找。
		return []string{"/bin/sh", "-lc", "exec " + shQuote(cand) + " -l"}, acct, nil
	}
	if p := r.PasswdShell(acct); p != "" {
		return r.InteractiveArgv(p), acct, nil
	}
	for _, cand := range []string{"/bin/bash", "/usr/bin/bash", "/bin/zsh", "/usr/bin/zsh", "/bin/sh"} {
		if Exists(r.Rootfs, cand) {
			return r.InteractiveArgv(cand), acct, nil
		}
	}
	return []string{"/bin/sh", "-l"}, acct, nil
}

// SeedEnv 是任何会话都有的底线环境：账号、默认 PATH、终端与容器登录 shell。
// /etc/environment 不在这里，由调用方按优先级覆盖。
func SeedEnv(acct *passwd.User, term, shell string, tty bool) []string {
	if term == "" {
		term = "xterm-256color"
	}
	home, account := "/root", "root"
	if acct != nil {
		home, account = acct.Home, acct.Name
	}
	if shell == "" {
		shell = "/bin/sh"
	}
	env := []string{
		"PATH=" + DefaultPath,
		"HOME=" + home,
		"USER=" + account,
		"LOGNAME=" + account,
		"SHELL=" + shell,
	}
	if tty {
		env = append(env, "TERM="+term)
	}
	return env
}

// OverlayEnv 合并两份 KEY=VALUE 环境，extra 覆盖 base；每个键只保留一个值。
func OverlayEnv(base, extra []string) []string {
	if len(extra) == 0 {
		return base
	}
	out := make([]string, 0, len(base)+len(extra))
	idx := make(map[string]int, len(base)+len(extra))
	put := func(kv string) {
		k, _, ok := strings.Cut(kv, "=")
		if !ok || k == "" {
			return
		}
		if i, seen := idx[k]; seen {
			out[i] = kv
			return
		}
		idx[k] = len(out)
		out = append(out, kv)
	}
	for _, kv := range base {
		put(kv)
	}
	for _, kv := range extra {
		put(kv)
	}
	return out
}

func shQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
