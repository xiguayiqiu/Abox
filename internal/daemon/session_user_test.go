package daemon

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 会话级 -u 的账号解析与身份落地：enter -u alice 该用 alice 的 uid/gid/home，
// 不指定 -u 时沿用实例默认用户。三个纯函数一起测：accountFor（解析）、
// entryArgs（uid/gid/groups 落给 __entry）、seedEnv（HOME/USER/LOGNAME 换成账号的）。
func TestSessionUserOverride(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "etc"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "etc", "passwd"),
		[]byte("root:x:0:0:root:/root:/bin/sh\nalice:x:1000:1000:Alice:/home/alice:/bin/bash\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "etc", "group"),
		[]byte("root:x:0:\nalice:x:1000:\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	h := &holder{rootfs: root}
	if err := h.resolveUser(); err != nil {
		t.Fatal(err)
	}

	// 不指定 -u：accountFor 沿用实例默认（默认用户 root 时 acct=nil，即不改身份）
	spec := sessionSpec{Argv: []string{"/bin/true"}}
	if err := h.accountFor(&spec); err != nil {
		t.Fatal(err)
	}
	if spec.acct != nil {
		t.Fatalf("默认用户 root 时 acct 该是 nil（不改身份），实际 %+v", spec.acct)
	}
	args := strings.Join(h.entryArgs(spec), " ")
	if strings.Contains(args, "--uid 1000") {
		t.Errorf("默认会话不该带 alice 的 uid: %s", args)
	}
	env := h.seedEnv(spec)
	if !envHas(env, "HOME=/root") || !envHas(env, "USER=root") {
		t.Errorf("默认会话环境该是 root 的: %v", env)
	}

	// 指定 -u alice：身份换成 alice
	spec = sessionSpec{User: "alice", Argv: []string{"/bin/true"}}
	if err := h.accountFor(&spec); err != nil {
		t.Fatal(err)
	}
	if spec.acct == nil || spec.acct.Name != "alice" || spec.acct.UID != 1000 {
		t.Fatalf("会话级 -u 没解析到 alice: %+v", spec.acct)
	}
	args = strings.Join(h.entryArgs(spec), " ")
	for _, want := range []string{"--uid 1000", "--gid 1000"} {
		if !strings.Contains(args, want) {
			t.Errorf("entryArgs 缺 %s: %s", want, args)
		}
	}
	env = h.seedEnv(spec)
	for _, want := range []string{"HOME=/home/alice", "USER=alice", "LOGNAME=alice"} {
		if !envHas(env, want) {
			t.Errorf("seedEnv 缺 %s: %v", want, env)
		}
	}

	// 容器里没有这个用户：明确报错而不是悄悄退回 root
	spec = sessionSpec{User: "nobody", Argv: []string{"/bin/true"}}
	if err := h.accountFor(&spec); err == nil {
		t.Error("容器里没有的用户该报错")
	}
}

func envHas(env []string, want string) bool {
	for _, kv := range env {
		if kv == want {
			return true
		}
	}
	return false
}
