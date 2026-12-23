package daemon

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"abox/internal/inst"
)

func TestParseEntryArgs(t *testing.T) {
	o, err := parseEntryArgs([]string{
		"--rootfs", "/data/abox/instances/u/rootfs", "--cwd", "/srv", "--tty", "--",
		"/bin/sh", "-lc", "echo hi",
	})
	if err != nil {
		t.Fatal(err)
	}
	if o.Rootfs != "/data/abox/instances/u/rootfs" || o.Cwd != "/srv" || !o.Tty {
		t.Fatalf("开关解析不对: %s %s %v", o.Rootfs, o.Cwd, o.Tty)
	}
	if !reflect.DeepEqual(o.Argv, []string{"/bin/sh", "-lc", "echo hi"}) {
		t.Fatalf("命令没被完整保留: %v", o.Argv)
	}
	// 没给身份参数时必须是「不改」，而不是 0——0 会把每个会话都降成 root 以外的语义混乱
	if o.UID != -1 || o.GID != -1 || o.GuardFD != -1 {
		t.Fatalf("默认不该改身份/接守卫: uid=%d gid=%d guardFD=%d", o.UID, o.GID, o.GuardFD)
	}

	// -u 的数字身份：uid/gid/groups 一起给
	o, err = parseEntryArgs([]string{
		"--rootfs", "/r", "--uid", "65534", "--gid", "65534", "--groups", "65534,100", "--", "id",
	})
	if err != nil {
		t.Fatal(err)
	}
	if o.UID != 65534 || o.GID != 65534 || !reflect.DeepEqual(o.Groups, []int{65534, 100}) {
		t.Fatalf("身份参数没解析对: uid=%d gid=%d groups=%v", o.UID, o.GID, o.Groups)
	}

	// = 形式与默认值
	o, err = parseEntryArgs([]string{"--rootfs=/x", "--", "uname", "-a"})
	if err != nil || o.Rootfs != "/x" || o.Cwd != "" || o.Tty || len(o.Argv) != 2 {
		t.Fatalf("--rootfs= 形式或默认值不对: %+v err=%v", o, err)
	}
	if _, err := parseEntryArgs([]string{"--rootfs"}); err == nil {
		t.Error("--rootfs 缺值应报错")
	}
	if _, err := parseEntryArgs([]string{"--uid", "abc", "--", "true"}); err == nil {
		t.Error("--uid 非数字应报错")
	}
	if _, err := parseEntryArgs([]string{"--groups", "10,xx", "--", "true"}); err == nil {
		t.Error("--groups 里非数字应报错")
	}
	o, err = parseEntryArgs([]string{"--guard-fd=3", "--", "true"})
	if err != nil || o.GuardFD != 3 {
		t.Fatalf("--guard-fd 解析不对: %+v err=%v", o, err)
	}
	if _, err := parseEntryArgs([]string{"--guard-fd", "-1", "--", "true"}); err == nil {
		t.Error("--guard-fd 负数应报错")
	}
}

func TestResolveInPathKeepsAbsolutePath(t *testing.T) {
	env := []string{"PATH=/bin:/usr/bin"}
	if got := resolveInPath("/usr/local/bin/tool", env); got != "/usr/local/bin/tool" {
		t.Errorf("绝对路径不该被改写: %s", got)
	}
	// 找不到的名字原样返回，交给 execve 报错，错误信息里保留用户输入的命令名。
	if got := resolveInPath("definitely-not-a-command-xyz", env); got != "definitely-not-a-command-xyz" {
		t.Errorf("未命中时应返回原名: %s", got)
	}
	if got := resolveInPath("sh", env); got != "/bin/sh" && got != "sh" {
		t.Errorf("sh 应解析到绝对路径: %s", got)
	}
}

func TestParseHolderArgs(t *testing.T) {
	o, err := parseHolderArgs([]string{
		"--name", "ub", "--rootfs", "/data/abox/instances/ub/rootfs",
		"--sock", "/data/abox/instances/ub/session.sock", "--net", inst.NetNone,
		"--shell", "/bin/bash", "--shares", `[{"host":"/sdcard","guest":"/mnt/sd"}]`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if o.Name != "ub" || o.Net != inst.NetNone || o.Shell != "/bin/bash" {
		t.Fatalf("参数不对: %+v", o)
	}
	if len(o.Shares) != 1 || o.Shares[0].Guest != "/mnt/sd" {
		t.Fatalf("共享目录没解出来: %+v", o.Shares)
	}
	if _, err := parseHolderArgs([]string{"--name", "x"}); err == nil {
		t.Error("缺 rootfs/sock 应报错")
	}
}

func TestShellArgvFallsBack(t *testing.T) {
	root := t.TempDir()
	// 容器里只有 /bin/sh 时，指定的 bash 不该被硬上。
	if err := writeFile(filepath.Join(root, "bin/sh")); err != nil {
		t.Fatal(err)
	}
	h := &holder{rootfs: root, shell: "/bin/bash"}
	got := h.shellArgv("")
	if len(got) == 0 || got[0] != "/bin/sh" {
		t.Fatalf("应回落到 /bin/sh，得到 %v", got)
	}
	h2 := &holder{rootfs: root, shell: "/bin/bash"}
	if got := h2.shellArgv("/bin/sh"); got[0] != "/bin/sh" {
		t.Fatalf("请求指定的 shell 应优先: %v", got)
	}
	// 只给名字时经 /bin/sh -lc 走容器 PATH
	h3 := &holder{rootfs: root}
	got = h3.shellArgv("zsh")
	if len(got) != 3 || got[0] != "/bin/sh" || !strings.Contains(got[2], "zsh") {
		t.Fatalf("按名字指定 shell 应交给容器解析: %v", got)
	}
}

func writeFile(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755)
}
