package daemon

import (
	"abox/internal/i18n"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// 进程隔离的做法：
//
//   - cgroup 负责“归属”：holder 和它 fork 出来的所有会话都在同一个 abox-<别名> cgroup；
//   - 会话入口 __entry 装一个 seccomp user_notif 过滤器，只拦进程管理相关 syscall；
//   - holder 收到通知后查目标 PID 的 /proc/<pid>/cgroup：同组放行，跨组返回 EPERM。
//
// 这样容器里 ps / /proc 照旧能看到 Android 进程（不启用 PID namespace），但 kill、
// ptrace、process_vm_*、改调度/优先级/资源限制等会打到宿主进程的操作会被挡住。
// cgroup 不可用时 holder 不建这条链路，__entry 也不装过滤器，行为与原来完全一致。

const (
	// seccomp notification ABI 固定大小（Linux uapi linux/seccomp.h）：
	// struct seccomp_notif { u64 id; u32 pid; u32 flags; struct seccomp_data data; } = 80
	// struct seccomp_notif_resp { u64 id; s64 val; s32 error; u32 flags; } = 24
	// 按字节偏移手动编解码，避免 32 位/64 位对齐差异。
	seccompNotifSize     = 80
	seccompNotifRespSize = 24

	ioprioWhoProcess = 1
)

// guardOp 是受管 syscall 的语义编号；BPF 按架构映射系统调用号，holder 只按语义裁决。
type guardOp int

const (
	opKill guardOp = iota + 1
	opTkill
	opTgkill
	opRtSigqueueinfo
	opRtTgsigqueueinfo
	opPidfdOpen
	opPtrace
	opProcessVMReadv
	opProcessVMWritev
	opKcmp
	opSchedSetparam
	opSchedSetscheduler
	opSchedSetaffinity
	opSchedSetattr
	opSetpriority
	opIoprioSet
	opPrlimit64
	opMigratePages
	opMovePages
)

// guardSyscallNames 是交给 holder 按 cgroup 归属裁决的 syscall 清单与稳定顺序。
// 只列“用一个 PID 就能改/动另一个进程”的调用；普通文件、网络、执行类不碰。
var guardSyscallNames = []struct {
	op   guardOp
	name string
}{
	{opKill, "kill"},
	{opTkill, "tkill"},
	{opTgkill, "tgkill"},
	{opRtSigqueueinfo, "rt_sigqueueinfo"},
	{opRtTgsigqueueinfo, "rt_tgsigqueueinfo"},
	{opPidfdOpen, "pidfd_open"},
	{opPtrace, "ptrace"},
	{opProcessVMReadv, "process_vm_readv"},
	{opProcessVMWritev, "process_vm_writev"},
	{opKcmp, "kcmp"},
	{opSchedSetparam, "sched_setparam"},
	{opSchedSetscheduler, "sched_setscheduler"},
	{opSchedSetaffinity, "sched_setaffinity"},
	{opSchedSetattr, "sched_setattr"},
	{opSetpriority, "setpriority"},
	{opIoprioSet, "ioprio_set"},
	{opPrlimit64, "prlimit64"},
	{opMigratePages, "migrate_pages"},
	{opMovePages, "move_pages"},
}

// guardArchitectures 的顺序固定，seccompGuardProgram 按它生成 BPF。
// 同一份 abox 二进制可能跑在 64 位内核上、容器里跑 32 位二进制（ANDROID 5.4 多数带 compat），
// 所以过滤器同时识别 arm64/arm 与 x86_64/i386，不能只拿编译目标架构的系统调用号硬套。
var guardArchitectures = []uint32{
	unix.AUDIT_ARCH_AARCH64,
	unix.AUDIT_ARCH_ARM,
	unix.AUDIT_ARCH_X86_64,
	unix.AUDIT_ARCH_I386,
}

// guardArchNRs[arch][op] 是各架构稳定的 syscall 号（与 Go 编译目标无关）。
var guardArchNRs = map[uint32]map[guardOp]int{
	unix.AUDIT_ARCH_AARCH64: {
		opKill: 129, opTkill: 130, opTgkill: 131,
		opRtSigqueueinfo: 138, opRtTgsigqueueinfo: 240,
		opPidfdOpen: 434, opPtrace: 117,
		opProcessVMReadv: 270, opProcessVMWritev: 271, opKcmp: 272,
		opSchedSetparam: 118, opSchedSetscheduler: 119,
		opSchedSetaffinity: 122, opSchedSetattr: 274,
		opSetpriority: 140, opIoprioSet: 30, opPrlimit64: 261,
		opMigratePages: 238, opMovePages: 239,
	},
	unix.AUDIT_ARCH_ARM: {
		opKill: 37, opTkill: 238, opTgkill: 268,
		opRtSigqueueinfo: 178, opRtTgsigqueueinfo: 363,
		opPidfdOpen: 434, opPtrace: 26,
		opProcessVMReadv: 376, opProcessVMWritev: 377, opKcmp: 378,
		opSchedSetparam: 154, opSchedSetscheduler: 156,
		opSchedSetaffinity: 241, opSchedSetattr: 380,
		opSetpriority: 97, opIoprioSet: 314, opPrlimit64: 369,
		opMigratePages: 400, opMovePages: 344,
	},
	unix.AUDIT_ARCH_X86_64: {
		opKill: 62, opTkill: 200, opTgkill: 234,
		opRtSigqueueinfo: 129, opRtTgsigqueueinfo: 297,
		opPidfdOpen: 434, opPtrace: 101,
		opProcessVMReadv: 310, opProcessVMWritev: 311, opKcmp: 312,
		opSchedSetparam: 142, opSchedSetscheduler: 144,
		opSchedSetaffinity: 203, opSchedSetattr: 314,
		opSetpriority: 141, opIoprioSet: 251, opPrlimit64: 302,
		opMigratePages: 256, opMovePages: 279,
	},
	unix.AUDIT_ARCH_I386: {
		opKill: 37, opTkill: 238, opTgkill: 270,
		opRtSigqueueinfo: 178, opRtTgsigqueueinfo: 335,
		opPidfdOpen: 434, opPtrace: 26,
		opProcessVMReadv: 347, opProcessVMWritev: 348, opKcmp: 349,
		opSchedSetparam: 154, opSchedSetscheduler: 156,
		opSchedSetaffinity: 241, opSchedSetattr: 351,
		opSetpriority: 97, opIoprioSet: 289, opPrlimit64: 340,
		opMigratePages: 294, opMovePages: 317,
	},
}

var (
	guardNameByOp = func() map[guardOp]string {
		m := make(map[guardOp]string, len(guardSyscallNames))
		for _, s := range guardSyscallNames {
			m[s.op] = s.name
		}
		return m
	}()
	guardOpByArchNR = func() map[uint32]map[int32]guardOp {
		out := make(map[uint32]map[int32]guardOp, len(guardArchNRs))
		for arch, table := range guardArchNRs {
			m := make(map[int32]guardOp, len(table))
			for op, nr := range table {
				m[int32(nr)] = op
			}
			out[arch] = m
		}
		return out
	}()
)

func seccompGuardedNames() []string {
	names := make([]string, 0, len(guardSyscallNames))
	for _, s := range guardSyscallNames {
		names = append(names, s.name)
	}
	return names
}

func guardOpName(op guardOp) string {
	if name, ok := guardNameByOp[op]; ok {
		return name
	}
	return fmt.Sprintf("op#%d", int(op))
}

func guardOpFor(arch uint32, nr int32) (guardOp, bool) {
	table, ok := guardOpByArchNR[arch]
	if !ok {
		return 0, false
	}
	op, ok := table[nr]
	return op, ok
}

// seccompGuardProgram 生成 BPF：先校验架构，再按该架构的系统调用号表命中受管
// syscall 就返回 USER_NOTIF；同架构未命中放行；不认识的架构直接 EPERM 防绕过。
func seccompGuardProgram() []unix.SockFilter {
	const x32SyscallBit = 0x40000000
	groupLen := func(arch uint32) int {
		n := 1 // LD nr
		if arch == unix.AUDIT_ARCH_X86_64 {
			n += 2 // 拒绝带 x32 号段高位的调用
		}
		for _, s := range guardSyscallNames {
			if _, ok := guardArchNRs[arch][s.op]; ok {
				n += 2
			}
		}
		return n + 1 // 默认 ALLOW
	}
	capHint := 1 + 1 // 初始 LD arch + 末尾 EPERM
	for _, arch := range guardArchitectures {
		capHint += 1 + groupLen(arch)
	}
	filters := make([]unix.SockFilter, 0, capHint)
	// struct seccomp_data: nr@0, arch@4
	filters = append(filters, unix.SockFilter{Code: unix.BPF_LD | unix.BPF_W | unix.BPF_ABS, K: 4})
	for _, arch := range guardArchitectures {
		g := groupLen(arch)
		if g > 255 {
			// 静态表不会到这里；真到了就把未知架构兜底改成放行前先截断，避免溢出跳过错位。
			panic(i18n.T("seccomp 进程隔离过滤器分组过长", "seccomp process isolation filter group too long"))
		}
		filters = append(filters, unix.SockFilter{
			Code: unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K,
			Jt:   0, Jf: uint8(g), K: arch,
		})
		filters = append(filters, unix.SockFilter{Code: unix.BPF_LD | unix.BPF_W | unix.BPF_ABS, K: 0})
		if arch == unix.AUDIT_ARCH_X86_64 {
			// x32 ABI 与 x86_64 共用 AUDIT_ARCH_X86_64，但系统调用号带 0x40000000 位。
			filters = append(filters,
				unix.SockFilter{Code: unix.BPF_JMP | unix.BPF_JGE | unix.BPF_K, Jt: 0, Jf: 1, K: x32SyscallBit},
				unix.SockFilter{Code: unix.BPF_RET | unix.BPF_K, K: uint32(unix.SECCOMP_RET_ERRNO | unix.EPERM)},
			)
		}
		for _, s := range guardSyscallNames {
			nr, ok := guardArchNRs[arch][s.op]
			if !ok {
				continue
			}
			filters = append(filters,
				unix.SockFilter{Code: unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K, Jt: 0, Jf: 1, K: uint32(nr)},
				unix.SockFilter{Code: unix.BPF_RET | unix.BPF_K, K: uint32(unix.SECCOMP_RET_USER_NOTIF)},
			)
		}
		filters = append(filters, unix.SockFilter{Code: unix.BPF_RET | unix.BPF_K, K: uint32(unix.SECCOMP_RET_ALLOW)})
	}
	filters = append(filters, unix.SockFilter{
		Code: unix.BPF_RET | unix.BPF_K, K: uint32(unix.SECCOMP_RET_ERRNO | unix.EPERM),
	})
	return filters
}

// guardLinkError 表示过滤器已经装上，但把 listener 交给 holder 失败。
// 这种情况不能继续 exec（listener 没人收会让容器里相关 syscall 永远卡住），
// 所以按会话启动失败处理；安装过滤器本身失败则只退让、不阻断。
type guardLinkError struct{ err error }

func (e *guardLinkError) Error() string {
	return i18n.T("交接进程隔离通知通道失败: ", "Failed to hand over process isolation notification channel: ") + e.err.Error()
}
func (e *guardLinkError) Unwrap() error { return e.err }

// installProcessGuard 在 __entry 当前线程装 user_notif 过滤器，把 listener fd
// 通过 notifyFD 交给 holder，并等 holder 确认已开始收通知。
func installProcessGuard(notifyFD int) error {
	filters := seccompGuardProgram()
	prog := unix.SockFprog{Len: uint16(len(filters)), Filter: &filters[0]}
	fd, _, errno := unix.Syscall(unix.SYS_SECCOMP, unix.SECCOMP_SET_MODE_FILTER,
		uintptr(unix.SECCOMP_FILTER_FLAG_NEW_LISTENER), uintptr(unsafe.Pointer(&prog)))
	runtime.KeepAlive(filters)
	if errno != 0 {
		return i18n.Errorf("安装进程隔离 seccomp 过滤器失败: %v", "Failed to install process isolation seccomp filter: %v", errno)
	}
	listener := int(fd)
	if listener < 0 {
		return i18n.Errorf("安装进程隔离 seccomp 过滤器失败: 返回 fd=%d", "Failed to install process isolation seccomp filter: returned fd=%d", listener)
	}
	if err := sendGuardListener(notifyFD, listener); err != nil {
		_ = unix.Close(listener)
		return &guardLinkError{err: err}
	}
	// holder 已拿到一份 dup 后的 listener；本地这份不再需要，关掉避免泄漏。
	_ = unix.Close(listener)
	var ack [1]byte
	for {
		n, err := unix.Read(notifyFD, ack[:])
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return &guardLinkError{err: err}
		}
		if n != 1 || ack[0] != 1 {
			return &guardLinkError{err: errors.New(i18n.T("holder 未确认进程隔离 listener", "holder did not confirm process isolation listener"))}
		}
		return nil
	}
}

// notifyGuardSkip 告诉 holder 本次会话没有启用进程隔离（cgroup 在但过滤器跳过或装不上）。
// holder 只记日志，会话继续按原有方式启动。
func notifyGuardSkip(fd int, reason string) {
	data := append([]byte{'S'}, []byte(reason)...)
	for {
		err := unix.Sendmsg(fd, data, nil, nil, 0)
		if !errors.Is(err, unix.EINTR) {
			return
		}
	}
}

func sendGuardListener(notifyFD, listenerFD int) error {
	rights := unix.UnixRights(listenerFD)
	data := []byte{'F'}
	for {
		err := unix.Sendmsg(notifyFD, data, rights, nil, 0)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		return err
	}
}

// recvGuardMessage 读取一次会话入口交来的消息。
// 返回 status 字节、可选 listener fd（无则 -1）、附加文本与错误。
func recvGuardMessage(fd int) (byte, int, string, error) {
	buf := make([]byte, 512)
	oob := make([]byte, unix.CmsgSpace(4))
	for {
		n, oobn, _, _, err := unix.Recvmsg(fd, buf, oob, 0)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return 0, -1, "", err
		}
		if n == 0 {
			return 0, -1, "", errors.New(i18n.T("对端未发送数据就关闭", "Peer closed without sending data"))
		}
		listener := -1
		if oobn > 0 {
			msgs, perr := unix.ParseSocketControlMessage(oob[:oobn])
			if perr != nil {
				return 0, -1, "", perr
			}
			for i := range msgs {
				fds, ferr := unix.ParseUnixRights(&msgs[i])
				if ferr != nil {
					continue
				}
				if len(fds) > 0 {
					listener = fds[0]
					for _, extra := range fds[1:] {
						_ = unix.Close(extra)
					}
				}
			}
		}
		text := ""
		if n > 1 {
			text = string(buf[1:n])
		}
		return buf[0], listener, text, nil
	}
}

// collectGuardLink 接收一个会话交来的 listener 并开始服务；fd 归本函数关闭。
// 由 holder 在每个会话启动前用 goroutine 调用，不阻塞 cmd.Start。
func (h *holder) collectGuardLink(fd int, sessionID string) {
	defer unix.Close(fd)
	status, listener, text, err := recvGuardMessage(fd)
	if err != nil {
		i18n.Fprintf(os.Stderr, "abox holder(%s): 会话 %s 进程隔离通道无效: %v\n", "abox holder(%s): session %s process isolation channel invalid: %v\n", h.name, sessionID, err)
		return
	}
	if status != 'F' || listener < 0 {
		reason := text
		if reason == "" {
			reason = i18n.T("未提供 listener", "listener not provided")
		}
		i18n.Fprintf(os.Stderr, "abox holder(%s): 会话 %s 进程隔离跳过：%s\n", "abox holder(%s): session %s process isolation skipped: %s\n", h.name, sessionID, reason)
		return
	}
	// listener 不能被后续 fork/exec 的会话进程继承，只留在 holder 里。
	unix.CloseOnExec(listener)
	srv := &guardServer{name: h.name, identity: h.cgIdentity}
	// 先确认再开始收通知：确认后监听者立即接管，通知在 kernel 里排队不会丢；
	// serve 自己负责关闭 listener（最后一个持有该过滤器的进程退出时 poll 会收到 HUP）。
	if _, err := unix.Write(fd, []byte{1}); err != nil {
		i18n.Fprintf(os.Stderr, "abox holder(%s): 会话 %s 确认进程隔离失败: %v\n", "abox holder(%s): session %s failed to confirm process isolation: %v\n", h.name, sessionID, err)
		_ = unix.Close(listener)
		return
	}
	go srv.serve(listener)
}

// RunGuardProbe 是隐藏的 __guard-probe 子命令：装一次进程隔离过滤器后对自己
// kill(SIGKILL)，由父进程回 CONTINUE。只有内核真正执行 CONTINUE，子进程才会被
// SIGKILL 杀掉；如果旧内核只把 flags 当无效值、按 val=0 伪造成功，这里会走到
// 下一行并返回错误，不会误判成「支持 CONTINUE」。
func RunGuardProbe(args []string) error {
	runtime.LockOSThread()
	fd := -1
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, inline, hasInline := strings.Cut(a, "=")
		if name != "--guard-fd" {
			return i18n.Errorf("__guard-probe 不认识参数 %q", "__guard-probe does not recognize argument %q", a)
		}
		val := inline
		if !hasInline {
			if i+1 >= len(args) {
				return errors.New(i18n.T("--guard-fd 缺少取值", "--guard-fd is missing a value"))
			}
			i++
			val = args[i]
		}
		n, err := strconv.Atoi(val)
		if err != nil || n < 0 {
			return i18n.Errorf("--guard-fd 取值无效 %q", "--guard-fd has invalid value %q", val)
		}
		fd = n
	}
	if fd < 0 {
		return errors.New(i18n.T("__guard-probe 需要 --guard-fd", "__guard-probe requires --guard-fd"))
	}
	if err := installProcessGuard(fd); err != nil {
		_ = unix.Close(fd)
		return err
	}
	_ = unix.Close(fd)
	if err := unix.Kill(os.Getpid(), unix.SIGKILL); err != nil {
		return i18n.Errorf("seccomp user_notif CONTINUE 探针失败: %w", "seccomp user_notif CONTINUE probe failed: %w", err)
	}
	// kill(SIGKILL) 返回了：说明内核没有真正执行被 CONTINUE 放行的 syscall。
	return errors.New(i18n.T("内核未真正执行 seccomp user_notif CONTINUE（kill 返回但没有杀进程）", "Kernel did not actually execute seccomp user_notif CONTINUE (kill returned but did not kill the process)"))
}

// errGuardProbeSysc 表示探针子进程被 SIGSYS 掉了。
//
// 这多半不是「内核不支持」，而是当前进程继承了外来的 seccomp 过滤器链
// （App 经 su 启动时是 Android 的应用级策略）：探针装自己的过滤器会把那条
// 继承链一起激活，链里的策略当场把探针毙了。这种失败只能说明「在这里探不出来」，
// 调用方要区别于「内核没有 user_notif / CONTINUE」，别把设备能力说成不支持。
var errGuardProbeSysc = errors.New(i18n.T("守卫探针被 SIGSYS 杀掉（多半是继承的 seccomp 过滤器链被激活）", "Guard probe killed by SIGSYS (most likely an inherited seccomp filter chain got activated)"))

// killedBySysc 判断进程是不是被 SIGSYS 信号结束的。
func killedBySysc(err error) bool {
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		return false
	}
	ws, ok := ee.Sys().(syscall.WaitStatus)
	return ok && ws.Signaled() && ws.Signal() == syscall.SIGSYS
}

// probeGuardContinue 起一个 __guard-probe 子进程，实际走一遍
// user_notif → 父进程回 CONTINUE → kill(SIGKILL) 真正生效 的链路。
// 一部分 5.4 内核只暴露 user_notif 而没有 CONTINUE 标志；这时探针超时或
// NOTIF_SEND 返回 EINVAL，调用方据此退让，而不是让容器里的进程卡死或误报 EPERM。
func probeGuardContinue(self string) error {
	if self == "" {
		self = selfPath()
	}
	fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_SEQPACKET|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return i18n.Errorf("创建探针通道失败: %w", "Failed to create probe channel: %w", err)
	}
	child := os.NewFile(uintptr(fds[1]), "abox-guard-probe")
	var errBuf bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, self, "__guard-probe", "--guard-fd", "3")
	cmd.ExtraFiles = []*os.File{child}
	cmd.Stderr = &errBuf
	if err := cmd.Start(); err != nil {
		_ = child.Close()
		_ = unix.Close(fds[0])
		return i18n.Errorf("启动守卫探针失败: %w", "Failed to start guard probe: %w", err)
	}
	_ = child.Close()
	defer unix.Close(fds[0])
	// 收探针子进程：先给它自己退出的机会（多半是被 SIGSYS 毙了），还在跑才补 SIGKILL。
	// 顺序反了会让 SIGKILL 盖掉真正的死因，就分不清「继承链杀的」与「内核不支持」。
	killWait := func() error {
		ch := make(chan error, 1)
		go func() { ch <- cmd.Wait() }()
		select {
		case err := <-ch:
			return err
		case <-time.After(time.Second):
			_ = cmd.Process.Kill()
			return <-ch
		}
	}
	probeErr := func(err error) error {
		if msg := strings.TrimSpace(errBuf.String()); msg != "" {
			return i18n.Errorf("%w（探针：%s）", "%w (probe: %s)", err, msg)
		}
		return err
	}

	status, listener, text, err := recvGuardMessage(fds[0])
	if err != nil {
		// 探针多半是被继承的 seccomp 链当场毙了（SIGSYS）：这是「在这里探不出来」，
		// 不是「内核不支持」，两者要给不同的结论。
		if werr := killWait(); killedBySysc(werr) {
			return i18n.Errorf("%w：%v", "%w: %v", errGuardProbeSysc, err)
		}
		return probeErr(i18n.Errorf("守卫探针握手失败: %w", "Guard probe handshake failed: %w", err))
	}
	if status != 'F' || listener < 0 {
		killWait()
		reason := text
		if reason == "" {
			reason = i18n.T("未提供 listener", "listener not provided")
		}
		return probeErr(errors.New(reason))
	}
	defer unix.Close(listener)
	if _, err := unix.Write(fds[0], []byte{1}); err != nil {
		killWait()
		return probeErr(i18n.Errorf("确认守卫探针失败: %w", "Failed to confirm guard probe: %w", err))
	}

	// 等子进程真正触发一次受管 syscall。
	deadline := time.Now().Add(2 * time.Second)
	for {
		remain := time.Until(deadline)
		if remain <= 0 {
			if werr := killWait(); killedBySysc(werr) {
				return i18n.Errorf("%w：等待 user_notif 通知超时", "%w: timed out waiting for user_notif notification", errGuardProbeSysc)
			}
			return probeErr(errors.New(i18n.T("等待 user_notif 通知超时", "timed out waiting for user_notif notification")))
		}
		ms := int(remain / time.Millisecond)
		if ms <= 0 {
			ms = 1
		}
		pfd := []unix.PollFd{{Fd: int32(listener), Events: unix.POLLIN}}
		n, perr := unix.Poll(pfd, ms)
		if errors.Is(perr, unix.EINTR) {
			continue
		}
		if perr != nil {
			killWait()
			return probeErr(i18n.Errorf("等待 user_notif 通知失败: %w", "Failed waiting for user_notif notification: %w", perr))
		}
		if n > 0 {
			break
		}
	}
	buf := make([]byte, seccompNotifSize)
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(listener),
		uintptr(unix.SECCOMP_IOCTL_NOTIF_RECV), uintptr(unsafe.Pointer(&buf[0])))
	runtime.KeepAlive(buf)
	if errno != 0 {
		killWait()
		return probeErr(i18n.Errorf("接收 user_notif 失败: %v", "Failed to receive user_notif: %v", errno))
	}
	notif, ok := decodeSeccompNotification(buf)
	if !ok {
		killWait()
		return probeErr(errors.New(i18n.T("解析 user_notif 失败", "Failed to parse user_notif")))
	}
	resp := encodeSeccompResponse(notif.id, 0, 0, unix.SECCOMP_USER_NOTIF_FLAG_CONTINUE)
	_, _, serrno := unix.Syscall(unix.SYS_IOCTL, uintptr(listener),
		uintptr(unix.SECCOMP_IOCTL_NOTIF_SEND), uintptr(unsafe.Pointer(&resp[0])))
	runtime.KeepAlive(resp)
	if serrno != 0 {
		killWait()
		if serrno == unix.EINVAL || serrno == unix.ENOSYS {
			return probeErr(i18n.Errorf("内核不支持 SECCOMP_USER_NOTIF_FLAG_CONTINUE（%v）", "Kernel does not support SECCOMP_USER_NOTIF_FLAG_CONTINUE (%v)", serrno))
		}
		return probeErr(i18n.Errorf("回复 user_notif 失败: %v", "Failed to reply to user_notif: %v", serrno))
	}
	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()
	select {
	case werr := <-waitCh:
		var ee *exec.ExitError
		if errors.As(werr, &ee) {
			if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() && ws.Signal() == syscall.SIGKILL {
				return nil
			}
		}
		if werr == nil {
			return probeErr(errors.New(i18n.T("CONTINUE 未真正执行 kill(SIGKILL)：子进程存活退出", "CONTINUE did not actually execute kill(SIGKILL): child survived and exited")))
		}
		return probeErr(werr)
	case <-time.After(2 * time.Second):
		_ = cmd.Process.Kill()
		<-waitCh
		return probeErr(errors.New(i18n.T("守卫探针在 CONTINUE 后未退出", "Guard probe did not exit after CONTINUE")))
	}
}

type seccompNotification struct {
	id   uint64
	pid  uint32
	nr   int32
	arch uint32
	args [6]uint64
}

func decodeSeccompNotification(b []byte) (seccompNotification, bool) {
	if len(b) < seccompNotifSize {
		return seccompNotification{}, false
	}
	le := binary.NativeEndian
	var n seccompNotification
	n.id = le.Uint64(b[0:8])
	n.pid = le.Uint32(b[8:12])
	n.nr = int32(le.Uint32(b[16:20]))
	n.arch = le.Uint32(b[20:24])
	for i := 0; i < 6; i++ {
		off := 32 + i*8
		n.args[i] = le.Uint64(b[off : off+8])
	}
	return n, true
}

func encodeSeccompResponse(id uint64, val int64, errno int32, flags uint32) []byte {
	b := make([]byte, seccompNotifRespSize)
	le := binary.NativeEndian
	le.PutUint64(b[0:8], id)
	le.PutUint64(b[8:16], uint64(val))
	le.PutUint32(b[16:20], uint32(errno))
	le.PutUint32(b[20:24], flags)
	return b
}

// guardServer 服务一个 seccomp listener：所有裁决都只读本实例 cgroup 归属，
// 不改进程状态，也不依赖容器内可被篡改的 /proc 视图（读的是 holder 自己的 /proc）。
type guardServer struct {
	name     string
	identity *cgroupIdentity
	denyOnce sync.Once
}

func (g *guardServer) serve(fd int) {
	defer unix.Close(fd)
	buf := make([]byte, seccompNotifSize)
	for {
		// 先 poll：没有待处理通知时阻塞在这里，直到有通知（POLLIN）；
		// 最后一个装有该过滤器的进程退出后内核报 POLLHUP，就能退出协程并关掉 fd，
		// 避免每个会话长期泄漏一个 listener 与一个协程。
		for {
			pfd := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
			_, perr := unix.Poll(pfd, -1)
			if errors.Is(perr, unix.EINTR) {
				continue
			}
			if perr != nil {
				return
			}
			rev := pfd[0].Revents
			if rev&unix.POLLNVAL != 0 {
				return
			}
			if rev&unix.POLLIN != 0 {
				break
			}
			if rev&(unix.POLLHUP|unix.POLLERR) != 0 {
				return
			}
		}
		clear(buf)
		_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd),
			uintptr(unix.SECCOMP_IOCTL_NOTIF_RECV), uintptr(unsafe.Pointer(&buf[0])))
		runtime.KeepAlive(buf)
		if errno == unix.EINTR {
			continue
		}
		if errno == unix.ENOENT {
			// 发起通知的线程在裁决前退出，通知已被取消；继续等下一个。
			continue
		}
		if errno != 0 {
			// EBADF/EINVAL/ENOSYS：listener 已失效，退出并关闭；其它错误稍等再试，避免空转。
			if errno == unix.EBADF || errno == unix.EINVAL || errno == unix.ENOSYS {
				return
			}
			time.Sleep(10 * time.Millisecond)
			continue
		}
		n, ok := decodeSeccompNotification(buf)
		if !ok {
			continue
		}
		op, ok := guardOpFor(n.arch, n.nr)
		allow := false
		if ok {
			allow = g.allow(op, n.args)
		}
		if !allow {
			g.denyOnce.Do(func() {
				i18n.Fprintf(os.Stderr, "abox holder(%s): cgroup 进程隔离拦截跨组操作 pid=%d syscall=%s\n", "abox holder(%s): cgroup process isolation blocked cross-group operation pid=%d syscall=%s\n",
					g.name, n.pid, guardOpName(op))
			})
		}
		var resp []byte
		if allow {
			resp = encodeSeccompResponse(n.id, 0, 0, unix.SECCOMP_USER_NOTIF_FLAG_CONTINUE)
		} else {
			resp = encodeSeccompResponse(n.id, 0, -int32(unix.EPERM), 0)
		}
		for {
			_, _, serrno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd),
				uintptr(unix.SECCOMP_IOCTL_NOTIF_SEND), uintptr(unsafe.Pointer(&resp[0])))
			runtime.KeepAlive(resp)
			if serrno == unix.EINTR {
				continue
			}
			// ENOENT 是发起通知的线程已经退出，正常现象。
			break
		}
	}
}

func argPID(v uint64) int { return int(int32(uint32(v))) }

func (g *guardServer) ownPID(pid int) bool {
	return pid > 0 && g.identity.containsPID(pid)
}

func (g *guardServer) selfOrOwn(pid int) bool {
	if pid == 0 {
		return true
	}
	return g.ownPID(pid)
}

func (g *guardServer) ownPGID(pgid int) bool {
	if pgid <= 0 {
		return false
	}
	// 进程组组长就是 pgid 对应的进程；终端作业控制下它属于容器 cgroup。
	// 组长已退出的边缘情况直接拒绝，宁可杀不了也不误伤宿主进程组。
	return g.ownPID(pgid)
}

// allow 是纯判断：true 表示放行原 syscall，false 表示返回 EPERM。
func (g *guardServer) allow(op guardOp, a [6]uint64) bool {
	switch op {
	case opKill:
		pid := argPID(a[0])
		switch {
		case pid == -1:
			// kill(-1, sig)：会遍历调用者可发的所有进程，必然包含宿主进程。
			return false
		case pid < -1:
			return g.ownPGID(-pid)
		case pid == 0:
			// kill(0, sig)：本进程组；所有会话在 __entry 里 setsid，独立于宿主。
			return true
		default:
			return g.ownPID(pid)
		}
	case opTgkill:
		tgid, tid := argPID(a[0]), argPID(a[1])
		return g.ownPID(tgid) && g.ownPID(tid)
	case opTkill:
		return g.ownPID(argPID(a[0]))
	case opRtSigqueueinfo:
		return g.selfOrOwn(argPID(a[0]))
	case opRtTgsigqueueinfo:
		return g.ownPID(argPID(a[0])) && g.ownPID(argPID(a[1]))
	case opPidfdOpen:
		return g.ownPID(argPID(a[0]))
	case opPtrace:
		if a[0] == unix.PTRACE_TRACEME {
			return true // 只声明自己被父进程跟踪，父进程在容器里
		}
		return g.ownPID(argPID(a[1]))
	case opProcessVMReadv, opProcessVMWritev:
		return g.selfOrOwn(argPID(a[0]))
	case opKcmp:
		return g.selfOrOwn(argPID(a[0])) && g.selfOrOwn(argPID(a[1]))
	case opSchedSetparam, opSchedSetscheduler,
		opSchedSetaffinity, opSchedSetattr,
		opMigratePages, opMovePages,
		opPrlimit64:
		return g.selfOrOwn(argPID(a[0]))
	case opSetpriority:
		if int(uint32(a[0])) != unix.PRIO_PROCESS {
			// PRIO_PGRP/PRIO_USER 会批量改到宿主进程，直接拒绝。
			return false
		}
		return g.selfOrOwn(argPID(a[1]))
	case opIoprioSet:
		if int(uint32(a[0])) != ioprioWhoProcess {
			return false
		}
		return g.selfOrOwn(argPID(a[1]))
	default:
		return true
	}
}
