package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

// printTable 按终端显示宽度对齐。
//
// 不能用 text/tabwriter：它按字符数算宽，表头是中文（双宽字符）时列会整体错位。
// 列数固定：名字 / 状态 / PID / 在线 / 退出 / 上次 / 重启 / 用户 / 监听 / 日志。
func printTable(list []Info) {
	if len(list) == 0 {
		fmt.Println(msg(kNoDefs))
		return
	}
	rows := make([][]string, 0, len(list)+1)
	rows = append(rows, strings.Split(msg(kTableHeader), "\t"))
	for _, i := range list {
		last := "—"
		switch {
		case i.LastSig != "":
			last = i.LastSig
		case i.Exits > 0:
			last = fmt.Sprintf("code=%d", i.LastCode)
		}
		up := i.Up
		if up == "" && i.NextRetry != "" {
			up = msg(kBackoffUp, i.NextRetry)
		}
		rows = append(rows, []string{
			i.Name, stateLabel(i), dash(i.Pid), dash(up), fmt.Sprint(i.Exits), last, i.Restart,
			dash(i.User), dash(strings.Join(i.Listen, ",")), sanitize(i.Name) + ".log",
		})
	}
	fmt.Print(formatRows(rows))
	for _, i := range list {
		if i.LastError != "" {
			fmt.Fprintf(os.Stderr, "  %s: %s\n", i.Name, i.LastError)
		}
	}
}

// formatRows 把每列补到该列的最大显示宽度，列间空两格，行尾空白去掉。
func formatRows(rows [][]string) string {
	var widths []int
	for _, r := range rows {
		for c, cell := range r {
			if c >= len(widths) {
				widths = append(widths, 0)
			}
			if w := displayWidth(cell); w > widths[c] {
				widths[c] = w
			}
		}
	}
	var out strings.Builder
	for _, r := range rows {
		var line strings.Builder
		for c, cell := range r {
			line.WriteString(cell)
			if c < len(r)-1 {
				line.WriteString(strings.Repeat(" ", widths[c]-displayWidth(cell)+2))
			}
		}
		out.WriteString(strings.TrimRight(line.String(), " "))
		out.WriteString("\n")
	}
	return out.String()
}

// displayWidth 按终端单元格数计宽：CJK/全角算 2，其余算 1。
func displayWidth(s string) int {
	w := 0
	for _, r := range s {
		w += runeWidth(r)
	}
	return w
}

// runeWidth 覆盖 East Asian Wide / Fullwidth 的常用区段。
// 破折号（—）、间隔号（·）这类歧义宽字符按 1 算，与常见终端（非 East Asian Ambiguous 模式）一致。
func runeWidth(r rune) int {
	switch {
	case r == 0 || r < 0x20 || (r >= 0x7F && r < 0xA0):
		return 0
	case r == 0x2329 || r == 0x232A:
		return 2
	case r >= 0x1100 && r <= 0x115F, // Hangul Jamo
		r >= 0x2E80 && r <= 0x303E,   // CJK 部首 / 标点
		r >= 0x3041 && r <= 0x33FF,   // 假名 / CJK 兼容
		r >= 0x3400 && r <= 0x4DBF,   // CJK 扩展 A
		r >= 0x4E00 && r <= 0x9FFF,   // CJK 统一表意
		r >= 0xA000 && r <= 0xA4CF,   // 彝文
		r >= 0xA960 && r <= 0xA97F,   // Hangul Jamo 扩展 A
		r >= 0xAC00 && r <= 0xD7A3,   // 谚文音节
		r >= 0xF900 && r <= 0xFAFF,   // CJK 兼容表意
		r >= 0xFE10 && r <= 0xFE19,   // 竖排标点
		r >= 0xFE30 && r <= 0xFE6F,   // CJK 兼容形式
		r >= 0xFF00 && r <= 0xFF60,   // 全角 ASCII
		r >= 0xFFE0 && r <= 0xFFE6,   // 全角符号
		r >= 0x1B000 && r <= 0x1B16F, // 假名补充
		r >= 0x20000 && r <= 0x2FFFD, // CJK 扩展 B+
		r >= 0x30000 && r <= 0x3FFFD:
		return 2
	}
	return 1
}

func dash(v any) string {
	switch x := v.(type) {
	case int:
		if x == 0 {
			return "—"
		}
		return fmt.Sprint(x)
	case string:
		if x == "" {
			return "—"
		}
		return x
	}
	return "—"
}

func printJSON(v any) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

// runLogs 直接读文件，不经过监督进程：日志是纯追加的，读它不需要谁在场——
// 服务崩完、监督进程也停掉的时候，恰恰是最需要看日志的时候。
func runLogs(l Layout, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("%s", msg(kNeedServiceName, "logs"))
	}
	name := args[0]
	if !safeName(name) {
		return fmt.Errorf("%s", msg(kBadName, name))
	}
	fs := flag.NewFlagSet("arun logs", flag.ContinueOnError)
	n := fs.Int("n", 50, "输出末尾多少行")
	follow := fs.Bool("f", false, "跟着输出（Ctrl-C 退出）")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	path := l.logPath(name)
	lines, err := tailLines(path, *n)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("%s", msg(kNoLogYet, name))
		}
		return err
	}
	for _, line := range lines {
		fmt.Println(line)
	}
	if !*follow {
		return nil
	}
	return followLog(path, os.Stdout)
}

func followLog(path string, out io.Writer) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	pos, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		return err
	}
	buf := make([]byte, 4096)
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	for range tick.C {
		st, serr := f.Stat()
		if serr != nil {
			continue
		}
		if st.Size() < pos { // 轮转或截断，回去从头读
			pos = 0
		}
		if st.Size() == pos {
			continue
		}
		if _, err := f.Seek(pos, io.SeekStart); err != nil {
			return err
		}
		n, _ := f.Read(buf)
		if n > 0 {
			_, _ = out.Write(buf[:n])
			pos += int64(n)
		}
	}
	return nil
}

// stateLabel 把「带着 down 标记却被手动跑着」这件事写进状态列。
// 只报 running 会让人以为 enable 过了；只报 已停用 又和眼前的进程矛盾——两个都得说。
func stateLabel(i Info) string {
	text := stateTextOf(i.State)
	if i.Down && i.State == string(stRunning) {
		return text + "·" + msg(kStateButDisabled)
	}
	return text
}
