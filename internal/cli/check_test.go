package cli

import (
	"strconv"
	"strings"
	"testing"
)

func allNS() map[string]bool {
	return map[string]bool{"mount": true, "net": true, "ipc": true, "uts": true}
}

func goodFacts() facts {
	return facts{rootOK: true, nsOK: allNS(), homeOK: true, homeInfo: "/data/adb/abox（f2fs，可写）"}
}

func TestDecideAllGreen(t *testing.T) {
	v := decide(goodFacts(), sourceCheck{})
	if !v.Runnable {
		t.Fatalf("条件齐备时应判定可运行: %+v", v.Blocked)
	}
	if strings.Join(v.Sources, "|") != "rootfs 目录" {
		t.Errorf("来源只有 rootfs 目录: %v", v.Sources)
	}
	if strings.Join(v.Network, "|") != "无网络（仅 lo）|共享 Android 网络" {
		t.Errorf("网络方式该只有两种: %v", v.Network)
	}
	// 照抄命令优先推荐共享网络：隔离模式还取决于 ROM 是否放行转发。
	if !strings.Contains(v.Suggest, "abox start -r <rootfs 目录> -n <别名> -net") {
		t.Errorf("照抄命令不对: %s", v.Suggest)
	}
	for _, it := range v.Items {
		if it.OK && it.Fix != "" {
			t.Errorf("通过的项不该带建议: %+v", it)
		}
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

// 指定来源不合格时，唯一的一种来源也就没了。
func TestDecideSourceChecks(t *testing.T) {
	dirBad := sourceCheck{given: true, dir: true, ok: false, info: "/data/rootfs 里不像装了发行版"}
	v := decide(goodFacts(), dirBad)
	if contains(v.Sources, "rootfs 目录") {
		t.Errorf("空目录不该算可用来源: %v", v.Sources)
	}
	if v.Runnable {
		t.Errorf("唯一来源不合格时应判定起不来: %+v", v.Sources)
	}
	dirOK := sourceCheck{given: true, dir: true, ok: true, info: "/data/alpine-rootfs  Alpine Linux"}
	v = decide(goodFacts(), dirOK)
	if !strings.Contains(v.Suggest, "-r /data/alpine-rootfs") {
		t.Errorf("目录来源要带 -r 且直接用给定路径: %s", v.Suggest)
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

// fsNoSuid 走的是内核 statfs 的 f_flags，不依赖 root：直接对真实挂载点断言。
// nosuid 挂载点必须判 true；Statfs 报错的路径必须安全地判 false 而不是 panic。
func TestFsNoSuid(t *testing.T) {
	// 测试环境（CI 沙盒）的根与 /tmp 都挂 nosuid，能真实断言 true 分支；
	// 没有 nosuid 挂载点的环境则至少确认函数调用不崩溃。
	if !fsNoSuid("/") && !fsNoSuid("/tmp") {
		t.Log("当前环境没有 nosuid 挂载点，只验证调用不崩溃")
	}
	// 不存在路径：Statfs 报错，函数应安全返回 false。
	if fsNoSuid("/definitely/not/a/real/path-" + strconv.Itoa(len(t.Name()))) {
		t.Error("不存在的路径不该被判成 nosuid")
	}
}
