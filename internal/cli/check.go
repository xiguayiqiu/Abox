package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"abox/internal/daemon"
	"abox/internal/img"
	"abox/internal/inst"
	"abox/internal/loopdev"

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
		Use:   "check [-i <磁盘或 rootfs 目录>]",
		Short: "检查是否满足 abox 的运行条件，并给出可用的启动方式",
		Long: `只看结论的检查：告诉你这台机器能不能跑、能以哪种来源（ext4 磁盘 / rootfs 目录）跑、能用哪些网络模式，
以及不满足时下一步该做什么。

逐项细节（SELinux 上下文、loop 设备清单、DNS 上游、实例残留等）用 abox doctor；
本命令是它前面的那道闸门，退出码就是结论：0 表示可以启动，1 表示现在起不来。

输出在终端下按级别着色（通过绿 / 警告黄 / 不通过红 / 建议暗色）；
管道、重定向与 -j 始终是纯文本。ABOX_COLOR=0 强制关闭，=1 强制开启。

判定规则：
  - root 与挂载命名空间是底线，缺一样就什么都跑不了
  - loop 设备不可用或内核没有 ext4 时，只是磁盘模式不可用，rootfs 目录模式照常
  - 网络命名空间不可用时，只剩共享 Android 网络这一种模式
  - 没有网络命名空间时只剩共享 Android 网络一种模式`,
		Args: cobra.NoArgs,
		Example: `  abox check                      # 只看这台机器
  abox check -i /data/alpine.ext4 # 顺带判断这块来源能不能用
  abox check -i alpine-rootfs/    # 目录来源
  abox check -j                   # JSON，给网站和 App 用`,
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
	cmd.Flags().StringVarP(&source, "image", "i", "", "顺带检查这个 Ext4 磁盘或 rootfs 目录")
	cmd.Flags().BoolVarP(&jsonOut, "json", "j", false, "输出 JSON")
	return cmd
}

// checkItem 是一条运行条件。
type checkItem struct {
	Name  string `json:"name"`
	OK    bool   `json:"ok"`
	Info  string `json:"info,omitempty"`
	Fix   string `json:"fix,omitempty"`
	Scope string `json:"scope,omitempty"` // 只影响这一种能力时标注：disk / dir / net
}

// checkVerdict 是 abox check 的结论。
type checkVerdict struct {
	Version  string      `json:"abox_version"`
	Home     string      `json:"home"`
	Items    []checkItem `json:"checks"`
	Runnable bool        `json:"runnable"`
	Sources  []string    `json:"sources,omitempty"` // ext4 / rootfs 目录
	Network  []string    `json:"network,omitempty"` // none / shared / isolated
	Suggest  string      `json:"suggest,omitempty"`
	Blocked  []checkItem `json:"blocked,omitempty"`
	Notes    []checkItem `json:"notes,omitempty"`
	// Degraded 说明「能跑但少了一层隔离」，例如内核没编 CONFIG_IPC_NS。
	Degraded string `json:"degraded,omitempty"`
}

// facts 是判定用的原始结论，全部来自系统探测。
type facts struct {
	rootOK   bool
	selinux  string // Enforcing / Permissive / 空表示没有 SELinux
	nsOK     map[string]bool
	homeOK   bool
	homeInfo string
	homeFix  string
	loopOK   bool
	loopInfo string
	loopFix  string
	ext4OK   bool
}

// sourceCheck 是对 -i 指定来源的判断结果。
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
	return decide(collectFacts(source), checkGivenSource(source))
}

func collectFacts(source string) facts {
	f := facts{rootOK: unix.Geteuid() == 0, nsOK: map[string]bool{}}
	if b, err := os.ReadFile("/sys/fs/selinux/enforce"); err == nil && len(b) > 0 {
		f.selinux = map[bool]string{true: "Enforcing", false: "Permissive"}[b[0] == '1']
	}
	for _, st := range daemon.ProbeNamespaces() {
		f.nsOK[st.Key] = st.OK
	}
	f.homeOK, f.homeInfo, f.homeFix = probeHome(inst.Home())
	loop := loopdev.Probe(source)
	f.loopOK = loop.Usable()
	f.loopFix = "磁盘方式需要 loop 设备；没有可用的就用 rootfs 目录：abox start -r <目录> -n <别名>"
	switch {
	case loop.Total == 0:
		f.loopInfo = "内核里一个 loop 设备都没有"
	case loop.Free > 0 && loop.Zombies > 0:
		f.loopInfo = fmt.Sprintf("%d 空闲 / %d 存在（另有 %d 个绑着已消失的文件，可回收）",
			loop.Free, loop.Total, loop.Zombies)
	case loop.Free > 0:
		f.loopInfo = fmt.Sprintf("%d 空闲 / %d 存在", loop.Free, loop.Total)
	case loop.Zombies > 0:
		f.loopInfo = fmt.Sprintf("%d 个全部被占用，其中 %d 个绑着已消失的文件可回收", loop.Total, loop.Zombies)
	case f.loopOK:
		f.loopInfo = fmt.Sprintf("%d 个全部被占用，但内核允许动态新建", loop.Total)
	default:
		f.loopInfo = fmt.Sprintf("%d 个全部被占用，内核也不允许动态新建", loop.Total)
	}
	f.ext4OK = kernelHas("ext4")
	// 有设备号不等于能用：/data 用 fscrypt/inlinecrypt 加密的原机，
	// loop 能绑上但每个 bio 都回 EIO，只有真读一次才看得出来。
	if f.loopOK && f.rootOK {
		if err := loopdev.SelfTest(inst.StagingDir()); err != nil {
			f.loopOK = false
			if errors.Is(err, loopdev.ErrIOBlocked) {
				f.loopInfo = "能绑定但内核读写返回 I/O error（/data 加密的原机型常见）"
				f.loopFix = "这台机器的内核不允许用 loop 挂文件，磁盘方式不可用：" +
					"改用 rootfs 目录方式 abox start -r <目录> -n <别名>"
			} else {
				f.loopInfo = "读写自检失败: " + strings.SplitN(err.Error(), "\n", 2)[0]
			}
		}
	}
	return f
}

func checkGivenSource(source string) sourceCheck {
	if source == "" {
		return sourceCheck{}
	}
	sc := sourceCheck{given: true, dir: isDir(source)}
	sc.ok, sc.info = probeSource(source)
	if !sc.ok {
		sc.fix = "确认路径正确：磁盘要已经 abox img mkfs 并灌过 rootfs，目录要已经解包出发行版"
	}
	return sc
}

// decide 把事实折算成结论。纯函数，便于单测各种「缺一样东西」的组合。
func decide(f facts, sc sourceCheck) *checkVerdict {
	v := &checkVerdict{Version: Version, Home: inst.Home()}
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
	nsInfo, nsFix := nsReport(f, mountOK, netOK)
	add(checkItem{Name: "命名空间", OK: mountOK, Info: nsInfo, Fix: nsFix, Scope: "all"})

	add(checkItem{Name: "状态目录", OK: f.homeOK, Info: f.homeInfo, Fix: f.homeFix, Scope: "all"})

	add(checkItem{Name: "loop 设备", OK: f.loopOK, Info: f.loopInfo, Scope: "disk", Fix: f.loopFix})
	add(checkItem{Name: "ext4 支持", OK: f.ext4OK, Info: ext4Note(f.ext4OK), Scope: "disk",
		Fix: "内核没有 ext4 时磁盘方式不可用；rootfs 目录方式不需要 ext4"})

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
		if f.loopOK && f.ext4OK && !(sc.given && !sc.dir && !sc.ok) {
			v.Sources = append(v.Sources, "ext4")
		}
		if !(sc.given && sc.dir && !sc.ok) {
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
		// ipc/uts 缺失不影响可用性，但必须说出来：用户要知道容器少了一层隔离。
		var soft []string
		for _, k := range []string{"ipc", "uts"} {
			if !f.nsOK[k] {
				soft = append(soft, k)
			}
		}
		if len(soft) > 0 {
			v.Degraded = "内核不提供 " + strings.Join(soft, "/") +
				" 命名空间：启动时自动退让，容器与 Android 共享对应的部分，其余隔离照常"
		}
		return v
	}
	for _, it := range v.Items {
		if it.OK || it.Scope == "disk" || it.Scope == "source" {
			continue
		}
		if it.Scope == "" || it.Scope == "all" {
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

// nsReport 说明命名空间探测结果；非 root 时不给「内核没编」这种误导性建议。
func nsReport(f facts, mountOK, netOK bool) (string, string) {
	var good, bad []string
	var info string
	for _, k := range []string{"mount", "net", "ipc", "uts"} {
		if f.nsOK[k] {
			good = append(good, k)
			continue
		}
		bad = append(bad, k)
	}
	switch {
	case len(bad) == 0:
		info = "mount/net/ipc/uts 全部可用"
	case len(good) == 0:
		info = "全部不可用：" + strings.Join(bad, "/")
	default:
		info = "可用 " + strings.Join(good, "/") + "；不可用 " + strings.Join(bad, "/")
	}
	if !f.rootOK {
		return info + "（非 root 下探测一律被拒，结果不代表内核能力）",
			"先 su 或 sudo，再重新判断命名空间"
	}
	switch {
	case !mountOK:
		return info, "没有挂载命名空间就不能安全 chroot：确认已进 root 域；" +
			"仍失败说明内核没编 CONFIG_NAMESPACES 或被 SELinux 策略拒绝，看 abox doctor"
	case !netOK:
		return info, "网络命名空间不可用（多半是 CONFIG_NET_NS）：只能用共享 Android 网络 abox start ... -net"
	case len(bad) > 0:
		return info + "（缺少项 abox 会自动退让，只少掉对应隔离）", ""
	}
	return info, ""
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
	src := "<rootfs.ext4 或 rootfs 目录>"
	flag := ""
	if sc.given && sc.ok {
		src = sc.info
		if i := strings.IndexByte(sc.info, ' '); i > 0 {
			src = sc.info[:i]
		}
		if sc.dir {
			flag = "-r "
		}
	}
	if !contains(v.Sources, "ext4") {
		flag = "-r "
		if !sc.given || !sc.ok || !sc.dir {
			src = "<rootfs 目录>"
		}
	}
	net := ""
	if contains(v.Network, "共享 Android 网络") {
		net = " -net"
	}
	return fmt.Sprintf("abox start %s%s -n <别名>%s", flag, src, net)
}

// probeHome 判断状态目录能不能用，但不创建它。
//
// 目录还不存在不算失败：start 会创建，只要往上找到一个可写的祖先目录就行。
// tmpfs 要判不通过——loop 设备在那里绑不上（ENOTBLK），状态也会随重启丢掉。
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
						"状态目录要落在真实存储上：tmpfs 里 loop 设备会报 ENOTBLK，重启后状态也会丢"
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
			"状态目录要落在真实存储上：tmpfs 里 loop 设备会报 ENOTBLK，重启后状态也会丢"
	}
	if !writable(home) {
		return false, home + "（" + fs + "，不可写）", "用 root 运行，或把 ABOX_HOME 换到自己可写的目录"
	}
	if _, err := inst.SocketPath("probe", "session.sock"); err != nil {
		return false, home + "（" + fs + "，可写）", err.Error()
	}
	return true, home + "（" + fs + "，可写）", ""
}

// probeSource 判断指定的来源现在能不能启动。
func probeSource(source string) (bool, string) {
	if st, err := os.Stat(source); err != nil {
		return false, source + " 不可用: " + err.Error()
	} else if !st.IsDir() && strings.HasSuffix(source, "/") {
		return false, source + " 不是目录（结尾带 / 时按目录检查）"
	}
	if isDir(source) {
		if !img.DirLooksPopulated(source) {
			return false, source + " 里不像装了发行版"
		}
		if fs := fsName(source); fs == "fuse" || fs == "sdcardfs" {
			return false, source + " 在 " + fs + " 上，不支持 chroot"
		}
		return true, img.DirSummary(source)
	}
	if !img.HasFS(source) {
		return false, source + " 里没有 ext4 文件系统"
	}
	if !img.LooksPopulated(source) {
		return false, source + " 是块空盘（还没灌 rootfs）"
	}
	return true, img.Show(source)
}

func kernelHas(fs string) bool {
	b, err := os.ReadFile("/proc/filesystems")
	return err == nil && strings.Contains(string(b), fs)
}

func ext4Note(ok bool) string {
	if ok {
		return "内核支持 ext4"
	}
	return "内核没有 ext4"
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
	fmt.Println(paint("dim", "  逐项细节（SELinux、loop 清单、DNS、实例残留）请看 abox doctor"))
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
	case "disk":
		return "磁盘方式"
	case "net":
		return "网络能力"
	case "source":
		return "这次指定的来源"
	default:
		return scope
	}
}
