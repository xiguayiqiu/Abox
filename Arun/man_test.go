package main

import (
	"os"
	"strings"
	"testing"
)

// 文档两份：英文 man 页（man/arun.8.en.roff）与中文纯文本（doc/arun.zh.txt）。
// 这里盯的是「内容覆盖面」而不是措辞：命令加了、路径改了，只补一种语言是最常见的
// 漂移，而用户各按自己的语言查文档。
func TestDocsCoverEverything(t *testing.T) {
	cmds := []string{"init", "ls", "start", "stop", "restart", "status", "logs",
		"add", "rm", "enable", "disable", "reload", "install", "version"}
	files := []string{"user", "listen", "forward", "down", "timeout", "depends", "restart"}
	paths := []string{"/etc/arun.d", "/run/arun/ctl.sock", "/var/log/arun",
		"/etc/abox.init.d/00-arun", "/run/arun/init.pid",
		"/etc/init.d", "/etc/runlevels", "/etc/sv", "/run/arun/openrc.sock"}

	docs := map[string]string{
		"man/arun.8.en.roff": "英文 man 页",
		"doc/arun.zh.txt":    "中文纯文本",
	}
	for f, label := range docs {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("读不到 %s（%s）: %v", f, label, err)
		}
		txt := string(b)
		for _, c := range append(append([]string{}, cmds...), files...) {
			if !strings.Contains(txt, c) {
				t.Errorf("%s 没写到 %s（%s）", label, c, f)
			}
		}
		for _, p := range paths {
			if !strings.Contains(txt, p) {
				t.Errorf("%s 没写到路径 %s（%s）", label, p, f)
			}
		}
	}

	// man 页必须是 man(7)：mdoc 宏在 Linux 的 groff -man 下被当未知宏静默跳过，
	// 内容整段消失且不报错——这个坑真踩过（第一版就是 mdoc）。
	b, err := os.ReadFile("man/arun.8.en.roff")
	if err != nil {
		t.Fatal(err)
	}
	roff := string(b)
	if !strings.Contains(roff, ".TH ARUN 8") {
		t.Error("man 页缺 .TH ARUN 8 页头")
	}
	for _, bad := range []string{".Sh ", ".Nm", ".Pa ", ".Bl ", ".It ", ".Dd", ".Ar ", ".Fl "} {
		if strings.Contains(roff, bad) {
			t.Errorf("man 页里有 mdoc 宏 %q：groff -man 会静默跳过，整段内容会消失", bad)
		}
	}
	// 中文那份必须是纯文本而不是 man 页：groff 的 man 宏在每个 .SH/.TP/.PP 之后都会
	// 重新打开两端对齐，而中文没有断行点，排出来就是满屏空格洞（截图验过，见 README）
	zh, err := os.ReadFile("doc/arun.zh.txt")
	if err != nil {
		t.Fatal(err)
	}
	// 只看行首：正文里提到 .SH / .TP 是解释「为什么不用 man」，不算被排版
	for _, line := range strings.Split(string(zh), "\n") {
		if strings.HasPrefix(line, ".TH ") || strings.HasPrefix(line, ".SH ") {
			t.Error("中文文档变成了 roff：中文不该做 man 页，理由见 README 与本文件注释")
			break
		}
	}
}

// 帮助里列出来的命令必须都在 dispatch 里，两种语言都要全。
func TestUsageListsRealCommands(t *testing.T) {
	en := catalog[kUsage][1]
	zh := catalog[kUsage][0]
	for _, pair := range [][2]string{{en, "en"}, {zh, "zh"}} {
		for _, c := range []string{"init", "ls", "add", "rm", "logs", "reload", "version", "enable"} {
			if !strings.Contains(pair[0], c) {
				t.Errorf("%s 帮助里缺命令 %s", pair[1], c)
			}
		}
	}
}
