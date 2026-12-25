package uml

import (
	"abox/internal/inst"
	"strconv"
	"testing"
)

func TestMaxCpus(t *testing.T) {
	max := MaxCpus()
	if max < 1 || max > CpuMax {
		t.Fatalf("MaxCpus() = %d, want 1..%d", max, CpuMax)
	}
	if want := HostCpus() - 1; want < 1 {
		if max != 1 {
			t.Fatalf("MaxCpus() = %d, want 1 on single-CPU host", max)
		}
	} else if want > CpuMax {
		if max != CpuMax {
			t.Fatalf("MaxCpus() = %d, want %d", max, CpuMax)
		}
	} else if max != want {
		t.Fatalf("MaxCpus() = %d, want %d", max, want)
	}
}

func TestValidateCpus(t *testing.T) {
	max := MaxCpus()
	if err := ValidateCpus(0); err == nil {
		t.Fatal("ValidateCpus(0) succeeded, want error")
	}
	if err := ValidateCpus(-1); err == nil {
		t.Fatal("ValidateCpus(-1) succeeded, want error")
	}
	if err := ValidateCpus(max + 1); err == nil {
		t.Fatalf("ValidateCpus(%d) succeeded, want error", max+1)
	}
	if err := ValidateCpus(1); err != nil {
		t.Fatalf("ValidateCpus(1) failed: %v", err)
	}
	if err := ValidateCpus(max); err != nil {
		t.Fatalf("ValidateCpus(%d) failed: %v", max, err)
	}
}

func TestClampCpus(t *testing.T) {
	max := MaxCpus()
	if got := ClampCpus(0); got != max {
		t.Fatalf("ClampCpus(0) = %d, want %d", got, max)
	}
	if got := ClampCpus(max + 10); got != max {
		t.Fatalf("ClampCpus(%d) = %d, want %d", max+10, got, max)
	}
	if got := ClampCpus(1); got != 1 {
		t.Fatalf("ClampCpus(1) = %d, want 1", got)
	}
}

func TestCpusArgFor(t *testing.T) {
	wantDefault := strconv.Itoa(MaxCpus())
	if got := CpusArgFor(nil); got != wantDefault {
		t.Fatalf("CpusArgFor(nil) = %q, want %q", got, wantDefault)
	}
	if got := CpusArgFor(&inst.Meta{}); got != wantDefault {
		t.Fatalf("CpusArgFor(empty) = %q, want %q", got, wantDefault)
	}
	if got := CpusArgFor(&inst.Meta{Cpus: 3}); got != "3" {
		t.Fatalf("CpusArgFor(3) = %q, want \"3\"", got)
	}
}
