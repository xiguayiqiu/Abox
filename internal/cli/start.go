package cli

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"abox/internal/daemon"
	"abox/internal/img"
	"abox/internal/inst"
	"abox/internal/loopdev"

	"github.com/spf13/cobra"
	"golang.org/x/sys/unix"
)

// newStartCmd 启动一个发行版实例。
func newStartCmd() *cobra.Command {
	var (
		name      string
		image     string
		rootfsDir string
		netRaw    string
		shares    []string
		shell     string
		dns       []string
		waitFor   time.Duration
	)
	cmd := &cobra.Command{
		Use:   "start <rootfs.ext4 或 rootfs 目录> -n <别名>",
		Short: "启动一个发行版实例",
		Long: `挂载 Ext4 磁盘（或直接用一个 rootfs 目录）、准备好容器文件系统并常驻，之后随时可以用 exec / enter / shell 进去。

两种来源等价，只差在“发行版住在哪里”：
  -i / 位置参数给 .ext4  ->  loop 挂载后 chroot，需要 root 与 loop 设备
  -r  或位置参数给目录    ->  直接 chroot 那个目录，不占 loop、不需要 e2fsprogs

需要 root：挂载、unshare 命名空间、下发 NAT 都要特权。
Android 上先 su，PC 上用 sudo。`,
		Args: cobra.RangeArgs(0, 2),
		Example: `  abox start /data/adb/abox/ubuntu.ext4 -n ubuntu
  abox start -r /data/adb/abox/alpine-rootfs -n alpine      # 直接用解包好的目录
  abox start /data/adb/abox/alpine-rootfs -n alpine -net    # 位置参数是目录也一样
  abox start /data/adb/abox/alpine.ext4 -n alpine -net         # 共享 Android 网络
  abox start /data/adb/abox/alpine.ext4 -n alpine -s /sdcard -s /data/x:/mnt/x
  abox start /data/adb/abox/alpine.ext4 -n alpine bash           # 指定交互 shell`,
		RunE: func(cmd *cobra.Command, args []string) error {
			mode, err := netSpec(netRaw, cmd.Flags().Changed("net"))
			if err != nil {
				return err
			}
			if name == "" {
				return errors.New("必须用 -n 指定运行别名，例如 abox start ubuntu.ext4 -n ubuntu")
			}
			if err := inst.ValidateName(name); err != nil {
				return err
			}
			source, kind, consumed, err := sourceSpec(image, rootfsDir, args, name)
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
			return startInstance(name, source, kind, mode, shares, shellArg, normalized, waitFor)
		},
	}
	cmd.Flags().StringVarP(&name, "name", "n", "", "运行别名（唯一标识，之后所有命令靠它找到实例）")
	cmd.Flags().StringVarP(&image, "image", "i", "", "Ext4 磁盘路径（也可作为第 1 个位置参数）")
	cmd.Flags().StringVarP(&rootfsDir, "rootfs", "r", "", "rootfs 目录路径，直接用它启动（也可作为位置参数）")
	cmd.Flags().StringVar(&shell, "shell", "", "容器内交互 shell，如 bash / zsh / /bin/bash")
	cmd.Flags().StringVar(&netRaw, "net", "",
		"网络模式：省略=只有 lo（出不去）；裸写=共享 Android 网络栈")
	cmd.Flags().Lookup("net").NoOptDefVal = "share"
	cmd.Flags().StringArrayVarP(&shares, "share", "s", nil,
		"共享 Android 目录，可重复；支持 宿主路径 或 宿主路径:容器路径")
	cmd.Flags().StringSliceVar(&dns, "dns", nil,
		"容器用的上游 DNS，逗号分隔或重复传；默认按 114.114.114.114 / 223.5.5.5 / 网关 / 公共 DNS 顺序发现")
	cmd.Flags().DurationVar(&waitFor, "wait", 75*time.Second, "等待实例就绪的上限")
	_ = cmd.MarkFlagFilename("image", "ext4", "img")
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

// sourceSpec 定出发行版来源与类型：--image / --rootfs / 位置参数三种写法归一。
// consumed 告诉调用方位置参数里被来源吃掉几个，剩下的第 1 个才是容器 shell。
func sourceSpec(image, rootfsDir string, args []string, alias string) (source, kind string, consumed int, err error) {
	given := image
	kind = inst.SrcImage
	switch {
	case image != "" && rootfsDir != "":
		return "", "", 0, errors.New("-i（ext4 磁盘）和 -r（rootfs 目录）只能选一个")
	case rootfsDir != "":
		given, kind = rootfsDir, inst.SrcDir
	case image != "":
		given = image
	default:
		if len(args) == 0 {
			return "", "", 0, errors.New("需要指定 Ext4 磁盘或 rootfs 目录（位置参数、-i 或 -r）")
		}
		if hint := misuseHint(args[0], alias); hint != "" {
			return "", "", 0, errors.New(hint)
		}
		given, consumed = args[0], 1
	}
	abs, err := filepath.Abs(given)
	if err != nil {
		return "", "", 0, err
	}
	st, serr := os.Stat(abs)
	if serr != nil {
		// `abox start -n alpine enter` 会把 enter 当成来源，报「磁盘不可用」
		// 完全看不出用户其实想进实例，所以这里先认一下操作名。
		if hint := misuseHint(given, alias); hint != "" {
			return "", "", 0, errors.New(hint)
		}
		label := "磁盘"
		if kind == inst.SrcDir {
			label = "rootfs 目录"
		}
		return "", "", 0, fmt.Errorf("%s不可用: %v\n  来源是 ext4 磁盘或解包好的 rootfs 目录；"+
			"已经启动过的实例用 abox -n %s enter 进入", label, serr, orPlaceholder(alias))
	}
	switch {
	case st.IsDir():
		kind = inst.SrcDir
	case rootfsDir != "":
		return "", "", 0, fmt.Errorf("%s 不是目录：-r 只接受解包好的 rootfs 目录，磁盘镜像用 -i 或直接写位置参数", abs)
	}
	return abs, kind, consumed, nil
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

func startInstance(name, source, kind, mode string, shares []string, shell string, dns []string, waitFor time.Duration) error {
	if err := requireRoot(); err != nil {
		return err
	}
	if err := checkSource(source, kind); err != nil {
		return err
	}
	if owner, _ := sourceOwner(source); owner != "" && owner != name {
		return fmt.Errorf("%s 已被实例 %q 使用（同一个来源不能被两个实例同时挂进去）；"+
			"先 abox stop -n %s，或复制一份", sourceLabel(kind), owner, owner)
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
				fmt.Fprintf(os.Stderr, "abox: 别名 %s 已停止但还留着挂载或 loop 绑定，先回收\n", name)
			}
			if err := daemon.Cleanup(old); err != nil {
				return fmt.Errorf("回收残留状态失败：%w", err)
			}
		}
	}
	if kind == inst.SrcImage {
		if err := preflightLoop(source); err != nil {
			return err
		}
	}
	parsed := make([]inst.Share, 0, len(shares))
	for _, s := range shares {
		share, err := inst.ParseShare(s)
		if err != nil {
			return err
		}
		if _, serr := os.Stat(share.Host); serr != nil {
			return fmt.Errorf("共享目录 %s 不可用: %w", share.Host, serr)
		}
		parsed = append(parsed, share)
	}
	if err := inst.EnsureHome(); err != nil {
		return err
	}
	// 镜像模式挂到实例目录下的 rootfs/；目录模式直接原地 chroot，不新建挂载点。
	mount := source
	if kind == inst.SrcImage {
		mount = inst.RootfsDir(name)
		if err := os.MkdirAll(mount, 0o755); err != nil {
			return err
		}
	}
	m := &inst.Meta{
		Name: name, Image: source, Source: kind, Shell: shell, Net: mode, Shares: parsed, DNS: dns,
		Mount: mount, State: inst.StateStarting, CreatedAt: time.Now(), Home: inst.Home(),
	}
	if err := m.Save(); err != nil {
		return err
	}
	fmt.Printf("启动实例 %s（%s %s，网络 %s）\n", name, sourceLabel(kind), source, netLabel(mode))
	if len(dns) > 0 && mode == inst.NetShared {
		fmt.Printf("  上游 DNS   %s\n", strings.Join(dns, ", "))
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
	return nil
}

// loopProbe 是对 loopdev.Probe 的间接引用，单元测试里可以替换成假结论。
var loopProbe = loopdev.Probe

// preflightLoop 在真正动手挂载之前先分析本机的 loop 设备。
//
// 原厂 Android 上 loop 常被 APEX 全部占满，与其让守护进程把 128 个节点试完再回一句
// 「device or resource busy」，不如当场说清楚：没有可用 loop 就走 rootfs 目录模式。
func preflightLoop(image string) error {
	st := loopProbe(image)
	if !st.Usable() {
		return st.Unavailable()
	}
	if st.Free == 0 && st.Total > 0 {
		what := "启动时会用 LOOP_CTL_ADD 申请新设备"
		if st.Zombies > 0 {
			what = fmt.Sprintf("启动时会先回收 %d 个绑着已消失文件的设备，再用 LOOP_CTL_ADD 申请新设备", st.Zombies)
		}
		hint(fmt.Sprintf("%d 个 loop 设备当前全部被占用，%s", st.Total, what))
	}
	return nil
}

// checkSource 按来源类型做启动前检查。
//
// 目录模式跳过 ext4/loop 相关的一切：这条路线的价值恰恰在于
// loop 设备被 APEX 占满、或内核没有 ext4 的机器也能跑发行版。
func checkSource(source, kind string) error {
	if kind == inst.SrcDir {
		if !img.DirLooksPopulated(source) {
			return fmt.Errorf("%s 里不像装了发行版（找不到 /bin/sh、/etc/os-release、/usr/bin）；"+
				"先把 rootfs 解包进去，例如 tar -xpf rootfs.tar.gz -C %s", source, source)
		}
		if fs := fsName(source); fs == "fuse" || fs == "sdcardfs" {
			return fmt.Errorf("%s 在 %s 上：这类文件系统不支持 chroot 需要的权限与设备节点，"+
				"请把 rootfs 放到 /data 之类的真实存储上（sdcard 目录可以用 -s 共享进容器）", source, fs)
		}
		return nil
	}
	if !img.HasFS(source) {
		return fmt.Errorf("%s 里没有文件系统：先 abox img mkfs %s，再 abox img rootfs", source, source)
	}
	if !img.LooksPopulated(source) {
		return fmt.Errorf("%s 是块空盘：先 abox img rootfs <rootfs目录或压缩包> %s -o .", source, source)
	}
	return nil
}

func sourceLabel(kind string) string {
	if kind == inst.SrcDir {
		return "rootfs 目录"
	}
	return "磁盘"
}

// printStarted 打印启动结果与三条最常用命令。
func printStarted(m *inst.Meta) {
	fmt.Printf("实例 %s 已就绪\n", m.Name)
	if m.FromDir() {
		fmt.Printf("  rootfs    %s（目录模式，改动直接落在这个目录里）\n", m.Image)
	} else {
		fmt.Printf("  挂载点    %s\n", m.Mount)
	}
	if m.LoopDev != "" {
		fmt.Printf("  块设备    %s\n", m.LoopDev)
	}
	if m.Net == inst.NetShared {
		fmt.Printf("  DNS       共享 Android 网络栈；容器里没有可用 nameserver 时补 /etc/resolv.conf\n")
	}
	if len(m.Shares) > 0 {
		fmt.Printf("  共享目录  %s\n", shareLine(m.Shares))
	}
	fmt.Printf("  会话进程  pid=%d  日志 %s\n", m.HolderPid, inst.Dir(m.Name))
	if m.DegradeNote != "" {
		fmt.Printf("  退让      %s\n", m.DegradeNote)
	}
	fmt.Println()
	fmt.Printf("  abox -n %s enter         # 进 shell 提示符\n", m.Name)
	fmt.Printf("  abox -n %s exec=uname -a # 执行命令\n", m.Name)
	fmt.Printf("  abox stop -n %s          # 停止并回收\n", m.Name)
	if m.Net == inst.NetNone {
		fmt.Println()
		fmt.Println("  提示：省略 --net 时容器在独立 netns 里只有 lo（出不去）。")
		fmt.Println("        要上网就加 --net 共享 Android 网络栈；网络隔离（mode=nwic）已移除。")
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

// sourceOwner 找出正在使用该来源（磁盘或 rootfs 目录）的其它别名。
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
