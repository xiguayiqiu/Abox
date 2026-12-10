package daemon

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/unix"
)

// seccompDenied 是容器进程不许再碰的系统调用：它们一调就会改到 Android 的内核或整机状态。
// 只拦这几类，不设白名单、不设 no_new_privs，普通发行版操作不受影响。
var seccompDenied = []struct {
	name string
	nr   int
}{
	{"reboot", unix.SYS_REBOOT},
	{"kexec_load", unix.SYS_KEXEC_LOAD},
	{"kexec_file_load", unix.SYS_KEXEC_FILE_LOAD},
	{"init_module", unix.SYS_INIT_MODULE},
	{"finit_module", unix.SYS_FINIT_MODULE},
	{"delete_module", unix.SYS_DELETE_MODULE},
	{"swapon", unix.SYS_SWAPON},
	{"swapoff", unix.SYS_SWAPOFF},
}

// seccompProgram 生成 BPF：load syscall nr，逐个 JEQ 命中就返回 EPERM，其余放行。
func seccompProgram() []unix.SockFilter {
	filters := make([]unix.SockFilter, 0, 2+2*len(seccompDenied)+1)
	filters = append(filters, unix.SockFilter{Code: unix.BPF_LD | unix.BPF_W | unix.BPF_ABS, K: 0})
	for _, d := range seccompDenied {
		filters = append(filters,
			unix.SockFilter{Code: unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K, Jt: 0, Jf: 1, K: uint32(d.nr)},
			unix.SockFilter{Code: unix.BPF_RET | unix.BPF_K, K: uint32(unix.SECCOMP_RET_ERRNO | unix.EPERM)},
		)
	}
	filters = append(filters, unix.SockFilter{Code: unix.BPF_RET | unix.BPF_K, K: uint32(unix.SECCOMP_RET_ALLOW)})
	return filters
}

func seccompDeniedNames() []string {
	names := make([]string, 0, len(seccompDenied))
	for _, d := range seccompDenied {
		names = append(names, d.name)
	}
	return names
}

// installSeccompBlacklist 在 holder 里装一次过滤器：holder 及其所有会话进程都会继承，
// 容器内 root 也无法把过滤器拆掉。需要 CAP_SYS_ADMIN；装不上按硬失败处理。
func installSeccompBlacklist() error {
	filters := seccompProgram()
	prog := unix.SockFprog{Len: uint16(len(filters)), Filter: &filters[0]}
	if err := unix.Prctl(unix.PR_SET_SECCOMP, unix.SECCOMP_MODE_FILTER,
		uintptr(unsafe.Pointer(&prog)), 0, 0); err != nil {
		return fmt.Errorf("安装 seccomp 过滤器失败: %w（需要 CAP_SYS_ADMIN）", err)
	}
	return nil
}
