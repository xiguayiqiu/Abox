package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"abox/internal/inst"
)

func TestSourceSpecForms(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "alpine.ext4")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		desc       string
		rootfsDir  string
		args       []string
		wantSource string
		wantUsed   int
		wantErr    string
	}{
		{desc: "位置参数给目录", args: []string{dir}, wantSource: dir, wantUsed: 1},
		{desc: "-r 显式目录", rootfsDir: dir, wantSource: dir},
		{desc: "-r 后面还能跟 shell", rootfsDir: dir, args: []string{"bash"}, wantSource: dir},
		{desc: "位置参数给文件（磁盘已废弃）", args: []string{file}, wantErr: "不是目录"},
		{desc: "-r 指到文件上", rootfsDir: file, wantErr: "不是目录"},
		{desc: "-r 目录不存在", rootfsDir: filepath.Join(dir, "nope"), wantErr: "rootfs"},
		{desc: "把 enter 当成来源", args: []string{"enter"}, wantErr: "是操作名"},
		{desc: "把 enter 拼错当成来源", args: []string{"entert"}, wantErr: "是不是想输入 enter"},
		{desc: "什么都没给", wantErr: "位置参数"},
	}
	for _, c := range cases {
		got, used, err := sourceSpec(c.rootfsDir, c.args, "unit")
		if c.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("%s: 期望包含 %q 的错误，得到 %v", c.desc, c.wantErr, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: 意外失败 %v", c.desc, err)
			continue
		}
		if got != c.wantSource || used != c.wantUsed {
			t.Errorf("%s: 得到 (%s, 吃掉 %d 个位置参数)，期望 (%s, %d)",
				c.desc, got, used, c.wantSource, c.wantUsed)
		}
	}
}

// 相对路径必须展开成绝对路径：daemon 与 holder 是脱离终端的常驻进程，没有当前目录可言。
func TestSourceSpecMakesPathsAbsolute(t *testing.T) {
	dir := t.TempDir()
	rootfs := filepath.Join(dir, "alpine-rootfs")
	if err := os.MkdirAll(rootfs, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	got, _, err := sourceSpec("alpine-rootfs", nil, "alpine")
	if err != nil {
		t.Fatal(err)
	}
	if got != rootfs {
		t.Errorf("相对路径没展开: %s", got)
	}
	if _, _, err := sourceSpec("nope", nil, "alpine"); err == nil {
		t.Error("来源不存在时该早点报错，而不是等守护进程失败")
	}
}

func TestSourceDisplayHelpers(t *testing.T) {
	dir := &inst.Meta{Image: "/data/local/tmp/alpine-rootfs", Source: inst.SrcDir}
	if sourceShown(dir) != "/data/local/tmp/alpine-rootfs/" {
		t.Errorf("目录来源该带尾斜杠: %s", sourceShown(dir))
	}
	if startSourceFlag(dir) != "-r " {
		t.Errorf("目录来源重启要提示 -r: %q", startSourceFlag(dir))
	}
	if sourceLabel() != "rootfs 目录" {
		t.Error("来源叫法不对")
	}
}

// stop all 该挑出「还在跑 / 正在启动 / 状态残留」的别名；
// 干净停止的不动，但仍占着挂载的必须补一次回收。
func TestStopTargetsSelection(t *testing.T) {
	running := &inst.Meta{Name: "r", State: inst.StateRunning} // pid 为 0 → stale，仍要处理
	stopped := &inst.Meta{Name: "s", State: inst.StateStopped}
	starting := &inst.Meta{Name: "g", State: inst.StateStarting}
	got := metaNames(stopTargets([]*inst.Meta{running, stopped, starting}, nil))
	if strings.Join(got, ",") != "r,g" {
		t.Errorf("挑错了: %v", got)
	}
	residue := func(m *inst.Meta) bool { return m.Name == "s" }
	got = metaNames(stopTargets([]*inst.Meta{running, stopped, starting}, residue))
	if strings.Join(got, ",") != "r,s,g" {
		t.Errorf("有残留的 stopped 别名也该处理: %v", got)
	}
}

func metaNames(list []*inst.Meta) []string {
	out := make([]string, 0, len(list))
	for _, m := range list {
		out = append(out, m.Name)
	}
	return out
}

// checkSource 的目录检查：空目录与没装发行版的目录必须挡下来。
func TestCheckSourceDir(t *testing.T) {
	dir := t.TempDir()
	if err := checkSource(dir); err == nil || !strings.Contains(err.Error(), "发行版") {
		t.Errorf("空目录该报没装发行版: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bin", "sh"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := checkSource(dir); err != nil {
		t.Errorf("有 /bin/sh 的目录应该放行: %v", err)
	}
	if err := checkSource(filepath.Join(dir, "missing")); err == nil {
		t.Error("不存在的目录该报错")
	}
}
