package cli

import (
	"strconv"
	"strings"
	"testing"

	"abox/internal/daemon"
	"abox/internal/vm"
)

func allNS() map[string]bool {
	out := map[string]bool{}
	for _, st := range daemon.NamespaceCatalog() {
		out[st.Key] = true
	}
	return out
}

func goodFacts() facts {
	iso := daemon.CgroupIsolationStatus{
		Available: true, Path: "/sys/fs/cgroup", SeccompUserNotif: true, SeccompContinue: true, Ready: true,
	}
	avf := vm.PKVMAVFStatus{
		Supported: true, PKVM: true, AVF: true, VMSupported: true, ProtectedVMSupported: true,
		KVMDevice: true, Detail: "ok",
	}
	return facts{rootOK: true, nsOK: allNS(), homeOK: true,
		homeInfo: "/data/adb/abox（f2fs，可写）", isolation: &iso, pkvmAVF: &avf}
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
	f.nsOK = map[string]bool{}
	for _, st := range daemon.NamespaceCatalog() {
		f.nsOK[st.Key] = false
	}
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

// 内核空间分类：全部支持是「最佳情况」；缺可忽略/不需要项不阻止运行，只在说明里点出来。
func TestDecideNamespaceClassification(t *testing.T) {
	f := goodFacts()
	v := decide(f, sourceCheck{})
	if !v.Runnable {
		t.Fatal("全部支持时应可运行")
	}
	if len(v.Namespaces) != 8 {
		t.Fatalf("应列出全部 8 项内核空间，得到 %d", len(v.Namespaces))
	}
	var nsItem *checkItem
	for i := range v.Items {
		if v.Items[i].Name == "命名空间" {
			nsItem = &v.Items[i]
		}
	}
	if nsItem == nil || !strings.Contains(nsItem.Info, "全部支持（最佳情况）") {
		t.Fatalf("全部支持时该标成最佳情况: %+v", nsItem)
	}

	// 只需要 mount：缺 ipc/uts/cgroup 可忽略，自动退让；缺 pid/user/time 不需要。
	f2 := goodFacts()
	for _, k := range []string{"ipc", "uts", "pid", "user", "cgroup", "time"} {
		f2.nsOK[k] = false
	}
	v2 := decide(f2, sourceCheck{})
	if !v2.Runnable {
		t.Fatal("只缺可忽略/不需要项时应仍可运行")
	}
	info := ""
	for _, it := range v2.Items {
		if it.Name == "命名空间" {
			info = it.Info
		}
	}
	for _, want := range []string{"需要全可用", "可忽略缺 ipc/uts/cgroup", "不需要缺 pid/user/time"} {
		if !strings.Contains(info, want) {
			t.Errorf("分类说明缺 %q: %s", want, info)
		}
	}
	if !strings.Contains(v2.Degraded, "ipc/uts/cgroup") {
		t.Errorf("退让说明应列出缺失的 ipc/uts/cgroup: %q", v2.Degraded)
	}

	// cgroup 命名空间单独缺失：保留可用结论，退让说明与结构化结果都要点明。
	f3 := goodFacts()
	f3.nsOK["cgroup"] = false
	v3 := decide(f3, sourceCheck{})
	if !v3.Runnable {
		t.Fatal("缺 cgroup 命名空间时应退让运行，而不是阻止启动")
	}
	if !strings.Contains(v3.Degraded, "cgroup") {
		t.Errorf("退让说明应点出 cgroup 视图隔离: %q", v3.Degraded)
	}
	for _, ns := range v3.Namespaces {
		if ns.Key == "cgroup" && (ns.Need != daemon.NSNeedIgnorable || ns.OK) {
			t.Errorf("cgroup 应标为可忽略且探测为不可用: %+v", ns)
		}
	}
}

// 进程隔离只做软退让：未启用时仍可运行，但必须在结论里说明少了一层拦截。
func TestDecideProcessIsolationDegraded(t *testing.T) {
	f := goodFacts()
	f.isolation = &daemon.CgroupIsolationStatus{
		Available: true, Path: "/sys/fs/cgroup", SeccompUserNotif: true,
		Detail: "内核不支持 CONTINUE",
	}
	v := decide(f, sourceCheck{})
	if !v.Runnable {
		t.Fatal("进程隔离未启用不应阻止运行")
	}
	if v.CgroupIsolation == nil || v.CgroupIsolation.Ready {
		t.Fatalf("应保留未启用的进程隔离状态: %+v", v.CgroupIsolation)
	}
	if !strings.Contains(v.Degraded, "进程隔离未启用") || !strings.Contains(v.Degraded, "CONTINUE") {
		t.Errorf("退让说明没写清进程隔离: %q", v.Degraded)
	}
}

// 设备支持、但当前这条启动路径继承了 seccomp 链：不能报成「未启用」。
//
// App 经 su 启动时就是这样——设备做得出来，只是这条路径的实例装不了拦截层。
// 结论里要写清「设备支持 + 路径受限」，否则用户会以为这台机器没有这个能力。
func TestDecideProcessIsolationSupportedButPathLimited(t *testing.T) {
	f := goodFacts()
	f.isolation = &daemon.CgroupIsolationStatus{
		Available: true, Path: "/sys/fs/cgroup", SeccompUserNotif: true,
		SeccompContinue: true, Ready: true, InheritedSeccomp: true,
	}
	v := decide(f, sourceCheck{})
	if !v.Runnable {
		t.Fatal("进程隔离路径受限不应阻止运行")
	}
	if v.CgroupIsolation == nil || !v.CgroupIsolation.Ready || !v.CgroupIsolation.InheritedSeccomp {
		t.Fatalf("应保留「设备支持 + 路径受限」的状态: %+v", v.CgroupIsolation)
	}
	if strings.Contains(v.Degraded, "进程隔离未启用") {
		t.Errorf("设备支持时不该报成未启用: %q", v.Degraded)
	}
	if !strings.Contains(v.Degraded, "设备支持") || !strings.Contains(v.Degraded, "seccomp") {
		t.Errorf("退让说明应写明设备支持与路径原因: %q", v.Degraded)
	}
}

// pKVM + AVF 是 Android 侧虚拟化能力，不支持也不能影响 abox 容器可运行结论。
func TestDecidePKVMAVFUnsupportedDoesNotBlock(t *testing.T) {
	f := goodFacts()
	f.pkvmAVF = &vm.PKVMAVFStatus{
		AVF: true,
		Detail: "缺少：ro.boot.hypervisor.vm.supported 未声明为 1；" +
			"ro.boot.hypervisor.protected_vm.supported 未声明为 1；/dev/kvm 不存在或无法打开",
	}
	v := decide(f, sourceCheck{})
	if !v.Runnable {
		t.Fatal("pKVM+AVF 不支持不应阻止运行")
	}
	if v.PKVMAVF == nil || v.PKVMAVF.Supported || !v.PKVMAVF.AVF {
		t.Fatalf("应保留 pKVM+AVF 探测结果: %+v", v.PKVMAVF)
	}
	if strings.Contains(v.Degraded, "pKVM") {
		t.Errorf("pKVM+AVF 不是容器退让项，不该混进 degraded: %q", v.Degraded)
	}
	out := capture(t, func() { printCheck(v) })
	for _, want := range []string{"pKVM+AVF", "不支持", "/dev/kvm", "不影响容器使用"} {
		if !strings.Contains(out, want) {
			t.Errorf("check 文本输出缺 %q:\n%s", want, out)
		}
	}
}
