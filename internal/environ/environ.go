// Package environ 只管一件事：哪些变量算「界面语言」，以及怎么把它们带进容器。
package environ

import (
	"os"
	"strings"
)

// Locale 是容器里的程序该看到的语言变量，按优先级从高到低。
//
// 为什么是一组而不是只有 LANG：LC_ALL 压过 LANG 是 POSIX 规矩，而 arun 自己
// 先看 ARUN_LANG。ab x 以前只传 LANG，于是 `export LC_ALL=en_US.UTF-8` 在容器里
// 等于没设——语言这种事传漏一个变量就等于全没传。
var Locale = []string{"ARUN_LANG", "LC_ALL", "LC_MESSAGES", "LANGUAGE", "LANG"}

// Pick 返回当前进程环境里存在的语言变量，形如 KEY=VALUE，顺序保持 Locale 的优先级。
func Pick() []string {
	return From(os.Environ())
}

// From 从一份环境里挑出语言变量。
//
// 只挑白名单：整份环境透传会把宿主侧的 TERM、TMPDIR、su 留下的变量一起塞进容器，
// 那种「什么都在动、没人知道哪条在动」正是排查语言问题时最烦的部分。
func From(env []string) []string {
	want := make(map[string]bool, len(Locale))
	for _, k := range Locale {
		want[k] = true
	}
	// 按 Locale 的顺序输出：调用方拿这个列表去覆盖基础环境，顺序就是优先级
	vals := map[string]string{}
	for _, kv := range env {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || !want[k] || v == "" {
			continue
		}
		if _, dup := vals[k]; !dup {
			vals[k] = v
		}
	}
	var out []string
	for _, k := range Locale {
		if v, ok := vals[k]; ok {
			out = append(out, k+"="+v)
		}
	}
	return out
}
