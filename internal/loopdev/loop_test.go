package loopdev

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// 预检的结论表：这些情况下都还能拿到设备，不该提前拒绝启动。
func TestStatusUsable(t *testing.T) {
	cases := []struct {
		desc string
		st   Status
		want bool
	}{
		{"有空闲", Status{Free: 3, Total: 8}, true},
		{"全占但内核允许新建", Status{Free: 0, Total: 49, Dynamic: true}, true},
		{"那块盘自己还挂着", Status{Free: 0, Total: 49, Holder: "/dev/block/loop7"}, true},
		{"全占但有僵尸绑定可回收", Status{Free: 0, Total: 49, Limit: 49, Zombies: 2}, true},
		{"全占且固定池", Status{Free: 0, Total: 49, Ctl: true, Limit: 49}, false},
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
	// 固定池子且没有回收空间时要把上限说清楚，别让人以为还能再加。
	fixed := Status{Free: 0, Total: 64, Ctl: true, Limit: 64}.Unavailable().Error()
	if !strings.Contains(fixed, "内核池子上限 64") {
		t.Errorf("固定池该报上限:\n%s", fixed)
	}
	// 有僵尸绑定时给出 losetup -d 的手工出路（正常情况下 abox 自己会回收）。
	dead := Status{Free: 0, Total: 49, Ctl: true, Limit: 49, Zombies: 3}.Unavailable().Error()
	if !strings.Contains(dead, "3 个设备绑着已经消失的文件") || !strings.Contains(dead, "losetup -d") {
		t.Errorf("僵尸绑定该单独说明:\n%s", dead)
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

// 回收的判据必须保守：能证明后端文件没了才动，读不到不等于没了。
func TestBackingDead(t *testing.T) {
	cases := []struct {
		desc    string
		path    string
		statErr error
		deleted bool
		want    bool
	}{
		{"说不出路径的绑定", "", nil, false, false}, // 保守：宁可少回收也不拆别人正在用的盘
		{"内核标了 deleted", "/data/abox/x.ext4 (deleted)", nil, true, true},
		{"文件确实没了", "/data/abox/gone.ext4", os.ErrNotExist, false, true},
		{"裸 errno 的 ENOENT", "/data/abox/gone.ext4", syscall.ENOENT, false, true},
		{"目录都不在了", "/data/abox/gone.ext4", syscall.ENOTDIR, false, true},
		{"文件还在（APEX 之类）", "/apex/i.apex", nil, false, false},
		{"没权限读别人的目录", "/data/data/x/app.img", os.ErrPermission, false, false},
	}
	for _, c := range cases {
		if got := backingDead(c.path, c.statErr, c.deleted); got != c.want {
			t.Errorf("%s: backingDead = %v，期望 %v", c.desc, got, c.want)
		}
	}
}

// 回收前必须排除还在挂载表里的设备：文件被删不代表没人用（OTA 后常见）。
func TestMountsMention(t *testing.T) {
	proc := "/dev/block/loop7 /data xfs rw 0 0\n" +
		"/dev/block/loop12 /apex/com.android.runtime ext4 ro 0 0\n" +
		"/dev/block/loop12p1 /apex/other ext4 ro 0 0\n" +
		"/dev/block/dm-0 /data erofs ro 0 0\n"
	cases := []struct{ dev, want string }{
		{"/dev/block/loop12", "yes"},
		{"/dev/loop12", "yes"}, // 同序号不同节点名，也是同一个设备
		{"/dev/block/loop13", "no"},
		{"/dev/block/dm-9", "no"},  // 没出现在挂载表里
		{"/dev/block/loop1", "no"}, // 别把 loop1 当成 loop12 的别名
	}
	for _, c := range cases {
		got := "no"
		if mountsMention(proc, c.dev) {
			got = "yes"
		}
		if got != c.want {
			t.Errorf("%s 的挂载判断 = %s，期望 %s", c.dev, got, c.want)
		}
	}
}

// 池子上限决定还能不能 ADD；GET_MAX 读不到时退回 max_loop，都不行才按不限量处理。
func TestPoolLimitShape(t *testing.T) {
	limit, dynamic := func() (int, bool) {
		ctl, err := openControl()
		if err != nil {
			t.Skip("没有 /dev/loop-control（需要 root 或内核未开 loop）")
		}
		defer ctl.close()
		return ctl.poolLimit()
	}()
	if limit <= 0 {
		t.Errorf("池子上限读出来是 %d，应该有个正数", limit)
	}
	if !dynamic && limit < 1 {
		t.Errorf("固定池的上限必须可用：%d/%v", limit, dynamic)
	}
}

func nodeFiles() (n int) {
	matches, err := filepath.Glob("/sys/class/block/loop*")
	if err != nil {
		return -1
	}
	return len(matches)
}
