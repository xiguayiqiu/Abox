package cli

import (
	"strings"
	"testing"

	"abox/internal/inst"
)

// 隔离状态的三种说法：起来了、没起来（带原因）、没起来（没原因）。
//
// 「没起来」必须带原因：用户看到「未启用」无从判断是内核不支持、
// 启动路径受限还是建组失败。
func TestIsolationLine(t *testing.T) {
	on := isolationLine(&inst.Isolation{Guard: true, Cgroup: "/sys/fs/cgroup/apps/abox-x"})
	if !strings.Contains(on, "已启用") || !strings.Contains(on, "/sys/fs/cgroup/apps/abox-x") {
		t.Errorf("已启用时该写清 cgroup 落点: %s", on)
	}
	off := isolationLine(&inst.Isolation{Reason: "写不进任何实例 cgroup"})
	if !strings.Contains(off, "未启用") || !strings.Contains(off, "写不进任何实例 cgroup") {
		t.Errorf("没起来时该带原因: %s", off)
	}
	bare := isolationLine(&inst.Isolation{})
	if bare != "未启用" {
		t.Errorf("没记录原因时不该编一个: %s", bare)
	}
}
