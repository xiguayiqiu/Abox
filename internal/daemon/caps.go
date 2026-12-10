package daemon

import (
	"fmt"

	"golang.org/x/sys/unix"
)

// 容器会话用不到、却能直接动 Android 内核/整机的能力。从 bounding set 里剥掉之后，
// 该线程 exec 出来的会话进程及其后代（包括 setuid-root）都拿不到这两项能力，
// 而且 bounding set 只能缩小，容器里 root 也加不回来。
//
// 这层不依赖 seccomp：App 经 su 启动时入口会跳过 seccomp 黑名单（见 installSeccompBlacklist），
// 但 reboot/kexec（CAP_SYS_BOOT）与 init_module/finit_module/delete_module（CAP_SYS_MODULE）
// 仍然会被这里挡住。swapon/swapoff 需要 CAP_SYS_ADMIN，和容器内 mount 共用，动不得。
var droppedCapabilities = []struct {
	name string
	cap  uintptr
}{
	{"CAP_SYS_BOOT", unix.CAP_SYS_BOOT},
	{"CAP_SYS_MODULE", unix.CAP_SYS_MODULE},
}

func dropDangerousCapabilities() error {
	for _, c := range droppedCapabilities {
		if err := unix.Prctl(unix.PR_CAPBSET_DROP, c.cap, 0, 0, 0); err != nil {
			return fmt.Errorf("从 bounding set 丢弃 %s 失败: %w（需要 CAP_SETPCAP）", c.name, err)
		}
	}
	return nil
}

func droppedCapabilityNames() []string {
	names := make([]string, 0, len(droppedCapabilities))
	for _, c := range droppedCapabilities {
		names = append(names, c.name)
	}
	return names
}
