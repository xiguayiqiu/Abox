package daemon

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"syscall"

	"abox/internal/inst"

	"golang.org/x/sys/unix"
)

// nsAttempt 是一次「用这组 unshare 标志起 holder」的尝试。
type nsAttempt struct {
	flags uintptr
	label string
	full  bool // 是不是用户要的那一档（没有退让）
}

// nsAttempts 按隔离性从强到弱列出可尝试的组合。
//
// 挂载空间是底线：少了它，容器里的 tmpfs/proc/bind 会直接挂到 Android 自己头上。
// cgroup 视图隔离有就启用、没有就退让：完整组合放第一档，后面逐级降级，
// 即使 cgroup 被拒也还能保留 uts/ipc 的组合。
// 网络空间不退让——needNet（无网络模式）时只有带 CLONE_NEWNET 的那一档算数：
// 「出不去」和「能出去」是两种不同的承诺，不能偷偷降级成共享网络。
func nsAttempts(needNet bool) []nsAttempt {
	ns := uintptr(unix.CLONE_NEWNS)
	net := uintptr(unix.CLONE_NEWNET)
	suffix := ""
	if !needNet {
		net = 0
	} else {
		suffix = "+net"
	}
	cg := uintptr(unix.CLONE_NEWCGROUP)
	return []nsAttempt{
		{ns | unix.CLONE_NEWUTS | unix.CLONE_NEWIPC | cg | net, "mount+uts+ipc+cgroup" + suffix, true},
		{ns | unix.CLONE_NEWIPC | cg | net, "mount+ipc+cgroup" + suffix, false},
		{ns | unix.CLONE_NEWUTS | cg | net, "mount+uts+cgroup" + suffix, false},
		{ns | unix.CLONE_NEWUTS | unix.CLONE_NEWIPC | net, "mount+uts+ipc" + suffix, false},
		{ns | cg | net, "mount+cgroup" + suffix, false},
		{ns | unix.CLONE_NEWUTS | net, "mount+uts" + suffix, false},
		{ns | unix.CLONE_NEWIPC | net, "mount+ipc" + suffix, false},
		{ns | net, "mount" + suffix, false},
	}
}

// refineAttempts 用探测结果把剩下的尝试收窄成「不含被拒空间」的那些。
//
// 典型场景是原厂内核没编 CONFIG_IPC_NS：整组 unshare 直接 EINVAL，
// 盲试下一组还是带着 IPC，白跑两次 fork。mount 被拒时没有可用组合，
// 因为少了挂载空间就不能安全 chroot。
func refineAttempts(ats []nsAttempt, bad []nsItem) []nsAttempt {
	drop := uintptr(0)
	for _, it := range bad {
		switch it.key {
		case "ipc":
			drop |= unix.CLONE_NEWIPC
		case "uts":
			drop |= unix.CLONE_NEWUTS
		case "cgroup":
			drop |= unix.CLONE_NEWCGROUP
		case "net":
			drop |= unix.CLONE_NEWNET
		case "mount":
			return nil // 底线被拒，没有退让余地
		}
	}
	if drop == 0 {
		return ats // 单项都能建：可能是「一起申请被拒」，继续按阶梯降级
	}
	var out []nsAttempt
	seen := map[uintptr]bool{}
	for _, a := range ats {
		if a.flags&drop != 0 || seen[a.flags] {
			continue
		}
		seen[a.flags] = true
		a.full = false // 被探测收窄出来的组合，一律算退让
		out = append(out, a)
	}
	return out
}

// 命名空间对 abox 的三种需求档位：用户一眼能看出缺了哪项要紧、哪项能忽略、哪项根本不用。
//
//   - required  需要：缺了 abox 无法安全运行（只有 mount）
//   - ignorable 可忽略：缺了只少掉某种网络模式或一层隔离，启动时自动退让；
//     cgroup 视图隔离属于「有就启用、没有就退让」的那一档
//   - unused    不需要：Linux 内核提供，但 abox 刻意不用（PID/user/time）
const (
	NSNeedRequired  = "required"
	NSNeedIgnorable = "ignorable"
	NSNeedUnused    = "unused"
)

// NSNeedText 把需求档位翻成 CLI 直接给人看的中文标签。
func NSNeedText(need string) string {
	switch need {
	case NSNeedRequired:
		return "需要"
	case NSNeedIgnorable:
		return "可忽略"
	case NSNeedUnused:
		return "不需要"
	}
	return need
}

// nsItem 是单个命名空间的探测项与分类。
type nsItem struct {
	label string
	flag  uintptr
	// 这个空间对 abox 意味着什么，出错时直接写给用户看。
	meaning string
	key     string
	need    string
}

var nsItems = []nsItem{
	{"mount（CLONE_NEWNS）", unix.CLONE_NEWNS, "容器里的挂载不会漏回 Android", "mount", NSNeedRequired},
	{"net（CLONE_NEWNET）", unix.CLONE_NEWNET, "无网络模式（仅 lo）与独立网卡", "net", NSNeedIgnorable},
	{"ipc（CLONE_NEWIPC）", unix.CLONE_NEWIPC, "共享内存与信号量隔离", "ipc", NSNeedIgnorable},
	{"uts（CLONE_NEWUTS）", unix.CLONE_NEWUTS, "独立主机名", "uts", NSNeedIgnorable},
	{"pid（CLONE_NEWPID）", unix.CLONE_NEWPID, "独立进程视图（abox 刻意不做）", "pid", NSNeedUnused},
	{"user（CLONE_NEWUSER）", unix.CLONE_NEWUSER, "用户 ID 映射（容器里就是 root，不做）", "user", NSNeedUnused},
	{"cgroup（CLONE_NEWCGROUP）", unix.CLONE_NEWCGROUP, "cgroup 视图隔离：进程归属与内存/CPU 限额的前提，有就启用、缺了自动退让", "cgroup", NSNeedIgnorable},
	{"time（CLONE_NEWTIME）", unix.CLONE_NEWTIME, "独立时钟偏移（abox 不用）", "time", NSNeedUnused},
}

// NSStatus 是单个命名空间的探测结果。
type NSStatus struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Meaning string `json:"meaning"`
	// Need 是需求分类：required / ignorable / unused。
	Need string `json:"need"`
	OK   bool   `json:"ok"`
	Err  string `json:"err,omitempty"`
}

// NamespaceCatalog 返回全部 Linux 命名空间的静态分类（不含探测结果）。
func NamespaceCatalog() []NSStatus {
	out := make([]NSStatus, 0, len(nsItems))
	for _, it := range nsItems {
		out = append(out, NSStatus{
			Key: it.key, Label: it.label, Meaning: it.meaning, Need: it.need,
		})
	}
	return out
}

// ProbeNamespaces 逐项确认这台机器允许 abox 新建哪些命名空间。
//
// 必须在子进程里测：unshare 是 Go 在 fork 之后、exec 之前调的，
// 当前进程直接 unshare 会把自己也换出去。探针就是空角色 __nsprobe。
func ProbeNamespaces() []NSStatus {
	out := make([]NSStatus, 0, len(nsItems))
	for _, it := range nsItems {
		st := NSStatus{Key: it.key, Label: it.label, Meaning: it.meaning, Need: it.need}
		err := execUnshared(it.flag)
		st.OK = err == nil
		if err != nil {
			st.Err = describeNSErr(err)
		}
		out = append(out, st)
	}
	return out
}

// refused 返回启动真正会依赖的命名空间里哪些被拒（全部能建时返回空）。
//
// PID/user/time 不属于启动阶梯：它们探测失败也不能报成「启动不了」。
// cgroup 属于可退让的隔离层，失败时收窄组合即可。
func refused() []nsItem {
	return refusedFrom(ProbeNamespaces())
}

// refusedFrom 从一份探测结果里筛出影响 holder 启动的失败项。
func refusedFrom(list []NSStatus) []nsItem {
	var bad []nsItem
	for _, st := range list {
		if st.OK {
			continue
		}
		switch st.Key {
		case "mount", "net", "ipc", "uts", "cgroup":
			bad = append(bad, nsItem{label: st.Label, key: st.Key})
		}
	}
	return bad
}

func execUnshared(flags uintptr) error {
	cmd := exec.Command(selfPath(), "__nsprobe")
	cmd.SysProcAttr = &syscall.SysProcAttr{Unshareflags: flags}
	cmd.Stdout, cmd.Stderr = nil, nil
	err := cmd.Run()
	if err == nil {
		return nil
	}
	// 跑起来但退出码非 0 说明 unshare 是通的，问题在别处。
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return nil
	}
	return err
}

// RunNSProbe 是隐藏角色：真正的检查发生在子进程调用 unshare 的那一刻，
// 能走到 exec 就说明这个命名空间可用。
func RunNSProbe(args []string) error { return nil }

// holderStartError 把「启动容器会话进程失败」变成能照着处理的诊断。
//
// 失败原因基本就三类：没 su 进 root 域（EPERM）、内核没编对应命名空间（EINVAL）、
// 二进制被覆盖后 selfPath 失效（ENOENT）。下一步完全不同，所以必须分开说。
func holderStartError(m *inst.Meta, tried []string, last error) error {
	var b strings.Builder
	b.WriteString("启动容器会话进程失败：一次实例都没能拉起来\n")
	if len(tried) > 0 {
		b.WriteString("  已尝试的命名空间组合：\n    " + strings.Join(tried, "\n    ") + "\n")
	}
	if last != nil && isSelfPathErr(last) {
		b.WriteString(fmt.Sprintf("  这是 abox 自己的可执行文件问题（路径失效或不可执行），不是内核限制：\n"+
			"    当前路径 %s\n"+
			"  处理：把二进制重新复制到固定位置，再确认它自己能跑；\n"+
			"  用 cp 原地覆盖正在使用的二进制会让老进程的 /proc/self/exe 变成 (deleted)，先 abox stop 再覆盖。\n",
			selfPath()))
		return errors.New(b.String())
	}
	bad := refused()
	switch {
	case len(bad) == 0:
		b.WriteString("  单独申请每个命名空间都能成功，说明是这几个一起申请时被拒" +
			"（部分内核与 SELinux 策略有这个行为）。\n")
	default:
		b.WriteString("  这台机器不能新建：" + labelsOf(bad) + "\n")
	}
	b.WriteString(nsAdvice(m, bad))
	return errors.New(b.String())
}

// nsAdvice 给出可直接照抄的下一步命令。
//
// 关键约定：网络空间建不起来时不退让启动。「独立网络空间」和「共享 Android 网络」
// 是两种不同的承诺，只能让用户自己选。
func nsAdvice(m *inst.Meta, bad []nsItem) string {
	var b strings.Builder
	saw := map[string]bool{}
	for _, it := range bad {
		saw[it.key] = true
	}
	switch {
	case saw["mount"]:
		b.WriteString("  没有挂载空间就不能安全 chroot（容器里的挂载会直接挂到 Android 上），abox 拒绝在这种条件下启动。\n")
		b.WriteString("    1) 确认已经在 root 域里跑：su 之后再执行（getenforce=Enforcing 时 shell 域不允许 unshare）\n")
		b.WriteString("    2) 在 root 管理器（Magisk/APatch/KernelSU）里给这个 shell 放行\n")
		b.WriteString("    3) abox doctor 会逐项报告每个命名空间能不能建\n")
	case saw["net"]:
		b.WriteString("  网络空间建不起来，而「只有 lo」和「共享 Android 网络」是两种不同的承诺，\n")
		b.WriteString("  abox 不会替你把不联网悄悄变成联网。这台机器上只能用共享网络：\n")
		b.WriteString(fmt.Sprintf("    abox start -r %s -n %s -net", m.Image, m.Name))
	default:
		b.WriteString("  单项都能建、一起建不行：先按最小组合试一次，确认不是某个组合被策略拒绝：\n")
		b.WriteString(fmt.Sprintf("    abox start -r %s -n %s -net\n", m.Image, m.Name))
		b.WriteString("  abox 已经在内部试过更小的组合（退让 uts/ipc/cgroup）仍失败，所以停在这里。\n")
	}
	b.WriteString("  完整诊断：abox doctor -r " + m.Image)
	return b.String()
}

// degradeNote 解释这次启动退让了什么。
//
// 退让必须留在元数据里：`abox status` 与 `-j` 输出要能看出这个容器和 Android
// 共享了主机名/IPC，否则用户以为自己在隔离环境里。
func degradeNote(used nsAttempt, tried []string) string {
	miss := missingOf(used.flags)
	if miss == "" {
		miss = "部分隔离"
	}
	return fmt.Sprintf("这台机器不允许一次申请全部命名空间，holder 改用 unshare(%s)：%s没有生效，"+
		"挂载隔离照常。已试：%s", used.label, miss, strings.Join(tried, " | "))
}

// missingOf 说明这组标志相对完整组合少了哪些隔离（探测收窄后依然说得准）。
func missingOf(flags uintptr) string {
	var miss []string
	if flags&unix.CLONE_NEWUTS == 0 {
		miss = append(miss, "主机名隔离")
	}
	if flags&unix.CLONE_NEWIPC == 0 {
		miss = append(miss, "IPC 隔离")
	}
	if flags&unix.CLONE_NEWCGROUP == 0 {
		miss = append(miss, "cgroup 视图隔离")
	}
	return strings.Join(miss, "、")
}

func labelsOf(bad []nsItem) string {
	out := make([]string, 0, len(bad))
	for _, it := range bad {
		out = append(out, it.label)
	}
	return strings.Join(out, "、")
}

// isSelfPathErr 判断错误是「自身可执行文件不可用」而不是内核拒绝。
//
// 只认 fork/exec 阶段会出现的 errno：ENOENT（路径失效，例如 cp 覆盖后带 (deleted)）、
// EACCES（没执行权限）、ENOEXEC（架构不对，比如把 x86 二进制推上去了）。
// 注意不能用 os.ErrPermission 判断：`syscall.Errno.Is` 把 EPERM 也算成权限错误，
// 而 unshare 被拒正是 EPERM——那样会把内核限制误报成二进制坏了。
func isSelfPathErr(err error) bool {
	return errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.EACCES) ||
		errors.Is(err, syscall.ENOEXEC)
}

// describeNSErr 把 errno 翻成能照着处理的话。
func describeNSErr(err error) string {
	switch {
	case errors.Is(err, unix.EPERM), errors.Is(err, syscall.EPERM):
		return "operation not permitted（权限或 SELinux 拦截；确认已 su 进 root 域）"
	case errors.Is(err, unix.EINVAL), errors.Is(err, syscall.EINVAL):
		return "invalid argument（内核没编译这个命名空间，例如 CONFIG_NET_NS/IPC_NS/UTS_NS=n）"
	case errors.Is(err, unix.ENOMEM), errors.Is(err, syscall.ENOMEM):
		return "out of memory（命名空间资源不足）"
	case errors.Is(err, syscall.ENOENT):
		return "abox 可执行文件路径失效：" + err.Error()
	}
	return err.Error()
}
