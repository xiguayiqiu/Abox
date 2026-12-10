package daemon

import (
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func TestSeccompProgramContainsDeniedAndAllowsRest(t *testing.T) {
	filters := seccompProgram()
	if len(filters) != 1+2*len(seccompDenied)+1 {
		t.Fatalf("过滤器长度不对: %d", len(filters))
	}
	if filters[0].Code != unix.BPF_LD|unix.BPF_W|unix.BPF_ABS {
		t.Fatalf("第一条应加载 syscall nr: %+v", filters[0])
	}
	last := filters[len(filters)-1]
	if last.Code != unix.BPF_RET|unix.BPF_K || last.K != uint32(unix.SECCOMP_RET_ALLOW) {
		t.Fatalf("最后一条应默认放行: %+v", last)
	}
	names := strings.Join(seccompDeniedNames(), ",")
	for _, want := range []string{"reboot", "kexec_load", "init_module", "swapon"} {
		if !strings.Contains(names, want) {
			t.Fatalf("拒绝列表缺 %s: %s", want, names)
		}
	}
	// 每条拒绝规则必须是 JEQ 后紧跟 EPERM，不能把普通 syscall 误杀
	for i := 1; i < len(filters)-1; i += 2 {
		if filters[i].Code != unix.BPF_JMP|unix.BPF_JEQ|unix.BPF_K || filters[i].Jf != 1 {
			t.Fatalf("第 %d 条不是条件跳转: %+v", i, filters[i])
		}
		ret := filters[i+1]
		if ret.Code != unix.BPF_RET|unix.BPF_K || ret.K != uint32(unix.SECCOMP_RET_ERRNO|unix.EPERM) {
			t.Fatalf("第 %d 条返回值不是 EPERM: %+v", i+1, ret)
		}
	}
}

func TestParseSeccompStatus(t *testing.T) {
	status := "Name:\tabox\n" +
		"NoNewPrivs:\t0\n" +
		"Seccomp:\t2\n" +
		"Seccomp_filters:\t1\n"
	if mode, filters := parseSeccompStatus(status); mode != 2 || filters != 1 {
		t.Fatalf("解析应得到 mode=2 filters=1，实际 mode=%d filters=%d", mode, filters)
	}
	// 老内核没有 Seccomp_filters 行：按 0 处理，照常安装。
	if mode, filters := parseSeccompStatus("Seccomp:\t0\n"); mode != 0 || filters != 0 {
		t.Fatalf("缺行时应为 0/0，实际 mode=%d filters=%d", mode, filters)
	}
}

func TestDroppedCapabilitiesKeepSysAdmin(t *testing.T) {
	got := map[uintptr]string{}
	for _, c := range droppedCapabilities {
		got[c.cap] = c.name
	}
	if _, ok := got[unix.CAP_SYS_BOOT]; !ok {
		t.Fatal("应从 bounding set 丢弃 CAP_SYS_BOOT（reboot/kexec）")
	}
	if _, ok := got[unix.CAP_SYS_MODULE]; !ok {
		t.Fatal("应从 bounding set 丢弃 CAP_SYS_MODULE（加载/卸载模块）")
	}
	// CAP_SYS_ADMIN 要留给容器内 mount；swapon 只能靠 seccomp 黑名单，不能在这里动。
	if _, ok := got[unix.CAP_SYS_ADMIN]; ok {
		t.Fatal("不能丢弃 CAP_SYS_ADMIN：容器内 mount 需要它")
	}
}

func TestMemoryAndCPUFormula(t *testing.T) {
	if got := memoryLimitBytes(1000); got != 900 {
		t.Fatalf("内存应留 10%%: %d", got)
	}
	if got := memoryLimitBytes(0); got != 0 {
		t.Fatalf("总内存为 0 时不该给限额: %d", got)
	}
	if got := cpuQuotaUS(8, cgroupCPUPeriodUS); got != 8*cgroupCPUPeriodUS*90/100 {
		t.Fatalf("CPU quota 应留 10%%: %d", got)
	}
	if got := cpuQuotaUS(0, cgroupCPUPeriodUS); got != 0 {
		t.Fatalf("核数为 0 时不该给 quota: %d", got)
	}
}

func TestCgroupNameSanitized(t *testing.T) {
	if got := cgroupName("a/b c"); got != "abox-a_b_c" {
		t.Fatalf("cgroup 名没有收敛到安全字符: %q", got)
	}
}
