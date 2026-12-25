package daemon

import (
	"abox/internal/i18n"
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"abox/internal/shellinit"
	"golang.org/x/sys/unix"
)

// 登录环境抓取：容器没有 init/PAM/登录会话时，abox 自己在就绪后模拟一次登录，
// 把 /etc/environment 与 profile/rc 导出的变量留在 bootEnv 里，供 exec 和自启使用。
const (
	bootEnvMark    = shellinit.BootEnvMark
	bootEnvCommand = shellinit.BootEnvCommand
	bootEnvTimeout = shellinit.BootEnvTimeout

	// defaultContainerPath 是容器会话的底线 PATH；与 seedEnv 同一份。
	defaultContainerPath = shellinit.DefaultPath
)

// androidHostEnv 是登录 shell 从父进程（holder 继承的 Android 宿主环境）漏进来的变量。
// 容器 profile 没重新赋值时，bash 会把它们原样留在环境里：留着会让容器里的工具选到
// Android 的 /system/bin 版本、LD_LIBRARY_PATH 指向宿主的 /system/lib、BOOTCLASSPATH
// 泄漏整份宿主 Java 库——行为不可预期，直接清掉。
var androidHostEnv = map[string]bool{
	"BOOTCLASSPATH":        true,
	"DEX2OATBOOTCLASSPATH": true,
	"ANDROID_DATA":         true,
	"ANDROID_ROOT":         true,
	"ANDROID_ART_ROOT":     true,
	"ANDROID_RUNTIME_ROOT": true,
	"ANDROID_TZDATA_ROOT":  true,
	"ANDROID_I18N_ROOT":    true,
	"ANDROID_HOSTNAME":     true,
	"ASAN_OPTIONS":         true,
	"LD_LIBRARY_PATH":      true,
}

// androidPathDirs 是宿主 PATH 里的目录前缀；容器 PATH 不该含它们。
var androidPathDirs = []string{"/system", "/apex", "/vendor", "/product", "/odm", "/data/"}

// sanitizeBootEnv 清掉登录快照里漏进来的 Android 宿主环境。
func sanitizeBootEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || !validEnvName(k) {
			continue
		}
		if androidHostEnv[k] {
			continue
		}
		if k == "PATH" {
			v = containerPath(v)
			if v == "" {
				continue
			}
		}
		out = append(out, k+"="+v)
	}
	return out
}

// containerPath 把 PATH 里的宿主目录段去掉；全被滤掉时退回容器标准 PATH。
func containerPath(path string) string {
	seen := make(map[string]bool, 8)
	parts := make([]string, 0, 8)
	for _, d := range strings.Split(path, ":") {
		if d == "" || seen[d] || hostPathDir(d) {
			continue
		}
		seen[d] = true
		parts = append(parts, d)
	}
	if len(parts) == 0 {
		return defaultContainerPath
	}
	return strings.Join(parts, ":")
}

// hostPathDir 判断一个 PATH 目录是不是 Android 宿主目录。
func hostPathDir(dir string) bool {
	for _, p := range androidPathDirs {
		if strings.HasPrefix(dir, p) {
			return true
		}
	}
	return false
}

// loadBootEnv 在容器文件系统就绪后调用一次。失败只记日志，不阻断启动——
// 环境变量拿不到顶多是行为退回旧版，容器本身还能用。
func (h *holder) loadBootEnv() {
	h.pamEnv = readPamEnv(h.rootfs)
	shell := h.bootShellPath()
	if shell == "" {
		i18n.Fprintf(os.Stderr, "abox holder(%s): 容器里没有可用的登录 shell，跳过登录环境\n", "abox holder(%s): no usable login shell in container, skipping login environment\n", h.name)
		return
	}
	h.envShell = shell
	out, err := h.captureShellEnv(shell, true, nil)
	if err != nil {
		i18n.Fprintf(os.Stderr, "abox holder(%s): 读取容器登录环境失败（%s）: %v\n", "abox holder(%s): failed to read container login environment (%s): %v\n", h.name, shell, err)
		return
	}
	env := parseShellEnv(out)
	// 登录 bash 只读 profile 系文件，~/.bashrc 要交互非登录才读；标准桌面发行版
	// 通常由 ~/.profile 里 source 它。这里补抓一次，让只把 export 写在 .bashrc 的人也能拿到。
	// 第二次以「已抓到的登录环境」为底，.bashrc 里的 PATH 追加才叠在 profile 之上。
	if filepath.Base(shell) == "bash" {
		seed := overlayEnv(overlayEnv(h.seedEnv(sessionSpec{Term: "dumb"}), h.pamEnv), env)
		if extra, err := h.captureShellEnv(shell, false, seed); err == nil {
			env = overlayEnv(env, parseShellEnv(extra))
		}
	}
	if len(env) == 0 {
		i18n.Fprintf(os.Stderr, "abox holder(%s): 登录 shell 没有返回环境（%s）\n", "abox holder(%s): login shell returned no environment (%s)\n", h.name, shell)
		return
	}
	h.bootEnv = sanitizeBootEnv(env)
	i18n.Fprintf(os.Stderr, "abox holder(%s): 已载入容器登录环境 %d 项（%s）\n", "abox holder(%s): loaded %d container login environment entries (%s)\n", h.name, len(h.bootEnv), shell)
}

// captureShellEnv 在容器里以默认用户跑一次登录 shell，用 NUL 分隔导出整个环境。
// login 为 true 用 -lic（读 profile），false 用 -ic（只读交互 rc，给 bash 补抓 .bashrc）。
// seed 非空时作为这次 shell 的初始环境（第二次抓 bashrc 要叠在登录环境之上）。
func (h *holder) captureShellEnv(shell string, login bool, seed []string) ([]byte, error) {
	flag := "-ic"
	if login {
		flag = "-lic"
	}
	args := []string{h.self, "__entry", "--rootfs", h.rootfs}
	if a := h.acct; a != nil {
		args = append(args, "--uid", fmt.Sprint(a.UID), "--gid", fmt.Sprint(a.GID),
			"--groups", strings.Join(ints(a.Groups), ","))
	}
	// 抓登录环境本身也是在容器里执行 shell（profile/rc 可被 rootfs 控制），
	// 同样接上进程隔离通道，避免它在过滤器生效前成为绕过口。
	var guardChild *os.File
	if h.cgIdentity != nil {
		if fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_SEQPACKET|unix.SOCK_CLOEXEC, 0); err == nil {
			guardChild = os.NewFile(uintptr(fds[1]), "abox-guard")
			go h.collectGuardLink(fds[0], "bootenv")
			args = append(args, "--guard-fd", "3")
		} else {
			i18n.Fprintf(os.Stderr, "abox holder(%s): 创建登录环境进程隔离通道失败: %v\n", "abox holder(%s): failed to create login environment isolation channel: %v\n", h.name, err)
		}
	}
	args = append(args, "--", shell, flag, bootEnvCommand)

	ctx, cancel := context.WithTimeout(context.Background(), bootEnvTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	if seed == nil {
		seed = overlayEnv(h.seedEnv(sessionSpec{Term: "dumb"}), h.pamEnv)
	}
	cmd.Env = seed
	if guardChild != nil {
		cmd.ExtraFiles = []*os.File{guardChild}
		defer guardChild.Close()
	}
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	var err error
	if guardChild != nil {
		// 父进程拿到子端后立刻关掉自己的副本，子进程早退时 collector 才能看到 EOF。
		startErr := cmd.Start()
		_ = guardChild.Close()
		if startErr != nil {
			err = startErr
		} else {
			err = cmd.Wait()
		}
	} else {
		err = cmd.Run()
	}
	if ctx.Err() == context.DeadlineExceeded {
		return nil, i18n.Errorf("登录 shell 超时（%s）", "login shell timed out (%s)", bootEnvTimeout)
	}
	if err != nil {
		msg := strings.TrimSpace(errBuf.String())
		if i := strings.LastIndexByte(msg, '\n'); i >= 0 {
			msg = msg[i+1:]
		}
		if msg == "" {
			return nil, err
		}
		return nil, fmt.Errorf("%v: %s", err, msg)
	}
	return out.Bytes(), nil
}

// 与 internal/uml 共用的登录环境解析（见 internal/shellinit/bootenv.go）。
func parseShellEnv(out []byte) []string { return shellinit.ParseShellEnv(out) }

func validEnvName(k string) bool { return shellinit.ValidEnvName(k) }

func readPamEnv(rootfs string) []string { return shellinit.ReadPamEnv(rootfs) }

// bootShellPath 选抓登录环境的 shell：用户显式路径 > 实例元数据里的名字 > 常见登录 shell。
// 返回绝对路径，保证 __entry 里能直接 exec、也让 SHELL 变量有正确落点。
func (h *holder) bootShellPath() string {
	if strings.HasPrefix(h.shell, "/") {
		if existsInRootfs(h.rootfs, h.shell) {
			return h.shell
		}
	} else if h.shell != "" {
		for _, dir := range shellSearchDirs {
			if p := dir + "/" + h.shell; existsInRootfs(h.rootfs, p) {
				return p
			}
		}
	}
	// 容器账号 /etc/passwd 里配置的登录 shell（比如改成 zsh）优先于通用探测。
	if p := h.passwdShell(h.acct); p != "" && captureCapableShell(p) {
		return p
	}
	for _, p := range []string{"/bin/bash", "/usr/bin/bash", "/bin/zsh", "/usr/bin/zsh", "/bin/sh"} {
		if existsInRootfs(h.rootfs, p) {
			return p
		}
	}
	return ""
}
