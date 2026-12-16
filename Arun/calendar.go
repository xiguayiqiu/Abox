package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// calendar.go —— systemd OnCalendar 表达式的解析与「下一次触发时刻」计算。
//
// systemd 的日历语法很宽，这里实现容器里用得上的常用子集：
//
//	关键字    daily / hourly / weekly / monthly / yearly / minutely
//	完整式    <星期> <日期> <时刻>      如 "Mon..Fri 09:00:00"、"*-*-* 00:00:00"
//	日期式    <年-月-日> <时刻>        如 "2026-01-01 00:00"、"*-01-01 00:00:00"
//	省略式    <时刻>                   每天这个时刻；<月-日> 每年这一天
//
//	字段通配：* 表示任意；星期支持 Mon..Fri 区间与 Mon,Fri 列表；
//	时间支持 HH:MM[:SS]，秒缺省为 0。
//	不支持：微秒、UTC 偏移、/ 步进、时区——解析到不认识的就跳过该条并告警，
//	不会让整份 unit 报废（与 systemd 对坏日历条目的处理一致）。
type calSpec struct {
	weekday map[time.Weekday]bool // nil = 每天
	year    int                   // 0 = 任意
	month   int                   // 1-12；0 = 任意
	day     int                   // 1-31；0 = 任意
	hour    int                   // -1 = 任意
	min     int
	sec     int
	hasTime bool
}

// parseCalendar 把一个 OnCalendar 表达式解析成 calSpec。
func parseCalendar(expr string) (calSpec, error) {
	e := strings.TrimSpace(expr)
	if e == "" {
		return calSpec{}, fmt.Errorf("empty calendar expression")
	}
	switch strings.ToLower(e) {
	case "daily", "midnight":
		return calSpec{hour: 0, min: 0, sec: 0, hasTime: true}, nil
	case "hourly":
		return calSpec{hour: -1, min: 0, sec: 0, hasTime: true}, nil
	case "minutely":
		return calSpec{hour: -1, min: -1, sec: 0, hasTime: true}, nil
	case "weekly":
		// systemd 的 weekly = 周一零点
		return calSpec{weekday: map[time.Weekday]bool{time.Monday: true}, hour: 0, min: 0, sec: 0, hasTime: true}, nil
	case "monthly":
		return calSpec{day: 1, hour: 0, min: 0, sec: 0, hasTime: true}, nil
	case "yearly", "annually":
		return calSpec{month: 1, day: 1, hour: 0, min: 0, sec: 0, hasTime: true}, nil
	}

	var spec calSpec
	fields := strings.Fields(e)
	if len(fields) > 3 {
		return spec, fmt.Errorf("too many fields in %q", e)
	}
	// 逐字段归类：有字母→星期；含冒号→时刻；含横线或 *→日期
	var dow, date, tm string
	for _, f := range fields {
		switch {
		case hasLetter(f):
			if dow != "" {
				return spec, fmt.Errorf("duplicate weekday in %q", e)
			}
			dow = f
		case strings.Contains(f, ":"):
			if tm != "" {
				return spec, fmt.Errorf("duplicate time in %q", e)
			}
			tm = f
		case f == "*" || strings.Contains(f, "-"):
			if date != "" {
				return spec, fmt.Errorf("duplicate date in %q", e)
			}
			date = f
		default:
			return spec, fmt.Errorf("unrecognized field %q in %q", f, e)
		}
	}
	if dow != "" {
		if err := parseDowField(dow, &spec); err != nil {
			return spec, err
		}
	}
	if date != "" {
		if err := parseDateField(date, &spec); err != nil {
			return spec, err
		}
	}
	if tm != "" {
		if err := parseTimeField(tm, &spec); err != nil {
			return spec, err
		}
	} else if !spec.hasTime {
		// 只写了日期：当天零点
		spec.hasTime = true
		spec.hour, spec.min, spec.sec = 0, 0, 0
	}
	if !spec.hasTime {
		return spec, fmt.Errorf("calendar expression without time or date: %q", e)
	}
	return spec, nil
}

func hasLetter(s string) bool {
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			return true
		}
	}
	return false
}

// parseDowField 解析星期：支持 "Mon..Fri" 区间与 "Mon,Fri" 列表。
func parseDowField(s string, spec *calSpec) error {
	if s == "*" {
		spec.weekday = nil
		return nil
	}
	spec.weekday = map[time.Weekday]bool{}
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if a, b, ok := strings.Cut(part, ".."); ok {
			from, to := dowValue(a), dowValue(b)
			if from < 0 || to < 0 {
				return fmt.Errorf("bad weekday range %q", part)
			}
			for d := from; ; d++ {
				spec.weekday[time.Weekday(d%7)] = true
				if d%7 == to {
					break
				}
			}
		} else {
			v := dowValue(part)
			if v < 0 {
				return fmt.Errorf("bad weekday %q", part)
			}
			spec.weekday[time.Weekday(v)] = true
		}
	}
	return nil
}

// dowValue 把星期名转成 time.Weekday（周日=0 … 周六=6）；不认识的返回 -1。
func dowValue(s string) int {
	switch strings.ToLower(s) {
	case "sun", "sunday":
		return 0
	case "mon", "monday":
		return 1
	case "tue", "tuesday":
		return 2
	case "wed", "wednesday":
		return 3
	case "thu", "thursday":
		return 4
	case "fri", "friday":
		return 5
	case "sat", "saturday":
		return 6
	}
	return -1
}

// parseDateField 解析日期：MM-DD（每年）或 YYYY-MM-DD（或全 *）。
// 各分量支持 * 或单个数字（区间/列表见文档说明：日期只做单值）。
func parseDateField(s string, spec *calSpec) error {
	if s == "*" || s == "*-*-*" || s == "**-**" {
		return nil
	}
	parts := strings.Split(s, "-")
	switch len(parts) {
	case 2: // MM-DD
		m, err := calInt(parts[0], 1, 12)
		if err != nil {
			return err
		}
		d, err := calInt(parts[1], 1, 31)
		if err != nil {
			return err
		}
		spec.month, spec.day = m, d
	case 3: // YYYY-MM-DD
		y, err := calInt(parts[0], 1970, 9999)
		if err != nil {
			return err
		}
		m, err := calInt(parts[1], 1, 12)
		if err != nil {
			return err
		}
		d, err := calInt(parts[2], 1, 31)
		if err != nil {
			return err
		}
		spec.year, spec.month, spec.day = y, m, d
	default:
		return fmt.Errorf("bad date %q", s)
	}
	return nil
}

// calInt 解析单个分量：* 返回 0（任意）。
func calInt(s string, lo, hi int) (int, error) {
	s = strings.TrimSpace(s)
	if s == "*" {
		return 0, nil
	}
	v, err := strconv.Atoi(s)
	if err != nil {
		return 0, fmt.Errorf("bad value %q", s)
	}
	if v < lo || v > hi {
		return 0, fmt.Errorf("value %d out of range", v)
	}
	return v, nil
}

// parseTimeField 解析 HH:MM[:SS]，秒缺省为 0。
func parseTimeField(s string, spec *calSpec) error {
	parts := strings.Split(s, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return fmt.Errorf("bad time %q", s)
	}
	h, err := timeInt(parts[0], 23)
	if err != nil {
		return err
	}
	m, err := timeInt(parts[1], 59)
	if err != nil {
		return err
	}
	sec := 0
	if len(parts) == 3 {
		sec, err = timeInt(parts[2], 59)
		if err != nil {
			return err
		}
	}
	spec.hour, spec.min, spec.sec, spec.hasTime = h, m, sec, true
	return nil
}

// timeInt 解析时刻分量：* 返回 -1（任意）。
func timeInt(s string, hi int) (int, error) {
	s = strings.TrimSpace(s)
	if s == "*" {
		return -1, nil
	}
	v, err := strconv.Atoi(s)
	if err != nil {
		return 0, fmt.Errorf("bad value %q", s)
	}
	if v < 0 || v > hi {
		return 0, fmt.Errorf("value %d out of range", v)
	}
	return v, nil
}

// nextAfter 返回 spec 在 after 之后（严格大于）的下一个触发时刻。
// 最多往后扫 366 天；找不到返回零值与 false（该条就当永不触发）。
func (c calSpec) nextAfter(after time.Time, loc *time.Location) (time.Time, bool) {
	start := after.Truncate(24 * time.Hour)
	for day := 0; day <= 366; day++ {
		d := start.AddDate(0, 0, day)
		if !c.matchesDay(d) {
			continue
		}
		cand, ok := c.firstTimeOfDay(d, after, day == 0, loc)
		if ok {
			return cand, true
		}
	}
	return time.Time{}, false
}

// prevBefore 返回 spec 在 before 之前（严格小于）的最近一次触发时刻。
// 用于 Persistent=yes 的补跑判断：计划时刻已过且服务没跑，就在启动时补一次。
func (c calSpec) prevBefore(before time.Time, loc *time.Location) (time.Time, bool) {
	start := before.Truncate(24 * time.Hour)
	for day := 0; day <= 366; day++ {
		d := start.AddDate(0, 0, -day)
		if !c.matchesDay(d) {
			continue
		}
		cand, ok := c.lastTimeOfDay(d, loc)
		if ok && cand.Before(before) {
			return cand, true
		}
	}
	return time.Time{}, false
}

// firstTimeOfDay 找某一天里最早满足时刻约束、且严格晚于 after（仅当天）的时刻。
func (c calSpec) firstTimeOfDay(d time.Time, after time.Time, sameDay bool, loc *time.Location) (time.Time, bool) {
	if !c.hasTime {
		return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, loc), true
	}
	lb := 0
	if sameDay {
		lb = after.Hour()*3600 + after.Minute()*60 + after.Second() + 1
	}
	for tot := lb; tot < 86400; tot++ {
		h, m, s := tot/3600, (tot/60)%60, tot%60
		if c.matchTime(h, m, s) {
			return time.Date(d.Year(), d.Month(), d.Day(), h, m, s, 0, loc), true
		}
	}
	return time.Time{}, false
}

// lastTimeOfDay 找某一天里最晚满足时刻约束的时刻。
func (c calSpec) lastTimeOfDay(d time.Time, loc *time.Location) (time.Time, bool) {
	if !c.hasTime {
		return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, loc), true
	}
	for tot := 86399; tot >= 0; tot-- {
		h, m, s := tot/3600, (tot/60)%60, tot%60
		if c.matchTime(h, m, s) {
			return time.Date(d.Year(), d.Month(), d.Day(), h, m, s, 0, loc), true
		}
	}
	return time.Time{}, false
}

func (c calSpec) matchesDay(d time.Time) bool {
	if c.weekday != nil && !c.weekday[d.Weekday()] {
		return false
	}
	if c.year != 0 && c.year != d.Year() {
		return false
	}
	if c.month != 0 && int(d.Month()) != c.month {
		return false
	}
	if c.day != 0 && d.Day() != c.day {
		return false
	}
	return true
}

func (c calSpec) matchTime(h, m, s int) bool {
	return (c.hour < 0 || c.hour == h) && (c.min < 0 || c.min == m) && (c.sec < 0 || c.sec == s)
}

// parseTimerCalendars 把一单元的 OnCalendar 列表全部解析；坏条目进 warn 不阻塞。
func parseTimerCalendars(u *Unit) (specs []calSpec, warn []string) {
	for _, expr := range u.OnCalendar {
		sp, err := parseCalendar(expr)
		if err != nil {
			warn = append(warn, fmt.Sprintf("%s: OnCalendar %q: %v", u.Name, expr, err))
			continue
		}
		specs = append(specs, sp)
	}
	return specs, warn
}
