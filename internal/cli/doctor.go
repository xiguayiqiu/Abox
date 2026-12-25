package cli

import (
	"abox/internal/i18n"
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
	"abox/internal/uml"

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
		Short: i18n.T("自检运行环境（命名空间、SELinux、rootfs 目录、UML 内核、网络与状态目录）", "Self-check the runtime environment (namespaces, SELinux, rootfs directory, UML kernel, network and state directory)"),
		Long: i18n.T(`逐项检查 abox 依赖的内核与系统条件（含 UML 模式的内核与实例），给出可执行的下一步。

启动失败、或者换一台设备不确定能不能用时先跑这个：
  abox doctor                       # 只看通用条件
  abox doctor -r /data/adb/abox/alpine-rootfs # 连这个 rootfs 目录一起检查
  abox doctor -j                    # JSON，给外部程序用

输出在终端下按级别着色（通过绿 / 警告黄 / 不通过红 / 建议暗色）；
管道、重定向与 -j 始终是纯文本。ABOX_COLOR=0 强制关闭，=1 强制开启。`, "Checks each kernel and system condition abox depends on (including the UML kernel and instances) and gives actionable next steps.\n\nRun this first when startup fails or you are unsure about a new device:\n  abox doctor                       # general conditions only\n  abox doctor -r /data/adb/abox/alpine-rootfs # also check this rootfs directory\n  abox doctor -j                    # JSON for external programs\n\nTerminal output is colored by level (pass green / warn yellow / fail red / hint dim);\npipes, redirection and -j are always plain text. ABOX_COLOR=0 disables color, =1 forces it."),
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
	cmd.Flags().StringVarP(&source, "rootfs", "r", "", i18n.T("顺带检查这个 rootfs 目录", "Also check this rootfs directory"))
	cmd.Flags().BoolVarP(&jsonOut, "json", "j", false, i18n.T("输出 JSON", "Output JSON"))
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
	// UML 是 UML 内核与模式可用性的探测结果；老二进制没有该字段。
	UML *UMLStatus `json:"uml,omitempty"`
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
	r.add("ok", "abox", i18n.Sprintf("%s，状态目录 %s", "%s, state directory %s", Version, inst.Home()), "")
	r.addKernelInfo()
	r.addNamespaces()
	r.addProcessIsolation()
	r.addRoot()
	r.addHome()
	r.addNet()
	r.addUML(source)
	r.addInstances()
	if source != "" {
		r.addSource(source)
	}
	return r
}

// addUML 把 UML 内核与模式纳入自检范围。
//
// 缺 UML 内核不影响类 chroot 启动，因此「没装」只报 warn；但内核文件存在却
// 不是合法 ELF 或架构不匹配是实打实的损坏，报 fail 让人去换内核。
func (r *doctorReport) addUML(source string) {
	st := probeUML(source)
	r.UML = &st
	switch {
	case st.Available:
		r.add("ok", i18n.T("UML 内核", "UML kernel"), umlInfo(st), "")
	case st.Broken:
		r.add("fail", i18n.T("UML 内核", "UML kernel"), umlInfo(st), st.Fix)
	default:
		r.add("warn", i18n.T("UML 内核", "UML kernel"), umlInfo(st), st.Fix)
	}
	if st.Available && unix.Geteuid() == 0 {
		r.add("ok", i18n.T("UML 模式", "UML mode"),
			i18n.T("可用：独立 Linux 内核与网络栈，--uml 启动；支持 --net 外网、-fd 端口映射与 --native-init", "Available: independent Linux kernel and network stack, start with --uml; supports --net internet, -fd port forwarding and --native-init"), "")
		return
	}
	level := "warn"
	info := i18n.T("不可用：UML 内核未就绪；类 chroot 模式不受影响", "Unavailable: UML kernel not ready; chroot-like mode is unaffected")
	if unix.Geteuid() != 0 {
		info = i18n.T("不可用：当前不是 root（启动 UML 也需要 root）", "Unavailable: not root (starting UML also requires root)")
	} else if st.Broken {
		level = "fail"
		info = i18n.T("不可用：UML 内核损坏或架构不匹配；类 chroot 模式不受影响", "Unavailable: UML kernel corrupt or architecture mismatch; chroot-like mode is unaffected")
	}
	r.add(level, i18n.T("UML 模式", "UML mode"), info, st.Fix)
}

// addNamespaces 逐项确认这台机器允许 abox 新建哪些命名空间。
//
// 探测靠 fork 一个 __nsprobe 子进程：unshare 由 Go 在 exec 之前调用，
// 探针起不来就说明这个空间被内核或 SELinux 拒了。「启动容器会话进程失败」
// 的根因基本都在这一行里。
func (r *doctorReport) addNamespaces() {
	if unix.Geteuid() != 0 {
		// 非 root 时八项都会 EPERM，报八行反而看不出重点，直接说明要提权。
		r.add("warn", i18n.T("命名空间", "Namespaces"), i18n.T("当前不是 root，无法探测（unshare 一律 EPERM）", "Not root, cannot probe (unshare always returns EPERM)"),
			i18n.T("用 su 或 sudo 执行 abox doctor 才能看到真实结论；启动实例本来也需要 root", "Run abox doctor with su or sudo to see real results; starting instances requires root anyway"))
		return
	}
	list := daemon.ProbeNamespaces()
	r.Namespaces = list
	var missing, missingRequired []string
	for _, st := range list {
		need := daemon.NSNeedText(st.Need)
		if st.OK {
			r.addNS("ok", i18n.T("命名空间 ", "Namespace ")+st.Key, need+i18n.T("｜", " | ")+st.Label+i18n.T(" 可用（", " available (")+st.Meaning+i18n.T("）", ")"), "", st.Need)
			continue
		}
		missing = append(missing, st.Key)
		switch st.Need {
		case daemon.NSNeedRequired:
			missingRequired = append(missingRequired, st.Key)
			r.addNS("fail", i18n.T("命名空间 ", "Namespace ")+st.Key, need+i18n.T("｜", " | ")+st.Label+i18n.T(" 建不起来：", " cannot be created: ")+st.Err, nsFix(st.Key), st.Need)
		case daemon.NSNeedIgnorable:
			r.addNS("warn", i18n.T("命名空间 ", "Namespace ")+st.Key, need+i18n.T("｜", " | ")+st.Label+i18n.T(" 建不起来：", " cannot be created: ")+st.Err, nsFix(st.Key), st.Need)
		default:
			r.addNS("warn", i18n.T("命名空间 ", "Namespace ")+st.Key,
				need+i18n.T("｜", " | ")+st.Label+i18n.T(" 建不起来（abox 不使用，不影响运行）：", " cannot be created (not used by abox, does not affect running): ")+st.Err, "", st.Need)
		}
	}
	// 总览：Linux 内核命名空间全部支持就是最佳情况；缺项按需求档位区分后果。
	if len(missing) == 0 {
		r.add("ok", i18n.T("内核空间", "Kernel namespaces"),
			i18n.Sprintf("Linux 内核命名空间全部支持（最佳情况）：%d/%d", "All Linux kernel namespaces supported (best case): %d/%d", len(list), len(list)), "")
	} else {
		level := "warn"
		if len(missingRequired) > 0 {
			level = "fail"
		}
		r.add(level, i18n.T("内核空间", "Kernel namespaces"),
			i18n.Sprintf("支持 %d/%d，缺少：%s（需要项缺失才阻止运行；可忽略项自动退让，不需要项无影响）", "Supported %d/%d, missing: %s (only required ones block startup; optional ones fall back, unneeded ones have no effect)",
				len(list)-len(missing), len(list), strings.Join(missing, "/")), "")
	}
	if len(missingRequired) > 0 {
		r.add("fail", i18n.T("启动能力", "Startup capability"), i18n.T("这些启动实例必需的命名空间不可用: ", "These namespaces required for starting instances are unavailable: ")+strings.Join(missingRequired, ", "),
			i18n.T("abox start 会在拉起容器会话进程时报错；按上面的逐项建议处理后再试", "abox start will fail when launching the container session process; follow the suggestions above and retry"))
	}
}

// addProcessIsolation 探测 cgroup + seccomp user_notif 能否启用跨组进程操作拦截。
// 不可用时只是软退让（保持原有行为），不阻止实例启动，所以只给 warn。
func (r *doctorReport) addProcessIsolation() {
	if unix.Geteuid() != 0 {
		r.add("warn", i18n.T("进程隔离", "Process isolation"), i18n.T("当前不是 root，无法探测 cgroup + seccomp user_notif（启动实例时需要 root）", "Not root, cannot probe cgroup + seccomp user_notif (root is required to start instances)"),
			i18n.T("用 su 或 sudo 执行 abox doctor", "Run abox doctor with su or sudo"))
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
		r.add("warn", i18n.T("进程隔离", "Process isolation"),
			i18n.T("设备支持（cgroup（", "Device supports (cgroup (")+st.Path+i18n.T("）+ seccomp user_notif）：跨 cgroup 的 kill/tkill/tgkill/", ") + seccomp user_notif): cross-cgroup kill/tkill/tgkill/")+
				i18n.T("ptrace/process_vm/pidfd_open/调度/优先级/资源限制会被拒绝；但当前进程继承了 ", "ptrace/process_vm/pidfd_open/scheduling/priority/rlimits are denied; but the current process inherited ")+
				i18n.T("Android 应用级 seccomp 过滤器链，这条路径启动的实例不会激活这层拦截", "Android's app-level seccomp filter chain, so instances started this way do not activate this guard")+
				i18n.T("（跨 cgroup 的操作仍不会被拦截），从 adb / root 终端 / 开机服务启动才有", "(cross-cgroup operations remain unblocked); only available from adb / a root shell / a boot service"),
			i18n.T("cgroup 归组、内存/CPU 限额与残留回收在所有启动路径都生效；", "cgroup assignment, memory/CPU limits and residue cleanup work on all startup paths;")+
				i18n.T("要跨 cgroup 的拦截就用 adb / root 终端 / 开机服务这类干净起点启动实例", "to get cross-cgroup guarding, start instances from a clean entry like adb / a root shell / a boot service"))
		return
	}
	if st.Ready {
		r.add("ok", i18n.T("进程隔离", "Process isolation"),
			i18n.T("cgroup（", "cgroup (")+st.Path+i18n.T("）+ seccomp user_notif 可用：容器能看见 Android 进程，", ") + seccomp user_notif available: containers can see Android processes,")+
				i18n.T("但跨 cgroup 的 kill/tkill/tgkill/ptrace/process_vm/pidfd_open/调度/优先级/资源限制会被拒绝", "but cross-cgroup kill/tkill/tgkill/ptrace/process_vm/pidfd_open/scheduling/priority/rlimits are denied"), "")
		return
	}
	info := i18n.T("进程隔离会退让为原有行为（不影响容器启动）", "Process isolation falls back to original behavior (does not affect container startup)")
	fix := i18n.T("确认 /sys/fs/cgroup 可写且内核支持 seccomp user_notif（含 CONTINUE）；", "Confirm /sys/fs/cgroup is writable and the kernel supports seccomp user_notif (including CONTINUE);") +
		i18n.T("缺失时容器仍可运行，只是跨 cgroup 的进程操作不会被拦截", "when missing, containers still run, only cross-cgroup process operations are not blocked")
	if st.ContinueProbe == "blocked" {
		// 探针被打断说明「测不出来」，不能报成设备没有这一层。
		info = i18n.T("设备能力未能确认：CONTINUE 探针被 SIGSYS 打断（多半是继承了 Android 应用级 seccomp 过滤器链）", "Device capability unconfirmed: CONTINUE probe interrupted by SIGSYS (most likely inherited Android's app-level seccomp filter chain)")
		fix = i18n.T("从 adb / root 终端 / 开机服务这类干净起点再跑一次检测，就能确认设备到底支不支持", "Re-run the check from a clean entry like adb / a root shell / a boot service to confirm device support")
	}
	if st.Detail != "" {
		info += i18n.T("：", ": ") + st.Detail
	}
	r.add("warn", i18n.T("进程隔离", "Process isolation"), info, fix)
}

// nsFix 是每个命名空间被拒时的下一步。
func nsFix(key string) string {
	switch key {
	case "mount":
		return i18n.T("确认已经 su 进 root 域（getenforce=Enforcing 时 shell 域不允许 unshare）；", "Confirm you are in the root domain via su (the shell domain cannot unshare when getenforce=Enforcing);") +
			i18n.T("或在 Magisk/APatch/KernelSU 里给这个 shell 放行", "or allow this shell in Magisk/APatch/KernelSU")
	case "net":
		return i18n.T("内核没编 CONFIG_NET_NS 或被策略拒绝：无网络模式（只有 lo）建不起来，", "kernel lacks CONFIG_NET_NS or policy denied it: no-network mode (lo only) cannot be set up,") +
			i18n.T("改用共享 Android 网络启动：abox start -r <rootfs 目录> -n <别名> -net", "Start with shared Android network: abox start -r <rootfs directory> -n <alias> -net")
	case "ipc":
		return i18n.T("内核没编 CONFIG_IPC_NS：不影响启动，abox 会自动退让，容器与 Android 共享 System V IPC", "kernel lacks CONFIG_IPC_NS: startup unaffected, abox falls back automatically, container shares System V IPC with Android")
	case "uts":
		return i18n.T("内核没编 CONFIG_UTS_NS：不影响启动，abox 会自动退让，容器与 Android 共享主机名", "kernel lacks CONFIG_UTS_NS: startup unaffected, abox falls back automatically, container shares hostname with Android")
	case "cgroup":
		return i18n.T("内核没编 CONFIG_CGROUP_NS 或被策略拒绝：不影响启动，abox 会自动退让，", "kernel lacks CONFIG_CGROUP_NS or policy denied it: startup unaffected, abox falls back automatically,") +
			i18n.T("容器与 Android 共享 cgroup 视图（不启用 CLONE_NEWCGROUP）", "container shares cgroup view with Android (CLONE_NEWCGROUP not enabled)")
	default:
		return ""
	}
}

func (r *doctorReport) addKernelInfo() {
	var u unix.Utsname
	if err := unix.Uname(&u); err != nil {
		r.add("warn", i18n.T("内核", "Kernel"), i18n.T("读取 uname 失败: ", "Failed to read uname: ")+err.Error(), "")
		return
	}
	rel := unix.ByteSliceToString(u.Release[:])
	machine := unix.ByteSliceToString(u.Machine[:])
	r.add("ok", i18n.T("内核", "Kernel"), rel+" / "+machine, "")
	out, err := exec.Command("uname", "-a").Output()
	if err == nil {
		r.Checks[len(r.Checks)-1].Info = cstr(out)
	}
}

func (r *doctorReport) addRoot() {
	uid := unix.Getuid()
	if uid != 0 {
		r.add("fail", i18n.T("root 权限", "root privileges"), i18n.Sprintf("当前 uid=%d", "current uid=%d", uid),
			i18n.T("start / stop 需要 root：Android 上 su（Magisk/APatch/KernelSU），PC 上 sudo", "start / stop require root: su on Android (Magisk/APatch/KernelSU), sudo on PC"))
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
		info += i18n.T("，SELinux 上下文 ", ", SELinux context ") + label
	}
	if enforce != "" {
		info += i18n.T("（", " (") + enforce + i18n.T("）", ")")
	}
	if enforce == "Enforcing" && strings.Contains(label, "shell") {
		r.add("warn", i18n.T("root 权限", "root privileges"), info,
			i18n.T("Enforcing 且仍在 shell 域时，unshare 与 chroot 可能被 SELinux 拒绝；", "With Enforcing and still in the shell domain, unshare and chroot may be denied by SELinux;")+
				i18n.T("用 su 进入 root 域（magisk/apatch）再运行，或临时 setenforce 0 验证是不是策略问题", "enter the root domain with su (magisk/apatch) and retry, or temporarily setenforce 0 to check whether it's a policy issue"))
		return
	}
	r.add("ok", i18n.T("root 权限", "root privileges"), info, "")
}

func (r *doctorReport) addHome() {
	home := inst.Home()
	if err := inst.EnsureHome(); err != nil {
		r.add("fail", i18n.T("状态目录", "State directory"), home+i18n.T(" 无法创建: ", " cannot be created: ")+err.Error(), i18n.T("换 ABOX_HOME 到有写作的目录", "set ABOX_HOME to a writable directory"))
		return
	}
	st, err := os.Stat(home)
	if err != nil {
		r.add("fail", i18n.T("状态目录", "State directory"), err.Error(), "")
		return
	}
	fs := fsName(home)
	info := i18n.Sprintf("%s（%s，属主 uid=%d）", "%s (%s, owner uid=%d)", home, fs, homeUID(st))
	if _, perr := inst.SocketPath("sample", "session.sock"); perr != nil {
		r.add("fail", i18n.T("状态目录", "State directory"), info+i18n.T("：路径太长", ": path too long"), perr.Error())
		return
	}
	switch fs {
	case "tmpfs", "ramfs":
		r.add("fail", i18n.T("状态目录", "State directory"), info+i18n.T("：tmpfs 上的状态重启会丢", ": state on tmpfs is lost on reboot"),
			i18n.T("把 ABOX_HOME 指到真实存储，Android 上用默认的 ", "point ABOX_HOME to real storage, on Android use the default ")+inst.HomeAndroid)
	default:
		if inst.HomeIsVolatile() {
			r.add("warn", i18n.T("状态目录", "State directory"), info+i18n.T("：这个位置会被系统在开机或闲置后清理", ": this location is cleaned by the system on boot or when idle"),
				i18n.T("实例状态会凭空消失；改用 ", "instance state disappears without notice; use ")+inst.HomeAndroid+
					i18n.T("（su -c 'mkdir -p ", "(su -c 'mkdir -p ")+inst.HomeAndroid+i18n.T("'），或 export ABOX_HOME 指过去", "'), or export ABOX_HOME to point there"))
		} else {
			r.add("ok", i18n.T("状态目录", "State directory"), info, "")
		}
	}
	if legacy := inst.LegacyHome(); legacy != "" && dirHasData(legacy) {
		r.add("warn", i18n.T("旧状态目录", "old state directory"), legacy+i18n.T(" 里还有内容，而现在用的是 ", " still has content, while the current one is ")+home,
			i18n.T("重启后 /data/local/tmp 会被清空。搬迁：su -c 'mkdir -p ", "/data/local/tmp is cleared on reboot. To migrate: su -c 'mkdir -p ")+home+" && mv "+legacy+
				"/* "+home+i18n.T("/' && abox ps 确认实例还在", "/' && abox ps to confirm instances are still there"))
	}
	if avail, total := fsSpace(home); total > 0 && avail < 1<<30 {
		r.add("warn", i18n.T("剩余空间", "free space"), i18n.Sprintf("%s 只剩 %s", "%s has only %s left", home, img.FormatSize(int64(avail))),
			i18n.T("一个发行版解开动辄几 GB，建议留 2G 以上", "a distribution easily takes several GB unpacked; keep at least 2G free"))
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
	r.add("ok", i18n.T("DNS 上游", "DNS upstreams"), strings.Join(up, ", ")+
		i18n.T("（启动时可 --dns 114.114.114.114,223.5.5.5 指定，或设 ABOX_DNS）", " (set at start with --dns 114.114.114.114,223.5.5.5 or ABOX_DNS)"), "")
}

func (r *doctorReport) addInstances() {
	list, err := inst.List()
	if err != nil {
		r.add("warn", i18n.T("已登记实例", "registered instances"), i18n.T("读取失败: ", "read failed: ")+err.Error(), "")
		return
	}
	if len(list) == 0 {
		r.add("ok", i18n.T("已登记实例", "registered instances"), i18n.T("无", "none"), "")
		return
	}
	var running, stale, badDNS, umlDeadKernel, portConflicts []string
	umlTotal := 0
	portOwner := map[int]string{}
	for _, m := range list {
		if m.IsUML() {
			umlTotal++
		}
		state := stateOf(m)
		if state == "running" {
			running = append(running, m.Name)
			// 运行中的实例，容器里的 /etc/resolv.conf 就是这个文件 bind 过去的。
			if p := inst.ResolvConf(m.Name); exists(p) && !netcfg.HasNameserver(p) {
				badDNS = append(badDNS, m.Name)
			}
			if m.IsUML() {
				// UML 内核进程是否还在：meta 里标着 running、但内核已经退出了就是异常残留。
				if m.HolderPid > 0 && !uml.IsUMLKernel(m.HolderPid, m.Rootfs()) {
					umlDeadKernel = append(umlDeadKernel, m.Name)
				}
				// 多个 UML 共用宿主 10.0.2.15，对外只靠 -fd 宿主端口区分，撞了就打架。
				for _, f := range m.PortForwards() {
					if owner, ok := portOwner[f.Host]; ok {
						portConflicts = append(portConflicts,
							i18n.Sprintf("%d（%s / %s）", "%d (%s / %s)", f.Host, owner, m.Name))
					} else {
						portOwner[f.Host] = m.Name
					}
				}
			}
			continue
		}
		// UML 不往宿主挂载命名空间里挂 rootfs，残留挂载只适用于类 chroot。
		if !m.IsUML() && leftoverMount(m) {
			stale = append(stale, m.Name)
		}
	}
	info := i18n.Sprintf("共 %d 个（类 chroot %d，UML %d）", "%d total (chroot-like %d, UML %d)", len(list), len(list)-umlTotal, umlTotal)
	if len(running) > 0 {
		info += i18n.T("，运行中: ", ", running: ") + strings.Join(running, ", ")
	}
	r.add("ok", i18n.T("已登记实例", "registered instances"), info, "")
	if len(stale) > 0 {
		r.add("fail", i18n.T("残留挂载", "leftover mounts"), i18n.T("这些别名状态是 stopped 但挂载点还挂着: ", "these aliases are stopped but still have mounts: ")+strings.Join(stale, ", "),
			i18n.T("逐个 abox stop -n <别名>（会手工回收挂载残留）", "run abox stop -n <alias> for each (cleans up leftover mounts manually)"))
	}
	if len(badDNS) > 0 {
		r.add("fail", i18n.T("容器 DNS", "container DNS"), i18n.T("这些实例的 resolv.conf 里没有可用的 nameserver 行: ", "these instances have no usable nameserver line in resolv.conf: ")+
			strings.Join(badDNS, ", "),
			i18n.T("容器里解析会直接报 bad address。先 abox stop 再 abox start 重启实例", "DNS resolution in the container fails with bad address. Stop with abox stop then restart with abox start")+
				i18n.T("（升级二进制后常驻进程还是旧的，resolv.conf 只在启动时生成）", "(after a binary upgrade the running process is still old; resolv.conf is only generated at start)"))
	}
	if len(umlDeadKernel) > 0 {
		r.add("fail", i18n.T("UML 内核进程", "UML kernel processes"), i18n.T("这些 UML 实例登记为运行中，但内核进程已不在: ", "these UML instances are registered as running but their kernel process is gone: ")+
			strings.Join(umlDeadKernel, ", "),
			i18n.T("逐个 abox stop -n <别名> 回收残留，再 abox start --uml 重启；看 daemon.log 查内核退出原因", "run abox stop -n <alias> for each to clean up, then restart with abox start --uml; check daemon.log for why the kernel exited"))
	}
	if len(portConflicts) > 0 {
		r.add("fail", i18n.T("UML 端口冲突", "UML port conflicts"), i18n.T("运行中的 UML 实例占用了相同的宿主端口: ", "running UML instances share the same host port: ")+
			strings.Join(portConflicts, ", "),
			i18n.T("后启动的 UML 会监听失败，外部设备也分不清连的是谁；", "the later UML fails to listen, and external devices cannot tell which one they reach;")+
				i18n.T("停掉其中一个并改用不同的 -fd <宿主端口>:<容器端口>", "stop one of them and use a different -fd <host port>:<container port>"))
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
		r.add("fail", i18n.T("rootfs 目录", "rootfs directory"), err.Error(), "")
		return
	}
	st, err := os.Stat(abs)
	if err != nil {
		r.add("fail", i18n.T("rootfs 目录", "rootfs directory"), abs+i18n.T(" 不可用: ", " unavailable: ")+err.Error(), "")
		return
	}
	if !st.IsDir() {
		r.add("fail", i18n.T("rootfs 目录", "rootfs directory"), abs+i18n.T(" 不是目录：ext4 磁盘模式已移除，请用 rootfs 目录", " is not a directory: ext4 disk mode has been removed, use a rootfs directory"),
			i18n.T("先解压一个：abox rootfs <压缩包> ", "unpack one first: abox rootfs <archive> ")+abs)
		return
	}
	r.add("ok", i18n.T("rootfs 目录", "rootfs directory"), img.DirSummary(abs), "")
	if !img.DirLooksPopulated(abs) {
		r.add("fail", i18n.T("rootfs 内容", "rootfs contents"), abs+i18n.T(" 里找不到 /bin/sh、/etc/os-release、/usr/bin", " is missing /bin/sh, /etc/os-release, /usr/bin"),
			i18n.T("先解压进去：abox rootfs <压缩包> ", "unpack first: abox rootfs <archive> ")+abs)
	}
	switch fs := fsName(abs); fs {
	case "fuse", "sdcardfs":
		r.add("fail", i18n.T("目录位置", "directory location"), abs+i18n.T(" 在 ", " on ")+fs+i18n.T(" 上，chroot 需要的权限与设备节点不支持", " filesystem, which does not support the permissions and device nodes chroot needs"),
			i18n.T("把 rootfs 放到 /data 之类的真实存储上；sdcard 目录用 -s 共享进容器即可", "put rootfs on real storage such as /data; share sdcard directories into the container with -s"))
	case "tmpfs", "ramfs":
		r.add("warn", i18n.T("目录位置", "directory location"), abs+i18n.T(" 在 ", " on ")+fs+i18n.T(" 上：能跑，但重启就没了", " : works, but is lost on reboot"),
			i18n.T("要长期使用请放到 /data 之类的真实存储里", "for long-term use, put it on real storage such as /data"))
	}
	if entries, err := os.ReadDir(abs); err == nil && len(entries) == 0 {
		r.add("fail", i18n.T("目录内容", "directory contents"), abs+i18n.T(" 是空目录", " is an empty directory"), i18n.T("先解压 rootfs：abox rootfs <压缩包> ", "unpack rootfs first: abox rootfs <archive> ")+abs)
	}
	if !img.DirHasShell(abs) {
		r.add("warn", "/bin/sh", i18n.T("容器里没有 /bin/sh，exec 与 shell 会失败", "no /bin/sh in the container; exec and shell will fail"),
			i18n.T("确认 rootfs 解压完整（很多 tar 包解开后根在子目录里，需要 -r 指向那一层）", "confirm rootfs was fully unpacked (many tarballs have the root in a subdirectory, so -r must point there)"))
	}
}

// printDoctor 按级别渲染结果（终端下带颜色，管道与 -j 输出保持纯文本）。
func printDoctor(r *doctorReport) {
	mark := map[string]string{"ok": " OK ", "warn": "WARN", "fail": "FAIL", "info": "INFO"}
	fmt.Printf("%s %s\n\n", paint("bold", i18n.T("abox 环境自检", "abox environment check")), paint("dim", r.Version))
	for _, c := range r.Checks {
		fmt.Printf("  %s %s %s\n", paintMark(c.Level, mark[c.Level]), paint("bold", padTo(c.Name, 12)), c.Info)
		if c.Fix != "" {
			fmt.Printf("         %s\n", paint("dim", "-> "+c.Fix))
		}
	}
	i18n.Printf("\n结论：%s 项通过，%s 项警告，%s 项不通过\n", "\nVerdict: %s passed, %s warnings, %s failed\n",
		paintCount("ok", len(r.Checks)-r.Fail-r.Warn), paintCount("warn", r.Warn), paintCount("fail", r.Fail))
	if r.Fail > 0 {
		fmt.Println(paint("fail", i18n.T("有不通过项时 abox start 大概率会失败", "when there are failures, abox start will likely fail")) + i18n.T("；按上面的 -> 建议处理后再试。", "; follow the -> suggestions above and retry."))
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
