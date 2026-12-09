package main

import (
	"testing"
)

func TestDisplayWidth(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want int
	}{
		{"", 0},
		{"abc", 3},
		{"PID", 3},
		{"—", 1},   // 破折号是歧义宽，按 1 算（与常见终端一致）
		{"已停用", 6}, // 中文双宽
		{"a已b", 4},
		{"名字 abc", 8},
		{"ｗｉｄｅ", 8}, // 全角
	} {
		if got := displayWidth(tc.in); got != tc.want {
			t.Errorf("displayWidth(%q) = %d，期望 %d", tc.in, got, tc.want)
		}
	}
}

// 中文表头 + ASCII 数据是 arun ls 的常态：按字符数对齐会让列整体错位，
// 所以这里钉死「每列起点按显示宽度一致」。
func TestFormatRowsAlignsCJK(t *testing.T) {
	rows := [][]string{
		{"名字", "状态"},
		{"httpd", "已停用"},
	}
	got := formatRows(rows)
	want := "名字   状态\nhttpd  已停用\n"
	if got != want {
		t.Fatalf("对齐结果不对:\n%q\n期望:\n%q", got, want)
	}
}
