package main

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
)

// 每个 key 都要两种语言都有，且占位符个数一致——翻译漏一条或多一个 %s，
// 轻则输出残缺，重则 fmt 打出 %!s(MISSING) 糊在界面上。
func TestCatalogComplete(t *testing.T) {
	verb := regexp.MustCompile(`%[sdqvf]`)
	for key, pair := range catalog {
		if strings.TrimSpace(pair[0]) == "" || strings.TrimSpace(pair[1]) == "" {
			t.Errorf("key %d 有一种语言是空的: %#v", key, pair)
			continue
		}
		a := len(verb.FindAllString(pair[0], -1))
		b := len(verb.FindAllString(pair[1], -1))
		if a != b {
			t.Errorf("key %d 的占位符数量不一致（zh %d 个 / en %d 个）:\n  zh: %s\n  en: %s", key, a, b, pair[0], pair[1])
		}
	}
}

func TestSetupLang(t *testing.T) {
	for _, c := range []struct {
		env  map[string]string
		want string
	}{
		{map[string]string{"LANG": "en_US.UTF-8"}, langEn},
		{map[string]string{"LANG": "zh_CN.UTF-8"}, langZh},
		{map[string]string{"LANG": "C"}, langEn},                          // C/POSIX 是无翻译 locale，POSIX 语义就是英文
		{map[string]string{"LANG": "POSIX"}, langEn},                      // 同上
		{map[string]string{"LANG": "C.UTF-8"}, langEn},                    // 容器默认（Debian/Ubuntu 与 App 终端兜底）该出英文
		{map[string]string{"LANG": "ja_JP.UTF-8"}, langZh},                // 没有译文的语言回落到源语言
		{map[string]string{"LC_ALL": "en_GB", "LANG": "zh_CN"}, langEn},   // LC_ALL 压过 LANG
		{map[string]string{"ARUN_LANG": "en", "LC_ALL": "zh_CN"}, langEn}, // 显式开关最高
		{map[string]string{"ARUN_LANG": "zh", "LANG": "C.UTF-8"}, langZh}, // 显式中文压过 C.UTF-8
	} {
		for _, k := range []string{"ARUN_LANG", "LC_ALL", "LC_MESSAGES", "LANGUAGE", "LANG"} {
			t.Setenv(k, "")
		}
		for k, v := range c.env {
			t.Setenv(k, v)
		}
		if got := setupLang(); got != c.want {
			t.Errorf("env %v → %s，期望 %s", c.env, got, c.want)
		}
	}
}

func TestRenderCode(t *testing.T) {
	setupLang()
	// 认得的码走译文
	if got := renderCode(codeNoService, []string{"nginx"}); !strings.Contains(got, "nginx") {
		t.Errorf("认得的码该带上参数: %q", got)
	}
	// 相近建议：码参数 0 是输入名、参数 1 是候选列表，都要进译文
	if got := renderCode(codeUnitSuggest, []string{"sshd", "sshd-keygen.service, sshd@.service"}); !strings.Contains(got, "sshd") {
		t.Errorf("相近建议该带输入名: %q", got)
	}
	// 认不出的码原样露出，绝不编一句错的译文糊弄排障
	if got := renderCode("brand_new_code", nil); got != "brand_new_code" {
		t.Errorf("未知码该露出自身: %q", got)
	}
	if got := renderCode("brand_new_code", []string{"detail"}); !strings.HasPrefix(got, "brand_new_code:") {
		t.Errorf("未知码带参数时格式不对: %q", got)
	}
}

// 机器面永远英文：这是 App 能安全解析 `arun ls -j` 的前提，
// 中文界面不该把「运行中」写进 JSON 字段值里。
func TestJSONStaysEnglish(t *testing.T) {
	setupLang()
	if curLang != langZh {
		t.Skipf("本用例要看中文环境下 -j 的输出，当前默认语言不是 zh（%s）", curLang)
	}
	info := Info{Name: "nginx", State: string(stRunning), Restart: restartAlways}
	b, err := json.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	txt := string(b)
	if !strings.Contains(txt, `"state":"running"`) {
		t.Errorf("-j 输出被本地化了: %s", txt)
	}
	if !strings.Contains(txt, "\"restart\":\"always\"") {
		t.Errorf("-j 字段名漂了: %s", txt)
	}
	// 人看的表则走译文
	if stateTextOf(string(stRunning)) != "运行中" {
		t.Errorf("中文环境下状态词没翻译: %s", stateTextOf(string(stRunning)))
	}
	if !strings.Contains(msg(kTableHeader), "名字") {
		t.Error("表头没走当前语言")
	}
}

// 文案瘦完容易留下两种垃圾：没人引用的 key，和引用了但表里没有的 key。
// 前者是死字，后者运行时只会打出 arun:i18n-missing-N 这种难看的东西。
func TestCatalogKeysAreLive(t *testing.T) {
	src := ""
	for _, name := range []string{"cli.go", "ctl.go", "definition.go", "render.go",
		"supervise.go", "errors.go", "activation.go", "user.go",
		"systemd.go", "systemd_cli.go", "unit.go", "mode.go", "calendar.go",
		"container_detect.go", "openrc.go", "openrc_cli.go"} {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		src += string(b)
	}
	used := map[string]bool{}
	for _, m := range regexp.MustCompile(`msg\(k([A-Z][A-Za-z0-9]*)`).FindAllStringSubmatch(src, -1) {
		used["k"+m[1]] = true
	}
	// codeKeys 里映射到的 key 也算被使用（它们由 renderCode 间接调用）
	errSrc, err := os.ReadFile("errors.go")
	if err == nil {
		for _, m := range regexp.MustCompile(`k([A-Z][A-Za-z0-9]*),`).FindAllStringSubmatch(string(errSrc), -1) {
			used["k"+m[1]] = true
		}
	}
	declared := map[string]bool{}
	self, _ := os.ReadFile("i18n.go")
	for _, m := range regexp.MustCompile(`(?m)^\tk([A-Za-z0-9]+)(?: = iota)?$`).FindAllStringSubmatch(string(self), -1) {
		declared["k"+m[1]] = true
	}
	for k := range used {
		if !declared[k] {
			t.Errorf("引用了没声明的 key %s（运行时会出现 arun:i18n-missing）", k)
		}
	}
}
