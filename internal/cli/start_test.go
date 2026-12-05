package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"abox/internal/inst"
	"abox/internal/loopdev"
)

func TestSourceSpecForms(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "alpine.ext4")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		desc       string
		image      string
		rootfsDir  string
		args       []string
		wantKind   string
		wantSource string
		wantUsed   int
		wantErr    string
	}{
		{desc: "位置参数给磁盘", args: []string{file}, wantKind: inst.SrcImage, wantSource: file, wantUsed: 1},
		{desc: "位置参数给目录", args: []string{dir}, wantKind: inst.SrcDir, wantSource: dir, wantUsed: 1},
		{desc: "-i 显式磁盘", image: file, wantKind: inst.SrcImage, wantSource: file},
		{desc: "-r 显式目录", rootfsDir: dir, wantKind: inst.SrcDir, wantSource: dir},
		{desc: "-r 后面还能跟 shell", rootfsDir: dir, args: []string{"bash"}, wantKind: inst.SrcDir, wantSource: dir},
		{desc: "-r 指到文件上", rootfsDir: file, wantErr: "不是目录"},
		{desc: "-i 和 -r 同时给", image: file, rootfsDir: dir, wantErr: "只能选一个"},
		{desc: "-r 目录不存在", rootfsDir: filepath.Join(dir, "nope"), wantErr: "rootfs"},
		{desc: "-i 磁盘不存在", image: filepath.Join(dir, "nope.ext4"), wantErr: "磁盘不可用"},
		{desc: "把 enter 当成来源", args: []string{"enter"}, wantErr: "是操作名"},
		{desc: "把 enter 拼错当成来源", args: []string{"entert"}, wantErr: "是不是想输入 enter"},
		{desc: "什么都没给", wantErr: "位置参数"},
	}
	for _, c := range cases {
		got, kind, used, err := sourceSpec(c.image, c.rootfsDir, c.args, "unit")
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
		if kind != c.wantKind || got != c.wantSource || used != c.wantUsed {
			t.Errorf("%s: 得到 (%s, %s, 吃掉 %d 个位置参数)，期望 (%s, %s, %d)",
				c.desc, got, kind, used, c.wantSource, c.wantKind, c.wantUsed)
		}
	}
}

// 相对路径必须展开成绝对路径：daemon 与 holder 是脱离终端的常驻进程，没有当前目录可言。
func TestSourceSpecMakesPathsAbsolute(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.WriteFile("alpine.ext4", []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, kind, _, err := sourceSpec("alpine.ext4", "", nil, "alpine")
	if err != nil {
		t.Fatal(err)
	}
	if got != filepath.Join(dir, "alpine.ext4") || kind != inst.SrcImage {
		t.Errorf("相对路径没展开: %s (%s)", got, kind)
	}
	if _, _, _, err := sourceSpec("nope", "", nil, "alpine"); err == nil {
		t.Error("来源不存在时该早点报错，而不是等守护进程失败")
	}
}

func TestSourceDisplayHelpers(t *testing.T) {
	image := &inst.Meta{Image: "/data/local/tmp/alpine.ext4"}
	dir := &inst.Meta{Image: "/data/local/tmp/alpine-rootfs", Source: inst.SrcDir}
	if sourceShown(image) != "/data/local/tmp/alpine.ext4" || startSourceFlag(image) != "" {
		t.Error("ext4 实例的展示不该加东西")
	}
	if sourceShown(dir) != "/data/local/tmp/alpine-rootfs/" {
		t.Errorf("目录来源该带尾斜杠: %s", sourceShown(dir))
	}
	if startSourceFlag(dir) != "-r " {
		t.Errorf("目录来源重启要提示 -r: %q", startSourceFlag(dir))
	}
	if sourceLabel(inst.SrcImage) != "磁盘" || sourceLabel(inst.SrcDir) != "rootfs 目录" {
		t.Error("来源叫法不对")
	}
}

// 启动前先分析 loop：没有可用设备要优雅退出，并给出 -r 的出路；
// 「全占但内核允许动态新建」不能算没有，否则会把能跑的机器挡在门外。
func TestPreflightLoop(t *testing.T) {
	orig := loopProbe
	defer func() { loopProbe = orig }()

	loopProbe = func(string) loopdev.Status { return loopdev.Status{Free: 0, Total: 49} }
	err := preflightLoop("/data/alpine.ext4")
	if err == nil {
		t.Fatal("没有任何可用 loop 设备时应该拒绝启动")
	}
	for _, want := range []string{"未发现可用 loop 设备", "abox start -r <rootfs 目录> -n <别名>"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("提示里缺 %q:\n%v", want, err)
		}
	}
	loopProbe = func(string) loopdev.Status { return loopdev.Status{Free: 2, Total: 8} }
	if err := preflightLoop("x"); err != nil {
		t.Errorf("有空闲设备时不该拦: %v", err)
	}
	loopProbe = func(string) loopdev.Status { return loopdev.Status{Free: 0, Total: 49, Dynamic: true} }
	if err := preflightLoop("x"); err != nil {
		t.Errorf("内核允许动态新建时不该拦: %v", err)
	}
	loopProbe = func(string) loopdev.Status {
		return loopdev.Status{Free: 0, Total: 49, Holder: "/dev/block/loop3"}
	}
	if err := preflightLoop("x"); err != nil {
		t.Errorf("这块盘自己还挂着（可回收）时不该拦: %v", err)
	}
}

// stop all 该挑出「还在跑 / 正在启动 / 状态残留」的别名；
// 干净停止的不动，但仍占着挂载或 loop 的必须补一次回收。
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

// checkSource 的目录分支：空目录与没装发行版的目录必须挡下来。
func TestCheckSourceDir(t *testing.T) {
	dir := t.TempDir()
	if err := checkSource(dir, inst.SrcDir); err == nil || !strings.Contains(err.Error(), "发行版") {
		t.Errorf("空目录该报没装发行版: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bin", "sh"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := checkSource(dir, inst.SrcDir); err != nil {
		t.Errorf("有 /bin/sh 的目录应该放行: %v", err)
	}
	if err := checkSource(filepath.Join(dir, "missing"), inst.SrcImage); err == nil {
		t.Error("不存在的磁盘该报错")
	}
}
