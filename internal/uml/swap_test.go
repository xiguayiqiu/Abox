package uml

import (
	"testing"

	"abox/internal/inst"
)

func TestSwapEnabled(t *testing.T) {
	t.Setenv(SwapEnv, "")
	// 老实例未设 uml_swap：默认开启
	if !SwapEnabled(&inst.Meta{}) || !SwapEnabled(nil) {
		t.Fatal("default should share Android swap")
	}
	if got := SwapArgFor(&inst.Meta{}); got != "on" {
		t.Fatalf("default SwapArgFor = %q, want on", got)
	}

	on, off := true, false
	if got := SwapArgFor(&inst.Meta{UmlSwap: &off}); got != "off" {
		t.Fatalf("SwapArgFor(off) = %q, want off", got)
	}
	if got := SwapArgFor(&inst.Meta{UmlSwap: &on}); got != "on" {
		t.Fatalf("SwapArgFor(on) = %q, want on", got)
	}

	// 环境变量兜底，实例字段优先
	for _, v := range []string{"0", "false", "OFF", "no"} {
		t.Setenv(SwapEnv, v)
		if SwapEnabled(&inst.Meta{}) {
			t.Fatalf("ABOX_UML_SWAP=%q should disable", v)
		}
	}
	t.Setenv(SwapEnv, "false")
	if !SwapEnabled(&inst.Meta{UmlSwap: &on}) {
		t.Fatal("meta uml_swap=true should override ABOX_UML_SWAP=false")
	}
}
