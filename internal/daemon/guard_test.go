package daemon

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func TestParseCgroupMembershipExactName(t *testing.T) {
	data := "12:memory:/user.slice/abox-demo\n" +
		"0::/apps/abox-demo\n" +
		"3:cpu:/apps/abox-demo2\n" +
		"4:cpu:/apps/abox-demo/sub\n" +
		"badline\n"
	got := parseCgroupMembership(data, "abox-demo")
	// 只认组名完整收尾的路径：abox-demo2 与 abox-demo/sub 都不是实例组本身。
	want := []string{"12:memory:/user.slice/abox-demo", "0::/apps/abox-demo"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("归属行匹配不对:\n got=%v\nwant=%v", got, want)
	}
	// 组名必须完整匹配，不能把 abox-demo2 当成 abox-demo。
	if got := parseCgroupMembership("0::/apps/abox-demo2\n", "abox-demo"); len(got) != 0 {
		t.Fatalf("abox-demo2 不该被当成 abox-demo: %v", got)
	}
}

func fakeCgroupTree(t *testing.T) (*cgroupIdentity, int, int) {
	t.Helper()
	root := t.TempDir()
	write := func(pid int, body string) {
		dir := filepath.Join(root, fmt.Sprint(pid))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "cgroup"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(101, "0::/apps/abox-demo\n3:cpu:/abox-demo\n")
	write(202, "0::/user.slice/user-1000.slice/session-1.scope\n3:cpu:/top-app\n")
	write(203, "0::/apps/abox-demo\n3:cpu:/top-app\n")
	id := newCgroupIdentity(root, 101, "abox-demo")
	if id == nil || len(id.lines) != 2 {
		t.Fatalf("应识别出实例的两个归属行: %+v", id)
	}
	return id, 101, 202
}

// 跨组判断必须拿 /proc/<pid>/cgroup 的完整行比对：同组放行，宿主进程拒绝，
// 读不到也拒绝（不把未知进程误放过去）。
func TestCgroupIdentityContainsPID(t *testing.T) {
	id, own, foreign := fakeCgroupTree(t)
	if !id.containsPID(own) {
		t.Fatal("同组进程应判为属于容器")
	}
	if id.containsPID(foreign) {
		t.Fatal("宿主 session scope 里的进程不该被当成容器进程")
	}
	if id.containsPID(203) {
		t.Fatal("只在一个 controller 子树同名、另一个归属行不同的进程不该被当成容器进程")
	}
	if id.containsPID(999) {
		t.Fatal("读不到 cgroup 的 PID 必须按不属于处理")
	}
	if id.containsPID(0) || id.containsPID(-1) {
		t.Fatal("非正 PID 不该被判为属于容器")
	}
}

func TestSeccompGuardProgram(t *testing.T) {
	filters := seccompGuardProgram()
	if filters[0].Code != unix.BPF_LD|unix.BPF_W|unix.BPF_ABS ||
		filters[0].K != 4 {
		t.Fatalf("第一条应加载 seccomp_data.arch: %+v", filters[0])
	}
	last := filters[len(filters)-1]
	if last.Code != unix.BPF_RET|unix.BPF_K ||
		last.K != uint32(unix.SECCOMP_RET_ERRNO|unix.EPERM) {
		t.Fatalf("最后一条应拒绝未知架构: %+v", last)
	}
	names := strings.Join(seccompGuardedNames(), ",")
	for _, want := range []string{"kill", "tgkill", "ptrace", "process_vm_writev", "pidfd_open", "prlimit64"} {
		if !strings.Contains(names, want) {
			t.Fatalf("受管 syscall 缺 %s: %s", want, names)
		}
	}
	allow, notif, errno := 0, 0, 0
	for _, f := range filters {
		if f.Code == unix.BPF_RET|unix.BPF_K {
			switch f.K {
			case uint32(unix.SECCOMP_RET_ALLOW):
				allow++
			case uint32(unix.SECCOMP_RET_USER_NOTIF):
				notif++
			case uint32(unix.SECCOMP_RET_ERRNO | unix.EPERM):
				errno++
			}
		}
	}
	if allow != len(guardArchitectures) {
		t.Fatalf("每个受支持架构应各有一条默认放行，实际 %d", allow)
	}
	wantNotif := 0
	for _, arch := range guardArchitectures {
		wantNotif += len(guardArchNRs[arch])
	}
	if notif != wantNotif {
		t.Fatalf("USER_NOTIF 返回条数=%d，期望 %d", notif, wantNotif)
	}
	if errno != 2 { // x86_64 号段高位置位（x32）拒绝 + 未知架构兜底
		t.Fatalf("EPERM 返回条数=%d，期望 2", errno)
	}
	// 所有表项都要有名字与四套架构的号，且单架构内不重复。
	for _, s := range guardSyscallNames {
		for _, arch := range guardArchitectures {
			nr, ok := guardArchNRs[arch][s.op]
			if !ok || nr <= 0 {
				t.Fatalf("%s 在架构 %#x 上缺系统调用号", s.name, arch)
			}
		}
	}
}

func TestGuardOpForArchitectures(t *testing.T) {
	cases := []struct {
		arch uint32
		nr   int32
		want guardOp
	}{
		{unix.AUDIT_ARCH_AARCH64, 129, opKill},
		{unix.AUDIT_ARCH_AARCH64, 117, opPtrace},
		{unix.AUDIT_ARCH_ARM, 37, opKill},
		{unix.AUDIT_ARCH_ARM, 268, opTgkill},
		{unix.AUDIT_ARCH_X86_64, 62, opKill},
		{unix.AUDIT_ARCH_X86_64, 101, opPtrace},
		{unix.AUDIT_ARCH_I386, 37, opKill},
		{unix.AUDIT_ARCH_I386, 335, opRtTgsigqueueinfo},
	}
	for _, c := range cases {
		got, ok := guardOpFor(c.arch, c.nr)
		if !ok || got != c.want {
			t.Errorf("guardOpFor(%#x,%d)=%v,%v 期望 %v", c.arch, c.nr, got, ok, c.want)
		}
	}
	if _, ok := guardOpFor(unix.AUDIT_ARCH_X86_64, 37); ok {
		t.Error("x86_64 的 37 号不是受管 syscall（兼容表不能串到 native 架构）")
	}
	if _, ok := guardOpFor(0xdeadbeef, 62); ok {
		t.Error("未知架构不该映射出操作")
	}
}

func TestDecodeSeccompNotificationArch(t *testing.T) {
	b := make([]byte, seccompNotifSize)
	le := binary.NativeEndian
	le.PutUint64(b[0:8], 42)
	le.PutUint32(b[8:12], 777)
	le.PutUint32(b[16:20], 268)
	le.PutUint32(b[20:24], unix.AUDIT_ARCH_ARM)
	le.PutUint64(b[32:40], 11)
	n, ok := decodeSeccompNotification(b)
	if !ok || n.id != 42 || n.pid != 777 || n.nr != 268 || n.arch != unix.AUDIT_ARCH_ARM || n.args[0] != 11 {
		t.Fatalf("通知解码不对: %+v ok=%v", n, ok)
	}
}

func guardNotif(op guardOp, args ...uint64) guardOpArgs {
	var a [6]uint64
	copy(a[:], args)
	return guardOpArgs{op: op, args: a}
}

type guardOpArgs struct {
	op   guardOp
	args [6]uint64
}

func TestGuardAllowOnlyOwnCgroup(t *testing.T) {
	id, own, foreign := fakeCgroupTree(t)
	g := &guardServer{name: "demo", identity: id}
	const missing = 999

	cases := []struct {
		name string
		n    guardOpArgs
		want bool
	}{
		{"kill 自己的进程", guardNotif(opKill, uint64(own), 0), true},
		{"kill 宿主进程", guardNotif(opKill, uint64(foreign), 0), false},
		{"kill 不存在 PID", guardNotif(opKill, missing, 0), false},
		{"kill -1 广播", guardNotif(opKill, ^uint64(0), 0), false},
		{"kill 0 自己的进程组", guardNotif(opKill, 0, 0), true},
		{"kill 自己的进程组", guardNotif(opKill, uint64(^uint64(0)-uint64(own)+1), 0), true},
		{"kill 宿主进程组", guardNotif(opKill, uint64(^uint64(0)-uint64(foreign)+1), 0), false},
		{"tgkill 自己", guardNotif(opTgkill, uint64(own), uint64(own), 0), true},
		{"tgkill 跨宿主线程", guardNotif(opTgkill, uint64(own), uint64(foreign), 0), false},
		{"tkill 宿主", guardNotif(opTkill, uint64(foreign), 0), false},
		{"rt_sigqueueinfo 宿主", guardNotif(opRtSigqueueinfo, uint64(foreign), 0, 0), false},
		{"rt_tgsigqueueinfo 宿主", guardNotif(opRtTgsigqueueinfo, uint64(foreign), uint64(foreign), 0), false},
		{"pidfd_open 自己", guardNotif(opPidfdOpen, uint64(own), 0), true},
		{"pidfd_open 宿主", guardNotif(opPidfdOpen, uint64(foreign), 0), false},
		{"ptrace TRACEME", guardNotif(opPtrace, unix.PTRACE_TRACEME, 0), true},
		{"ptrace attach 自己", guardNotif(opPtrace, unix.PTRACE_ATTACH, uint64(own)), true},
		{"ptrace attach 宿主", guardNotif(opPtrace, unix.PTRACE_ATTACH, uint64(foreign)), false},
		{"process_vm_readv 自己", guardNotif(opProcessVMReadv, uint64(own), 0), true},
		{"process_vm_writev 宿主", guardNotif(opProcessVMWritev, uint64(foreign), 0), false},
		{"kcmp 一方宿主", guardNotif(opKcmp, uint64(own), uint64(foreign), 0), false},
		{"kcmp 0 当自己", guardNotif(opKcmp, 0, uint64(own), 0), true},
		{"sched_setaffinity 自己", guardNotif(opSchedSetaffinity, uint64(own), 0), true},
		{"sched_setaffinity 宿主", guardNotif(opSchedSetaffinity, uint64(foreign), 0), false},
		{"sched_setaffinity pid 0", guardNotif(opSchedSetaffinity, 0, 0), true},
		{"setpriority 自己", guardNotif(opSetpriority, unix.PRIO_PROCESS, uint64(own), 0), true},
		{"setpriority 宿主", guardNotif(opSetpriority, unix.PRIO_PROCESS, uint64(foreign), 0), false},
		{"setpriority 进程组", guardNotif(opSetpriority, unix.PRIO_PGRP, 0, 0), false},
		{"ioprio_set 宿主", guardNotif(opIoprioSet, ioprioWhoProcess, uint64(foreign), 0), false},
		{"ioprio_set 其它 which", guardNotif(opIoprioSet, 2, uint64(own), 0), false},
		{"prlimit64 宿主", guardNotif(opPrlimit64, uint64(foreign)), false},
		{"prlimit64 自己", guardNotif(opPrlimit64, uint64(own)), true},
		{"migrate_pages 宿主", guardNotif(opMigratePages, uint64(foreign)), false},
		{"move_pages 宿主", guardNotif(opMovePages, uint64(foreign)), false},
	}
	for _, c := range cases {
		if got := g.allow(c.n.op, c.n.args); got != c.want {
			t.Errorf("%s: allow=%v，期望 %v", c.name, got, c.want)
		}
	}
}

func TestGuardSkipMessage(t *testing.T) {
	fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_SEQPACKET|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fds[0])
	notifyGuardSkip(fds[1], "测试跳过")
	_ = unix.Close(fds[1])
	status, listener, text, err := recvGuardMessage(fds[0])
	if err != nil {
		t.Fatal(err)
	}
	if status != 'S' || listener != -1 || text != "测试跳过" {
		t.Fatalf("退让消息解析不对: status=%q listener=%d text=%q", status, listener, text)
	}
}

// TestProcessGuardIntegration 在子进程里实际装一次 user_notif 过滤器并走通
// holder 裁决链路：kill 自己放行，kill(-1) 被返回 EPERM。非 root 下用
// PR_SET_NO_NEW_PRIVS 满足安装条件；内核没有 user_notif 时跳过。
func TestProcessGuardIntegration(t *testing.T) {
	if os.Getenv("ABOX_GUARD_HELPER") == "1" {
		runGuardHelper()
		return
	}
	if !seccompUserNotifAvailable() {
		t.Skip("当前内核未提供 seccomp user_notif")
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestProcessGuardIntegration$")
	cmd.Env = append(os.Environ(), "ABOX_GUARD_HELPER=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("进程隔离链路验证失败: %v\n%s", err, out)
	}
}

func runGuardHelper() {
	fail := func(format string, args ...any) {
		fmt.Fprintf(os.Stderr, "guard helper: "+format+"\n", args...)
		os.Exit(1)
	}
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		fail("PR_SET_NO_NEW_PRIVS: %v", err)
	}
	// 用自己真实 /proc/self/cgroup 的归属行构造 identity。
	data, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		fail("读 /proc/self/cgroup: %v", err)
	}
	name := ""
	for _, raw := range strings.Split(string(data), "\n") {
		parts := strings.SplitN(strings.TrimSpace(raw), ":", 3)
		if len(parts) == 3 {
			path := strings.TrimRight(parts[2], "/")
			if i := strings.LastIndexByte(path, '/'); i >= 0 {
				path = path[i+1:]
			}
			if path != "" {
				name = path
				break
			}
		}
	}
	if name == "" {
		fail("无法从 /proc/self/cgroup 解析组名: %q", data)
	}
	id := newCgroupIdentity("/proc", os.Getpid(), name)
	if id == nil {
		fail("无法建立自己的 cgroup identity")
	}
	fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_SEQPACKET|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		fail("socketpair: %v", err)
	}
	srv := &guardServer{name: "guard-test", identity: id}
	ready := make(chan error, 1)
	go func() {
		status, listener, text, err := recvGuardMessage(fds[0])
		if err != nil {
			ready <- err
			return
		}
		if status != 'F' || listener < 0 {
			ready <- fmt.Errorf("意外消息 status=%q listener=%d text=%q", status, listener, text)
			return
		}
		unix.CloseOnExec(listener)
		go srv.serve(listener)
		_, err = unix.Write(fds[0], []byte{1})
		ready <- err
	}()
	runtime.LockOSThread()
	if err := installProcessGuard(fds[1]); err != nil {
		fail("installProcessGuard: %v", err)
	}
	_ = unix.Close(fds[1])
	if err := <-ready; err != nil {
		fail("collector: %v", err)
	}
	// 对自己发信号 0：属同组，应放行并成功。
	if err := unix.Kill(os.Getpid(), 0); err != nil {
		fail("同组 kill 自己应放行: %v", err)
	}
	// kill(-1, 0) 会扫到宿主进程，应在 user_notif 裁决里直接返回 EPERM。
	if err := unix.Kill(-1, 0); !errors.Is(err, unix.EPERM) {
		fail("kill(-1) 应被进程隔离拒绝为 EPERM，实际 %v", err)
	}
	os.Exit(0)
}

// runGuardBPF 用最小解释器执行 seccompGuardProgram 生成的 BPF，验证各架构
// 的跳转逻辑（只覆盖本过滤器用到的指令）。
func runGuardBPF(t *testing.T, filters []unix.SockFilter, arch, nr uint32) uint32 {
	t.Helper()
	data := make([]byte, 64)
	le := binary.NativeEndian
	le.PutUint32(data[0:4], nr)
	le.PutUint32(data[4:8], arch)
	var a uint32
	for pc := 0; pc < len(filters); {
		f := filters[pc]
		switch f.Code {
		case unix.BPF_LD | unix.BPF_W | unix.BPF_ABS:
			if int(f.K)+4 > len(data) {
				t.Fatalf("BPF 读取越界 offset=%d", f.K)
			}
			a = le.Uint32(data[f.K : f.K+4])
			pc++
		case unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K:
			if a == f.K {
				pc += 1 + int(f.Jt)
			} else {
				pc += 1 + int(f.Jf)
			}
		case unix.BPF_JMP | unix.BPF_JGE | unix.BPF_K:
			if a >= f.K {
				pc += 1 + int(f.Jt)
			} else {
				pc += 1 + int(f.Jf)
			}
		case unix.BPF_RET | unix.BPF_K:
			return f.K
		default:
			t.Fatalf("BPF 出现未预期指令: %+v", f)
		}
	}
	t.Fatal("BPF 没有返回")
	return 0
}

func TestSeccompGuardProgramDispatch(t *testing.T) {
	filters := seccompGuardProgram()
	notif := uint32(unix.SECCOMP_RET_USER_NOTIF)
	allow := uint32(unix.SECCOMP_RET_ALLOW)
	deny := uint32(unix.SECCOMP_RET_ERRNO | unix.EPERM)
	// 每个架构、每个受管 syscall 都应命中 USER_NOTIF，不受管 syscall 放行。
	for _, arch := range guardArchitectures {
		seen := map[int]guardOp{}
		for _, s := range guardSyscallNames {
			nr := guardArchNRs[arch][s.op]
			if prev, dup := seen[nr]; dup {
				t.Errorf("架构 %#x 上下系统调用号 %d 同时映射 %s 与 %s", arch, nr, guardOpName(prev), s.name)
			}
			seen[nr] = s.op
			if got := runGuardBPF(t, filters, arch, uint32(nr)); got != notif {
				t.Errorf("arch=%#x nr=%d(%s) 应返回 USER_NOTIF，得到 %#x", arch, nr, s.name, got)
			}
		}
		if got := runGuardBPF(t, filters, arch, 9999); got != allow {
			t.Errorf("arch=%#x 未受管 syscall 应放行，得到 %#x", arch, got)
		}
	}
	// 未知架构不能绕过：直接 EPERM。
	if got := runGuardBPF(t, filters, 0xdeadbeef, 62); got != deny {
		t.Errorf("未知架构应 EPERM，得到 %#x", got)
	}
	// x86_64 上 x32 ABI 共用 arch 但号段带高位，不能借 62 号混进受管分支或放行。
	if got := runGuardBPF(t, filters, unix.AUDIT_ARCH_X86_64, 0x40000000|62); got != deny {
		t.Errorf("x32 syscall 应 EPERM，得到 %#x", got)
	}
	// compat 架构不能串用 native 号：x86_64 用 i386 的 kill=37 应放行。
	if got := runGuardBPF(t, filters, unix.AUDIT_ARCH_X86_64, 37); got != allow {
		t.Errorf("x86_64 的 37 号不是受管 syscall，应放行，得到 %#x", got)
	}
}

func TestProbeGuardContinueFailsWhenChildExits(t *testing.T) {
	script := filepath.Join(t.TempDir(), "fake-abox")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := probeGuardContinue(script); err == nil {
		t.Fatal("子进程直接退出时探针必须失败，不能当成 CONTINUE 可用")
	}
}

// 探针被 SIGSYS 杀掉（继承的 seccomp 链被激活）时，要和「内核不支持」分开报：
// 前者是「在这里探不出来」，后者是「设备真的没有这一层」。
func TestProbeGuardContinueReportsSysc(t *testing.T) {
	script := filepath.Join(t.TempDir(), "fake-abox")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nkill -SYS $$\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	err := probeGuardContinue(script)
	if err == nil {
		t.Fatal("探针被 SIGSYS 杀掉时必须失败")
	}
	if !errors.Is(err, errGuardProbeSysc) {
		t.Fatalf("应报成「探不出来」而不是普通失败: %v", err)
	}
}
