package cli

import (
	"abox/internal/i18n"
	"strings"
)

// operationForms 是「操作名 → 正确写法」。
//
// 之所以要专门认一遍：`abox start -n alpine enter` 这类写法里，enter 会被当成
// 第 1 个位置参数（rootfs 目录），于是用户看到「rootfs 目录不可用: stat .../enter」，
// 完全猜不到自己其实是想进实例。
var operationForms = map[string]string{
	"enter":    "abox -n %s enter",
	"shell":    "abox -n %s shell 1",
	"exec":     "abox -n %s exec=uname -a",
	"sessions": "abox sessions -n %s",
	"ps":       "abox ps",
	"status":   "abox status -n %s",
	"stop":     "abox stop -n %s",
	"check":    "abox check",
	"doctor":   "abox doctor",
}

var operationOrder = []string{"enter", "shell", "exec", "sessions", "status", "stop", "ps", "check", "doctor"}

// misuseHint 判断这个「不是路径」的参数是不是某个操作名（含误写）。
func misuseHint(word, alias string) string {
	if word == "" {
		return ""
	}
	w := strings.ToLower(strings.Trim(word, "/"))
	if form, ok := operationForms[w]; ok {
		return i18n.Sprintf("%q 是操作名，不是 rootfs 目录。要进入已经启动的实例请写：%s", "%q is an operation name, not a rootfs directory. To enter a running instance: %s",
			word, useForm(form, alias))
	}
	if best, dist := nearestOperation(w); best != "" && dist <= 2 && len(w) >= 3 {
		return i18n.Sprintf("%q 既不是存在的来源，也不是已知命令；是不是想输入 %s？正确写法：%s", "%q is neither an existing source nor a known command; did you mean %s? Correct form: %s",
			word, best, useForm(operationForms[best], alias))
	}
	return ""
}

// useForm 把别名填进模板；没给别名时留占位符。
func useForm(form, alias string) string {
	if !strings.Contains(form, "%s") {
		return form
	}
	if alias == "" {
		alias = i18n.T("<别名>", "<alias>")
	}
	return strings.ReplaceAll(form, "%s", alias)
}

// nearestOperation 返回编辑距离最近的操作名（并列时按 operationOrder 的先后）。
func nearestOperation(word string) (string, int) {
	best, bestDist := "", 1<<30
	for _, name := range operationOrder {
		d := editDistance(word, name)
		if d < bestDist {
			best, bestDist = name, d
		}
	}
	return best, bestDist
}

// editDistance 是 Levenshtein 距离：abbox 的命令名都很短，直接算就行。
func editDistance(a, b string) int {
	if a == b {
		return 0
	}
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min3(cur[j-1]+1, prev[j]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}

func min3(a, b, c int) int {
	m := a
	if b < m {
		m = b
	}
	if c < m {
		m = c
	}
	return m
}

// unknownOperationMessage 处理 `abox -n 别名 <词>`：词不是已知操作时给出纠正建议。
//
// 不能只靠 cobra 的「did you mean」：root 没有 -n 开关，cobra 在解析阶段就报
// 「unknown shorthand flag: 'n'」，用户完全看不出是自己把操作名拼错了。
func unknownOperationMessage(args []string) (string, bool) {
	code, ok := unknownTopOp(args)
	if !ok {
		return "", false
	}
	word := code[0]
	alias := ""
	for i, a := range code {
		if (a == "-n" || a == "--name") && i+1 < len(code) {
			alias = code[i+1]
		}
	}
	if best, dist := nearestOperation(strings.ToLower(word)); best != "" && dist <= 2 {
		return i18n.Sprintf("%q 不是已知操作；是不是想输入 %s？正确写法：%s", "%q is not a known operation; did you mean %s? Correct form: %s",
			word, best, useForm(operationForms[best], alias)), true
	}
	return i18n.Sprintf("%q 不是已知操作。实例级操作有：exec=<命令>、enter、shell [会话号]、", "%q is not a known operation. Instance-level operations: exec=<command>, enter, shell [session id],"+
		i18n.T("sessions（列会话/结束会话），", "sessions (list/end sessions),")+
		i18n.T("生命周期用 abox start / stop / ps / status（abox --help 看全部）", "lifecycle uses abox start / stop / ps / status (abox --help for all)"), word), true
}

// looksLikeAlias 判断 `abox <词> enter` 里那个词是不是别名（而不是路径或开关）。
func looksLikeAlias(word string) bool {
	if word == "" || strings.HasPrefix(word, "-") || strings.Contains(word, "/") ||
		strings.Contains(word, ".") {
		return false
	}
	return isSubcommand(word) == false
}
