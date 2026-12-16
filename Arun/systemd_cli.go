package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// systemd_cli.go —— systemd 模式的 add / rm。
//
// 两种模式的 add/rm 写的东西不同：runit 写 /etc/arun.d/<名字>/ 目录，
// systemd 模式直接写原生 .service 单元文件——同样是「复用 systemd 配置」，
// 不另起一套适配层。enable/disable 由 ctl 走 SetEnabled（symlink 管理）。

// sdAdd 生成一份 systemd 原生 service 单元并启动。服务名必须以 .service 结尾。
func sdAdd(l Layout, args []string) error {
	fs := flag.NewFlagSet("arun add", flag.ContinueOnError)
	cmdStr := fs.String("cmd", "", "要常驻的命令（必填）")
	restart := fs.String("restart", restartAlways, "always / on-failure / no")
	timeout := fs.String("timeout", "", "TERM 到 KILL 的宽限，如 10s")
	depends := fs.String("depends", "", "启动顺序参考，逗号分隔")
	envList := fs.String("env", "", "环境变量 KEY=VALUE，逗号分隔")
	userName := fs.String("user", "", "以容器里的这个账号跑（需要 arun 以 root 运行）")
	noStart := fs.Bool("no-start", false, "只写单元，不立刻启动")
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
	if !strings.HasSuffix(name, ".service") {
		return fmt.Errorf("%s", msg(kNeedUnitSuffix, name))
	}
	if !safeName(name) {
		return fmt.Errorf("%s", msg(kBadName, name))
	}
	if *cmdStr == "" {
		return fmt.Errorf("%s", msg(kNeedCmd))
	}
	switch *restart {
	case restartAlways, restartOnFailure, restartNo:
	default:
		return fmt.Errorf("%s", msg(kBadRestartValue, *restart))
	}
	if !*noStart {
		if resp, cerr := callCtl(l.ctlSockFor(ModeSystemd), ctlReq{Op: "status", Name: name}); cerr == nil && resp.OK &&
			resp.Info != nil && resp.Info.State == string(sdActive) {
			if _, rerr := callCtl(l.ctlSockFor(ModeSystemd), ctlReq{Op: "stop", Name: name}); rerr != nil {
				return rerr
			}
		}
	}
	var b strings.Builder
	b.WriteString("[Unit]\nDescription=" + strings.TrimSuffix(name, ".service") + "\n")
	if *depends != "" {
		for _, d := range strings.Split(*depends, ",") {
			if d = strings.TrimSpace(d); d != "" {
				b.WriteString("After=" + serviceNameOf(d) + "\n")
			}
		}
	}
	b.WriteString("\n[Service]\nType=simple\nExecStart=" + *cmdStr + "\n")
	b.WriteString("Restart=" + *restart + "\n")
	if *timeout != "" {
		b.WriteString("TimeoutStopSec=" + *timeout + "\n")
	}
	if *userName != "" {
		if !safeUserName(*userName) {
			return fmt.Errorf("%s", msg(kSkipBadUser, name, *userName))
		}
		if _, err := lookupUser(*userName); err != nil {
			return fmt.Errorf("%s", msg(kSkipBadUser, name, *userName))
		}
		b.WriteString("User=" + *userName + "\n")
	}
	if *envList != "" {
		for _, kv := range strings.Split(*envList, ",") {
			if kv = strings.TrimSpace(kv); kv != "" {
				b.WriteString("Environment=" + kv + "\n")
			}
		}
	}
	b.WriteString("\n[Install]\nWantedBy=multi-user.target\n")
	path := filepath.Join(l.systemdWantsDir(), name)
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		return err
	}
	fmt.Println(msg(kUnitWrote, strings.TrimPrefix(path, l.Root)))
	if *noStart {
		return nil
	}
	if resp, err := callCtl(l.ctlSockFor(ModeSystemd), ctlReq{Op: "reload"}); err == nil {
		_ = resp
		if r, err2 := callCtl(l.ctlSockFor(ModeSystemd), ctlReq{Op: "start", Name: name}); err2 == nil && r.OK {
			printTable([]Info{*r.Info})
			return nil
		}
	}
	fmt.Fprintln(os.Stderr, msg(kNoSuperviseForAdd))
	return nil
}

// sdRm 删除一个单元文件并清掉 enable 的 symlink。
func sdRm(l Layout, name string) error {
	if unitKind(name) == "" {
		return fmt.Errorf("%s", msg(kNeedUnitSuffix, name))
	}
	if !safeName(name) {
		return fmt.Errorf("%s", msg(kBadName, name))
	}
	sock := l.ctlSockFor(ModeSystemd)
	if resp, err := callCtl(sock, ctlReq{Op: "stop", Name: name}); err == nil && !resp.OK {
		fmt.Fprintln(os.Stderr, msg(kStopWhenRemoveFailed, name, resp.Error))
	}
	path := filepath.Join(l.systemdWantsDir(), name)
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	// 清掉所有 <target>.wants|requires/ 里的指向链接
	base := l.systemdWantsDir()
	if entries, err := os.ReadDir(base); err == nil {
		for _, e := range entries {
			if e.IsDir() && (strings.HasSuffix(e.Name(), ".wants") || strings.HasSuffix(e.Name(), ".requires")) {
				_ = os.Remove(filepath.Join(base, e.Name(), name))
			}
		}
	}
	fmt.Println(msg(kUnitRemoved, strings.TrimPrefix(path, l.Root)))
	_, _ = callCtl(sock, ctlReq{Op: "reload"})
	return nil
}
