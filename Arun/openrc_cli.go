package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// openrc_cli.go —— openrc 模式的 add / rm。
//
// add 把 systemd 风格的参数映射成原生 OpenRC 初始化脚本（command / command_args /
// command_user / pidfile / depend）+ /etc/conf.d/<名字> 环境文件；rm 删脚本、
// conf.d 与 runlevel symlink。这就是要求 4 说的「给 openrc 提供配置映射兼容逻辑」。

// openrcAdd 生成一份原生 OpenRC 初始化脚本并启动。服务名不带后缀（sshd 而非 sshd.service）。
func openrcAdd(l Layout, args []string) error {
	fs := flag.NewFlagSet("arun add", flag.ContinueOnError)
	cmdStr := fs.String("cmd", "", "要常驻的命令（必填）")
	restart := fs.String("restart", restartAlways, "always / on-failure / no（映射到 OpenRC 的 respawn）")
	depends := fs.String("depends", "", "启动顺序参考，逗号分隔")
	envList := fs.String("env", "", "环境变量 KEY=VALUE，逗号分隔")
	userName := fs.String("user", "", "以容器里的这个账号跑（映射到 command_user）")
	noStart := fs.Bool("no-start", false, "只写脚本，不立刻启动")
	name := ""
	rest, err := parseFirst(fs, args, &name)
	if err != nil {
		return err
	}
	if len(rest) > 0 && name == "" {
		name = rest[0]
	}
	if name == "" {
		return fmt.Errorf("%s", msg(kNeedAddName))
	}
	if !safeName(name) {
		return fmt.Errorf("%s", msg(kBadName, name))
	}
	if *cmdStr == "" {
		return fmt.Errorf("%s", msg(kNeedCmd))
	}
	parts := splitSystemdArgs(*cmdStr)
	if len(parts) == 0 {
		return fmt.Errorf("%s", msg(kNeedCmd))
	}
	switch *restart {
	case restartAlways, restartOnFailure, restartNo:
	default:
		return fmt.Errorf("%s", msg(kBadRestartValue, *restart))
	}
	if !*noStart {
		sock := l.ctlSockFor(ModeOpenrc)
		if resp, cerr := callCtl(sock, ctlReq{Op: "status", Name: name}); cerr == nil && resp.OK &&
			resp.Info != nil && resp.Info.State == string(stRunning) {
			if _, rerr := callCtl(sock, ctlReq{Op: "stop", Name: name}); rerr != nil {
				return rerr
			}
		}
	}

	path := filepath.Join(l.openrcInitDir(), name)
	if err := os.MkdirAll(l.openrcInitDir(), 0o755); err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString("#!/sbin/openrc-run\n\n")
	b.WriteString("# 由 arun add 生成；command 映射自 --cmd，pidfile 映射自运行账号\n")
	b.WriteString("command=\"" + parts[0] + "\"\n")
	if len(parts) > 1 {
		b.WriteString("command_args=\"" + strings.Join(parts[1:], " ") + "\"\n")
	}
	b.WriteString("pidfile=\"/run/" + name + ".pid\"\n")
	if *userName != "" {
		if !safeUserName(*userName) {
			return fmt.Errorf("%s", msg(kSkipBadUser, name, *userName))
		}
		if _, err := lookupUser(*userName); err != nil {
			return fmt.Errorf("%s", msg(kSkipBadUser, name, *userName))
		}
		b.WriteString("command_user=\"" + *userName + "\"\n")
	}
	// restart 映射：OpenRC 由 supervise-daemon 负责再拉，
	// respawn_delay + respawn_max 就是「总是再拉」的写法
	if *restart == restartAlways || *restart == restartOnFailure {
		b.WriteString("respawn_delay=1\n")
		b.WriteString("respawn_max=0\n")
	}
	if *depends != "" {
		b.WriteString("\ndepend() {\n")
		for _, d := range strings.Split(*depends, ",") {
			if d = strings.TrimSpace(d); d != "" {
				b.WriteString("    after " + sanitize(d) + "\n")
			}
		}
		b.WriteString("}\n")
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o755); err != nil {
		return err
	}
	if err := os.Chmod(path, 0o755); err != nil {
		return err
	}
	if *envList != "" {
		if err := os.MkdirAll(l.openrcConfDir(), 0o755); err != nil {
			return err
		}
		body := strings.ReplaceAll(*envList, ",", "\n") + "\n"
		if err := os.WriteFile(filepath.Join(l.openrcConfDir(), name), []byte(body), 0o644); err != nil {
			return err
		}
	}
	fmt.Println(msg(kScriptWrote, strings.TrimPrefix(path, l.Root)))
	if *noStart {
		return nil
	}
	if resp, err := callCtl(l.ctlSockFor(ModeOpenrc), ctlReq{Op: "reload"}); err == nil {
		_ = resp
		if r, err2 := callCtl(l.ctlSockFor(ModeOpenrc), ctlReq{Op: "start", Name: name}); err2 == nil && r.OK {
			printTable([]Info{*r.Info})
			return nil
		}
	}
	fmt.Fprintln(os.Stderr, msg(kNoSuperviseForAdd))
	return nil
}

// openrcRm 停掉服务并删除脚本、conf.d 与全部 runlevel symlink。
func openrcRm(l Layout, name string) error {
	if !safeName(name) {
		return fmt.Errorf("%s", msg(kBadName, name))
	}
	sock := l.ctlSockFor(ModeOpenrc)
	if resp, err := callCtl(sock, ctlReq{Op: "stop", Name: name}); err == nil && !resp.OK {
		fmt.Fprintln(os.Stderr, msg(kStopWhenRemoveFailed, name, resp.Error))
	}
	path := filepath.Join(l.openrcInitDir(), name)
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	_ = os.Remove(filepath.Join(l.openrcConfDir(), name))
	// 从所有 runlevel 摘掉 symlink
	base := l.openrcRunlevelDir()
	if entries, err := os.ReadDir(base); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				_ = os.Remove(filepath.Join(base, e.Name(), name))
			}
		}
	}
	fmt.Println(msg(kScriptRemoved, strings.TrimPrefix(path, l.Root)))
	_, _ = callCtl(sock, ctlReq{Op: "reload"})
	return nil
}
