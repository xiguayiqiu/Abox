package daemon

import (
	"testing"

	"golang.org/x/sys/unix"
)

// 能力集读写的自检：跑在测试进程上，确认 capget/capset 的 V3 布局可用。
func TestCapabilityReadWriteRoundTrip(t *testing.T) {
	data, err := readCapabilities()
	if err != nil {
		t.Fatalf("读能力集失败: %v", err)
	}
	// 测试进程一般是普通用户，能力集可能全空；这里只校验结构读得出来、写得回去。
	before := data
	if err := writeCapabilities(&data); err != nil {
		t.Fatalf("写能力集失败: %v", err)
	}
	after, err := readCapabilities()
	if err != nil {
		t.Fatalf("复读能力集失败: %v", err)
	}
	if after.Effective != before.Effective || after.Permitted != before.Permitted {
		t.Fatalf("空改动后能力集不该变化: before=%+v after=%+v", before, after)
	}
}

// 收紧能力集要真的把位清掉，而不是只动 bounding set。
func TestClearHeldCapabilitiesRemovesBits(t *testing.T) {
	before, err := readCapabilities()
	if err != nil {
		t.Skipf("读能力集失败，跳过: %v", err)
	}
	// 找一个当前确实持有的能力位来试；没有就跳过（能力集本来就是空的）。
	idx, bit := -1, uint32(0)
	for i := 0; i < len(before.Effective); i++ {
		if before.Effective[i] != 0 {
			idx, bit = i, before.Effective[i]&(-before.Effective[i])
			break
		}
	}
	if idx < 0 {
		t.Skip("当前能力集为空，跳过")
	}
	// 备份并还原，别把测试进程的能力集改坏。
	saved := before
	defer func() {
		_ = writeCapabilities(&saved)
	}()

	target := struct {
		name string
		cap  uintptr
	}{"TEST_CAP", uintptr(idx*32) + uintptr(bitsIndex(bit))}
	if err := clearHeldCapabilities([]capability{target}); err != nil {
		t.Fatalf("清能力失败: %v", err)
	}
	after, err := readCapabilities()
	if err != nil {
		t.Fatalf("复读失败: %v", err)
	}
	if after.Effective[idx]&bit != 0 {
		t.Fatalf("effective 里该位应被清掉: %08x", after.Effective[idx])
	}
	if after.Permitted[idx]&bit != 0 {
		t.Fatalf("permitted 里该位应被清掉: %08x", after.Permitted[idx])
	}
}

func bitsIndex(bit uint32) int {
	for i := 0; i < 32; i++ {
		if bit&(1<<uint(i)) != 0 {
			return i
		}
	}
	return 0
}

// 危险能力清单不能把容器内 mount 需要的 CAP_SYS_ADMIN 摘掉。
func TestDroppedCapabilitiesExcludeSysAdmin(t *testing.T) {
	for _, c := range droppedCapabilities {
		if c.cap == unix.CAP_SYS_ADMIN {
			t.Fatal("不能丢 CAP_SYS_ADMIN：容器内 mount 需要它")
		}
	}
	names := map[string]bool{}
	for _, c := range droppedCapabilities {
		names[c.name] = true
	}
	for _, want := range []string{"CAP_SYS_BOOT", "CAP_SYS_MODULE"} {
		if !names[want] {
			t.Fatalf("危险能力清单应包含 %s", want)
		}
	}
}
