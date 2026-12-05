package daemon

import (
	"os"
	"path/filepath"
	"testing"

	"abox/internal/inst"
)

// 升级前启动的实例，meta.json 里还带着 host_veth / subnet / net_index：
// 这些字段已经从 Meta 删掉了，但清理残留时还必须读得到。
func TestLegacyNetOf(t *testing.T) {
	t.Setenv("ABOX_HOME", t.TempDir())
	if err := inst.EnsureHome(); err != nil {
		t.Fatal(err)
	}
	dir := inst.Dir("old")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := `{"name":"old","image":"/data/old.ext4","net":"isolated","host_veth":"abx-h7",` +
		`"subnet":"10.99.7.0/24","net_index":7,"state":"stopped"}`
	if err := os.WriteFile(filepath.Join(dir, "meta.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	l, ok := legacyNetOf("old")
	if !ok {
		t.Fatal("该认出旧隔离网络的 meta")
	}
	if l.HostVeth != "abx-h7" || l.NetIndex != 7 || l.Subnet != "10.99.7.0/24" {
		t.Errorf("字段读错: %+v", l)
	}
	if chainName(l.NetIndex) != "abox7" {
		t.Errorf("链名该与旧版本一致: %s", chainName(l.NetIndex))
	}
	// 新版本写的 meta 不该被当成旧残留
	m := &inst.Meta{Name: "new", Image: "/data/new.ext4", Net: inst.NetShared, State: inst.StateStopped}
	if err := m.Save(); err != nil {
		t.Fatal(err)
	}
	if _, ok := legacyNetOf("new"); ok {
		t.Error("共享网络的 meta 不该有隔离残留")
	}
	if _, ok := legacyNetOf("missing"); ok {
		t.Error("不存在的别名不该有隔离残留")
	}
}
