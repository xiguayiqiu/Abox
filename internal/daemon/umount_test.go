package daemon

import (
	"os"
	"testing"
	"time"

	"abox/internal/inst"
)

// instances/ 下的挂载点带着别名，别名不在登记表里就是「abox ps 看不见的残留」。
func TestForgetRemovesRegistration(t *testing.T) {
	t.Setenv("ABOX_HOME", t.TempDir())
	m := &inst.Meta{Name: "gone", Image: "/data/gone.ext4", State: inst.StateStopped,
		Home: inst.Home(), CreatedAt: time.Now()}
	if err := m.Save(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(m.Dir()); err != nil {
		t.Fatalf("登记目录该存在: %v", err)
	}
	if ok, why := Forget(m); !ok {
		t.Fatalf("干净停止的别名应被清除: %s", why)
	}
	if _, err := os.Stat(m.Dir()); err == nil {
		t.Error("目录没删掉")
	}
	// 还挂着东西的别名必须保留登记
	m2 := &inst.Meta{Name: "busy", Image: "/data/busy.ext4", State: inst.StateStopped,
		Mount: "/proc", Home: inst.Home(), CreatedAt: time.Now()}
	if err := m2.Save(); err != nil {
		t.Fatal(err)
	}
	if ok, _ := Forget(m2); ok {
		t.Error("挂载点还在时不该清除登记")
	}
	if _, err := os.Stat(m2.Dir()); err != nil {
		t.Error("保留时目录不该被删")
	}
}
