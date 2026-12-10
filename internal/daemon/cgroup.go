package daemon

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// 资源限额只做 Android 侧最基本的兜底：容器最多用 90% 的内存/CPU，留 10% 给系统。
// 所有写入都按“能写就写、写不了只记日志”处理：Android 的 cgroup 树由 init 管，
// 不同 OEM 的 SELinux 策略不一样，写不进去不能让容器直接起不来。
const (
	cgroupCPUPeriodUS = 100000
	cgroupPercent     = 90
)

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

// setupCgroups 在容器会话开始前把 holder 挪进限额组；子进程 fork 后自动继承。
func (h *holder) setupCgroups() {
	h.cgMemoryDir = h.applyMemoryLimit()
	h.cgCPUDir = h.applyCPULimit()
}

func (h *holder) applyMemoryLimit() string {
	total := memTotalBytes()
	limit := memoryLimitBytes(total)
	if limit <= 0 {
		fmt.Fprintf(os.Stderr, "abox holder(%s): cgroup-memory skipped：读不到 MemTotal\n", h.name)
		return ""
	}
	name := cgroupName(h.name)
	var reasons []string
	// Android 上 /sys/fs/cgroup/apps 是 App 子树，先试它；不行再退回根层。
	for _, parent := range []string{"/sys/fs/cgroup/apps", "/sys/fs/cgroup"} {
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
			reasons = append(reasons, fmt.Sprintf("%s 无 memory.max", dir))
			_ = os.Remove(dir)
			continue
		}
		if err := writeCgroupFile(filepath.Join(dir, "memory.max"), strconv.FormatInt(limit, 10)); err != nil {
			reasons = append(reasons, fmt.Sprintf("%s memory.max: %v", dir, err))
			_ = os.Remove(dir)
			continue
		}
		if err := moveToCgroup(dir); err != nil {
			reasons = append(reasons, fmt.Sprintf("%s 移入: %v", dir, err))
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

func (h *holder) applyCPULimit() string {
	cores := runtime.NumCPU()
	quota := cpuQuotaUS(cores, cgroupCPUPeriodUS)
	if quota <= 0 {
		fmt.Fprintf(os.Stderr, "abox holder(%s): cgroup-cpu skipped：读不到 CPU 核数\n", h.name)
		return ""
	}
	name := cgroupName(h.name)
	var reasons []string

	// 先走 v1 的 /dev/cpuctl（本机与多数 Android 内核在这里）。
	if st, err := os.Stat("/dev/cpuctl"); err == nil && st.IsDir() {
		dir := filepath.Join("/dev/cpuctl", name)
		_ = os.Remove(dir)
		if err := os.MkdirAll(dir, 0o755); err == nil {
			ok := true
			if err := writeCgroupFile(filepath.Join(dir, "cpu.cfs_period_us"), strconv.FormatInt(cgroupCPUPeriodUS, 10)); err != nil {
				reasons = append(reasons, fmt.Sprintf("v1 period: %v", err))
				ok = false
			}
			if ok {
				if err := writeCgroupFile(filepath.Join(dir, "cpu.cfs_quota_us"), strconv.FormatInt(quota, 10)); err != nil {
					reasons = append(reasons, fmt.Sprintf("v1 quota: %v", err))
					ok = false
				}
			}
			if ok {
				if err := moveToCgroup(dir); err != nil {
					reasons = append(reasons, fmt.Sprintf("v1 移入: %v", err))
					ok = false
				}
			}
			if ok {
				fmt.Fprintf(os.Stderr, "abox holder(%s): cgroup-cpu applied path=%s quota=%dus/%dus (cores=%d)\n",
					h.name, dir, quota, cgroupCPUPeriodUS, cores)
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
		for _, parent := range []string{"/sys/fs/cgroup/apps", "/sys/fs/cgroup"} {
			dirs = append(dirs, filepath.Join(parent, name))
		}
	}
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
			reasons = append(reasons, fmt.Sprintf("%s 移入: %v", dir, err))
			continue
		}
		fmt.Fprintf(os.Stderr, "abox holder(%s): cgroup-cpu applied path=%s quota=%dus/%dus (cores=%d)\n",
			h.name, dir, quota, cgroupCPUPeriodUS, cores)
		return dir
	}
	fmt.Fprintf(os.Stderr, "abox holder(%s): cgroup-cpu skipped: %s\n", h.name, strings.Join(reasons, " · "))
	return ""
}

// cleanupInstanceCgroups 是停止实例时的兜底：holder 自己收尾失败（比如会话进程
// 还剩僵尸）时，守护进程把限额组里的残留进程挪回父组再删掉空目录。
func cleanupInstanceCgroups(name string) {
	base := cgroupName(name)
	for _, dir := range []string{
		filepath.Join("/sys/fs/cgroup", base),
		filepath.Join("/sys/fs/cgroup/apps", base),
		filepath.Join("/dev/cpuctl", base),
	} {
		if _, err := os.Stat(dir); err != nil {
			continue
		}
		parent := filepath.Dir(dir)
		if data, err := os.ReadFile(filepath.Join(dir, "cgroup.procs")); err == nil {
			for _, pid := range strings.Fields(string(data)) {
				_ = writeCgroupFile(filepath.Join(parent, "cgroup.procs"), pid+"\n")
			}
		}
		if err := os.Remove(dir); err != nil {
			fmt.Fprintf(os.Stderr, "abox daemon: 清理 cgroup %s 失败: %v\n", dir, err)
		}
	}
}

// hardenHolder 只做 holder 进程级的加固；seccomp 必须在每个会话入口 __entry 里装：
// seccomp 过滤器是 per-thread 的，Go 运行时已有多个线程，在 holder 里装只会覆盖
// 打 prctl 的那一条线程，别的线程 fork 出的会话拿不到过滤器。
func (h *holder) hardenHolder() {
	// 容器里崩溃不往 Android 写巨型 core（9.0 之后 core 默认已被限制，这里显式置零）
	if err := unix.Setrlimit(unix.RLIMIT_CORE, &unix.Rlimit{Cur: 0, Max: 0}); err != nil {
		fmt.Fprintf(os.Stderr, "abox holder(%s): RLIMIT_CORE=0 设置失败（忽略）: %v\n", h.name, err)
	}
	fmt.Fprintf(os.Stderr, "abox holder(%s): seccomp 黑名单按会话入口启用（已继承外来过滤器链时跳过）：%s\n",
		h.name, strings.Join(seccompDeniedNames(), "/"))
	fmt.Fprintf(os.Stderr, "abox holder(%s): 会话入口无条件从 bounding set 丢弃：%s\n",
		h.name, strings.Join(droppedCapabilityNames(), "/"))
}

// cleanupCgroups 先把自己挪回父组再删限额组；删不掉（还有僵尸/残留进程）只记日志。
func (h *holder) cleanupCgroups() {
	for _, dir := range []string{h.cgCPUDir, h.cgMemoryDir} {
		if dir == "" {
			continue
		}
		parent := filepath.Dir(dir)
		_ = writeCgroupFile(filepath.Join(parent, "cgroup.procs"), strconv.Itoa(os.Getpid())+"\n")
		if err := os.Remove(dir); err != nil {
			fmt.Fprintf(os.Stderr, "abox holder(%s): 清理 cgroup %s 失败: %v\n", h.name, dir, err)
		}
	}
}
