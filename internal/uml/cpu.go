package uml

import (
	"abox/internal/i18n"
	"abox/internal/inst"
	"runtime"
	"strconv"
)

// CpuMax 是内置 UML 内核编译时的 CONFIG_NR_CPUS 上限，须与 uml-src/build.sh 保持一致。
// 超过这个数的核数即使传给 ncpus= 也会被内核 clamp 回 CpuMax。
const CpuMax = 8

// HostCpus 返回宿主机当前可用的 CPU 核数。
func HostCpus() int {
	return runtime.NumCPU()
}

// MaxCpus 返回单个 UML 实例可分配的最大 CPU 核数：至少给 Android 留 1 核，
// 同时不超过内核编译上限 CpuMax。与内核 um_ncpus_init() 的 clamp(host-1, 1, NR_CPUS) 同源。
func MaxCpus() int {
	n := HostCpus() - 1
	if n < 1 {
		return 1
	}
	if n > CpuMax {
		return CpuMax
	}
	return n
}

// ClampCpus 把已保存的核数收敛到当前设备上限。
// 设备 CPU 在线核数会随负载/温控动态波动（同一台机器短时内在 6~7 核之间变化），
// 方案里保存的核数在启动那一刻可能已经超过 MaxCpus()；这时自动降到当前上限，
// 而不是让一个此前合法的方案突然起不来。
func ClampCpus(cpus int) int {
	max := MaxCpus()
	if cpus < 1 || cpus > max {
		return max
	}
	return cpus
}

// ValidateCpus 校验 --cpus 的取值（须为正整数且不超过 MaxCpus）。
func ValidateCpus(cpus int) error {
	max := MaxCpus()
	if cpus < 1 || cpus > max {
		return i18n.Errorf("UML CPU 核数需在 1-%d 之间（设备共 %d 核，至少为 Android 预留 1 核，内核上限 %d 核）",
			"UML CPU count must be between 1 and %d (device has %d CPUs, at least 1 reserved for Android, kernel limit %d)",
			max, HostCpus(), CpuMax)
	}
	return nil
}

// CpusArgFor 返回传给 UML 内核的 ncpus= 参数值。
// 没显式指定时统一取 MaxCpus()，不只因为要给 Android 留核，
// 更因为内核 os_nr_cpus_online() 看到的是宿主机在线核数（可能含亲和性之外的核），
// 与 Go 进程的 runtime.NumCPU() 口径不一致；显式传 ncpus= 才能让实际核数与
// abox cpu -j、App 滑块、abox status 显示严格一致。
func CpusArgFor(m *inst.Meta) string {
	if m != nil && m.Cpus > 0 {
		return strconv.Itoa(ClampCpus(m.Cpus))
	}
	return strconv.Itoa(MaxCpus())
}

// CpuBudget 描述这台设备上 UML 可分配的 CPU 核数，供 App 滑块与 CLI 校验共用同一口径。
// App 进程与 su/root 进程看到的 CPU 亲和性可能不同，不能各自用 availableProcessors / NumCPU 推算。
type CpuBudget struct {
	HostCpus int `json:"host_cpus"` // 宿主机当前可用核数
	MaxCpus  int `json:"max_cpus"`  // 单个 UML 实例可分配的最大核数（1..MaxCpus）
	Limit    int `json:"limit"`     // 内核编译上限 CONFIG_NR_CPUS
}

// CpuBudgetOf 返回设备 CPU 核数预算。
func CpuBudgetOf() CpuBudget {
	return CpuBudget{HostCpus: HostCpus(), MaxCpus: MaxCpus(), Limit: CpuMax}
}
