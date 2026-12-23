package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"abox/internal/daemon"
	"abox/internal/img"
	"abox/internal/inst"
	"abox/internal/vm"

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
		Use:   "check [-r <rootfs 目录>]",
		Short: "检查是否满足 abox 的运行条件，并给出可用的启动方式",
		Long: `只看结论的检查：告诉你这台机器能不能跑、怎么跑、能用哪些网络模式，
以及不满足时下一步该做什么。

逐项细节（SELinux 上下文、DNS 上游、实例残留等）用 abox doctor；
本命令是它前面的那道闸门，退出码就是结论：0 表示可以启动，1 表示现在起不来。

输出在终端下按级别着色（通过绿 / 警告黄 / 不通过红 / 建议暗色）；
管道、重定向与 -j 始终是纯文本。ABOX_COLOR=0 强制关闭，=1 强制开启。

判定规则：
  - root 与挂载命名空间是底线，缺一样就什么都跑不了
  - 来源只有 rootfs 目录一种（abox rootfs 解包得到）
  - 网络命名空间不可用时，只剩共享 Android 网络这一种模式`,
		Args: cobra.NoArgs,
		Example: `  abox check                       # 只看这台机器
  abox check -r /data/alpine-rootfs # 顺带判断这个目录能不能用
  abox check -j                    # JSON，给网站和 App 用`,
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
	cmd.Flags().StringVarP(&source, "rootfs", "r", "", "顺带检查这个 rootfs 目录")
	cmd.Flags().BoolVarP(&jsonOut, "json", "j", false, "输出 JSON")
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
	Version  string      `json:"abox_version"`
	Home     string      `json:"home"`
	Items    []checkItem `json:"checks"`
	Runnable bool        `json:"runnable"`
	Sources  []string    `json:"sources,omitempty"` // rootfs 目录
	Network  []string    `json:"network,omitempty"` // none / shared
	Suggest  string      `json:"suggest,omitempty"`
	Blocked  []checkItem `json:"blocked,omitempty"`
	Notes    []checkItem `json:"notes,omitempty"`
	// Degraded 说明「能跑但少了一层隔离」，例如内核没编 CONFIG_IPC_NS。
	Degraded string `json:"degraded,omitempty"`
	// Namespaces 是全部 Linux 内核命名空间的探测与需求分类（需要 / 可忽略 / 不需要）。
	Namespaces []daemon.NSStatus `json:"namespaces,omitempty"`
	// CgroupIsolation 是基于 cgroup 归属 + seccomp user_notif 的进程隔离探测结果。
	CgroupIsolation *daemon.CgroupIsolationStatus `json:"cgroup_isolation,omitempty"`
	// PKVMAVF 是设备对 Android pKVM + AVF 虚拟化能力的探测结果。
	PKVMAVF *vm.PKVMAVFStatus `json:"pkvm_avf,omitempty"`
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
	// pkvmAVF 是 Android pKVM + AVF 能力探测结果；nil 表示没探测。
	pkvmAVF *vm.PKVMAVFStatus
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
	avf := vm.ProbePKVMAVF()
	f.pkvmAVF = &avf
	return f
}

func checkGivenSource(source string) sourceCheck {
	if source == "" {
		return sourceCheck{}
	}
	sc := sourceCheck{given: true, dir: isDir(source)}
	sc.ok, sc.info = probeSource(source)
	if !sc.ok {
		sc.fix = "确认路径是一个已经解包出发行版的 rootfs 目录：abox rootfs <压缩包> <目录>"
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
	if f.pkvmAVF != nil {
		avf := *f.pkvmAVF
		v.PKVMAVF = &avf
	}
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
		Fix:  "start / stop 需要 root：Android 上 su（Magisk/APatch/KernelSU），PC 上 sudo"})

	// 非 root 时 unshare 一律被拒，不该把它说成「内核没编命名空间」。
	nsInfo, nsFix := nsReport(f, v.Namespaces)
	add(checkItem{Name: "命名空间", OK: mountOK, Info: nsInfo, Fix: nsFix, Scope: "all"})

	add(checkItem{Name: "状态目录", OK: f.homeOK, Info: f.homeInfo, Fix: f.homeFix, Scope: "all"})

	sharedOK := f.rootOK && mountOK
	add(checkItem{Name: "网络模式", OK: sharedOK, Scope: "net",
		Info: netModeNote(f, netOK, sharedOK),
		Fix:  netFix(f, netOK, sharedOK)})

	if sc.given {
		add(checkItem{Name: "来源", OK: sc.ok, Info: sc.info, Fix: sc.fix, Scope: "source"})
	}

	// 能力集合：底线（root + 挂载空间 + 状态目录）不满足时什么都不给。
	bottom := f.rootOK && mountOK && f.homeOK
	if bottom {
		if !(sc.given && !sc.ok) {
			v.Sources = append(v.Sources, "rootfs 目录")
		}
		if netOK {
			v.Network = append(v.Network, "无网络（仅 lo）")
		}
		if sharedOK {
			v.Network = append(v.Network, "共享 Android 网络")
		}
	}
	v.Runnable = len(v.Sources) > 0 && len(v.Network) > 0
	if v.Runnable {
		v.Suggest = suggestCommand(v, sc)
		// ipc/uts/cgroup 缺失不影响可用性，但必须说出来：用户要知道容器少了一层隔离。
		var soft []string
		for _, k := range []string{"ipc", "uts", "cgroup"} {
			if !f.nsOK[k] {
				soft = append(soft, k)
			}
		}
		var degraded []string
		if len(soft) > 0 {
			degraded = append(degraded, "内核不提供 "+strings.Join(soft, "/")+
				" 命名空间：启动时自动退让，容器与 Android 共享对应的部分，其余隔离照常")
		}
		// 进程隔离分两种退让，别混成一句「未启用」：
		//   - 设备不支持：跨 cgroup 的拦截整体退让；
		//   - 设备支持但这条路径用不上（继承了外来 seccomp 链）：实例里那层拦截不会生效。
		if iso := v.CgroupIsolation; iso != nil {
			switch {
			case iso.Ready && iso.InheritedSeccomp:
				degraded = append(degraded, "进程隔离：设备支持（cgroup + seccomp user_notif），"+
					"但当前进程继承了 Android 应用级 seccomp 过滤器链，这条路径启动的实例不启用拦截层"+
					"（跨 cgroup 的 kill/ptrace 等不会被拦截）；从 adb / root 终端 / 开机服务启动才有")
			case !iso.Ready && iso.ContinueProbe == "blocked":
				degraded = append(degraded, "进程隔离未能确认：CONTINUE 探针被 SIGSYS 打断"+
					"（多半是继承了 Android 应用级 seccomp 过滤器链），设备能力未知；"+
					"跨 cgroup 的 kill/ptrace 等不会被拦截")
			case !iso.Ready:
				msg := "进程隔离未启用：保持原有行为，跨 cgroup 的 kill/ptrace 等不会被拦截"
				if iso.Detail != "" {
					msg += "（" + iso.Detail + "）"
				}
				degraded = append(degraded, msg)
			}
		}
		if len(degraded) > 0 {
			v.Degraded = strings.Join(degraded, "；")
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
		out += "，SELinux " + f.selinux
	}
	if ctx := selinuxContext(); ctx != "" {
		out += "，上下文 " + ctx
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
			list[i].Err = "operation not permitted（非 root 下探测被拒）"
		}
	}
	return list
}

// nsReport 说明全部内核命名空间的支持情况与需求分类。
// 非 root 时不给「内核没编」这种误导性建议。
func nsReport(f facts, namespaces []daemon.NSStatus) (string, string) {
	if len(namespaces) == 0 {
		return "无法探测命名空间", "先 su 或 sudo，再重新判断命名空间"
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
		info = fmt.Sprintf("Linux 内核命名空间全部支持（最佳情况）：%d/%d 可用",
			okCount, len(namespaces))
	} else {
		info = fmt.Sprintf("内核空间支持 %d/%d：%s，%s，%s",
			okCount, len(namespaces),
			nsCatText("需要", needBad), nsCatText("可忽略", ignBad), nsCatText("不需要", unusedBad))
	}
	if !f.rootOK {
		return info + "（非 root 下探测一律被拒，结果不代表内核能力）",
			"先 su 或 sudo，再重新判断命名空间"
	}
	switch {
	case contains(needBad, "mount"):
		return info, "没有挂载命名空间就不能安全 chroot：确认已进 root 域；" +
			"仍失败说明内核没编 CONFIG_NAMESPACES 或被 SELinux 策略拒绝，看 abox doctor"
	case contains(ignBad, "net"):
		return info, "网络命名空间不可用（多半是 CONFIG_NET_NS）：只能用共享 Android 网络 abox start ... -net"
	case len(ignBad) > 0:
		return info + "（缺少项 abox 会自动退让，只少掉对应隔离）", ""
	}
	return info, ""
}

// nsCatText 把一类命名空间的缺失压成短句。
func nsCatText(label string, bad []string) string {
	if len(bad) == 0 {
		return label + "全可用"
	}
	return label + "缺 " + strings.Join(bad, "/")
}

func netModeNote(f facts, netOK, sharedOK bool) string {
	var parts []string
	switch {
	case !f.rootOK:
		parts = append(parts, "无网络/隔离模式需要 root 才能判断")
	case netOK:
		parts = append(parts, "无网络（仅 lo）可用")
	default:
		parts = append(parts, "无网络模式不可用（没有网络命名空间）")
	}
	if sharedOK {
		parts = append(parts, "共享 Android 网络可用")
	} else {
		parts = append(parts, "共享 Android 网络也需要 root 与挂载命名空间")
	}
	return strings.Join(parts, "；")
}

func netFix(f facts, netOK, sharedOK bool) string {
	if !sharedOK {
		return "先拿到 root 与挂载命名空间，网络模式才有意义"
	}
	var fix []string
	if !netOK {
		fix = append(fix, "内核没编 CONFIG_NET_NS 或被策略拒绝：无网络模式（只有 lo）建不起来，"+
			"只能用共享 Android 网络（abox start ... -net）")
	}
	return strings.Join(fix, "；")
}

// suggestCommand 拼一条现在真的能跑起来的命令。
//
// 网络优先推荐共享模式：隔离模式还取决于 ROM 是否放行转发，
// 而那件事 abox 控制不了（README 里记了实测结论）。
func suggestCommand(v *checkVerdict, sc sourceCheck) string {
	src := "<rootfs 目录>"
	if sc.given && sc.ok {
		src = sc.info
		if i := strings.IndexByte(sc.info, ' '); i > 0 {
			src = sc.info[:i]
		}
	}
	net := ""
	if contains(v.Network, "共享 Android 网络") {
		net = " -net"
	}
	return fmt.Sprintf("abox start -r %s -n <别名>%s", src, net)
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
					return false, home + "（还不存在；上层 " + parent + " 在 " + pfs + " 上）",
						"状态目录要落在真实存储上：tmpfs 里的状态重启后也会丢"
				}
				return true, home + "（还不存在，start 时创建；上层 " + parent +
					" 在 " + fsName(parent) + " 上且可写）", ""
			}
		}
		return false, home + " 不存在，而且往上找不到可写的目录",
			"换 ABOX_HOME 到可写的真实存储，Android 上一般是 " + inst.HomeAndroid
	}
	if fs == "tmpfs" || fs == "ramfs" {
		return false, home + "（" + fs + "）",
			"状态目录要落在真实存储上：tmpfs 里的状态重启后会丢"
	}
	if !writable(home) {
		return false, home + "（" + fs + "，不可写）", "用 root 运行，或把 ABOX_HOME 换到自己可写的目录"
	}
	if _, err := inst.SocketPath("probe", "session.sock"); err != nil {
		return false, home + "（" + fs + "，可写）", err.Error()
	}
	return true, home + "（" + fs + "，可写）", ""
}

// probeSource 判断指定的 rootfs 目录现在能不能启动。
func probeSource(source string) (bool, string) {
	if st, err := os.Stat(source); err != nil {
		return false, source + " 不可用: " + err.Error()
	} else if !st.IsDir() && strings.HasSuffix(source, "/") {
		return false, source + " 不是目录（结尾带 / 时按目录检查）"
	}
	if !isDir(source) {
		return false, source + " 不是目录：ext4 磁盘模式已移除，请用 rootfs 目录"
	}
	if !img.DirLooksPopulated(source) {
		return false, source + " 里不像装了发行版"
	}
	if fs := fsName(source); fs == "fuse" || fs == "sdcardfs" {
		return false, source + " 在 " + fs + " 上，不支持 chroot"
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
	fmt.Printf("%s %s%s\n", paint("bold", "abox 运行条件"), paint("dim", v.Version),
		paint("dim", "（状态目录 "+v.Home+"）"))
	for _, it := range v.Items {
		// 先排版再着色：padTo 数的是可见宽度，转义序列插进去会把表格排歪。
		line := "  " + paintMark(okLevel(it.OK), mark[it.OK]) + " " +
			paint("bold", padTo(it.Name, 10)) + " " + it.Info
		if !it.OK && it.Scope != "all" && it.Scope != "" {
			line += "  " + paint("dim", fmt.Sprintf("← 只影响%s", scopeName(it.Scope)))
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
			fmt.Printf("  %s %s 设备支持（cgroup（%s）+ seccomp user_notif）；"+
				"但当前进程继承了 seccomp 过滤器链，这条路径启动的实例不启用拦截层"+
				"（从 adb / root 终端 / 开机服务启动才有）\n",
				paintMark("warn", "WARN"), paint("bold", padTo("进程隔离", 10)), iso.Path)
		case iso.Ready:
			fmt.Printf("  %s %s cgroup（%s）+ seccomp user_notif：跨 cgroup 的 kill/ptrace 等已拦截\n",
				paintMark("ok", " OK "), paint("bold", padTo("进程隔离", 10)), iso.Path)
		default:
			// 探针被打断 ≠ 设备不支持：这两种结论对用户的意义完全不同。
			info := "未启用（保持原有行为）"
			if iso.ContinueProbe == "blocked" {
				info = "未能确认（保持原有行为）"
			}
			if iso.Detail != "" {
				info += "：" + iso.Detail
			}
			fmt.Printf("  %s %s %s\n",
				paintMark("warn", "WARN"), paint("bold", padTo("进程隔离", 10)), info)
		}
	}
	if avf := v.PKVMAVF; avf != nil {
		if avf.Supported {
			fmt.Printf("  %s %s %s\n",
				paintMark("ok", " OK "), paint("bold", padTo("pKVM+AVF", 10)), avf.Detail)
		} else {
			info := "不支持"
			if avf.Detail != "" {
				info += "：" + avf.Detail
			}
			info += "（Android 虚拟化能力，不影响容器使用）"
			fmt.Printf("  %s %s %s\n",
				paintMark("info", "INFO"), paint("bold", padTo("pKVM+AVF", 10)), info)
		}
	}
	fmt.Println()
	if !v.Runnable {
		fmt.Printf("%s %s\n", paint("fail", "结论：现在起不来。"),
			"阻塞项："+strings.Join(reasons(v.Blocked), "；"))
		for _, it := range v.Notes {
			if it.Fix != "" {
				fmt.Printf("  %s %s\n", paint("dim", "另外："+it.Name+" ->"), paint("dim", it.Fix))
			}
		}
		fmt.Println(paint("dim", "  逐项细节请看 abox doctor"))
		return
	}
	fmt.Printf("%s 来源方式：%s；网络：%s\n", paint("ok", "结论：可以运行。"),
		strings.Join(v.Sources, " / "), strings.Join(v.Network, " / "))
	if v.Suggest != "" {
		fmt.Printf("  %s %s\n", paint("info", "照抄："), v.Suggest)
	}
	if v.Degraded != "" {
		fmt.Printf("  %s %s\n", paint("warn", "提示："), v.Degraded)
	}
	fmt.Println(paint("dim", "  逐项细节（SELinux、DNS、实例残留）请看 abox doctor"))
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
		for _, sep := range []string{"；", "，", "（"} {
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
		return "网络能力"
	case "source":
		return "这次指定的来源"
	default:
		return scope
	}
}
