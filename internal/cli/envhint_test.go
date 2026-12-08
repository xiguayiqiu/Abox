package cli

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"abox/internal/inst"
)

// 设备实测到的现象：同一个二进制，root 看 /data/adb/abox、非 root 退到
// /data/local/tmp/abox，于是 App 显示运行中而 shell 报「没有实例」。
// 这里锁住诊断行必须把这三件事说清：目录、权限、另一个目录里的实例数。
func TestNotesForNonRootFallback(t *testing.T) {
	count := func(dir string) int {
		if dir == inst.HomeAndroid {
			return 1
		}
		return 0
	}
	notes := notesFor(inst.LegacyHomeAndroid, 2000, "", "/system/bin/abox", "v0.2-beta", count)
	txt := strings.Join(notes, "\n")
	for _, want := range []string{
		"uid=2000（非 root）",
		"状态目录 /data/local/tmp/abox",
		"abox v0.2-beta",
		"/system/bin/abox",
		"另一个状态目录 /data/adb/abox 下有 1 个实例登记",
		"su -c 'abox ps'",
	} {
		if !strings.Contains(txt, want) {
			t.Errorf("诊断行缺少 %q，实际：\n%s", want, txt)
		}
	}
}

// root 视角、且另一个目录确实没东西时，不该出现「请用 su」这种误导性建议。
func TestNotesForRootClean(t *testing.T) {
	notes := notesFor(inst.HomeAndroid, 0, "", "", "v0.2-beta", func(string) int { return 0 })
	txt := strings.Join(notes, "\n")
	if strings.Contains(txt, "su -c") || strings.Contains(txt, "另一个状态目录") {
		t.Errorf("root 且无残留时不该给退让提示：\n%s", txt)
	}
	if !strings.Contains(txt, "root 视角的默认位置") {
		t.Errorf("应说明当前目录是 root 默认位置：\n%s", txt)
	}
}

// ABOX_HOME 显式指定时，目录来源就是环境变量，别再扯 /data/adb 探不到。
func TestNotesForABOXHomeOverride(t *testing.T) {
	notes := notesFor("/tmp/mine", 2000, "/tmp/mine", "", "v", func(string) int { return 0 })
	txt := strings.Join(notes, "\n")
	if !strings.Contains(txt, "ABOX_HOME 指定") {
		t.Errorf("应标明目录来自 ABOX_HOME：\n%s", txt)
	}
	if strings.Contains(txt, "su -c") {
		t.Errorf("ABOX_HOME 覆盖时不该建议 su：\n%s", txt)
	}
}

func TestWithStateDirNotes(t *testing.T) {
	got := withStateDirNotes(fmt.Errorf("%w：没有找到别名 %q 的实例（abox ps 查看已有实例）", inst.ErrNoInstance, "alpine"))
	if !strings.Contains(got.Error(), "状态目录") {
		t.Errorf("没有实例的错误应带状态目录诊断，得到：%s", got)
	}

	other := errors.New("解析 meta.json 失败")
	if withStateDirNotes(other) != other {
		t.Error("其它错误不该被改写")
	}
	if withStateDirNotes(nil) != nil {
		t.Error("nil 必须原样返回")
	}
}
