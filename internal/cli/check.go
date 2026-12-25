package cli

import (
	"abox/internal/i18n"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"abox/internal/daemon"
	"abox/internal/img"
	"abox/internal/inst"

	"github.com/spf13/cobra"
	"golang.org/x/sys/unix"
)

// newCheckCmd 回答一个问题：这台机器现在能不能跑 abox，以什么方式跑。
func newCheckCmd() *cobra.Command {
	var (
		source  string
		jsonOut bool
	)
	cmd := &cobra.Command{
		Use:   i18n.T("check [-r <rootfs 目录>]", "check [-r <rootfs directory>]"),
		Short: i18n.T("检查是否满足 abox 的运行条件，并给出可用的启动方式", "Check whether abox can run here and show usable start modes"),
		Long: i18n.T(`只看结论的检查：告诉你这台机器能不能跑、怎么跑、能用哪些网络模式，
以及不满足时下一步该做什么。

逐项细节（SELinux 上下文、DNS 上游、实例残留等）用 abox doctor；
本命令是它前面的那道闸门，退出码就是结论：0 表示可以启动，1 表示现在起不来。

输出在终端下按级别着色（通过绿 / 警告黄 / 不通过红 / 建议暗色）；
管道、重定向与 -j 始终是纯文本。ABOX_COLOR=0 强制关闭，=1 强制开启。

判定规则：
  - root 与状态目录是两种模式共同的底线；挂载命名空间只影响类 chroot
  - 来源只有 rootfs 目录一种（abox rootfs 解包得到）
  - 网络命名空间不可用时，类 chroot 只剩共享 Android 网络这一种模式
  - UML 模式另行探测内核（--uml），自带独立内核与网络栈，不依赖宿主挂载命名空间`, "Conclusion-only check: tells you whether this machine can run abox, how, and which network modes are available,\nplus what to do next when something is missing.\n\nFor details (SELinux context, DNS upstreams, instance residue, etc.) use abox doctor;\nthis command is the gate before it, and its exit code is the verdict: 0 = can start, 1 = cannot start yet.\n\nTerminal output is colored by level (pass green / warn yellow / fail red / hint dim);\npipes, redirection and -j are always plain text. ABOX_COLOR=0 disables color, =1 forces it.\n\nVerdict rules:\n  - root and the state directory are required by both modes; the mount namespace only affects chroot-like\n  - the only source is a rootfs directory (obtained via abox rootfs)\n  - when the network namespace is unavailable, chroot-like only has shared Android network\n  - UML mode probes its kernel separately (--uml), with its own kernel and network stack, independent of the host mount namespace"),
		Args: cobra.NoArgs,
		Example: i18n.T(`  abox check                       # 只看这台机器
  abox check -r /data/alpine-rootfs # 顺带判断这个目录能不能用
  abox check -j                    # JSON，给网站和 App 用`, "  abox check                       # check this machine only\n  abox check -r /data/alpine-rootfs # also check if this directory is usable\n  abox check -j                    # JSON for websites and apps"),
		RunE: func(cmd *cobra.Command, args []string) error {
			v := assess(source)
			if jsonOut {
				data, _ := json.MarshalIndent(v, "", "  ")
				fmt.Println(string(data))
			} else {
				printCheck(v)
			}
			if !v.Runnable {
				// 结论已经打印过了（或在 JSON 里），这里只把退出码带出去。
				return &exitError{code: 1}
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&source, "rootfs", "r", "", i18n.T("顺带检查这个 rootfs 目录", "Also check this rootfs directory"))
	cmd.Flags().BoolVarP(&jsonOut, "json", "j", false, i18n.T("输出 JSON", "Output JSON"))
	return cmd
}

// checkItem 是一条运行条件。
type checkItem struct {
	Name  string `json:"name"`
	OK    bool   `json:"ok"`
	Info  string `json:"info,omitempty"`
	Fix   string `json:"fix,omitempty"`
	Scope string `json:"scope,omitempty"` // 只影响这一种能力时标注：dir / net / source
}

// checkVerdict 是 abox check 的结论。
type checkVerdict struct {
	Version    string      `json:"abox_version"`
	Home       string      `json:"home"`
	Items      []checkItem `json:"checks"`
	Runnable   bool        `json:"runnable"`
	Sources    []string    `json:"sources,omitempty"`     // rootfs 目录
	Modes      []string    `json:"modes,omitempty"`       // 类 chroot / UML 独立内核
	Network    []string    `json:"network,omitempty"`     // none / shared / UML NAT
	Suggest    string      `json:"suggest,omitempty"`     // 首选启动命令
	UMLSuggest string      `json:"uml_suggest,omitempty"` // UML 启动命令（UML 可用时）
	Blocked    []checkItem `json:"blocked,omitempty"`
	Notes      []checkItem `json:"notes,omitempty"`
	// UML 是 UML 内核与模式可用性的探测结果；老二进制没有该字段。
	UML *UMLStatus `json:"uml,omitempty"`
	// Degraded 说明「能跑但少了一层隔离」，例如内核没编 CONFIG_IPC_NS。
	Degraded string `json:"degraded,omitempty"`
	// Namespaces 是全部 Linux 内核命名空间的探测与需求分类（需要 / 可忽略 / 不需要）。
	Namespaces []daemon.NSStatus `json:"namespaces,omitempty"`
	// CgroupIsolation 是基于 cgroup 归属 + seccomp user_notif 的进程隔离探测结果。
	CgroupIsolation *daemon.CgroupIsolationStatus `json:"cgroup_isolation,omitempty"`
}

// facts 是判定用的原始结论，全部来自系统探测。
type facts struct {
	rootOK   bool
	selinux  string // Enforcing / Permissive / 空表示没有 SELinux
	nsOK     map[string]bool
	homeOK   bool
	homeInfo string
	homeFix  string
	// isolation 是 cgroup + seccomp user_notif 进程隔离探测结果；nil 表示没探测。
	isolation *daemon.CgroupIsolationStatus
	// uml 是 UML 内核与模式的探测结果。
	uml UMLStatus
}

// sourceCheck 是对 -r 指定来源的判断结果。
type sourceCheck struct {
	given bool
	dir   bool
	ok    bool
	info  string
	fix   string
}

// assess 收集事实并下结论。
//
// 这里刻意只做启动真正依赖的判断，其余细节留给 doctor：check 的价值在于
// 「能不能跑 + 怎么跑」这个结论，而不是又一份长清单。
func assess(source string) *checkVerdict {
	return decide(collectFacts(), checkGivenSource(source))
}

func collectFacts() facts {
	f := facts{rootOK: unix.Geteuid() == 0, nsOK: map[string]bool{}}
	if b, err := os.ReadFile("/sys/fs/selinux/enforce"); err == nil && len(b) > 0 {
		f.selinux = map[bool]string{true: "Enforcing", false: "Permissive"}[b[0] == '1']
	}
	for _, st := range daemon.ProbeNamespaces() {
		f.nsOK[st.Key] = st.OK
	}
	f.homeOK, f.homeInfo, f.homeFix = probeHome(inst.Home())
	iso := daemon.ProbeCgroupIsolation()
	f.isolation = &iso
	f.uml = probeUML("")
	return f
}

func checkGivenSource(source string) sourceCheck {
	if source == "" {
		return sourceCheck{}
	}
	sc := sourceCheck{given: true, dir: isDir(source)}
	sc.ok, sc.info = probeSource(source)
	if !sc.ok {
		sc.fix = i18n.T("确认路径是一个已经解包出发行版的 rootfs 目录：abox rootfs <压缩包> <目录>", "Make sure the path is an unpacked rootfs directory: abox rootfs <archive> <directory>")
	}
	return sc
}

// decide 把事实折算成结论。纯函数，便于单测各种「缺一样东西」的组合。
func decide(f facts, sc sourceCheck) *checkVerdict {
	v := &checkVerdict{Version: Version, Home: inst.Home()}
	v.Namespaces = namespaceStatuses(f)
	if f.isolation != nil {
		iso := *f.isolation
		v.CgroupIsolation = &iso
	}
	uml := f.uml
	v.UML = &uml
	add := func(it checkItem) {
		if it.OK {
			it.Fix = ""
		}
		v.Items = append(v.Items, it)
	}
	mountOK := f.nsOK["mount"]
	netOK := f.nsOK["net"]

	add(checkItem{Name: "root", OK: f.rootOK,
		Info: rootInfo(f),
		Fix:  i18n.T("start / stop 需要 root：Android 上 su（Magisk/APatch/KernelSU），PC 上 sudo", "start / stop require root: su on Android (Magisk/APatch/KernelSU), sudo on PC")})

	// 非 root 时 unshare 一律被拒，不该把它说成「内核没编命名空间」。
	nsInfo, nsFix := nsReport(f, v.Namespaces)
	add(checkItem{Name: i18n.T("命名空间", "Namespaces"), OK: mountOK, Info: nsInfo, Fix: nsFix, Scope: "all"})

	add(checkItem{Name: i18n.T("状态目录", "State directory"), OK: f.homeOK, Info: f.homeInfo, Fix: f.homeFix, Scope: "all"})

	sharedOK := f.rootOK && mountOK
	add(checkItem{Name: i18n.T("网络模式", "Network mode"), OK: sharedOK, Scope: "net",
		Info: netModeNote(f, netOK, sharedOK),
		Fix:  netFix(f, netOK, sharedOK)})

	// UML 是第二种启动模式：自带独立内核与网络栈，不依赖宿主 mount 命名空间。
	// 它只影响 UML 这一档，缺内核不该把类 chroot 模式判成「起不来」。
	add(umlCheckItem(f.uml, f.rootOK && f.homeOK))

	if sc.given {
		add(checkItem{Name: i18n.T("来源", "Source"), OK: sc.ok, Info: sc.info, Fix: sc.fix, Scope: "source"})
	}

	// 能力集合：root + 状态目录是两种模式共同的底线；来源坏了两种模式都不能用。
	bottom := f.rootOK && f.homeOK
	sourceOK := !(sc.given && !sc.ok)
	chrootOK := bottom && mountOK && sourceOK
	umlOK := bottom && f.uml.Available && sourceOK
	if chrootOK || umlOK {
		v.Sources = append(v.Sources, i18n.T("rootfs 目录", "rootfs directory"))
	}
	if chrootOK {
		v.Modes = append(v.Modes, i18n.T("类 chroot", "chroot-like"))
		if netOK {
			v.Network = append(v.Network, i18n.T("无网络（仅 lo）", "No network (lo only)"))
		}
		if sharedOK {
			v.Network = append(v.Network, i18n.T("共享 Android 网络", "Shared Android network"))
		}
	}
	if umlOK {
		v.Modes = append(v.Modes, i18n.T("UML 独立内核", "UML independent kernel"))
		v.Network = append(v.Network, i18n.T("UML 用户态 NAT（-net 外网 + -fd 端口映射）", "UML userspace NAT (-net for internet + -fd port forwarding)"))
	}
	v.Runnable = len(v.Sources) > 0 && len(v.Modes) > 0 && len(v.Network) > 0
	if v.Runnable {
		v.Suggest = suggestCommand(v, sc)
		if umlOK {
			v.UMLSuggest = umlSuggestCommand(v, sc)
		}
		// ipc/uts/cgroup 缺失不影响可用性，但必须说出来：用户要知道容器少了一层隔离。
		// 宿主命名空间只影响类 chroot 模式，UML 的内核在自己里面做隔离。
		var soft []string
		for _, k := range []string{"ipc", "uts", "cgroup"} {
			if !f.nsOK[k] {
				soft = append(soft, k)
			}
		}
		var degraded []string
		if len(soft) > 0 {
			prefix := ""
			if umlOK {
				prefix = i18n.T("类 chroot：", "chroot-like:")
			}
			degraded = append(degraded, prefix+i18n.T("内核不提供 ", "Kernel lacks ")+strings.Join(soft, "/")+
				i18n.T(" 命名空间：启动时自动退让，容器与 Android 共享对应的部分，其余隔离照常", " namespace: falls back automatically at start; the container shares that part with Android, other isolation stays"))
		}
		// 进程隔离分两种退让，别混成一句「未启用」：
		//   - 设备不支持：跨 cgroup 的拦截整体退让；
		//   - 设备支持但这条路径用不上（继承了外来 seccomp 链）：实例里那层拦截不会生效。
		if iso := v.CgroupIsolation; iso != nil {
			switch {
			case iso.Ready && iso.InheritedSeccomp:
				degraded = append(degraded, i18n.T("进程隔离：设备支持（cgroup + seccomp user_notif），", "Process isolation: supported by device (cgroup + seccomp user_notif),")+
					i18n.T("但当前进程继承了 Android 应用级 seccomp 过滤器链，这条路径启动的实例不启用拦截层", "but the current process inherited Android's app-level seccomp filter chain, so instances started here do not enable the guard layer")+
					i18n.T("（跨 cgroup 的 kill/ptrace 等不会被拦截）；从 adb / root 终端 / 开机服务启动才有", "(cross-cgroup kill/ptrace etc. are not blocked); launch from adb / root shell / boot service to get it"))
			case !iso.Ready && iso.ContinueProbe == "blocked":
				degraded = append(degraded, i18n.T("进程隔离未能确认：CONTINUE 探针被 SIGSYS 打断", "Process isolation unconfirmed: CONTINUE probe was interrupted by SIGSYS")+
					i18n.T("（多半是继承了 Android 应用级 seccomp 过滤器链），设备能力未知；", "(most likely inherited Android's app-level seccomp filter chain), device capability unknown;")+
					i18n.T("跨 cgroup 的 kill/ptrace 等不会被拦截", "cross-cgroup kill/ptrace etc. are not blocked"))
			case !iso.Ready:
				msg := i18n.T("进程隔离未启用：保持原有行为，跨 cgroup 的 kill/ptrace 等不会被拦截", "Process isolation disabled: keeping original behavior, cross-cgroup kill/ptrace etc. are not blocked")
				if iso.Detail != "" {
					msg += i18n.T("（", " (") + iso.Detail + i18n.T("）", ")")
				}
				degraded = append(degraded, msg)
			}
		}
		if !umlOK && f.uml.Reason != "" {
			degraded = append(degraded, i18n.T("UML 模式不可用：", "UML mode unavailable: ")+f.uml.Reason)
		}
		if len(degraded) > 0 {
			v.Degraded = strings.Join(degraded, i18n.T("；", "; "))
		}
		return v
	}
	for _, it := range v.Items {
		if it.OK {
			continue
		}
		// 来源现在是唯一来源，显式指定的来源不可用就是实打实的阻塞项
		if it.Scope == "" || it.Scope == "all" || it.Scope == "source" {
			v.Blocked = append(v.Blocked, it)
			continue
		}
		v.Notes = append(v.Notes, it)
	}
	return v
}

func rootInfo(f facts) string {
	out := fmt.Sprintf("uid=%d", unix.Geteuid())
	if f.selinux != "" {
		out += i18n.T("，SELinux ", ", SELinux ") + f.selinux
	}
	if ctx := selinuxContext(); ctx != "" {
		out += i18n.T("，上下文 ", ", context ") + ctx
	}
	return out
}

// namespaceStatuses 把探测到的可用性套到完整分类表上——
// 缺项也照样列出，App 与 check 输出才能说清「需要/可忽略/不需要」各是什么情况。
func namespaceStatuses(f facts) []daemon.NSStatus {
	list := daemon.NamespaceCatalog()
	for i := range list {
		list[i].OK = f.nsOK[list[i].Key]
		if !list[i].OK && !f.rootOK {
			list[i].Err = i18n.T("operation not permitted（非 root 下探测被拒）", "operation not permitted (probe denied as non-root)")
		}
	}
	return list
}

// nsReport 说明全部内核命名空间的支持情况与需求分类。
// 非 root 时不给「内核没编」这种误导性建议。
func nsReport(f facts, namespaces []daemon.NSStatus) (string, string) {
	if len(namespaces) == 0 {
		return i18n.T("无法探测命名空间", "Cannot probe namespaces"), i18n.T("先 su 或 sudo，再重新判断命名空间", "Run su or sudo, then re-check namespaces")
	}
	var needBad, ignBad, unusedBad []string
	okCount := 0
	for _, st := range namespaces {
		if st.OK {
			okCount++
			continue
		}
		switch st.Need {
		case daemon.NSNeedRequired:
			needBad = append(needBad, st.Key)
		case daemon.NSNeedIgnorable:
			ignBad = append(ignBad, st.Key)
		default:
			unusedBad = append(unusedBad, st.Key)
		}
	}
	var info string
	if okCount == len(namespaces) {
		info = i18n.Sprintf("Linux 内核命名空间全部支持（最佳情况）：%d/%d 可用", "All Linux kernel namespaces supported (best case): %d/%d available",
			okCount, len(namespaces))
	} else {
		info = i18n.Sprintf("内核空间支持 %d/%d：%s，%s，%s", "Kernel supports %d/%d: %s, %s, %s",
			okCount, len(namespaces),
			nsCatText(i18n.T("需要", "Required"), needBad), nsCatText(i18n.T("可忽略", "Optional"), ignBad), nsCatText(i18n.T("不需要", "Not needed"), unusedBad))
	}
	if !f.rootOK {
		return info + i18n.T("（非 root 下探测一律被拒，结果不代表内核能力）", " (probes are all denied as non-root; results do not reflect kernel capabilities)"),
			i18n.T("先 su 或 sudo，再重新判断命名空间", "Run su or sudo, then re-check namespaces")
	}
	switch {
	case contains(needBad, "mount"):
		return info, i18n.T("没有挂载命名空间就不能安全 chroot：确认已进 root 域；", "Without the mount namespace chroot cannot be safely set up: confirm you are in the root domain;") +
			i18n.T("仍失败说明内核没编 CONFIG_NAMESPACES 或被 SELinux 策略拒绝，看 abox doctor", "if it still fails the kernel lacks CONFIG_NAMESPACES or SELinux denied it, see abox doctor")
	case contains(ignBad, "net"):
		return info, i18n.T("网络命名空间不可用（多半是 CONFIG_NET_NS）：只能用共享 Android 网络 abox start ... -net", "Network namespace unavailable (likely CONFIG_NET_NS): only shared Android network is usable, abox start ... -net")
	case len(ignBad) > 0:
		return info + i18n.T("（缺少项 abox 会自动退让，只少掉对应隔离）", " (missing ones fall back automatically, losing only that isolation)"), ""
	}
	return info, ""
}

// nsCatText 把一类命名空间的缺失压成短句。
func nsCatText(label string, bad []string) string {
	if len(bad) == 0 {
		return label + i18n.T("全可用", " all available")
	}
	return label + i18n.T("缺 ", " missing ") + strings.Join(bad, "/")
}

func netModeNote(f facts, netOK, sharedOK bool) string {
	var parts []string
	switch {
	case !f.rootOK:
		parts = append(parts, i18n.T("无网络/隔离模式需要 root 才能判断", "no-network / isolation mode requires root to determine"))
	case netOK:
		parts = append(parts, i18n.T("无网络（仅 lo）可用", "no network (lo only) available"))
	default:
		parts = append(parts, i18n.T("无网络模式不可用（没有网络命名空间）", "no-network mode unavailable (no network namespace)"))
	}
	if sharedOK {
		parts = append(parts, i18n.T("共享 Android 网络可用", "shared Android network available"))
	} else {
		parts = append(parts, i18n.T("共享 Android 网络也需要 root 与挂载命名空间", "shared Android network also requires root and the mount namespace"))
	}
	return strings.Join(parts, i18n.T("；", "; "))
}

func netFix(f facts, netOK, sharedOK bool) string {
	if !sharedOK {
		return i18n.T("先拿到 root 与挂载命名空间，网络模式才有意义", "get root and the mount namespace first for network modes to matter")
	}
	var fix []string
	if !netOK {
		fix = append(fix, i18n.T("内核没编 CONFIG_NET_NS 或被策略拒绝：无网络模式（只有 lo）建不起来，", "kernel lacks CONFIG_NET_NS or policy denied it: no-network mode (lo only) cannot be set up,")+
			i18n.T("只能用共享 Android 网络（abox start ... -net）", "only shared Android network works (abox start ... -net)"))
	}
	return strings.Join(fix, i18n.T("；", "; "))
}

// suggestCommand 拼一条现在真的能跑起来的命令。
//
// 网络优先推荐共享模式：隔离模式还取决于 ROM 是否放行转发，
// 而那件事 abox 控制不了（README 里记了实测结论）。
func suggestCommand(v *checkVerdict, sc sourceCheck) string {
	if !contains(v.Modes, i18n.T("类 chroot", "chroot-like")) && contains(v.Modes, i18n.T("UML 独立内核", "UML independent kernel")) {
		return umlSuggestCommand(v, sc)
	}
	src := i18n.T("<rootfs 目录>", "<rootfs directory>")
	if sc.given && sc.ok {
		src = sc.info
		if i := strings.IndexByte(sc.info, ' '); i > 0 {
			src = sc.info[:i]
		}
	}
	net := ""
	if contains(v.Network, i18n.T("共享 Android 网络", "Shared Android network")) {
		net = " -net"
	}
	return i18n.Sprintf("abox start -r %s -n <别名>%s", "abox start -r %s -n <alias>%s", src, net)
}

// probeHome 判断状态目录能不能用，但不创建它。
//
// 目录还不存在不算失败：start 会创建，只要往上找到一个可写的祖先目录就行。
// tmpfs 要判不通过——状态会随重启丢掉。
func probeHome(home string) (bool, string, string) {
	fs := fsName(home)
	if fs == "unknown" {
		for parent := home; parent != "/" && parent != ""; {
			parent = trimTail(parent)
			if parent == "/" {
				break
			}
			parent = parent[:strings.LastIndexByte(parent, '/')]
			if parent == "" {
				parent = "/"
			}
			if fsName(parent) != "unknown" && writable(parent) {
				if pfs := fsName(parent); pfs == "tmpfs" || pfs == "ramfs" {
					return false, home + i18n.T("（还不存在；上层 ", "(does not exist yet; parent ") + parent + i18n.T(" 在 ", " on ") + pfs + i18n.T(" 上）", ")"),
						i18n.T("状态目录要落在真实存储上：tmpfs 里的状态重启后也会丢", "state directory must be on real storage: state on tmpfs is lost on reboot")
				}
				return true, home + i18n.T("（还不存在，start 时创建；上层 ", "(does not exist yet, created at start; parent ") + parent +
					i18n.T(" 在 ", " on ") + fsName(parent) + i18n.T(" 上且可写）", " is writable)"), ""
			}
		}
		return false, home + i18n.T(" 不存在，而且往上找不到可写的目录", " does not exist, and no writable parent was found"),
			i18n.T("换 ABOX_HOME 到可写的真实存储，Android 上一般是 ", "set ABOX_HOME to writable real storage, usually ") + inst.HomeAndroid
	}
	if fs == "tmpfs" || fs == "ramfs" {
		return false, home + i18n.T("（", " (") + fs + i18n.T("）", ")"),
			i18n.T("状态目录要落在真实存储上：tmpfs 里的状态重启后会丢", "state directory must be on real storage: state on tmpfs is lost on reboot")
	}
	if !writable(home) {
		return false, home + i18n.T("（", " (") + fs + i18n.T("，不可写）", ", not writable)"), i18n.T("用 root 运行，或把 ABOX_HOME 换到自己可写的目录", "run as root, or set ABOX_HOME to a writable directory")
	}
	if _, err := inst.SocketPath("probe", "session.sock"); err != nil {
		return false, home + i18n.T("（", " (") + fs + i18n.T("，可写）", ", writable)"), err.Error()
	}
	return true, home + i18n.T("（", " (") + fs + i18n.T("，可写）", ", writable)"), ""
}

// probeSource 判断指定的 rootfs 目录现在能不能启动。
func probeSource(source string) (bool, string) {
	if st, err := os.Stat(source); err != nil {
		return false, source + i18n.T(" 不可用: ", " unavailable: ") + err.Error()
	} else if !st.IsDir() && strings.HasSuffix(source, "/") {
		return false, source + i18n.T(" 不是目录（结尾带 / 时按目录检查）", " is not a directory (checked as a directory when ending with /)")
	}
	if !isDir(source) {
		return false, source + i18n.T(" 不是目录：ext4 磁盘模式已移除，请用 rootfs 目录", " is not a directory: ext4 disk mode has been removed, use a rootfs directory")
	}
	if !img.DirLooksPopulated(source) {
		return false, source + i18n.T(" 里不像装了发行版", " does not look like a Linux distribution")
	}
	if fs := fsName(source); fs == "fuse" || fs == "sdcardfs" {
		return false, source + i18n.T(" 在 ", " on ") + fs + i18n.T(" 上，不支持 chroot", " filesystem, which does not support chroot")
	}
	return true, img.DirSummary(source)
}

func selinuxContext() string {
	b, err := os.ReadFile("/proc/self/attr/current")
	if err != nil {
		return ""
	}
	return cstr(b)
}

func isDir(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

func writable(path string) bool {
	return unix.Access(path, unix.W_OK|unix.X_OK) == nil
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func trimTail(p string) string {
	if len(p) > 1 && strings.HasSuffix(p, "/") {
		return p[:len(p)-1]
	}
	return p
}

// printCheck 渲染结论。
func printCheck(v *checkVerdict) {
	mark := map[bool]string{true: " OK ", false: "FAIL"}
	fmt.Printf("%s %s%s\n", paint("bold", i18n.T("abox 运行条件", "abox requirements")), paint("dim", v.Version),
		paint("dim", i18n.T("（状态目录 ", " (state directory ")+v.Home+i18n.T("）", ")")))
	for _, it := range v.Items {
		// 先排版再着色：padTo 数的是可见宽度，转义序列插进去会把表格排歪。
		line := "  " + paintMark(okLevel(it.OK), mark[it.OK]) + " " +
			paint("bold", padTo(it.Name, 10)) + " " + it.Info
		if !it.OK && it.Scope != "all" && it.Scope != "" {
			line += "  " + paint("dim", i18n.Sprintf("← 只影响%s", "← only affects %s", scopeName(it.Scope)))
		}
		fmt.Println(line)
		if !it.OK && it.Fix != "" {
			fmt.Printf("         %s\n", paint("dim", "-> "+it.Fix))
		}
	}
	if iso := v.CgroupIsolation; iso != nil {
		switch {
		case iso.Ready && iso.InheritedSeccomp:
			// 设备能做，这条路径用不上：说「设备支持 + 路径受限」，别写「未启用」。
			i18n.Printf("  %s %s 设备支持（cgroup（%s）+ seccomp user_notif）；", "  %s %s device supports (cgroup (%s) + seccomp user_notif);"+
				i18n.T("但当前进程继承了 seccomp 过滤器链，这条路径启动的实例不启用拦截层", "but the current process inherited a seccomp filter chain, so instances started this way do not enable the guard layer")+
				i18n.T("（从 adb / root 终端 / 开机服务启动才有）\n", "(only available when started from adb / a root shell / a boot service)\n"),
				paintMark("warn", "WARN"), paint("bold", padTo(i18n.T("进程隔离", "Process isolation"), 10)), iso.Path)
		case iso.Ready:
			i18n.Printf("  %s %s cgroup（%s）+ seccomp user_notif：跨 cgroup 的 kill/ptrace 等已拦截\n", "  %s %s cgroup (%s) + seccomp user_notif: cross-cgroup kill/ptrace etc. are blocked\n",
				paintMark("ok", " OK "), paint("bold", padTo(i18n.T("进程隔离", "Process isolation"), 10)), iso.Path)
		default:
			// 探针被打断 ≠ 设备不支持：这两种结论对用户的意义完全不同。
			info := i18n.T("未启用（保持原有行为）", "disabled (original behavior kept)")
			if iso.ContinueProbe == "blocked" {
				info = i18n.T("未能确认（保持原有行为）", "unconfirmed (original behavior kept)")
			}
			if iso.Detail != "" {
				info += i18n.T("：", ": ") + iso.Detail
			}
			fmt.Printf("  %s %s %s\n",
				paintMark("warn", "WARN"), paint("bold", padTo(i18n.T("进程隔离", "Process isolation"), 10)), info)
		}
	}
	fmt.Println()
	if !v.Runnable {
		fmt.Printf("%s %s\n", paint("fail", i18n.T("结论：现在起不来。", "Verdict: cannot start now.")),
			i18n.T("阻塞项：", "Blockers: ")+strings.Join(reasons(v.Blocked), i18n.T("；", "; ")))
		for _, it := range v.Notes {
			if it.Fix != "" {
				fmt.Printf("  %s %s\n", paint("dim", i18n.T("另外：", "Also: ")+it.Name+" ->"), paint("dim", it.Fix))
			}
		}
		fmt.Println(paint("dim", i18n.T("  逐项细节请看 abox doctor", "  For details, see abox doctor")))
		return
	}
	i18n.Printf("%s 来源方式：%s；运行模式：%s；网络：%s\n", "%s source: %s; mode: %s; network: %s\n", paint("ok", i18n.T("结论：可以运行。", "Verdict: ready to run.")),
		strings.Join(v.Sources, " / "), strings.Join(v.Modes, " / "), strings.Join(v.Network, " / "))
	if v.Suggest != "" {
		fmt.Printf("  %s %s\n", paint("info", i18n.T("照抄：", "Copy this: ")), v.Suggest)
	}
	if v.UMLSuggest != "" && v.UMLSuggest != v.Suggest {
		fmt.Printf("  %s %s\n", paint("info", i18n.T("UML：", "UML: ")), v.UMLSuggest)
	}
	if v.Degraded != "" {
		fmt.Printf("  %s %s\n", paint("warn", i18n.T("提示：", "Tip: ")), v.Degraded)
	}
	fmt.Println(paint("dim", i18n.T("  逐项细节（SELinux、DNS、实例残留）请看 abox doctor", "  For details (SELinux, DNS, instance residue), see abox doctor")))
}

// okLevel 把布尔结论映射到颜色级别。
func okLevel(ok bool) string {
	if ok {
		return "ok"
	}
	return "fail"
}

// padTo 按可见宽度补空格：一个汉字占两列，用 %-8s 会把「命名空间」这类中文名排歪。
func padTo(s string, width int) string {
	w := 0
	for _, r := range s {
		if r > 0x2E80 {
			w++
		}
		w++
	}
	if w >= width {
		return s
	}
	return s + strings.Repeat(" ", width-w)
}

// reasons 把阻塞项压成短句：Info 里常带分号、逗号与括号补充，结论行只留第一个子句。
func reasons(items []checkItem) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		why := it.Info
		seps := []string{i18n.T("；", ";"), i18n.T("，", ","), i18n.T("（", "(")}
		for _, sep := range seps {
			if i := strings.Index(why, sep); i >= 0 {
				why = why[:i]
			}
		}
		out = append(out, it.Name+" "+why)
	}
	return out
}

func scopeName(scope string) string {
	switch scope {
	case "net":
		return i18n.T("网络能力", "Network capabilities")
	case "source":
		return i18n.T("这次指定的来源", "Source specified this time")
	case "uml":
		return i18n.T("UML 模式", "UML mode")
	default:
		return scope
	}
}
