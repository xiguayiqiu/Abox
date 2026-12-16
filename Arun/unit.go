package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// unit.go —— systemd 单元文件（.service / .socket / .timer）的原生解析器。
//
// arun 的 systemd 模式直接读 systemd 的单元文件，不做转换、不翻译成 runit 脚本：
// 这份配置要能跟着 rootfs 打包、能手写、能被发行版生成，换一层皮就全破坏了。
// 解析覆盖三个核心单元类型（要求 4 的目标）：
//
//	.service  进程型服务：ExecStart / Type / Restart / User / Environment / TimeoutStopSec ...
//	.socket   按需拉起：ListenStream 等，连接到来才拉起配套的 .service（fd 交接）
//	.timer    定时拉起：OnCalendar / OnBootSec / OnUnitActiveSec，到点拉起配套的 .service
//
// 只实现 ABox 容器里用得上的字段子集；不认识的字段静默忽略（systemd 也是这样——
// 多余的键不会让整个单元报废）。

// Unit 是一份解析好的 systemd 单元。
type Unit struct {
	Name string // "nginx.service"
	Kind string // "service" | "socket" | "timer"
	Path string // 单元文件实际路径（enable 的 symlink 指到这里）
	Desc string

	After    []string
	Requires []string
	Wants    []string
	Before   []string

	// [Service]
	ServiceType          string
	ExecStart            string
	ExecStartPre         []string
	ExecStartPost        []string
	ExecStop             string
	ExecReload           string
	Restart              string
	RestartSec           time.Duration
	TimeoutStopSec       time.Duration
	User                 string
	Group                string
	Environment          []string
	EnvironmentFiles     []string
	WorkingDirectory     string
	PIDFile              string
	KillMode             string
	RemainAfterExit      bool
	RuntimeDirectory     string // /run 下要建的状态目录，如 sshd → /run/sshd
	RuntimeDirectoryMode string // 默认 0755

	// [Socket]
	Listen []string
	Accept bool

	// [Timer]
	OnCalendar      []string
	OnBootSec       time.Duration
	OnActiveSec     time.Duration
	OnStartupSec    time.Duration
	OnUnitActiveSec time.Duration
	TimerUnit       string
	Persistent      bool

	// [Install]
	WantedBy   []string
	RequiredBy []string

	// Enabled 表示 /etc/systemd/system/<target>.wants|requires/ 里有指向它的链接
	Enabled bool
}

// systemd 的默认值：与真实 systemd 保持一致，unit 文件里不写就按这些算。
const (
	sdTypeDefault        = "simple"
	sdRestartDefault     = "no"
	sdRestartSecDefault  = 100 * time.Millisecond
	sdTimeoutStopDefault = 90 * time.Second
	sdKillModeDefault    = "control-group"
	sdInfinity           = 365 * 24 * time.Hour
)

// parseUnitFile 读并解析一个单元文件。unitName 形如 "nginx.service"。
func parseUnitFile(l Layout, unitName, path string) (*Unit, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	kind := unitKind(unitName)
	if kind == "" {
		return nil, fmt.Errorf("unknown unit type: %q", unitName)
	}
	u := &Unit{
		Name: unitName, Kind: kind, Path: path,
		ServiceType: sdTypeDefault, Restart: sdRestartDefault,
		RestartSec: sdRestartSecDefault, TimeoutStopSec: sdTimeoutStopDefault,
		KillMode: sdKillModeDefault,
	}
	// 软链（用户把 /usr/lib 的单元链到 /etc）要解析出真实落点，enable 时 symlink 才能指对地方
	if real, rerr := filepath.EvalSymlinks(path); rerr == nil {
		u.Path = real
	}
	kvs, err := scanUnitLines(f)
	if err != nil {
		return nil, err
	}
	for _, kv := range kvs {
		applyUnitKV(u, kv.section, kv.key, kv.value)
	}
	return u, nil
}

type unitKV struct{ section, key, value string }

// scanUnitLines 把单元文件拆成 (section,key,value) 行，处理续行、注释与多值追加。
// systemd 语法：`#`/`;` 行注释、末尾 `\` 续行（反斜杠本身被吃掉）、key 可重复出现。
func scanUnitLines(f *os.File) ([]unitKV, error) {
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4<<20)
	var out []unitKV
	section := ""
	pending := "" // 续行累积
	pendingOn := false
	for sc.Scan() {
		raw := sc.Text()
		if pendingOn {
			pending += raw
		} else {
			pending = raw
		}
		pendingOn = false
		if hasContinuation(pending) {
			pending = strings.TrimSuffix(pending, "\\") // 续行符本身不进值
			pendingOn = true
			continue
		}
		line := strings.TrimSpace(pending)
		pending = ""
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			if !strings.HasSuffix(line, "]") {
				return nil, fmt.Errorf("bad section header %q", line)
			}
			section = strings.TrimSpace(line[1 : len(line)-1])
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("line without '=': %q", line)
		}
		out = append(out, unitKV{section, strings.TrimSpace(k), unquoteValue(v)})
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// hasContinuation 判断行尾是否带未转义的续行反斜杠。
func hasContinuation(line string) bool {
	n := 0
	for i := len(line) - 1; i >= 0 && line[i] == '\\'; i-- {
		n++
	}
	return n%2 == 1
}

// unquoteValue 去掉值两侧成对的引号；systemd 里引号内内容原样保留。
func unquoteValue(v string) string {
	t := strings.TrimSpace(v)
	if len(t) >= 2 {
		if (t[0] == '"' && t[len(t)-1] == '"') || (t[0] == '\'' && t[len(t)-1] == '\'') {
			return t[1 : len(t)-1]
		}
	}
	return t
}

// applyUnitKV 把一行键值按所在的 section 写进单元。
func applyUnitKV(u *Unit, section, key, value string) {
	switch section {
	case "Unit":
		switch key {
		case "Description":
			u.Desc = value
		case "After":
			u.After = append(u.After, value)
		case "Before":
			u.Before = append(u.Before, value)
		case "Requires":
			u.Requires = append(u.Requires, value)
		case "Wants":
			u.Wants = append(u.Wants, value)
		}
	case "Service":
		switch key {
		case "Type":
			u.ServiceType = value
		case "ExecStart":
			if u.ExecStart == "" {
				u.ExecStart = expandSpecifiers(stripNegatePrefix(value), u)
			}
		case "ExecStartPre":
			u.ExecStartPre = append(u.ExecStartPre, expandSpecifiers(stripNegatePrefix(value), u))
		case "ExecStartPost":
			u.ExecStartPost = append(u.ExecStartPost, expandSpecifiers(stripNegatePrefix(value), u))
		case "ExecStop":
			u.ExecStop = expandSpecifiers(stripNegatePrefix(value), u)
		case "ExecReload":
			u.ExecReload = expandSpecifiers(stripNegatePrefix(value), u)
		case "Restart":
			u.Restart = value
		case "RestartSec":
			u.RestartSec = sdDuration(value, sdRestartSecDefault)
		case "TimeoutStopSec":
			u.TimeoutStopSec = sdDuration(value, sdTimeoutStopDefault)
		case "User":
			u.User = value
		case "Group":
			u.Group = value
		case "Environment":
			// systemd 允许一行里空格分隔多个 KEY=VALUE
			u.Environment = append(u.Environment, strings.Fields(value)...)
		case "EnvironmentFile":
			// 「-」前缀 = 文件不存在不报错（systemd 语义），路径本身剥掉它
			u.EnvironmentFiles = append(u.EnvironmentFiles, stripNegatePrefix(value))
		case "WorkingDirectory":
			u.WorkingDirectory = value
		case "PIDFile":
			u.PIDFile = value
		case "KillMode":
			u.KillMode = value
		case "RemainAfterExit":
			u.RemainAfterExit = sdBool(value)
		case "RuntimeDirectory":
			u.RuntimeDirectory = value
		case "RuntimeDirectoryMode":
			u.RuntimeDirectoryMode = value
		}
	case "Socket":
		switch key {
		case "ListenStream", "ListenDatagram", "ListenSequentialPacket":
			u.Listen = append(u.Listen, value)
		case "Accept":
			u.Accept = sdBool(value)
		}
	case "Timer":
		switch key {
		case "OnCalendar":
			u.OnCalendar = append(u.OnCalendar, value)
		case "OnBootSec":
			u.OnBootSec = sdDuration(value, 0)
		case "OnActiveSec":
			u.OnActiveSec = sdDuration(value, 0)
		case "OnStartupSec":
			u.OnStartupSec = sdDuration(value, 0)
		case "OnUnitActiveSec":
			u.OnUnitActiveSec = sdDuration(value, 0)
		case "Unit":
			u.TimerUnit = value
		case "Persistent":
			u.Persistent = sdBool(value)
		}
	case "Install":
		switch key {
		case "WantedBy":
			u.WantedBy = append(u.WantedBy, value)
		case "RequiredBy":
			u.RequiredBy = append(u.RequiredBy, value)
		}
	}
}

// expandSpecifiers 展开 systemd 的 % 占位符（常用子集）。
// %n 单元全名、%p 去掉类型后缀的名字、%i 实例名（模板实例才有，模板本身为空）、
// %% 转义自身。
func expandSpecifiers(s string, u *Unit) string {
	repl := strings.NewReplacer(
		"%%", "%",
		"%n", u.Name,
		"%p", strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(u.Name, ".service"), ".socket"), ".timer"),
	)
	out := repl.Replace(s)
	out = strings.ReplaceAll(out, "%i", instanceOf(u.Name))
	return out
}

// stripNegatePrefix 剥掉 systemd 的「-」前缀。
//
// ExecStart=-/usr/sbin/sshd、EnvironmentFile=-/etc/default/ssh 这类行首的
// 单个「-」表示「命令失败不致命 / 文件不存在不报错」，不是路径的一部分。
// 不剥掉的话 exec 会把「-/usr/sbin/sshd」整个当可执行文件名去 fork，直接 no such file。
// 只在整条命令的最前面剥一次：中间参数里的「-」是普通参数，不能动。
func stripNegatePrefix(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "-") && !strings.HasPrefix(s, "--") {
		return strings.TrimPrefix(s, "-")
	}
	return s
}

// instanceOf 从单元名里取模板实例名：
//
//	"sshd@.service"    → ""（模板本身，无实例）
//	"sshd@main.service" → "main"
//
// 非模板单元也返回空串。
func instanceOf(name string) string {
	at := strings.Index(name, "@")
	if at < 0 {
		return ""
	}
	rest := strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(name[at+1:], ".service"), ".socket"), ".timer")
	return rest
}

// sdDuration 解析 systemd 的时间写法：接受 Go 的 ParseDuration 语法，
// 并兼容 systemd 的 min/sec/infinity 别名。
func sdDuration(s string, def time.Duration) time.Duration {
	t := strings.TrimSpace(s)
	if t == "" {
		return def
	}
	if t == "infinity" {
		return sdInfinity
	}
	t = strings.ReplaceAll(t, "min", "m")
	t = strings.ReplaceAll(t, "sec", "s")
	t = strings.ReplaceAll(t, "msec", "ms")
	t = strings.ReplaceAll(t, "usec", "us")
	t = strings.ReplaceAll(t, "nsec", "ns")
	if d, err := time.ParseDuration(t); err == nil {
		return d
	}
	// systemd 允许裸数字（单位缺省为秒）："3" = 3 秒
	if n, err := strconv.Atoi(t); err == nil {
		return time.Duration(n) * time.Second
	}
	return def
}

// sdBool 解析 systemd 的布尔写法。
func sdBool(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "yes", "true", "on", "1":
		return true
	}
	return false
}

// splitSystemdArgs 按 systemd 规则拆 ExecStart 的命令行：单/双引号分组、
// 反斜杠转义，引号内保留空格。
func splitSystemdArgs(s string) []string {
	var out []string
	var cur strings.Builder
	var quote rune
	i := 0
	for i < len(s) {
		c := rune(s[i])
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			} else if c == '\\' && quote == '"' && i+1 < len(s) {
				i++
				cur.WriteRune(rune(s[i]))
			} else {
				cur.WriteRune(c)
			}
		case c == '\'' || c == '"':
			quote = c
		case c == '\\' && i+1 < len(s):
			i++
			cur.WriteRune(rune(s[i]))
		case c == ' ' || c == '\t':
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(c)
		}
		i++
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

// expandExecArgs 在拆好的参数上做 systemd 的环境变量展开。
//
// systemd 的 Exec* 里 `$VAR` / `${VAR}` 取自服务环境：未定义或为空时整个参数
// 删掉（不是传空串）。sshd 的 ExecStart 带 `$SSHD_OPTS`，SSHD_OPTS 默认空，
// 不删的话 sshd 会把字面 "$SSHD_OPTS" 当多余参数拒掉（Extra argument）。
// 展开发生在拆参之后，避免变量值里的空格被再次拆开（与 systemd 行为一致）。
func expandExecArgs(args []string, env []string) []string {
	lookup := func(name string) (string, bool) {
		for _, kv := range env {
			if k, v, ok := strings.Cut(kv, "="); ok && k == name {
				return v, true
			}
		}
		return "", false
	}
	expand := func(s string) string {
		var b strings.Builder
		for i := 0; i < len(s); i++ {
			if s[i] != '$' || i+1 >= len(s) {
				b.WriteByte(s[i])
				continue
			}
			j := i + 1
			if s[j] == '{' {
				end := strings.IndexByte(s[j:], '}')
				if end < 0 {
					b.WriteString(s[i:])
					return b.String()
				}
				name := s[j+1 : j+end]
				if v, ok := lookup(name); ok {
					b.WriteString(v)
				}
				i = j + end
				continue
			}
			if s[j] == '$' { // $$ 转义为字面 $
				b.WriteByte('$')
				i = j
				continue
			}
			k := j
			for k < len(s) && (s[k] >= 'a' && s[k] <= 'z' || s[k] >= 'A' && s[k] <= 'Z' || s[k] >= '0' && s[k] <= '9' || s[k] == '_') {
				k++
			}
			if k == j {
				b.WriteByte('$')
				continue
			}
			name := s[j:k]
			if v, ok := lookup(name); ok {
				b.WriteString(v)
			}
			i = k - 1
		}
		return b.String()
	}
	out := make([]string, 0, len(args))
	for _, a := range args {
		if !strings.Contains(a, "$") {
			out = append(out, a)
			continue
		}
		// 展开后为空（变量未定义或值为空）→ 整参数删掉，与 systemd 一致
		if v := expand(a); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// loadUnits 扫全部单元目录，返回按名称去重、排序好的单元列表。
// /etc 覆盖 /usr/lib 的同名单元（systemd 的覆盖规则）。第二个返回值是跳过项与原因。
func loadUnits(l Layout) ([]*Unit, []string) {
	byName := make(map[string]*Unit)
	var warn []string
	for _, dir := range l.systemdUnitDirs() {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			name := e.Name()
			if unitKind(name) == "" {
				continue
			}
			if _, dup := byName[name]; dup {
				continue
			}
			path := filepath.Join(dir, name)
			u, err := parseUnitFile(l, name, path)
			if err != nil {
				warn = append(warn, fmt.Sprintf("%s: %v", name, err))
				continue
			}
			byName[name] = u
		}
	}
	markEnabled(l, byName)
	out := make([]*Unit, 0, len(byName))
	for _, u := range byName {
		out = append(out, u)
	}
	// 排序：service 在前、socket、timer，同类按名字（列表稳定，App 好对齐）
	sortUnits(out)
	return out, warn
}

// markEnabled 查 /etc/systemd/system/<target>.wants|requires/ 里的 symlink，
// 给每个单元标上 enable 状态。
func markEnabled(l Layout, units map[string]*Unit) {
	base := l.systemdWantsDir()
	for _, u := range units {
		u.Enabled = false
		targets := append(append([]string{}, u.WantedBy...), u.RequiredBy...)
		for _, target := range targets {
			for _, sub := range []string{".wants", ".requires"} {
				if _, err := os.Lstat(filepath.Join(base, target+sub, u.Name)); err == nil {
					u.Enabled = true
				}
			}
		}
	}
}

// sortUnits 把单元按 类型(service<socket<timer) + 名字 排成稳定顺序。
func sortUnits(units []*Unit) {
	for i := 1; i < len(units); i++ {
		for j := i; j > 0 && unitLess(units[j], units[j-1]); j-- {
			units[j], units[j-1] = units[j-1], units[j]
		}
	}
}

func unitLess(a, b *Unit) bool {
	ka, kb := kindOrder(a.Kind), kindOrder(b.Kind)
	if ka != kb {
		return ka < kb
	}
	return a.Name < b.Name
}

func kindOrder(k string) int {
	switch k {
	case "service":
		return 0
	case "socket":
		return 1
	case "timer":
		return 2
	}
	return 3
}
