package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"abox/internal/inst"
	"abox/internal/vm"

	"github.com/spf13/cobra"
)

// newVMCmd 组装 `abox vm`：QEMU 虚拟机的整套生命周期。
//
// 与容器那套命令分开成组：虚拟机不碰命名空间也不碰挂载，它只是一个用户态进程，
// 状态在 vms/ 而不是 instances/，混进容器的 ps/stop 里只会让人分不清在管什么。
func newVMCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "vm",
		Short: "QEMU 虚拟机（无 GUI 的标准 Linux）",
		Long: `用 QEMU 跑一台无 GUI 的标准 Linux 虚拟机。

与容器（abox start）的区别：容器共享 Android 的内核，虚拟机里是一整套独立的
内核 + 发行版，可以跑容器跑不了的东西（不同的内核版本、systemd、完整的网络栈）。

网络是独立的：虚拟机有自己的网络栈（QEMU 用户态网络，10.0.2.0/24），
宿主与局域网只能通过 -p 映射的端口访问虚拟机内部的服务。
映射默认只绑 127.0.0.1，加 --lan 才绑 0.0.0.0 对局域网开放。

需要设备上装有 QEMU 运行时（App 的「虚拟机」页安装，或 make qemu 交叉编译后
推到 /data/local/abox/qemu）；abox vm env 看当前状态。`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(
		newVMEnvCmd(),
		newVMStartCmd(),
		newVMCreateCmd(),
		newVMStopCmd(),
		newVMPsCmd(),
		newVMStatusCmd(),
		newVMConsoleCmd(),
		newVMResizeCmd(),
		newVMSeedCmd(),
		newVMEditCmd(),
		newVMDiskCmd(),
	)
	return cmd
}

// vmRow 是 ps/status 的机器面输出：字段恒英文，App 直接按它渲染。
type vmRow struct {
	Name      string       `json:"name"`
	State     string       `json:"state"`
	Arch      string       `json:"arch"`
	Accel     string       `json:"accel"`
	Image     string       `json:"image"`
	Format    string       `json:"format"`
	ISO       string       `json:"iso,omitempty"`
	MemMB     int          `json:"mem_mb"`
	CPUs      int          `json:"cpus"`
	Ports     []vm.PortMap `json:"ports,omitempty"`
	LAN       bool         `json:"lan"`
	VNC       bool         `json:"vnc"`
	VNCPort   int          `json:"vnc_port,omitempty"`
	Machine   string       `json:"machine,omitempty"`
	NIC       string       `json:"nic,omitempty"`
	Sound     string       `json:"sound,omitempty"`
	Share     string       `json:"share,omitempty"`
	Tablet    bool         `json:"tablet,omitempty"`
	Pid       int          `json:"pid"`
	CreatedAt time.Time    `json:"created_at"`
	LastError string       `json:"last_error,omitempty"`
}

func rowOf(m *vm.Meta) vmRow {
	return vmRow{
		Name: m.Name, State: m.StateOf(), Arch: m.Arch, Accel: m.Accel,
		Image: m.Image, Format: m.Format, ISO: m.ISO, MemMB: m.MemMB, CPUs: m.CPUs,
		Ports: m.Ports, LAN: m.LAN, VNC: m.VNC, VNCPort: m.VNCPort(), Pid: m.Pid, CreatedAt: m.CreatedAt,
		Machine: m.Machine, NIC: m.NIC, Sound: m.Sound, Share: m.Share, Tablet: m.Tablet,
		LastError: m.LastError,
	}
}

// newVMEnvCmd 报告设备上的 QEMU 运行时。
func newVMEnvCmd() *cobra.Command {
	var jsonOut bool
	cmd := &cobra.Command{
		Use:   "env",
		Short: "查看设备上的 QEMU 运行时",
		Long: `报告 QEMU 运行时装在哪、支持哪些客户机架构、能不能硬件加速。

没有运行时也照样给结论（found=false），界面靠它决定要不要提示安装。`,
		Args: cobra.NoArgs,
		Example: `  abox vm env
  abox vm env -j`,
		RunE: func(cmd *cobra.Command, args []string) error {
			rt, err := vm.FindRuntime()
			kvm := vm.KVM()
			avf := vm.ProbePKVMAVF()
			host := vm.HostArch()
			info := map[string]any{
				"found":      err == nil,
				"host_arch":  host,
				"kvm":        kvm,
				"pkvm_avf":   avf,
				"default":    defaultArch(nil, kvm, host),
				"qemu_error": "",
			}
			if err != nil {
				info["qemu_error"] = err.Error()
			} else {
				info["root"] = rt.Root
				info["data_dir"] = rt.DataDir
				info["version"] = rt.Version()
				info["arches"] = rt.Arches()
				info["virtfs"] = rt.HasVirtfs()
				info["default"] = defaultArch(rt, kvm, host)
			}
			if jsonOut {
				data, _ := json.MarshalIndent(info, "", "  ")
				fmt.Println(string(data))
				return nil
			}
			if err != nil {
				fmt.Println(err.Error())
				return &exitError{code: 1}
			}
			fmt.Printf("运行时    %s\n", rt.Root)
			fmt.Printf("版本      %s\n", rt.Version())
			fmt.Printf("客户机    %s\n", strings.Join(rt.Arches(), ", "))
			fmt.Printf("硬件加速  %v（宿主 %s）\n", kvm, host)
			fmt.Printf("目录共享  %v（virtio-9p）\n", rt.HasVirtfs())
			avfText := "不支持"
			if avf.Supported {
				avfText = "支持"
			}
			if avf.Detail != "" {
				avfText += "（" + avf.Detail + "）"
			}
			fmt.Printf("pKVM+AVF  %s\n", avfText)
			return nil
		},
	}
	cmd.Flags().BoolVarP(&jsonOut, "json", "j", false, "输出 JSON")
	return cmd
}

// defaultArch 是「镜像名认不出架构」时的兜底：有 KVM 就跑宿主架构（原生速度），
// 否则跑 x86_64（标准镜像最好找）。
func defaultArch(rt *vm.Runtime, kvm bool, host string) string {
	if rt != nil {
		if kvm && rt.Bin(host) != "" {
			return host
		}
		if rt.Bin(vm.ArchX86_64) != "" {
			return vm.ArchX86_64
		}
		for _, a := range rt.Arches() {
			return a
		}
	}
	if kvm {
		return host
	}
	return vm.ArchX86_64
}

// newVMStartCmd 启动一台虚拟机。
func newVMStartCmd() *cobra.Command {
	var (
		name     string
		image    string
		iso      string
		arch     string
		memMB    int
		cpus     int
		ports    []string
		lan      bool
		vnc      bool
		machine  string
		nic      string
		sound    string
		share    string
		tablet   bool
		kernel   string
		initrd   string
		append_  string
		rootPass string
		sshKey   string
		waitFor  time.Duration
	)
	cmd := &cobra.Command{
		Use:   "start -n <别名> -i <磁盘镜像>",
		Short: "启动一台虚拟机",
		Long: `用磁盘镜像启动一台无 GUI 的虚拟机，串口控制台与 QMP 控制通道落在状态目录里。

架构默认从镜像文件名认（aarch64/arm64、x86_64/amd64）；认不出来时，
有硬件加速就跑宿主架构，否则跑 x86_64。--arch 可以明确指定。

-p 把宿主端口映射到虚拟机内部端口（宿主端口:客户机端口[:tcp|udp]，可重复），
这是访问虚拟机里服务的唯一入口；默认只绑 127.0.0.1，--lan 才绑 0.0.0.0。`,
		Args: cobra.NoArgs,
		Example: `  abox vm start -n alpine -i /data/local/Abox/Images/alpine-x86_64.qcow2
  abox vm start -n debian -i /data/local/Abox/Images/debian-amd64.qcow2 -p 2222:22 -p 8080:80
  abox vm start -n web -i disk.qcow2 -p 8080:80 --lan --mem 2048 --cpu 4`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if name == "" {
				return fmt.Errorf("必须用 -n 指定别名，例如 abox vm start -i <镜像> -n alpine")
			}
			if err := inst.ValidateName(name); err != nil {
				return err
			}
			if image == "" {
				return fmt.Errorf("必须用 -i 指定磁盘镜像（qcow2 或 raw）")
			}
			abs, err := filepath.Abs(image)
			if err != nil {
				return err
			}
			if st, serr := os.Stat(abs); serr != nil || st.IsDir() {
				return fmt.Errorf("磁盘镜像 %s 不可用: %v", abs, serr)
			}
			if iso != "" {
				iso, err = filepath.Abs(iso)
				if err != nil {
					return err
				}
				if st, serr := os.Stat(iso); serr != nil || st.IsDir() {
					return fmt.Errorf("安装 ISO %s 不可用: %v", iso, serr)
				}
			}
			rt, err := vm.FindRuntime()
			if err != nil {
				return err
			}
			kvm := vm.KVM()
			host := vm.HostArch()
			// 旧登记里记着导入/创建时定下的架构：镜像文件名探测不出来时沿用登记值，
			// 否则 alpine.qcow2 这种无架构标识的镜像会被 fallback 成 x86_64，
			// aarch64 镜像用 x86_64 模拟器跑就会卡在启动画面。
			oldArch := ""
			if old, lerr := vm.Load(name); lerr == nil {
				oldArch = old.Arch
			}
			chosen := arch
			if chosen == "" || chosen == "auto" {
				// 安装 ISO 的架构说了算：aarch64 的 ISO 挂进 x86_64 客户机只会起不来。
				chosen = ""
				if iso != "" {
					chosen = vm.DetectArch(iso, "")
				}
				if chosen == "" {
					fallback := defaultArch(rt, kvm, host)
					// 探测不出来、但登记里已经有架构时，用登记值而不是宿主的默认值
					if oldArch == vm.ArchX86_64 || oldArch == vm.ArchAArch64 {
						fallback = oldArch
					}
					chosen = vm.DetectArch(abs, fallback)
				}
			}
			if chosen != vm.ArchX86_64 && chosen != vm.ArchAArch64 {
				return fmt.Errorf("--arch 只能是 x86_64 或 aarch64，收到 %q", arch)
			}
			format, err := vm.DetectFormat(abs)
			if err != nil {
				return err
			}
			// 注入盘是裸 ext4、没有引导器：镜像旁边有 vmlinuz/initramfs 就自动直连引导，
			// 否则 BIOS/UEFI 只会报 "not a bootable disk"。装了 ISO 时以光盘为准。
			if kernel == "" && iso == "" {
				if k, i := vm.BootSidecars(abs); k != "" {
					kernel = k
					if initrd == "" {
						initrd = i
					}
					if append_ == "" {
						append_ = vm.DefaultBootAppend
					}
					fmt.Printf("  引导      直接内核 %s\n", filepath.Base(k))
				}
			}
			// aarch64 的很多安装 ISO 只把控制台留在串口（没有 console=tty0），
			// 固件引导后 VNC 只会看到 QEMU 的 "Display output is not active."。
			// 从 ISO 提取内核/initramfs 直接引导，补上 tty0，VNC 才有安装器画面。
			if iso != "" && chosen == vm.ArchAArch64 && kernel == "" {
				if k, i, ap, xerr := vm.ExtractISOBoot(iso, vm.Dir(name)); xerr != nil {
					fmt.Printf("  引导      ISO 内核提取失败（%v），按固件引导\n", xerr)
				} else {
					kernel, initrd, append_ = k, i, ap
					fmt.Printf("  引导      从 ISO 提取内核直连（console=tty0，VNC 可见）\n")
				}
			}
			parsed, err := vm.ParsePorts(ports)
			if err != nil {
				return err
			}
			mach, err := vm.NormalizeMachine(chosen, machine)
			if err != nil {
				return err
			}
			nicModel, err := vm.NormalizeNIC(nic)
			if err != nil {
				return err
			}
			snd, err := vm.NormalizeSound(sound)
			if err != nil {
				return err
			}
			shareAbs, err := vm.NormalizeShare(share)
			if err != nil {
				return err
			}
			if shareAbs != "" && !rt.HasVirtfs() {
				return fmt.Errorf("当前 QEMU 运行时没有 virtio-9p，无法共享目录：到 App 的「状态」页重装运行时")
			}
			if nicModel == "none" && len(parsed) > 0 {
				return fmt.Errorf("--nic none 与端口映射冲突：没有网卡，映射的端口进不去")
			}
			// 旧登记里可能记着种子盘与安装 ISO：再启动时不该把 root 密码或安装盘弄丢。
			oldSeed := ""
			if old, lerr := vm.Load(name); lerr == nil {
				if old.Running() {
					return fmt.Errorf("别名 %q 的虚拟机已在运行（pid=%d）；先 abox vm stop -n %s",
						name, old.Pid, name)
				}
				oldSeed = old.Seed
				if iso == "" && old.ISO != "" {
					if _, serr := os.Stat(old.ISO); serr == nil {
						iso = old.ISO
					}
				}
			}
			// 光盘安装必须看得到画面（boot menu 与安装器都在视频控制台），有 ISO 时自动开 VNC。
			if iso != "" && !vnc {
				vnc = true
			}
			if err := vm.EnsureHome(); err != nil {
				return err
			}
			display := 0
			if vnc {
				display = vm.NextVNCDisplay()
			}
			// aarch64 的官方云镜像都是 UEFI 引导：运行时里带了 edk2 就自动挂上。
			bios := ""
			if chosen == vm.ArchAArch64 && kernel == "" {
				p := filepath.Join(rt.DataDir, "edk2-aarch64-code.fd")
				if _, serr := os.Stat(p); serr == nil {
					bios = p
				}
			}
			seed := ""
			if rootPass != "" || sshKey != "" {
				if rootPass == "" {
					return fmt.Errorf("--ssh-key 需要同时给 --root-password：云镜像默认锁着 root，没密码时公钥也进不去")
				}
				seed, err = writeSeedFor(name, rootPass, sshKey)
				if err != nil {
					return err
				}
			} else if oldSeed != "" {
				if _, serr := os.Stat(oldSeed); serr == nil {
					seed = oldSeed
				}
			}
			m := &vm.Meta{
				Name: name, Image: abs, Format: format, Arch: chosen,
				Accel: vm.AccelFor(chosen, kvm), MemMB: memMB, CPUs: cpus,
				Ports: parsed, LAN: lan, VNC: vnc, VNCDisplay: display, ISO: iso, Seed: seed, BIOS: bios, Kernel: kernel, Initrd: initrd, Append: append_,
				Machine: mach, NIC: nicModel, Sound: snd, Share: shareAbs, Tablet: tablet,
				State: vm.StateRunning, CreatedAt: time.Now(), Home: inst.Home(),
			}
			fmt.Printf("启动虚拟机 %s（%s / %s，镜像 %s）\n", name, m.Arch, m.Accel, abs)
			dev := fmt.Sprintf("芯片组 %s / 网卡 %s / 声卡 %s", mach, nicModel, snd)
			if tablet || vnc {
				dev += " / USB 平板"
			}
			fmt.Printf("  设备      %s\n", dev)
			if shareAbs != "" {
				fmt.Printf("  共享      %s（客户机挂载标签 %s）\n", shareAbs, vm.ShareMountTag)
			}
			if iso != "" {
				fmt.Printf("  安装盘   %s（从光盘引导，装好后用 abox vm edit --clear-iso 收回）\n", iso)
			}
			if seed != "" {
				fmt.Printf("  种子盘   %s（cloud-init 第一次开机设置 root 密码）\n", seed)
			}
			if vnc {
				fmt.Printf("  VNC      0.0.0.0:%d（局域网全局可访问，App 卡片显示 IP:端口）\n", 5900+display)
			}
			if len(parsed) > 0 {
				bind := "127.0.0.1"
				if lan {
					bind = "0.0.0.0"
				}
				fmt.Printf("  端口映射 %s（绑 %s）\n", vm.PortLine(parsed), bind)
			}
			if err := requireRoot(); err != nil {
				return err
			}
			if err := vm.Start(m, rt, waitFor); err != nil {
				return err
			}
			fmt.Printf("虚拟机 %s 已就绪（pid=%d）\n", name, m.Pid)
			fmt.Println()
			fmt.Printf("  abox vm console -n %s   # 接串口控制台（Ctrl-] 脱离）\n", name)
			fmt.Printf("  abox vm stop -n %s      # 停止\n", name)
			fmt.Printf("  日志 %s\n", vm.LogPath(name))
			return nil
		},
	}
	cmd.Flags().StringVarP(&name, "name", "n", "", "虚拟机别名（唯一标识）")
	cmd.Flags().StringVarP(&image, "image", "i", "", "磁盘镜像文件（qcow2 或 raw）")
	cmd.Flags().StringVar(&iso, "iso", "", "安装 ISO（挂光驱并从光盘引导；留空 = 从磁盘引导）")
	cmd.Flags().StringVar(&arch, "arch", "auto", "客户机架构：auto / x86_64 / aarch64")
	cmd.Flags().IntVar(&memMB, "mem", 1024, "内存（MB）")
	cmd.Flags().IntVar(&cpus, "cpu", 2, "虚拟 CPU 数")
	cmd.Flags().StringArrayVarP(&ports, "port", "p", nil,
		"端口映射 宿主端口:客户机端口[:tcp|udp]，可重复")
	cmd.Flags().BoolVar(&lan, "lan", false, "映射端口绑 0.0.0.0（默认只绑 127.0.0.1）")
	cmd.Flags().BoolVar(&vnc, "vnc", false, "开 VNC 桌面（127.0.0.1:5900+N，App 自带客户端）")
	cmd.Flags().StringVar(&machine, "machine", "auto", "芯片组：auto / q35 / pc / virt")
	cmd.Flags().StringVar(&nic, "nic", "auto", "网卡：auto / virtio / e1000 / e1000e / rtl8139 / none")
	cmd.Flags().StringVar(&sound, "sound", "none", "声卡：none / hda / ac97 / virtio")
	cmd.Flags().StringVar(&share, "share", "", "通过 virtio-9p 共享给客户机的目录（挂载标签 hostshare）")
	cmd.Flags().BoolVar(&tablet, "tablet", true, "挂 usb-tablet 绝对坐标指针（--tablet=false 关闭）")
	cmd.Flags().StringVar(&rootPass, "root-password", "",
		"设置 root 密码（生成 cloud-init 种子盘，官方云镜像第一次开机生效）")
	cmd.Flags().StringVar(&sshKey, "ssh-key", "",
		"SSH 公钥文件，追加到种子盘里 root 的 authorized_keys（需同时给 --root-password）")
	cmd.Flags().StringVar(&kernel, "kernel", "", "直接引导用的内核镜像（可选）")
	cmd.Flags().StringVar(&initrd, "initrd", "", "直接引导用的 initramfs（可选）")
	cmd.Flags().StringVar(&append_, "append", "", "直接引导的内核命令行（可选）")
	cmd.Flags().DurationVar(&waitFor, "wait", 60*time.Second, "等待 QEMU 就绪的上限")
	return cmd
}

// newVMStopCmd 停止虚拟机。
func newVMStopCmd() *cobra.Command {
	var (
		name        string
		force       bool
		forget      bool
		deleteImage bool
		waitFor     time.Duration
	)
	cmd := &cobra.Command{
		Use:   "stop -n <别名>",
		Short: "停止虚拟机",
		Long: `停止虚拟机并回收它的 socket 与进程。

默认先走 QMP 让 QEMU 自己收尾，不行再按进程归属发 SIGTERM / SIGKILL；
--force 跳过 QMP 直接杀。

--delete-image 与 --forget 一起用：连磁盘镜像一起删（与容器的「彻底删除」对齐——
只删 abox 自己管理目录下的镜像，且镜像还被别的虚拟机登记使用时拒绝）。

停止后**保留登记**：别名和配置留在 abox vm ps -a 里，随时 abox vm start -n <别名>
一键再启动（种子盘、端口映射都还在）。要连登记和种子/日志一起删掉就加 --forget
（镜像文件本身不动）。`,
		Args: cobra.NoArgs,
		Example: `  abox vm stop -n alpine             # 停止，登记保留
  abox vm stop -n alpine --force     # 跳过 QMP 直接杀
  abox vm stop -n alpine --forget    # 连登记一起删除（镜像不删）
  abox vm stop -n alpine --forget --delete-image   # 彻底删除（连镜像）`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if name == "" {
				return fmt.Errorf("必须用 -n 指定别名（abox vm ps 看有哪些虚拟机）")
			}
			m, err := vm.Load(name)
			if err != nil {
				return err
			}
			if err := requireRoot(); err != nil {
				return err
			}
			if deleteImage {
				// 先校验再动手：校验失败时虚拟机与登记都保持原样，用户还能继续用
				if !forget {
					return fmt.Errorf("--delete-image 需要同时给 --forget")
				}
				if err := vm.CheckImageDeletable(m.Name, m.Image); err != nil {
					return err
				}
			}
			if m.Running() {
				if err := vm.Stop(m, force, waitFor); err != nil {
					return err
				}
				fmt.Printf("虚拟机 %s 已停止\n", name)
			} else {
				fmt.Printf("虚拟机 %s 没有在运行\n", name)
			}
			// 登记里的状态必须落回 stopped：默认保留登记时要靠它显示「已停止」，
			// 还写着 running 的话 ps 会把一个已经停掉的条目当成「残留」。
			m.State = vm.StateStopped
			m.Pid = 0
			if err := m.Save(); err != nil {
				return err
			}
			if forget {
				if err := m.Delete(); err != nil {
					return err
				}
				if deleteImage {
					if err := os.Remove(m.Image); err != nil && !os.IsNotExist(err) {
						return fmt.Errorf("登记已删除，但镜像 %s 没删掉: %w", m.Image, err)
					}
					fmt.Printf("  已彻底删除：登记、种子/日志与镜像 %s\n", m.Image)
					return nil
				}
				fmt.Printf("  已删除登记与种子/日志（镜像文件没动）：%s\n", name)
				return nil
			}
			fmt.Printf("  登记保留：abox vm ps -a 可见；再启动：abox vm start -n %s（配置沿用）\n", name)
			return nil
		},
	}
	cmd.Flags().StringVarP(&name, "name", "n", "", "虚拟机别名")
	cmd.Flags().BoolVar(&force, "force", false, "跳过 QMP，直接强制结束进程")
	cmd.Flags().BoolVar(&forget, "forget", false, "连登记与种子/日志一起删除（镜像文件不动）")
	cmd.Flags().BoolVar(&deleteImage, "delete-image", false, "配合 --forget：连镜像文件一起删（仅限 abox 管理目录，且未被其它虚拟机使用）")
	cmd.Flags().DurationVar(&waitFor, "wait", 15*time.Second, "等待优雅停止的上限")
	return cmd
}

// newVMPsCmd 列出虚拟机。
func newVMPsCmd() *cobra.Command {
	var (
		jsonOut bool
		showAll bool
	)
	cmd := &cobra.Command{
		Use:     "ps",
		Aliases: []string{"ls", "list"},
		Short:   "列出虚拟机与运行状态",
		Args:    cobra.NoArgs,
		Example: `  abox vm ps
  abox vm ps -a      # 也显示已停止但保留登记的
  abox vm ps -j`,
		RunE: func(cmd *cobra.Command, args []string) error {
			list, err := vm.List()
			if err != nil {
				return err
			}
			rows := make([]vmRow, 0, len(list))
			hidden := 0
			for _, m := range list {
				if m.StateOf() == vm.StateStopped && !showAll {
					hidden++
					continue
				}
				rows = append(rows, rowOf(m))
			}
			if jsonOut {
				data, _ := json.MarshalIndent(rows, "", "  ")
				fmt.Println(string(data))
				return nil
			}
			if len(rows) == 0 {
				if hidden > 0 {
					fmt.Printf("没有在运行的虚拟机（另有 %d 个保留登记的停止条目：abox vm ps -a）\n", hidden)
					return nil
				}
				fmt.Println("还没有虚拟机。启动一台：abox vm start -i <磁盘镜像> -n <别名>")
				return nil
			}
			w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "别名\t状态\t架构\t加速\t内存\tCPU\t端口映射\t镜像")
			for _, r := range rows {
				ports := "-"
				if len(r.Ports) > 0 {
					ports = vm.PortLine(r.Ports)
				}
				fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%dM\t%d\t%s\t%s\n",
					r.Name, r.State, r.Arch, r.Accel, r.MemMB, r.CPUs, ports, shorten(r.Image, 34))
			}
			_ = w.Flush()
			return nil
		},
	}
	cmd.Flags().BoolVarP(&jsonOut, "json", "j", false, "输出 JSON")
	cmd.Flags().BoolVarP(&showAll, "all", "a", false, "也显示已停止但保留登记的虚拟机")
	return cmd
}

// newVMStatusCmd 单个虚拟机的详情。
func newVMStatusCmd() *cobra.Command {
	var (
		name    string
		jsonOut bool
	)
	cmd := &cobra.Command{
		Use:   "status -n <别名>",
		Short: "查看虚拟机详情",
		Args:  cobra.NoArgs,
		Example: `  abox vm status -n alpine
  abox vm status -n alpine -j`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if name == "" {
				return fmt.Errorf("必须用 -n 指定别名")
			}
			m, err := vm.Load(name)
			if err != nil {
				return err
			}
			state := m.StateOf()
			// QMP 在线才问运行状态：进程不在时去连 socket 只会白等超时。
			guest := ""
			if state == vm.StateRunning {
				if path, perr := vm.QMPSock(name); perr == nil {
					if c, derr := vm.DialQMP(path, 3*time.Second); derr == nil {
						if st, qerr := c.QueryStatus(); qerr == nil {
							guest = st.Status
						}
						_ = c.Close()
					}
				}
			}
			if jsonOut {
				data, _ := json.MarshalIndent(map[string]any{
					"meta": rowOf(m), "state": state, "guest_status": guest,
				}, "", "  ")
				fmt.Println(string(data))
				return nil
			}
			fmt.Printf("别名      %s\n", m.Name)
			fmt.Printf("状态      %s\n", state)
			if guest != "" {
				fmt.Printf("客户机    %s\n", guest)
			}
			fmt.Printf("架构      %s（%s）\n", m.Arch, m.Accel)
			fmt.Printf("镜像      %s（%s）\n", m.Image, m.Format)
			if m.ISO != "" {
				fmt.Printf("安装盘    %s（从光盘引导）\n", m.ISO)
			}
			fmt.Printf("资源      %d MB / %d CPU\n", m.MemMB, m.CPUs)
			mach, _ := vm.NormalizeMachine(m.Arch, m.Machine)
			nic, _ := vm.NormalizeNIC(m.NIC)
			snd, _ := vm.NormalizeSound(m.Sound)
			dev := fmt.Sprintf("%s / 网卡 %s / 声卡 %s", mach, nic, snd)
			if m.Tablet {
				dev += " / USB 平板"
			}
			fmt.Printf("设备      %s\n", dev)
			if m.Share != "" {
				fmt.Printf("共享      %s（挂载标签 %s）\n", m.Share, vm.ShareMountTag)
			}
			if len(m.Ports) > 0 {
				bind := "127.0.0.1"
				if m.LAN {
					bind = "0.0.0.0"
				}
				fmt.Printf("端口映射  %s（绑 %s）\n", vm.PortLine(m.Ports), bind)
			}
			if m.VNC {
				fmt.Printf("VNC       127.0.0.1:%d\n", m.VNCPort())
			}
			fmt.Printf("进程      pid=%d\n", m.Pid)
			fmt.Printf("目录      %s\n", vm.Dir(name))
			if m.LastError != "" {
				fmt.Printf("上次失败  %s\n", m.LastError)
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&name, "name", "n", "", "虚拟机别名")
	cmd.Flags().BoolVarP(&jsonOut, "json", "j", false, "输出 JSON")
	return cmd
}

// newVMConsoleCmd 接串口控制台。
func newVMConsoleCmd() *cobra.Command {
	var name string
	cmd := &cobra.Command{
		Use:   "console -n <别名>",
		Short: "接虚拟机的串口控制台",
		Long: `把当前终端接到虚拟机的串口控制台（8250/PL011，客户机里的 ttyS0/ttyAMA0）上，行为与 virsh console 一致。

Ctrl-] 脱离控制台回到 abox，虚拟机继续跑；Ctrl-C 会原样送给虚拟机。
同一时刻只有一个客户端能占用控制台。终端网格尺寸由 abox vm resize 实时推送（virtio-console 的尺寸通道）。`,
		Args:    cobra.NoArgs,
		Example: `  abox vm console -n alpine`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if name == "" {
				return fmt.Errorf("必须用 -n 指定别名")
			}
			return vm.AttachConsole(name)
		},
	}
	cmd.Flags().StringVarP(&name, "name", "n", "", "虚拟机别名")
	return cmd
}

// newVMResizeCmd 把终端网格尺寸实时推给虚拟机的控制台。
func newVMResizeCmd() *cobra.Command {
	var (
		name string
		cols int
		rows int
	)
	cmd := &cobra.Command{
		Use:   "resize -n <别名> --cols N --rows M",
		Short: "调整虚拟机控制台的终端网格尺寸",
		Long: `把 App 终端的网格尺寸实时告诉虚拟机（virtio-console 的 VIRTIO_CONSOLE_F_SIZE）。

客户机的 virtio_console 驱动收到新尺寸后对 tty 发 TIOCSWINSZ，
前台进程组收到 SIGWINCH，vim 等程序按新网格重绘——转屏、键盘弹出不再错位。`,
		Args:    cobra.NoArgs,
		Example: `  abox vm resize -n alpine --cols 80 --rows 24`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if name == "" {
				return fmt.Errorf("必须用 -n 指定别名")
			}
			if cols < 1 || rows < 1 {
				return fmt.Errorf("--cols 与 --rows 至少要 1")
			}
			return vm.ResizeConsole(name, cols, rows)
		},
	}
	cmd.Flags().StringVarP(&name, "name", "n", "", "虚拟机别名")
	cmd.Flags().IntVar(&cols, "cols", 0, "终端列数")
	cmd.Flags().IntVar(&rows, "rows", 0, "终端行数")
	return cmd
}

// writeSeedFor 为某个虚拟机生成 NoCloud 种子盘（CIDATA ISO）并返回路径。
func writeSeedFor(name, password, keyFile string) (string, error) {
	key := ""
	if keyFile != "" {
		b, err := os.ReadFile(keyFile)
		if err != nil {
			return "", fmt.Errorf("读 SSH 公钥 %s 失败: %w", keyFile, err)
		}
		key = strings.TrimSpace(string(b))
	}
	path := filepath.Join(vm.Dir(name), "seed.iso")
	if err := vm.WriteSeed(path, vm.SeedOptions{Hostname: name, RootPassword: password, SSHKey: key}); err != nil {
		return "", err
	}
	return path, nil
}

// newVMSeedCmd 单独生成种子盘：想在别处（PC 上、或其他工具）复用同一份 cloud-init 配置时用。
func newVMSeedCmd() *cobra.Command {
	var (
		out      string
		hostname string
		rootPass string
		sshKey   string
	)
	cmd := &cobra.Command{
		Use:   "seed -o <输出.iso>",
		Short: "生成 cloud-init 的 NoCloud 种子盘（CIDATA）",
		Long: `生成一个卷标为 cidata 的 ISO，里面是 cloud-init 的 user-data / meta-data。

官方云镜像（Alpine / Debian 的 cloud 镜像）靠它设置 root 密码、SSH 公钥；
把生成的盘作为第二块盘挂给虚拟机（abox vm start --root-password 会自动做这件事）。
注意：cloud-init 只在第一次开机时执行种子。`,
		Args: cobra.NoArgs,
		Example: `  abox vm seed -o /data/local/Abox/Images/seed.iso --hostname alpine --root-password 'my-pass'
  abox vm seed -o seed.iso --hostname debian --root-password pw --ssh-key ~/.ssh/id_ed25519.pub`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if out == "" {
				return fmt.Errorf("必须用 -o 指定输出文件（例如 -o seed.iso）")
			}
			if rootPass == "" {
				return fmt.Errorf("必须给 --root-password：云镜像默认锁着 root，没有密码就登录不了")
			}
			key := ""
			if sshKey != "" {
				b, err := os.ReadFile(sshKey)
				if err != nil {
					return fmt.Errorf("读 SSH 公钥 %s 失败: %w", sshKey, err)
				}
				key = strings.TrimSpace(string(b))
			}
			if hostname == "" {
				hostname = "abox-vm"
			}
			if err := vm.WriteSeed(out, vm.SeedOptions{Hostname: hostname, RootPassword: rootPass, SSHKey: key}); err != nil {
				return err
			}
			fmt.Printf("种子盘已生成 %s（卷标 cidata；cloud-init 第一次开机生效）\n", out)
			return nil
		},
	}
	cmd.Flags().StringVarP(&out, "out", "o", "", "输出 ISO 路径")
	cmd.Flags().StringVar(&hostname, "hostname", "", "写进 meta-data 的主机名")
	cmd.Flags().StringVar(&rootPass, "root-password", "", "root 密码（必填）")
	cmd.Flags().StringVar(&sshKey, "ssh-key", "", "SSH 公钥文件，追加到 root 的 authorized_keys")
	return cmd
}

// newVMEditCmd 修改一台虚拟机的配置；运行中的虚拟机下次启动生效。
func newVMEditCmd() *cobra.Command {
	var (
		name       string
		memMB      int
		cpus       int
		arch       string
		image      string
		iso        string
		clearISO   bool
		ports      []string
		clearPorts bool
		lan        bool
		vnc        bool
		machine    string
		nic        string
		sound      string
		share      string
		clearShare bool
		tablet     bool
	)
	cmd := &cobra.Command{
		Use:   "edit -n <别名> [配置项...]",
		Short: "修改虚拟机配置（运行中的下次启动生效）",
		Long: `修改已登记虚拟机的内存、CPU、架构、镜像、端口映射与局域网开关。

只改传入的项；端口映射用 -p 整体替换，要清空就加 --clear-ports。
正在运行的虚拟机不会被重启，改动在下次 abox vm start 时生效。`,
		Args: cobra.NoArgs,
		Example: `  abox vm edit -n alpine --mem 2048 --cpu 4
  abox vm edit -n alpine -p 2222:22 -p 8080:80
  abox vm edit -n alpine --clear-ports
  abox vm edit -n alpine --lan            # 映射端口对局域网开放
  abox vm edit -n alpine --lan=false      # 收回成仅本机`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if name == "" {
				return fmt.Errorf("必须用 -n 指定别名")
			}
			m, err := vm.Load(name)
			if err != nil {
				return err
			}
			f := cmd.Flags()
			if clearISO && f.Changed("iso") {
				return fmt.Errorf("--iso 与 --clear-iso 不能同时用")
			}
			if clearShare && f.Changed("share") {
				return fmt.Errorf("--share 与 --clear-share 不能同时用")
			}
			var changes []string
			if f.Changed("mem") {
				if memMB < 64 {
					return fmt.Errorf("内存至少 64 MB")
				}
				m.MemMB = memMB
				changes = append(changes, fmt.Sprintf("内存 %d MB", memMB))
			}
			if f.Changed("cpu") {
				if cpus < 1 || cpus > 64 {
					return fmt.Errorf("CPU 数量需要在 1-64 之间")
				}
				m.CPUs = cpus
				changes = append(changes, fmt.Sprintf("CPU %d", cpus))
			}
			if f.Changed("arch") {
				if arch != vm.ArchX86_64 && arch != vm.ArchAArch64 {
					return fmt.Errorf("--arch 只能是 x86_64 或 aarch64")
				}
				m.Arch = arch
				m.Accel = vm.AccelFor(arch, vm.KVM())
				changes = append(changes, "架构 "+arch)
			}
			if f.Changed("image") {
				abs, aerr := filepath.Abs(image)
				if aerr != nil {
					return aerr
				}
				if st, serr := os.Stat(abs); serr != nil || st.IsDir() {
					return fmt.Errorf("磁盘镜像 %s 不可用: %v", abs, serr)
				}
				format, ferr := vm.DetectFormat(abs)
				if ferr != nil {
					return ferr
				}
				m.Image = abs
				m.Format = format
				changes = append(changes, "镜像 "+abs)
			}
			if clearISO {
				m.ISO = ""
				changes = append(changes, "已收回安装 ISO（下次从磁盘引导）")
			} else if f.Changed("iso") {
				abs, aerr := filepath.Abs(iso)
				if aerr != nil {
					return aerr
				}
				if st, serr := os.Stat(abs); serr != nil || st.IsDir() {
					return fmt.Errorf("安装 ISO %s 不可用: %v", abs, serr)
				}
				m.ISO = abs
				// 光盘安装要看得到画面；没显式关 VNC 时顺手打开。
				if !f.Changed("vnc") {
					m.VNC = true
				}
				changes = append(changes, "安装 ISO "+abs)
			}
			if clearPorts {
				m.Ports = nil
				changes = append(changes, "清空端口映射")
			} else if f.Changed("port") {
				parsed, perr := vm.ParsePorts(ports)
				if perr != nil {
					return perr
				}
				m.Ports = parsed
				changes = append(changes, "端口映射 "+vm.PortLine(parsed))
			}
			if f.Changed("vnc") {
				m.VNC = vnc
				if vnc {
					changes = append(changes, "VNC 桌面已开启")
				} else {
					changes = append(changes, "VNC 桌面已关闭")
				}
			}
			if f.Changed("lan") {
				m.LAN = lan
				if lan {
					changes = append(changes, "映射端口对局域网开放")
				} else {
					changes = append(changes, "映射端口仅本机")
				}
			}
			if f.Changed("machine") {
				mm, merr := vm.NormalizeMachine(m.Arch, machine)
				if merr != nil {
					return merr
				}
				m.Machine = mm
				changes = append(changes, "芯片组 "+mm)
			}
			if f.Changed("nic") {
				nn, nerr := vm.NormalizeNIC(nic)
				if nerr != nil {
					return nerr
				}
				m.NIC = nn
				changes = append(changes, "网卡 "+nn)
			}
			if f.Changed("sound") {
				ss, serr := vm.NormalizeSound(sound)
				if serr != nil {
					return serr
				}
				m.Sound = ss
				changes = append(changes, "声卡 "+ss)
			}
			if clearShare {
				m.Share = ""
				changes = append(changes, "已取消目录共享")
			} else if f.Changed("share") {
				sh, serr := vm.NormalizeShare(share)
				if serr != nil {
					return serr
				}
				m.Share = sh
				changes = append(changes, "共享目录 "+sh)
			}
			if f.Changed("tablet") {
				m.Tablet = tablet
				if tablet {
					changes = append(changes, "USB 平板已开启")
				} else {
					changes = append(changes, "USB 平板已关闭")
				}
			}
			// 架构换了之后旧的 q35/virt 可能不再适用：回到当前架构的默认芯片组。
			if mm, merr := vm.NormalizeMachine(m.Arch, m.Machine); merr != nil {
				mm, _ = vm.NormalizeMachine(m.Arch, "")
				m.Machine = mm
			}
			if nn, nerr := vm.NormalizeNIC(m.NIC); nerr == nil {
				m.NIC = nn
			}
			if ss, serr := vm.NormalizeSound(m.Sound); serr == nil {
				m.Sound = ss
			}
			if m.NIC == "none" && len(m.Ports) > 0 {
				return fmt.Errorf("网卡为 none 时不能有端口映射：先 --clear-ports，或换一块网卡")
			}
			if len(changes) == 0 {
				return fmt.Errorf("没有要修改的项：用 --mem/--cpu/--arch/--image/--iso/--clear-iso/-p/--clear-ports/--lan/--vnc/--machine/--nic/--sound/--share/--tablet")
			}
			if err := m.Save(); err != nil {
				return err
			}
			fmt.Printf("虚拟机 %s 已更新：%s\n", name, strings.Join(changes, "，"))
			if m.Running() {
				fmt.Println("  正在运行：以上改动在下次启动时生效（abox vm stop -n " + name + " 后重新 start）")
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&name, "name", "n", "", "虚拟机别名")
	cmd.Flags().IntVar(&memMB, "mem", 0, "内存（MB）")
	cmd.Flags().IntVar(&cpus, "cpu", 0, "虚拟 CPU 数")
	cmd.Flags().StringVar(&arch, "arch", "", "客户机架构：x86_64 / aarch64")
	cmd.Flags().StringVar(&image, "image", "", "磁盘镜像路径")
	cmd.Flags().StringVar(&iso, "iso", "", "安装 ISO（挂光驱并从光盘引导）")
	cmd.Flags().BoolVar(&clearISO, "clear-iso", false, "收回安装 ISO（系统已装好，改从磁盘引导）")
	cmd.Flags().StringArrayVarP(&ports, "port", "p", nil, "端口映射 宿主端口:客户机端口[:tcp|udp]，整体替换")
	cmd.Flags().BoolVar(&clearPorts, "clear-ports", false, "清空端口映射")
	cmd.Flags().BoolVar(&lan, "lan", false, "映射端口绑 0.0.0.0（--lan=false 收回成仅本机）")
	cmd.Flags().BoolVar(&vnc, "vnc", false, "开/关 VNC 桌面（--vnc=false 关闭）")
	cmd.Flags().StringVar(&machine, "machine", "", "芯片组：q35 / pc / virt")
	cmd.Flags().StringVar(&nic, "nic", "", "网卡：virtio / e1000 / e1000e / rtl8139 / none")
	cmd.Flags().StringVar(&sound, "sound", "", "声卡：none / hda / ac97 / virtio")
	cmd.Flags().StringVar(&share, "share", "", "通过 virtio-9p 共享给客户机的目录")
	cmd.Flags().BoolVar(&clearShare, "clear-share", false, "取消目录共享")
	cmd.Flags().BoolVar(&tablet, "tablet", false, "挂 usb-tablet 绝对坐标指针（--tablet=false 关闭）")
	return cmd
}

// newVMDiskCmd 磁盘工具：创建、扩容、格式化、查看。
func newVMDiskCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "disk",
		Short: "磁盘工具：创建 qcow2/raw、扩容、格式化、查看",
		Long: `直接对镜像文件操作，不需要 loop 挂载：

  create  新建镜像（qcow2 或 raw），可同时 ext4 格式化并注入 rootfs
  resize  扩容（只增不减），可选连文件系统一起扩
  format  格式化已有 raw 镜像（可注入 rootfs）
  info    查看容量与文件系统信息

rootfs 注入在格式化时完成（mke2fs -d），来源可以是目录或
tar/tar.gz/tar.xz/tar.zst 包。需要运行时里带 e2fsprogs（新版 QEMU 运行时自带）。`,
		Args: cobra.NoArgs,
	}
	cmd.AddCommand(newVMDiskCreateCmd(), newVMDiskResizeCmd(), newVMDiskFormatCmd(), newVMDiskInfoCmd(), newVMDiskBootCmd())
	return cmd
}

func diskLogger() func(string, ...any) {
	return func(f string, a ...any) {
		text := strings.TrimSpace(fmt.Sprintf(f, a...))
		if text != "" {
			fmt.Println("  " + text)
		}
	}
}

func newVMDiskCreateCmd() *cobra.Command {
	var (
		out, size, format, fs, label, rootfs string
		progress                             bool
	)
	cmd := &cobra.Command{
		Use:   "create -o <镜像> --size <大小>",
		Short: "新建镜像（可选 ext4 格式化 + rootfs 注入）",
		Args:  cobra.NoArgs,
		Example: `  abox vm disk create -o /data/local/Abox/Images/data.qcow2 --size 4G
  abox vm disk create -o root.qcow2 --size 8G --fs ext4 --rootfs /data/local/Abox/Rootfs/alpine
  abox vm disk create -o root.qcow2 --size 8G --fs ext4 --rootfs alpine-minirootfs.tar.gz --label alpine`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if out == "" || size == "" {
				return fmt.Errorf("需要 -o 输出文件与 --size 大小（例子：--size 4G）")
			}
			n, err := vm.ParseSize(size)
			if err != nil {
				return err
			}
			rt, err := vm.FindRuntime()
			if err != nil {
				return err
			}
			if err := requireRoot(); err != nil {
				return err
			}
			o := vm.DiskCreateOptions{
				Path: out, Size: n, Format: format, FS: fs, Label: label, Rootfs: rootfs,
				Logf: diskLogger(),
			}
			if progress {
				o.Stage = func(stage string) { fmt.Printf("ABOX_STAGE=%s\n", stage) }
			}
			if err := vm.CreateDisk(rt, o); err != nil {
				return err
			}
			printDiskInfo(rt, out)
			return nil
		},
	}
	cmd.Flags().StringVarP(&out, "out", "o", "", "输出镜像路径")
	cmd.Flags().StringVar(&size, "size", "", "容量（例子：4G、512M；不写单位按 MiB）")
	cmd.Flags().StringVar(&format, "format", "qcow2", "磁盘格式：qcow2 / raw")
	cmd.Flags().StringVar(&fs, "fs", "", "同时格式化为 ext4（留空 = 裸磁盘）")
	cmd.Flags().StringVar(&label, "label", "", "文件系统卷标")
	cmd.Flags().StringVar(&rootfs, "rootfs", "", "rootfs 目录或压缩包（需要 --fs ext4）")
	cmd.Flags().BoolVar(&progress, "progress", false, "输出 ABOX_STAGE=… 阶段行（给 App 画进度用）")
	return cmd
}

func newVMDiskResizeCmd() *cobra.Command {
	var (
		size   string
		growFS bool
	)
	cmd := &cobra.Command{
		Use:   "resize <镜像> --size <大小>",
		Short: "扩容镜像（只增不减）",
		Long: `扩容镜像的虚拟容量；--grow-fs（默认开）会连 ext4 文件系统一起扩。

qcow2 扩文件系统要先转成 raw 再转回来，过程中需要约两倍镜像大小的临时空间，
并且要求这块镜像当前没有被运行中的虚拟机使用。`,
		Args: cobra.ExactArgs(1),
		Example: `  abox vm disk resize /data/local/Abox/Images/alpine.qcow2 --size 16G
  abox vm disk resize data.raw --size 8G --grow-fs=false   # 只扩容量，不动文件系统`,
		RunE: func(cmd *cobra.Command, args []string) error {
			n, err := vm.ParseSize(size)
			if err != nil {
				return err
			}
			rt, err := vm.FindRuntime()
			if err != nil {
				return err
			}
			if err := requireRoot(); err != nil {
				return err
			}
			if err := vm.ResizeDisk(rt, args[0], n, growFS, diskLogger()); err != nil {
				return err
			}
			printDiskInfo(rt, args[0])
			return nil
		},
	}
	cmd.Flags().StringVar(&size, "size", "", "目标容量（必须大于当前）")
	cmd.Flags().BoolVar(&growFS, "grow-fs", true, "连文件系统一起扩容（--grow-fs=false 只扩容量）")
	return cmd
}

func newVMDiskFormatCmd() *cobra.Command {
	var (
		fs, label, rootfs string
	)
	cmd := &cobra.Command{
		Use:   "format <镜像>",
		Short: "格式化已有 raw 镜像（可选 rootfs 注入）",
		Args:  cobra.ExactArgs(1),
		Example: `  abox vm disk format data.raw
  abox vm disk format rootfs.raw --fs ext4 --rootfs /data/local/Abox/Rootfs/alpine --label alpine`,
		RunE: func(cmd *cobra.Command, args []string) error {
			rt, err := vm.FindRuntime()
			if err != nil {
				return err
			}
			if err := requireRoot(); err != nil {
				return err
			}
			if err := vm.FormatDisk(rt, args[0], fs, label, rootfs, diskLogger()); err != nil {
				return err
			}
			printDiskInfo(rt, args[0])
			return nil
		},
	}
	cmd.Flags().StringVar(&fs, "fs", "ext4", "文件系统（目前只支持 ext4）")
	cmd.Flags().StringVar(&label, "label", "", "文件系统卷标")
	cmd.Flags().StringVar(&rootfs, "rootfs", "", "rootfs 目录或压缩包")
	return cmd
}

func newVMDiskInfoCmd() *cobra.Command {
	var jsonOut bool
	cmd := &cobra.Command{
		Use:   "info <镜像>",
		Short: "查看镜像容量与文件系统信息",
		Args:  cobra.ExactArgs(1),
		Example: `  abox vm disk info /data/local/Abox/Images/alpine.qcow2
  abox vm disk info data.raw -j`,
		RunE: func(cmd *cobra.Command, args []string) error {
			rt, err := vm.FindRuntime()
			if err != nil {
				return err
			}
			info, err := vm.ReadDiskInfo(rt, args[0])
			if err != nil {
				return err
			}
			if jsonOut {
				data, _ := json.MarshalIndent(info, "", "  ")
				fmt.Println(string(data))
				return nil
			}
			printDiskInfoValue(info)
			return nil
		},
	}
	cmd.Flags().BoolVarP(&jsonOut, "json", "j", false, "输出 JSON")
	return cmd
}

func printDiskInfo(rt *vm.Runtime, path string) {
	info, err := vm.ReadDiskInfo(rt, path)
	if err != nil {
		return
	}
	printDiskInfoValue(info)
}

func printDiskInfoValue(info vm.DiskInfo) {
	fmt.Printf("镜像      %s\n", info.Path)
	fmt.Printf("格式      %s，虚拟容量 %d MiB（实际占用 %d MiB）\n",
		info.Format, info.VirtualSize>>20, info.ActualSize>>20)
	if info.FS != "" {
		label := info.Label
		if label == "" {
			label = "-"
		}
		fmt.Printf("文件系统  %s，卷标 %s\n", info.FS, label)
		if info.Blocks > 0 && info.FreeBlocks > 0 {
			fmt.Printf("空间      %d MiB 总量，%d MiB 可用\n",
				(info.Blocks*info.BlockSize)>>20, (info.FreeBlocks*info.BlockSize)>>20)
		}
	}
}

// newVMCreateCmd 只建立方案（登记），不启动虚拟机。
func newVMCreateCmd() *cobra.Command {
	var (
		name     string
		image    string
		iso      string
		size     string
		arch     string
		memMB    int
		cpus     int
		ports    []string
		lan      bool
		vnc      bool
		machine  string
		nic      string
		sound    string
		share    string
		tablet   bool
		rootPass string
		sshKey   string
	)
	cmd := &cobra.Command{
		Use:   "create -n <别名> --size <容量>",
		Short: "只建立虚拟机方案，不启动",
		Long: `把别名、磁盘、资源、端口映射等写进登记（状态 stopped），之后随时
abox vm start -n <别名> 一键启动；App 的「新建虚拟机」走的就是这条路径。

只给 --size 时自动新建 <Images>/<别名>.qcow2 当这块虚拟机的磁盘；
再配合 --iso 挂标准 Linux 安装光盘：第一次启动从光盘安装，装完
abox vm edit --clear-iso 收回光盘、从磁盘引导。同名 qcow2 已存在时直接沿用，
不再覆盖——已有系统的磁盘不需要 --iso。用 -i 可以明确指定别的镜像路径。`,
		Args: cobra.NoArgs,
		Example: `  abox vm create -n debian --size 8G --iso /data/local/Abox/Images/debian-12.iso -p 2222:22
  abox vm create -n alpine -i /data/local/Abox/Images/alpine-x86_64.qcow2 -p 2222:22
  abox vm create -n web --size 16G --mem 2048 --cpu 4 -p 8080:80 --lan --vnc`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if name == "" {
				return fmt.Errorf("必须用 -n 指定别名")
			}
			if err := inst.ValidateName(name); err != nil {
				return err
			}
			if image == "" && size == "" {
				return fmt.Errorf("需要 --size 指定磁盘容量（例子：--size 8G），或用 -i 指向已有镜像")
			}
			if image == "" {
				// 只给容量：磁盘落点由别名决定；同名 qcow2 已存在时直接沿用（里面可能已装好系统）。
				image = filepath.Join(vm.DefaultImagesDir(), name+".qcow2")
			}
			abs, err := filepath.Abs(image)
			if err != nil {
				return err
			}
			if old, lerr := vm.Load(name); lerr == nil {
				return fmt.Errorf("别名 %q 已有登记（%s）；先 abox vm stop -n %s --forget 再建",
					name, old.StateOf(), name)
			}
			if iso != "" {
				iso, err = filepath.Abs(iso)
				if err != nil {
					return err
				}
				if st, serr := os.Stat(iso); serr != nil || st.IsDir() {
					return fmt.Errorf("安装 ISO %s 不可用: %v", iso, serr)
				}
			}
			// 参数先校验完再落盘建盘：坏的端口映射不该留下一个孤儿镜像。
			parsed, err := vm.ParsePorts(ports)
			if err != nil {
				return err
			}
			rt, _ := vm.FindRuntime()
			format := "qcow2"
			if st, serr := os.Stat(abs); serr != nil || st.IsDir() {
				// 新装系统的标准流程：先建一块空白磁盘，再挂安装 ISO 启动。
				if size == "" {
					return fmt.Errorf("磁盘镜像 %s 不存在：用 --size 8G 新建一块空白磁盘，或 -i 指向已有镜像", abs)
				}
				n, perr := vm.ParseSize(size)
				if perr != nil {
					return perr
				}
				if rt == nil {
					return fmt.Errorf("新建磁盘需要 QEMU 运行时（App 的「状态」页安装）")
				}
				if err := requireRoot(); err != nil {
					return err
				}
				if err := vm.CreateDisk(rt, vm.DiskCreateOptions{
					Path: abs, Size: n, Format: "qcow2", Logf: diskLogger(),
				}); err != nil {
					return err
				}
				fmt.Printf("  磁盘      已新建空白盘 %s（%s）\n", abs, size)
			} else {
				format, err = vm.DetectFormat(abs)
				if err != nil {
					return err
				}
			}
			kvm := vm.KVM()
			host := vm.HostArch()
			chosen := arch
			if chosen == "" || chosen == "auto" {
				// 安装 ISO 的架构优先：ISO 与客户机架构不匹配时根本装不起来。
				chosen = ""
				if iso != "" {
					chosen = vm.DetectArch(iso, "")
				}
				if chosen == "" {
					chosen = vm.DetectArch(abs, defaultArch(rt, kvm, host))
				}
			}
			if chosen != vm.ArchX86_64 && chosen != vm.ArchAArch64 {
				return fmt.Errorf("--arch 只能是 x86_64 或 aarch64")
			}
			mach, err := vm.NormalizeMachine(chosen, machine)
			if err != nil {
				return err
			}
			nicModel, err := vm.NormalizeNIC(nic)
			if err != nil {
				return err
			}
			snd, err := vm.NormalizeSound(sound)
			if err != nil {
				return err
			}
			shareAbs, err := vm.NormalizeShare(share)
			if err != nil {
				return err
			}
			if shareAbs != "" && !rt.HasVirtfs() {
				return fmt.Errorf("当前 QEMU 运行时没有 virtio-9p，无法共享目录：到 App 的「状态」页重装运行时")
			}
			if nicModel == "none" && len(parsed) > 0 {
				return fmt.Errorf("--nic none 与端口映射冲突：没有网卡，映射的端口进不去")
			}
			// 光盘安装要看得到 boot menu 与安装器画面。
			if iso != "" {
				vnc = true
			}
			if err := vm.EnsureHome(); err != nil {
				return err
			}
			seed := ""
			if rootPass != "" || sshKey != "" {
				if rootPass == "" {
					return fmt.Errorf("--ssh-key 需要同时给 --root-password")
				}
				seed, err = writeSeedFor(name, rootPass, sshKey)
				if err != nil {
					return err
				}
			}
			m := &vm.Meta{
				Name: name, Image: abs, Format: format, Arch: chosen,
				Accel: vm.AccelFor(chosen, kvm), MemMB: memMB, CPUs: cpus,
				Ports: parsed, LAN: lan, VNC: vnc, ISO: iso, Seed: seed,
				Machine: mach, NIC: nicModel, Sound: snd, Share: shareAbs, Tablet: tablet,
				State: vm.StateStopped, CreatedAt: time.Now(), Home: inst.Home(),
			}
			if err := m.Save(); err != nil {
				return err
			}
			fmt.Printf("已建立虚拟机方案 %s（%s / %s）\n", name, chosen, vm.AccelFor(chosen, kvm))
			dev := fmt.Sprintf("芯片组 %s / 网卡 %s / 声卡 %s", mach, nicModel, snd)
			if tablet || vnc {
				dev += " / USB 平板"
			}
			fmt.Printf("  设备      %s\n", dev)
			if shareAbs != "" {
				fmt.Printf("  共享      %s（客户机挂载标签 %s）\n", shareAbs, vm.ShareMountTag)
			}
			if iso != "" {
				fmt.Printf("  安装盘   %s（第一次启动从光盘安装，装好后 abox vm edit -n %s --clear-iso）\n", iso, name)
			}
			if vnc {
				fmt.Println("  VNC 将在启动时分配端口（默认 5900）")
			}
			fmt.Printf("  启动：abox vm start -n %s\n", name)
			return nil
		},
	}
	cmd.Flags().StringVarP(&name, "name", "n", "", "虚拟机别名")
	cmd.Flags().StringVarP(&image, "image", "i", "", "磁盘镜像文件（留空则按别名自动建 <Images>/<别名>.qcow2）")
	cmd.Flags().StringVar(&iso, "iso", "", "安装 ISO（挂光驱并从光盘引导）")
	cmd.Flags().StringVar(&size, "size", "", "磁盘容量（例子：8G；镜像已存在时忽略）")
	cmd.Flags().StringVar(&arch, "arch", "auto", "客户机架构：auto / x86_64 / aarch64")
	cmd.Flags().IntVar(&memMB, "mem", 1024, "内存（MB）")
	cmd.Flags().IntVar(&cpus, "cpu", 2, "虚拟 CPU 数")
	cmd.Flags().StringArrayVarP(&ports, "port", "p", nil, "端口映射 宿主端口:客户机端口[:tcp|udp]，可重复")
	cmd.Flags().BoolVar(&lan, "lan", false, "映射端口绑 0.0.0.0（VNC 也随之绑 0.0.0.0）")
	cmd.Flags().BoolVar(&vnc, "vnc", false, "启动时开 VNC 桌面")
	cmd.Flags().StringVar(&machine, "machine", "auto", "芯片组：auto / q35 / pc / virt")
	cmd.Flags().StringVar(&nic, "nic", "auto", "网卡：auto / virtio / e1000 / e1000e / rtl8139 / none")
	cmd.Flags().StringVar(&sound, "sound", "none", "声卡：none / hda / ac97 / virtio")
	cmd.Flags().StringVar(&share, "share", "", "通过 virtio-9p 共享给客户机的目录（挂载标签 hostshare）")
	cmd.Flags().BoolVar(&tablet, "tablet", true, "挂 usb-tablet 绝对坐标指针（--tablet=false 关闭）")
	cmd.Flags().StringVar(&rootPass, "root-password", "", "root 密码（生成 cloud-init 种子盘）")
	cmd.Flags().StringVar(&sshKey, "ssh-key", "", "SSH 公钥文件（需同时给 --root-password）")
	return cmd
}

// newVMDiskBootCmd 从一张可引导的云镜像里提取内核，让注入盘可以直连引导。
func newVMDiskBootCmd() *cobra.Command {
	var from string
	cmd := &cobra.Command{
		Use:   "boot <注入盘> --from <云镜像>",
		Short: "从云镜像提取内核，让注入盘可以直连引导",
		Long: `从一张可引导的云镜像（同一发行版、同一架构）的 /boot 里取出内核与 initramfs，
放到注入盘旁边（<注入盘>.vmlinuz / <注入盘>.initramfs）。

之后 abox vm start 看到这两个文件就自动用 -kernel/-initrd 直接引导
（root=/dev/vda；注入盘本身是裸 ext4，没有分区表和引导器，BIOS 引导不了）。`,
		Args:    cobra.ExactArgs(1),
		Example: `  abox vm disk boot /data/local/Abox/Images/root.qcow2 --from /data/local/Abox/Images/alpine-x86_64.qcow2`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if from == "" {
				return fmt.Errorf("需要 --from 指定一张可引导的云镜像（内核与 initramfs 从它的 /boot 里取）")
			}
			abs, err := filepath.Abs(args[0])
			if err != nil {
				return err
			}
			rt, err := vm.FindRuntime()
			if err != nil {
				return err
			}
			if err := requireRoot(); err != nil {
				return err
			}
			kernel, initrd, err := vm.ExtractBootFromImage(rt, abs, from, diskLogger())
			if err != nil {
				return err
			}
			fmt.Printf("已就绪：\n  内核   %s\n  initrd %s\n", kernel, initrd)
			fmt.Printf("  直接启动：abox vm start -n <别名> -i %s\n", abs)
			return nil
		},
	}
	cmd.Flags().StringVar(&from, "from", "", "可引导的云镜像路径（提供 /boot 里的内核与 initramfs）")
	return cmd
}
