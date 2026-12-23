package vm

import (
	"os"
	"os/exec"
	"strings"
)

// Android 侧 pKVM + AVF 的探测依据。
//
// 这几项各自独立：bootloader 声明能不能跑 VM、内核有没有可用 /dev/kvm、
// 系统里有没有 AVF 框架组件。只有全部成立才认为受保护虚拟机可用。
const (
	avfApexDir                   = "/apex/com.android.virt"
	kvmDevicePath                = "/dev/kvm"
	propHypervisorVM             = "ro.boot.hypervisor.vm.supported"
	propHypervisorProtectedVM    = "ro.boot.hypervisor.protected_vm.supported"
	propHypervisorVirtualization = "ro.hardware.virtualization"
)

// PKVMAVFStatus 是设备对 Android pKVM + AVF 虚拟化能力的探测结果。
//
// 这是 Android 侧受保护虚拟机（AVF）的能力，与 abox 容器和 QEMU 软件加速无关：
// 不支持不会阻止容器启动，也不代表 QEMU TCG 不能跑。
type PKVMAVFStatus struct {
	// Supported 表示 pKVM 受保护虚拟机与 AVF 框架都可用。
	Supported bool `json:"supported"`
	// PKVM 表示 bootloader 声明支持 VM 与受保护 VM，且 /dev/kvm 可打开。
	PKVM bool `json:"pkvm"`
	// AVF 表示系统装有 com.android.virt（AVF APEX）。
	AVF bool `json:"avf"`
	// VMSupported 来自 ro.boot.hypervisor.vm.supported。
	VMSupported bool `json:"vm_supported"`
	// ProtectedVMSupported 来自 ro.boot.hypervisor.protected_vm.supported。
	ProtectedVMSupported bool `json:"protected_vm_supported"`
	// KVMDevice 表示 /dev/kvm 存在且当前进程能打开它。
	KVMDevice bool `json:"kvm_device"`
	// Hypervisor 是 ro.hardware.virtualization（如 pkvm），未设置时为空。
	Hypervisor string `json:"hypervisor,omitempty"`
	// Detail 用中文说明缺少什么，适合直接展示给用户。
	Detail string `json:"detail,omitempty"`
}

// avfProbeEnv 把外部依赖抽出来，单测可以直接构造各种设备组合。
type avfProbeEnv struct {
	getProp      func(string) string
	kvmAvailable func() bool
	avfPresent   func() bool
}

// ProbePKVMAVF 探测当前设备是否支持 Android pKVM + AVF。
func ProbePKVMAVF() PKVMAVFStatus {
	return probePKVMAVF(avfProbeEnv{
		getProp:      androidProp,
		kvmAvailable: KVM,
		avfPresent: func() bool {
			st, err := os.Stat(avfApexDir)
			return err == nil && st.IsDir()
		},
	})
}

func probePKVMAVF(env avfProbeEnv) PKVMAVFStatus {
	st := PKVMAVFStatus{
		VMSupported:          propBool(env.getProp(propHypervisorVM)),
		ProtectedVMSupported: propBool(env.getProp(propHypervisorProtectedVM)),
		KVMDevice:            env.kvmAvailable(),
		AVF:                  env.avfPresent(),
		Hypervisor:           strings.TrimSpace(env.getProp(propHypervisorVirtualization)),
	}
	st.PKVM = st.VMSupported && st.ProtectedVMSupported && st.KVMDevice
	st.Supported = st.PKVM && st.AVF

	if st.Supported {
		st.Detail = "pKVM 受保护虚拟机与 AVF 均可用（/dev/kvm 可打开，com.android.virt 已安装）"
		return st
	}
	var missing []string
	if !st.VMSupported {
		missing = append(missing, propHypervisorVM+" 未声明为 1")
	}
	if !st.ProtectedVMSupported {
		missing = append(missing, propHypervisorProtectedVM+" 未声明为 1")
	}
	if !st.KVMDevice {
		missing = append(missing, "/dev/kvm 不存在或无法打开")
	}
	if !st.AVF {
		missing = append(missing, "com.android.virt（AVF）未安装")
	}
	st.Detail = "缺少：" + strings.Join(missing, "；")
	return st
}

// propBool 按 Android getprop 的常见写法解析布尔属性。
func propBool(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// androidProp 读取 Android system property；非 Android 环境没有 getprop 时返回空。
func androidProp(key string) string {
	out, err := exec.Command("getprop", key).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
