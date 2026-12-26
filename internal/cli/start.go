package cli

import (
	"abox/internal/i18n"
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
	"abox/internal/uml"

	"github.com/spf13/cobra"
	"golang.org/x/sys/unix"
)

// newStartCmd 启动一个发行版实例。
func newStartCmd() *cobra.Command {
	var (
		name       string
		rootfsDir  string
		netVal     netValue
		shares     []string
		shell      string
		user       string
		dns        []string
		fds        []string
		initCmds   []string
		noInit     bool
		openNet    bool
		openDev    bool
		umlMode    bool
		nativeInit bool
		memStr     string
		memMb      int
		cpus       int
		umlKernel  string
		umlSwap    bool
		waitFor    time.Duration
	)
	cmd := &cobra.Command{
		Use:   i18n.T("start <rootfs 目录> -n <别名>", "start <rootfs directory> -n <alias>"),
		Short: i18n.T("启动一个发行版实例", "Start a distribution instance"),
		Long: i18n.T(`用一个 rootfs 目录准备好容器文件系统并常驻，之后随时可以用 exec / enter / shell 进去。

来源只有一个：解包好的 rootfs 目录（-r 或直接位置参数），直接 chroot 那个目录。
还没有目录就先解压一个：abox rootfs <压缩包> <目录>（纯 Go 解包，不需要 root）。

需要 root：unshare 命名空间、准备容器挂载都要特权。
Android 上先 su，PC 上用 sudo。

`, "Prepares the container filesystem from a rootfs directory and keeps it running, so you can enter with exec / enter / shell anytime.\n\nThe only source is an unpacked rootfs directory (-r or a positional argument), chrooted directly.\nIf you don't have one yet, unpack first: abox rootfs <archive> <directory> (pure Go, no root needed).\n\nRequires root: unsharing namespaces and preparing container mounts need privileges.\nOn Android run su first; on PC use sudo.\n\n"),
		Args: cobra.RangeArgs(0, 2),
		Example: i18n.T(`  abox rootfs alpine.tar.gz /data/adb/abox/alpine-rootfs   # 先解一个 rootfs 目录
  abox start -r /data/adb/abox/alpine-rootfs -n alpine
  abox start /data/adb/abox/alpine-rootfs -n alpine -net    # 位置参数是目录也一样
  abox start -r /data/adb/abox/alpine-rootfs -n alpine -s /sdcard -s /data/x:/mnt/x
  abox start -r /data/adb/abox/alpine-rootfs -n alpine bash # 指定交互 shell
  abox start -r /data/adb/abox/alpine-rootfs -n alpine -u nobody  # 会话默认用 nobody 跑
  abox start -r /data/adb/abox/alpine-rootfs -n alpine --net -fd 8080,3000  # 声明对外暴露的端口
  abox start -r /data/adb/abox/alpine-rootfs -n alpine --uml --net -fd 2222:22  # 宿主 2222 → 容器 22
  abox start -r /data/adb/abox/alpine-rootfs -n alpine --net --open-net      # 全局开放：局域网可访问全部端口
  abox start -r /data/adb/abox/alpine-rootfs -n alpine --open-dev            # 硬件连接：共享 Android 的 /dev
  abox start -r /data/adb/abox/alpine-rootfs -n alpine --uml                # User-Mode Linux 模式
  abox start -r /data/adb/abox/alpine-rootfs -n alpine --uml --uml-kernel /data/local/abox/linux.uml  # 指定自定义 UML 内核
  abox start -r /data/adb/abox/alpine-rootfs -n alpine --uml --cpus 4       # 指定 UML 客户机 CPU 核数
  abox start -r /data/adb/abox/alpine-rootfs -n alpine --uml --uml-swap=false  # 关闭共享 Android swap
  abox start -r /data/adb/abox/alpine-rootfs -n alpine -x 'runsvdir -P /etc/sv'  # 就绪后自动起程序`, "  abox rootfs alpine.tar.gz /data/adb/abox/alpine-rootfs   # unpack a rootfs directory first\n  abox start -r /data/adb/abox/alpine-rootfs -n alpine\n  abox start /data/adb/abox/alpine-rootfs -n alpine -net    # positional argument works too\n  abox start -r /data/adb/abox/alpine-rootfs -n alpine -s /sdcard -s /data/x:/mnt/x\n  abox start -r /data/adb/abox/alpine-rootfs -n alpine bash # specify interactive shell\n  abox start -r /data/adb/abox/alpine-rootfs -n alpine -u nobody  # run session as nobody by default\n  abox start -r /data/adb/abox/alpine-rootfs -n alpine --net -fd 8080,3000  # declare exposed ports\n  abox start -r /data/adb/abox/alpine-rootfs -n alpine --uml --net -fd 2222:22  # host 2222 → container 22\n  abox start -r /data/adb/abox/alpine-rootfs -n alpine --net --open-net      # global open: LAN reaches all ports\n  abox start -r /data/adb/abox/alpine-rootfs -n alpine --open-dev            # hardware access: share Android's /dev\n  abox start -r /data/adb/abox/alpine-rootfs -n alpine --uml                # User-Mode Linux mode\n  abox start -r /data/adb/abox/alpine-rootfs -n alpine --uml --uml-kernel /data/local/abox/linux.uml  # custom UML kernel\n  abox start -r /data/adb/abox/alpine-rootfs -n alpine --uml --cpus 4       # UML guest CPU cores\n  abox start -r /data/adb/abox/alpine-rootfs -n alpine --uml --uml-swap=false  # disable sharing Android swap\n  abox start -r /data/adb/abox/alpine-rootfs -n alpine -x 'runsvdir -P /etc/sv'  # auto-start a program once ready"),
		RunE: func(cmd *cobra.Command, args []string) error {
			mode := netDefaultWhenAbsent
			if cmd.Flags().Changed("net") {
				mode = netVal.mode
			}
			if name == "" {
				return errors.New(i18n.T("必须用 -n 指定运行别名，例如 abox start -r <rootfs 目录> -n alpine", "Use -n to specify the run alias, e.g. abox start -r <rootfs directory> -n alpine"))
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
			ports, err := inst.ParsePortForwards(fds)
			if err != nil {
				return err
			}
			init, err := inst.CleanInit(initCmds)
			if err != nil {
				return err
			}
			if memStr != "" {
				if !umlMode {
					return errors.New(i18n.T("--mem 只对 UML 模式有效（类 chroot 与 Android 共享内核与内存）", "--mem only applies to UML mode (chroot-like shares the kernel and memory with Android)"))
				}
				memMb, err = uml.ParseMemMb(memStr)
				if err != nil {
					return err
				}
				if err := uml.ValidateMemMb(memMb, name); err != nil {
					return err
				}
			}
			if cpus > 0 {
				if !umlMode {
					return errors.New(i18n.T("--cpus 只对 UML 模式有效（需搭配 --uml）", "--cpus only applies to UML mode (use with --uml)"))
				}
				if err := uml.ValidateCpus(cpus); err != nil {
					return err
				}
			}
			if umlKernel != "" {
				if !umlMode {
					return errors.New(i18n.T("--uml-kernel 只对 UML 模式有效（需搭配 --uml）", "--uml-kernel only applies to UML mode (use with --uml)"))
				}
				umlKernel, err = uml.ValidateKernel(umlKernel)
				if err != nil {
					return err
				}
			}
			if cmd.Flags().Changed("uml-swap") && !umlMode {
				return errors.New(i18n.T("--uml-swap 只对 UML 模式有效（需搭配 --uml）", "--uml-swap only applies to UML mode (use with --uml)"))
			}
			return startInstance(name, source, mode, shares, shellArg, user, normalized, ports, init, noInit, openNet, openDev, umlMode, nativeInit, memMb, cpus, umlKernel, umlSwap, waitFor)
		},
	}
	cmd.Flags().StringVarP(&name, "name", "n", "", i18n.T("运行别名（唯一标识，之后所有命令靠它找到实例）", "Run alias (unique identifier used by all later commands to find the instance)"))
	cmd.Flags().StringVarP(&rootfsDir, "rootfs", "r", "", i18n.T("rootfs 目录路径，直接用它启动（也可作为位置参数）", "rootfs directory path to start from directly (can also be a positional argument)"))
	cmd.Flags().StringVar(&shell, "shell", "", i18n.T("容器内交互 shell，如 bash / zsh / /bin/bash", "Interactive shell inside the container, e.g. bash / zsh / /bin/bash"))
	cmd.Flags().StringVarP(&user, "user", "u", "", i18n.T("容器内默认用户，如 nobody；留空就是 root", "Default user inside the container, e.g. nobody; empty means root"))
	cmd.Flags().Var(&netVal, "net",
		i18n.T("网络模式：省略=只有 lo（出不去）；裸写=共享 Android 网络栈", "Network mode: omitted = lo only (no internet); bare = shared Android network stack"))
	cmd.Flags().Lookup("net").NoOptDefVal = "true"
	cmd.Flags().StringArrayVarP(&shares, "share", "s", nil,
		i18n.T("共享 Android 目录，可重复；支持 宿主路径 或 宿主路径:容器路径", "Share an Android directory, repeatable; host path or host path:container path"))
	cmd.Flags().StringArrayVar(&fds, "fd", nil,
		i18n.T("声明对外开放的端口（局域网只放行这些，未声明的一律拒绝），逗号分隔或重复传", "Declare ports exposed to LAN (only these allowed, others denied), comma-separated or repeatable"))
	cmd.Flags().BoolVar(&openNet, "open-net", false,
		i18n.T("全局开放网络：跳过端口拦截，局域网可访问容器里 bind 0.0.0.0 的全部端口（只对 --net 有意义）", "Global open network: skip port filtering, LAN can reach all ports bound to 0.0.0.0 in the container (only with --net)"))
	cmd.Flags().BoolVar(&openDev, "open-dev", false,
		i18n.T("硬件连接：把 Android 的 /dev 绑定进容器 /dev；默认关闭，容器只有最小设备集", "Hardware access: bind Android's /dev into container /dev; off by default, container has a minimal device set"))
	cmd.Flags().BoolVar(&umlMode, "uml", false,
		i18n.T("User-Mode Linux 模式：独立内核跑在用户态，隔离更强但有性能牺牲", "User-Mode Linux mode: independent kernel in userspace, stronger isolation at a performance cost"))
	cmd.Flags().BoolVar(&nativeInit, "native-init", false,
		i18n.T("使用发行版原版服务管理器：arun 休息，不参与服务管理", "Use the distribution's native service manager: arun rests and does not manage services"))
	cmd.Flags().StringVar(&memStr, "mem", "",
		i18n.T("UML 客户机内存（如 512M / 1G / 1024 表示 MiB）；须预留内存给 Android，所有运行中 UML 之和不超上限", "UML guest memory (e.g. 512M / 1G / 1024 for MiB); must reserve memory for Android, sum of all running UML must not exceed the limit"))
	cmd.Flags().IntVar(&cpus, "cpus", 0,
		i18n.T("UML 客户机 CPU 核数（传给内核 ncpus=，1 到设备上限）；0 表示按设备可用核数自动决定", "UML guest CPU cores (passed to kernel as ncpus=, 1 to device limit); 0 picks automatically from available cores"))
	cmd.Flags().StringVar(&umlKernel, "uml-kernel", "",
		i18n.T("指定本次 UML 实例使用的内核文件路径（需可执行且架构匹配，只搭配 --uml 使用）", "Path to the kernel file used by this UML instance (must be executable and match architecture, use with --uml only)"))
	cmd.Flags().BoolVar(&umlSwap, "uml-swap", true,
		i18n.T("UML 客户机内存共享 Android 的 swap（宿主 zRAM，内存紧张时换出压缩）；关闭则退回临时文件（只对 --uml 有意义）", "Share Android's swap (host zRAM) for UML guest memory, so inactive pages are swapped out compressed; off falls back to a tempfile (only with --uml)"))
	cmd.Flags().StringSliceVar(&dns, "dns", nil,
		i18n.T("容器用的上游 DNS，逗号分隔或重复传；默认按 114.114.114.114 / 223.5.5.5 / 网关 / 公共 DNS 顺序发现", "Upstream DNS for the container, comma-separated or repeatable; auto-discovered in order 114.114.114.114 / 223.5.5.5 / gateway / public DNS"))
	cmd.Flags().StringArrayVarP(&initCmds, "exec", "x", nil,
		i18n.T("实例就绪后自动在容器里跑这条命令（可重复）；写了它就只用这些，不再扫容器里的 ", "Run this command automatically after the instance is ready (repeatable); when set, skips scanning container dir ")+inst.InitDirInContainer)
	cmd.Flags().BoolVar(&noInit, "no-init", false,
		i18n.T("完全不跑自启（连 --exec 与容器目录一起跳过）：容器里放坏了脚本时用此起不来再排查", "Skip all init (including --exec and container dir): use when a broken script prevents startup"))
	cmd.Flags().DurationVar(&waitFor, "wait", 75*time.Second, i18n.T("等待实例就绪的上限", "Maximum wait for the instance to become ready"))
	_ = cmd.MarkFlagDirname("rootfs")
	_ = cmd.MarkFlagFilename("uml-kernel")
	return cmd
}

// orPlaceholder 给错误提示里的别名占位。
func orPlaceholder(alias string) string {
	if alias == "" {
		return i18n.T("<别名>", "<alias>")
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
			return "", 0, errors.New(i18n.T("需要指定 rootfs 目录（位置参数或 -r）；还没有就先 abox rootfs <压缩包> <目录> 解压", "Specify a rootfs directory (positional or -r); if none, unpack one first: abox rootfs <archive> <directory>"))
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
		return "", 0, i18n.Errorf("rootfs 目录不可用: %v\n  来源是解包好的 rootfs 目录；", "rootfs directory unavailable: %v\n  Source is an unpacked rootfs directory;"+
			i18n.T("已经启动过的实例用 abox -n %s enter 进入", "already-started instances are entered with abox -n %s enter"), serr, orPlaceholder(alias))
	}
	if !st.IsDir() {
		return "", 0, i18n.Errorf("%s 不是目录：ext4 磁盘模式已移除，", "%s is not a directory: ext4 disk mode has been removed,"+
			i18n.T("请用 abox rootfs <压缩包> <目录> 解压出 rootfs 目录再启动", "unpack a rootfs directory with abox rootfs <archive> <directory> before starting"), abs)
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
			return nil, i18n.Errorf("--dns 需要 IP 地址，收到 %q（例子：--dns 114.114.114.114,223.5.5.5）", "--dns needs an IP address, got %q (e.g. --dns 114.114.114.114,223.5.5.5)", item)
		}
		out = append(out, item)
	}
	return out, nil
}

func startInstance(name, source, mode string, shares []string, shell, user string, dns []string, forwards []inst.PortForward, init []string, noInit bool, openNet bool, openDev bool, umlMode bool, nativeInit bool, memMb int, cpus int, umlKernel string, umlSwap bool, waitFor time.Duration) error {
	if err := requireRoot(); err != nil {
		return err
	}
	if umlMode && openDev {
		return errors.New(i18n.T("UML 模式不支持 --open-dev 硬件连接", "UML mode does not support --open-dev hardware access"))
	}
	if nativeInit && !umlMode {
		return errors.New(i18n.T("只有开启 UML 模式（--uml）才能使用发行版原版服务管理器（--native-init）；类 chroot 模式固定使用 arun", "The distribution's native service manager (--native-init) requires UML mode (--uml); chroot-like mode always uses arun"))
	}
	if err := checkSource(source); err != nil {
		return err
	}
	kernel := ""
	if umlMode {
		if umlKernel != "" {
			// 用户显式指定内核：直接用那一份，不触碰容器 /boot/linux.uml。
			kernel = umlKernel
		} else {
			// 内核落在容器自己的 /boot/linux.uml；老容器或缺文件时自动从全局落点补齐。
			var err error
			kernel, err = uml.EnsureKernelInRootfs(source)
			if err != nil {
				return err
			}
		}
	}
	// 特权文件体检：非 root 解包或旧版解包剥掉 suid 位的 rootfs，容器里 sudo/su/passwd
	// 会报 "must be owned by uid 0 and have the setuid bit set"。启动是唯一的自动修复时机，
	// 修完就打印修了什么，没有可修的就静默。
	if fixed := img.FixRootfsPrivileges(source); len(fixed) > 0 {
		i18n.Printf("  权限修复   %s\n", "  Privilege fix   %s\n", strings.Join(fixed, ", "))
	}
	// nosuid 挂载下 setuid 提权是内核行为，chown/chmod 修不了：检测并明确提示，
	// 否则用户只会看到 sudo 那句晦涩的 "effective uid is not 0"。
	if fsNoSuid(source) {
		i18n.Printf("  警告       %s 在 nosuid 挂载上：sudo/su/passwd 等 setuid 程序无法提权。\n", "  Warning         %s is on a nosuid mount: setuid programs like sudo/su/passwd cannot escalate.\n", source)
		i18n.Printf("             要 root 就用 abox exec / ssh root 登录（它们不依赖 setuid）；\n", "                  For root, use abox exec / ssh root login (they do not rely on setuid);\n")
		i18n.Printf("             或把 rootfs 移到未挂 nosuid 的文件系统（如 /data/local/Abox 之外的位置）。\n", "                  or move rootfs to a filesystem without nosuid (e.g. outside /data/local/Abox).\n")
	}
	if owner, _ := sourceOwner(source); owner != "" && owner != name {
		return i18n.Errorf("rootfs 目录 %s 已被实例 %q 使用（同一个目录不能被两个实例同时挂进去）；", "rootfs directory %s is already used by instance %q (one directory cannot be mounted into two instances);"+
			i18n.T("先 abox stop -n %s，或复制一份", "run abox stop -n %s first, or make a copy"), source, owner, owner)
	}
	if inst.Busy(name) {
		return i18n.Errorf("别名 %q 已有实例在运行；先 abox stop -n %s", "Alias %q already has a running instance; run abox stop -n %s first", name, name)
	}
	// 宿主端口是多个容器对外的唯一入口：两个 UML 若声明同一个宿主端口，
	// 后启动的那个会静默 listen 失败，外部设备也分不清连的是谁。
	// 启动前点名占用者并给出 host:guest 改端口示例，不让冲突悄悄发生。
	if err := checkPortConflicts(name, forwards); err != nil {
		return err
	}
	if old, lerr := inst.Load(name); lerr == nil {
		action, err := startBlocker(old)
		if err != nil {
			return err
		}
		switch action {
		case blockRunning:
			return i18n.Errorf("别名 %q 已在运行（daemon=%d holder=%d）；先 abox stop -n %s", "Alias %q is already running (daemon=%d holder=%d); run abox stop -n %s first",
				old.Name, old.DaemonPid, old.HolderPid, old.Name)
		case blockCleanup:
			// 残留状态（断电、kill -9、pid 被复用）：回收之后继续启动，不能把别名锁死。
			if old.State != inst.StateStopped {
				i18n.Fprintf(os.Stderr, "abox: 别名 %s 记录为 %s 但进程已不在，先回收残留资源\n", "abox: alias %s is recorded as %s but the process is gone, reclaiming leftovers\n",
					name, old.State)
			} else {
				i18n.Fprintf(os.Stderr, "abox: 别名 %s 已停止但还留着挂载残留，先回收\n", "abox: alias %s is stopped but still has mount leftovers, reclaiming\n", name)
			}
			if err := daemon.Cleanup(old); err != nil {
				return i18n.Errorf("回收残留状态失败：%w", "Failed to reclaim leftover state: %w", err)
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
			return i18n.Errorf("共享目录 %s 不可用: %w", "Shared directory %s unavailable: %w", share.Host, serr)
		}
	}
	if err := inst.EnsureHome(); err != nil {
		return err
	}
	// rootfs 目录原地 chroot，不新建挂载点。
	modeName := inst.ModeChroot
	if umlMode {
		modeName = inst.ModeUML
		// 已保存方案的核数可能高于启动瞬间设备的在线核数（CPU hotplug 会波动），
		// 自动收敛到当前上限，避免此前合法的方案突然起不来。
		if cpus > uml.MaxCpus() {
			i18n.Printf("  警告       CPU 核数 %d 超过当前设备上限 %d，已按 %d 核启动\n",
				"  Warning     CPU cores %d exceed the current device limit %d, starting with %d cores\n",
				cpus, uml.MaxCpus(), uml.MaxCpus())
			cpus = uml.MaxCpus()
		}
	}
	hostPorts := make([]int, 0, len(forwards))
	for _, f := range forwards {
		hostPorts = append(hostPorts, f.Host)
	}
	swapPtr := &umlSwap
	if !umlMode {
		swapPtr = nil
	}
	m := &inst.Meta{
		Name: name, Image: source, Shell: shell, User: user, Net: mode,
		Shares: parsed, DNS: dns, Ports: hostPorts, PortMap: forwards, OpenNet: openNet, OpenDev: openDev,
		Mode: modeName, NativeInit: nativeInit, MemMb: memMb, Cpus: cpus, UmlKernel: umlKernel, UmlSwap: swapPtr,
		Init: init, NoInit: noInit,
		Mount: source, State: inst.StateStarting, CreatedAt: time.Now(), Home: inst.Home(),
	}
	if err := m.Save(); err != nil {
		return err
	}
	i18n.Printf("启动实例 %s（模式 %s，rootfs 目录 %s，网络 %s）\n", "Starting instance %s (mode %s, rootfs directory %s, network %s)\n", name, modeName, source, netLabel(mode))
	if umlMode {
		i18n.Printf("  内核路径   %s\n", "  Kernel path   %s\n", kernel)
		if cpus > 0 {
			i18n.Printf("  CPU 核数   %d\n", "  CPU cores     %d\n", cpus)
		} else {
			i18n.Printf("  CPU 核数   %d（默认）\n", "  CPU cores     %d (default)\n", uml.MaxCpus())
		}
		if umlSwap {
			i18n.Printf("  Android swap   已开启（客户机内存共享宿主 zRAM）\n", "  Android swap   enabled (guest memory shares host zRAM)\n")
		} else {
			i18n.Printf("  Android swap   关闭（使用临时文件）\n", "  Android swap   off (uses a tempfile)\n")
		}
	}
	if len(dns) > 0 && mode == inst.NetShared {
		i18n.Printf("  上游 DNS   %s\n", "  Upstream DNS  %s\n", strings.Join(dns, ", "))
	}
	if len(forwards) > 0 {
		i18n.Printf("  暴露端口   %s\n", "  Exposed ports %s\n", portForwardLine(forwards))
	}
	if openDev {
		i18n.Printf("  硬件连接   已开启（容器 /dev 共享 Android 设备）\n", "  Hardware      enabled (container /dev shares Android devices)\n")
	} else {
		i18n.Printf("  硬件连接   关闭（容器使用最小 /dev；需要设备节点加 --open-dev）\n", "  Hardware      off (container uses minimal /dev; add --open-dev for device nodes)\n")
	}
	if len(init) > 0 {
		i18n.Printf("  自启       --exec 的 %d 条（覆盖容器目录 %s）\n", "  Init          %d from --exec (overrides container dir %s)\n", len(init), inst.InitDirInContainer)
	} else if noInit {
		i18n.Printf("  自启       已按 --no-init 跳过\n", "  Init          skipped by --no-init\n")
	} else {
		i18n.Printf("  自启       容器目录 %s（按文件名顺序）\n", "  Init          container dir %s (in filename order)\n", inst.InitDirInContainer)
	}
	var err error
	if umlMode {
		err = uml.StartAndWait(m, waitFor)
	} else {
		err = daemon.StartAndWait(m, waitFor)
	}
	if err != nil {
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
	// UML 模式有独立内核与网络栈，不适用宿主的 iptables 规则。
	if m.Net == inst.NetShared && !m.IsUML() {
		if m.OpenNet {
			i18n.Fprintf(os.Stderr, "abox: 全局开放网络：局域网可访问容器里 bind 0.0.0.0 的全部端口。\n", "abox: global open network: LAN can reach all ports bound to 0.0.0.0 in the container.\n")
		} else if err := netfw.Install(m.Name, m.Ports); err != nil {
			i18n.Fprintf(os.Stderr, "abox: 警告 未声明端口的局域网访问拦截未生效（%v）；\n", "abox: warning: LAN filtering for undeclared ports did not take effect (%v);\n"+
				i18n.T("       容器内 bind 0.0.0.0 的服务仍会被局域网直连。\n", "       services bound to 0.0.0.0 in the container are still directly reachable from LAN.\n"), err)
		} else if len(m.Ports) == 0 {
			i18n.Fprintf(os.Stderr, "abox: 已拦截局域网访问（未声明端口）；容器内服务要对外开放就加 -fd，或 --open-net 全局开放。\n", "abox: LAN access filtered (undeclared ports); add -fd to expose ports, or --open-net for global open.\n")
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
		return i18n.Errorf("%w；先 abox -n <别名> enter 进去用 adduser/useradd 建一个，", "%w; enter with abox -n <alias> enter and create one with adduser/useradd,"+
			i18n.T("或者去掉 -u 用 root", "or drop -u to use root"), err)
	}
	i18n.Printf("  默认用户   %s（uid=%d gid=%d，home=%s）\n", "  Default user  %s (uid=%d gid=%d, home=%s)\n", u.Name, u.UID, u.GID, u.Home)
	return nil
}

// checkSource 做启动前的来源检查。
//
// 只看两件事：目录里到底有没有发行版，以及所在文件系统能不能承载 chroot
// 需要的权限与设备节点（/sdcard 的 fuse 不行）。
func checkSource(source string) error {
	if !img.DirLooksPopulated(source) {
		return i18n.Errorf("%s 里不像装了发行版（找不到 /bin/sh、/etc/os-release、/usr/bin）；", "%s does not look like a Linux distribution (missing /bin/sh, /etc/os-release, /usr/bin);"+
			i18n.T("先解压进去：abox rootfs <压缩包> %s", "unpack first: abox rootfs <archive> %s"), source, source)
	}
	if fs := fsName(source); fs == "fuse" || fs == "sdcardfs" {
		return i18n.Errorf("%s 在 %s 上：这类文件系统不支持 chroot 需要的权限与设备节点，", "%s is on %s: this filesystem does not support the permissions and device nodes chroot needs,"+
			i18n.T("请把 rootfs 放到 /data 之类的真实存储上（sdcard 目录可以用 -s 共享进容器）", "put rootfs on real storage such as /data (sdcard directories can be shared in with -s)"), source, fs)
	}
	return nil
}

// printStarted 打印启动结果与三条最常用命令。
func printStarted(m *inst.Meta) {
	i18n.Printf("实例 %s 已就绪（模式 %s）\n", "Instance %s is ready (mode %s)\n", m.Name, m.ModeLabel())
	i18n.Printf("  rootfs    %s（改动直接落在这个目录里）\n", "  rootfs    %s (changes land directly in this directory)\n", m.Image)
	if m.Net == inst.NetShared {
		if m.IsUML() {
			i18n.Printf("  网络      UML 独立网卡经宿主用户态 NAT 上网，-fd 端口由宿主转发进容器\n", "  Network   UML independent NIC reaches the internet via host userspace NAT; -fd ports are forwarded by the host\n")
		} else {
			i18n.Printf("  DNS       共享 Android 网络栈；容器里没有可用 nameserver 时补 /etc/resolv.conf\n", "  DNS       shared Android network stack; adds /etc/resolv.conf when the container has no usable nameserver\n")
		}
	}
	if len(m.Shares) > 0 {
		i18n.Printf("  共享目录  %s\n", "  Shares    %s\n", shareLine(m.Shares))
	}
	if len(m.Ports) > 0 {
		i18n.Printf("  暴露端口  %s（局域网只放行这些端口）\n", "  Ports     %s (LAN only allows these ports)\n", portForwardLine(m.PortForwards()))
	}
	if m.OpenDev {
		i18n.Printf("  硬件连接  已开启（容器 /dev 共享 Android 设备）\n", "  Hardware  enabled (container /dev shares Android devices)\n")
	}
	if line := initLine(m); line != "" {
		i18n.Printf("  自启      %s\n", "  Init      %s\n", line)
	}
	i18n.Printf("  会话进程  pid=%d  日志 %s\n", "  Session   pid=%d  log %s\n", m.HolderPid, inst.Dir(m.Name))
	if m.DegradeNote != "" {
		i18n.Printf("  退让      %s\n", "  Fallback  %s\n", m.DegradeNote)
	}
	// 进程隔离状态：起没起、为什么没起，启动这一刻就说清楚，别等人去翻日志。
	if iso := inst.LoadIsolation(m.Name); iso != nil {
		i18n.Printf("  进程隔离  %s\n", "  Isolation %s\n", isolationLine(iso))
	}
	fmt.Println()
	i18n.Printf("  abox -n %s enter         # 进 shell 提示符\n", "  abox -n %s enter         # enter the shell prompt\n", m.Name)
	i18n.Printf("  abox -n %s exec=uname -a # 执行命令\n", "  abox -n %s exec=uname -a # run a command\n", m.Name)
	i18n.Printf("  abox stop -n %s          # 停止并回收\n", "  abox stop -n %s          # stop and reclaim\n", m.Name)
	if m.Net == inst.NetNone {
		fmt.Println()
		fmt.Println(i18n.T("  提示：省略 --net 时容器在独立 netns 里只有 lo（出不去）。", "  Tip: omitting --net leaves the container in an isolated netns with only lo (no internet)."))
		fmt.Println(i18n.T("        无线网卡（wlan0）属于 Android 的网络栈：独立 netns 里", "       The wireless NIC (wlan0) belongs to Android's network stack: in an isolated netns"))
		fmt.Println(i18n.T("        ip link / /sys/class/net 看不到 wlan0（蓝牙与 USB 设备则与网络栈无关）。", "       ip link / /sys/class/net cannot see wlan0 (Bluetooth and USB devices are independent of the network stack)."))
		fmt.Println(i18n.T("        要操作无线设备就加 --net 共享 Android 网络栈；网络隔离（mode=nwic）已移除。", "       To use wireless devices, add --net to share Android's stack; isolated networking (mode=nwic) has been removed."))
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
		return errors.New(i18n.T("start / stop 需要 root：Android 上先 su，PC 上用 sudo", "start / stop require root: su on Android, sudo on PC"))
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
		return i18n.T("已按 --no-init 跳过", "skipped by --no-init")
	case len(m.Init) > 0:
		return i18n.Sprintf("--exec 的 %d 条（覆盖容器目录 %s）", "%d from --exec (overrides container dir %s)", len(m.Init), inst.InitDirInContainer)
	default:
		return i18n.T("容器目录 ", "container dir ") + inst.InitDirInContainer + i18n.T("（逐项日志在实例目录 init/ 下）", "(per-entry logs in the instance directory init/)")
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

// portForwardLine 把端口映射排成一行：宿主端口与容器端口不同时显示 `2222→22`。
func portForwardLine(forwards []inst.PortForward) string {
	out := make([]string, 0, len(forwards))
	for _, f := range forwards {
		if f.Host == f.Guest {
			out = append(out, strconv.Itoa(f.Host))
		} else {
			out = append(out, fmt.Sprintf("%d→%d", f.Host, f.Guest))
		}
	}
	return strings.Join(out, ", ")
}

// checkPortConflicts 在启动前拦住宿主端口冲突：先查其它运行中实例的映射，
// 再试绑一次宿主端口，确认 Android 自身服务也没占着。
func checkPortConflicts(name string, forwards []inst.PortForward) error {
	if len(forwards) == 0 {
		return nil
	}
	want := make(map[int]inst.PortForward, len(forwards))
	for _, f := range forwards {
		want[f.Host] = f
	}
	others, err := inst.List()
	if err == nil {
		for _, o := range others {
			if o.Name == name || o.State != inst.StateRunning {
				continue
			}
			for _, p := range o.PortForwards() {
				f, ok := want[p.Host]
				if !ok {
					continue
				}
				return i18n.Errorf("宿主端口 %d 已被运行中的实例 %q 占用（映射到容器端口 %d）；", "Host port %d is already used by running instance %q (mapped to container port %d);"+
					i18n.T("多个 UML 容器对外提供同一服务时给它们分配不同的宿主端口，例如本实例改用 -fd %d:%d", "when multiple UML containers serve the same port, assign different host ports, e.g. use -fd %d:%d for this one"),
					p.Host, o.Name, p.Guest, suggestHostPort(p.Host), f.Guest)
			}
		}
	}
	for _, f := range forwards {
		ln, lerr := net.Listen("tcp4", fmt.Sprintf("0.0.0.0:%d", f.Host))
		if lerr != nil {
			return i18n.Errorf("宿主端口 %d 已被占用（%v）；换一个对外端口映射到容器端口 %d，例如 -fd %d:%d", "Host port %d is in use (%v); pick another host port mapped to container port %d, e.g. -fd %d:%d",
				f.Host, lerr, f.Guest, suggestHostPort(f.Host), f.Guest)
		}
		_ = ln.Close()
	}
	return nil
}

func suggestHostPort(port int) int {
	if port < 55000 {
		return port + 1000
	}
	return port - 1000
}
