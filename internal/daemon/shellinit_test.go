package daemon

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// mkRootfs 造一个最小 rootfs 目录：files 的键是容器内绝对路径。
func mkRootfs(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for p, body := range files {
		full := filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestShellArgvHonorsPasswdLoginShell(t *testing.T) {
	root := mkRootfs(t, map[string]string{
		"/bin/bash":    "#!/bin/sh\n",
		"/usr/bin/zsh": "#!/bin/sh\n",
		"/etc/passwd":  "root:x:0:0:root:/root:/usr/bin/zsh\n",
	})
	h := &holder{rootfs: root}
	got := h.shellArgv("", "")
	want := []string{"/usr/bin/zsh", "-l"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("shellArgv = %v，想要 %v", got, want)
	}
}

func TestShellArgvRequestOverridesPasswdShell(t *testing.T) {
	root := mkRootfs(t, map[string]string{
		"/bin/bash":    "#!/bin/sh\n",
		"/usr/bin/zsh": "#!/bin/sh\n",
		"/etc/passwd":  "root:x:0:0:root:/root:/usr/bin/zsh\n",
	})
	h := &holder{rootfs: root}
	// 没有 /run/abox-bashrc 时 bash 退回 -l。
	got := h.shellArgv("bash", "")
	want := []string{"/bin/bash", "-l"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("shellArgv(bash) = %v，想要 %v", got, want)
	}
}

func TestShellArgvBashUsesStartupRcfile(t *testing.T) {
	root := mkRootfs(t, map[string]string{
		"/bin/bash":   "#!/bin/sh\n",
		"/etc/passwd": "root:x:0:0:root:/root:/bin/bash\n",
	})
	if err := writeBashStartup(filepath.Join(root, "run")); err != nil {
		t.Fatal(err)
	}
	h := &holder{rootfs: root}
	got := h.shellArgv("", "")
	want := []string{"/bin/bash", "--rcfile", bashStartupPath, "-i"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("shellArgv = %v，想要 %v", got, want)
	}
	if h.passwdShell(nil) != "/bin/bash" {
		t.Fatalf("root 的 passwd shell 没读到")
	}
}

func TestPasswdShellSkipsNologin(t *testing.T) {
	root := mkRootfs(t, map[string]string{
		"/usr/sbin/nologin": "#!/bin/sh\n",
		"/bin/sh":           "#!/bin/sh\n",
		"/etc/passwd":       "alice:x:1000:1000::/home/alice:/usr/sbin/nologin\n",
	})
	h := &holder{rootfs: root}
	if got := h.passwdShell(h.lookupAccount("alice")); got != "" {
		t.Fatalf("nologin 不该被当成登录 shell，拿到 %q", got)
	}
	got := h.shellArgv("", "alice")
	want := []string{"/bin/sh", "-l"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("shellArgv(alice) = %v，想要 %v", got, want)
	}
}

func TestShellArgvUserSelectsThatUsersShell(t *testing.T) {
	root := mkRootfs(t, map[string]string{
		"/bin/bash":    "#!/bin/sh\n",
		"/usr/bin/zsh": "#!/bin/sh\n",
		"/etc/passwd":  "root:x:0:0:root:/root:/bin/bash\nalice:x:1000:1000::/home/alice:/usr/bin/zsh\n",
	})
	h := &holder{rootfs: root}
	got := h.shellArgv("", "alice")
	want := []string{"/usr/bin/zsh", "-l"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("shellArgv(alice) = %v，想要 %v", got, want)
	}
}

// TestBashStartupScriptLoadsEachOnce 真的跑一次 bash：bootstrap 脚本要让
// profile 与 ~/.bashrc 都生效，且 profile 已 source 过 ~/.bashrc 时不重复读。
func TestBashStartupScriptLoadsEachOnce(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("本机没有 bash")
	}
	dir := t.TempDir()
	rc := filepath.Join(dir, "abox-bashrc")
	if err := os.WriteFile(rc, []byte(bashStartupScript), 0o644); err != nil {
		t.Fatal(err)
	}

	home := filepath.Join(dir, "home-debian")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(home, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(".profile", "if [ -n \"$BASH_VERSION\" ] && [ -f \"$HOME/.bashrc\" ]; then . \"$HOME/.bashrc\"; fi\n")
	write(".bashrc", "COUNT=$(( ${COUNT:-0} + 1 ))\nexport FROM_BASHRC=yes\nalias ll='ls -l'\n")

	cmd := exec.Command(bash, "--rcfile", rc, "-ic", "echo COUNT=$COUNT; echo FROM=$FROM_BASHRC; alias ll >/dev/null && echo ALIAS=yes")
	cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin", "TERM=dumb"}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("bash 启动失败: %v\n%s", err, out)
	}
	got := string(out)
	for _, want := range []string{"COUNT=1", "FROM=yes", "ALIAS=yes"} {
		if !strings.Contains(got, want) {
			t.Fatalf("输出里没有 %q：\n%s", want, got)
		}
	}

	// 没有 profile 的 rootfs（Alpine 这类）：只有 ~/.bashrc 也要被读到。
	home2 := filepath.Join(dir, "home-alpine")
	if err := os.MkdirAll(home2, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home2, ".bashrc"), []byte("export FROM_BASHRC=yes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd2 := exec.Command(bash, "--rcfile", rc, "-ic", "echo FROM=$FROM_BASHRC")
	cmd2.Env = []string{"HOME=" + home2, "PATH=/usr/bin:/bin", "TERM=dumb"}
	out2, err := cmd2.CombinedOutput()
	if err != nil {
		t.Fatalf("bash 启动失败: %v\n%s", err, out2)
	}
	if !strings.Contains(string(out2), "FROM=yes") {
		t.Fatalf("没有 profile 时 ~/.bashrc 没被读到：\n%s", out2)
	}
}
