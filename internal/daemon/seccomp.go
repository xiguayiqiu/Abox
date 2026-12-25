package daemon

import (
	"abox/internal/i18n"
	"os"
	"strconv"
	"strings"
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

// seccompStatus 从 /proc/self/status 读当前线程的 seccomp 模式与过滤器链长度。
func seccompStatus() (mode, filters int, err error) {
	data, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return 0, 0, err
	}
	mode, filters = parseSeccompStatus(string(data))
	return mode, filters, nil
}

func parseSeccompStatus(status string) (mode, filters int) {
	for _, line := range strings.Split(status, "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		switch fields[0] {
		case "Seccomp:":
			mode, _ = strconv.Atoi(fields[1])
		case "Seccomp_filters:":
			filters, _ = strconv.Atoi(fields[1])
		}
	}
	return mode, filters
}

// installSeccompBlacklist 在会话入口装过滤器，exec 之后随线程保留，容器内 root 也拆不掉。
// 需要 CAP_SYS_ADMIN；装不上按硬失败处理。
//
// 已经继承过滤器链时不能装：App 用 `su -c` 拉起 abox 时，Android 应用级的 seccomp 链会
// 一路带进容器，而 su 之后它处于「链还在、mode=0」的休眠状态（glibc 程序本来不受影响）。
// 这时再 prctl(PR_SET_SECCOMP) 会把 mode 切回 FILTER，连带把那条继承链一起激活，
// 容器里 glibc 的程序（bash/dash/coreutils）一启动就踩到应用白名单外的 syscall 被 SIGSYS 杀掉。
// 所以只在自己是「干净起点」时安装：adb/root 终端、开机服务这类没有继承链的启动路径。
func hasInheritedSeccomp() bool {
	_, filters, err := seccompStatus()
	return err == nil && filters > 0
}

func installSeccompBlacklist() error {
	if _, filters, err := seccompStatus(); err == nil && filters > 0 {
		// 已继承过滤器链：不再装黑名单。原因是 App 用 `su -c` 拉起 abox 时，Android 应用级
		// seccomp 链会一路带进容器，su 之后它处于「链还在、mode=0」的休眠状态（glibc 程序
		// 本来不受影响）；再 prctl(PR_SET_SECCOMP) 会把 mode 切回 FILTER、连带激活继承链，
		// 容器里 glibc 的程序会被 SIGSYS 杀掉。reboot/kexec/模块加载由 capability bounding
		// set 兜底。
		return nil
	}
	filters := seccompProgram()
	prog := unix.SockFprog{Len: uint16(len(filters)), Filter: &filters[0]}
	if err := unix.Prctl(unix.PR_SET_SECCOMP, unix.SECCOMP_MODE_FILTER,
		uintptr(unsafe.Pointer(&prog)), 0, 0); err != nil {
		return i18n.Errorf("安装 seccomp 过滤器失败: %w（需要 CAP_SYS_ADMIN）", "failed to install seccomp filter: %w (requires CAP_SYS_ADMIN)", err)
	}
	return nil
}
