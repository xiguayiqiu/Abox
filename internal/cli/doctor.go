package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"abox/internal/daemon"
	"abox/internal/img"
	"abox/internal/inst"
	"abox/internal/mnt"
	"abox/internal/netcfg"
	"abox/internal/vm"

	"github.com/spf13/cobra"
	"golang.org/x/sys/unix"
)

// newDoctorCmd 自检当前环境能不能跑 abox，把失败原因说清楚。
func newDoctorCmd() *cobra.Command {
	var (
		source  string
		jsonOut bool
	)
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "自检运行环境（命名空间、SELinux、rootfs 目录、网络工具、状态目录）",
		Long: `逐项检查 abox 依赖的内核与系统条件，给出可执行的下一步。

启动失败、或者换一台设备不确定能不能用时先跑这个：
  abox doctor                       # 只看通用条件
  abox doctor -r /data/adb/abox/alpine-rootfs # 连这个 rootfs 目录一起检查
  abox doctor -j                    # JSON，给外部程序用

输出在终端下按级别着色（通过绿 / 警告黄 / 不通过红 / 建议暗色）；
管道、重定向与 -j 始终是纯文本。ABOX_COLOR=0 强制关闭，=1 强制开启。`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			r := runDoctor(source)
			if jsonOut {
				data, _ := json.MarshalIndent(r, "", "  ")
				fmt.Println(string(data))
				return nil
			}
			printDoctor(r)
			return nil
		},
	}
	cmd.Flags().StringVarP(&source, "rootfs", "r", "", "顺带检查这个 rootfs 目录")
	cmd.Flags().BoolVarP(&jsonOut, "json", "j", false, "输出 JSON")
	return cmd
}

// check 是一条自检结果。
type check struct {
	Level string `json:"level"` // ok / warn / fail
	Name  string `json:"name"`
	Info  string `json:"info,omitempty"`
	Fix   string `json:"fix,omitempty"`
	// Need 是内核命名空间检查项的需求分类：required / ignorable / unused。
	Need string `json:"need,omitempty"`
}

// doctorReport 是完整自检结果。
type doctorReport struct {
	Version string  `json:"version"`
	Checks  []check `json:"checks"`
	Fail    int     `json:"fail"`
	Warn    int     `json:"warn"`
	// Namespaces 是全部 Linux 内核命名空间的探测与需求分类（结构化和 App 共用）。
	Namespaces []daemon.NSStatus `json:"namespaces,omitempty"`
	// CgroupIsolation 是基于 cgroup 归属 + seccomp user_notif 的进程隔离探测结果。
	CgroupIsolation *daemon.CgroupIsolationStatus `json:"cgroup_isolation,omitempty"`
	// PKVMAVF 是设备对 Android pKVM + AVF 虚拟化能力的探测结果。
	PKVMAVF *vm.PKVMAVFStatus `json:"pkvm_avf,omitempty"`
}

func (r *doctorReport) add(level, name, info, fix string) {
	r.Checks = append(r.Checks, check{Level: level, Name: name, Info: info, Fix: fix})
	switch level {
	case "fail":
		r.Fail++
	case "warn":
		r.Warn++
	}
}

// addNS 追加一条带需求分类的命名空间检查项。
func (r *doctorReport) addNS(level, name, info, fix, need string) {
	r.add(level, name, info, fix)
	r.Checks[len(r.Checks)-1].Need = need
}

func runDoctor(source string) *doctorReport {
	r := &doctorReport{Version: Version}
	r.add("ok", "abox", fmt.Sprintf("%s，状态目录 %s", Version, inst.Home()), "")
	r.addKernelInfo()
	r.addNamespaces()
	r.addProcessIsolation()
	r.addPKVMAVF()
	r.addRoot()
	r.addHome()
	r.addNet()
	r.addInstances()
	if source != "" {
		r.addSource(source)
	}
	return r
}

// addNamespaces 逐项确认这台机器允许 abox 新建哪些命名空间。
//
// 探测靠 fork 一个 __nsprobe 子进程：unshare 由 Go 在 exec 之前调用，
// 探针起不来就说明这个空间被内核或 SELinux 拒了。「启动容器会话进程失败」
// 的根因基本都在这一行里。
func (r *doctorReport) addNamespaces() {
	if unix.Geteuid() != 0 {
		// 非 root 时八项都会 EPERM，报八行反而看不出重点，直接说明要提权。
		r.add("warn", "命名空间", "当前不是 root，无法探测（unshare 一律 EPERM）",
			"用 su 或 sudo 执行 abox doctor 才能看到真实结论；启动实例本来也需要 root")
		return
	}
	list := daemon.ProbeNamespaces()
	r.Namespaces = list
	var missing, missingRequired []string
	for _, st := range list {
		need := daemon.NSNeedText(st.Need)
		if st.OK {
			r.addNS("ok", "命名空间 "+st.Key, need+"｜"+st.Label+" 可用（"+st.Meaning+"）", "", st.Need)
			continue
		}
		missing = append(missing, st.Key)
		switch st.Need {
		case daemon.NSNeedRequired:
			missingRequired = append(missingRequired, st.Key)
			r.addNS("fail", "命名空间 "+st.Key, need+"｜"+st.Label+" 建不起来："+st.Err, nsFix(st.Key), st.Need)
		case daemon.NSNeedIgnorable:
			r.addNS("warn", "命名空间 "+st.Key, need+"｜"+st.Label+" 建不起来："+st.Err, nsFix(st.Key), st.Need)
		default:
			r.addNS("warn", "命名空间 "+st.Key,
				need+"｜"+st.Label+" 建不起来（abox 不使用，不影响运行）："+st.Err, "", st.Need)
		}
	}
	// 总览：Linux 内核命名空间全部支持就是最佳情况；缺项按需求档位区分后果。
	if len(missing) == 0 {
		r.add("ok", "内核空间",
			fmt.Sprintf("Linux 内核命名空间全部支持（最佳情况）：%d/%d", len(list), len(list)), "")
	} else {
		level := "warn"
		if len(missingRequired) > 0 {
			level = "fail"
		}
		r.add(level, "内核空间",
			fmt.Sprintf("支持 %d/%d，缺少：%s（需要项缺失才阻止运行；可忽略项自动退让，不需要项无影响）",
				len(list)-len(missing), len(list), strings.Join(missing, "/")), "")
	}
	if len(missingRequired) > 0 {
		r.add("fail", "启动能力", "这些启动实例必需的命名空间不可用: "+strings.Join(missingRequired, ", "),
			"abox start 会在拉起容器会话进程时报错；按上面的逐项建议处理后再试")
	}
}

// addProcessIsolation 探测 cgroup + seccomp user_notif 能否启用跨组进程操作拦截。
// 不可用时只是软退让（保持原有行为），不阻止实例启动，所以只给 warn。
func (r *doctorReport) addProcessIsolation() {
	if unix.Geteuid() != 0 {
		r.add("warn", "进程隔离", "当前不是 root，无法探测 cgroup + seccomp user_notif（启动实例时需要 root）",
			"用 su 或 sudo 执行 abox doctor")
		return
	}
	r.addProcessIsolationRow(daemon.ProbeCgroupIsolation())
}

// addProcessIsolationRow 把探测结果写成一条自检项。
//
// 单独拆出来是为了能直接测各档文案：设备支持 / 设备支持但路径受限 / 设备不支持，
// 三档的说法不能混（「未启用」会被读成这台机器没有这个能力）。
func (r *doctorReport) addProcessIsolationRow(st daemon.CgroupIsolationStatus) {
	r.CgroupIsolation = &st
	if st.Ready && st.InheritedSeccomp {
		// 设备能做，这条路径用不上： warn 提醒路径受限，别报成「设备没有这个能力」。
		r.add("warn", "进程隔离",
			"设备支持（cgroup（"+st.Path+"）+ seccomp user_notif）：跨 cgroup 的 kill/tkill/tgkill/"+
				"ptrace/process_vm/pidfd_open/调度/优先级/资源限制会被拒绝；但当前进程继承了 "+
				"Android 应用级 seccomp 过滤器链，这条路径启动的实例不会激活这层拦截"+
				"（跨 cgroup 的操作仍不会被拦截），从 adb / root 终端 / 开机服务启动才有",
			"cgroup 归组、内存/CPU 限额与残留回收在所有启动路径都生效；"+
				"要跨 cgroup 的拦截就用 adb / root 终端 / 开机服务这类干净起点启动实例")
		return
	}
	if st.Ready {
		r.add("ok", "进程隔离",
			"cgroup（"+st.Path+"）+ seccomp user_notif 可用：容器能看见 Android 进程，"+
				"但跨 cgroup 的 kill/tkill/tgkill/ptrace/process_vm/pidfd_open/调度/优先级/资源限制会被拒绝", "")
		return
	}
	info := "进程隔离会退让为原有行为（不影响容器启动）"
	fix := "确认 /sys/fs/cgroup 可写且内核支持 seccomp user_notif（含 CONTINUE）；" +
		"缺失时容器仍可运行，只是跨 cgroup 的进程操作不会被拦截"
	if st.ContinueProbe == "blocked" {
		// 探针被打断说明「测不出来」，不能报成设备没有这一层。
		info = "设备能力未能确认：CONTINUE 探针被 SIGSYS 打断（多半是继承了 Android 应用级 seccomp 过滤器链）"
		fix = "从 adb / root 终端 / 开机服务这类干净起点再跑一次检测，就能确认设备到底支不支持"
	}
	if st.Detail != "" {
		info += "：" + st.Detail
	}
	r.add("warn", "进程隔离", info, fix)
}

// addPKVMAVF 探测设备是否支持 Android 的 pKVM + AVF 受保护虚拟机。
// 这是安卓侧虚拟化能力，缺失不影响 abox 容器与 QEMU，所以只给 info。
func (r *doctorReport) addPKVMAVF() {
	st := vm.ProbePKVMAVF()
	r.PKVMAVF = &st
	if st.Supported {
		r.add("ok", "pKVM + AVF", "支持："+st.Detail, "")
		return
	}
	info := "不支持（Android 虚拟化能力，不影响容器与 QEMU）："
	if st.Detail != "" {
		info += st.Detail
	}
	r.add("info", "pKVM + AVF", info,
		"需要设备引导层声明 hypervisor VM 与受保护 VM、内核提供可打开的 /dev/kvm，并安装 com.android.virt（AVF）；缺失通常由硬件/内核/ROM 决定")
}

// nsFix 是每个命名空间被拒时的下一步。
func nsFix(key string) string {
	switch key {
	case "mount":
		return "确认已经 su 进 root 域（getenforce=Enforcing 时 shell 域不允许 unshare）；" +
			"或在 Magisk/APatch/KernelSU 里给这个 shell 放行"
	case "net":
		return "内核没编 CONFIG_NET_NS 或被策略拒绝：无网络模式（只有 lo）建不起来，" +
			"改用共享 Android 网络启动：abox start -r <rootfs 目录> -n <别名> -net"
	case "ipc":
		return "内核没编 CONFIG_IPC_NS：不影响启动，abox 会自动退让，容器与 Android 共享 System V IPC"
	case "uts":
		return "内核没编 CONFIG_UTS_NS：不影响启动，abox 会自动退让，容器与 Android 共享主机名"
	case "cgroup":
		return "内核没编 CONFIG_CGROUP_NS 或被策略拒绝：不影响启动，abox 会自动退让，" +
			"容器与 Android 共享 cgroup 视图（不启用 CLONE_NEWCGROUP）"
	default:
		return ""
	}
}

func (r *doctorReport) addKernelInfo() {
	var u unix.Utsname
	if err := unix.Uname(&u); err != nil {
		r.add("warn", "内核", "读取 uname 失败: "+err.Error(), "")
		return
	}
	rel := unix.ByteSliceToString(u.Release[:])
	machine := unix.ByteSliceToString(u.Machine[:])
	r.add("ok", "内核", rel+" / "+machine, "")
	out, err := exec.Command("uname", "-a").Output()
	if err == nil {
		r.Checks[len(r.Checks)-1].Info = cstr(out)
	}
}

func (r *doctorReport) addRoot() {
	uid := unix.Getuid()
	if uid != 0 {
		r.add("fail", "root 权限", fmt.Sprintf("当前 uid=%d", uid),
			"start / stop 需要 root：Android 上 su（Magisk/APatch/KernelSU），PC 上 sudo")
		return
	}
	label := "?"
	if b, err := os.ReadFile("/proc/self/attr/current"); err == nil {
		label = cstr(b)
	}
	enforce := ""
	if b, err := os.ReadFile("/sys/fs/selinux/enforce"); err == nil && len(b) > 0 {
		enforce = map[bool]string{true: "Enforcing", false: "Permissive"}[b[0] == '1']
	}
	info := "uid=0"
	if label != "" {
		info += "，SELinux 上下文 " + label
	}
	if enforce != "" {
		info += "（" + enforce + "）"
	}
	if enforce == "Enforcing" && strings.Contains(label, "shell") {
		r.add("warn", "root 权限", info,
			"Enforcing 且仍在 shell 域时，unshare 与 chroot 可能被 SELinux 拒绝；"+
				"用 su 进入 root 域（magisk/apatch）再运行，或临时 setenforce 0 验证是不是策略问题")
		return
	}
	r.add("ok", "root 权限", info, "")
}

func (r *doctorReport) addHome() {
	home := inst.Home()
	if err := inst.EnsureHome(); err != nil {
		r.add("fail", "状态目录", home+" 无法创建: "+err.Error(), "换 ABOX_HOME 到有写作的目录")
		return
	}
	st, err := os.Stat(home)
	if err != nil {
		r.add("fail", "状态目录", err.Error(), "")
		return
	}
	fs := fsName(home)
	info := fmt.Sprintf("%s（%s，属主 uid=%d）", home, fs, homeUID(st))
	if _, perr := inst.SocketPath("sample", "session.sock"); perr != nil {
		r.add("fail", "状态目录", info+"：路径太长", perr.Error())
		return
	}
	switch fs {
	case "tmpfs", "ramfs":
		r.add("fail", "状态目录", info+"：tmpfs 上的状态重启会丢",
			"把 ABOX_HOME 指到真实存储，Android 上用默认的 "+inst.HomeAndroid)
	default:
		if inst.HomeIsVolatile() {
			r.add("warn", "状态目录", info+"：这个位置会被系统在开机或闲置后清理",
				"实例状态会凭空消失；改用 "+inst.HomeAndroid+
					"（su -c 'mkdir -p "+inst.HomeAndroid+"'），或 export ABOX_HOME 指过去")
		} else {
			r.add("ok", "状态目录", info, "")
		}
	}
	if legacy := inst.LegacyHome(); legacy != "" && dirHasData(legacy) {
		r.add("warn", "旧状态目录", legacy+" 里还有内容，而现在用的是 "+home,
			"重启后 /data/local/tmp 会被清空。搬迁：su -c 'mkdir -p "+home+" && mv "+legacy+
				"/* "+home+"/' && abox ps 确认实例还在")
	}
	if avail, total := fsSpace(home); total > 0 && avail < 1<<30 {
		r.add("warn", "剩余空间", fmt.Sprintf("%s 只剩 %s", home, img.FormatSize(int64(avail))),
			"一个发行版解开动辄几 GB，建议留 2G 以上")
	}
}

// dirHasData 判断旧状态目录里是否还留着 abox 的东西：实例登记、当年的磁盘、解包的内置工具。
func dirHasData(dir string) bool {
	for _, sub := range []string{"instances", "e2fs", "bin"} {
		if st, err := os.Stat(filepath.Join(dir, sub)); err == nil && st.IsDir() {
			return true
		}
	}
	if ms, err := filepath.Glob(filepath.Join(dir, "*.ext4")); err == nil {
		return len(ms) > 0
	}
	return false
}

func (r *doctorReport) addNet() {
	// NAT 工具与 ip_forward 不再检查：网络隔离（veth + MASQUERADE）已移除，
	// 容器要么共享 Android 网络栈，要么只有 lo，两者都不碰转发规则。
	up := netcfg.UpstreamResolvers()
	r.add("ok", "DNS 上游", strings.Join(up, ", ")+
		"（启动时可 --dns 114.114.114.114,223.5.5.5 指定，或设 ABOX_DNS）", "")
}

func (r *doctorReport) addInstances() {
	list, err := inst.List()
	if err != nil {
		r.add("warn", "已登记实例", "读取失败: "+err.Error(), "")
		return
	}
	if len(list) == 0 {
		r.add("ok", "已登记实例", "无", "")
		return
	}
	var running, stale, badDNS []string
	for _, m := range list {
		state := stateOf(m)
		if state == "running" {
			running = append(running, m.Name)
			// 运行中的实例，容器里的 /etc/resolv.conf 就是这个文件 bind 过去的。
			if p := inst.ResolvConf(m.Name); exists(p) && !netcfg.HasNameserver(p) {
				badDNS = append(badDNS, m.Name)
			}
			continue
		}
		if leftoverMount(m) {
			stale = append(stale, m.Name)
		}
	}
	info := fmt.Sprintf("共 %d 个", len(list))
	if len(running) > 0 {
		info += "，运行中: " + strings.Join(running, ", ")
	}
	r.add("ok", "已登记实例", info, "")
	if len(stale) > 0 {
		r.add("fail", "残留挂载", "这些别名状态是 stopped 但挂载点还挂着: "+strings.Join(stale, ", "),
			"逐个 abox stop -n <别名>（会手工回收挂载残留）")
	}
	if len(badDNS) > 0 {
		r.add("fail", "容器 DNS", "这些实例的 resolv.conf 里没有可用的 nameserver 行: "+
			strings.Join(badDNS, ", "),
			"容器里解析会直接报 bad address。先 abox stop 再 abox start 重启实例"+
				"（升级二进制后常驻进程还是旧的，resolv.conf 只在启动时生成）")
	}
}

// leftoverMount 判断停止状态的实例还占着挂载。
//
// rootfs 目录本身不是挂载点，得看它下面那棵树。
func leftoverMount(m *inst.Meta) bool {
	root := m.Rootfs()
	if root == "" {
		return false
	}
	return mnt.MountedUnder(root)
}

// exists 只看路径在不在，用于区分“没有这个文件”和“文件内容不对”。
func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// addSource 自检一个 rootfs 目录来源（abox start -r）。
//
// 要看两件事：里面有没有发行版、所在文件系统能不能承载 chroot。
func (r *doctorReport) addSource(source string) {
	abs, err := filepath.Abs(source)
	if err != nil {
		r.add("fail", "rootfs 目录", err.Error(), "")
		return
	}
	st, err := os.Stat(abs)
	if err != nil {
		r.add("fail", "rootfs 目录", abs+" 不可用: "+err.Error(), "")
		return
	}
	if !st.IsDir() {
		r.add("fail", "rootfs 目录", abs+" 不是目录：ext4 磁盘模式已移除，请用 rootfs 目录",
			"先解压一个：abox rootfs <压缩包> "+abs)
		return
	}
	r.add("ok", "rootfs 目录", img.DirSummary(abs), "")
	if !img.DirLooksPopulated(abs) {
		r.add("fail", "rootfs 内容", abs+" 里找不到 /bin/sh、/etc/os-release、/usr/bin",
			"先解压进去：abox rootfs <压缩包> "+abs)
	}
	switch fs := fsName(abs); fs {
	case "fuse", "sdcardfs":
		r.add("fail", "目录位置", abs+" 在 "+fs+" 上，chroot 需要的权限与设备节点不支持",
			"把 rootfs 放到 /data 之类的真实存储上；sdcard 目录用 -s 共享进容器即可")
	case "tmpfs", "ramfs":
		r.add("warn", "目录位置", abs+" 在 "+fs+" 上：能跑，但重启就没了",
			"要长期使用请放到 /data 之类的真实存储里")
	}
	if entries, err := os.ReadDir(abs); err == nil && len(entries) == 0 {
		r.add("fail", "目录内容", abs+" 是空目录", "先解压 rootfs：abox rootfs <压缩包> "+abs)
	}
	if !img.DirHasShell(abs) {
		r.add("warn", "/bin/sh", "容器里没有 /bin/sh，exec 与 shell 会失败",
			"确认 rootfs 解压完整（很多 tar 包解开后根在子目录里，需要 -r 指向那一层）")
	}
}

// printDoctor 按级别渲染结果（终端下带颜色，管道与 -j 输出保持纯文本）。
func printDoctor(r *doctorReport) {
	mark := map[string]string{"ok": " OK ", "warn": "WARN", "fail": "FAIL", "info": "INFO"}
	fmt.Printf("%s %s\n\n", paint("bold", "abox 环境自检"), paint("dim", r.Version))
	for _, c := range r.Checks {
		fmt.Printf("  %s %s %s\n", paintMark(c.Level, mark[c.Level]), paint("bold", padTo(c.Name, 12)), c.Info)
		if c.Fix != "" {
			fmt.Printf("         %s\n", paint("dim", "-> "+c.Fix))
		}
	}
	fmt.Printf("\n结论：%s 项通过，%s 项警告，%s 项不通过\n",
		paintCount("ok", len(r.Checks)-r.Fail-r.Warn), paintCount("warn", r.Warn), paintCount("fail", r.Fail))
	if r.Fail > 0 {
		fmt.Println(paint("fail", "有不通过项时 abox start 大概率会失败") + "；按上面的 -> 建议处理后再试。")
	}
}

// cstr 去掉内核文件里常见的结尾 NUL 与空白：/proc/self/attr/current 这类
// 内容带 \0，混进输出会让管道把结果当二进制文件。
func cstr(b []byte) string {
	return strings.Trim(strings.TrimRight(string(b), "\x00"), " \t\r\n")
}

// homeUID 取目录属主。os.Stat 返回的是 syscall.Stat_t，不是 unix.Stat_t。
func homeUID(st os.FileInfo) int {
	if sys, ok := st.Sys().(*syscall.Stat_t); ok {
		return int(sys.Uid)
	}
	return -1
}

// fsName 返回路径所在文件系统的名子（认不出的魔数返回十六进制）。
func fsName(path string) string {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return "unknown"
	}
	magic := st.Type
	// Linux statfs 魔数在不同架构上可能是 int64/uint64，统一成 uint64 比较。
	m := uint64(magic)
	switch m {
	case 0x01021994:
		return "tmpfs"
	case 0xef53:
		return "ext4"
	case 0x4d446263:
		return "btrfs"
	case 0x58465342:
		return "xfs"
	case 0x9fa0:
		return "proc"
	case 0x65735546:
		return "fuse"
	case 0x794c7630:
		return "overlay"
	case 0xf97cff8c:
		return "fusectl"
	case 0x012ff7b4:
		return "selinuxfs"
	case 0xbeefbacd:
		return "sdcardfs"
	case 0xf2f52010:
		return "f2fs"
	}
	return "fs-0x" + strconv.FormatUint(m, 16)
}

// fsNoSuid 判断路径所在文件系统是否以 nosuid 挂载。
//
// Linux statfs(2) 自 2.6.36 起在 f_flags 里回挂载选项；Android 的 /data 分区常见
// nosuid 挂载。nosuid 下内核 exec 时直接忽略 setuid 位——sudo/su/passwd 这类程序
// 即使属主和 suid 位都对（stat 能看到），执行后 euid 也提不到 0，报
// "effective uid is not 0 ... nosuid option set"。这层 chown/chmod 都救不了，
// 只能检测并明确提示，否则用户会一直以为是自己的问题。
func fsNoSuid(path string) bool {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return false
	}
	// Flags 在 32/64 位架构类型不同（uint32/int64），统一转 uint64 比较。
	return uint64(st.Flags)&uint64(unix.ST_NOSUID) != 0
}

// fsSpace 返回路径所在文件系统的可用与总容量。
func fsSpace(path string) (avail, total uint64) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return 0, 0
	}
	return uint64(st.Bavail) * uint64(st.Bsize), uint64(st.Blocks) * uint64(st.Bsize)
}
