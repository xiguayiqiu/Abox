package daemon

import (
	"abox/internal/i18n"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"abox/internal/inst"

	"golang.org/x/sys/unix"
)

// 资源限额与进程隔离都尽量只做 Android 侧最基本的兜底：
//   - 容器最多用 90% 的内存/CPU，留 10% 给系统；
//   - holder 与所有会话进程放进同一个实例 cgroup，跨组 kill/ptrace 由会话入口的
//     seccomp user_notif 拦截（见 guard.go），只允许操作本实例 cgroup 里的进程。
//
// 所有写入都按“能写就写、写不了只记日志”处理：Android 的 cgroup 树由 init 管，
// 不同 OEM 的 SELinux 策略不一样。cgroup 不可用时进程隔离整体退让、保持原有行为，
// 不让容器因此起不来。
const (
	cgroupCPUPeriodUS = 100000
	cgroupPercent     = 90
)

// cgroupV2Root 是 cgroup v2 统一层级的挂载点。
const cgroupV2Root = "/sys/fs/cgroup"

// cgroupV2Parents 按优先级排列可落子的 cgroup v2 父目录。
// Android 上 /sys/fs/cgroup/apps 是 App 子树，先试它；不行再退回根层。
var cgroupV2Parents = []string{cgroupV2Root + "/apps", cgroupV2Root}

// cgroupParents 返回可以落实例组的父目录，按优先级排列。
//
// 首选 /sys/fs/cgroup/apps：Android 上这是 App 子树，实例组放这里最干净——
// 不挂在任何 App 的组下面，宿主清理某个 App 时不会顺手把它删掉。
//
// 都不行时退回 holder 自己所在的组（base）：那正是 cgroup 命名空间的根，
// 在它下面建组、迁入一定被允许（同一 cpuset 域、命名空间内可见），
// 代价是实例组跟着那个 App 的组一起走。
func cgroupParents(base string) []string {
	out := append([]string{}, cgroupV2Parents...)
	if base != "" && base != "/" {
		out = append(out, filepath.Join(cgroupV2Root, base))
	}
	return out
}

// ownCgroupPath 返回当前进程在 cgroup v2 里的路径（相对 cgroupV2Root）。
//
// 没有 v2 层级、或读不出来时返回空串：没有退路就不给退路。
//
// 注意：cgroup 命名空间里这个路径是「相对命名空间根」的，不是全局路径——
// 所以 holder 不能自己算退路父目录，得由命名空间外的守护进程把全局路径传进来。
func ownCgroupPath() string {
	data, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return ""
	}
	return parseOwnCgroupPath(string(data))
}

// parseOwnCgroupPath 从 /proc/<pid>/cgroup 的内容里挑出 v2 统一层级的路径。
//
// v2 的行是 "0::/path"：层级号 0、控制器列表为空、路径相对 cgroup2 挂载点。
// 只有 v1 层级的机器返回空串——那种机器没有统一层级可退。
func parseOwnCgroupPath(data string) string {
	for _, raw := range strings.Split(data, "\n") {
		parts := strings.SplitN(strings.TrimSpace(raw), ":", 3)
		if len(parts) == 3 && parts[0] == "0" && parts[1] == "" {
			return parts[2]
		}
	}
	return ""
}

// memTotalBytes 从 /proc/meminfo 取 MemTotal（kB → 字节）。
func memTotalBytes() int64 {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.HasPrefix(line, "MemTotal:") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return 0
		}
		kb, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil || kb <= 0 {
			return 0
		}
		return kb * 1024
	}
	return 0
}

// memoryLimitBytes 是给容器留的内存上限：留 10% 给 Android。
func memoryLimitBytes(total int64) int64 {
	if total <= 0 {
		return 0
	}
	return total / 100 * cgroupPercent
}

// cpuQuotaUS 让容器最多用 90% 的 CPU 时间（period 内可用 quota 微秒）。
func cpuQuotaUS(cores int, period int64) int64 {
	if cores <= 0 || period <= 0 {
		return 0
	}
	return int64(cores) * period * cgroupPercent / 100
}

func cgroupName(alias string) string {
	return "abox-" + sanitizeLogPart(alias)
}

func writeCgroupFile(path, value string) error {
	return os.WriteFile(path, []byte(value), 0o644)
}

func moveToCgroup(dir string) error {
	return writeCgroupFile(filepath.Join(dir, "cgroup.procs"), strconv.Itoa(os.Getpid())+"\n")
}

// cgroupIdentity 记录本实例在 /proc/<pid>/cgroup 里的归属行。
//
// 进程隔离不靠“猜 PID 或命令行”，而是拿 cgroup 成员关系当唯一权威：
// 目标进程只要不在这些 cgroup 里，就视为 Android 宿主进程，不允许容器碰。
type cgroupIdentity struct {
	// procRoot 默认 /proc；单测可指向临时目录。
	procRoot string
	// name 是实例组名 abox-<别名>。
	name string
	// lines 是 holder 自己 /proc/self/cgroup 里属于本实例组的那几行，
	// 例如 "0::/apps/abox-alpine" 或 "3:cpu:/abox-alpine"。
	lines []string
}

// parseCgroupMembership 从 /proc/<pid>/cgroup 的内容里挑出归属于 name 的完整行。
//
// /proc/<pid>/cgroup 每行格式是 hierarchy:controllers:path，path 必须以完整的
// 组名结尾（避免 abox-x 误匹配 abox-xy）。返回完整行而不是只比较路径，是为了
// 同时区分 v1 的不同 hierarchy。
func parseCgroupMembership(data, name string) []string {
	var out []string
	for _, raw := range strings.Split(data, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, ":", 3)
		if len(parts) != 3 {
			continue
		}
		path := parts[2]
		if path == "/"+name || strings.HasSuffix(path, "/"+name) {
			out = append(out, line)
		}
	}
	return out
}

func readCgroupMembership(procRoot string, pid int, name string) ([]string, error) {
	if procRoot == "" {
		procRoot = "/proc"
	}
	data, err := os.ReadFile(filepath.Join(procRoot, strconv.Itoa(pid), "cgroup"))
	if err != nil {
		return nil, err
	}
	return parseCgroupMembership(string(data), name), nil
}

func newCgroupIdentity(procRoot string, pid int, name string) *cgroupIdentity {
	if procRoot == "" {
		procRoot = "/proc"
	}
	lines, err := readCgroupMembership(procRoot, pid, name)
	if err != nil || len(lines) == 0 {
		return nil
	}
	return &cgroupIdentity{procRoot: procRoot, name: name, lines: lines}
}

// containsPID 判断 pid 是否和 holder 处于同一个实例 cgroup。
//
// 读不到 /proc/<pid>/cgroup（进程已退出、被 hidepid 挡住等）一律按“不属于”
// 处理：宁可多拒一次，也不把宿主进程当成容器自己的放过去。
func (id *cgroupIdentity) containsPID(pid int) bool {
	if id == nil || pid <= 0 {
		return false
	}
	procRoot := id.procRoot
	if procRoot == "" {
		procRoot = "/proc"
	}
	data, err := os.ReadFile(filepath.Join(procRoot, strconv.Itoa(pid), "cgroup"))
	if err != nil {
		return false
	}
	have := map[string]bool{}
	for _, line := range parseCgroupMembership(string(data), id.name) {
		have[line] = true
	}
	if len(id.lines) == 0 {
		return false
	}
	// 必须与 holder 的每一条实例归属行都一致：只落在某一个控制器子树里的
	// 宿主进程不能因为路径同名就被当成容器进程。
	for _, want := range id.lines {
		if !have[want] {
			return false
		}
	}
	return true
}

// setupCgroups 在容器会话开始前把 holder 放进实例组；子进程 fork 后自动继承。
// 限额能成就成，进程归组另有一条不依赖 memory 控制器的兜底路径。
func (h *holder) setupCgroups() {
	h.cgMemoryDir = h.applyMemoryLimit()
	if h.cgMemoryDir == "" {
		h.cgMemoryDir = h.applyIsolationGroup()
	}
	// CPU 限额走三条互不依赖的路：谁能用这台机器，就走谁。
	//   - CFS 时间配额（cpu.cfs_* / cpu.max）：老内核的标准做法，Android 12+ 已经拿掉了；
	//   - cpuset 限核集合：真正限制「容器最多占多少 CPU」的手段；
	//   - uclamp 封顶：限制单任务可用的 CPU capacity（核选择/频率），不是时间配额。
	h.cgCPUDir = h.applyCFSQuota()
	h.cgCPUSetDir = h.applyCPUSet()
	h.cgUclampDir = h.applyUclamp()
	h.cgIdentity = newCgroupIdentity("/proc", os.Getpid(), cgroupName(h.name))
	// 进程隔离是否真正可用由 prepareProcessGuard 在启动时用探针确认；
	// 这里只负责把 cgroup 建好、把 holder 归组。
}

// prepareProcessGuard 在容器开始监听/.抓登录环境之前验证 user_notif 链路。
//
// 任何一环不支持都软退让：清掉 cgIdentity，后续会话不装守卫，行为与旧版一致；
// 已经建好的 cgroup（限额与回收）照旧保留。
//
// 退让原因要落到实例目录的 isolation.json：用户往往是在实例已经跑起来之后
// 才发现「这层没起来」，没有状态就只能去翻 holder.log。
func (h *holder) prepareProcessGuard() {
	iso := &inst.Isolation{
		Cgroup:    h.cgMemoryDir,
		CPUQuota:  h.cpuQuotaApplied,
		CPUCpuset: h.cpuSetApplied,
		CPUUclamp: h.uclampApplied,
	}
	if h.cpuQuotaApplied == 0 && h.cpuSetApplied == "" && h.uclampApplied == "" {
		iso.CPULimitNote = i18n.T("这台机器上没有可用的 CPU 限额手段（CFS 配额、cpuset、uclamp 都写不进）：容器可用满整机 CPU", "No CPU limit mechanism available on this machine (CFS quota, cpuset and uclamp all fail to write): the container can use the full CPU")
	}
	switch {
	case h.cgIdentity == nil:
		iso.Reason = i18n.T("写不进任何实例 cgroup，进程隔离整体退让：跨 cgroup 的 kill/ptrace 等不会被拦截", "Cannot write to any instance cgroup; process isolation falls back entirely: cross-cgroup kill/ptrace etc. are not blocked")
		i18n.Fprintf(os.Stderr, "abox holder(%s): cgroup-isolation skipped：%s\n", "abox holder(%s): cgroup-isolation skipped: %s\n", h.name, iso.Reason)
	case hasInheritedSeccomp():
		iso.Reason = i18n.T("会话继承了外来 seccomp 过滤器链（App / Termux 这类应用路径）：装过滤器会连带激活那条链、", "Session inherited a foreign seccomp filter chain (app path like App / Termux): installing a filter would also activate that chain and") +
			i18n.T("容器里的程序被 SIGSYS 杀掉，所以这层不启用，跨 cgroup 的 kill/ptrace 等不会被拦截", "kill programs in the container with SIGSYS, so this layer is disabled and cross-cgroup kill/ptrace etc. are not blocked")
		i18n.Fprintf(os.Stderr, "abox holder(%s): cgroup-isolation skipped：%s\n", "abox holder(%s): cgroup-isolation skipped: %s\n", h.name, iso.Reason)
		h.cgIdentity = nil
	default:
		if err := probeGuardContinue(h.self); err != nil {
			iso.Reason = i18n.T("内核的 seccomp user_notif / CONTINUE 不可用：", "Kernel's seccomp user_notif / CONTINUE unavailable: ") + err.Error() +
				i18n.T("，这层不启用，跨 cgroup 的 kill/ptrace 等不会被拦截", ", this layer is disabled and cross-cgroup kill/ptrace etc. are not blocked")
			i18n.Fprintf(os.Stderr, "abox holder(%s): cgroup-isolation skipped：%s\n", "abox holder(%s): cgroup-isolation skipped: %s\n", h.name, iso.Reason)
			h.cgIdentity = nil
			break
		}
		iso.Guard = true
		i18n.Fprintf(os.Stderr, "abox holder(%s): cgroup-isolation ready groups=%s（跨 cgroup 进程操作由会话入口拦截）\n", "abox holder(%s): cgroup-isolation ready groups=%s (cross-cgroup process operations guarded by session entry)\n",
			h.name, strings.Join(h.cgDirs(), ", "))
	}
	h.saveIsolation(iso)
}

// saveIsolation 把进程隔离状态写进实例目录：CLI 的 status 与 App 都读它。
func (h *holder) saveIsolation(iso *inst.Isolation) {
	if err := inst.SaveIsolation(h.name, iso); err != nil {
		i18n.Fprintf(os.Stderr, "abox holder(%s): 写隔离状态失败（忽略）: %v\n", "abox holder(%s): failed to write isolation state (ignored): %v\n", h.name, err)
	}
}

func (h *holder) cgDirs() []string {
	out := make([]string, 0, 2)
	seen := map[string]bool{}
	for _, dir := range []string{h.cgMemoryDir, h.cgCPUDir, h.cgCPUSetDir, h.cgUclampDir} {
		if dir == "" || seen[dir] {
			continue
		}
		seen[dir] = true
		out = append(out, dir)
	}
	return out
}

func (h *holder) applyMemoryLimit() string {
	total := memTotalBytes()
	limit := memoryLimitBytes(total)
	if limit <= 0 {
		i18n.Fprintf(os.Stderr, "abox holder(%s): cgroup-memory skipped：读不到 MemTotal\n", "abox holder(%s): cgroup-memory skipped: cannot read MemTotal\n", h.name)
		return ""
	}
	name := cgroupName(h.name)
	var reasons []string
	for _, parent := range cgroupParents(h.cgBase) {
		if st, err := os.Stat(parent); err != nil || !st.IsDir() {
			continue
		}
		dir := filepath.Join(parent, name)
		// 同名残留通常是上一个已死实例留下的空组，先清掉；清不掉就继续用
		_ = os.Remove(dir)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			reasons = append(reasons, fmt.Sprintf("%s mkdir: %v", dir, err))
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, "memory.max")); err != nil {
			reasons = append(reasons, i18n.Sprintf("%s 无 memory.max", "%s has no memory.max", dir))
			_ = os.Remove(dir)
			continue
		}
		if err := writeCgroupFile(filepath.Join(dir, "memory.max"), strconv.FormatInt(limit, 10)); err != nil {
			reasons = append(reasons, fmt.Sprintf("%s memory.max: %v", dir, err))
			_ = os.Remove(dir)
			continue
		}
		if err := moveToCgroup(dir); err != nil {
			reasons = append(reasons, i18n.Sprintf("%s 移入: %v", "%s move in: %v", dir, err))
			_ = os.Remove(dir)
			continue
		}
		fmt.Fprintf(os.Stderr, "abox holder(%s): cgroup-memory applied path=%s limit=%dMiB (MemTotal=%dMiB)\n",
			h.name, dir, limit>>20, total>>20)
		return dir
	}
	fmt.Fprintf(os.Stderr, "abox holder(%s): cgroup-memory skipped: %s\n", h.name, strings.Join(reasons, " · "))
	return ""
}

// applyIsolationGroup 只做进程归组，不设资源限额。
// memory 控制器不可用或限额写失败时，只要 cgroup 本身能建组、能写 cgroup.procs，
// 仍然可以给容器一个可识别的 cgroup，进程隔离不必跟着一起失效。
func (h *holder) applyIsolationGroup() string {
	name := cgroupName(h.name)
	var reasons []string
	for _, parent := range cgroupParents(h.cgBase) {
		if st, err := os.Stat(parent); err != nil || !st.IsDir() {
			continue
		}
		dir := filepath.Join(parent, name)
		_ = os.Remove(dir)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			reasons = append(reasons, fmt.Sprintf("%s mkdir: %v", dir, err))
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, "cgroup.procs")); err != nil {
			reasons = append(reasons, i18n.Sprintf("%s 无 cgroup.procs", "%s has no cgroup.procs", dir))
			_ = os.Remove(dir)
			continue
		}
		if err := moveToCgroup(dir); err != nil {
			reasons = append(reasons, i18n.Sprintf("%s 移入: %v", "%s move in: %v", dir, err))
			_ = os.Remove(dir)
			continue
		}
		i18n.Fprintf(os.Stderr, "abox holder(%s): cgroup-group applied path=%s（仅归组，不限额）\n", "abox holder(%s): cgroup-group applied path=%s (grouping only, no limit)\n", h.name, dir)
		return dir
	}
	if len(reasons) > 0 {
		fmt.Fprintf(os.Stderr, "abox holder(%s): cgroup-group skipped: %s\n", h.name, strings.Join(reasons, " · "))
	}
	return ""
}

// applyCFSQuota 用 CFS 时间配额限制容器可用的 CPU 时间。
//
// Android 12+ 的 cpuctl 已经不再提供 cpu.cfs_quota_us（只剩 uclamp 一族），
// 所以这里先确认挂载点真的有这个接口，没有就跳过——
// 否则日志里只剩一句 permission denied，看不出是「这台机器没有这个接口」。
func (h *holder) applyCFSQuota() string {
	cores := runtime.NumCPU()
	if cores <= 0 {
		i18n.Fprintf(os.Stderr, "abox holder(%s): cgroup-cpu skipped：读不到 CPU 核数\n", "abox holder(%s): cgroup-cpu skipped: cannot read CPU count\n", h.name)
		return ""
	}
	name := cgroupName(h.name)
	var reasons []string

	// 先走 v1 的 /dev/cpuctl（本机与多数 Android 内核在这里）。
	// 只有这个挂载点确实提供 cpu.cfs_quota_us 才试。
	if st, err := os.Stat("/dev/cpuctl"); err == nil && st.IsDir() &&
		mountHasFile("/dev/cpuctl", "cpu.cfs_quota_us") {
		dir := filepath.Join("/dev/cpuctl", name)
		_ = os.Remove(dir)
		if err := os.MkdirAll(dir, 0o755); err == nil {
			// period 只是周期，quota 才是限额的本体。period 写不进去时（SELinux 常常
			// 只放行一部分 cgroup 文件）也要往下走：周期沿用新组继承来的父组值，
			// quota 按那个周期折算——同样的 quota 在不同周期下差着好几倍。
			period := int64(cgroupCPUPeriodUS)
			if err := writeCgroupFile(filepath.Join(dir, "cpu.cfs_period_us"),
				strconv.FormatInt(period, 10)); err != nil {
				reasons = append(reasons, i18n.Sprintf("v1 period: %v（沿用父组周期）", "v1 period: %v (using parent period)", err))
				if p, ok := readCPUTimePeriod(dir); ok {
					period = p
				}
			}
			quota := cpuQuotaUS(cores, period)
			ok := quota > 0
			if ok {
				if err := writeCgroupFile(filepath.Join(dir, "cpu.cfs_quota_us"),
					strconv.FormatInt(quota, 10)); err != nil {
					reasons = append(reasons, fmt.Sprintf("v1 quota: %v", err))
					ok = false
				}
			}
			if ok {
				if err := moveToCgroup(dir); err != nil {
					reasons = append(reasons, i18n.Sprintf("v1 移入: %v", "v1 move in: %v", err))
					ok = false
				}
			}
			if ok {
				h.cpuQuotaApplied = quota
				fmt.Fprintf(os.Stderr, "abox holder(%s): cgroup-cpu applied path=%s quota=%dus/%dus (cores=%d)\n",
					h.name, dir, quota, period, cores)
				return dir
			}
			_ = os.Remove(dir)
		} else {
			reasons = append(reasons, fmt.Sprintf("v1 mkdir: %v", err))
		}
	}

	// v2 兜底：memory 组里若暴露了 cpu.max 就用它（device 上通常只有 memory 控制器）。
	dirs := []string{}
	if h.cgMemoryDir != "" {
		dirs = append(dirs, h.cgMemoryDir)
	} else {
		for _, parent := range cgroupV2Parents {
			dirs = append(dirs, filepath.Join(parent, name))
		}
	}
	// v2 的 cpu.max 一次写两个数（quota 与 period），周期自己说了算，不用继承父组。
	quota := cpuQuotaUS(cores, cgroupCPUPeriodUS)
	for _, dir := range dirs {
		if _, err := os.Stat(filepath.Join(dir, "cpu.max")); err != nil {
			continue
		}
		if err := writeCgroupFile(filepath.Join(dir, "cpu.max"),
			fmt.Sprintf("%d %d", quota, cgroupCPUPeriodUS)); err != nil {
			reasons = append(reasons, fmt.Sprintf("%s cpu.max: %v", dir, err))
			continue
		}
		if err := moveToCgroup(dir); err != nil {
			reasons = append(reasons, i18n.Sprintf("%s 移入: %v", "%s move in: %v", dir, err))
			continue
		}
		h.cpuQuotaApplied = quota
		fmt.Fprintf(os.Stderr, "abox holder(%s): cgroup-cpu applied path=%s quota=%dus/%dus (cores=%d)\n",
			h.name, dir, quota, cgroupCPUPeriodUS, cores)
		return dir
	}
	if len(reasons) == 0 {
		// 这台机器压根没有 CFS 配额接口（v1 的 cpu.cfs_quota_us 与 v2 的 cpu.max 都不存在，
		// Android 12+ 换成了 uclamp）。写清楚，别留一行空原因让人以为哪里出了错。
		reasons = append(reasons, i18n.T("这台机器没有 CFS 配额接口（v1 的 cpu.cfs_quota_us 与 v2 的 cpu.max 都不存在，Android 12+ 改用 uclamp）", "No CFS quota interface on this machine (neither v1 cpu.cfs_quota_us nor v2 cpu.max exists; Android 12+ uses uclamp)"))
	}
	fmt.Fprintf(os.Stderr, "abox holder(%s): cgroup-cpu skipped: %s\n", h.name, strings.Join(reasons, " · "))
	return ""
}

// cpusetMounts 是 cpuset 控制器可能的落点。
//
// Android 上 vendor 的 cpuset 是 cgroup v1（/dev/cpuset，文件名是 cpus/mems），
// 也有机器把它挂在 cgroup2 里（文件名是 cpuset.cpus/cpuset.mems），两种都试。
var cpusetMounts = []string{"/dev/cpuset", cgroupV2Root}

// uclampMounts 是 uclamp（CPU capacity 封顶）控制器可能的落点。
//
// Android 12+ 的 /dev/cpuctl 就是它：v1 的 cpuctl 只剩 cpu.uclamp.* 这一族文件，
// CFS 配额那一族已经被内核删掉了。
var uclampMounts = []string{"/dev/cpuctl", cgroupV2Root}

// applyCPUSet 用 cpuset 把容器可用的 CPU 核集合缩到整机的 90%。
//
// 这是唯一能真正限制「容器最多占多少 CPU」的手段：核集合定死后，
// 容器里的进程开再多线程也用不到集合外的核。
//
// 代价要说清楚：这是硬绑核，容器里的跨核调度会变差；
// 8 核机器上容器只能用到 7 核。
func (h *holder) applyCPUSet() string {
	name := cgroupName(h.name)
	var reasons []string
	for _, mount := range cpusetMounts {
		cpusFile, memsFile := "cpus", "mems"
		if mount == cgroupV2Root {
			cpusFile, memsFile = "cpuset.cpus", "cpuset.mems"
		}
		if _, err := os.Stat(filepath.Join(mount, cpusFile)); err != nil {
			reasons = append(reasons, i18n.Sprintf("%s 无 %s", "%s has no %s", mount, cpusFile))
			continue
		}
		parentCPUs := readCgroupValue(filepath.Join(mount, cpusFile))
		if parentCPUs == "" {
			// Android 的 v1 cpuset 还会给一份 effective_cpus，父组为空时用它。
			parentCPUs = readCgroupValue(filepath.Join(mount, "effective_cpus"))
		}
		want := cpuSetForPercent(parentCPUs, cgroupPercent)
		if want == "" {
			reasons = append(reasons, i18n.Sprintf("%s 读不到可用核（%q）", "%s cannot read available CPUs (%q)", mount, parentCPUs))
			continue
		}
		dir := filepath.Join(mount, name)
		_ = os.Remove(dir)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			reasons = append(reasons, fmt.Sprintf("%s mkdir: %v", dir, err))
			continue
		}
		// v1 cpuset：子组的 mems 得是父组的子集，不先写 mems 就移进程会 EINVAL。
		if mems := readCgroupValue(filepath.Join(mount, memsFile)); mems != "" {
			if err := writeCgroupFile(filepath.Join(dir, memsFile), mems); err != nil {
				reasons = append(reasons, fmt.Sprintf("%s %s: %v", dir, memsFile, err))
			}
		}
		if err := writeCgroupFile(filepath.Join(dir, cpusFile), want); err != nil {
			reasons = append(reasons, fmt.Sprintf("%s %s: %v", dir, cpusFile, err))
			_ = os.Remove(dir)
			continue
		}
		if err := moveToCgroup(dir); err != nil {
			reasons = append(reasons, i18n.Sprintf("%s 移入: %v", "%s move in: %v", dir, err))
			_ = os.Remove(dir)
			continue
		}
		h.cpuSetApplied = want
		i18n.Fprintf(os.Stderr, "abox holder(%s): cgroup-cpuset applied path=%s cpus=%s (父组 %s，取 %d%%)\n", "abox holder(%s): cgroup-cpuset applied path=%s cpus=%s (parent %s, taking %d%%)\n",
			h.name, dir, want, parentCPUs, cgroupPercent)
		return dir
	}
	fmt.Fprintf(os.Stderr, "abox holder(%s): cgroup-cpuset skipped: %s\n", h.name, strings.Join(reasons, " · "))
	return ""
}

// uclampMaxValue 返回写进 cpu.uclamp.max 的取值。
//
// 两套格式不能混：Android 的 v1 cpuctl 认百分比（"90%"），cgroup2 认 0-1024 的整数（90% → 921）。
// 写错格式内核直接拒（实测：往 v1 写 "921" 报错，回读仍是 max）。
// 数值都从 cgroupPercent 换算，避免改了比例这里还留着旧数字。
func uclampMaxValue(mount string) string {
	if mount == cgroupV2Root {
		return strconv.Itoa(cgroupPercent * 1024 / 100)
	}
	return strconv.Itoa(cgroupPercent) + "%"
}

// applyUclamp 用 uclamp 给容器里的任务封顶 CPU capacity。
//
// uclamp 管的是「任务最多能用到多高的 capacity」（EAS 下体现为核选择与频率），
// 不是 CPU 时间配额：单任务独占一个核时它照样跑满。真机上量过——
// 同一个忙循环，放进 uclamp.max=90% 的组里，3 秒照样烧掉 303 个时钟 tick（满速）。
//
// 它和 cpuset 是两件事：cpuset 限总量，uclamp 限单任务能跑多快。
// 两个一起上：总量封顶 + 单任务不许霸占最高档。
//
// 取值格式有两套：Android 的 v1 cpuctl 用百分比（"90%"），
// cgroup2 用 0-1024 的整数（90% → 921），写错格式内核直接拒。
func (h *holder) applyUclamp() string {
	name := cgroupName(h.name)
	var reasons []string
	for _, mount := range uclampMounts {
		if !mountHasFile(mount, "cpu.uclamp.max") {
			reasons = append(reasons, i18n.Sprintf("%s 不提供 cpu.uclamp.max", "%s does not provide cpu.uclamp.max", mount))
			continue
		}
		value := uclampMaxValue(mount)
		dir := filepath.Join(mount, name)
		_ = os.Remove(dir)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			reasons = append(reasons, fmt.Sprintf("%s mkdir: %v", dir, err))
			continue
		}
		if err := writeCgroupFile(filepath.Join(dir, "cpu.uclamp.max"), value); err != nil {
			reasons = append(reasons, fmt.Sprintf("%s cpu.uclamp.max: %v", dir, err))
			_ = os.Remove(dir)
			continue
		}
		got := readCgroupValue(filepath.Join(dir, "cpu.uclamp.max"))
		if !uclampValueAccepted(got, value) {
			reasons = append(reasons, i18n.Sprintf("%s cpu.uclamp.max 回读 %q，与写入 %q 不符", "%s cpu.uclamp.max read back %q, differs from written %q", dir, got, value))
			_ = os.Remove(dir)
			continue
		}
		if err := moveToCgroup(dir); err != nil {
			reasons = append(reasons, i18n.Sprintf("%s 移入: %v", "%s move in: %v", dir, err))
			_ = os.Remove(dir)
			continue
		}
		h.uclampApplied = value
		i18n.Fprintf(os.Stderr, "abox holder(%s): cgroup-uclamp applied path=%s cpu.uclamp.max=%s (单任务 capacity 封顶，不是时间配额)\n", "abox holder(%s): cgroup-uclamp applied path=%s cpu.uclamp.max=%s (per-task capacity cap, not a time quota)\n",
			h.name, dir, value)
		return dir
	}
	fmt.Fprintf(os.Stderr, "abox holder(%s): cgroup-uclamp skipped: %s\n", h.name, strings.Join(reasons, " · "))
	return ""
}

// readCgroupValue 读一个 cgroup 控制文件并去掉首尾空白；读不到返回空串。
func readCgroupValue(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// mountHasFile 判断一个 cgroup 挂载点是否提供某个控制文件。
//
// v1 的控制文件只出现在子组里（/dev/cpuctl 顶层只有 cgroup.procs 这类通用文件），
// 所以看挂载点下已有的子组有没有它，比只看顶层准。
func mountHasFile(mount, file string) bool {
	entries, err := os.ReadDir(mount)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(mount, e.Name(), file)); err == nil {
			return true
		}
	}
	return false
}

// cpuSetForPercent 从父组的可用核列表里取前 percent% 的核，返回 cpuset 的写法。
//
// 父组可能是 "0-7" 这种区间写法，也可能是一串 "0,2,4"，两种都要认。
// 取不满 1 个核时保底留 1 个，不然容器连启动都做不了。
func cpuSetForPercent(parentCPUs string, percent int) string {
	cpus := parseCPUList(parentCPUs)
	if len(cpus) == 0 {
		return ""
	}
	keep := len(cpus) * percent / 100
	if keep < 1 {
		keep = 1
	}
	if keep > len(cpus) {
		keep = len(cpus)
	}
	return formatCPUList(cpus[:keep])
}

// parseCPUList 解析 cpuset 的核列表："0-7" / "0,2,4" / "0-3,8"。
func parseCPUList(s string) []int {
	seen := map[int]bool{}
	var out []int
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		lo, hi, ok := strings.Cut(part, "-")
		if !ok {
			n, err := strconv.Atoi(part)
			if err != nil || n < 0 || seen[n] {
				continue
			}
			seen[n] = true
			out = append(out, n)
			continue
		}
		a, err1 := strconv.Atoi(strings.TrimSpace(lo))
		b, err2 := strconv.Atoi(strings.TrimSpace(hi))
		if err1 != nil || err2 != nil || a < 0 || b < a {
			continue
		}
		for n := a; n <= b; n++ {
			if !seen[n] {
				seen[n] = true
				out = append(out, n)
			}
		}
	}
	sort.Ints(out)
	return out
}

// formatCPUList 把核列表压回 cpuset 的写法，连续段写成 "a-b"。
func formatCPUList(cpus []int) string {
	if len(cpus) == 0 {
		return ""
	}
	var parts []string
	start, prev := cpus[0], cpus[0]
	flush := func() {
		if start == prev {
			parts = append(parts, strconv.Itoa(start))
			return
		}
		parts = append(parts, fmt.Sprintf("%d-%d", start, prev))
	}
	for _, c := range cpus[1:] {
		if c == prev+1 {
			prev = c
			continue
		}
		flush()
		start, prev = c, c
	}
	flush()
	return strings.Join(parts, ",")
}

// parsePercent 把 uclamp 的值解析成 0-100 的百分数。
//
// v1 回读是百分比（"90.00"），v2 是 0-1024 的整数（"921"）；
// "max" 表示不限制，认不出返回 -1。
func parsePercent(s string) float64 {
	s = strings.TrimSpace(s)
	s = strings.TrimSuffix(s, "%")
	s = strings.TrimSpace(s)
	if s == "" || s == "max" {
		return -1
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v < 0 {
		return -1
	}
	if v > 100 {
		// v2 用 0-1024 的整数表示，换算成百分数。
		v = v * 100 / 1024
	}
	return v
}

// uclampValueAccepted 判断回读值与写入值是否对得上：解析成百分数后一致才算写进去了。
func uclampValueAccepted(got, want string) bool {
	g := parsePercent(got)
	w := parsePercent(want)
	if g < 0 || w < 0 {
		return false
	}
	return math.Abs(g-w) < 0.01
}

// readCPUTimePeriod 读出组当前的 CFS 周期（微秒）。
//
// 新组继承父组的周期；父组周期不是 100ms 时 quota 必须按它折算，
// 否则同一个 quota 换算出来的 CPU 倍数会差好几倍。
func readCPUTimePeriod(dir string) (int64, bool) {
	b, err := os.ReadFile(filepath.Join(dir, "cpu.cfs_period_us"))
	if err != nil {
		return 0, false
	}
	v, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	if err != nil || v <= 0 {
		return 0, false
	}
	return v, true
}

// parsePIDs 把 cgroup.procs / 文本里的 PID 解析成整数列表。
func parsePIDs(data string) []int {
	var out []int
	for _, field := range strings.Fields(data) {
		if pid, err := strconv.Atoi(field); err == nil && pid > 0 {
			out = append(out, pid)
		}
	}
	return out
}

func cgroupPIDs(dir string) []int {
	if dir == "" {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(dir, "cgroup.procs"))
	if err != nil {
		return nil
	}
	return parsePIDs(string(data))
}

// freezeCgroup 尽力冻结整个组，堵住清理时容器进程边杀边 fork 的窗口。
// v2 用 cgroup.freeze，v1 用 freezer.state；没有相应文件就返回 false。
func freezeCgroup(dir string) bool {
	for _, pair := range [][3]string{
		{"cgroup.freeze", "1", "cgroup.events"},
		{"freezer.state", "FROZEN", "freezer.state"},
	} {
		path := filepath.Join(dir, pair[0])
		if _, err := os.Stat(path); err != nil {
			continue
		}
		if err := writeCgroupFile(path, pair[1]); err != nil {
			return false
		}
		if pair[0] == "freezer.state" {
			return true
		}
		// v2：等 cgroup.events 里 frozen 变成 1（最多 100ms，避免拖慢 stop）。
		for i := 0; i < 10; i++ {
			data, err := os.ReadFile(filepath.Join(dir, pair[2]))
			if err == nil && strings.Contains(string(data), "frozen 1") {
				return true
			}
			time.Sleep(10 * time.Millisecond)
		}
		return true
	}
	return false
}

func thawCgroup(dir string) {
	_ = writeCgroupFile(filepath.Join(dir, "cgroup.freeze"), "0")
	_ = writeCgroupFile(filepath.Join(dir, "freezer.state"), "THAWED")
}

// killCgroupMembers 杀掉实例 cgroup 里的进程（keep 里的 PID 除外）。
//
// 返回实际发出 SIGKILL 的进程数。v2 有 cgroup.kill 时优先原子击杀（防 fork 逃逸）；
// 否则先冻结、再逐个 SIGKILL、再解冻收尸，直到组里没有残留或超时。
func killCgroupMembers(dir string, keep map[int]bool) int {
	if dir == "" {
		return 0
	}
	if _, err := os.Stat(filepath.Join(dir, "cgroup.procs")); err != nil {
		return 0
	}
	if len(keep) == 0 {
		if _, err := os.Stat(filepath.Join(dir, "cgroup.kill")); err == nil {
			before := cgroupPIDs(dir)
			if err := writeCgroupFile(filepath.Join(dir, "cgroup.kill"), "1"); err == nil {
				for i := 0; i < 50; i++ {
					if len(cgroupPIDs(dir)) == 0 {
						return len(before)
					}
					time.Sleep(20 * time.Millisecond)
				}
			}
		}
	}
	frozen := freezeCgroup(dir)
	defer func() {
		if frozen {
			thawCgroup(dir)
		}
	}()
	killed := 0
	sent := map[int]bool{}
	for round := 0; round < 50; round++ {
		pids := cgroupPIDs(dir)
		others := 0
		for _, pid := range pids {
			if pid <= 1 || keep[pid] || pid == os.Getpid() {
				continue
			}
			others++
			if !sent[pid] {
				if err := unix.Kill(pid, unix.SIGKILL); err == nil {
					killed++
					sent[pid] = true
				}
			}
		}
		if others == 0 {
			break
		}
		if frozen && round == 0 {
			thawCgroup(dir)
			frozen = false
		}
		time.Sleep(20 * time.Millisecond)
	}
	return killed
}

// cleanupInstanceCgroups 是停止实例时的兜底：holder 自己收尾失败时，
// 守护进程按 cgroup 把实例里的残留进程杀干净，再删掉空组。
// 只按本实例唯一的 abox-<别名> 组清理，不会碰到 Android 进程或其他实例。
func cleanupInstanceCgroups(name string) {
	base := cgroupName(name)
	dirs := []string{
		filepath.Join(cgroupV2Root, base),
		filepath.Join(cgroupV2Root, "apps", base),
		filepath.Join("/dev/cpuctl", base),
		// cpuset 组也要扫：Android 的 vendor cpuset 是 v1（/dev/cpuset），
		// 漏了它，实例停了以后这个空组会一直留在设备上。
		filepath.Join("/dev/cpuset", base),
	}
	// 实例组也可能落在守护进程自己所在的组下面（首选父目录建不了时的退路），
	// 那条路径也得扫，否则残留进程留在那儿没人收。
	if own := ownCgroupPath(); own != "" && own != "/" {
		dirs = append(dirs, filepath.Join(cgroupV2Root, own, base))
	}
	for _, dir := range dirs {
		if _, err := os.Stat(dir); err != nil {
			continue
		}
		if n := killCgroupMembers(dir, nil); n > 0 {
			i18n.Fprintf(os.Stderr, "abox daemon: cgroup 回收了 %d 个残留进程（%s）\n", "abox daemon: cgroup reclaimed %d leftover processes (%s)\n", n, dir)
		}
		if err := removeCgroupDir(dir); err != nil {
			i18n.Fprintf(os.Stderr, "abox daemon: 清理 cgroup %s 失败: %v\n", "abox daemon: failed to clean cgroup %s: %v\n", dir, err)
		}
	}
}

// CgroupIsolationStatus 是「基于 cgroup 的进程隔离」的探测结果。
//
// 这里刻意把两件事分开报，不能混成一句「未启用」：
//
//   - 设备能力（Ready）：cgroup 可写、内核提供 user_notif、CONTINUE 语义可用。
//     这是这台设备做不做得到的问题。
//   - 启动路径（InheritedSeccomp）：当前这条进程链有没有继承外来的 seccomp 过滤器链。
//     有的话这条路径启动的实例装不了拦截层——装新过滤器会把继承链一起激活，
//     Android 的应用级策略当场把容器里的 glibc 程序 SIGSYS 掉。
//
// 设备明明支持、只是 App 经 su 启动的实例用不上这层拦截时，要说「设备支持 + 路径受限」，
// 不能说成「未启用」——后者会被读成「这台机器没有这个能力」。
type CgroupIsolationStatus struct {
	// Available 表示能建实例 cgroup 并写入 cgroup.procs。
	Available bool   `json:"available"`
	Path      string `json:"path,omitempty"`
	// SeccompUserNotif 表示内核 actions_avail 声明了 user_notif。
	SeccompUserNotif bool `json:"seccomp_user_notif"`
	// SeccompContinue 表示真实探针走通了 user_notif + CONTINUE。
	SeccompContinue bool `json:"seccomp_continue"`
	// ContinueProbe 是探针本身的结论，区分三种「测不出来/测出来」：
	//   ok          探针走通 user_notif + CONTINUE（设备支持这一层）
	//   unsupported 内核不支持或拒绝 CONTINUE（设备确实没有这一层）
	//   blocked     探针被 SIGSYS 打断（多半是继承的 seccomp 链被激活）——
	//               这时只能说「未能确认」，不能说设备不支持
	ContinueProbe string `json:"continue_probe,omitempty"`
	// Ready 表示这台设备能启用基于 cgroup 的进程隔离（cgroup + user_notif + CONTINUE 都成立）。
	Ready bool `json:"ready"`
	// InheritedSeccomp 表示当前进程继承了外来的 seccomp 过滤器链：
	// 设备可能支持这一层，但这条启动路径用不上（App 经 su 启动的实例就是这种情况）。
	// 不加 omitempty：旧二进制没有这个字段，界面要能分辨「干净起点」与「没说过」。
	InheritedSeccomp bool   `json:"inherited_seccomp"`
	Detail           string `json:"detail,omitempty"`
}

func seccompUserNotifAvailable() bool {
	data, err := os.ReadFile("/proc/sys/kernel/seccomp/actions_avail")
	if err != nil {
		return false
	}
	for _, f := range strings.Fields(string(data)) {
		if f == "user_notif" {
			return true
		}
	}
	return false
}

// ProbeCgroupIsolation 探测这台设备能不能启用基于 cgroup 的进程隔离（给 doctor/check 用）。
//
// 探测只建/删一个临时空组，不移动当前进程，也不改任何限额。
//
// 关键在于「设备能力」与「启动路径」分开测：App 经 su 启动时，进程链上带着 Android
// 的应用级 seccomp 过滤器（装新过滤器会把它一起激活），这条路径的实例装不了拦截层。
// 但设备本身支不支持是另一回事，仍要照实探出来，否则界面会把「这台机器没有这个能力」
// 说成事实。CONTINUE 探针在子进程里装自己的过滤器，继承链被激活也只影响那个短命子进程。
func ProbeCgroupIsolation() CgroupIsolationStatus {
	st := CgroupIsolationStatus{SeccompUserNotif: seccompUserNotifAvailable()}
	if unix.Geteuid() != 0 {
		st.Detail = i18n.T("当前不是 root，无法写入 cgroup；容器会退回原有行为", "Not root, cannot write cgroup; container falls back to original behavior")
		return st
	}
	var reasons []string
	name := fmt.Sprintf("abox-probe-%d", os.Getpid())
	// 退路父目录用调用者自己所在的组：探针与实例走同一条路，
	// 探针说能建，实例就也能建。
	for _, parent := range cgroupParents(ownCgroupPath()) {
		if info, err := os.Stat(parent); err != nil || !info.IsDir() {
			continue
		}
		dir := filepath.Join(parent, name)
		_ = os.Remove(dir)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			reasons = append(reasons, fmt.Sprintf("%s mkdir: %v", parent, err))
			continue
		}
		f, err := os.OpenFile(filepath.Join(dir, "cgroup.procs"), os.O_WRONLY, 0)
		if err == nil {
			_ = f.Close()
		}
		_ = os.Remove(dir)
		if err != nil {
			reasons = append(reasons, fmt.Sprintf("%s cgroup.procs: %v", parent, err))
			continue
		}
		st.Available = true
		st.Path = parent
		break
	}
	if !st.Available {
		if len(reasons) == 0 {
			st.Detail = i18n.T("找不到可写的 cgroup v2 挂载（/sys/fs/cgroup/apps 或 /sys/fs/cgroup）；容器会退回原有行为", "Cannot find a writable cgroup v2 mount (/sys/fs/cgroup/apps or /sys/fs/cgroup); container falls back to original behavior")
		} else {
			st.Detail = strings.Join(reasons, " · ") + i18n.T("；容器会退回原有行为", "; container falls back to original behavior")
		}
		return st
	}
	if !st.SeccompUserNotif {
		st.Detail = i18n.T("cgroup 可用，但内核未提供 seccomp user_notif，跨组进程操作拦截会退让", "cgroup available, but kernel does not provide seccomp user_notif; cross-group process guarding falls back")
		return st
	}
	// 继承链只影响「这条路径能不能装拦截层」，不影响设备本身支不支持。
	// 先记下来，后面无论探针结果如何都要在结论里说清楚。
	st.InheritedSeccomp = hasInheritedSeccomp()
	err := probeGuardContinue(selfPath())
	switch {
	case err == nil:
		st.ContinueProbe = "ok"
		st.SeccompContinue = true
		st.Ready = true
	case errors.Is(err, errGuardProbeSysc):
		// 探针被继承链当场毙掉：说明「在这里探不出来」，不是「内核不支持」。
		st.ContinueProbe = "blocked"
		st.Detail = i18n.T("当前进程继承了外来 seccomp 过滤器链（App 经 su 启动就是这样），", "Current process inherited a foreign seccomp filter chain (app launched via su does this),") +
			i18n.T("CONTINUE 探针被这条链以 SIGSYS 杀掉，设备能力未能确认；", "the CONTINUE probe was killed by SIGSYS on that chain, device capability unconfirmed;") +
			i18n.T("从 adb / root 终端 / 开机服务启动再探一次就能确认", "probe again from adb / a root shell / a boot service to confirm")
		return st
	default:
		st.ContinueProbe = "unsupported"
		st.Detail = i18n.T("cgroup 与 user_notif 可用，但内核不支持/拒绝 CONTINUE 语义（", "cgroup and user_notif available, but kernel does not support/reject CONTINUE semantics (") + err.Error() +
			i18n.T("）；容器进程操作拦截会退让，保持原有行为", "); container process guarding falls back, keeping original behavior")
		return st
	}
	if st.InheritedSeccomp {
		// 设备能做，但这条路径的实例用不上：说清楚差异，别让人以为「未启用」。
		st.Detail = i18n.T("设备支持这一层（cgroup 归属 + seccomp user_notif 拦截）；", "Device supports this layer (cgroup assignment + seccomp user_notif guarding);") +
			i18n.T("但当前进程继承了 Android 应用级 seccomp 过滤器链，这条路径启动的实例不会激活拦截层", "but the current process inherited Android's app-level seccomp filter chain, so instances started this way do not activate the guard") +
			i18n.T("（跨 cgroup 的 kill/ptrace 等不会被拦截），从 adb / root 终端 / 开机服务启动才有；", "(cross-cgroup kill/ptrace etc. are not blocked); only available from adb / a root shell / a boot service;") +
			i18n.T("cgroup 归组、内存/CPU 限额与残留回收在所有启动路径都生效", "cgroup assignment, memory/CPU limits and residue cleanup work on all startup paths")
	}
	return st
}

// hardenHolder 只做 holder 进程级的加固；seccomp 必须在每个会话入口 __entry 里装：
// seccomp 过滤器是 per-thread 的，Go 运行时已有多个线程，在 holder 里装只会覆盖
// 打 prctl 的那一条线程，别的线程 fork 出的会话拿不到过滤器。
func (h *holder) hardenHolder() {
	// 容器里崩溃不往 Android 写巨型 core（9.0 之后 core 默认已被限制，这里显式置零）
	if err := unix.Setrlimit(unix.RLIMIT_CORE, &unix.Rlimit{Cur: 0, Max: 0}); err != nil {
		i18n.Fprintf(os.Stderr, "abox holder(%s): RLIMIT_CORE=0 设置失败（忽略）: %v\n", "abox holder(%s): failed to set RLIMIT_CORE=0 (ignored): %v\n", h.name, err)
	}
	i18n.Fprintf(os.Stderr, "abox holder(%s): seccomp 黑名单按会话入口启用（已继承外来过滤器链时跳过）：%s\n", "abox holder(%s): seccomp blacklist enabled by session entry (skipped when a foreign filter chain is inherited): %s\n",
		h.name, strings.Join(seccompDeniedNames(), "/"))
	i18n.Fprintf(os.Stderr, "abox holder(%s): 会话入口无条件丢弃危险能力（bounding set + 当前能力集）：%s\n", "abox holder(%s): session entry unconditionally drops dangerous capabilities (bounding set + current set): %s\n",
		h.name, strings.Join(droppedCapabilityNames(), "/"))
}

// removeCgroupDir 删掉实例组；组里还有刚被杀的进程时稍等再试。
//
// 杀掉进程是异步的：内核把 SIGKILL 递出去，进程真正退出、组成员列表清空还要一会儿。
// 立刻 rmdir 会 EBUSY，组就留在设备上了——v1 的 cpuset 尤其明显，
// 下次起实例会撞上同名残留。这个残留没人看得见（holder.log 随实例目录一起删了），
// 所以这里必须重试到删干净为止。
func removeCgroupDir(dir string) error {
	var err error
	// 先等组里的进程真正退干净，再开始删。
	// 杀进程是异步的：内核把 SIGKILL 递出去，进程真正退出、组成员列表清空还要一会儿。
	// 组里还有人时 rmdir 必然 EBUSY，白等。
	for i := 0; i < 100; i++ {
		if len(cgroupPIDs(dir)) == 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	// v1 的 cpuset 组即便成员列表空了，内核释放也要再等一小会儿，
	// 这段时间里 rmdir 仍可能 EBUSY，所以这里继续重试到删掉为止。
	for i := 0; i < 150; i++ {
		err = os.Remove(dir)
		if err == nil || os.IsNotExist(err) {
			return nil
		}
		time.Sleep(20 * time.Millisecond)
	}
	return err
}

// cleanupCgroups 先把 holder 自己挪出实例组，再按 cgroup 收掉残留进程和空组。
// 删不掉（仍有僵尸/残留进程）只记日志，由守护进程兜底再扫一次。
func (h *holder) cleanupCgroups() {
	dirs := h.cgDirs()
	for _, dir := range dirs {
		parent := filepath.Dir(dir)
		_ = writeCgroupFile(filepath.Join(parent, "cgroup.procs"), strconv.Itoa(os.Getpid())+"\n")
	}
	keep := map[int]bool{os.Getpid(): true}
	for _, dir := range dirs {
		if n := killCgroupMembers(dir, keep); n > 0 {
			i18n.Fprintf(os.Stderr, "abox holder(%s): cgroup 回收了 %d 个残留进程（%s）\n", "abox holder(%s): cgroup reclaimed %d leftover processes (%s)\n", h.name, n, dir)
		}
		if err := removeCgroupDir(dir); err != nil {
			// 连组内还剩谁都打出来：光看 errno 猜不出是「进程没退出」还是别的
			i18n.Fprintf(os.Stderr, "abox holder(%s): 清理 cgroup %s 失败: %v (组内: %v)\n", "abox holder(%s): failed to clean cgroup %s: %v (in group: %v)\n",
				h.name, dir, err, cgroupPIDs(dir))
		}
	}
}
