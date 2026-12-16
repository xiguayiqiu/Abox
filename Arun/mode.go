package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// mode.go —— arun 的三种运行模式。
//
//	systemd  默认。直接解析 /etc/systemd/system 与 /usr/lib/systemd/system 里的
//	         原生单元文件（.service / .socket / .timer），行为对齐 systemctl。
//	openrc   读 /etc/init.d/<名字> 的原生 OpenRC 初始化脚本，行为对齐 rc-service
//	         （Alpine Linux / Gentoo）。
//	runit    原有 /etc/arun.d/<名字>/ 目录式定义，外加原生 runit 的 /etc/sv 与
//	         /etc/service（Void Linux / Debian 的 runit 约定）。
//
// 三条规矩：
//  1. systemd 是默认：按 systemd → openrc → runit 的优先级自动判断服务环境，
//     一个都不占也按 systemd（空列表）。显式 --mode / ARUN_MODE 可强制指定。
//  2. 三种模式互不干扰：各自的定义目录、监督 socket 全部独立，切换只换一套
//     「读什么、管什么」，不改动另一套留在盘上的任何东西。
//  3. 客户端命令先探正在跑的监督进程，再按盘上内容猜：监督进程活着时以它的
//     模式为准，避免「目录里同时有几种定义」猜错边。

type Mode string

const (
	ModeSystemd Mode = "systemd"
	ModeOpenrc  Mode = "openrc"
	ModeRunit   Mode = "runit"
)

// ctlSockFor 返回该模式下的监督 socket。
// runit 沿用历史路径 /run/arun/ctl.sock（App 与旧脚本都认它），
// systemd 与 openrc 用各自独立的 socket——三个监督进程不会互相踩。
func (l Layout) ctlSockFor(m Mode) string {
	switch m {
	case ModeSystemd:
		return filepath.Join(l.RunDir, "systemd.sock")
	case ModeOpenrc:
		return filepath.Join(l.RunDir, "openrc.sock")
	default:
		return l.CtlSock
	}
}

// systemdUnitDirs 返回 systemd 单元搜索路径，与 systemd 的优先级一致（/etc 优先）。
func (l Layout) systemdUnitDirs() []string {
	return []string{
		filepath.Join(l.Root, "etc", "systemd", "system"),
		filepath.Join(l.Root, "usr", "lib", "systemd", "system"),
		filepath.Join(l.Root, "lib", "systemd", "system"),
	}
}

// systemdWantsDir 是 enable/disable 建 symlink 的根目录（systemd 的 /etc 覆盖层）。
func (l Layout) systemdWantsDir() string {
	return filepath.Join(l.Root, "etc", "systemd", "system")
}

// openrcInitDir 是 OpenRC 初始化脚本目录；openrcConfDir 是配置覆盖目录；
// openrcRunlevelDir 是 runlevel symlink 目录（OpenRC 的 enable/disable 落点）。
func (l Layout) openrcInitDir() string     { return filepath.Join(l.Root, "etc", "init.d") }
func (l Layout) openrcConfDir() string     { return filepath.Join(l.Root, "etc", "conf.d") }
func (l Layout) openrcRunlevelDir() string { return filepath.Join(l.Root, "etc", "runlevels") }

// runitSvDirs 是原生 runit 的服务目录约定：Void 用 /etc/sv，Debian 的 runit 用
// /etc/service。两者都可能存在，都扫。
func (l Layout) runitSvDirs() []string {
	return []string{
		filepath.Join(l.Root, "etc", "sv"),
		filepath.Join(l.Root, "etc", "service"),
	}
}

// parseMode 认 systemd / openrc / runit（含 sd / rc / sv 别名）。
func parseMode(s string) (Mode, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "systemd", "sd":
		return ModeSystemd, nil
	case "openrc", "rc":
		return ModeOpenrc, nil
	case "runit", "sv":
		return ModeRunit, nil
	}
	return "", fmt.Errorf("%s", msg(kBadMode, s))
}

// initMode 是 `arun init` 用的模式选择：显式开关 > ARUN_MODE > 文件系统自动判断。
// 自动判断不依赖任何正在跑的东西——它决定「这次该跑哪个监督器」。
func initMode(l Layout, flagVal string) (Mode, error) {
	if v := strings.TrimSpace(flagVal); v != "" {
		return parseMode(v)
	}
	if v := strings.TrimSpace(os.Getenv("ARUN_MODE")); v != "" {
		return parseMode(v)
	}
	return detectMode(l), nil
}

// resolveMode 是客户端命令用的模式选择：显式开关 > ARUN_MODE > 正在跑的监督进程 > 自动判断。
// 先探 socket 而不是先看目录：监督进程活着时，以它实际在跑的模式为准，
// 这样「目录里同时有几种定义」也不会猜错边。
func resolveMode(l Layout, flagVal string) (Mode, error) {
	if v := strings.TrimSpace(flagVal); v != "" {
		return parseMode(v)
	}
	if v := strings.TrimSpace(os.Getenv("ARUN_MODE")); v != "" {
		return parseMode(v)
	}
	// systemd 是默认：多个 socket 都在时也先认 systemd
	if supervisorAlive(l.ctlSockFor(ModeSystemd)) {
		return ModeSystemd, nil
	}
	if supervisorAlive(l.ctlSockFor(ModeOpenrc)) {
		return ModeOpenrc, nil
	}
	if supervisorAlive(l.ctlSockFor(ModeRunit)) {
		return ModeRunit, nil
	}
	return detectMode(l), nil
}

// supervisorAlive 通过 version 探活判断某个 socket 后面有没有活的监督进程。
// 死 socket（被 kill -9 留下）连不上，返回 false，不会误判。
func supervisorAlive(path string) bool {
	resp, err := callCtl(path, ctlReq{Op: "version"})
	return err == nil && resp.OK
}

// detectMode 按盘上内容判断模式，优先级 systemd → openrc → runit。
// 一个都不占也按 systemd（默认）。
func detectMode(l Layout) Mode {
	if hasSystemdUnits(l) {
		return ModeSystemd
	}
	if hasOpenrcServices(l) {
		return ModeOpenrc
	}
	if hasRunitDefs(l) || hasNativeRunitServices(l) {
		return ModeRunit
	}
	return ModeSystemd
}

// hasSystemdUnits 判断容器里有没有可用的 systemd 单元文件。
//
// 分两层：/etc/systemd/system 里有单元 → 有人明确往这放，算 systemd；
// /usr/lib 或 /lib 里有单元 → 还要有 systemd 本体（systemd 二进制），否则不算——
// Alpine / Void 这类非 systemd 发行版也往 /usr/lib/systemd/system 塞少量兼容单元，
// 光看文件会把它们误判成 systemd 发行版。
func hasSystemdUnits(l Layout) bool {
	dirs := l.systemdUnitDirs()
	for i, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		found := false
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			switch unitKind(e.Name()) {
			case "service", "socket", "timer":
				found = true
			}
		}
		if !found {
			continue
		}
		if i == 0 {
			return true // /etc/systemd/system：管理员覆盖层，放了就算
		}
		if hasSystemdBinary(l) {
			return true
		}
	}
	return false
}

// hasSystemdBinary 判断 rootfs 里有没有 systemd 本体（发行版装了 systemd 才有的路径）。
func hasSystemdBinary(l Layout) bool {
	for _, p := range []string{
		filepath.Join(l.Root, "lib", "systemd", "systemd"),
		filepath.Join(l.Root, "usr", "lib", "systemd", "systemd"),
	} {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return true
		}
	}
	return false
}

// hasOpenrcServices 判断 /etc/init.d 里有没有可用的 OpenRC 初始化脚本。
// 排除 rc / rcS / functions.sh 这类框架文件（它们不是服务），
// 其余任何可执行文件都算：Alpine 的空 rootfs 也带一堆开机脚本，OpenRC 同样管它们。
func hasOpenrcServices(l Layout) bool {
	entries, err := os.ReadDir(l.openrcInitDir())
	if err != nil {
		return false
	}
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if openrcHelperScripts[e.Name()] {
			continue
		}
		st, err := e.Info()
		if err != nil || st.Mode()&0o111 == 0 {
			continue
		}
		return true
	}
	return false
}

// openrcHelperScripts 是 /etc/init.d 里不是服务、只是框架的脚本，检测与列表都跳过。
var openrcHelperScripts = map[string]bool{
	"rc": true, "rcS": true, "rc.conf": true, "functions.sh": true,
	"openrc": true, "openrc-shutdown": true, "runscript": true,
}

// hasRunitDefs 判断 /etc/arun.d 里有没有非隐藏的服务定义目录。
func hasRunitDefs(l Layout) bool {
	entries, err := os.ReadDir(l.DefDir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			return true
		}
	}
	return false
}

// hasNativeRunitServices 判断原生 runit 约定（/etc/sv、/etc/service）里有没有服务：
// 目录带可执行的 run 文件才算。
func hasNativeRunitServices(l Layout) bool {
	for _, dir := range l.runitSvDirs() {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			if isExecutable(filepath.Join(dir, e.Name(), "run")) {
				return true
			}
		}
	}
	return false
}

// unitKind 从文件名后缀取单元类型；不认识返回空串。
func unitKind(name string) string {
	for _, k := range []string{".service", ".socket", ".timer"} {
		if strings.HasSuffix(name, k) {
			return strings.TrimPrefix(k, ".")
		}
	}
	return ""
}

// serviceNameOf 把一个 socket/timer 单元名换成配套的 service 单元名：
// "nginx.socket" → "nginx.service"；本来就是 service 就原样返回。
func serviceNameOf(unit string) string {
	if strings.HasSuffix(unit, ".service") {
		return unit
	}
	base := strings.TrimSuffix(strings.TrimSuffix(unit, ".socket"), ".timer")
	return base + ".service"
}
