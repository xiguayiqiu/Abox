package daemon

import (
	"abox/internal/i18n"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// tiocsctty 是 Linux 的 TIOCSCTTY ioctl（把 fd 0 的终端设为控制终端）。
// x/sys/unix 没有导出它，值在 linux 各版本稳定。
const tiocsctty = 0x540E

// RunEntry 实现隐藏的 __entry 子命令。
//
// 必须由它做 setsid/TIOCSCTTY/chroot：这些调用要发生在 fork 之后、exec 之前，
// 而 holder 自己是容器 PID 1，不能替所有会话改命名空间根。
func RunEntry(args []string) error {
	o, err := parseEntryArgs(args)
	if err != nil {
		return err
	}
	rootfs, cwd, tty, argv := o.Rootfs, o.Cwd, o.Tty, o.Argv
	if len(argv) == 0 {
		return errors.New(i18n.T("__entry 缺少要执行的命令", "__entry is missing the command to execute"))
	}
	// 锁线程，保证 chroot/setsid 只影响这个即将被 exec 替换的进程。
	runtime.LockOSThread()

	// 每个会话都是独立进程组组长：holder 或守护进程清理时能整组回收。
	if _, err := unix.Setsid(); err != nil && !errors.Is(err, unix.EPERM) {
		return i18n.Errorf("setsid 失败: %w", "setsid failed: %w", err)
	}
	if tty {
		if err := unix.IoctlSetInt(0, tiocsctty, 0); err != nil && !errors.Is(err, unix.EINVAL) {
			// 没有控制终端时 shell 仍能用，只是没有作业控制。
			i18n.Fprintf(os.Stderr, "abox entry: 设置控制终端失败（忽略）: %v\n", "abox entry: failed to set controlling terminal (ignored): %v\n", err)
		}
	}
	// 先剥掉危险能力，再装 seccomp：PR_CAPBSET_DROP 也是 prctl，放在过滤器安装前跑，
	// 免得被继承来的应用策略按参数拦截；这层不依赖 seccomp，App 启动的会话也生效。
	if err := dropDangerousCapabilities(); err != nil {
		return err
	}
	// seccomp 过滤器是 per-thread 的：必须在这个即将被 exec 替换的会话进程里装。
	// 必须在 chroot 之前：判断「已继承过滤器链」要读宿主 /proc，容器里不一定挂了 /proc。
	// 此时还是 root（有 CAP_SYS_ADMIN），不需要 no_new_privs；exec 后过滤器仍在。
	inheritedSeccomp := hasInheritedSeccomp()
	if err := installSeccompBlacklist(); err != nil {
		return err
	}
	// cgroup 进程隔离：只有 holder 确认实例已有 cgroup 归属时才带 --guard-fd 进来。
	// 失败或继承链冲突都只退让并记日志，不阻断会话；只有 listener 交接断链时
	// 必须停下（否则相关 syscall 会没人应答）。
	if o.GuardFD >= 0 {
		if inheritedSeccomp {
			notifyGuardSkip(o.GuardFD, i18n.T("已继承外来 seccomp 过滤器链，激活它会让容器程序被 SIGSYS 杀掉，退回原有行为", "Inherited a foreign seccomp filter chain; activating it would kill container programs with SIGSYS, falling back to original behavior"))
		} else if err := installProcessGuard(o.GuardFD); err != nil {
			var linkErr *guardLinkError
			if errors.As(err, &linkErr) {
				_ = unix.Close(o.GuardFD)
				return err
			}
			notifyGuardSkip(o.GuardFD, err.Error())
		}
		_ = unix.Close(o.GuardFD)
	}
	if rootfs != "" {
		if err := unix.Chroot(rootfs); err != nil {
			return fmt.Errorf("chroot %s: %w", rootfs, err)
		}
	}
	if cwd == "" {
		cwd = "/"
	}
	if err := unix.Chdir(cwd); err != nil {
		// 指定目录不存在时退回根目录，别让会话直接起不来。
		if err2 := unix.Chdir("/"); err2 != nil {
			return i18n.Errorf("进入 %s 失败: %w", "Failed to enter %s: %w", cwd, err)
		}
		i18n.Fprintf(os.Stderr, "abox entry: 工作目录 %s 不存在，已用 /\n", "abox entry: working directory %s does not exist, using /\n", cwd)
	}
	// 降权必须在 chroot/chdir 之后、exec 之前：这三个调用都要求还是 root 才能做，
	// 而 uid 一旦改了就读不到容器里的影子文件了。
	if err := dropPrivilege(o); err != nil {
		return err
	}
	env := childEnv()
	// syscall.Exec 走的是裸 execve，不做 PATH 查找；chroot 之后按容器内 PATH 自己解析。
	target := resolveInPath(argv[0], env)
	if err := syscall.Exec(target, argv, env); err != nil {
		return i18n.Errorf("执行 %s 失败: %w（容器内 PATH 找不到可执行文件？）", "Failed to execute %s: %w (executable not found in container PATH?)", strings.Join(argv, " "), err)
	}
	return nil
}

// resolveInPath 在已 chroot 的视角下把命令名解析成绝对路径。
func resolveInPath(name string, env []string) string {
	if name == "" || strings.ContainsRune(name, '/') {
		return name
	}
	path := envValue(env, "PATH")
	if path == "" {
		path = defaultContainerPath
	}
	for _, dir := range filepath.SplitList(path) {
		if dir == "" {
			dir = "."
		}
		cand := filepath.Join(dir, name)
		if unix.Faccessat(unix.AT_FDCWD, cand, unix.X_OK, unix.AT_EACCESS) == nil {
			return cand
		}
	}
	return name
}

func envValue(env []string, key string) string {
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok && k == key {
			return v
		}
	}
	return ""
}

// childEnv 组装子进程最终看到的环境：继承 daemon/holder 的，再补上缺的 HOME/PATH。
func childEnv() []string {
	env := os.Environ()
	if os.Getenv("HOME") == "" {
		env = append(env, "HOME=/root")
	}
	if os.Getenv("PATH") == "" {
		env = append(env, "PATH="+defaultContainerPath)
	}
	return env
}

// parseEntryArgs 解析 __entry 的参数，命令用 -- 分隔。
// entryOpts 是 __entry 收到的一次会话启动请求。
type entryOpts struct {
	Rootfs string
	Cwd    string
	Tty    bool
	Argv   []string
	// UID/GID <0 表示不改身份（沿用 root）；Groups 只在给了 UID 时生效。
	UID    int
	GID    int
	Groups []int
	// GuardFD >=0 时表示这是 holder 传来的 cgroup 进程隔离通知通道 fd。
	GuardFD int
}

// dropPrivilege 按请求换到容器里的账号。
//
// 顺序有讲究：setgroups → setgid → setuid。反过来先改 uid 就没权限改组了。
func dropPrivilege(o *entryOpts) error {
	if o.UID < 0 && o.GID < 0 {
		return nil
	}
	if o.GID >= 0 {
		if err := unix.Setgroups(o.Groups); err != nil {
			return fmt.Errorf("setgroups %v: %w", o.Groups, err)
		}
		if err := unix.Setgid(o.GID); err != nil {
			return fmt.Errorf("setgid %d: %w", o.GID, err)
		}
	}
	if o.UID >= 0 {
		if err := unix.Setuid(o.UID); err != nil {
			return fmt.Errorf("setuid %d: %w", o.UID, err)
		}
	}
	return nil
}

func parseEntryArgs(args []string) (*entryOpts, error) {
	o := &entryOpts{UID: -1, GID: -1, GuardFD: -1}
	var rootfs, cwd string
	var tty bool
	i := 0
	for ; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			i++
			break
		}
		name, inline, hasInline := strings.Cut(a, "=")
		val := ""
		if hasInline {
			val = inline
		} else if i+1 < len(args) {
			val = args[i+1]
		}
		switch name {
		case "--uid", "--gid", "--guard-fd":
			if !hasInline && i+1 >= len(args) {
				return nil, i18n.Errorf("%s 缺少取值", "%s is missing a value", a)
			}
			if !hasInline {
				i++
			}
			n, cerr := strconv.Atoi(val)
			if cerr != nil {
				return nil, i18n.Errorf("%s 需要数字，收到 %q", "%s needs a number, got %q", a, val)
			}
			switch name {
			case "--uid":
				o.UID = n
			case "--gid":
				o.GID = n
			default:
				if n < 0 {
					return nil, i18n.Errorf("--guard-fd 不能为负: %d", "--guard-fd cannot be negative: %d", n)
				}
				o.GuardFD = n
			}
		case "--groups":
			if !hasInline && i+1 >= len(args) {
				return nil, i18n.Errorf("%s 缺少取值", "%s is missing a value", a)
			}
			if !hasInline {
				i++
			}
			for _, g := range strings.Split(val, ",") {
				g = strings.TrimSpace(g)
				if g == "" {
					continue
				}
				n, cerr := strconv.Atoi(g)
				if cerr != nil {
					return nil, i18n.Errorf("--groups 里有非数字 %q", "--groups contains non-numeric %q", g)
				}
				o.Groups = append(o.Groups, n)
			}
		case "--rootfs", "--cwd":
			if !hasInline && i+1 >= len(args) {
				return nil, i18n.Errorf("%s 缺少取值", "%s is missing a value", a)
			}
			if !hasInline {
				i++
			}
			if name == "--rootfs" {
				rootfs = val
			} else {
				cwd = val
			}
		case "--tty":
			tty = true
		case "--env":
			// env 通过 cmd.Env 已经带进来了，这里只吃掉参数保持兼容。
			if !hasInline && i+1 < len(args) && !strings.HasPrefix(args[i+1], "--") {
				i++
			}
		default:
			return nil, i18n.Errorf("__entry 不认识参数 %q", "__entry does not recognize argument %q", a)
		}
	}
	o.Rootfs, o.Cwd, o.Tty, o.Argv = rootfs, cwd, tty, args[i:]
	return o, nil
}
