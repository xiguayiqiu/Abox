package main

import "fmt"

// 后端返回给界面的文案（Result.Message / Result.Error / 安装日志）也要跟着界面语言走。
// 语言由前端解析后写回 Settings.UiLang（"zh" / "en"），空值按中文处理，保持历史行为；
// 文案表在 messages.go，键名约定「服务.语义」，两边条数必须一致。

func (r *runner) lang() string {
	if r.settings.load().UiLang == "en" {
		return "en"
	}
	return "zh"
}

// T 取当前语言的文案；args 交给 fmt.Sprintf，没有占位符时原样返回。
// 缺键先回落到英文，再缺就返回键名本身——漏翻会直接显示成 install.installed 这种形状。
func (r *runner) T(key string, args ...any) string {
	table := msgZh
	if r.lang() == "en" {
		table = msgEn
	}
	format, ok := table[key]
	if !ok {
		if format, ok = msgEn[key]; !ok {
			return key
		}
	}
	if len(args) == 0 {
		return format
	}
	return fmt.Sprintf(format, args...)
}
