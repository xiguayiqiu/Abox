package main

import (
	"fmt"
	"os"
	"strings"
)

// i18n.go —— arun 的界面语言。
//
// 三条规矩，都是容器工具特有的：
//
//  1. 语言从环境变量认（ARUN_LANG > LC_ALL > LC_MESSAGES > LANGUAGE > LANG），
//     容器里没有 Android 那套 per-app locale，LANG 是唯一的真相。ab 已把宿主的 LANG
//     透传进会话环境（见 baseEnv），所以容器里的中文/英文跟宿主一致。
//     C/POSIX 系列（含 C.UTF-8）是无翻译 locale，按 POSIX 语义出英文：容器默认
//     locale 就是它，App 终端兜底的 LANG 也是它，不这么认的话英文容器永远出中文。
//  2. **`-j` 的输出永远不含译文**：状态值、字段名、JSON 一律英文常量。
//     App 与脚本消费的是它，本地化一改就把界面打挂是不负责任的。
//  3. **写进服务日志文件的行永远是英文**（`[arun …] starting/exited/…`）：
//     日志会被不同语言的终端回看，也会被 grep/告警脚本匹配；
//     把译文落盘等于把日志格式绑死在某个 locale 上。

// 语言代码。zh 是源语言（注释与代码里的原文就是中文），en 是翻译。
const (
	langZh = "zh"
	langEn = "en"
)

// curLang 是本次进程使用的语言，由 setupLang 在入口设一次；未设置时按源语言处理。
var curLang = langZh

// msgKey 的取值集合：代码里只出现常量，翻译表缺哪个 key 由测试兜住。
const (
	kUsage = iota
	kTableHeader
	kNoDefs
	kVersionLine
	kNotRunning
	kFallbackList
	kSkipNoRun
	kSkipNoExec
	kSkipDownNote
	kSkipBadRestart
	kSkipBadTimeout
	kSkipBadName
	kWarnCycle
	kWarnMissingDep
	kStartOK
	kCrashRetry
	kExitedNoRetry
	kStoppedBy
	kStopScriptFailed
	kSupervising
	kGotSignal
	kNewService
	kNoService
	kUnitSuggest
	kAlreadySupervising
	kNeedServiceName
	kNeedAddName
	kNeedCmd
	kBadName
	kBadRestartValue
	kWroteDef
	kNoSuperviseForAdd
	kRemovedDef
	kStopWhenRemoveFailed
	kNoLogYet
	kUnknownOp
	kFlagErr
	kSupStopFailed
	kReloadSent
	kSkipPrefix
	kBackoffUp
	kWaiting
	kActivated
	kListenBad
	kForwardBad
	kListenFail
	kNeedRootUser
	kProxyFail
	kProxyNoTarget
	kSkipBadUser
	kStateButDisabled
	kInstallNoSelf
	kInstallAlready
	kInstallOK
	kInstallLayout
	kInstallMigrate
	kInstallPerm
	kInstallFail

	// systemd 模式
	kBadMode
	kSdSupervising
	kForkingNote
	kTimerScheduled
	kTimerFired
	kSdSocketWaiting
	kUnitWrote
	kUnitRemoved
	kNeedUnitSuffix
	kEnabled
	kDisabled

	// openrc 模式
	kOpenrcSupervising
	kScriptWrote
	kScriptRemoved
)

// catalog 是每个 key 的两种语言文案。值里的 %s/%d 由调用方喂参数。
var catalog = map[int][2]string{
	kUsage: {usageZh, usageEn},
	kTableHeader: {
		"名字\t状态\tPID\t在线\t退出\t上次\t重启\t用户\t监听\t日志",
		"NAME\tSTATE\tPID\tUP\tEXITS\tLAST\tRESTART\tUSER\tLISTEN\tLOG",
	},
	kNoDefs:           {"没有服务定义", "no service definitions"},
	kVersionLine:      {"arun version %s", "arun version %s"},
	kNotRunning:       {"监督进程没在跑（%s）", "no supervisor running (%s)"},
	kFallbackList:     {"按定义列出：", "listing definitions:"},
	kSkipNoRun:        {"%s：没有 run", "%s: no run file"},
	kSkipNoExec:       {"%s：run 不可执行", "%s: run is not executable"},
	kSkipDownNote:     {"%s 已停用", "%s is disabled"},
	kSkipBadRestart:   {"%s：restart 值不对 %q", "%s: bad restart %q"},
	kSkipBadTimeout:   {"%s：timeout 值不对 %q", "%s: bad timeout %q"},
	kSkipBadName:      {"%s：名字不合法", "%s: invalid name"},
	kSkipBadUser:      {"%s：用户 %q 不存在", "%s: no such user %q"},
	kStateButDisabled: {"已停用但被手动启动", "disabled but started manually"},
	kWarnCycle:        {"depends 成环 %s", "dependency cycle %s"},
	kWarnMissingDep:   {"%s 依赖的 %s 不存在", "%s depends on missing %s"},
	kStartOK:          {"%s pid=%d", "%s pid=%d"},
	kCrashRetry:       {"%s code=%d%s，%s 后再拉", "%s code=%d%s, retry in %s"},
	kExitedNoRetry:    {"%s code=%d（restart=%s）", "%s code=%d (restart=%s)"},
	kStoppedBy:        {"%s 已停止", "%s stopped"},
	kStopScriptFailed: {"%s 的 stop 脚本失败 %v", "%s stop script failed %v"},
	kSupervising:      {"监督 %d 个服务", "supervising %d service(s)"},
	kGotSignal:        {"收到 %s，停止全部", "received %s, stopping all"},
	kNewService:       {"检测到新增服务 %s", "detected new service %s"},
	kNoService:        {"没有服务 %q", "no service %q"},
	kUnitSuggest:      {"没有单元 %q；相近：%s", "no unit %q; did you mean: %s"},
	kAlreadySupervising: {
		"已有 arun init 在跑（%s）", "arun init is already running (%s)",
	},
	kNeedServiceName:      {"arun %s 需要服务名", "arun %s needs a service name"},
	kNeedAddName:          {"arun add 需要服务名", "arun add needs a service name"},
	kNeedCmd:              {"--cmd 不能为空", "--cmd is required"},
	kBadName:              {"服务名 %q 不合法", "invalid service name %q"},
	kBadRestartValue:      {"restart 只认 always / on-failure / no，收到 %q", "restart must be always / on-failure / no, got %q"},
	kWroteDef:             {"已写入 %s", "wrote %s"},
	kNoSuperviseForAdd:    {"监督进程没在跑", "no supervisor running"},
	kRemovedDef:           {"已删除定义 %s", "removed definition %s"},
	kStopWhenRemoveFailed: {"停止 %s 时：%s", "while stopping %s: %s"},
	kNoLogYet:             {"没有 %s 的日志", "no log for %s"},
	kUnknownOp:            {"不认识的操作 %q", "unknown command %q"},
	kFlagErr:              {"指令格式不对: %s", "bad request format: %s"},
	kSupStopFailed:        {"%s 停止失败: %v", "%s failed to stop: %v"},
	kReloadSent:           {"%s 已下发", "%s sent"},
	kSkipPrefix:           {"%s", "%s"},
	kBackoffUp:            {"%s 后重试", "retry in %s"},

	// socket 激活
	kWaiting:       {"等待激活", "waiting"},
	kActivated:     {"%s 被 %s 激活", "%s activated by %s"},
	kListenBad:     {"%s：监听地址看不懂 %q", "%s: cannot read listen address %q"},
	kForwardBad:    {"%s：代理模式要 forward，或给 listen 行加 fd: 前缀", "%s: proxy mode needs forward, or prefix the listen line with fd:"},
	kListenFail:    {"%s：监听 %s 起不来: %v", "%s: cannot listen on %s: %v"},
	kNeedRootUser:  {"%s：换到用户 %s 需要 root，当前 uid=%d", "%s: switching to %s needs root, current uid=%d"},
	kProxyFail:     {"%s 转发失败: %v", "%s proxy failed: %v"},
	kProxyNoTarget: {"%s：连不上 forward %s", "%s: cannot reach forward %s"},

	// arun install：不开 App、只用命令行的用户靠它补齐容器布局
	kInstallNoSelf:  {"读不到自己的可执行文件", "cannot locate own executable"},
	kInstallAlready: {"已装好 %s（%s），跳过二进制；加 --force 可强制覆盖", "already %s (%s), binary skipped; use --force to overwrite"},
	kInstallOK:      {"已装入 arun %s 到 %s", "installed arun %s to %s"},
	kInstallLayout:  {"目录结构已就绪：%s", "layout ready: %s"},
	kInstallMigrate: {"自启脚本 %s 已从旧的 supervise 写法迁移", "migrated init script %s from the old supervise form"},
	kInstallPerm:    {"没有写权限（安装需要 root）", "permission denied (install needs root)"},
	kInstallFail:    {"安装失败: %v", "install failed: %v"},

	// systemd 模式
	kBadMode: {
		"mode 只认 systemd / runit，收到 %q",
		"mode must be systemd or runit, got %q",
	},
	kSdSupervising: {"systemd 模式监督 %d 个单元", "systemd mode supervising %d unit(s)"},
	kForkingNote: {
		"%s：Type=forking，按 PIDFile / 进程组监督",
		"%s: Type=forking, supervising by PIDFile / process group",
	},
	kTimerScheduled: {"定时器 %s：下次触发 %s", "timer %s: next trigger %s"},
	kTimerFired:     {"定时器 %s 触发 %s", "timer %s fired %s"},
	kSdSocketWaiting: {
		"%s：等待激活（监听 %s）",
		"%s: waiting for activation (listening on %s)",
	},
	kUnitWrote:   {"已写入单元 %s", "wrote unit %s"},
	kUnitRemoved: {"已删除单元 %s", "removed unit %s"},
	kNeedUnitSuffix: {
		"systemd 模式的单元名要以 .service / .socket / .timer 结尾（收到 %q）",
		"systemd mode unit names must end in .service / .socket / .timer (got %q)",
	},
	kEnabled:  {"已启用 %s", "enabled %s"},
	kDisabled: {"已禁用 %s", "disabled %s"},

	// openrc 模式
	kOpenrcSupervising: {"openrc 模式就绪，%d 个服务", "openrc mode ready, %d service(s)"},
	kScriptWrote:       {"已写入初始化脚本 %s", "wrote init script %s"},
	kScriptRemoved:     {"已删除初始化脚本 %s", "removed init script %s"},
}

// setupLang 按环境变量认语言，并返回选中的代码。未知语言回落到源语言（中文）。
func setupLang() string {
	for _, key := range []string{"ARUN_LANG", "LC_ALL", "LC_MESSAGES", "LANGUAGE", "LANG"} {
		v := strings.TrimSpace(os.Getenv(key))
		if v == "" {
			continue
		}
		low := strings.ToLower(v)
		switch {
		case low == "c" || low == "posix" || strings.HasPrefix(low, "c.") || strings.HasPrefix(low, "posix."):
			// C / POSIX 系列（含 C.UTF-8）是无翻译 locale：POSIX 规定 C locale 的
			// 消息就是英文。容器默认就是它——Debian/Ubuntu 的 /etc/default/locale
			// 常写成 C.UTF-8，App 终端会话兜底的 LANG 也是 C.UTF-8——按容器环境
			// 该出英文，退回源语言中文反而像「语言写死了」。ARUN_LANG=zh 仍可显式压回。
			curLang = langEn
		case strings.HasPrefix(low, "en"):
			curLang = langEn
		case strings.HasPrefix(low, "zh"):
			curLang = langZh
		default:
			continue // 别的语言 arun 没有译文，继续看下一级变量
		}
		return curLang
	}
	// 完全没有可用 locale 时（容器里 `env -i` 起的就是这样）用源语言，
	// 而不是赌用户看得懂英文：这个项目的人和文档都是中文。
	// 显式设回去：不依赖进程启动时的初始值，避免上一次调用留下的语言泄漏进来。
	curLang = langZh
	return curLang
}

// msg 取当前语言的文案。缺 key 时把 key 原样吐出来——比 panic 或回英文更好查，
// 一眼就能看出是翻译表漏了。
func msg(key int, args ...any) string {
	pair, ok := catalog[key]
	if !ok {
		return fmt.Sprintf("arun:i18n-missing-%d", key)
	}
	text := pair[0]
	if curLang == langEn {
		text = pair[1]
	}
	if len(args) == 0 {
		return text
	}
	return fmt.Sprintf(text, args...)
}

// 帮助只列命令与开关，一句解释都不写：为什么这么分工、定义怎么写、日志在哪，
// 全在 Arun/README.md 与 Abox 的帮助页里，命令行里重复一遍只会让人更不想读完。
const usageZh = `arun —— 容器内的服务管理器（systemd / openrc / runit 三模式）

  arun init                        常驻监督（自动选模式：systemd → openrc → runit）
  arun ls [-j]                     服务与状态
  arun start|stop|restart <名字>
  arun status <名字> [-j]
  arun logs <名字> [-n 200] [-f]
  arun add <名字> --cmd '...' [--user 名] [--listen 地址] [--forward 地址]
                              [--restart always|on-failure|no] [--timeout 10s]
                              [--depends a,b] [--env K=V] [--no-start]
  arun rm <名字>
  arun enable|disable <名字>
  arun reload
  arun install [--force]           把自己装进当前容器：/usr/local/bin/arun、
                                   目录结构与 /etc/abox.init.d/00-arun 自启脚本
                                   （不开 App、只用 abox 命令行时用这条补齐布局）
  arun version

  --root 目录   容器根目录（默认 /）
  --mode 模式   systemd | openrc | runit（默认自动判断，systemd 优先）
  -j            JSON 输出（字段与状态值恒为英文）
  --lang zh|en  界面语言（默认按 ARUN_LANG / LC_ALL / LANG）

  systemd 模式读 /etc/systemd/system 与 /usr/lib/systemd/system 的原生单元文件
  （.service / .socket / .timer），行为对齐 systemctl。
  openrc 模式读 /etc/init.d/<名字> 的原生初始化脚本，行为对齐 rc-service。
  runit 模式读 /etc/arun.d/<名字>/，外加原生 runit 的 /etc/sv 与 /etc/service。

  说明见 Arun/README.md 与 Abox 帮助页的「如何管理容器里的程序」。
`

const usageEn = `arun —— service manager for containers (systemd / openrc / runit modes)

  arun init                        supervise forever (auto mode: systemd -> openrc -> runit)
  arun ls [-j]                     list services and states
  arun start|stop|restart <name>
  arun status <name> [-j]
  arun logs <name> [-n 200] [-f]
  arun add <name> --cmd '...' [--user NAME] [--listen ADDR] [--forward ADDR]
                              [--restart always|on-failure|no] [--timeout 10s]
                              [--depends a,b] [--env K=V] [--no-start]
  arun rm <name>
  arun enable|disable <name>
  arun reload
  arun install [--force]           install arun into this container: /usr/local/bin/arun,
                                   the directory layout and the /etc/abox.init.d/00-arun
                                   autostart script (for CLI-only users without the App)
  arun version

  --root DIR       container root (default /)
  --mode MODE      systemd | openrc | runit (default: auto, systemd preferred)
  -j               JSON output (field and state values are always English)
  --lang zh|en     UI language (otherwise ARUN_LANG / LC_ALL / LANG)

  systemd mode reads native unit files from /etc/systemd/system and
  /usr/lib/systemd/system (.service / .socket / .timer), behaving like systemctl.
  openrc mode reads native init scripts from /etc/init.d/<name>, like rc-service.
  runit mode reads /etc/arun.d/<name>/ plus native runit /etc/sv and /etc/service.

  See Arun/README.md and the Abox help page for the details.
`

// stateNames 把人看的状态词翻出来。JSON 里永远用左边的英文键。
var stateNames = map[string][2]string{
	string(stRunning):  {"运行中", "running"},
	string(stBackoff):  {"退避中", "backing off"},
	string(stStopped):  {"已停止", "stopped"},
	string(stDisabled): {"已停用", "disabled"},
	string(stFailed):   {"起不来", "failed to start"},
	// systemd 模式的状态（failed/waiting 与 runit 共用同一字符串，见上）
	string(sdActive):     {"运行中", "active"},
	string(sdInactive):   {"已停止", "inactive"},
	string(sdActivating): {"启动中", "activating"},
}

// stateText 渲染一个状态；认不出来的原样返回（宁可露出内部值也不编一个）
func stateTextOf(state string) string {
	pair, ok := stateNames[state]
	if !ok {
		return state
	}
	if curLang == langEn {
		return pair[1]
	}
	return pair[0]
}
