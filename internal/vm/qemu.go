package vm

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"abox/internal/inst"
)

// Runtime 是设备上的 QEMU 运行时：App 把交叉编译出来的产物装到一个固定目录，
// 这里是唯一的探测入口，命令行与界面看到的「有没有 QEMU」都出自它。
type Runtime struct {
	Root    string
	DataDir string
	// Bins 是架构 → 二进制路径，只包含实际存在的那些。
	Bins map[string]string
}

// runtimeRoots 是运行时目录的候选，顺序即优先级。
//
// 第一位是环境变量（排查与 PC 上的 e2e 用），然后是 App 的固定落点
// /data/local/abox/qemu（与 abox 二进制同在 /data 上，重启不丢），最后是状态目录。
func runtimeRoots() []string {
	roots := make([]string, 0, 3)
	if h := strings.TrimSpace(os.Getenv("ABOX_QEMU_HOME")); h != "" {
		roots = append(roots, h)
	}
	return append(roots, "/data/local/abox/qemu", filepath.Join(inst.Home(), "qemu"))
}

// FindRuntime 找出可用的 QEMU 运行时；一个目标二进制都没有时返回错误。
func FindRuntime() (*Runtime, error) {
	var lastErr error
	for _, root := range runtimeRoots() {
		rt := &Runtime{
			Root:    root,
			DataDir: filepath.Join(root, "share", "qemu"),
			Bins:    map[string]string{},
		}
		for _, arch := range []string{ArchX86_64, ArchAArch64} {
			p := filepath.Join(root, "bin", "qemu-system-"+arch)
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				rt.Bins[arch] = p
			}
		}
		if len(rt.Bins) > 0 {
			return rt, nil
		}
		lastErr = fmt.Errorf("%s/bin 下没有 qemu-system-x86_64 或 qemu-system-aarch64", root)
	}
	if lastErr == nil {
		lastErr = errors.New("没有候选目录")
	}
	return nil, fmt.Errorf("设备上没有 QEMU 运行时（找过 %s）：%w\n"+
		"先在 App 的「虚拟机」页安装，或用 make qemu 交叉编译后推到 /data/local/abox/qemu",
		strings.Join(runtimeRoots(), "、"), lastErr)
}

// Bin 返回指定架构的二进制；没有就返回空串。
func (r *Runtime) Bin(arch string) string {
	if r == nil {
		return ""
	}
	return r.Bins[arch]
}

// Arches 返回运行时支持的客户机架构。
func (r *Runtime) Arches() []string {
	out := make([]string, 0, len(r.Bins))
	for _, a := range []string{ArchX86_64, ArchAArch64} {
		if _, ok := r.Bins[a]; ok {
			out = append(out, a)
		}
	}
	return out
}

// HasVirtfs 报告运行时是否带 virtio-9p（目录共享依赖它）。
func (r *Runtime) HasVirtfs() bool {
	if r == nil {
		return false
	}
	b, err := os.ReadFile(filepath.Join(r.Root, "share", "abox", "capabilities"))
	return err == nil && strings.Contains(string(b), "virtfs=1")
}

// Version 跑一次 `qemu-system-<arch> --version` 取首行。
func (r *Runtime) Version() string {
	bin := r.Bin(ArchX86_64)
	if bin == "" {
		bin = r.Bin(ArchAArch64)
	}
	if bin == "" {
		return ""
	}
	out, err := exec.Command(bin, "--version").Output()
	if err != nil {
		return ""
	}
	line, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	return strings.TrimSpace(line)
}

// KVM 报告宿主机能不能用硬件加速。
//
// 能不能用取决于三件事同时成立：内核编了 KVM、/dev/kvm 节点在、当前进程打得开它。
// Android 的 GKI 内核多数没有 KVM，所以这里大概率是 false——那就老老实实走 TCG。
func KVM() bool {
	f, err := os.OpenFile("/dev/kvm", os.O_RDWR, 0)
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}

// HostArch 把 Go 的 GOARCH 归一到 QEMU 的目标名。
func HostArch() string {
	switch runtime.GOARCH {
	case "arm64":
		return ArchAArch64
	case "amd64":
		return ArchX86_64
	default:
		return runtime.GOARCH
	}
}

// AccelFor 决定加速方式：只有客户机架构与宿主一致且 KVM 可用时才能硬件加速，
// 跨架构（arm64 手机跑 x86_64 客户机）永远只能 TCG 全模拟。
func AccelFor(arch string, kvm bool) string {
	if kvm && arch == HostArch() {
		return AccelKVM
	}
	return AccelTCG
}

// DetectArch 从镜像文件名认客户机架构；认不出来就返回 fallback。
//
// 镜像内容本身没有可靠的架构标记（raw 镜像要挂载才知道，qcow2 更读不到），
// 所以官方镜像的命名约定（aarch64/arm64、x86_64/amd64）是唯一能用的线索，
// 认不出来时由调用方决定兜底，命令行还可以用 --arch 明确指定。
func DetectArch(image, fallback string) string {
	b := strings.ToLower(filepath.Base(image))
	switch {
	case strings.Contains(b, "aarch64"), strings.Contains(b, "arm64"):
		return ArchAArch64
	case strings.Contains(b, "x86_64"), strings.Contains(b, "amd64"), strings.Contains(b, "x64"):
		return ArchX86_64
	default:
		return fallback
	}
}

// DetectFormat 读镜像头判断格式：qcow2 的魔数是 "QFI\xfb"，其余按 raw 处理。
//
// 显式给 QEMU 传 format 是必须的：让它自己探测会按「不可信镜像」处理，
// 轻则多一次全盘扫描，重则拒绝启动。
func DetectFormat(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	var magic [4]byte
	if _, err := io.ReadFull(f, magic[:]); err != nil {
		return "", fmt.Errorf("读镜像头失败: %w", err)
	}
	if string(magic[:]) == "QFI\xfb" {
		return "qcow2", nil
	}
	return "raw", nil
}

// cpuModel 是各架构在两种加速方式下的 CPU 型号。
//
// TCG 下 x86_64 用 qemu64（TCG 支持的最大公约数，稳）、aarch64 用 cortex-a57；
// KVM 下直接 -cpu host，客户机看到的就是真机。
func cpuModel(arch, accel string) string {
	if accel == AccelKVM {
		return "host"
	}
	if arch == ArchAArch64 {
		return "cortex-a57"
	}
	return "qemu64"
}

// ShareMountTag 是 virtio-9p 共享在客户机里的挂载标签。
const ShareMountTag = "hostshare"

// NormalizeMachine 校验并归一化芯片组；空/auto 按架构给默认。
func NormalizeMachine(arch, machine string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(machine)) {
	case "", "auto":
		if arch == ArchAArch64 {
			return "virt", nil
		}
		return "q35", nil
	case "q35", "pc":
		if arch != ArchX86_64 {
			return "", fmt.Errorf("芯片组 %s 只适用于 x86_64 客户机", machine)
		}
		return strings.ToLower(strings.TrimSpace(machine)), nil
	case "virt":
		if arch != ArchAArch64 {
			return "", fmt.Errorf("芯片组 virt 只适用于 aarch64 客户机")
		}
		return "virt", nil
	default:
		return "", fmt.Errorf("不支持的芯片组 %q（可选 auto/q35/pc/virt）", machine)
	}
}

// NormalizeNIC 校验并归一化网卡型号；空/auto 用 virtio。
func NormalizeNIC(nic string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(nic)) {
	case "", "auto", "virtio", "virtio-net":
		return "virtio", nil
	case "e1000", "e1000e", "rtl8139", "none":
		return strings.ToLower(strings.TrimSpace(nic)), nil
	default:
		return "", fmt.Errorf("不支持的网卡 %q（可选 auto/virtio/e1000/e1000e/rtl8139/none）", nic)
	}
}

// NormalizeSound 校验并归一化声卡；空/auto 表示不挂声卡。
func NormalizeSound(sound string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(sound)) {
	case "", "auto", "none":
		return "none", nil
	case "hda", "ac97", "virtio":
		return strings.ToLower(strings.TrimSpace(sound)), nil
	default:
		return "", fmt.Errorf("不支持的声卡 %q（可选 none/hda/ac97/virtio）", sound)
	}
}

// NormalizeShare 校验 9p 共享目录：必须是存在的目录，且路径里不能有逗号
// （QEMU 的 -virtfs 选项用逗号分隔参数）。
func NormalizeShare(dir string) (string, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return "", nil
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if strings.Contains(abs, ",") {
		return "", fmt.Errorf("共享目录路径不能包含逗号：%s", abs)
	}
	st, err := os.Stat(abs)
	if err != nil || !st.IsDir() {
		return "", fmt.Errorf("共享目录 %s 不可用: %v", abs, err)
	}
	return abs, nil
}

// machineOf 取实际机型：Meta 里没写（旧登记）就按架构给默认。
func machineOf(m *Meta) string {
	switch m.Machine {
	case "q35", "pc", "virt":
		return m.Machine
	}
	if m.Arch == ArchAArch64 {
		return "virt"
	}
	return "q35"
}

// BuildArgs 拼出 QEMU 的完整命令行。
//
// 纯函数：不给它进程也不给文件，测试里可以直接断言每一条参数。
// 默认无 GUI：显示后端、默认显示器、默认 monitor 全部关掉，唯一的交互面是
// 串口 socket（abox vm console 接它）；开了 VNC 才挂显示和输入设备。
func BuildArgs(m *Meta, consoleSock, resizeSock, qmpSock string) []string {
	// aarch64 的 TCG 支持多线程翻译（x86_64 的 TCG 不支持），能明显快一截。
	accel := m.Accel
	if accel == AccelTCG && m.Arch == ArchAArch64 {
		accel = "tcg,thread=multi"
	}
	args := []string{
		"-name", m.Name,
		"-machine", machineOf(m),
		"-accel", accel,
		"-cpu", cpuModel(m.Arch, m.Accel),
		"-smp", strconv.Itoa(m.CPUs),
		"-m", strconv.Itoa(m.MemMB),
	}
	usbReady := false
	addUSB := func() {
		if !usbReady {
			args = append(args, "-device", "qemu-xhci")
			usbReady = true
		}
	}

	if m.VNC {
		// VNC 是显示后端，不能再加 -display none；显卡按架构选：
		// x86_64 用标准 VGA（文本模式就能看到 SeaBIOS/登录提示）。
		// aarch64 用 virtio-gpu：ramfb 只在固件阶段（GRUB）有活动帧缓冲，
		// 内核没有 ramfb 驱动，GRUB 之后 framebuffer 就死了，VNC 卡死在启动画面。
		// virtio-gpu 内核有驱动（DRM_VIRTIO_GPU），initramfs 也带 virtio-gpu.ko，
		// 内核起来后 VNC 就能显示启动日志与登录提示。
		if m.Arch == ArchAArch64 {
			args = append(args, "-device", "virtio-gpu-pci")
		} else {
			args = append(args, "-vga", "std")
		}
		// ARM virt 没有默认键盘；显式挂 USB 键盘，并让 VNC 指针使用绝对坐标设备。
		addUSB()
		args = append(args, "-device", "usb-kbd")
		// VNC 直接绑 0.0.0.0：开了 VNC 就整个局域网可访问（没有密码，仅限可信网络），
		// 不再依赖 --lan。App 的虚拟机卡片会直接显示 IP:端口 供外部 VNC 客户端连接。
		args = append(args, "-vnc", fmt.Sprintf("0.0.0.0:%d", m.VNCDisplay))
	} else {
		// 无 GUI：连显卡一起关掉，就不依赖 vgabios-*.bin。
		args = append(args, "-display", "none", "-vga", "none")
	}
	// 有安装盘时磁盘排第二，让固件先从光盘引导；装好系统后清掉 ISO 才从磁盘引导。
	diskBootIndex := 0
	if m.ISO != "" {
		diskBootIndex = 1
	}
	// bootindex 是设备选项而不是 drive 选项：磁盘用显式 virtio-blk-pci 挂上。
	// 控制台分两条通道：
	//   1. 8250/PL011 串口（x86 的 ttyS0、aarch64 的 ttyAMA0）接 consoleSock：
	//      这是所有云镜像（Alpine/Debian 等）grub 与内核默认的 console，登录靠它；
	//      上一轮把这条换成 virtio-console 后 ttyAMA0 镜像的 grub 直接报
	//      "terminal 'serial' isn't found"、内核输出无处可去，VNC 卡在启动画面。
	//   2. virtio-console（hvc0）接 resizeSock：只有尺寸通道（VIRTIO_CONSOLE_F_SIZE），
	//      供 App 终端 resize 用；镜像显式配 console=hvc0 时才看得到它的输出。
	args = append(args,
		"-monitor", "none",
		"-chardev", "socket,id=con0,path="+consoleSock+",server=on,wait=off",
		"-serial", "chardev:con0",
		"-chardev", "socket,id=con1,path="+resizeSock+",server=on,wait=off",
		"-device", "virtio-serial-pci,id=vser0",
		"-device", "virtconsole,chardev=con1,name=org.qemu.console.0",
		"-qmp", "unix:"+qmpSock+",server=on,wait=off",
		"-drive", "file="+m.Image+",if=none,id=disk0,format="+m.Format+",cache=writeback",
		"-device", "virtio-blk-pci,drive=disk0,bootindex="+strconv.Itoa(diskBootIndex),
		"-device", "virtio-rng-pci",
	)
	// 需要 USB 的设备（VNC 键鼠、aarch64 光驱、usb-tablet）共用一个 xHCI 控制器。
	// 标准 Linux 安装 ISO 当光驱挂上：x86 用 SeaBIOS 能直接引导的 IDE 光驱，
	// aarch64 的 virt 机型没有 IDE，用 USB 存储模拟光驱（edk2 带 USB 驱动）。
	if m.ISO != "" {
		if m.Arch == ArchAArch64 {
			addUSB()
			args = append(args,
				"-drive", "file="+m.ISO+",if=none,id=cd0,media=cdrom,readonly=on",
				"-device", "usb-storage,drive=cd0,bootindex=0",
			)
		} else {
			args = append(args, "-cdrom", m.ISO)
		}
		args = append(args, "-boot", "order=d")
	}
	// usb-tablet 给客户机一个绝对坐标指针，VNC 鼠标定位才不会漂。
	if m.Tablet || m.VNC {
		addUSB()
		args = append(args, "-device", "usb-tablet")
	}
	// 用户态网络（SLIRP）：客户机有自己独立的网络栈（10.0.2.0/24），
	// 宿主与局域网只能经 hostfwd 映射的端口访问虚拟机内部的服务。
	nic := m.NIC
	if nic == "" {
		nic = "virtio"
	}
	if nic == "none" {
		// 明确不要网卡：否则 QEMU 会给默认 e1000e，而运行时没带它的 option ROM。
		args = append(args, "-nic", "none")
	} else {
		model := "virtio-net-pci"
		switch nic {
		case "e1000", "e1000e", "rtl8139":
			model = nic
		}
		netdev := "user,id=net0"
		for _, p := range m.Ports {
			bind := "127.0.0.1"
			if m.LAN {
				bind = "0.0.0.0"
			}
			netdev += fmt.Sprintf(",hostfwd=%s:%s:%d-:%d", p.Proto, bind, p.Host, p.Guest)
		}
		args = append(args, "-netdev", netdev, "-device", model+",netdev=net0,romfile=")
	}

	// 声卡：宿主端用 none 后端（Android 上没有 ALSA/PulseAudio），
	// 客户机里能看到并驱动这块卡，只是没有声音输出。
	switch m.Sound {
	case "hda":
		args = append(args,
			"-audiodev", "none,id=audio0",
			"-device", "intel-hda",
			"-device", "hda-duplex,audiodev=audio0",
		)
	case "ac97":
		args = append(args,
			"-audiodev", "none,id=audio0",
			"-device", "AC97,audiodev=audio0",
		)
	case "virtio":
		args = append(args,
			"-audiodev", "none,id=audio0",
			"-device", "virtio-sound-pci,audiodev=audio0",
		)
	}

	// Android 目录共享：virtio-9p，客户机里 mount -t 9p hostshare /mnt。
	if m.Share != "" {
		args = append(args, "-virtfs",
			"local,path="+m.Share+",mount_tag="+ShareMountTag+",security_model=none,multidevs=remap")
	}
	// cloud-init 种子盘作为第二块只读盘；官方云镜像第一次开机从它取 root 密码。
	if m.Seed != "" {
		args = append(args, "-drive", "file="+m.Seed+",if=virtio,format=raw,readonly=on")
	}

	if m.BIOS != "" && m.Kernel == "" {
		args = append(args, "-bios", m.BIOS)
	}
	if m.Kernel != "" {
		args = append(args, "-kernel", m.Kernel)
	}
	if m.Initrd != "" {
		args = append(args, "-initrd", m.Initrd)
	}
	if m.Append != "" {
		args = append(args, "-append", m.Append)
	}
	if m.DataDir != "" {
		args = append(args, "-L", m.DataDir)
	}
	return args
}

// Start 拉起 QEMU 并等它把 QMP 控制通道准备好。
//
// 进程用 setsid 脱离当前会话：abox 命令退出、su 会话结束都不会带走虚拟机，
// App 侧也不用为了保住虚拟机而常驻一个 root shell。
func Start(m *Meta, rt *Runtime, wait time.Duration) error {
	bin := rt.Bin(m.Arch)
	if bin == "" {
		return fmt.Errorf("这台设备上的 QEMU 运行时没有 %s 目标（现有：%s）",
			m.Arch, strings.Join(rt.Arches(), "、"))
	}
	console, err := ConsoleSock(m.Name)
	if err != nil {
		return err
	}
	resize, err := ResizeSock(m.Name)
	if err != nil {
		return err
	}
	qmp, err := QMPSock(m.Name)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(Dir(m.Name), 0o755); err != nil {
		return err
	}
	// 上一次留下的 socket 会让 QEMU 拒绝启动（地址已占用），先清掉。
	for _, p := range []string{console, resize, qmp} {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}

	m.QemuBin = bin
	m.DataDir = rt.DataDir
	logFile, err := os.OpenFile(LogPath(m.Name), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer logFile.Close()

	cmd := exec.Command(bin, BuildArgs(m, console, resize, qmp)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Stdin = nil
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("启动 %s 失败: %w", bin, err)
	}
	m.Pid = cmd.Process.Pid
	m.State = StateRunning
	m.LastError = ""
	if err := m.Save(); err != nil {
		_ = cmd.Process.Kill()
		return err
	}
	// 脱离：之后不再 wait，也不让 Go 在进程退出时回收它。
	_ = cmd.Process.Release()

	if err := waitReady(m, qmp, wait); err != nil {
		m.State = StateStopped
		m.LastError = err.Error()
		_ = m.Save()
		return err
	}
	return nil
}

// waitReady 轮询到 QMP 握手成功为止；进程中途没了就把日志尾巴带出来。
func waitReady(m *Meta, qmp string, wait time.Duration) error {
	deadline := time.Now().Add(wait)
	var last error
	for time.Now().Before(deadline) {
		// fork 之后、exec 完成之前 /proc/<pid>/cmdline 是空的：这时候不能判「已退出」，
		// 否则偶发（尤其是脚本形式的 QEMU）会把刚拉起来的进程当成退出。
		if !processAlive(m.Pid) {
			return fmt.Errorf("QEMU 进程已退出：%s\n%s", LogPath(m.Name), logTail(m.Name, 20))
		}
		if CmdlineHas(m.Pid, Dir(m.Name)) {
			c, err := DialQMP(qmp, 2*time.Second)
			if err == nil {
				_ = c.Close()
				return nil
			}
			last = err
		}
		time.Sleep(200 * time.Millisecond)
	}
	return fmt.Errorf("等 QEMU 就绪超时（%s）：%v\n日志：%s", wait, last, LogPath(m.Name))
}

// logTail 取日志末尾若干行，起不来时错误信息里要看得见真正的原因。
func logTail(name string, lines int) string {
	b, err := os.ReadFile(LogPath(name))
	if err != nil {
		return ""
	}
	all := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(all) > lines {
		all = all[len(all)-lines:]
	}
	return strings.Join(all, "\n")
}

// Stop 关掉虚拟机：先走 QMP quit（让 QEMU 自己收尾），不行再按进程归属发信号。
//
// 每次发信号前都重新确认 pid 上的进程还带着本虚拟机的状态目录——
// 断电之后 meta.json 里的 pid 很可能已经是别人的进程。
func Stop(m *Meta, force bool, wait time.Duration) error {
	if !m.Running() {
		return nil
	}
	pid := m.Pid
	marker := Dir(m.Name)
	if !force {
		if qmp, err := QMPSock(m.Name); err == nil {
			if c, derr := DialQMP(qmp, 2*time.Second); derr == nil {
				_, _ = c.Execute("quit", nil)
				_ = c.Close()
			}
		}
		if waitGone(pid, marker, wait) {
			return nil
		}
	}
	if CmdlineHas(pid, marker) {
		_ = syscall.Kill(pid, syscall.SIGTERM)
		if waitGone(pid, marker, 5*time.Second) {
			return nil
		}
	}
	if CmdlineHas(pid, marker) {
		_ = syscall.Kill(pid, syscall.SIGKILL)
		if waitGone(pid, marker, 5*time.Second) {
			return nil
		}
		return fmt.Errorf("虚拟机 %s 的进程（pid=%d）杀不掉", m.Name, pid)
	}
	return nil
}

// processAlive 只看 pid 是否存在（EPERM 也算存在）；归属判断仍要靠 CmdlineHas。
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func waitGone(pid int, marker string, wait time.Duration) bool {
	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) {
		if !CmdlineHas(pid, marker) {
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return !CmdlineHas(pid, marker)
}
