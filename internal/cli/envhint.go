// envhint.go —— 「这里为什么没有实例」的诊断行。
//
// 状态目录会随执行者变：/data/adb 是 0700 root:root，非 root 连 stat 都会失败，
// inst.Home() 于是退到 /data/local/tmp/abox。同一个二进制在 App（su -c，root）
// 和普通 shell（uid=2000）里看到的是两个互不相干的世界，现象就是
// 「App 显示运行中，abox ps 却说没有实例，enter/shell 连不上」。
//
// 语义不改（改法要么需要 root 才能跑只读命令、要么得猜用户意图），
// 但每次报「没有实例」都必须把版本、二进制、uid、状态目录，
// 以及另一个候选目录里的实例数一次说清，并给出能照抄的命令。
// 只进人类可读输出，绝不污染 -j 的 JSON。
package cli

import (
	"abox/internal/i18n"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"abox/internal/inst"
)

// stateDirNotes 返回 1~3 行诊断（缩进一格，作为补充信息而不是主结论）。
func stateDirNotes() []string {
	bin, err := os.Executable()
	if err != nil || strings.Contains(bin, "/go-build") {
		// go run / go test 的缓存路径没有信息量，还会淹没真正的安装位置。
		bin = ""
	}
	return notesFor(inst.Home(), os.Geteuid(), os.Getenv("ABOX_HOME"), bin, Version, countInstancesUnder)
}

// countFunc 数某个状态目录下登记的实例数（读不到就返回 0，不猜）。
type countFunc func(dir string) int

// notesFor 是 stateDirNotes 的纯函数部分，方便在不碰真实 /data/adb 的情况下测。
func notesFor(home string, uid int, homeEnv, bin, version string, count countFunc) []string {
	who := fmt.Sprintf("uid=%d", uid)
	if uid == 0 {
		who += i18n.T("（root）", " (root)")
	} else {
		who += i18n.T("（非 root）", "(non-root)")
	}

	dir := i18n.T("状态目录 ", "state directory ") + home
	switch {
	case homeEnv != "":
		dir += i18n.T("（ABOX_HOME 指定）", "(set by ABOX_HOME)")
	case home == inst.HomeAndroid:
		dir += i18n.T("（root 视角的默认位置）", "(default location from root's view)")
	case home == inst.LegacyHomeAndroid:
		dir += i18n.T("（探不到 /data/adb 时的退让位置）", "(fallback when /data/adb is not found)")
	}
	if version != "" {
		dir += " · abox " + version
	}
	if bin != "" {
		dir += " · " + bin
	}
	out := []string{i18n.T("　", "  ") + dir + " · " + who}

	// 另一个候选目录里真有实例：这就是「App 看得见、这里看不见」的直接证据。
	for _, cand := range []string{inst.HomeAndroid, inst.LegacyHomeAndroid} {
		if cand == home {
			continue
		}
		if n := count(cand); n > 0 {
			out = append(out, i18n.Sprintf("　另一个状态目录 %s 下有 %d 个实例登记，两边不互通。", "　Another state directory %s has %d registered instances; the two are separate.", cand, n))
			break
		}
	}

	if uid != 0 && homeEnv == "" && home == inst.LegacyHomeAndroid {
		out = append(out, i18n.T("　非 root 时 /data/adb 探测不到，状态目录才会退到这里；", "　As non-root /data/adb is not detectable, so the state directory falls back here;")+
			i18n.T("用 su -c 'abox ps' 或 ABOX_HOME=", "use su -c 'abox ps' or ABOX_HOME=")+inst.HomeAndroid+i18n.T(" abox ps 看 root 那边。", " abox ps to see root's instances."))
	}
	return out
}

// countInstancesUnder 数 dir/instances 下的条目数；目录不存在或读不动返回 0。
func countInstancesUnder(dir string) int {
	entries, err := os.ReadDir(filepath.Join(dir, "instances"))
	if err != nil {
		return 0
	}
	var n int
	for _, e := range entries {
		if e.IsDir() {
			n++
		}
	}
	return n
}

// printStateDirNotes 把诊断行打到 stdout（ps 的空列表用）。
func printStateDirNotes() {
	for _, l := range stateDirNotes() {
		fmt.Println(l)
	}
}

// withStateDirNotes 只给「这个目录下没有该实例」补诊断，其它错误原样返回。
func withStateDirNotes(err error) error {
	if err == nil || !errors.Is(err, inst.ErrNoInstance) {
		return err
	}
	return fmt.Errorf("%w\n%s", err, strings.Join(stateDirNotes(), "\n"))
}
