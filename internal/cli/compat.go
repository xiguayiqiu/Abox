package cli

import (
	"strings"
)

// compat 把 PRD 里的老写法翻译成 cobra 能直接吃的参数。
//
// 需要翻译的三件事：
//
//	abox -n 别名 exec=命令 [参数...]   ->  exec -n 别名 [abox开关] -- 命令 参数...
//	abox -n 别名 enter|shell [会话号]  ->  enter|shell [会话号] -n 别名
//	abox -n 别名 sessions [开关]       ->  sessions -n 别名 [开关]
//	abox -n 别名 [开关...] start [目录] ->  start [目录] -n 别名 [开关...]
//	abox start -r 目录 -n 别名 -net     -> ... --net        （裸写=共享 Android 网络）
//
// pflag 不支持单横线的长开关名（`-net` 会被当成 -n -e -t 组合），
// 而 PRD 就是这么写的，所以这一层必须存在；命令参数部分保持原样，
// 否则 `exec=ls -la` 里的 `-la` 会被当成 abox 自己的开关。
func compat(args []string) []string {
	if len(args) == 0 {
		return args
	}
	// 已经是规范写法：只翻译开关名。
	if isSubcommand(args[0]) {
		return normalizeFlags(args)
	}
	// 顶层只给了开关或别的名词：按实例操作处理。
	if code, ok := legacyInstanceOp(args); ok {
		return code
	}
	// `abox -n 别名 entert` 这种拼错的操作名：把词放到命令位上，
	// 让 cobra 的「did you mean」给出正确拼写，而不是报看不懂的 unknown shorthand flag。
	if code, ok := unknownTopOp(args); ok {
		return code
	}
	return normalizeFlags(args)
}

// subcommands 是对外可见的子命令名（内部 __ 前缀的角色在 Run 里已短路）。
var subcommands = map[string]bool{
	"start": true, "stop": true,
	"ps": true, "status": true, "exec": true, "enter": true, "shell": true,
	"sessions": true, "sess": true, "resize": true,
	"net":  true,
	"vm":   true,
	"help": true, "version": true, "completion": true, "doctor": true,
	"check": true,
}

func isSubcommand(s string) bool {
	return subcommands[s]
}

// legacyInstanceOp 重组 `abox -n 别名 <操作>` 形式的参数。
func legacyInstanceOp(args []string) ([]string, bool) {
	// 先找出操作 token（exec=... / exec / enter / shell / sessions）。
	opIdx, op := -1, ""
	for i, a := range args {
		if a == "--" {
			break
		}
		// 紧跟在 -n/--name 后面的那个 token 是别名值：别名叫 sessions 时
		// 不能把它当成操作名抢走。
		if i > 0 && isNameFlag(args[i-1]) {
			continue
		}
		if strings.HasPrefix(a, "exec=") {
			opIdx, op = i, "exec"
			break
		}
		switch a {
		case "exec", "enter", "shell", "sessions", "sess", "start":
			opIdx, op = i, a
		}
		if op != "" {
			break
		}
	}
	if op == "" {
		// 没有操作，只是开关在前：例如 abox -n x（帮助里会提示缺操作）。
		return nil, false
	}

	head := args[:opIdx]   // 操作之前的 abox 自身开关
	tail := args[opIdx+1:] // 操作之后的内容
	flags := aliasToNameFlag(head)
	var cmdArgs []string

	switch op {
	case "start":
		// start 的 rootfs 目录可以是 -r 或操作后的位置参数，开关在操作前后都行：
		// `abox -n 别名 [开关...] start [目录]` 是 Android 终端里最自然的写法。
		flags = normalizeFlags(flags)
		flags = append(flags, normalizeFlags(tail)...)
		return append([]string{"start"}, flags...), true
	case "enter", "sessions", "sess":
		// 这几个操作后面的开关仍属于 abox
		flags = append(flags, normalizeFlags(tail)...)
		return append([]string{op}, flags...), true
	case "shell":
		// 会话号是位置参数，开关与它的先后顺序都允许：`shell 2 --rows 44` 和
		// `shell --rows 44 2` 得认成同一件事。带值的开关必须连值一起搬走。
		id := ""
		for i := 0; i < len(tail); i++ {
			t := tail[i]
			if isABOXFlag(t) {
				if flagTakesValue(t) && !strings.Contains(t, "=") && i+1 < len(tail) {
					flags = append(flags, normalizeFlags([]string{t, tail[i+1]})...)
					i++
					continue
				}
				flags = append(flags, normalizeFlags([]string{t})...)
				continue
			}
			if id == "" && isNum(t) {
				id = t
			}
		}
		if id != "" {
			return append([]string{"shell", id}, flags...), true
		}
		return append([]string{"shell"}, flags...), true
	}

	// exec：`exec=命令` 本身就是一个命令 token，后续 token 里
	// 只有 abox 认识的开关会被挑走，其余全部进容器命令行。
	if !strings.HasPrefix(args[opIdx], "exec=") {
		// 空格写法：exec ls -la
		cmdArgs = tail
	} else {
		cmdArgs = append([]string{strings.SplitN(args[opIdx], "=", 2)[1]}, tail...)
	}
	var kept []string
	for i := 0; i < len(cmdArgs); i++ {
		t := cmdArgs[i]
		if !isABOXFlag(t) {
			kept = append(kept, t)
			continue
		}
		// 带值的开关（-n/--cwd/--env/--rows/--cols…）连值一起吃掉，值不能当成命令参数
		if flagTakesValue(t) {
			if strings.Contains(t, "=") {
				flags = append(flags, normalizeFlags([]string{t})...)
			} else if i+1 < len(cmdArgs) {
				flags = append(flags, normalizeFlags([]string{t, cmdArgs[i+1]})...)
				i++
			} else {
				flags = append(flags, normalizeFlags([]string{t})...)
			}
			continue
		}
		flags = append(flags, normalizeFlags([]string{t})...)
	}
	out := append([]string{"exec"}, flags...)
	if len(kept) > 0 {
		out = append(out, "--")
		out = append(out, kept...)
	}
	return out, true
}

// aliasToNameFlag 支持 `abox alpine enter` 这种把别名直接写在最前面的写法：
// 没有 -n 时，把那个看着像别名的裸词翻译成 -n <别名>。
func aliasToNameFlag(head []string) []string {
	for _, a := range head {
		if n := nameOf(a); n == "n" || n == "name" {
			return append([]string(nil), head...)
		}
	}
	out := append([]string(nil), head...)
	for i, a := range out {
		if !looksLikeAlias(a) {
			continue
		}
		repl := append([]string{"-n", a}, out[i+1:]...)
		return append(out[:i], repl...)
	}
	return out
}

// unknownTopOp 把「不是已知操作的那个裸词」挪到命令位，交给 cobra 提建议。
func unknownTopOp(args []string) ([]string, bool) {
	var word string
	var flags []string
	sawName := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			return nil, false
		}
		if strings.HasPrefix(a, "-") {
			flags = append(flags, a)
			n := nameOf(a)
			if n == "n" || n == "name" {
				sawName = true
				if !strings.Contains(a, "=") && i+1 < len(args) {
					flags = append(flags, args[i+1])
					i++
				}
			}
			continue
		}
		// 带 = 空格 / 的是老写法 exec=<命令>、路径或命令参数，不是拼错的操作名。
		if strings.ContainsAny(a, "= /") {
			return nil, false
		}
		if word != "" {
			return nil, false // 多个裸词，不猜用户想干什么
		}
		word = a
	}
	// 只有 `abox -n 别名 <词>` 这种「实例操作写错」才归我们管；
	// 裸的 `abox statue` 交给 cobra 的 did-you-mean，提示更准。
	if word == "" || !sawName || isSubcommand(word) {
		return nil, false
	}
	return append([]string{word}, normalizeFlags(flags)...), true
}

// aboxFlags 是 abox 自己的开关名，用于从命令参数里把它们挑出来。
var aboxFlags = map[string]bool{
	"n": true, "name": true, "j": true, "json": true, "tty": true, "cwd": true,
	"env": true, "quiet": true, "home": true, "help": true, "session": true,
	"net": true, "share": true, "s": true, "force": true, "x": true, "exec": true,
	"rows": true, "cols": true, "shell": true,
	// -r/--rootfs 只在 start 里出现，而 start 走 normalizeFlags 直接透传；
	// 写进这张表反而会把 `exec=grep -r` 的 -r 从命令里抢走。
}

func nameOf(token string) string {
	t := strings.TrimLeft(token, "-")
	if n, _, ok := strings.Cut(t, "="); ok {
		return n
	}
	return t
}

// flagTakesValue 判断这个开关后面是否跟着一个独立的值 token。
//
// compat 重组参数时必须连值一起搬走：`shell 2 --rows 44` 里只搬 `--rows`，
// 那个 44 会被当成会话号或容器命令的一部分，尺寸就这么丢了。
func flagTakesValue(token string) bool {
	switch nameOf(token) {
	case "n", "name", "cwd", "env", "session", "shell", "rows", "cols", "x", "exec":
		return true
	}
	return false
}

// isNameFlag 判断这个 token 是不是「后面要吃掉一个 token 当别名值」的写法。
// 写成 -n=x / --name=x 时值在同一个 token 里，不算。
func isNameFlag(token string) bool {
	return (token == "-n" || token == "--name")
}

// isABOXFlag 判断一个 token 是不是 abox 自己的开关。
func isABOXFlag(token string) bool {
	if token == "-" || token == "--" || !strings.HasPrefix(token, "-") {
		return false
	}
	n := nameOf(token)
	if len(n) == 1 {
		return aboxFlags[n]
	}
	// 多字符单横线（-net / -tty 之类）按长名判断
	return aboxFlags[n]
}

func isNum(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// normalizeFlags 把单横线的长开关写成 cobra 认识的形式，并合并 `-net <取值>`。
func normalizeFlags(args []string) []string {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			return append(out, args[i:]...)
		}
		if isBareNetFlag(a) {
			if i+1 < len(args) && looksLikeNetSpec(args[i+1]) {
				out = append(out, "--net="+strings.TrimPrefix(args[i+1], "-"))
				i++
				continue
			}
			out = append(out, "--net")
			continue
		}
		if a == "-V" {
			out = append(out, "--version")
			continue
		}
		if strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && len(strings.TrimLeft(a, "-")) > 1 {
			body := strings.TrimLeft(a, "-")
			name, val, hasVal := strings.Cut(body, "=")
			if hasVal {
				out = append(out, "--"+name+"="+val)
				continue
			}
			// `-s /sdcard`、`-o a.ext4` 这类短名带值不在这里处理（单字母走 pflag 正常路径）
			out = append(out, "--"+name)
			continue
		}
		out = append(out, a)
	}
	return out
}

func isBareNetFlag(a string) bool {
	return a == "-net" || a == "--net" || a == "-net=" || a == "--net="
}

// looksLikeNetSpec 判断 `-net` 后面那个词是不是它的取值，而不是下一个位置参数。
func looksLikeNetSpec(s string) bool {
	if s == "" || strings.HasPrefix(s, "-") {
		return false
	}
	if strings.HasPrefix(strings.ToLower(s), "mode=") {
		return true
	}
	switch strings.ToLower(s) {
	case "share", "shared", "host", "android", "nwic", "isolated", "nat", "new", "none", "no", "off":
		return true
	}
	return false
}
