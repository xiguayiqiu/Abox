package cli

import (
	"abox/internal/i18n"
	"debug/elf"
	"os"
	"path/filepath"
	"strings"

	"abox/internal/img"
	"abox/internal/uml"
)

// UMLStatus 是 UML 内核与模式可用性的探测结果（check 与 doctor 共用同一份结构）。
type UMLStatus struct {
	// Available 表示找到了可执行、架构匹配的 UML 内核。
	Available bool `json:"available"`
	// Broken 表示内核文件存在但不是合法 ELF 或架构不匹配——这比「没装」更需要处理。
	Broken bool `json:"broken,omitempty"`
	// InRootfs 表示内核来自 -r 指定 rootfs 的 /boot/linux.uml（否则来自全局安装或环境变量）。
	InRootfs bool `json:"in_rootfs,omitempty"`
	// Kernel 是内核在宿主上的绝对路径。
	Kernel string `json:"kernel,omitempty"`
	// Arch 是内核 ELF 架构的简短标签（如 arm64 / x86_64）。
	Arch string `json:"arch,omitempty"`
	// Size 是内核文件字节数。
	Size int64 `json:"size,omitempty"`
	// Reason 是不可用时的原因。
	Reason string `json:"reason,omitempty"`
	// Fix 是不可用时的下一步。
	Fix string `json:"fix,omitempty"`
}

// probeUML 按 UML 启动时的同一套查找顺序探测内核，并核对 ELF 架构与可执行位。
//
// 传入 rootfs 时会优先看该容器的 /boot/linux.uml；因此 doctor -r 能区分
// 「容器自带内核」与「只有全局内核、启动时要补进容器」两种情况。
func probeUML(rootfs string) UMLStatus {
	kernel, err := uml.KernelPathForRootfs(rootfs)
	if err != nil {
		st := UMLStatus{
			Reason: err.Error(),
			Fix: i18n.T("从云仓库下载 UML 内核到 ", "Download the UML kernel from the cloud repository into ") + uml.KernelAndroid +
				i18n.T("（App 的 UML 开关会引导下载，或手动放一份 linux.uml 进去）；", " (the App's UML switch guides the download, or drop a linux.uml in manually); ") +
				i18n.T("或设置 ", "or set ") + uml.KernelEnv + i18n.T(" 指向 linux.uml", " to point to linux.uml"),
		}
		if strings.Contains(err.Error(), i18n.T("架构", "architecture")) || strings.Contains(err.Error(), i18n.T("不是 ELF", "not an ELF file")) {
			st.Broken = true
			st.Fix = i18n.T("这份 linux.uml 文件不可用：重新下载一份与当前设备架构匹配的内核，", "This linux.uml file is unusable: download a fresh kernel matching the current device architecture, ") +
				i18n.T("或设置 ", "or set ") + uml.KernelEnv + i18n.T(" 指向与当前设备架构匹配的内核", " to a kernel matching the current device architecture")
		}
		return st
	}
	st := UMLStatus{Available: true, Kernel: kernel}
	if fi, err := os.Stat(kernel); err == nil {
		st.Size = fi.Size()
	}
	if f, err := elf.Open(kernel); err == nil {
		st.Arch = archLabel(f.Machine)
		_ = f.Close()
	}
	if rootfs != "" {
		want := filepath.Join(rootfs, filepath.FromSlash(strings.TrimPrefix(uml.KernelGuestPath, "/")))
		st.InRootfs = filepath.Clean(kernel) == filepath.Clean(want)
	}
	return st
}

func archLabel(m elf.Machine) string {
	switch m {
	case elf.EM_AARCH64:
		return "arm64"
	case elf.EM_X86_64:
		return "x86_64"
	case elf.EM_ARM:
		return "arm"
	default:
		return m.String()
	}
}

// umlInfo 把 UML 内核探测结果写成一句人话。
func umlInfo(st UMLStatus) string {
	if !st.Available {
		return i18n.T("UML 内核不可用：", "UML kernel unavailable: ") + st.Reason
	}
	parts := []string{st.Kernel}
	if st.Arch != "" {
		parts = append(parts, st.Arch)
	}
	if st.Size > 0 {
		parts = append(parts, img.FormatSize(st.Size))
	}
	parts = append(parts, i18n.T("可执行", "executable"))
	info := strings.Join(parts, i18n.T("，", ", "))
	if st.InRootfs {
		info += i18n.T("（容器自带 /boot/linux.uml）", " (container's own /boot/linux.uml)")
	} else {
		info += i18n.T("（全局内核，启动 UML 时自动装进容器 /boot）", " (global kernel, installed into container /boot when starting UML)")
	}
	return info
}

// umlCheckItem 把 UML 状态折算成 check 的一条检查项；它只影响 UML 模式，不阻塞类 chroot。
func umlCheckItem(st UMLStatus, bottomOK bool) checkItem {
	ok := st.Available && bottomOK
	info := umlInfo(st)
	fix := st.Fix
	if st.Available && !bottomOK {
		info += i18n.T("；但 root 与状态目录是底线，先满足才能用 UML 启动", "; but root and the state directory are the baseline, satisfy them before starting UML")
		fix = i18n.T("先拿到 root 并保证状态目录可写", "get root and make the state directory writable first")
	}
	return checkItem{Name: i18n.T("UML 模式", "UML mode"), OK: ok, Info: info, Fix: fix, Scope: "uml"}
}

// umlSuggestCommand 拼一条当前可用的 UML 启动命令。
func umlSuggestCommand(v *checkVerdict, sc sourceCheck) string {
	src := i18n.T("<rootfs 目录>", "<rootfs directory>")
	if sc.given && sc.ok {
		src = sc.info
		if i := strings.IndexByte(sc.info, ' '); i > 0 {
			src = sc.info[:i]
		}
	}
	return i18n.Sprintf("abox start -r %s -n <别名> --uml --net -fd 2222:22", "abox start -r %s -n <alias> --uml --net -fd 2222:22", src)
}
