package cli

import (
	"io"
	"os"
	"strings"
	"testing"
)

// capture 抓一段 Print 函数的输出。
func capture(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	done := make(chan string, 1)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	fn()
	w.Close()
	os.Stdout = old
	out := <-done
	r.Close()
	return out
}

// 开关顺序：ABOX_COLOR > NO_COLOR/TERM > 是不是终端。
// 测试进程的标准输出是管道，所以默认必须完全无色——这条是 App 与脚本解析输出的前提。
func TestColorSwitch(t *testing.T) {
	t.Setenv("ABOX_COLOR", "")
	t.Setenv("NO_COLOR", "")
	t.Setenv("TERM", "xterm-256color")
	if colorOn() {
		t.Error("标准输出不是终端时不该着色")
	}
	t.Setenv("ABOX_COLOR", "1")
	if !colorOn() {
		t.Error("ABOX_COLOR=1 该强制开启")
	}
	t.Setenv("NO_COLOR", "1")
	if !colorOn() {
		t.Error("显式的 ABOX_COLOR 应优先于 NO_COLOR")
	}
	t.Setenv("ABOX_COLOR", "")
	if colorOn() {
		t.Error("NO_COLOR 该关闭颜色")
	}
	t.Setenv("NO_COLOR", "")
	t.Setenv("TERM", "dumb")
	if colorOn() {
		t.Error("TERM=dumb 该关闭颜色")
	}
}

func TestPaint(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	t.Setenv("TERM", "xterm")
	if got := paint("ok", "OK"); got != "OK" {
		t.Errorf("未开启时不该加控制字符，得到 %q", got)
	}
	t.Setenv("ABOX_COLOR", "1")
	if got := paint("ok", "OK"); !strings.HasPrefix(got, "\x1b[32m") || !strings.HasSuffix(got, "\x1b[0m") {
		t.Errorf("开启后该是绿色序列，得到 %q", got)
	}
	if got := paint("未知样式", "x"); got != "x" {
		t.Errorf("不认识的样式名该原样返回，得到 %q", got)
	}
	if got := paint("ok", ""); got != "" {
		t.Errorf("空串不该被包裹，得到 %q", got)
	}
}

// check 的文本输出：着色前后都必须保留可读的标记与缩进，管道场景绝不能带 ESC。
func TestPrintCheckPlainAndColor(t *testing.T) {
	v := &checkVerdict{
		Version:  "v0.0-test",
		Home:     "/tmp/abox",
		Runnable: true,
		Sources:  []string{"ext4", "rootfs 目录"},
		Network:  []string{"共享 Android 网络"},
		Suggest:  "abox start <磁盘> -n <别名> -net",
		Items: []checkItem{
			{Name: "root", OK: false, Info: "uid=1000", Scope: "all", Fix: "用 su 运行"},
			{Name: "loop 设备", OK: true, Info: "1 空闲 / 49 存在"},
		},
	}
	t.Setenv("ABOX_COLOR", "")
	t.Setenv("TERM", "xterm")
	plain := capture(t, func() { printCheck(v) })
	if strings.Contains(plain, "\x1b[") {
		t.Errorf("管道输出混入了控制字符:\n%s", plain)
	}
	for _, want := range []string{"[FAIL]", "[ OK ]", "-> 用 su 运行", "结论：可以运行"} {
		if !strings.Contains(plain, want) {
			t.Errorf("纯文本输出缺 %q:\n%s", want, plain)
		}
	}
	t.Setenv("ABOX_COLOR", "1")
	painted := capture(t, func() { printCheck(v) })
	if !strings.Contains(painted, "\x1b[31m[FAIL]\x1b[0m") {
		t.Errorf("FAIL 标记该是红色:\n%q", painted)
	}
	if !strings.Contains(painted, "\x1b[32m[ OK ]\x1b[0m") {
		t.Errorf("OK 标记该是绿色:\n%q", painted)
	}
	// 着色不能破坏可见对齐：去掉控制字符后应与纯文本一致。
	if strip := unstyle(painted); !strings.Contains(strip, "[FAIL] root") {
		t.Errorf("着色后对齐变了:\n%q", strip)
	}
}

// doctor 的 info 级别（如非 root 时跳过自检）必须有标记，不能打成空 []。
func TestPrintDoctorMarks(t *testing.T) {
	r := &doctorReport{Version: "v0.0-test"}
	r.add("ok", "root", "uid=0", "")
	r.add("warn", "命名空间", "ipc 不可用", "启动时自动退让")
	r.add("fail", "loop 读写", "I/O error", "改用目录模式")
	r.add("info", "DNS 上游", "未自检（需要 root）", "")
	t.Setenv("ABOX_COLOR", "")
	t.Setenv("TERM", "xterm")
	out := capture(t, func() { printDoctor(r) })
	for _, want := range []string{"[ OK ]", "[WARN]", "[FAIL]", "[INFO]", "-> 改用目录模式", "2 项通过，1 项警告，1 项不通过"} {
		if !strings.Contains(out, want) {
			t.Errorf("doctor 输出缺 %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "[]") {
		t.Errorf("有级别的项不该打成空标记:\n%s", out)
	}
}

func unstyle(s string) string {
	for _, c := range []string{"\x1b[31m", "\x1b[32m", "\x1b[33m", "\x1b[36m", "\x1b[2m", "\x1b[1m", "\x1b[0m"} {
		s = strings.ReplaceAll(s, c, "")
	}
	return s
}
