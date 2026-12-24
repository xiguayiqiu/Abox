package cli

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"abox/internal/daemon"
	"abox/internal/img"
	"abox/internal/inst"
	"abox/internal/netfw"
	"abox/internal/passwd"

	"github.com/spf13/cobra"
	"golang.org/x/sys/unix"
)

// newStartCmd 启动一个发行版实例。
func newStartCmd() *cobra.Command {
	var (
		name      string
		rootfsDir string
		netVal    netValue
		shares    []string
		shell     string
		user      string
		dns       []string
		fds       []string
		initCmds  []string
		noInit    bool
		openNet   bool
		openDev   bool
		waitFor   time.Duration
	)
	cmd := &cobra.Command{
		Use:   "start <rootfs 目录> -n <别名>",
		Short: "启动一个发行版实例",
		Long: `用一个 rootfs 目录准备好容器文件系统并常驻，之后随时可以用 exec / enter / shell 进去。

来源只有一个：解包好的 rootfs 目录（-r 或直接位置参数），直接 chroot 那个目录。
还没有目录就先解压一个：abox rootfs <压缩包> <目录>（纯 Go 解包，不需要 root）。

需要 root：unshare 命名空间、准备容器挂载都要特权。
Android 上先 su，PC 上用 sudo。

-x/--exec 让实例就绪后自动在容器里跑命令，可重复；写了它就只用这些命令。
一条都没写时 holder 会扫容器里的 /etc/abox.init.d，按文件名顺序执行其中的可执行文件
（跟着 rootfs 走，打包迁移就带着自己的自启）。两者都不管「挂了再拉起来」——那是
runit / s6 的活，在自启脚本里写 exec runsvdir -P /etc/sv 就全有了。
--no-init 全部跳过，用于把放了坏脚本的容器先起来再说。

-fd 声明这个实例对外暴露哪些端口。共享网络栈（--net）时容器与 Android 是同一个
network namespace，容器里的服务 bind 0.0.0.0:<端口> 就已经能被局域网直连。
启动时 abox 会给实例下发 iptables 规则：只放行 -fd 声明的端口，未声明的端口
拒绝局域网访问（本机访问与已建立的连接不受影响）；实例停止时规则一并回收。
没有 -fd 时局域网访问全部拒绝，容器内服务要对外开放就加 -fd。

--open-net 全局开放网络：跳过上面的拦截，局域网可访问容器里 bind 0.0.0.0 的
全部端口（等同于旧的「声明只是展示」行为）。只对共享网络（--net）有意义，
省略 --net 时不起作用。默认关闭——未声明端口的容器不被局域网访问。

--open-dev 硬件连接：把 Android 系统的 /dev 绑定到容器的 /dev，容器里能直接
看到并使用 Android 的全部设备节点（loop/dm、/dev/bus/usb、蓝牙、Wi-Fi 等）。
默认关闭：容器只挂一份最小 /dev（null / zero / urandom / tty / console / ptmx 等
标准字符设备），不绑定 Android 的 /dev，容器内碰不到块设备与 Android 硬件。`,
		Args: cobra.RangeArgs(0, 2),
		Example: `  abox rootfs alpine.tar.gz /data/adb/abox/alpine-rootfs   # 先解一个 rootfs 目录
  abox start -r /data/adb/abox/alpine-rootfs -n alpine
  abox start /data/adb/abox/alpine-rootfs -n alpine -net    # 位置参数是目录也一样
  abox start -r /data/adb/abox/alpine-rootfs -n alpine -s /sdcard -s /data/x:/mnt/x
  abox start -r /data/adb/abox/alpine-rootfs -n alpine bash # 指定交互 shell
  abox start -r /data/adb/abox/alpine-rootfs -n alpine -u nobody  # 会话默认用 nobody 跑
  abox start -r /data/adb/abox/alpine-rootfs -n alpine --net -fd 8080,3000  # 声明对外暴露的端口
  abox start -r /data/adb/abox/alpine-rootfs -n alpine --net --open-net      # 全局开放：局域网可访问全部端口
  abox start -r /data/adb/abox/alpine-rootfs -n alpine --open-dev            # 硬件连接：共享 Android 的 /dev
  abox start -r /data/adb/abox/alpine-rootfs -n alpine -x 'runsvdir -P /etc/sv'  # 就绪后自动起程序`,
		RunE: func(cmd *cobra.Command, args []string) error {
			mode := netDefaultWhenAbsent
			if cmd.Flags().Changed("net") {
				mode = netVal.mode
			}
			if name == "" {
				return errors.New("必须用 -n 指定运行别名，例如 abox start -r <rootfs 目录> -n alpine")
			}
			if err := inst.ValidateName(name); err != nil {
				return err
			}
			source, consumed, err := sourceSpec(rootfsDir, args, name)
			if err != nil {
				return err
			}
			shellArg := shell
			if shellArg == "" && len(args) > consumed {
				shellArg = args[consumed]
			}
			normalized, err := normalizeDNS(dns)
			if err != nil {
				return err
			}
			if err := checkUser(source, user); err != nil {
				return err
			}
			ports, err := inst.ParsePorts(fds)
			if err != nil {
				return err
			}
			init, err := inst.CleanInit(initCmds)
			if err != nil {
				return err
			}
			return startInstance(name, source, mode, shares, shellArg, user, normalized, ports, init, noInit, openNet, openDev, waitFor)
		},
	}
	cmd.Flags().StringVarP(&name, "name", "n", "", "运行别名（唯一标识，之后所有命令靠它找到实例）")
	cmd.Flags().StringVarP(&rootfsDir, "rootfs", "r", "", "rootfs 目录路径，直接用它启动（也可作为位置参数）")
	cmd.Flags().StringVar(&shell, "shell", "", "容器内交互 shell，如 bash / zsh / /bin/bash")
	cmd.Flags().StringVarP(&user, "user", "u", "", "容器内默认用户，如 nobody；留空就是 root")
	cmd.Flags().Var(&netVal, "net",
		"网络模式：省略=只有 lo（出不去）；裸写=共享 Android 网络栈")
	cmd.Flags().Lookup("net").NoOptDefVal = "true"
	cmd.Flags().StringArrayVarP(&shares, "share", "s", nil,
		"共享 Android 目录，可重复；支持 宿主路径 或 宿主路径:容器路径")
	cmd.Flags().StringArrayVar(&fds, "fd", nil,
		"声明对外开放的端口（局域网只放行这些，未声明的一律拒绝），逗号分隔或重复传")
	cmd.Flags().BoolVar(&openNet, "open-net", false,
		"全局开放网络：跳过端口拦截，局域网可访问容器里 bind 0.0.0.0 的全部端口（只对 --net 有意义）")
	cmd.Flags().BoolVar(&openDev, "open-dev", false,
		"硬件连接：把 Android 的 /dev 绑定进容器 /dev；默认关闭，容器只有最小设备集")
	cmd.Flags().StringSliceVar(&dns, "dns", nil,
		"容器用的上游 DNS，逗号分隔或重复传；默认按 114.114.114.114 / 223.5.5.5 / 网关 / 公共 DNS 顺序发现")
	cmd.Flags().StringArrayVarP(&initCmds, "exec", "x", nil,
		"实例就绪后自动在容器里跑这条命令（可重复）；写了它就只用这些，不再扫容器里的 "+inst.InitDirInContainer)
	cmd.Flags().BoolVar(&noInit, "no-init", false,
		"完全不跑自启（连 --exec 与容器目录一起跳过）：容器里放坏了脚本时用此起不来再排查")
	cmd.Flags().DurationVar(&waitFor, "wait", 75*time.Second, "等待实例就绪的上限")
	_ = cmd.MarkFlagDirname("rootfs")
	return cmd
}

// orPlaceholder 给错误提示里的别名占位。
func orPlaceholder(alias string) string {
	if alias == "" {
		return "<别名>"
	}
	return alias
}

// sourceSpec 定出 rootfs 目录来源：--rootfs / 位置参数两种写法归一。
// consumed 告诉调用方位置参数里被来源吃掉几个，剩下的第 1 个才是容器 shell。
// ext4 磁盘模式已移除：非目录来源直接拒绝并指向 abox rootfs 解压。
func sourceSpec(rootfsDir string, args []string, alias string) (source string, consumed int, err error) {
	given := rootfsDir
	if given == "" {
		if len(args) == 0 {
			return "", 0, errors.New("需要指定 rootfs 目录（位置参数或 -r）；还没有就先 abox rootfs <压缩包> <目录> 解压")
		}
		if hint := misuseHint(args[0], alias); hint != "" {
			return "", 0, errors.New(hint)
		}
		given, consumed = args[0], 1
	}
	abs, err := filepath.Abs(given)
	if err != nil {
		return "", 0, err
	}
	st, serr := os.Stat(abs)
	if serr != nil {
		// `abox start -n alpine enter` 会把 enter 当成来源，报「目录不可用」
		// 完全看不出用户其实想进实例，所以这里先认一下操作名。
		if hint := misuseHint(given, alias); hint != "" {
			return "", 0, errors.New(hint)
		}
		return "", 0, fmt.Errorf("rootfs 目录不可用: %v\n  来源是解包好的 rootfs 目录；"+
			"已经启动过的实例用 abox -n %s enter 进入", serr, orPlaceholder(alias))
	}
	if !st.IsDir() {
		return "", 0, fmt.Errorf("%s 不是目录：ext4 磁盘模式已移除，"+
			"请用 abox rootfs <压缩包> <目录> 解压出 rootfs 目录再启动", abs)
	}
	return abs, consumed, nil
}

// normalizeDNS 校验 --dns 的取值，把非法地址直接拒掉而不是默默忽略。
func normalizeDNS(in []string) ([]string, error) {
	var out []string
	for _, item := range in {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if net.ParseIP(item) == nil {
			return nil, fmt.Errorf("--dns 需要 IP 地址，收到 %q（例子：--dns 114.114.114.114,223.5.5.5）", item)
		}
		out = append(out, item)
	}
	return out, nil
}

func startInstance(name, source, mode string, shares []string, shell, user string, dns []string, ports []int, init []string, noInit bool, openNet bool, openDev bool, waitFor time.Duration) error {
	if err := requireRoot(); err != nil {
		return err
	}
	if err := checkSource(source); err != nil {
		return err
	}
	// 特权文件体检：非 root 解包或旧版解包剥掉 suid 位的 rootfs，容器里 sudo/su/passwd
	// 会报 "must be owned by uid 0 and have the setuid bit set"。启动是唯一的自动修复时机，
	// 修完就打印修了什么，没有可修的就静默。
	if fixed := img.FixRootfsPrivileges(source); len(fixed) > 0 {
		fmt.Printf("  权限修复   %s\n", strings.Join(fixed, ", "))
	}
	// nosuid 挂载下 setuid 提权是内核行为，chown/chmod 修不了：检测并明确提示，
	// 否则用户只会看到 sudo 那句晦涩的 "effective uid is not 0"。
	if fsNoSuid(source) {
		fmt.Printf("  警告       %s 在 nosuid 挂载上：sudo/su/passwd 等 setuid 程序无法提权。\n", source)
		fmt.Printf("             要 root 就用 abox exec / ssh root 登录（它们不依赖 setuid）；\n")
		fmt.Printf("             或把 rootfs 移到未挂 nosuid 的文件系统（如 /data/local/Abox 之外的位置）。\n")
	}
	if owner, _ := sourceOwner(source); owner != "" && owner != name {
		return fmt.Errorf("rootfs 目录 %s 已被实例 %q 使用（同一个目录不能被两个实例同时挂进去）；"+
			"先 abox stop -n %s，或复制一份", source, owner, owner)
	}
	if inst.Busy(name) {
		return fmt.Errorf("别名 %q 已有实例在运行；先 abox stop -n %s", name, name)
	}
	if old, lerr := inst.Load(name); lerr == nil {
		action, err := startBlocker(old)
		if err != nil {
			return err
		}
		switch action {
		case blockRunning:
			return fmt.Errorf("别名 %q 已在运行（daemon=%d holder=%d）；先 abox stop -n %s",
				old.Name, old.DaemonPid, old.HolderPid, old.Name)
		case blockCleanup:
			// 残留状态（断电、kill -9、pid 被复用）：回收之后继续启动，不能把别名锁死。
			if old.State != inst.StateStopped {
				fmt.Fprintf(os.Stderr, "abox: 别名 %s 记录为 %s 但进程已不在，先回收残留资源\n",
					name, old.State)
			} else {
				fmt.Fprintf(os.Stderr, "abox: 别名 %s 已停止但还留着挂载残留，先回收\n", name)
			}
			if err := daemon.Cleanup(old); err != nil {
				return fmt.Errorf("回收残留状态失败：%w", err)
			}
		}
	}
	// 整串一起解析：两条 -s 都想挂 /storage 时得让第二条换落点，
	// 一条条解析看不出这个冲突（bind 可以叠在同一路径上，前一条会被盖掉）
	parsed, perr := inst.ParseShares(shares)
	if perr != nil {
		return perr
	}
	for _, share := range parsed {
		if _, serr := os.Stat(share.Host); serr != nil {
			return fmt.Errorf("共享目录 %s 不可用: %w", share.Host, serr)
		}
	}
	if err := inst.EnsureHome(); err != nil {
		return err
	}
	// rootfs 目录原地 chroot，不新建挂载点。
	m := &inst.Meta{
		Name: name, Image: source, Shell: shell, User: user, Net: mode,
		Shares: parsed, DNS: dns, Ports: ports, OpenNet: openNet, OpenDev: openDev, Init: init, NoInit: noInit,
		Mount: source, State: inst.StateStarting, CreatedAt: time.Now(), Home: inst.Home(),
	}
	if err := m.Save(); err != nil {
		return err
	}
	fmt.Printf("启动实例 %s（rootfs 目录 %s，网络 %s）\n", name, source, netLabel(mode))
	if len(dns) > 0 && mode == inst.NetShared {
		fmt.Printf("  上游 DNS   %s\n", strings.Join(dns, ", "))
	}
	if len(ports) > 0 {
		fmt.Printf("  暴露端口   %s\n", portLine(ports))
	}
	if openDev {
		fmt.Printf("  硬件连接   已开启（容器 /dev 共享 Android 设备）\n")
	} else {
		fmt.Printf("  硬件连接   关闭（容器使用最小 /dev；需要设备节点加 --open-dev）\n")
	}
	if len(init) > 0 {
		fmt.Printf("  自启       --exec 的 %d 条（覆盖容器目录 %s）\n", len(init), inst.InitDirInContainer)
	} else if noInit {
		fmt.Printf("  自启       已按 --no-init 跳过\n")
	} else {
		fmt.Printf("  自启       容器目录 %s（按文件名顺序）\n", inst.InitDirInContainer)
	}
	if err := daemon.StartAndWait(m, waitFor); err != nil {
		m.State = inst.StateStopped
		_ = m.Save()
		return err
	}
	if running, lerr := inst.Load(name); lerr == nil {
		m = running
	}
	printStarted(m)
	// 共享网络栈下容器与 Android 是同一个 namespace，容器里 bind 0.0.0.0 的服务
	// 天然对局域网开放。默认装防火墙：只放行 -fd 声明的端口，未声明的一律拒绝；
	// --open-net 全局开放时跳过拦截，回到「声明只是展示」的旧行为。
	// 失败只警告不阻断——拦不住只是退回「全暴露」的旧行为，容器本身还能用。
	if m.Net == inst.NetShared {
		if m.OpenNet {
			fmt.Fprintf(os.Stderr, "abox: 全局开放网络：局域网可访问容器里 bind 0.0.0.0 的全部端口。\n")
		} else if err := netfw.Install(m.Name, m.Ports); err != nil {
			fmt.Fprintf(os.Stderr, "abox: 警告 未声明端口的局域网访问拦截未生效（%v）；\n"+
				"       容器内 bind 0.0.0.0 的服务仍会被局域网直连。\n", err)
		} else if len(m.Ports) == 0 {
			fmt.Fprintf(os.Stderr, "abox: 已拦截局域网访问（未声明端口）；容器内服务要对外开放就加 -fd，或 --open-net 全局开放。\n")
		}
	}
	return nil
}

// checkUser 在启动前把 -u 的用户名查实：容器里没有这个人就直接拒绝，
// 而不是等会话起不来再报一句「执行 /bin/sh 失败」。
//
// 查的是 rootfs 里的 etc/passwd（静态二进制用不了容器的 NSS），所以数字 uid 也认。
func checkUser(source, user string) error {
	if user == "" || user == "root" {
		return nil
	}
	u, err := passwd.Lookup(source, user)
	if err != nil {
		return fmt.Errorf("%w；先 abox -n <别名> enter 进去用 adduser/useradd 建一个，"+
			"或者去掉 -u 用 root", err)
	}
	fmt.Printf("  默认用户   %s（uid=%d gid=%d，home=%s）\n", u.Name, u.UID, u.GID, u.Home)
	return nil
}

// checkSource 做启动前的来源检查。
//
// 只看两件事：目录里到底有没有发行版，以及所在文件系统能不能承载 chroot
// 需要的权限与设备节点（/sdcard 的 fuse 不行）。
func checkSource(source string) error {
	if !img.DirLooksPopulated(source) {
		return fmt.Errorf("%s 里不像装了发行版（找不到 /bin/sh、/etc/os-release、/usr/bin）；"+
			"先解压进去：abox rootfs <压缩包> %s", source, source)
	}
	if fs := fsName(source); fs == "fuse" || fs == "sdcardfs" {
		return fmt.Errorf("%s 在 %s 上：这类文件系统不支持 chroot 需要的权限与设备节点，"+
			"请把 rootfs 放到 /data 之类的真实存储上（sdcard 目录可以用 -s 共享进容器）", source, fs)
	}
	return nil
}

// printStarted 打印启动结果与三条最常用命令。
func printStarted(m *inst.Meta) {
	fmt.Printf("实例 %s 已就绪\n", m.Name)
	fmt.Printf("  rootfs    %s（改动直接落在这个目录里）\n", m.Image)
	if m.Net == inst.NetShared {
		fmt.Printf("  DNS       共享 Android 网络栈；容器里没有可用 nameserver 时补 /etc/resolv.conf\n")
	}
	if len(m.Shares) > 0 {
		fmt.Printf("  共享目录  %s\n", shareLine(m.Shares))
	}
	if len(m.Ports) > 0 {
		fmt.Printf("  暴露端口  %s（局域网只放行这些端口）\n", portLine(m.Ports))
	}
	if m.OpenDev {
		fmt.Printf("  硬件连接  已开启（容器 /dev 共享 Android 设备）\n")
	}
	if line := initLine(m); line != "" {
		fmt.Printf("  自启      %s\n", line)
	}
	fmt.Printf("  会话进程  pid=%d  日志 %s\n", m.HolderPid, inst.Dir(m.Name))
	if m.DegradeNote != "" {
		fmt.Printf("  退让      %s\n", m.DegradeNote)
	}
	// 进程隔离状态：起没起、为什么没起，启动这一刻就说清楚，别等人去翻日志。
	if iso := inst.LoadIsolation(m.Name); iso != nil {
		fmt.Printf("  进程隔离  %s\n", isolationLine(iso))
	}
	fmt.Println()
	fmt.Printf("  abox -n %s enter         # 进 shell 提示符\n", m.Name)
	fmt.Printf("  abox -n %s exec=uname -a # 执行命令\n", m.Name)
	fmt.Printf("  abox stop -n %s          # 停止并回收\n", m.Name)
	if m.Net == inst.NetNone {
		fmt.Println()
		fmt.Println("  提示：省略 --net 时容器在独立 netns 里只有 lo（出不去）。")
		fmt.Println("        无线网卡（wlan0）属于 Android 的网络栈：独立 netns 里")
		fmt.Println("        ip link / /sys/class/net 看不到 wlan0（蓝牙与 USB 设备则与网络栈无关）。")
		fmt.Println("        要操作无线设备就加 --net 共享 Android 网络栈；网络隔离（mode=nwic）已移除。")
	}
}

// block 是 start 前对别名现状的判定结果，纯判断不产生副作用，便于单测。
type block int

const (
	blockOK      block = iota // 可以直接启动
	blockCleanup              // 有残留资源，需要先回收
	blockRunning              // 实例真的在跑，拒绝
)

// startBlocker 判断别名是否真的被占用。
//
// 断电、kill -9 或设备重启后 meta.json 会停在 running，而 pid 可能已经失效、
// 甚至被无关进程复用；只看 state 或只看 pid 存活都会把别名锁死
// （start 说在运行、stop 说已停止），所以这里以“确认归属的角色进程”为准。
func startBlocker(old *inst.Meta) (block, error) {
	if old.Running() {
		return blockRunning, nil
	}
	if old.State != inst.StateStopped {
		return blockCleanup, nil
	}
	if daemon.Residue(old) {
		return blockCleanup, nil
	}
	return blockOK, nil
}

// requireRoot 挂载与命名空间操作都需要 root。
func requireRoot() error {
	if unix.Geteuid() != 0 {
		return errors.New("start / stop 需要 root：Android 上先 su，PC 上用 sudo")
	}
	return nil
}

// sourceOwner 找出正在使用该 rootfs 目录的其它别名。
func sourceOwner(source string) (string, error) {
	list, err := inst.List()
	if err != nil {
		return "", err
	}
	for _, m := range list {
		if m.Image == source && m.Running() {
			return m.Name, nil
		}
	}
	return "", nil
}

// initLine 排一行「自启」的状态给 status 用；没配自启就返回空串，整行不显示。
func initLine(m *inst.Meta) string {
	switch {
	case m.NoInit:
		return "已按 --no-init 跳过"
	case len(m.Init) > 0:
		return fmt.Sprintf("--exec 的 %d 条（覆盖容器目录 %s）", len(m.Init), inst.InitDirInContainer)
	default:
		return "容器目录 " + inst.InitDirInContainer + "（逐项日志在实例目录 init/ 下）"
	}
}

// portLine 把端口列表排成一行短文本（status 与启动横幅共用）。
func portLine(ports []int) string {
	out := make([]string, 0, len(ports))
	for _, p := range ports {
		out = append(out, strconv.Itoa(p))
	}
	return strings.Join(out, ", ")
}
