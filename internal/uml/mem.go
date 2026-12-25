package uml

import (
	"abox/internal/i18n"
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"

	"abox/internal/inst"
)

const (
	// MemStepMb 是内存调节的步长（MiB），App 滑块与 CLI 校验共用。
	MemStepMb = 128
	// MemMinMb 是 UML 客户机可分配的最小内存（MiB）。
	MemMinMb = 256
	// MemReserveMinMb 是无论如何都要留给 Android 的最小内存（MiB）。
	MemReserveMinMb = 1024
	// MemReserveRatio 是预留给 Android 的内存占设备总内存的比例。
	MemReserveRatio = 0.25
)

// MemBudget 描述这台设备上 UML 可分配的内存额度（单位 MiB）。
type MemBudget struct {
	TotalMb     int `json:"total_mb"`     // 设备物理内存总量
	ReserveMb   int `json:"reserve_mb"`   // 预留给 Android 的内存
	MaxMb       int `json:"max_mb"`       // 所有 UML 容器内存之和不能超过的上限 = TotalMb - ReserveMb
	UsedMb      int `json:"used_mb"`      // 当前运行中的 UML 实例已占用的内存之和
	AvailableMb int `json:"available_mb"` // 还能再分配的内存 = MaxMb - UsedMb
	MinMb       int `json:"min_mb"`       // 单个容器最小内存
	StepMb      int `json:"step_mb"`      // 调节步长
	DefaultMb   int `json:"default_mb"`   // 未指定 --mem 时的默认单容器内存
}

// HostMemTotalMb 从 /proc/meminfo 读取设备物理内存总量（MiB）。
func HostMemTotalMb() (int, error) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "MemTotal:") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			break
		}
		kb, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			return 0, err
		}
		return int(kb / 1024), nil
	}
	if err := sc.Err(); err != nil {
		return 0, err
	}
	return 0, i18n.Errorf("/proc/meminfo 中没有 MemTotal", "no MemTotal in /proc/meminfo")
}

// roundDownStep 向下对齐到 step 的倍数，不小于 floor。
func roundDownStep(v, step, floor int) int {
	n := (v / step) * step
	if n < floor {
		return floor
	}
	return n
}

// MemBudgetOf 计算这台设备的 UML 内存预算，exclude 用于排除某个别名（编辑已运行实例时）。
// 预留规则：至少 MemReserveMinMb，且至少占总内存的 MemReserveRatio，两者取大；
// 再把上限向下对齐到 MemStepMb，保证滑块能落到整数步长上。
func MemBudgetOf(exclude string) (MemBudget, error) {
	total, err := HostMemTotalMb()
	if err != nil {
		return MemBudget{}, err
	}
	reserve := int(float64(total) * MemReserveRatio)
	if reserve < MemReserveMinMb {
		reserve = MemReserveMinMb
	}
	// 预留向上取到步长，上限向下取到步长，绝不把预留吃进容器额度里
	reserve = ((reserve + MemStepMb - 1) / MemStepMb) * MemStepMb
	maxMb := roundDownStep(total-reserve, MemStepMb, MemMinMb)
	used := 0
	list, err := inst.List()
	if err == nil {
		for _, m := range list {
			if m.Name == exclude || !m.IsUML() || !m.Running() {
				continue
			}
			used += m.MemMb
			if m.MemMb == 0 {
				used += defaultMemMb()
			}
		}
	}
	avail := maxMb - used
	if avail < 0 {
		avail = 0
	}
	return MemBudget{
		TotalMb:     total,
		ReserveMb:   reserve,
		MaxMb:       maxMb,
		UsedMb:      used,
		AvailableMb: avail,
		MinMb:       MemMinMb,
		StepMb:      MemStepMb,
		DefaultMb:   defaultMemMb(),
	}, nil
}

// defaultMemMb 把 DefaultMem（如 "512M"）解析成 MiB，解析失败退回 512。
func defaultMemMb() int {
	v := DefaultMem
	if n, err := ParseMemMb(v); err == nil {
		return n
	}
	return 512
}

// ParseMemMb 解析 "512M" / "1G" / "512" 这类内存写法为 MiB。
func ParseMemMb(s string) (int, error) {
	s = strings.TrimSpace(strings.ToUpper(s))
	if s == "" {
		return 0, i18n.Errorf("内存为空", "memory is empty")
	}
	mult := 1
	switch {
	case strings.HasSuffix(s, "G"):
		mult = 1024
		s = strings.TrimSuffix(s, "G")
	case strings.HasSuffix(s, "M"):
		s = strings.TrimSuffix(s, "M")
	case strings.HasSuffix(s, "K"):
		s = strings.TrimSuffix(s, "K")
		return 0, i18n.Errorf("内存请用 MiB（如 512M、1G），不支持 K", "specify memory in MiB (e.g. 512M, 1G); K is not supported")
	}
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		return 0, i18n.Errorf("内存格式无效：%q", "invalid memory format: %q", s)
	}
	return n * mult, nil
}

// ValidateMemMb 校验单个 UML 容器的内存（MiB）是否落在预算内。
func ValidateMemMb(memMb int, exclude string) error {
	b, err := MemBudgetOf(exclude)
	if err != nil {
		return err
	}
	if memMb < b.MinMb || memMb > b.MaxMb {
		return i18n.Errorf("UML 内存需在 %d-%d MiB 之间（设备共 %d MiB，已为 Android 预留 %d MiB）", "UML memory must be between %d-%d MiB (device has %d MiB total, %d MiB reserved for Android)",
			b.MinMb, b.MaxMb, b.TotalMb, b.ReserveMb)
	}
	if memMb > b.AvailableMb {
		return i18n.Errorf("UML 内存 %d MiB 超过可用额度 %d MiB：已运行的 UML 共占 %d MiB，", "UML memory %d MiB exceeds the available %d MiB: running UML instances use %d MiB,"+
			i18n.T("上限 %d MiB（已为 Android 预留 %d MiB）", "limit %d MiB (%d MiB reserved for Android)"),
			memMb, b.AvailableMb, b.UsedMb, b.MaxMb, b.ReserveMb)
	}
	return nil
}

// MemArgFor 返回传给 UML 内核的 mem= 参数值：优先实例的 MemMb，再退回环境变量与默认。
func MemArgFor(m *inst.Meta) string {
	if m != nil && m.MemMb > 0 {
		return fmt.Sprintf("%dM", m.MemMb)
	}
	return MemSize()
}
