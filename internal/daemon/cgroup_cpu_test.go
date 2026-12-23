package daemon

import "testing"

// 核列表解析：cpuset 的写法有区间也有枚举，两种都要认。
func TestParseCPUList(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"0-7", "0-7"},
		{"0,2,4", "0,2,4"},
		{"0-3,8", "0-3,8"},
		{"", ""},
		{"垃圾", ""},
		{"3-1", ""},
	}
	for _, c := range cases {
		got := parseCPUList(c.in)
		if len(got) == 0 && c.want == "" {
			continue
		}
		if formatCPUList(got) != c.want {
			t.Errorf("%q 解析成 %q（want %q）", c.in, formatCPUList(got), c.want)
		}
	}
}

// 压回 cpuset 写法：连续段合并成区间。
func TestFormatCPUList(t *testing.T) {
	if got := formatCPUList([]int{0, 1, 2, 3, 4, 5, 6, 7}); got != "0-7" {
		t.Errorf("连续段该写成区间: %s", got)
	}
	if got := formatCPUList([]int{0, 1, 2, 4}); got != "0-2,4" {
		t.Errorf("断开的段该分开写: %s", got)
	}
	if got := formatCPUList([]int{3}); got != "3" {
		t.Errorf("单个核不该带区间: %s", got)
	}
}

// 限核集合取父组的 90%：这是「容器最多占多少 CPU」的实际口径。
func TestCPUSetForPercent(t *testing.T) {
	if got := cpuSetForPercent("0-7", 90); got != "0-6" {
		t.Errorf("8 核取 90%% 应得 7 核: %s", got)
	}
	// 父组只有 1 个核时也要留 1 个，否则容器连启动都做不了。
	if got := cpuSetForPercent("0", 90); got != "0" {
		t.Errorf("单核机器该保底留 1 核: %s", got)
	}
	if got := cpuSetForPercent("0-3", 90); got != "0-2" {
		t.Errorf("4 核取 90%% 应得 3 核: %s", got)
	}
	if got := cpuSetForPercent("", 90); got != "" {
		t.Errorf("读不到父组核集合时不该瞎编: %s", got)
	}
	// 父组核不从 0 开始时，取的是父组自己的前 90%。
	if got := cpuSetForPercent("4-7", 90); got != "4-6" {
		t.Errorf("该取父组的前 90%%: %s", got)
	}
}

// uclamp 的值有两套格式：Android 的 v1 用百分比，cgroup2 用 0-1024 的整数。
// 解析时统一折算成百分数，才好核对「写进去的」和「读回来的」是不是一回事。
func TestParsePercent(t *testing.T) {
	cases := []struct {
		in   string
		want float64
	}{
		{"90.00", 90},
		{"90%", 90},
		{"0.9", 0.9},
		{"921", 921.0 * 100 / 1024.0},
		{"max", -1},
		{"", -1},
	}
	for _, c := range cases {
		got := parsePercent(c.in)
		if c.want < 0 {
			if got >= 0 {
				t.Errorf("%q 该解析不出来，却得到 %v", c.in, got)
			}
			continue
		}
		if diff := got - c.want; diff > 0.01 || diff < -0.01 {
			t.Errorf("%q 解析成 %v（want %v）", c.in, got, c.want)
		}
	}
}

// 写进去之后要回读核对：格式写错时内核会拒，或者悄悄存成别的值。
func TestUclampValueAccepted(t *testing.T) {
	if !uclampValueAccepted("90.00", "90%") {
		t.Error("v1 的百分比写法该认")
	}
	if !uclampValueAccepted("921", "921") {
		t.Error("v2 的整数写法该认")
	}
	if uclampValueAccepted("max", "90%") {
		t.Error("回读 max 说明没限住，不该算写进去了")
	}
	if uclampValueAccepted("", "90%") {
		t.Error("读不到值不该算写进去了")
	}
}

// uclamp 的取值有两套格式，写错内核直接拒——这正是这台设备上最初「限额没生效」的坑。
// v1 cpuctl 认百分比，cgroup2 认 0-1024 的整数。
func TestUclampMaxValue(t *testing.T) {
	if got := uclampMaxValue("/dev/cpuctl"); got != "90%" {
		t.Errorf("v1 该写百分比: %s", got)
	}
	if got := uclampMaxValue(cgroupV2Root); got != "921" {
		t.Errorf("v2 该写 0-1024 的整数: %s", got)
	}
	// 回读校验要认得出这两种写法是同一个值。
	if !uclampValueAccepted("90.00", uclampMaxValue("/dev/cpuctl")) {
		t.Error("v1 写进去的百分比该能通过回读校验")
	}
	if !uclampValueAccepted("921", uclampMaxValue(cgroupV2Root)) {
		t.Error("v2 写进去的整数该能通过回读校验")
	}
}
