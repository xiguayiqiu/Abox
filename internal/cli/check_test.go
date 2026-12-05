package cli

import (
	"strings"
	"testing"
)

func allNS() map[string]bool {
	return map[string]bool{"mount": true, "net": true, "ipc": true, "uts": true}
}

func goodFacts() facts {
	return facts{rootOK: true, nsOK: allNS(), homeOK: true, homeInfo: "/data/local/tmp/abox（f2fs，可写）",
		loopOK: true, loopInfo: "20 空闲 / 69 存在", ext4OK: true}
}

func TestDecideAllGreen(t *testing.T) {
	v := decide(goodFacts(), sourceCheck{})
	if !v.Runnable {
		t.Fatalf("条件齐备时应判定可运行: %+v", v.Blocked)
	}
	if strings.Join(v.Sources, "|") != "ext4|rootfs 目录" {
		t.Errorf("两种来源都该可用: %v", v.Sources)
	}
	if strings.Join(v.Network, "|") != "无网络（仅 lo）|共享 Android 网络" {
		t.Errorf("网络方式该只有两种: %v", v.Network)
	}
	// 照抄命令优先推荐共享网络：隔离模式还取决于 ROM 是否放行转发。
	if !strings.Contains(v.Suggest, "abox start <rootfs.ext4 或 rootfs 目录> -n <别名> -net") {
		t.Errorf("照抄命令不对: %s", v.Suggest)
	}
	for _, it := range v.Items {
		if it.OK && it.Fix != "" {
			t.Errorf("通过的项不该带建议: %+v", it)
		}
	}
}

// loop 不可用只挡住磁盘方式，目录方式必须还能跑——这正是 -r 的意义。
func TestDecideNoLoopKeepsDirMode(t *testing.T) {
	f := goodFacts()
	f.loopOK = false
	f.loopInfo = "49 个全部被占用，内核也不允许动态新建"
	v := decide(f, sourceCheck{})
	if !v.Runnable {
		t.Error("没有可用 loop 时目录方式也该判定可运行")
	}
	if strings.Join(v.Sources, "|") != "rootfs 目录" {
		t.Errorf("磁盘方式该被排除: %v", v.Sources)
	}
	if !strings.Contains(v.Suggest, "-r <rootfs 目录>") {
		t.Errorf("照抄命令该直接给目录写法: %s", v.Suggest)
	}
}

// 没有网络命名空间时只剩共享 Android 网络一种方式（无网络模式建不起来）。
func TestDecideNoNetNS(t *testing.T) {
	f := goodFacts()
	f.nsOK["net"] = false
	v := decide(f, sourceCheck{})
	if !v.Runnable {
		t.Error("没有 netns 时共享网络方式也该能跑")
	}
	if strings.Join(v.Network, "|") != "共享 Android 网络" {
		t.Errorf("只剩共享模式: %v", v.Network)
	}
	if !strings.Contains(v.Suggest, " -net") {
		t.Errorf("照抄命令该带上 -net: %s", v.Suggest)
	}
}

func TestDecideNotRoot(t *testing.T) {
	f := goodFacts()
	f.rootOK = false
	f.nsOK = map[string]bool{"mount": false, "net": false, "ipc": false, "uts": false}
	v := decide(f, sourceCheck{})
	if v.Runnable {
		t.Fatal("非 root 必须判定起不来")
	}
	// 非 root 时 unshare 一律被拒，不能把结论写成「内核没编命名空间」。
	if len(v.Blocked) == 0 {
		t.Errorf("应给出阻塞项: %+v", v.Blocked)
	}
	for _, b := range v.Blocked {
		if b.Name == "命名空间" && !strings.Contains(b.Fix, "su") {
			t.Errorf("命名空间的建议应指向提权: %+v", b)
		}
	}
	if v.Suggest != "" {
		t.Errorf("起不来时不该给照抄命令: %s", v.Suggest)
	}
}

// 指定来源不合格时，只排除对应那一种方式。
func TestDecideSourceChecks(t *testing.T) {
	dirBad := sourceCheck{given: true, dir: true, ok: false, info: "/data/rootfs 里不像装了发行版"}
	v := decide(goodFacts(), dirBad)
	if contains(v.Sources, "rootfs 目录") {
		t.Errorf("空目录不该算可用来源: %v", v.Sources)
	}
	if !contains(v.Sources, "ext4") {
		t.Errorf("磁盘方式不受影响: %v", v.Sources)
	}
	imgBad := sourceCheck{given: true, dir: false, ok: false, info: "/data/alpine.ext4 是块空盘"}
	v = decide(goodFacts(), imgBad)
	if contains(v.Sources, "ext4") || !contains(v.Sources, "rootfs 目录") {
		t.Errorf("空盘该只挡住磁盘方式: %v", v.Sources)
	}
	imgOK := sourceCheck{given: true, dir: false, ok: true, info: "/data/alpine.ext4  大小 500.0M  ext4"}
	v = decide(goodFacts(), imgOK)
	if !strings.Contains(v.Suggest, "/data/alpine.ext4") {
		t.Errorf("照抄命令要直接用给定的来源: %s", v.Suggest)
	}
	dirOK := sourceCheck{given: true, dir: true, ok: true, info: "/data/alpine-rootfs  Alpine Linux"}
	v = decide(goodFacts(), dirOK)
	if !strings.Contains(v.Suggest, "-r /data/alpine-rootfs") {
		t.Errorf("目录来源要带 -r: %s", v.Suggest)
	}
}

// 状态目录不可用（tmpfs、不可写、socket 路径过长）同样是底线问题。
func TestDecideBadHome(t *testing.T) {
	f := goodFacts()
	f.homeOK = false
	f.homeInfo = "/tmp/abox（tmpfs）"
	f.homeFix = "状态目录要落在真实存储上"
	v := decide(f, sourceCheck{})
	if v.Runnable {
		t.Error("状态目录在 tmpfs 上时不该判定可运行")
	}
	found := false
	for _, b := range v.Blocked {
		if b.Name == "状态目录" {
			found = true
		}
	}
	if !found {
		t.Errorf("状态目录该进阻塞项: %+v", v.Blocked)
	}
}

func TestPadToUsesDisplayWidth(t *testing.T) {
	if got := padTo("命名空间", 10); len(got) != len("命名空间")+2 {
		t.Errorf("四个汉字占 8 列，补到 10 列应加 2 个空格: %q", got)
	}
	if got := padTo("root", 10); got != "root      " {
		t.Errorf("ASCII 按字符补: %q", got)
	}
}

func TestReasonsShortens(t *testing.T) {
	got := reasons([]checkItem{{Name: "root", Info: "uid=1000，SELinux Enforcing"}})
	if len(got) != 1 || got[0] != "root uid=1000" {
		t.Errorf("结论行只留第一个子句: %v", got)
	}
}
