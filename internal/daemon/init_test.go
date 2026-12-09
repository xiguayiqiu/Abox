package daemon

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"abox/internal/inst"
)

func TestCleanInit(t *testing.T) {
	got, err := inst.CleanInit([]string{"  runsvdir -P /etc/sv  ", "nginx -g 'daemon off;'"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "runsvdir -P /etc/sv" {
		t.Fatalf("没去掉首尾空白或少了条目: %#v", got)
	}
	if _, err := inst.CleanInit([]string{"ok", "  "}); err == nil {
		t.Error("空条目该报错而不是悄悄丢掉")
	}
	if _, err := inst.CleanInit([]string{strings.Repeat("a", 3000)}); err == nil {
		t.Error("超长命令该被挡下并指向容器目录")
	}
	many := make([]string, inst.MaxInitEntries+1)
	for i := range many {
		many[i] = "true"
	}
	if _, err := inst.CleanInit(many); err == nil {
		t.Error("超出条目上限该报错")
	}
}

// 目录扫描的每条跳过规则都要能被日志解释：脚本没跑又查不到原因，是自启最难 debug 的地方。
func TestPickInitScripts(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, inst.InitDirInContainer)
	if err := os.MkdirAll(filepath.Join(dir, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string, mode os.FileMode) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("10-nginx", "#!/bin/sh\n", 0o755)
	write("20-ssh", "#!/bin/sh\n", 0o755)
	write("00-no-exec-bit", "#!/bin/sh\n", 0o644)
	write("30-disabled", "#!/bin/sh\n", 0o755)
	if err := os.Rename(filepath.Join(dir, "30-disabled"), filepath.Join(dir, "30-disabled.disabled")); err != nil {
		t.Fatal(err)
	}
	write(".swp-junk", "x", 0o755)
	// 「启用=建软链」的 rc.d 做法要照样能用
	if err := os.Symlink("20-ssh", filepath.Join(dir, "05-linked")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/nonexistent-inside", filepath.Join(dir, "06-broken")); err != nil {
		t.Fatal(err)
	}

	run, skipped := pickInitScripts(root)
	want := []string{
		inst.InitDirInContainer + "/05-linked",
		inst.InitDirInContainer + "/10-nginx",
		inst.InitDirInContainer + "/20-ssh",
	}
	if len(run) != len(want) {
		t.Fatalf("执行清单不对: %v", run)
	}
	for i := range want {
		if run[i] != want[i] {
			t.Errorf("第 %d 项 = %s，期望 %s", i, run[i], want[i])
		}
	}
	joined := strings.Join(skipped, "\n")
	for _, frag := range []string{"00-no-exec-bit 没有可执行位", "30-disabled.disabled 已停用", "06-broken"} {
		if !strings.Contains(joined, frag) {
			t.Errorf("跳过原因里缺 %q：%s", frag, joined)
		}
	}
	if strings.Contains(joined, ".swp-junk") {
		t.Error("点开头的文件不该出现在日志里刷屏")
	}
	if strings.Contains(joined, "nested") {
		t.Error("子目录是留着分组用的，不该报成异常")
	}
}

// 目录不存在是常态（大多数容器不会放东西进去），必须安静地返回空。
func TestPickInitScriptsNoDir(t *testing.T) {
	run, skipped := pickInitScripts(t.TempDir())
	if run != nil || skipped != nil {
		t.Fatalf("没有自启目录时应两个都空: %v / %v", run, skipped)
	}
}

func TestInitSpecFor(t *testing.T) {
	if got := initSpecFor(&inst.Meta{}); got.Mode != initModeDir {
		t.Errorf("默认该扫容器目录: %+v", got)
	}
	got := initSpecFor(&inst.Meta{Init: []string{"nginx"}})
	if got.Mode != initModeCmds || len(got.Cmds) != 1 {
		t.Errorf("--exec 要覆盖目录: %+v", got)
	}
	// --no-init 压过一切：坏脚本的容器要能被起来，否则只能手工删文件
	if got := initSpecFor(&inst.Meta{Init: []string{"nginx"}, NoInit: true}); got.Mode != initModeOff {
		t.Errorf("--no-init 优先级不对: %+v", got)
	}
}

func TestSanitizeLogPart(t *testing.T) {
	for in, want := range map[string]string{
		"nginx":            "nginx",
		"a/../b":           "a_.._b",
		"runsvdir -P /etc": "runsvdir_-P__etc",
		"":                 "init",
	} {
		if got := sanitizeLogPart(in); got != want {
			t.Errorf("sanitizeLogPart(%q) = %q，期望 %q", in, got, want)
		}
	}
	if len(sanitizeLogPart(strings.Repeat("x", 200))) != 40 {
		t.Error("日志名该被截短")
	}
}
