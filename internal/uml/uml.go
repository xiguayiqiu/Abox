// Package uml 实现 User-Mode Linux 模式的实例生命周期。
//
// 与类 chroot 模式（共享 Android 内核，靠 mount namespace + chroot 隔离）不同，
// UML 模式把一份独立的 Linux 内核当作普通用户态进程跑：rootfs 目录经 hostfs
// 直接成为客户机根目录，客户机拥有自己的 PID、挂载、网络与 syscall 边界。
// 代价是每次系统调用都要经宿主陷入，性能低于类 chroot。
//
// 宿主侧 __uml 守护进程负责拉起内核、在 con0 上与客户机 __uml-init 对齐，
// 并把实例 ctl.sock / session.sock 的字节流原样代理到 con0，从而复用
// abox exec / enter / shell / stop 整套协议。
package uml

import (
	"abox/internal/i18n"
	"bufio"
	"debug/elf"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"abox/internal/inst"
	"abox/internal/netcfg"
	"abox/internal/wire"

	"golang.org/x/sys/unix"
)

const (
	// KernelEnv 允许外部覆盖 UML 内核路径（调试或自定义构建）。
	KernelEnv = "ABOX_UML_KERNEL"
	// KernelAndroid 是 UML 内核的默认落点：`/sdcard/Abox/uml-kernel/linux.uml`。
	// 内核不再随 APK 内置：App 从云仓库（GitHub Releases，经国内镜像）下载到
	// 这个目录，或由用户手动把下载好的 linux.uml 放进来。
	KernelAndroid = "/sdcard/Abox/uml-kernel/linux.uml"
	// KernelLegacyAndroid 是旧版 App（内置内核时代）的落点，仅作兼容候选：
	// 升级前装过的设备仍能找到那份内核，不必重新下载。
	KernelLegacyAndroid = "/data/local/abox/uml/linux.uml"
	// KernelName 是构建产物名。
	KernelName = "linux.uml"
	// KernelGuestPath 是 UML 内核在容器 rootfs 内的落点：容器的 /boot/linux.uml。
	// 启动 UML 时宿主直接执行这份文件，容器里也能看到自己的内核。
	KernelGuestPath = "/boot/" + KernelName
	// GuestInitPath 是写入 rootfs、由 UML 内核作为 PID 1 执行的 abox 副本。
	GuestInitPath = "/etc/abox/uml-init"
	// GuestMuxDev 是 abox 客户机代理独占的 UML 控制台设备节点。
	// con0 留给内核与发行版 PID 1 的控制台，con9=fd:3,fd:3 对应 /dev/tty9（5,9）：
	// con1 的 minor 与 /dev/console 重合，tty1~tty4 可能被发行版 inittab 的 getty 占用，
	// 选 tty9 避免和任何原生 init 的控制台争抢，宿主与客户机的复用帧也不受内核日志干扰。
	GuestMuxDev = "/dev/tty9"
	// GuestAgentArg 标记客户机里以普通守护进程身份运行的 abox 代理。
	GuestAgentArg = "__uml-agent"
	// GuestReadyMarker 是客户机 init 上电后发出的同步标记，用来甩掉内核 boot 日志。
	GuestReadyMarker = "__ABOX_UML_GUEST_READY__"

	// MemEnv 覆盖客户机内存大小（如 512M / 1G）。
	MemEnv = "ABOX_UML_MEM"
	// DefaultMem 是未指定时的客户机内存。
	DefaultMem = "512M"
	// SwapEnv 覆盖客户机是否共享 Android 的 swap（0/false/off 关闭，其余为开启）。
	SwapEnv = "ABOX_UML_SWAP"
)

// KernelPath 找到可用的 ARM64 UML 内核并校验 ELF 架构。
func KernelPath() (string, error) {
	return KernelPathForRootfs("")
}

// KernelPathForRootfs 优先使用指定容器 rootfs 的 /boot/linux.uml，
// 找不到时再退回默认落点与环境变量覆盖（兼容旧容器与命令行调试）。
func KernelPathForRootfs(rootfs string) (string, error) {
	var candidates []string
	if p := os.Getenv(KernelEnv); p != "" {
		candidates = append(candidates, p)
	}
	if rootfs != "" {
		candidates = append(candidates, filepath.Join(rootfs, strings.TrimPrefix(KernelGuestPath, "/")))
	}
	candidates = append(candidates, KernelAndroid)
	candidates = append(candidates, KernelLegacyAndroid)
	candidates = append(candidates, filepath.Join(inst.Home(), "uml", KernelName))
	if self, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(self), KernelName))
	}
	for _, p := range candidates {
		st, err := os.Stat(p)
		if err != nil || st.IsDir() || st.Mode()&0o111 == 0 {
			continue
		}
		if err := checkKernelELF(p); err != nil {
			return "", err
		}
		return p, nil
	}
	return "", i18n.Errorf("找不到 UML 内核 %s：请从云仓库下载 UML 内核到 %s，或设置 %s 指向 linux.uml", "UML kernel %s not found: download the UML kernel from the cloud repository into %s, or set %s to point to linux.uml",
		KernelGuestPath, KernelAndroid, KernelEnv)
}

// ValidateKernel 校验用户通过 --uml-kernel 指定的内核文件：必须是存在的可执行文件，
// 且 ELF 架构与当前设备一致。返回绝对路径——守护进程可能在不同工作目录下运行，
// 相对路径必须在 CLI 阶段就定死。
func ValidateKernel(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", errors.New(i18n.T("--uml-kernel 不能为空", "--uml-kernel cannot be empty"))
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", i18n.Errorf("--uml-kernel 路径 %q 无效: %w", "--uml-kernel path %q is invalid: %w", path, err)
	}
	st, err := os.Stat(abs)
	if err != nil {
		return "", i18n.Errorf("--uml-kernel 指定的内核 %s 不可用: %w", "kernel %s specified by --uml-kernel is unavailable: %w", abs, err)
	}
	if st.IsDir() {
		return "", i18n.Errorf("--uml-kernel 指定的内核 %s 是目录，不是可执行文件", "kernel %s specified by --uml-kernel is a directory, not an executable", abs)
	}
	if st.Mode()&0o111 == 0 {
		return "", i18n.Errorf("--uml-kernel 指定的内核 %s 没有可执行权限（chmod +x %s）", "kernel %s specified by --uml-kernel is not executable (chmod +x %s)", abs, abs)
	}
	if err := checkKernelELF(abs); err != nil {
		return "", fmt.Errorf("--uml-kernel: %w", err)
	}
	return abs, nil
}

// KernelPathForMeta 按实例元数据确定本次 UML 启动要执行的内核。
// 显式指定了 --uml-kernel 时只用那一份（不查找、也不覆写容器 /boot/linux.uml）；
// 否则维持原顺序：ABOX_UML_KERNEL > 容器 /boot/linux.uml > 全局落点，
// 容器缺内核时自动补齐。
func KernelPathForMeta(m *inst.Meta) (string, error) {
	if m != nil && m.UmlKernel != "" {
		return ValidateKernel(m.UmlKernel)
	}
	rootfs := ""
	if m != nil {
		rootfs = m.Rootfs()
	}
	return EnsureKernelInRootfs(rootfs)
}

// EnsureKernelInRootfs 保证容器 rootfs 的 /boot/linux.uml 与当前全局内核一致且可执行，
// 返回这份容器内核的路径。UML 启动直接执行容器 /boot 里的这份内核，所以换了全局内核之后，
// 老容器也必须同步过来。
// 内核按「临时文件 + rename」复制，不原地覆盖正在被其他 UML 实例使用的文件。
func EnsureKernelInRootfs(rootfs string) (string, error) {
	if rootfs == "" {
		return KernelPath()
	}
	target := filepath.Join(rootfs, strings.TrimPrefix(KernelGuestPath, "/"))
	src, err := KernelPath()
	if err != nil {
		return "", err
	}
	if kernelMatches(target, src) {
		return target, nil
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return "", i18n.Errorf("创建容器 /boot 失败: %w", "failed to create container /boot: %w", err)
	}
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	tmp := target + ".new"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return "", i18n.Errorf("写入容器内核 %s 失败: %w", "failed to write container kernel %s: %w", target, err)
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	// 版本标记与 App 的 installUmlKernelToRootfs 共用 target+".version"，
	// 下次启动用它避开重复拷贝 90MB。内核没打版本标记时按文件大小兜底。
	_ = os.WriteFile(target+".version", []byte(kernelVersionOf(src)), 0o644)
	if err := checkKernelELF(target); err != nil {
		return "", err
	}
	return target, nil
}

// kernelVersionOf 返回内核的版本标记；无标记时用文件大小兜底，
// 这样命令行手动替换的内核变化也能被识别。
func kernelVersionOf(path string) string {
	if b, err := os.ReadFile(path + ".version"); err == nil {
		if v := strings.TrimSpace(string(b)); v != "" {
			return v
		}
	}
	if st, err := os.Stat(path); err == nil {
		return strconv.FormatInt(st.Size(), 10)
	}
	return ""
}

// kernelMatches 判断容器内核是否已经是当前全局内核，避免每次启动都重写 90MB。
// 大小不同一定不是同一份；大小相同时再比版本标记，覆盖「重新编译后大小恰好一样」的情况。
func kernelMatches(target, src string) bool {
	ts, err := os.Stat(target)
	if err != nil || ts.IsDir() || ts.Mode()&0o111 == 0 || checkKernelELF(target) != nil {
		return false
	}
	ss, err := os.Stat(src)
	if err != nil || ss.Size() != ts.Size() {
		return false
	}
	sv, tv := kernelVersionOf(src), kernelVersionOf(target)
	if sv == "" {
		return true // 源无标记且大小一致，按已是同一份处理
	}
	return sv == tv
}

// checkKernelELF 确认内核是可执行的 ELF，且架构与当前主机一致。
func checkKernelELF(path string) error {
	f, err := elf.Open(path)
	if err != nil {
		return i18n.Errorf("UML 内核 %s 不是 ELF 文件: %w", "UML kernel %s is not an ELF file: %w", path, err)
	}
	defer f.Close()
	want := elf.EM_AARCH64
	switch runtime.GOARCH {
	case "amd64":
		want = elf.EM_X86_64
	case "arm":
		want = elf.EM_ARM
	}
	if f.Machine != want {
		return i18n.Errorf("UML 内核 %s 架构是 %s，与当前设备 %s 不匹配", "UML kernel %s has architecture %s, which does not match device %s", path, f.Machine, runtime.GOARCH)
	}
	return nil
}

// MemSize 返回传给 UML 内核的 mem= 参数。
func MemSize() string {
	if v := strings.TrimSpace(os.Getenv(MemEnv)); v != "" {
		return v
	}
	return DefaultMem
}

// SwapEnabled 决定本次 UML 启动是否共享 Android 的 swap（宿主 zRAM）。
// 优先级：实例 meta.json 的 uml_swap > ABOX_UML_SWAP > 默认开启。
func SwapEnabled(m *inst.Meta) bool {
	if m != nil && m.UmlSwap != nil {
		return *m.UmlSwap
	}
	if v := strings.TrimSpace(os.Getenv(SwapEnv)); v != "" {
		switch strings.ToLower(v) {
		case "0", "false", "no", "off":
			return false
		}
	}
	return true
}

// SwapArgFor 返回传给 UML 内核的 hostswap= 参数值。
// 开启时内核用 memfd（匿名 shmem）支撑客户机物理内存，宿主内存紧张时
// 可直接把不活跃页换出压缩到 Android 的 zRAM；关闭时退回 tempdir 临时文件。
func SwapArgFor(m *inst.Meta) string {
	if SwapEnabled(m) {
		return "on"
	}
	return "off"
}

// Spawn 以脱离终端的方式启动 UML 守护进程，父进程立即返回。
func Spawn(m *inst.Meta) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	logf, err := os.OpenFile(inst.DaemonLog(m.Name), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	cmd := exec.Command(self, "__uml", "--name", m.Name)
	cmd.Stdout = logf
	cmd.Stderr = logf
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		_ = logf.Close()
		return i18n.Errorf("启动 UML 守护进程失败: %w", "failed to start UML daemon: %w", err)
	}
	m.DaemonPid = cmd.Process.Pid
	cmd.Process.Release()
	_ = logf.Close()
	return m.Save()
}

// StartAndWait 启动 UML 实例并等待就绪。
func StartAndWait(m *inst.Meta, timeout time.Duration) error {
	if err := Spawn(m); err != nil {
		return err
	}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		cur, err := inst.Load(m.Name)
		if err == nil {
			switch cur.State {
			case inst.StateRunning:
				return nil
			case inst.StateStopped:
				msg := cur.LastError
				if msg == "" {
					msg = i18n.T("未见错误记录，日志：", "no error recorded, log:") + tail(inst.DaemonLog(m.Name), 1200)
				}
				return i18n.Errorf("UML 实例启动失败：%s", "UML instance failed to start: %s", msg)
			}
		}
		time.Sleep(150 * time.Millisecond)
	}
	return i18n.Errorf("等待 UML 实例就绪超时（%s）：%s", "timed out waiting for UML instance to become ready (%s): %s", timeout, tail(inst.DaemonLog(m.Name), 1200))
}

// RunDaemon 实现隐藏的 __uml 子命令。
func RunDaemon(args []string) error {
	name := flagValue(args, "--name")
	if name == "" {
		return errors.New(i18n.T("__uml 需要 --name", "__uml requires --name"))
	}
	m, err := inst.Load(name)
	if err != nil {
		return err
	}
	d := &umlDaemon{m: m, channels: make(map[uint32]*muxChannel), stop: make(chan struct{})}
	return d.run()
}

type umlDaemon struct {
	m           *inst.Meta
	kernel      string
	lock        *os.File
	kernelCmd   *exec.Cmd
	guest       *os.File // con2 的宿主端（abox 客户机代理独占的复用通道）
	console     *os.File // con0 的宿主端（内核与发行版 PID 1 的控制台）
	guestReader *bufio.Reader
	ctlLn       net.Listener
	sesLn       net.Listener
	logf        *os.File
	muxMu       sync.Mutex // con0 写锁，所有通道的帧串行写出
	chMu        sync.Mutex
	channels    map[uint32]*muxChannel
	nextCh      uint32
	stop        chan struct{}
	stopOnce    sync.Once
	installed   bool // 是否由本次启动写入了 rootfs 内的 __uml-init
	netDev      *os.File
	nat         *natBridge
}

type muxChannel struct {
	mc *muxConn
}

func (d *umlDaemon) run() error {
	i18n.Fprintf(os.Stderr, "abox uml(%s) 启动，pid=%d\n", "abox uml(%s) starting, pid=%d\n", d.m.Name, os.Getpid())
	lock, err := inst.AcquireLock(d.m.Name)
	if err != nil {
		return i18n.Errorf("别名 %s 已被另一个守护进程占用: %w", "alias %s is already held by another daemon: %w", d.m.Name, err)
	}
	d.lock = lock
	defer lock.Close()
	if err := d.setup(); err != nil {
		d.cleanup()
		d.markStopped(err)
		return err
	}
	go d.watchKernel()
	<-d.stop
	d.cleanup()
	d.markStopped(nil)
	return nil
}

func (d *umlDaemon) setup() error {
	m := d.m
	kernel, err := KernelPathForMeta(m)
	if err != nil {
		return err
	}
	d.kernel = kernel
	if !imgDirPopulated(m.Rootfs()) {
		return i18n.Errorf("rootfs 目录 %s 不存在或没有可用系统", "rootfs directory %s does not exist or has no usable system", m.Rootfs())
	}
	// 把 abox 自身复制进 rootfs 作为客户机 PID 1；它是纯 Go 静态二进制，
	// 在 bionic 宿主与 UML 客户机里都能直接执行。
	if err := d.installGuestInit(); err != nil {
		return err
	}
	// con0 是内核与发行版 PID 1 的控制台；con9 是 abox 客户机代理独占的复用通道。
	// 两者分开后，native-init 下 systemd / openrc / runit 的控制台输出不会串进复用帧。
	conFds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return i18n.Errorf("创建客户机控制台通道失败: %w", "failed to create guest console channel: %w", err)
	}
	conHost := os.NewFile(uintptr(conFds[0]), "abox-uml-console-host")
	conGuest := os.NewFile(uintptr(conFds[1]), "abox-uml-console-guest")
	d.console = conHost
	muxFds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		_ = conHost.Close()
		_ = conGuest.Close()
		return i18n.Errorf("创建客户机复用通道失败: %w", "failed to create guest mux channel: %w", err)
	}
	muxHost := os.NewFile(uintptr(muxFds[0]), "abox-uml-mux-host")
	muxGuest := os.NewFile(uintptr(muxFds[1]), "abox-uml-mux-guest")
	d.guest = muxHost
	closeFds := func() {
		_ = conHost.Close()
		_ = conGuest.Close()
		_ = muxHost.Close()
		_ = muxGuest.Close()
	}

	// 共享网络模式下给客户机接一条 vec0 网卡：宿主用纯 Go 用户态 NAT 桥接
	// Android 网络，并按 -fd 把外部端口映射进客户机。
	// ExtraFiles[0] 固定是 muxGuest（客户机 fd 3），netGuest 顺延为 fd 4。
	var netHost, netGuest *os.File
	var extra []*os.File
	if m.Net == inst.NetShared {
		netHost, netGuest, err = createGuestNetFD()
		if err != nil {
			closeFds()
			return err
		}
		d.netDev = netHost
		d.nat = newNatBridge(netHost, m.PortForwards())
		extra = []*os.File{muxGuest, netGuest}
	} else {
		extra = []*os.File{muxGuest}
	}

	logf, err := os.OpenFile(inst.DaemonLog(m.Name), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		closeFds()
		if netHost != nil {
			_ = netHost.Close()
		}
		if netGuest != nil {
			_ = netGuest.Close()
		}
		return err
	}
	d.logf = logf
	args := []string{
		"mem=" + MemArgFor(d.m),
		"ncpus=" + CpusArgFor(d.m),
		"hostswap=" + SwapArgFor(d.m),
		// 默认开启 per-task delay accounting，使 /proc/sys/kernel/task_delayacct=1，
		// 满足 iotop 等工具对 I/O accounting 的检查（内核已编入 TASKSTATS/DELAY_ACCT/IO_ACCOUNTING）。
		"delayacct",
		"root=/dev/root",
		"rootfstype=hostfs",
		"rootflags=" + m.Rootfs(),
		"rw",
		"init=" + GuestInitPath,
		"con=null",
		"con0=fd:0,fd:1",
		"con9=fd:3,fd:3",
		// UML 没有图形栈；systemd 直接奔 multi-user.target，其余 init 忽略这项。
		"systemd.unit=multi-user.target",
		"seccomp=on",
		"quiet",
		"loglevel=0",
	}
	if netGuest != nil {
		args = append(args, "vec0:transport=fd,fd=4,mac="+GuestMACStr)
	}
	cmd := exec.Command(kernel, args...)
	cmd.Stdin = conGuest
	cmd.Stdout = conGuest
	cmd.Stderr = logf
	cmd.ExtraFiles = extra
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		closeFds()
		if netHost != nil {
			_ = netHost.Close()
		}
		if netGuest != nil {
			_ = netGuest.Close()
		}
		_ = logf.Close()
		return i18n.Errorf("启动 UML 内核失败: %w", "failed to start UML kernel: %w", err)
	}
	d.kernelCmd = cmd
	_ = conGuest.Close()
	_ = muxGuest.Close()
	if netGuest != nil {
		_ = netGuest.Close()
	}
	go d.drainConsole()
	if d.nat != nil {
		if err := d.nat.start(); err != nil {
			_ = cmd.Process.Kill()
			_, _ = cmd.Process.Wait()
			_ = d.guest.Close()
			_ = logf.Close()
			return err
		}
	}
	m.HolderPid = cmd.Process.Pid
	if err := m.Save(); err != nil {
		return err
	}
	// 等客户机 init 发出同步标记；这之前 con0 上可能有内核 boot 日志，全部丢弃。
	if err := d.syncGuest(75 * time.Second); err != nil {
		return err
	}
	// con0 转入复用帧模式：单读 goroutine 分发，所有客户端经独立通道通信。
	go d.readGuestMux()
	ctlSock, err := inst.CtlSocket(m.Name)
	if err != nil {
		return err
	}
	sesSock, err := inst.SessionSocket(m.Name)
	if err != nil {
		return err
	}
	_ = os.Remove(ctlSock)
	_ = os.Remove(sesSock)
	ctlLn, err := net.Listen("unix", ctlSock)
	if err != nil {
		return err
	}
	d.ctlLn = ctlLn
	sesLn, err := net.Listen("unix", sesSock)
	if err != nil {
		return err
	}
	d.sesLn = sesLn
	_ = os.Chmod(sesSock, 0o660)
	d.m.State = inst.StateRunning
	d.m.UpdatedAt = time.Now()
	if err := d.m.Save(); err != nil {
		return err
	}
	i18n.Fprintf(os.Stderr, "abox uml(%s) 就绪：kernel=%s rootfs=%s pid=%d\n", "abox uml(%s) ready: kernel=%s rootfs=%s pid=%d\n",
		d.m.Name, d.kernel, d.m.Mount, d.kernelCmd.Process.Pid)
	go func() {
		for {
			c, err := ctlLn.Accept()
			if err != nil {
				return
			}
			go d.handleCtl(wire.NewConn(c))
		}
	}()
	go func() {
		for {
			c, err := sesLn.Accept()
			if err != nil {
				return
			}
			go d.proxyClient(c)
		}
	}()
	return nil
}

// installGuestInit 把当前 abox 二进制写到 rootfs 的 /etc/abox/uml-init，
// 并写入实例元数据里与客户机会话/自启相关的那份配置。
func (d *umlDaemon) installGuestInit() error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	target := filepath.Join(d.m.Rootfs(), GuestInitPath)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	cfg := configFromMeta(d.m)
	if d.m.Net == inst.NetShared {
		cfg.DNS = netcfg.Upstreams(d.m.DNS)
	}
	if err := writeGuestConfig(d.m.Rootfs(), cfg); err != nil {
		return i18n.Errorf("写入 UML 客户机配置失败: %w", "failed to write UML guest config: %w", err)
	}
	src, err := os.Open(self)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()
		return err
	}
	if err := dst.Close(); err != nil {
		return err
	}
	d.installed = true
	return nil
}

// drainConsole 收走 con0 上的内核与发行版 PID 1 控制台输出，避免 socketpair 缓冲区写满
// 反过来阻塞客户机；前一段写进守护日志方便排查 systemd / openrc / runit 启动问题。
func (d *umlDaemon) drainConsole() {
	if d.console == nil || d.logf == nil {
		return
	}
	buf := make([]byte, 32<<10)
	written := 0
	const maxLog = 256 << 10
	for {
		n, err := d.console.Read(buf)
		if n > 0 && written < maxLog {
			take := n
			if written+take > maxLog {
				take = maxLog - written
			}
			_, _ = d.logf.Write(buf[:take])
			written += take
		}
		if err != nil {
			return
		}
	}
}

// syncGuest 丢弃客户机启动日志，直到读到 GuestReadyMarker。
// 复用同一个 bufio.Reader 供后续 mux 读循环使用，避免预读字节丢失。
func (d *umlDaemon) syncGuest(timeout time.Duration) error {
	_ = d.guest.SetReadDeadline(time.Now().Add(timeout))
	defer func() { _ = d.guest.SetReadDeadline(time.Time{}) }()
	d.guestReader = bufio.NewReader(d.guest)
	for {
		line, err := d.guestReader.ReadString('\n')
		if err != nil {
			return i18n.Errorf("等待 UML 客户机就绪失败（内核日志：%s）: %w", "failed to wait for UML guest readiness (kernel log: %s): %w",
				tail(inst.DaemonLog(d.m.Name), 600), err)
		}
		if strings.Contains(line, GuestReadyMarker) {
			return nil
		}
		fmt.Fprintf(os.Stderr, "abox uml(%s): %s", d.m.Name, strings.TrimRight(line, "\r\n"))
	}
}

// handleCtl 处理实例生命周期控制请求。
func (d *umlDaemon) handleCtl(c *wire.Conn) {
	defer c.Close()
	req, err := c.ReadRequest()
	if err != nil {
		_ = c.WriteEvent(wire.Event{Kind: wire.KindError, Message: err.Error()})
		return
	}
	switch req.Op {
	case wire.OpStatus:
		data, _ := json.Marshal(d.m)
		_ = c.WriteEvent(wire.Event{Kind: wire.KindData, Message: "meta", Data: data})
	case wire.OpList:
		ev, err := d.askGuest(req)
		if err != nil {
			_ = c.WriteEvent(wire.Event{Kind: wire.KindError, Message: err.Error()})
			return
		}
		_ = c.WriteEvent(ev)
	case wire.OpStop, wire.OpCleanup:
		_ = c.WriteEvent(wire.Event{Kind: wire.KindOK, Message: i18n.T("实例正在停止", "instance is stopping")})
		d.stopOnce.Do(func() { close(d.stop) })
	default:
		_ = c.WriteEvent(wire.Event{Kind: wire.KindError, Message: i18n.T("未知的守护进程操作 ", "unknown daemon operation ") + req.Op})
	}
}

// openChannel 分配一个独立的 con0 复用通道。
func (d *umlDaemon) openChannel() *muxChannel {
	d.chMu.Lock()
	d.nextCh++
	id := d.nextCh
	mc := newMuxConn(id, d.guest, &d.muxMu)
	ch := &muxChannel{mc: mc}
	d.channels[id] = ch
	d.chMu.Unlock()
	return ch
}

// closeChannel 释放本端通道（对端已关闭或连接已断开）。
func (d *umlDaemon) closeChannel(id uint32) {
	d.chMu.Lock()
	ch := d.channels[id]
	delete(d.channels, id)
	d.chMu.Unlock()
	if ch != nil {
		ch.mc.closeLocal()
	}
}

// readGuestMux 是 con0 的单一读 goroutine，按通道号把帧分发给对应客户端。
func (d *umlDaemon) readGuestMux() {
	for {
		f, err := readMuxFrame(d.guestReader)
		if err != nil {
			return
		}
		if f.Type == muxTypeClose {
			d.closeChannel(f.Channel)
			continue
		}
		d.chMu.Lock()
		ch := d.channels[f.Channel]
		d.chMu.Unlock()
		if ch == nil {
			continue
		}
		if !ch.mc.deliver(f.Payload) {
			d.closeChannel(f.Channel)
		}
	}
}

// askGuest 经一条独立复用通道向客户机 init 发一条查询。
func (d *umlDaemon) askGuest(req wire.Request) (wire.Event, error) {
	ch := d.openChannel()
	defer ch.mc.Close()
	w := wire.NewConn(ch.mc)
	if err := w.WriteJSON(wire.FrameReq, req); err != nil {
		return wire.Event{}, err
	}
	return w.ReadEvent()
}

// proxyClient 把 session.sock 的客户端接到一条独立的 con0 复用通道。
//
// 两侧的关闭要优雅衔接，避免 client.Close() 时 socket 接收队列里还留着
// 客户端刚发来的输入帧而触发 ECONNRESET（表现为 APP 端
// 「read unix .../session.sock: connection reset by peer」）：
//   - guest 先关闭通道：io.Copy(client, ch.mc) 返回，此时先对 client 做
//     CloseWrite 发 FIN，再等待 c->guest 方向把队列排空/结束，最后 Close；
//   - client 先关闭：c->guest 方向返回，关闭 ch.mc 通知 guest 释放通道，
//     等 guest->c 方向读完残留输出后再 Close client。
func (d *umlDaemon) proxyClient(client net.Conn) {
	ch := d.openChannel()
	defer client.Close()
	defer ch.mc.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = io.Copy(ch.mc, client)
		// 客户端方向已结束，通知对端释放通道。
		_ = ch.mc.Close()
	}()
	_, _ = io.Copy(client, ch.mc)
	// guest 方向结束：半关闭 client 的写端，给客户端发 EOF 而不是直接 RST。
	if uc, ok := client.(*net.UnixConn); ok {
		_ = uc.CloseWrite()
	}
	// 给 c->guest 方向一点时间排空客户端可能仍在发送的输入帧。
	select {
	case <-done:
	case <-time.After(200 * time.Millisecond):
	}
}

// watchKernel 在内核自己退出时结束守护进程。
func (d *umlDaemon) watchKernel() {
	_ = d.kernelCmd.Wait()
	i18n.Fprintf(os.Stderr, "abox uml(%s) 内核进程退出\n", "abox uml(%s) kernel process exited\n", d.m.Name)
	d.stopOnce.Do(func() { close(d.stop) })
}

func (d *umlDaemon) cleanup() {
	i18n.Fprintf(os.Stderr, "abox uml(%s) 回收资源\n", "abox uml(%s) reclaiming resources\n", d.m.Name)
	if d.kernelCmd != nil && d.kernelCmd.Process != nil {
		pid := d.kernelCmd.Process.Pid
		if inst.Alive(pid) {
			_ = unix.Kill(pid, unix.SIGTERM)
			for i := 0; i < 30 && inst.Alive(pid); i++ {
				time.Sleep(100 * time.Millisecond)
			}
			if inst.Alive(pid) {
				_ = unix.Kill(pid, unix.SIGKILL)
			}
		}
		_ = d.kernelCmd.Wait()
	}
	if d.guest != nil {
		_ = d.guest.Close()
	}
	if d.console != nil {
		_ = d.console.Close()
	}
	if d.nat != nil {
		d.nat.close()
	}
	if d.netDev != nil {
		_ = d.netDev.Close()
	}
	if d.ctlLn != nil {
		_ = d.ctlLn.Close()
	}
	if d.sesLn != nil {
		_ = d.sesLn.Close()
	}
	if d.logf != nil {
		_ = d.logf.Close()
	}
	if d.installed {
		_ = os.Remove(filepath.Join(d.m.Rootfs(), GuestInitPath))
		_ = os.Remove(filepath.Join(d.m.Rootfs(), GuestConfigPath))
	}
	for _, f := range []string{"ctl.sock", "session.sock", "resolv.conf"} {
		_ = os.Remove(filepath.Join(inst.Dir(d.m.Name), f))
	}
}

func (d *umlDaemon) markStopped(fail error) {
	m := d.m
	m.State = inst.StateStopped
	m.DaemonPid = 0
	m.HolderPid = 0
	m.LastError = ""
	if fail != nil {
		m.LastError = fail.Error()
	}
	_ = m.Save()
}

// IsUMLKernel 判断 pid 是否是某个 rootfs 的 UML 内核进程（清理时按归属核对）。
func IsUMLKernel(pid int, rootfs string) bool {
	if pid <= 0 || rootfs == "" {
		return false
	}
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
	if err != nil {
		return false
	}
	fields := strings.Split(strings.TrimRight(string(b), "\x00"), "\x00")
	sawRootfs, sawUML := false, false
	for _, f := range fields {
		if f == "rootfstype=hostfs" {
			sawUML = true
		}
		if f == "rootflags="+rootfs {
			sawRootfs = true
		}
	}
	return sawRootfs && sawUML
}

func imgDirPopulated(root string) bool {
	for _, p := range []string{"bin/sh", "etc/os-release", "usr/bin"} {
		if _, err := os.Stat(filepath.Join(root, p)); err == nil {
			return true
		}
	}
	return false
}

func tail(path string, max int) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	s := string(b)
	if len(s) > max {
		s = s[len(s)-max:]
	}
	return s
}

func flagValue(args []string, name string) string {
	for i, a := range args {
		if a == name && i+1 < len(args) {
			return args[i+1]
		}
		if n, v, ok := strings.Cut(a, "="); ok && n == name {
			return v
		}
	}
	return ""
}
