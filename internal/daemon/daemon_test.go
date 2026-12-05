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
	rootfs, cwd, tty, argv, err := parseEntryArgs([]string{
		"--rootfs", "/data/abox/instances/u/rootfs", "--cwd", "/srv", "--tty", "--",
		"/bin/sh", "-lc", "echo hi",
	})
	if err != nil {
		t.Fatal(err)
	}
	if rootfs != "/data/abox/instances/u/rootfs" || cwd != "/srv" || !tty {
		t.Fatalf("开关解析不对: %s %s %v", rootfs, cwd, tty)
	}
	if !reflect.DeepEqual(argv, []string{"/bin/sh", "-lc", "echo hi"}) {
		t.Fatalf("命令没被完整保留: %v", argv)
	}
	// 没有 --cwd 时留空，由入口退回 /
	_, cwd, tty, argv, err = parseEntryArgs([]string{"--rootfs", "/r", "--", "uname", "-a"})
	if err != nil || cwd != "" || tty || len(argv) != 2 {
		t.Fatalf("默认值不对: cwd=%q tty=%v argv=%v err=%v", cwd, tty, argv, err)
	}
	// = 形式
	rootfs, _, _, _, err = parseEntryArgs([]string{"--rootfs=/x", "--", "true"})
	if err != nil || rootfs != "/x" {
		t.Fatalf("--rootfs= 形式没被接受: %q %v", rootfs, err)
	}
	if _, _, _, _, err := parseEntryArgs([]string{"--rootfs"}); err == nil {
		t.Error("--rootfs 缺值应报错")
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
