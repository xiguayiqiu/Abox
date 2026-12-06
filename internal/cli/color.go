// color.go —— check/doctor 的终端着色。
//
// 开关顺序（先命中的算）：
//  1. ABOX_COLOR=1/0（或 true/false/yes/no）显式指定，给截图、演示和排查用；
//  2. NO_COLOR 非空，或 TERM 为空/dumb —— 一律不加控制字符；
//  3. 标准输出是终端才着色。
//
// 第 3 条是关键：App 与管道（`abox check | tee`、`-j`）拿到的必须是干净文本，
// 一旦把 ESC 序列混进去，轻则日志难看，重则下游解析直接失败。
// 所以 paint 只在 printDoctor/printCheck 这类人读输出里用，JSON 分支永远不碰。
package cli

import (
	"os"
	"strconv"
	"strings"

	"golang.org/x/term"
)

// 样式名到 ANSI 序列。语义样式（ok/warn/fail）与外观样式（bold/dim/head）分开，
// 改配色只改这张表，调用点保持可读。
var ansiStyles = map[string]string{
	"ok":   "\x1b[32m", // 绿
	"warn": "\x1b[33m", // 黄
	"fail": "\x1b[31m", // 红
	"info": "\x1b[36m", // 青
	"dim":  "\x1b[2m",  // 次要信息：建议、注释、← 说明
	"bold": "\x1b[1m",  // 标题与项名
	"rest": "\x1b[0m",
}

// colorOn 报告现在该不该着色。每次调用都重新判断，测试可以用环境变量翻转。
func colorOn() bool {
	switch strings.ToLower(os.Getenv("ABOX_COLOR")) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	}
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	if t := os.Getenv("TERM"); t == "" || t == "dumb" {
		return false
	}
	return term.IsTerminal(int(os.Stdout.Fd()))
}

// paint 用指定样式包裹文本；没启用颜色时原样返回。
//
// 注意别把 paint 放进 padTo 之类算宽度的路径之前：转义序列会被当成可见字符，
// 表格就排歪了。要先排版，再着色。
func paint(style, s string) string {
	if !colorOn() || s == "" {
		return s
	}
	code, ok := ansiStyles[style]
	if !ok {
		return s
	}
	return code + s + ansiStyles["rest"]
}

// paintMark 着色状态标记（`[ OK ]` / `[WARN]` / `[FAIL]`），宽度保持六个字符不变，
// 免得后面对齐乱掉。
func paintMark(level, text string) string {
	return paint(level, "["+text+"]")
}

// paintCount 给结论行里的计数上色：0 用暗色，非 0 用对应级别。
func paintCount(style string, n int) string {
	s := strconv.Itoa(n)
	if n == 0 {
		return paint("dim", s)
	}
	return paint(style, s)
}
