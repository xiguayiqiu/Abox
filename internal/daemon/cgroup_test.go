package daemon

import (
	"path/filepath"
	"strings"
	"testing"
)

// v2 统一层级只有一行 "0::/path"；只有 v1 的机器不该被当成有退路。
func TestParseOwnCgroupPath(t *testing.T) {
	cases := []struct {
		name string
		data string
		want string
	}{
		{"v2", "0::/apps/com.termux\n", "/apps/com.termux"},
		{"v2 根", "0::/\n", "/"},
		{"v1 与 v2 混合", "1:cpuset:/foo\n2:cpu:/foo\n0::/apps/x\n", "/apps/x"},
		{"只有 v1", "1:cpuset:/foo\n2:cpu:/foo\n", ""},
		{"空", "", ""},
		{"垃圾行", "garbage\n", ""},
	}
	for _, c := range cases {
		if got := parseOwnCgroupPath(c.data); got != c.want {
			t.Errorf("%s: 解析出 %q（want %q）", c.name, got, c.want)
		}
	}
}

// 建组父目录的顺序：先 App 子树，再根层，最后才是「自己所在的组」这条退路。
//
// 退路必须在最后：它把实例组挂在某个 App 的组下面，那个 App 被清理时
// 实例组会跟着没，优先用能长久存在的父目录。
func TestCgroupParentsOrder(t *testing.T) {
	base := cgroupParents("")
	if len(base) != 2 || base[0] != "/sys/fs/cgroup/apps" || base[1] != "/sys/fs/cgroup" {
		t.Fatalf("没有退路时只应有首选两档: %v", base)
	}
	withBase := cgroupParents("/apps/com.termux")
	if len(withBase) != 3 {
		t.Fatalf("带退路时应有三档: %v", withBase)
	}
	if withBase[2] != filepath.Join("/sys/fs/cgroup", "/apps/com.termux") {
		t.Errorf("退路父目录不对: %s", withBase[2])
	}
	// 退路必须排在首选后面：它没有 /apps 那种独立性。
	if strings.Contains(withBase[0], "com.termux") {
		t.Errorf("首选父目录被退路挤掉了: %v", withBase)
	}
	// 根层没有退路可言（自己就在根层），别造出重复项。
	root := cgroupParents("/")
	if len(root) != 2 {
		t.Errorf("自己就在根层时不该有退路: %v", root)
	}
}
