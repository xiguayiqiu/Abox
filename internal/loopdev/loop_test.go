package loopdev

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 预检的结论表：这三种情况下都还能拿到设备，不该提前拒绝启动。
func TestStatusUsable(t *testing.T) {
	cases := []struct {
		desc string
		st   Status
		want bool
	}{
		{"有空闲", Status{Free: 3, Total: 8}, true},
		{"全占但内核允许新建", Status{Free: 0, Total: 49, Dynamic: true}, true},
		{"那块盘自己还挂着", Status{Free: 0, Total: 49, Holder: "/dev/block/loop7"}, true},
		{"全占且固定池", Status{Free: 0, Total: 49}, false},
		{"一个设备都没有", Status{}, false},
	}
	for _, c := range cases {
		if got := c.st.Usable(); got != c.want {
			t.Errorf("%s: Usable() = %v，期望 %v", c.desc, got, c.want)
		}
	}
}

// 没有可用设备时的提示必须给出可直接照抄的 -r 用法，而不是只说 EBUSY。
func TestUnavailableMessage(t *testing.T) {
	st := Status{Free: 0, Total: 49, Busy: []string{"loop0=/apex/x.apex", "loop1=已绑定(路径读不到)"}}
	msg := st.Unavailable().Error()
	for _, want := range []string{
		"未发现可用 loop 设备",
		"49 个全部被占用",
		"abox start -r <rootfs 目录> -n <别名>",
		"tar -xpf",
		"abox ps",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("提示里缺 %q:\n%s", want, msg)
		}
	}
	if !strings.Contains(msg, "loop0=/apex/x.apex") {
		t.Errorf("该列出占用举例:\n%s", msg)
	}
	if strings.Contains(msg, "一个 loop 设备都没有") {
		t.Errorf("Total>0 时不该说设备不存在:\n%s", msg)
	}
	empty := Status{}.Unavailable().Error()
	if !strings.Contains(empty, "一个 loop 设备都没有") || !strings.Contains(empty, "insmod loop.ko") {
		t.Errorf("完全没有 loop 设备时该给加载模块的建议:\n%s", empty)
	}
}

// dynamicPool 读不到 sysfs 时按“允许动态”处理，把最终判断交给 LOOP_CTL_ADD。
func TestDynamicPoolMatchesSysfs(t *testing.T) {
	b, err := os.ReadFile("/sys/module/loop/parameters/max_loop")
	if err != nil {
		if !dynamicPool() {
			t.Error("读不到 max_loop 时应按允许动态处理，别提前判死")
		}
		return
	}
	want := strings.TrimSpace(string(b)) == "0"
	if got := dynamicPool(); got != want {
		t.Errorf("max_loop=%q 时 dynamicPool = %v，期望 %v", strings.TrimSpace(string(b)), got, want)
	}
}

// Probe 不能有任何副作用：它会被 abox start 在写元数据之前调用。
func TestProbeDoesNotTouchDevices(t *testing.T) {
	before := nodeFiles()
	st := Probe("/nonexistent/image.ext4")
	if after := nodeFiles(); after != before {
		t.Fatalf("Probe 改变了 /sys/class/block 下的 loop 数量: %d -> %d", before, after)
	}
	if st.Total < 0 || st.Free > st.Total {
		t.Errorf("统计不合理: %+v", st)
	}
}

func nodeFiles() (n int) {
	matches, err := filepath.Glob("/sys/class/block/loop*")
	if err != nil {
		return -1
	}
	return len(matches)
}
