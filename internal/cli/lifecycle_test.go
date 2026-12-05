package cli

import (
	"testing"

	"abox/internal/inst"
)

// abox ps 的默认口径：干净停止的条目不出现，崩溃残留（stale）必须出现。
func TestVisibleInstances(t *testing.T) {
	list := []*inst.Meta{
		{Name: "stop", State: inst.StateStopped},
		{Name: "ghost", State: inst.StateRunning}, // pid 失效 → stale
		{Name: "start", State: inst.StateStarting},
	}
	vis, hidden := visibleInstances(list, false)
	if hidden != 1 || len(vis) != 2 {
		t.Fatalf("只该隐藏那一个 stopped 条目，得到可见 %d 隐藏 %d", len(vis), hidden)
	}
	for _, m := range vis {
		if m.Name == "stop" {
			t.Error("停止条目不该出现在默认列表里")
		}
	}
	if all, h := visibleInstances(list, true); len(all) != len(list) || h != 0 {
		t.Error("-a 时不该隐藏任何条目")
	}
}

// 状态写着 stopped 但资源还在，必须显示成「残留」而不是被默认视图藏起来。
func TestDisplayStateShowsResidue(t *testing.T) {
	t.Setenv("ABOX_HOME", t.TempDir())
	m := &inst.Meta{Name: "ghost", State: inst.StateStopped}
	if !cleanStopped(m) {
		t.Error("没有残留的 stopped 该算干净")
	}
	if got := displayState(m); got != "stopped" {
		t.Errorf("干净停止应显示 stopped，得到 %s", got)
	}
	// 锁被别的进程持有时算残留：模拟方式是先占住锁再判断
	busy := &inst.Meta{Name: "held", State: inst.StateStopped}
	if err := busy.Save(); err != nil {
		t.Fatal(err)
	}
	f, err := inst.AcquireLock("held")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if cleanStopped(busy) {
		t.Error("实例锁还被持有时不该算干净停止")
	}
	if got := displayState(busy); got != "残留" {
		t.Errorf("应显示残留，得到 %s", got)
	}
	_, hidden := visibleInstances([]*inst.Meta{m, busy}, false)
	if hidden != 1 {
		t.Errorf("只该隐藏那个干净的: %d", hidden)
	}
}

func TestStateOfDistinguishesStale(t *testing.T) {
	if got := stateOf(&inst.Meta{Name: "x", State: inst.StateRunning}); got != "stale" {
		t.Errorf("pid 失效的 running 应报 stale，得到 %s", got)
	}
	if got := stateOf(&inst.Meta{Name: "x", State: inst.StateStopped}); got != "stopped" {
		t.Errorf("干净停止应报 stopped，得到 %s", got)
	}
}
