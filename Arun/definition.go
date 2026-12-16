package main

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Service 是一份服务定义，来自 /etc/arun.d/<名字>/ 里的一个目录。
//
// 约定（全部可选，缺省即可跑）：
//
//	run         必需，可执行脚本；建议第一行 shebang、用 exec 起真正的进程
//	stop        可选，停止前跑的清理脚本（如 systemctl stop 之类的等价物）
//	down        存在即停用（runit 的写法），`arun disable` 就是建这个文件
//	restart     always（默认）/ on-failure / no
//	timeout     TERM 之后到 KILL 的宽限，默认 5s，接受 5s / 1500ms / 2m
//	depends     启动顺序参考，一行一个名字；不存在的名字只告警不失败
//	environment 一行一个 KEY=VALUE，追加在基础环境之后
type Service struct {
	Name    string
	Dir     string
	Run     string
	Stop    string
	Down    bool
	Restart string
	Timeout time.Duration
	Depends []string
	Env     []string
	// User 是服务自己的运行账号（定义里的 user 文件）。容器里以 root 跑一切是现状，
	// 但只服务某个账号的守护进程本来就该掉到普通用户。
	User string
	// Listen 非空 = 按需拉起：arun 先持有这些监听，第一个连接到来才启动服务。
	Listen []string
	// Forward 是代理模式下服务真正监听的地址；listen 行都带 fd: 前缀时不需要它。
	Forward  string
	LogMaxKB int
	LogKeep  int
}

const (
	restartAlways    = "always"
	restartOnFailure = "on-failure"
	restartNo        = "no"

	defaultStopGrace = 5 * time.Second
	defaultLogMaxKB  = 512
	defaultLogKeep   = 3
)

// loadServices 扫描定义目录。第二个返回值是「被跳过的项与原因」，
// 一律写进 init 的输出而不是静默丢掉：服务没被拉起来却查不到原因，
// 是这个工具最难排查的地方。
//
// 三个来源按优先级合并：
//
//	/etc/arun.d/<名字>/    arun 自己的目录式定义（现有行为，优先）
//	/etc/sv、/etc/service  原生 runit 服务目录（Void / Debian 的 runit 约定，
//	                       只有 run 文件，down / conf / timeout 一并认）
//
// 同名定义以 /etc/arun.d 的为准，不会重复列出。
func loadServices(l Layout) ([]Service, []string) {
	seen := make(map[string]bool, 16)
	var out []Service
	var warn []string
	scan := func(dir string) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue // 散落的文件多半是编辑器留下的，不值得逐条刷屏
			}
			name := e.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			if seen[name] {
				continue
			}
			if !safeName(name) {
				warn = append(warn, msg(kSkipBadName, name))
				continue
			}
			dir := filepath.Join(dir, name)
			svc, problem := readService(l, name, dir)
			if problem != "" {
				warn = append(warn, problem)
				continue
			}
			seen[name] = true
			out = append(out, svc)
		}
	}
	scan(l.DefDir) // /etc/arun.d（arun 自己的定义）
	for _, sv := range l.runitSvDirs() {
		scan(sv) // /etc/sv、/etc/service（原生 runit）
	}
	return out, warn
}

func readService(l Layout, name, dir string) (Service, string) {
	svc := Service{
		Name:     name,
		Dir:      dir,
		Run:      filepath.Join(dir, "run"),
		Restart:  restartAlways,
		Timeout:  defaultStopGrace,
		LogMaxKB: defaultLogMaxKB,
		LogKeep:  defaultLogKeep,
	}
	st, err := os.Stat(svc.Run)
	if err != nil || st.IsDir() {
		return svc, msg(kSkipNoRun, name)
	}
	if st.Mode()&0o111 == 0 {
		return svc, msg(kSkipNoExec, name)
	}
	if _, err := os.Stat(filepath.Join(dir, "down")); err == nil {
		svc.Down = true
	}
	if stop, err := os.Stat(filepath.Join(dir, "stop")); err == nil && !stop.IsDir() {
		svc.Stop = filepath.Join(dir, "stop")
	}
	if v := readSmall(filepath.Join(dir, "restart")); v != "" {
		switch v {
		case restartAlways, restartOnFailure, restartNo:
			svc.Restart = v
		default:
			return svc, msg(kSkipBadRestart, name, v)
		}
	}
	if v := readSmall(filepath.Join(dir, "timeout")); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			return svc, msg(kSkipBadTimeout, name, v)
		}
		svc.Timeout = d
	}
	if v := readSmall(filepath.Join(dir, "log")); v != "" {
		// 一行 "大小KB 保留份数"，只写大小也行
		fields := strings.Fields(v)
		if n, err := strconv.Atoi(fields[0]); err == nil && n > 0 {
			svc.LogMaxKB = n
		}
		if len(fields) > 1 {
			if n, err := strconv.Atoi(fields[1]); err == nil && n >= 0 {
				svc.LogKeep = n
			}
		}
	}
	svc.User = readSmall(filepath.Join(dir, "user"))
	if svc.User != "" && !safeUserName(svc.User) {
		return svc, msg(kSkipBadUser, name, svc.User)
	}
	svc.Listen = readLines(filepath.Join(dir, "listen"))
	svc.Forward = readSmall(filepath.Join(dir, "forward"))
	if len(svc.Listen) > 0 && svc.Forward == "" && !hasFdPrefix(svc.Listen) {
		return svc, msg(kForwardBad, name)
	}
	svc.Depends = readLines(filepath.Join(dir, "depends"))
	svc.Env = readLines(filepath.Join(dir, "environment"))
	if len(svc.Env) == 0 {
		// 原生 runit 用 conf 文件（一行一个 KEY=VALUE）表达环境变量，
		// /etc/arun.d 用 environment——两种都认，映射到同一个字段
		svc.Env = readLines(filepath.Join(dir, "conf"))
	}
	return svc, ""
}

// readSmall 读一个只有几个字节的小文件并去空白；读不到返回空串（可选文件）
func readSmall(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// readLines 按行读，跳过空行与 # 注释
func readLines(path string) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out = append(out, line)
	}
	return out
}

// orderServices 按 depends 排启动顺序。
//
// 只当参考，不当契约：依赖的服务不存在或本身起不来，不挡被依赖者启动——
// 容器里少一个包是常态，为此卡死整排服务只会让人以为 arun 坏了。
// 成环时按定义顺序原样保留并告警。
func orderServices(svcs []Service) (ordered []Service, warn []string) {
	byName := make(map[string]Service, len(svcs))
	for _, s := range svcs {
		byName[s.Name] = s
	}
	seen := make(map[string]int) // 0 未访问 1 在栈上 2 完成
	var visit func(name string, stack []string)
	out := make([]Service, 0, len(svcs))

	visit = func(name string, stack []string) {
		switch seen[name] {
		case 1:
			warn = append(warn, msg(kWarnCycle, strings.Join(append(stack, name), " -> ")))
			return
		case 2:
			return
		}
		seen[name] = 1
		s, ok := byName[name]
		if !ok {
			seen[name] = 2
			return
		}
		for _, dep := range s.Depends {
			if _, ok := byName[dep]; !ok {
				warn = append(warn, msg(kWarnMissingDep, name, dep))
				continue
			}
			visit(dep, append(stack, name))
		}
		seen[name] = 2
		out = append(out, s)
	}
	for _, s := range svcs {
		visit(s.Name, nil)
	}
	return out, warn
}

// hasFdPrefix 判断 listen 里是不是全部带 fd: 前缀（fd 交接模式）。
// 混着写不算 fd 模式：一部分连接交给服务 accept、一部分由 arun 代理，
// 同一个端口两种行为是最难复现的 bug。
func hasFdPrefix(lines []string) bool {
	if len(lines) == 0 {
		return false
	}
	for _, l := range lines {
		if !strings.HasPrefix(strings.TrimSpace(l), "fd:") {
			return false
		}
	}
	return true
}
