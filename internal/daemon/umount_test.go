package daemon

import (
	"os"
	"testing"
	"time"

	"abox/internal/inst"
	"abox/internal/mnt"
)

// instances/ 下的挂载点带着别名，别名不在登记表里就是「abox ps 看不见的残留」。
func TestUnownedMounts(t *testing.T) {
	t.Setenv("ABOX_HOME", "/data/local/tmp/abox")
	infos := []mnt.MountInfo{
		{MountPoint: "/data/local/tmp/abox/instances/ubuntu/rootfs"},
		{MountPoint: "/data/local/tmp/abox/instances/ubuntu/rootfs/proc"},
		{MountPoint: "/data/local/tmp/abox/instances/ghost/rootfs/dev"},
		{MountPoint: "/data/local/tmp/abox/instances"},
		{MountPoint: "/data/local/tmp/other/x"},
		{MountPoint: "/"},
	}
	got := unownedMounts(infos, map[string]bool{"ubuntu": true})
	if len(got) != 1 || got[0] != "/data/local/tmp/abox/instances/ghost/rootfs/dev" {
		t.Fatalf("只该报没有归属的那个，得到 %v", got)
	}
	// 登记表为空时 instances 目录本身不算残留（它不是挂载点意义上的实例）。
	none := unownedMounts(infos, map[string]bool{})
	for _, p := range none {
		if p == "/data/local/tmp/abox/instances" || p == "/" {
			t.Errorf("不该把 %q 当成实例残留", p)
		}
	}
}

// abox stop 之后默认要清除登记，让 abox ps 干净；但还有挂载时绝不能删
// （删了 meta 就再没人知道这块盘挂在哪儿）。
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
