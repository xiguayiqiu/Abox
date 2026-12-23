package vm

import (
	"strings"
	"testing"
)

func probeWith(vmProp, protProp, hv string, kvm, avf bool) PKVMAVFStatus {
	props := map[string]string{
		propHypervisorVM:             vmProp,
		propHypervisorProtectedVM:    protProp,
		propHypervisorVirtualization: hv,
	}
	return probePKVMAVF(avfProbeEnv{
		getProp:      func(k string) string { return props[k] },
		kvmAvailable: func() bool { return kvm },
		avfPresent:   func() bool { return avf },
	})
}

func TestProbePKVMAVFSupported(t *testing.T) {
	st := probeWith("1", "1", "pkvm", true, true)
	if !st.Supported || !st.PKVM || !st.AVF {
		t.Fatalf("所有条件成立时应判定支持: %+v", st)
	}
	if !st.VMSupported || !st.ProtectedVMSupported || !st.KVMDevice {
		t.Errorf("细项应全部为真: %+v", st)
	}
	if st.Hypervisor != "pkvm" {
		t.Errorf("应保留 ro.hardware.virtualization 的值: %q", st.Hypervisor)
	}
	if !strings.Contains(st.Detail, "均可用") {
		t.Errorf("支持时的说明不清楚: %q", st.Detail)
	}
}

func TestProbePKVMAVFFallback(t *testing.T) {
	cases := []struct {
		name         string
		vm, prot, hv string
		kvm, avf     bool
		wantPKVM     bool
		wantDetail   []string
	}{
		{
			// 目标设备实测形态：AVF APEX 在，内核与 bootloader 不支持。
			name: "只有 AVF APEX", avf: true,
			wantDetail: []string{propHypervisorVM, propHypervisorProtectedVM, "/dev/kvm"},
		},
		{
			name: "有属性但没有 KVM 设备", vm: "1", prot: "1", avf: true,
			wantDetail: []string{"/dev/kvm"},
		},
		{
			name: "有 KVM 但只有普通 VM 没有 pKVM", vm: "1", kvm: true, avf: true,
			wantDetail: []string{propHypervisorProtectedVM},
		},
		{
			name: "pKVM 可用但缺 AVF", vm: "true", prot: "yes", kvm: true,
			wantPKVM: true, wantDetail: []string{"com.android.virt"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st := probeWith(c.vm, c.prot, c.hv, c.kvm, c.avf)
			if st.Supported || st.PKVM != c.wantPKVM {
				t.Fatalf("条件不全时不该判支持: %+v", st)
			}
			if !st.AVF && c.avf {
				t.Errorf("AVF 应保持为真: %+v", st)
			}
			if !st.KVMDevice && c.kvm {
				t.Errorf("/dev/kvm 应保持为真: %+v", st)
			}
			for _, want := range c.wantDetail {
				if !strings.Contains(st.Detail, want) {
					t.Errorf("缺少原因没写清 %q: %s", want, st.Detail)
				}
			}
		})
	}
}

func TestPropBool(t *testing.T) {
	for _, v := range []string{"1", "true", "TRUE", " yes ", "on"} {
		if !propBool(v) {
			t.Errorf("应识别为真: %q", v)
		}
	}
	for _, v := range []string{"", "0", "false", "no", "off", "2"} {
		if propBool(v) {
			t.Errorf("不该识别为真: %q", v)
		}
	}
}
