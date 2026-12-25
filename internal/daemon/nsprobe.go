package daemon

import (
	"abox/internal/i18n"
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
		return i18n.T("需要", "Required")
	case NSNeedIgnorable:
		return i18n.T("可忽略", "Optional")
	case NSNeedUnused:
		return i18n.T("不需要", "Not needed")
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

func nsItems() []nsItem {
	return []nsItem{
		{i18n.T("mount（CLONE_NEWNS）", "mount (CLONE_NEWNS)"), unix.CLONE_NEWNS, i18n.T("容器里的挂载不会漏回 Android", "Container mounts will not leak back to Android"), "mount", NSNeedRequired},
		{i18n.T("net（CLONE_NEWNET）", "net (CLONE_NEWNET)"), unix.CLONE_NEWNET, i18n.T("无网络模式（仅 lo）与独立网卡", "No-network mode (lo only) and independent NIC"), "net", NSNeedIgnorable},
		{i18n.T("ipc（CLONE_NEWIPC）", "ipc (CLONE_NEWIPC)"), unix.CLONE_NEWIPC, i18n.T("共享内存与信号量隔离", "Shared memory and semaphore isolation"), "ipc", NSNeedIgnorable},
		{i18n.T("uts（CLONE_NEWUTS）", "uts (CLONE_NEWUTS)"), unix.CLONE_NEWUTS, i18n.T("独立主机名", "Independent hostname"), "uts", NSNeedIgnorable},
		{i18n.T("pid（CLONE_NEWPID）", "pid (CLONE_NEWPID)"), unix.CLONE_NEWPID, i18n.T("独立进程视图（abox 刻意不做）", "Independent process view (abox deliberately does not do this)"), "pid", NSNeedUnused},
		{i18n.T("user（CLONE_NEWUSER）", "user (CLONE_NEWUSER)"), unix.CLONE_NEWUSER, i18n.T("用户 ID 映射（容器里就是 root，不做）", "User ID mapping (root in container, not done)"), "user", NSNeedUnused},
		{i18n.T("cgroup（CLONE_NEWCGROUP）", "cgroup (CLONE_NEWCGROUP)"), unix.CLONE_NEWCGROUP, i18n.T("cgroup 视图隔离：进程归属与内存/CPU 限额的前提，有就启用、缺了自动退让", "cgroup view isolation: prerequisite for process ownership and memory/CPU limits; enabled when available, falls back automatically"), "cgroup", NSNeedIgnorable},
		{i18n.T("time（CLONE_NEWTIME）", "time (CLONE_NEWTIME)"), unix.CLONE_NEWTIME, i18n.T("独立时钟偏移（abox 不用）", "Independent clock offset (not used by abox)"), "time", NSNeedUnused},
	}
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
	out := make([]NSStatus, 0, len(nsItems()))
	for _, it := range nsItems() {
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
	out := make([]NSStatus, 0, len(nsItems()))
	for _, it := range nsItems() {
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
	b.WriteString(i18n.T("启动容器会话进程失败：一次实例都没能拉起来\n", "Failed to start the container session process: not a single instance could be launched\n"))
	if len(tried) > 0 {
		b.WriteString(i18n.T("  已尝试的命名空间组合：\n    ", "  Namespace combinations tried:\n    ") + strings.Join(tried, "\n    ") + "\n")
	}
	if last != nil && isSelfPathErr(last) {
		b.WriteString(i18n.Sprintf("  这是 abox 自己的可执行文件问题（路径失效或不可执行），不是内核限制：\n", "  This is a problem with abox's own executable (path invalid or not executable), not a kernel limit:\n"+
			i18n.T("    当前路径 %s\n", "    Current path %s\n")+
			i18n.T("  处理：把二进制重新复制到固定位置，再确认它自己能跑；\n", "  Fix: copy the binary again to a fixed location and confirm it can run on its own;\n")+
			i18n.T("  用 cp 原地覆盖正在使用的二进制会让老进程的 /proc/self/exe 变成 (deleted)，先 abox stop 再覆盖。\n", "  overwriting a binary in place with cp makes the old process's /proc/self/exe (deleted), so run abox stop before overwriting.\n"),
			selfPath()))
		return errors.New(b.String())
	}
	bad := refused()
	switch {
	case len(bad) == 0:
		b.WriteString(i18n.T("  单独申请每个命名空间都能成功，说明是这几个一起申请时被拒", "Requesting each namespace individually succeeds, so the combination was rejected together") +
			i18n.T("（部分内核与 SELinux 策略有这个行为）。\n", "(some kernels and SELinux policies behave this way).\n"))
	default:
		b.WriteString(i18n.T("  这台机器不能新建：", "   cannot be created on this machine:") + labelsOf(bad) + "\n")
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
		b.WriteString(i18n.T("  没有挂载空间就不能安全 chroot（容器里的挂载会直接挂到 Android 上），abox 拒绝在这种条件下启动。\n", "   Without a mount namespace chroot cannot be safely set up (mounts inside the container would land directly on Android), so abox refuses to start under these conditions.\n"))
		b.WriteString(i18n.T("    1) 确认已经在 root 域里跑：su 之后再执行（getenforce=Enforcing 时 shell 域不允许 unshare）\n", "    1) Confirm you are in the root domain: run after su (the shell domain cannot unshare when getenforce=Enforcing)\n"))
		b.WriteString(i18n.T("    2) 在 root 管理器（Magisk/APatch/KernelSU）里给这个 shell 放行\n", "    2) Allow this shell in your root manager (Magisk/APatch/KernelSU)\n"))
		b.WriteString(i18n.T("    3) abox doctor 会逐项报告每个命名空间能不能建\n", "    3) abox doctor reports whether each namespace can be created\n"))
	case saw["net"]:
		b.WriteString(i18n.T("  网络空间建不起来，而「只有 lo」和「共享 Android 网络」是两种不同的承诺，\n", "   The network namespace cannot be created, while \"lo only\" and \"shared Android network\" are two different promises,\n"))
		b.WriteString(i18n.T("  abox 不会替你把不联网悄悄变成联网。这台机器上只能用共享网络：\n", "   abox will not silently turn an offline container into an online one. Only shared networking works here:\n"))
		b.WriteString(fmt.Sprintf("    abox start -r %s -n %s -net", m.Image, m.Name))
	default:
		b.WriteString(i18n.T("  单项都能建、一起建不行：先按最小组合试一次，确认不是某个组合被策略拒绝：\n", "   Each one works alone but not together: try the smallest combination first to check whether a combination was denied by policy:\n"))
		b.WriteString(fmt.Sprintf("    abox start -r %s -n %s -net\n", m.Image, m.Name))
		b.WriteString(i18n.T("  abox 已经在内部试过更小的组合（退让 uts/ipc/cgroup）仍失败，所以停在这里。\n", "   abox already tried smaller combinations internally (falling back on uts/ipc/cgroup) and still failed, so it stops here.\n"))
	}
	b.WriteString(i18n.T("  完整诊断：abox doctor -r ", "   Full diagnostics: abox doctor -r ") + m.Image)
	return b.String()
}

// degradeNote 解释这次启动退让了什么。
//
// 退让必须留在元数据里：`abox status` 与 `-j` 输出要能看出这个容器和 Android
// 共享了主机名/IPC，否则用户以为自己在隔离环境里。
func degradeNote(used nsAttempt, tried []string) string {
	miss := missingOf(used.flags)
	if miss == "" {
		miss = i18n.T("部分隔离", "partial isolation")
	}
	return i18n.Sprintf("这台机器不允许一次申请全部命名空间，holder 改用 unshare(%s)：%s没有生效，", "This machine does not allow requesting all namespaces at once; holder falls back to unshare(%s): %s did not take effect,"+
		i18n.T("挂载隔离照常。已试：%s", "mount isolation works as usual. Tried: %s"), used.label, miss, strings.Join(tried, " | "))
}

// missingOf 说明这组标志相对完整组合少了哪些隔离（探测收窄后依然说得准）。
func missingOf(flags uintptr) string {
	var miss []string
	if flags&unix.CLONE_NEWUTS == 0 {
		miss = append(miss, i18n.T("主机名隔离", "hostname isolation"))
	}
	if flags&unix.CLONE_NEWIPC == 0 {
		miss = append(miss, i18n.T("IPC 隔离", "IPC isolation"))
	}
	if flags&unix.CLONE_NEWCGROUP == 0 {
		miss = append(miss, i18n.T("cgroup 视图隔离", "cgroup view isolation"))
	}
	return strings.Join(miss, i18n.T("、", ", "))
}

func labelsOf(bad []nsItem) string {
	out := make([]string, 0, len(bad))
	for _, it := range bad {
		out = append(out, it.label)
	}
	return strings.Join(out, i18n.T("、", ", "))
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
		return i18n.T("operation not permitted（权限或 SELinux 拦截；确认已 su 进 root 域）", "operation not permitted (permission or SELinux block; confirm you are in the root domain via su)")
	case errors.Is(err, unix.EINVAL), errors.Is(err, syscall.EINVAL):
		return i18n.T("invalid argument（内核没编译这个命名空间，例如 CONFIG_NET_NS/IPC_NS/UTS_NS=n）", "invalid argument (kernel was built without this namespace, e.g. CONFIG_NET_NS/IPC_NS/UTS_NS=n)")
	case errors.Is(err, unix.ENOMEM), errors.Is(err, syscall.ENOMEM):
		return i18n.T("out of memory（命名空间资源不足）", "out of memory (insufficient namespace resources)")
	case errors.Is(err, syscall.ENOENT):
		return i18n.T("abox 可执行文件路径失效：", "abox executable path invalid:") + err.Error()
	}
	return err.Error()
}
