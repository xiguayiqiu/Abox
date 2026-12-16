package main

import (
	"testing"
	"time"
)

// 时刻计算都用固定 now，避免测试跑到午夜边界时翻车。
func fixedNow() time.Time {
	return time.Date(2026, 12, 16, 10, 30, 0, 0, time.Local)
}

func TestParseCalendarKeywords(t *testing.T) {
	for _, kw := range []string{"daily", "hourly", "weekly", "monthly", "yearly", "minutely"} {
		if _, err := parseCalendar(kw); err != nil {
			t.Errorf("parseCalendar(%q) 该能解析: %v", kw, err)
		}
	}
	if _, err := parseCalendar("Monday 09:00:00"); err != nil {
		t.Errorf("parseCalendar(Mon..Fri 09:00:00 之类) 该能解析: %v", err)
	}
	if _, err := parseCalendar("garbage-here"); err == nil {
		t.Error("乱写该报错")
	}
}

// 常用写法的下一次触发：daily / hourly / 工作日固定时刻 / 每天固定时刻 / 定点日期。
func TestCalendarNextAfter(t *testing.T) {
	now := fixedNow() // 2026-12-16 10:30:00 周三
	cases := []struct {
		expr string
		want time.Time
	}{
		{"daily", time.Date(2026, 12, 17, 0, 0, 0, 0, time.Local)},
		{"hourly", time.Date(2026, 12, 16, 11, 0, 0, 0, time.Local)},
		{"09:00:00", time.Date(2026, 12, 17, 9, 0, 0, 0, time.Local)}, // 今天 9 点已过
		{"09:00", time.Date(2026, 12, 17, 9, 0, 0, 0, time.Local)},
		{"Mon..Fri 10:00:00", time.Date(2026, 12, 17, 10, 0, 0, 0, time.Local)}, // 今天 10 点已过
		{"*-*-* 02:00:00", time.Date(2026, 12, 17, 2, 0, 0, 0, time.Local)},
		{"2027-01-01 00:00:00", time.Date(2027, 1, 1, 0, 0, 0, 0, time.Local)},
	}
	for _, c := range cases {
		sp, err := parseCalendar(c.expr)
		if err != nil {
			t.Errorf("parseCalendar(%q): %v", c.expr, err)
			continue
		}
		got, ok := sp.nextAfter(now, time.Local)
		if !ok {
			t.Errorf("%q 在 %v 后找不到下次触发", c.expr, now)
			continue
		}
		if !got.Equal(c.want) {
			t.Errorf("%q nextAfter(%v) = %v，期望 %v", c.expr, now, got, c.want)
		}
	}
}

// 星期区间与列表在日期过滤上生效。
func TestCalendarWeekdayFilter(t *testing.T) {
	sp, err := parseCalendar("Sat 00:00:00")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 16, 0, 0, 0, 0, time.Local) // 周三
	got, ok := sp.nextAfter(now, time.Local)
	if !ok {
		t.Fatal("找不到周六")
	}
	want := time.Date(2026, 12, 19, 0, 0, 0, 0, time.Local) // 本周六
	if !got.Equal(want) {
		t.Errorf("Sat 的下一次 = %v，期望 %v", got, want)
	}
}

// Persistent 追跑用的 prevBefore：找到最近一次已过的触发时刻。
func TestCalendarPrevBefore(t *testing.T) {
	sp, err := parseCalendar("09:00:00")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 16, 10, 30, 0, 0, time.Local) // 今天 9 点已过
	got, ok := sp.prevBefore(now, time.Local)
	if !ok {
		t.Fatal("找不到已过的触发")
	}
	want := time.Date(2026, 12, 16, 9, 0, 0, 0, time.Local)
	if !got.Equal(want) {
		t.Errorf("prevBefore = %v，期望 %v", got, want)
	}
}

func TestSdDuration(t *testing.T) {
	for _, c := range []struct{ in, out string }{
		{"5s", "5s"},
		{"5min", "5m0s"},
		{"100ms", "100ms"},
		{"1h", "1h0m0s"},
		{"infinity", "8760h0m0s"},
		{"garbage", "1m30s"},
	} {
		got := sdDuration(c.in, 90*time.Second)
		if got.String() != c.out {
			t.Errorf("sdDuration(%q) = %v，期望 %s", c.in, got, c.out)
		}
	}
}

func TestSplitSystemdArgs(t *testing.T) {
	for _, c := range []struct {
		in   string
		want int
	}{
		{"/bin/echo hello world", 3},
		{`/bin/echo "hello world" 'a b'`, 3},
		{`/bin/sh -c 'echo "nested" here'`, 3},
	} {
		args := splitSystemdArgs(c.in)
		if len(args) != c.want {
			t.Errorf("splitSystemdArgs(%q) = %v（%d 个），期望 %d 个", c.in, args, len(args), c.want)
		}
	}
	// 双引号内保留空格、去掉引号
	if args := splitSystemdArgs(`/bin/x -c "a b"`); len(args) != 3 || args[2] != "a b" {
		t.Errorf("引号处理不对: %v", args)
	}
}
