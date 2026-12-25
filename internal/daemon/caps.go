package daemon

import (
	"abox/internal/i18n"
	"unsafe"

	"golang.org/x/sys/unix"
)

// 容器会话用不到、却能直接动 Android 内核/整机的能力。
//
// 丢弃要同时做三层，缺一层就等于没丢：
//
//   - bounding set（PR_CAPBSET_DROP）：挡住「以后再拿回来」。setuid-root、
//     带 file caps 的可执行文件都拿不到 bounding set 之外的能力。
//   - permitted / effective / inheritable（capset）：把当前手里已经握着的收走。
//     只丢 bounding set 是不够的：内核在 exec 时对 root 会保留原有的 permitted，
//     真机实测（OnePlus 9 Pro / ColorOS）容器进程的 CapBnd 里已经没有
//     CAP_SYS_BOOT，CapEff 里却仍然是 1，reboot(2) 能一路走到内核。
//   - bounding set 之外的 exec 之后也拿不回来：capset 把 permitted 挖掉之后，
//     capset 只能加 permitted 里已有的位，exec 也拿不回 bounding set 里没有的位。
//
// 这层不依赖 seccomp：App 经 su 启动时入口会跳过 seccomp 黑名单（见 installSeccompBlacklist），
// reboot/kexec（CAP_SYS_BOOT）与 init_module/finit_module/delete_module（CAP_SYS_MODULE）
// 仍然会被这里挡住。swapon/swapoff 需要 CAP_SYS_ADMIN，和容器内 mount 共用，动不得。
var droppedCapabilities = []struct {
	name string
	cap  uintptr
}{
	{"CAP_SYS_BOOT", unix.CAP_SYS_BOOT},
	{"CAP_SYS_MODULE", unix.CAP_SYS_MODULE},
}

// dropDangerousCapabilities 把危险能力从三层同时摘掉。
//
// 顺序有讲究：先丢 bounding set（这一步要 CAP_SETPCAP），再 capset 收紧当前能力集。
func dropDangerousCapabilities() error {
	for _, c := range droppedCapabilities {
		if err := unix.Prctl(unix.PR_CAPBSET_DROP, c.cap, 0, 0, 0); err != nil {
			return i18n.Errorf("从 bounding set 丢弃 %s 失败: %w（需要 CAP_SETPCAP）", "Failed to drop %s from bounding set: %w (requires CAP_SETPCAP)", c.name, err)
		}
	}
	if err := clearHeldCapabilities(droppedCapabilities); err != nil {
		return err
	}
	return nil
}

// clearHeldCapabilities 从当前进程的 permitted/effective/inheritable 里去掉这些能力。
//
// 用 capset 而不是只动 bounding set：bounding set 只决定「能不能再获得」，
// 已经握在手里的能力照样能用，reboot(2) 就是这么绕过去的。
func clearHeldCapabilities(caps []capability) error {
	data, err := readCapabilities()
	if err != nil {
		return i18n.Errorf("读取当前能力集失败: %w", "Failed to read current capabilities: %w", err)
	}
	for _, c := range caps {
		bit := uint32(1) << (c.cap % 32)
		idx := int(c.cap / 32)
		if idx >= len(data.Effective) {
			continue
		}
		data.Effective[idx] &^= bit
		data.Permitted[idx] &^= bit
		data.Inheritable[idx] &^= bit
	}
	if err := writeCapabilities(&data); err != nil {
		return i18n.Errorf("收紧当前能力集失败: %w（需要 CAP_SETPCAP）", "Failed to tighten current capabilities: %w (requires CAP_SETPCAP)", err)
	}
	return nil
}

// capability 是「要丢掉的能力」这一项。
type capability = struct {
	name string
	cap  uintptr
}

// capVersion3 是 capability 数据结构版本；64 位内核上每个能力集占两个 u32。
const capVersion3 = 0x20080522

// capUserHeader / capUserData 是 capget/capset 的用户态结构。
//
// x/sys/unix 的 CapUserData 是 32 位能力那套布局（每个集只有一个 u32），
// 在 64 位内核上表达不了 CAP_SYS_BOOT 这种高位，也没法正确写回，
// 所以这里自己按内核的 V3 布局来。
type capUserHeader struct {
	Version uint32
	PID     int32
}

type capUserData struct {
	Effective   [2]uint32
	Permitted   [2]uint32
	Inheritable [2]uint32
}

func readCapabilities() (capUserData, error) {
	hdr := capUserHeader{Version: capVersion3}
	var data capUserData
	if _, _, errno := unix.Syscall(unix.SYS_CAPGET,
		uintptr(unsafe.Pointer(&hdr)), uintptr(unsafe.Pointer(&data)), 0); errno != 0 {
		return data, errno
	}
	return data, nil
}

func writeCapabilities(data *capUserData) error {
	hdr := capUserHeader{Version: capVersion3}
	if _, _, errno := unix.Syscall(unix.SYS_CAPSET,
		uintptr(unsafe.Pointer(&hdr)), uintptr(unsafe.Pointer(data)), 0); errno != 0 {
		return errno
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
