package uml

import (
	"os"
	"path/filepath"
	"testing"
)

func TestKernelMatchesAndVersion(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "global.uml")
	target := filepath.Join(dir, "container.uml")
	copyFile := func(dst string) {
		b, err := os.ReadFile(self)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, b, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeVer := func(path, v string) {
		if err := os.WriteFile(path+".version", []byte(v), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	copyFile(src)
	copyFile(target)
	if got := kernelVersionOf(src); got == "" {
		t.Fatal("kernelVersionOf(src) empty, want size fallback")
	}
	if !kernelMatches(target, src) {
		t.Fatal("same-size kernel without version markers should match")
	}

	writeVer(src, "0.3.21")
	if kernelMatches(target, src) {
		t.Fatal("version mismatch should not match")
	}
	writeVer(target, "0.3.21")
	if !kernelMatches(target, src) {
		t.Fatal("same version should match")
	}

	// 大小不同一定要更新容器内核（SMP 与单核内核大小不同）
	if err := os.Truncate(target, 1024); err != nil {
		t.Fatal(err)
	}
	if kernelMatches(target, src) {
		t.Fatal("different size should not match")
	}
}
