package unbuf

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestBytesAvailable(t *testing.T) {
	switch runtime.GOARCH {
	case "arm64", "amd64", "arm":
		if len(Bytes()) == 0 {
			t.Fatalf("expected embedded shim for %s", runtime.GOARCH)
		}
	}
}

func TestInstallAndEnvValue(t *testing.T) {
	if Bytes() == nil {
		t.Skip("no shim for arch " + runtime.GOARCH)
	}
	dir := t.TempDir()
	p, err := Install(dir)
	if err != nil {
		t.Fatal(err)
	}
	if p != filepath.Join(dir, Name) {
		t.Fatalf("unexpected path %q", p)
	}
	got, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(Bytes()) {
		t.Fatalf("installed bytes mismatch")
	}
	if EnvValue("") != Path {
		t.Fatalf("empty base: got %q, want %q", EnvValue(""), Path)
	}
	if EnvValue("/lib/a.so") != "/lib/a.so "+Path {
		t.Fatalf("preserve base: got %q", EnvValue("/lib/a.so"))
	}
	if EnvValue(Path) != Path {
		t.Fatalf("dedup: got %q", EnvValue(Path))
	}
	env := PreloadEnvFor([]string{"PATH=/bin", "LD_PRELOAD=/lib/a.so"})
	if len(env) != 1 || !strings.HasPrefix(env[0], "LD_PRELOAD=/lib/a.so ") {
		t.Fatalf("unexpected preload env %v", env)
	}
}
