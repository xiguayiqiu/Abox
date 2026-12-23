package daemon

import (
	"strings"
	"testing"

	"abox/internal/inst"

	"golang.org/x/sys/unix"
)

// 退让阶梯绝不能把网络空间让掉：独立 netns 是用户点名的隔离，
// 静默退回共享 Android 网络等于换了承诺。
func TestNSAttemptsKeepsNet(t *testing.T) {
	for _, needNet := range []bool{true, false} {
		ats := nsAttempts(needNet)
		if len(ats) != 8 {
			t.Fatalf("needNet=%v 应有 8 档，得到 %d", needNet, len(ats))
		}
		if !ats[0].full || missingOf(ats[0].flags) != "" {
			t.Errorf("needNet=%v 第一档该是完整组合: %+v", needNet, ats[0])
		}
		if ats[0].flags&unix.CLONE_NEWCGROUP == 0 {
			t.Errorf("完整组合应启用 cgroup 视图隔离: %+v", ats[0])
		}
		for _, a := range ats {
			if a.flags&unix.CLONE_NEWNS == 0 {
				t.Errorf("%s 没有挂载空间，容器挂载会漏到 Android 上", a.label)
			}
			hasNet := a.flags&unix.CLONE_NEWNET != 0
			if hasNet != needNet {
				t.Errorf("%s 的网络空间与请求不符（needNet=%v）", a.label, needNet)
			}
			if needNet != strings.Contains(a.label, "+net") {
				t.Errorf("%s 的标签该反映出是否新建网络空间", a.label)
			}
		}
	}
}

// 原厂内核没编 CONFIG_IPC_NS 时（实测的一加 NE2210 就是这样），
// 探测应该直接把带 IPC 的两档去掉，而不是继续盲试。
func TestRefineAttempts(t *testing.T) {
	ats := nsAttempts(true)
	got := refineAttempts(ats[1:], []nsItem{{key: "ipc"}})
	if len(got) == 0 || got[0].label != "mount+uts+cgroup+net" {
		t.Fatalf("IPC 被拒时应保住还能用的 UTS 与 cgroup，得到 %+v", got)
	}
	if got[0].flags&unix.CLONE_NEWIPC != 0 {
		t.Error("被拒的 IPC 还留在候选里")
	}
	if got[0].flags&unix.CLONE_NEWNET == 0 || got[0].flags&unix.CLONE_NEWNS == 0 ||
		got[0].flags&unix.CLONE_NEWCGROUP == 0 {
		t.Error("网络、挂载与可用的 cgroup 空间不该被去掉")
	}
	if got[0].full {
		t.Error("收窄出来的组合算退让，必须让上层写说明")
	}
	if note := degradeNote(got[0], nil); !strings.Contains(note, "IPC 隔离") ||
		strings.Contains(note, "主机名隔离") {
		t.Errorf("退让说明要列出实际少掉的隔离（这里只该少 IPC）: %s", note)
	}
	// cgroup 空间不可用时退让掉视图隔离，其余隔离照常，且不重复候选。
	got = refineAttempts(ats[1:], []nsItem{{key: "cgroup"}})
	if len(got) == 0 {
		t.Fatal("cgroup 被拒时应退让而不是放弃启动")
	}
	for _, a := range got {
		if a.flags&unix.CLONE_NEWCGROUP != 0 {
			t.Errorf("被拒的 cgroup 还留在候选里: %+v", a)
		}
	}
	if len(got) != 4 {
		t.Errorf("去掉 cgroup 后应合并重复档位，得到 %d 档: %+v", len(got), got)
	}
	if got[0].label != "mount+uts+ipc+net" {
		t.Errorf("cgroup 不可用时应尽量保留 uts 与 ipc，得到 %s", got[0].label)
	}
	if note := degradeNote(got[0], nil); !strings.Contains(note, "cgroup 视图隔离") {
		t.Errorf("cgroup 退让说明应点出缺少的隔离: %s", note)
	}
	// 挂载空间被拒就没有退让余地。
	if out := refineAttempts(ats, []nsItem{{key: "mount"}}); out != nil {
		t.Errorf("mount 被拒时不该给出候选: %+v", out)
	}
	// 单项都能建（说明是「一起申请被拒」）时保持原阶梯。
	if out := refineAttempts(ats, nil); len(out) != len(ats) {
		t.Errorf("没探测出问题时不该改动阶梯: %+v", out)
	}
}

func TestDegradeNoteReadable(t *testing.T) {
	ats := nsAttempts(true)
	note := degradeNote(ats[1], []string{"unshare(mount+uts+ipc+cgroup+net): operation not permitted"})
	for _, want := range []string{"unshare(mount+ipc+cgroup+net)", "主机名隔离", "已试"} {
		if !strings.Contains(note, want) {
			t.Errorf("退让说明里缺 %q: %s", want, note)
		}
	}
}

// 诊断文案必须给出能照抄的命令，而不是只把 errno 抛回来。
func TestNSAdvice(t *testing.T) {
	m := &inst.Meta{Name: "alpine", Image: "/data/alpine-rootfs", Net: inst.NetNone}
	net := nsAdvice(m, []nsItem{{key: "net"}})
	for _, want := range []string{"-net", "abox start -r /data/alpine-rootfs -n alpine", "不会替你把不联网"} {
		if !strings.Contains(net, want) {
			t.Errorf("net 被拒的提示里缺 %q:\n%s", want, net)
		}
	}
	mnt := nsAdvice(m, []nsItem{{key: "mount"}})
	for _, want := range []string{"su", "abox doctor", "拒绝在这种条件下启动"} {
		if !strings.Contains(mnt, want) {
			t.Errorf("mount 被拒的提示里缺 %q:\n%s", want, mnt)
		}
	}
	dir := &inst.Meta{Name: "alpine", Image: "/data/alpine-rootfs", Net: inst.NetNone}
	d := nsAdvice(dir, []nsItem{{key: "net"}})
	if !strings.Contains(d, "abox start -r /data/alpine-rootfs") {
		t.Errorf("来源命令该带 -r:\n%s", d)
	}
}

// holder 一次都没拉起来时，错误里要能看出试了什么、下一步做什么。
func TestHolderStartErrorReadable(t *testing.T) {
	m := &inst.Meta{Name: "alpine", Image: "/data/alpine-rootfs", Net: inst.NetNone}
	err := holderStartError(m, []string{
		"unshare(mount+uts+ipc+net): operation not permitted",
		"unshare(mount+ipc+net): operation not permitted",
		"unshare(mount+net): operation not permitted",
	}, unix.EPERM)
	msg := err.Error()
	for _, want := range []string{"启动容器会话进程失败", "已尝试的命名空间组合",
		"unshare(mount+net)", "abox doctor"} {
		if !strings.Contains(msg, want) {
			t.Errorf("诊断里缺 %q:\n%s", want, msg)
		}
	}
	// 自身二进制路径失效时不该让用户去查命名空间。
	dead := holderStartError(m, []string{"unshare(mount+uts+ipc+cgroup+net): no such file or directory"}, unix.ENOENT)
	if !strings.Contains(dead.Error(), "可执行文件") {
		t.Errorf("ENOENT 应指向二进制路径问题:\n%s", dead.Error())
	}
}

func TestDescribeNSErr(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{unix.EPERM, "operation not permitted"},
		{unix.EINVAL, "CONFIG_NET_NS"},
		{unix.ENOMEM, "out of memory"},
	} {
		if got := describeNSErr(c.err); !strings.Contains(got, c.want) {
			t.Errorf("%v 应解释成含 %q 的话，得到 %q", c.err, c.want, got)
		}
	}
}

// 目录必须覆盖 Linux 全部 8 个命名空间，且需求分类固定：mount 需要，net/ipc/uts/cgroup 可忽略（有就用、没有退让），其余不需要。
func TestNamespaceCatalog(t *testing.T) {
	cat := NamespaceCatalog()
	if len(cat) != 8 {
		t.Fatalf("应列出 8 个 Linux 命名空间，得到 %d", len(cat))
	}
	want := map[string]string{
		"mount":  NSNeedRequired,
		"net":    NSNeedIgnorable,
		"ipc":    NSNeedIgnorable,
		"uts":    NSNeedIgnorable,
		"pid":    NSNeedUnused,
		"user":   NSNeedUnused,
		"cgroup": NSNeedIgnorable,
		"time":   NSNeedUnused,
	}
	for _, st := range cat {
		if want[st.Key] != st.Need {
			t.Errorf("%s 的需求分类应为 %s，得到 %s", st.Key, want[st.Key], st.Need)
		}
		if st.Label == "" || st.Meaning == "" {
			t.Errorf("%s 缺少标签或含义说明: %+v", st.Key, st)
		}
	}
	// 启动阶梯只认 mount/net/ipc/uts/cgroup：PID/user/time 探测失败不该混进启动失败列表。
	for i := range cat {
		cat[i].OK = true
	}
	cat[4].OK = false // pid（目录顺序第 5 项）
	if bad := refusedFrom(cat); len(bad) != 0 {
		t.Errorf("只缺 pid 时启动失败列表应为空: %+v", bad)
	}
	cat[6].OK = false // cgroup
	if bad := refusedFrom(cat); len(bad) != 1 || bad[0].key != "cgroup" {
		t.Errorf("缺 cgroup 时应进入可退让列表: %+v", bad)
	}
	cat[4].OK = true
	cat[0].OK = false // mount
	if bad := refusedFrom(cat); len(bad) != 2 {
		t.Errorf("mount 与 cgroup 被拒时都该在启动失败列表里: %+v", bad)
	}
}
