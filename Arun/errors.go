package main

import (
	"errors"
	"strings"
)

// 稳定的英文错误码。
//
// 监督进程与 `arun start` 客户端可能在**不同 locale** 下启动（宿主 exec 一条命令、
// 容器里的监督进程由 abox 自启带起），所以跨 socket 的只能是码 + 参数，
// 译文由拿到响应的那一侧渲染。否则就会出现「英文终端里蹦出中文报错」。
const (
	codeNoService   = "no_service"
	codeDisabled    = "disabled"
	codeBadRequest  = "bad_request"
	codeNoSupervise = "no_supervisor"
	codeBusy        = "busy"
	codeNeedRoot    = "needs_root"
	codeBadUser     = "no_such_user"
	// codeUnitSuggest 是 systemd 模式的「找不到单元 + 相近候选」：
	// 参数 0 是用户输入的名字，参数 1 是逗号分隔的候选列表。
	codeUnitSuggest = "unit_suggest"
)

type codedError struct {
	code string
	args []string
}

func (e *codedError) Error() string {
	if len(e.args) == 0 {
		return e.code
	}
	return e.code + ": " + strings.Join(e.args, " ")
}

func newErr(code string, args ...string) error { return &codedError{code: code, args: args} }

// codedOf 从错误链里取回码；取不到说明是意外错误（保持英文原文直出）。
func codedOf(err error) (string, []string, bool) {
	var ce *codedError
	if errors.As(err, &ce) {
		return ce.code, ce.args, true
	}
	return "", nil, false
}

// codeKeys 把错误码映射到文案 key。新码忘了登记时宁可露出码本身，
// 也不要悄悄回一段错的译文。
var codeKeys = map[string]int{
	codeNoService:   kNoService,
	codeDisabled:    kSkipDownNote,
	codeBadRequest:  kFlagErr,
	codeNoSupervise: kNotRunning,
	codeNeedRoot:    kNeedRootUser,
	codeBadUser:     kSkipBadUser,
	codeUnitSuggest: kUnitSuggest,
}

// renderCode 渲染一条跨 socket 传回来的错误。
func renderCode(code string, args []string) string {
	key, ok := codeKeys[code]
	if !ok {
		combined := strings.Join(args, " ")
		if combined == "" {
			return code
		}
		return code + ": " + combined
	}
	pass := make([]any, 0, len(args))
	for _, a := range args {
		pass = append(pass, a)
	}
	return msg(key, pass...)
}
