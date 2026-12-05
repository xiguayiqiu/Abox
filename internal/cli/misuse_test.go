package cli

import (
	"strings"
	"testing"
)

func TestMisuseHint(t *testing.T) {
	cases := []struct {
		word, alias, want string
		none              bool
	}{
		{word: "enter", alias: "alpine", want: "abox -n alpine enter"},
		{word: "entert", alias: "alpine", want: "是不是想输入 enter"},
		{word: "ENTER", alias: "", want: "abox -n <别名> enter"},
		{word: "shell", alias: "ubuntu", want: "abox -n ubuntu shell 1"},
		{word: "shel", alias: "ubuntu", want: "shell"},
		{word: "exec", alias: "x", want: "exec=uname -a"},
		{word: "umount", alias: "x", want: "abox umount -n x"},
		{word: "status", alias: "x", want: "abox status -n x"},
		{word: "/data/alpine.ext4", none: true},
		{word: "alpine-rootfs", none: true},
		{word: "", none: true},
	}
	for _, c := range cases {
		got := misuseHint(c.word, c.alias)
		if c.none {
			if got != "" {
				t.Errorf("%q 不该给提示: %s", c.word, got)
			}
			continue
		}
		if !strings.Contains(got, c.want) {
			t.Errorf("%q 的提示里缺 %q: %s", c.word, c.want, got)
		}
	}
}

// 顶层 `abox -n 别名 <拼错的操作>` 必须给出纠正，而不是 unknown shorthand flag。
func TestUnknownOperationMessage(t *testing.T) {
	msg, ok := unknownOperationMessage([]string{"-n", "alpine", "entert"})
	if !ok || !strings.Contains(msg, "是不是想输入 enter") || !strings.Contains(msg, "abox -n alpine enter") {
		t.Fatalf("拼错的操作名该被纠正: %q ok=%v", msg, ok)
	}
	msg, ok = unknownOperationMessage([]string{"--name", "ubuntu", "xyzzy"})
	if !ok || !strings.Contains(msg, "不是已知操作") || !strings.Contains(msg, "exec=") {
		t.Fatalf("认不出的操作也该列出可用操作: %q", msg)
	}
	// 已知命令与正常写法必须原样放行
	if _, ok := unknownOperationMessage([]string{"-n", "alpine", "enter"}); ok {
		t.Error("enter 是已知操作，不该拦")
	}
	if _, ok := unknownOperationMessage([]string{"ps"}); ok {
		t.Error("已知子命令不该拦")
	}
	for _, keep := range [][]string{
		{"-n", "alpine", "exec=echo hi"},
		{"-n", "alpine", "exec=cat /etc/os-release | head -2"},
		{"-n", "alpine", "exec", "ls", "-la"},
	} {
		if _, ok := unknownOperationMessage(keep); ok {
			t.Errorf("老写法 exec 不该被拦: %v", keep)
		}
	}
	if _, ok := unknownOperationMessage([]string{"statue"}); ok {
		t.Error("裸的命令拼写错误该交给 cobra 的 did-you-mean")
	}
	if _, ok := unknownOperationMessage([]string{"-n", "alpine"}); ok {
		t.Error("只有开关时不该拦")
	}
}

func TestEditDistance(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"enter", "enter", 0},
		{"entert", "enter", 1},
		{"enterr", "enter", 1},
		{"shel", "shell", 1},
		{"sh", "shell", 3},
		{"ps", "stop", 4},
		{"", "abc", 3},
	}
	for _, c := range cases {
		if got := editDistance(c.a, c.b); got != c.want {
			t.Errorf("editDistance(%q,%q) = %d，期望 %d", c.a, c.b, got, c.want)
		}
	}
	if best, d := nearestOperation("entrt"); best != "enter" || d > 2 {
		t.Errorf("最近的命令应是 enter: %s/%d", best, d)
	}
}

// `abox -n 别名 <拼错的操作>` 必须走到 cobra 的建议路径，
// 而不是报「unknown shorthand flag: 'n'」这种看不懂的错。
func TestCompatUnknownTopOp(t *testing.T) {
	got, ok := unknownTopOp([]string{"-n", "alpine", "entert"})
	if !ok || got[0] != "entert" {
		t.Fatalf("应把误写的操作名放到命令位: %v ok=%v", got, ok)
	}
	joined := strings.Join(got, " ")
	if !strings.Contains(joined, "-n alpine") {
		t.Errorf("别名开关要保留: %v", got)
	}
	if _, ok := unknownTopOp([]string{"-n", "alpine", "a", "b"}); ok {
		t.Error("多个裸词时不该猜")
	}
	if _, ok := unknownTopOp([]string{"-n", "alpine"}); ok {
		t.Error("只有开关时不该猜")
	}
}

// 别名直接写在前面（`abox alpine enter`）等价于 `abox -n alpine enter`。
func TestAliasToNameFlag(t *testing.T) {
	if got := strings.Join(aliasToNameFlag([]string{"alpine"}), " "); got != "-n alpine" {
		t.Errorf("裸别名该翻译成 -n: %q", got)
	}
	if got := strings.Join(aliasToNameFlag([]string{"-n", "alpine"}), " "); got != "-n alpine" {
		t.Errorf("已有 -n 时不该重复: %q", got)
	}
	if got := strings.Join(aliasToNameFlag([]string{"--name=ubuntu"}), " "); got != "--name=ubuntu" {
		t.Errorf("等号写法也算已有别名: %q", got)
	}
	// 路径与带点的名字不当别名（那是磁盘或镜像文件名）
	if got := strings.Join(aliasToNameFlag([]string{"/data/alpine.ext4"}), " "); got != "/data/alpine.ext4" {
		t.Errorf("路径不该被当成别名: %q", got)
	}
	if out := compat([]string{"alpine", "enter"}); strings.Join(out, " ") != "enter -n alpine" {
		t.Errorf("`abox alpine enter` 应重写成 enter -n alpine: %v", out)
	}
	if out := compat([]string{"alpine", "exec=ls", "-la"}); strings.Join(out, " ") != "exec -n alpine -- ls -la" {
		t.Errorf("别名前置的 exec 也要能重写: %v", out)
	}
}
