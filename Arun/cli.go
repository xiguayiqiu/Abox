package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// dispatch 是命令入口。全局有 --root（测试与「给别的 rootfs 装服务」用）与
// --mode（强制 systemd / runit，默认自动判断，systemd 优先）。
func dispatch(argv []string) error {
	fs := flag.NewFlagSet("arun", flag.ContinueOnError)
	fs.Usage = func() { fmt.Fprint(os.Stderr, msg(kUsage)) }
	root := fs.String("root", "", "container root (default /)")
	mode := fs.String("mode", "", "systemd|runit (default: auto, systemd preferred)")
	jsonOut := fs.Bool("j", false, "machine-readable JSON (never localized)")
	lang := fs.String("lang", "", "UI language: zh|en (default: from ARUN_LANG/LC_ALL/LANG)")
	if err := fs.Parse(argv); err != nil {
		return err
	}
	// 容器运行时检测：被 docker/podman 装进去就跑不了 arun，直接拒绝（要求 3）。
	// 放最前：任何子命令都先过这一关，检测到就输出提示并终止执行。
	if rt, ok := detectContainerRuntime(); ok {
		refuseContainer(rt)
	}
	// `-j` 允许写在子命令后面（`arun ls -j`）：命令行手敲时那是最自然的写法，
	// 只认前面的话界面脚本 `arun ls -j` 就会静默回显表格。
	// --lang 优先于环境变量：远程排障（"你跑一下 arun --lang en ls"）比让人改环境方便。
	if v := strings.ToLower(strings.TrimSpace(*lang)); v != "" {
		_ = os.Setenv("ARUN_LANG", v)
	}
	setupLang()
	l := newLayout(*root)
	rest := pullGlobalFlags(fs.Args(), jsonOut)
	cmd := "help"
	if len(rest) > 0 {
		cmd, rest = rest[0], rest[1:]
	}
	m, err := modeFor(cmd, l, *mode)
	if err != nil {
		return err
	}
	switch cmd {
	case "init":
		return runInit(l, m)
	case "ls", "list":
		return runList(l, m, *jsonOut)
	case "start", "stop", "restart":
		return runCtl(l, m, cmd, rest, *jsonOut)
	case "status":
		return runCtl(l, m, "status", rest, *jsonOut)
	case "enable", "disable", "reload", "shutdown":
		return runCtl(l, m, cmd, rest, *jsonOut)
	case "logs":
		return runLogs(l, rest)
	case "add":
		return runAdd(l, m, rest)
	case "rm", "remove":
		return runRm(l, m, rest)
	case "install":
		return runInstall(l, rest)
	case "version", "-v", "--version":
		fmt.Println(msg(kVersionLine, VERSION))
		return nil
	case "help", "-h", "--help":
		fmt.Print(msg(kUsage))
		return nil
	default:
		return fmt.Errorf("%s", msg(kUnknownOp, cmd))
	}
}

// modeFor 按命令选模式：init 用 initMode（看盘上有什么），客户端命令用 resolveMode
// （先看正在跑的监督进程）。logs/install/version/help 与模式无关，直接回默认。
func modeFor(cmd string, l Layout, flagVal string) (Mode, error) {
	switch cmd {
	case "init":
		return initMode(l, flagVal)
	case "logs", "install", "version", "-v", "--version", "help", "-h", "--help":
		return ModeSystemd, nil
	}
	return resolveMode(l, flagVal)
}

// runInit 是常驻监督进程入口，命令名 `arun init`。由 abox 的自启带起来
// （/etc/abox.init.d/00-arun 里就一句 `exec arun init`），前台不 fork：
// 这样它活在 abox 的会话里，实例停止时被一起收掉，不会留孤儿。
// 模式由 modeFor 定好：systemd → systemd 监督器；openrc → openrc 监督器；
// runit → 原有监督器。
func runInit(l Layout, m Mode) error {
	switch m {
	case ModeSystemd:
		return runSdInit(l)
	case ModeOpenrc:
		return runOpenrcInit(l)
	}
	return runInitRunit(l)
}

// runInitRunit 是原 runit 模式的常驻监督进程。
func runInitRunit(l Layout) error {
	l.ensureRuntimeDirs()
	s := newSupervisor(l, os.Stderr)
	ln, err := s.listenCtl()
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(l.RunDir, "init.pid"),
		[]byte(fmt.Sprint(os.Getpid())), 0o644); err != nil {
		_ = ln.Close()
		return err
	}
	warn := s.Reload()
	for _, w := range warn {
		s.say(msg(kSkipPrefix, w))
	}
	go s.janitor()
	go s.rescanLoop() // 周期重扫：容器里后装的服务不用重启 arun 也会被发现
	go s.serveCtl(ln)

	sigs := make(chan os.Signal, 4)
	signal.Notify(sigs, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	s.say(msg(kSupervising, len(s.List())))
	s.StartAll()

	for sig := range sigs {
		switch sig {
		case syscall.SIGHUP:
			for _, w := range s.Reload() {
				s.say(msg(kSkipPrefix, w))
			}
			s.StartAll()
		default:
			// TERM/INT：停掉全部服务再退出。abox stop 打过来的就是这里。
			s.logf(msg(kGotSignal, sig))
			s.Shutdown()
			_ = ln.Close()
			_ = os.Remove(l.CtlSock)
			return nil
		}
	}
	return nil
}

func runList(l Layout, m Mode, jsonOut bool) error {
	resp, err := callCtl(l.ctlSockFor(m), ctlReq{Op: "list"})
	if err != nil {
		// 没跑监督进程时也要把「盘上定义了哪些」列出来，否则第一次用的人
		// 看到的是空白，分不清是没定义还是没启动
		return listFromDisk(l, m, err, jsonOut)
	}
	if !resp.OK {
		return respError(resp)
	}
	if jsonOut {
		// -j 是对象而不是裸数组：App 要能分清「没有服务定义」和「有定义但监督进程没跑」，
		// 这两种情况的处置动作完全不同。
		printJSON(struct {
			Supervising bool   `json:"supervising"`
			Services    []Info `json:"services"`
		}{true, resp.Services})
		return nil
	}
	printTable(resp.Services)
	for _, w := range resp.Warn {
		fmt.Fprintln(os.Stderr, msg(kSkipPrefix, w))
	}
	return nil
}

// listFromDisk 在监督进程不在时退化成「只读定义」，状态一律标 stopped。
// 模式不同读的盘子也不同：systemd 读单元文件，openrc 读 /etc/init.d，runit 读 /etc/arun.d。
func listFromDisk(l Layout, m Mode, dialErr error, jsonOut bool) error {
	switch m {
	case ModeSystemd:
		return listUnitsFromDisk(l, m, dialErr, jsonOut)
	case ModeOpenrc:
		return listOpenrcFromDisk(l, m, dialErr, jsonOut)
	}
	svcs, warn := loadServices(l)
	fmt.Fprintf(os.Stderr, "arun: %v\n%s\n", notRunning(l.CtlSock, dialErr), msg(kFallbackList))
	out := make([]Info, 0, len(svcs))
	for _, svc := range svcs {
		st := string(stStopped)
		if svc.Down {
			st = string(stDisabled)
		}
		out = append(out, Info{Name: svc.Name, State: st, Restart: svc.Restart,
			Depends: svc.Depends, LogPath: l.logPath(svc.Name)})
	}
	if jsonOut {
		printJSON(struct {
			Supervising bool   `json:"supervising"`
			Services    []Info `json:"services"`
		}{false, out})
		return nil
	}
	printTable(out)
	for _, w := range warn {
		fmt.Fprintln(os.Stderr, msg(kSkipPrefix, w))
	}
	return nil
}

// listUnitsFromDisk systemd 模式的盘上回退列表：没跑监督进程也把单元文件列出来。
func listUnitsFromDisk(l Layout, m Mode, dialErr error, jsonOut bool) error {
	units, warn := loadUnits(l)
	fmt.Fprintf(os.Stderr, "arun: %v\n%s\n", notRunning(l.ctlSockFor(m), dialErr), msg(kFallbackList))
	out := make([]Info, 0, len(units))
	for _, u := range units {
		i := Info{Name: u.Name, State: string(sdInactive), Restart: u.Restart,
			User: u.User, LogPath: l.logPath(u.Name), Down: !u.Enabled}
		if u.Kind == "socket" {
			i.Listen = u.Listen
		}
		out = append(out, i)
	}
	if jsonOut {
		printJSON(struct {
			Supervising bool   `json:"supervising"`
			Services    []Info `json:"services"`
		}{false, out})
		return nil
	}
	printTable(out)
	for _, w := range warn {
		fmt.Fprintln(os.Stderr, msg(kSkipPrefix, w))
	}
	return nil
}

// listOpenrcFromDisk openrc 模式的盘上回退列表：没跑监督进程也把脚本列出来。
func listOpenrcFromDisk(l Layout, m Mode, dialErr error, jsonOut bool) error {
	svcs := loadOpenrcServices(l)
	fmt.Fprintf(os.Stderr, "arun: %v\n%s\n", notRunning(l.ctlSockFor(m), dialErr), msg(kFallbackList))
	out := make([]Info, 0, len(svcs))
	for _, p := range svcs {
		out = append(out, Info{Name: p.name, State: string(stStopped), LogPath: l.logPath(p.name)})
	}
	if jsonOut {
		printJSON(struct {
			Supervising bool   `json:"supervising"`
			Services    []Info `json:"services"`
		}{false, out})
		return nil
	}
	printTable(out)
	return nil
}

// respError 把监督进程回的错误渲染成本地文案：码认得就翻译，认不得就原样出英文。
func respError(resp ctlResp) error {
	switch {
	case resp.Code != "":
		return errors.New(renderCode(resp.Code, resp.Args))
	case resp.Error != "":
		return errors.New(resp.Error)
	default:
		return errors.New(renderCode(codeNoService, nil))
	}
}

func runCtl(l Layout, m Mode, op string, args []string, jsonOut bool) error {
	name := ""
	if len(args) > 0 {
		name = strings.Join(args, " ")
	}
	if name == "" && op != "reload" && op != "shutdown" {
		return fmt.Errorf("%s", msg(kNeedServiceName, op))
	}
	sock := l.ctlSockFor(m)
	resp, err := callCtl(sock, ctlReq{Op: op, Name: name})
	if err != nil {
		return notRunning(sock, err)
	}
	for _, w := range resp.Warn {
		fmt.Fprintln(os.Stderr, msg(kSkipPrefix, w))
	}
	if !resp.OK {
		return respError(resp)
	}
	switch {
	case jsonOut && resp.Info != nil:
		printJSON(resp.Info)
	case resp.Info != nil:
		printTable([]Info{*resp.Info})
	case op == "reload", op == "shutdown":
		fmt.Println(msg(kReloadSent, op))
	case op == "enable":
		if m == ModeSystemd || m == ModeOpenrc {
			fmt.Println(msg(kEnabled, name))
		}
	case op == "disable":
		if m == ModeSystemd || m == ModeOpenrc {
			fmt.Println(msg(kDisabled, name))
		}
	}
	return nil
}

// runAdd 生成一份服务定义：systemd 模式写原生 .service 单元（默认模式），
// openrc 模式写原生初始化脚本，runit 模式写 /etc/arun.d/<名字>/ 目录。
func runAdd(l Layout, m Mode, args []string) error {
	switch m {
	case ModeSystemd:
		return sdAdd(l, args)
	case ModeOpenrc:
		return openrcAdd(l, args)
	default:
		return runAddRunit(l, args)
	}
}

// runAddRunit 生成一份 runit 风格的定义：目录 + 可执行 run + 若干可选小文件。
func runAddRunit(l Layout, args []string) error {
	fs := flag.NewFlagSet("arun add", flag.ContinueOnError)
	cmdStr := fs.String("cmd", "", "要常驻的命令（必填）")
	restart := fs.String("restart", restartAlways, "always / on-failure / no")
	timeout := fs.String("timeout", "", "TERM 到 KILL 的宽限，如 10s")
	depends := fs.String("depends", "", "启动顺序参考，逗号分隔")
	envList := fs.String("env", "", "环境变量 KEY=VALUE，逗号分隔")
	userName := fs.String("user", "", "以容器里的这个账号跑（需要 arun 以 root 运行）")
	listen := fs.String("listen", "", "按需拉起的监听地址，逗号分隔；fd: 前缀表示把 fd 交给服务")
	forward := fs.String("forward", "", "代理模式下服务真正监听的地址")
	noStart := fs.Bool("no-start", false, "只写定义，不立刻启动")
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
	if *listen != "" && *forward == "" && !strings.Contains(*listen, "fd:") {
		return fmt.Errorf("%s", msg(kForwardBad, name))
	}
	switch *restart {
	case restartAlways, restartOnFailure, restartNo:
	default:
		return fmt.Errorf("%s", msg(kBadRestartValue, *restart))
	}
	if !*noStart {
		// 已在跑就先停：add 的语义是「换掉这份定义并让它生效」，
		// 悄悄留着旧进程继续跑会让用户以为新命令已经生效了
		if resp, cerr := callCtl(l.CtlSock, ctlReq{Op: "status", Name: name}); cerr == nil && resp.OK &&
			resp.Info != nil && resp.Info.State == string(stRunning) {
			if _, rerr := callCtl(l.CtlSock, ctlReq{Op: "stop", Name: name}); rerr != nil {
				return rerr
			}
			time.Sleep(300 * time.Millisecond)
		}
	}
	dir := filepath.Join(l.DefDir, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	run := "exec " + *cmdStr + "\n"
	if err := os.WriteFile(filepath.Join(dir, "run"), []byte("#!/bin/sh\n"+run), 0o755); err != nil {
		return err
	}
	if *restart != restartAlways {
		if err := os.WriteFile(filepath.Join(dir, "restart"), []byte(*restart+"\n"), 0o644); err != nil {
			return err
		}
	} else {
		_ = os.Remove(filepath.Join(dir, "restart"))
	}
	if *timeout != "" {
		if err := os.WriteFile(filepath.Join(dir, "timeout"), []byte(*timeout+"\n"), 0o644); err != nil {
			return err
		}
	}
	if *depends != "" {
		body := strings.ReplaceAll(*depends, ",", "\n") + "\n"
		if err := os.WriteFile(filepath.Join(dir, "depends"), []byte(body), 0o644); err != nil {
			return err
		}
	}
	if *userName != "" {
		if !safeUserName(*userName) {
			return fmt.Errorf("%s", msg(kSkipBadUser, name, *userName))
		}
		if _, err := lookupUser(*userName); err != nil {
			return fmt.Errorf("%s", msg(kSkipBadUser, name, *userName))
		}
		if err := os.WriteFile(filepath.Join(dir, "user"), []byte(*userName+"\n"), 0o644); err != nil {
			return err
		}
	}
	if *listen != "" {
		body := strings.ReplaceAll(*listen, ",", "\n") + "\n"
		if err := os.WriteFile(filepath.Join(dir, "listen"), []byte(body), 0o644); err != nil {
			return err
		}
	}
	if *forward != "" {
		if err := os.WriteFile(filepath.Join(dir, "forward"), []byte(*forward+"\n"), 0o644); err != nil {
			return err
		}
	}
	if *envList != "" {
		body := strings.ReplaceAll(*envList, ",", "\n") + "\n"
		if err := os.WriteFile(filepath.Join(dir, "environment"), []byte(body), 0o644); err != nil {
			return err
		}
	}
	fmt.Println(msg(kWroteDef, strings.TrimPrefix(dir, l.Root)))
	if *noStart {
		return nil
	}
	if resp, err := callCtl(l.CtlSock, ctlReq{Op: "reload"}); err == nil {
		_ = resp
		if r, err2 := callCtl(l.CtlSock, ctlReq{Op: "start", Name: name}); err2 == nil && r.OK {
			printTable([]Info{*r.Info})
			return nil
		}
	}
	fmt.Fprintln(os.Stderr, msg(kNoSuperviseForAdd))
	return nil
}

func runRm(l Layout, m Mode, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("%s", msg(kNeedServiceName, "rm"))
	}
	switch m {
	case ModeSystemd:
		return sdRm(l, args[0])
	case ModeOpenrc:
		return openrcRm(l, args[0])
	default:
		return runRmRunit(l, args[0])
	}
}

// runRmRunit 删除一份 runit 定义。
func runRmRunit(l Layout, name string) error {
	if !safeName(name) {
		return fmt.Errorf("%s", msg(kBadName, name))
	}
	// 先让它停，再删定义：反过来会把正在跑的进程留下成孤儿
	if resp, err := callCtl(l.CtlSock, ctlReq{Op: "stop", Name: name}); err == nil && !resp.OK {
		fmt.Fprintln(os.Stderr, msg(kStopWhenRemoveFailed, name, resp.Error))
	}
	dir := filepath.Join(l.DefDir, name)
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	fmt.Println(msg(kRemovedDef, strings.TrimPrefix(dir, l.Root)))
	// 让监督进程重扫定义；成功与否都不再多说一句，状态由下一次 arun ls 自己说明
	_, _ = callCtl(l.CtlSock, ctlReq{Op: "reload"})
	return nil
}

// pullGlobalFlags 从子命令后面的参数里抠出全局开关，返回剩下的参数。
func pullGlobalFlags(args []string, jsonOut *bool) []string {
	out := make([]string, 0, len(args))
	for _, a := range args {
		switch a {
		case "-j", "--json":
			*jsonOut = true
		default:
			out = append(out, a)
		}
	}
	return out
}

// parseFirst 允许 `arun add nginx --cmd ...` 这种「位置参数夹在开关前后」的写法。
func parseFirst(fs *flag.FlagSet, args []string, name *string) (rest []string, err error) {
	// 先抠出第一个非开关 token 当服务名，剩下的交给 flag 解析
	var kept []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") && *name == "" {
			*name = a
			continue
		}
		kept = append(kept, a)
	}
	if err := fs.Parse(kept); err != nil {
		return nil, err
	}
	return fs.Args(), nil
}

const usage = `arun —— ABox 容器内的服务管理器（单二进制，无依赖）

  arun init                          常驻监督：按定义拉起全部服务、崩溃自动再拉
  arun ls [-j]                       列出服务与状态
  arun start|stop|restart <名字>     启停单个服务
  arun status <名字> [-j]            看一个服务的详情
  arun logs <名字> [-n 200] [-f]     看日志（-f 跟着输出）
  arun add <名字> --cmd '...'        写一份定义并启动
  arun rm <名字>                     停掉并删除定义
  arun enable|disable <名字>         改用不用删（建/删 down 文件）
  arun reload                        定义改了让监督进程重扫
  arun version

定义放在 /etc/arun.d/<名字>/：
  run（必需，可执行）stop down restart timeout depends environment
  完整规则见 arun help 或 Abox 的「如何管理容器里的程序」帮助页。

和 abox 的配合：容器里放 /etc/abox.init.d/00-arun，内容
  #!/bin/sh
  exec arun init
实例一就绪 abox 就把监督进程带起来；abox stop 会把它们一起收干净。
方案里的自启命令框留空不影响——定义在容器里，不在方案里。
`
