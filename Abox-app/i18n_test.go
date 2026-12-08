package main

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// 后端文案是「Go 代码里的 T("key") ↔ messages.go 的两张表」这条字符串契约，
// go build / go vet 全都查不出来，只有跑到了那句提示才暴露。这里一次性钉死。

var (
	tCallRe   = regexp.MustCompile(`\.T\(\s*"([a-z][a-z0-9_]*\.[a-z0-9_]+)"`)
	verbRe    = regexp.MustCompile(`%[sdv%]`)
	keyLineRe = regexp.MustCompile(`^\s*"([a-z][a-z0-9_]*\.[a-z0-9_]+)":`)
)

func tableKeys(t *testing.T, table map[string]string) []string {
	t.Helper()
	out := make([]string, 0, len(table))
	for k := range table {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func TestMessageTablesAreInSync(t *testing.T) {
	zh, en := tableKeys(t, msgZh), tableKeys(t, msgEn)
	if len(zh) != len(en) {
		t.Fatalf("中英条目数不同：zh=%d en=%d", len(zh), len(en))
	}
	for i := range zh {
		if zh[i] != en[i] {
			t.Fatalf("键集合不一致：zh=%s en=%s", zh[i], en[i])
		}
	}
}

func TestPlaceholdersMatch(t *testing.T) {
	for key, zhText := range msgZh {
		enText, ok := msgEn[key]
		if !ok {
			t.Fatalf("缺英文键 %s", key)
		}
		z := len(verbRe.FindAllString(zhText, -1))
		e := len(verbRe.FindAllString(enText, -1))
		if z != e {
			t.Errorf("%s 占位符数量不同：zh=%d %q / en=%d %q", key, z, zhText, e, enText)
		}
	}
}

// TestReferencedKeysExist 扫本包所有 .go，要求每个 T("k") 的 k 都在两张表里，
// 否则界面上会直接把键名显示给用户。
func TestReferencedKeysExist(t *testing.T) {
	files, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, f := range files {
		name := f.Name()
		if f.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(filepath.Join(".", name))
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range tCallRe.FindAllStringSubmatch(string(src), -1) {
			key := m[1]
			checked++
			if _, ok := msgZh[key]; !ok {
				t.Errorf("%s 引用了没有中文文案的键 %s", name, key)
			}
			if _, ok := msgEn[key]; !ok {
				t.Errorf("%s 引用了没有英文文案的键 %s", name, key)
			}
		}
	}
	if checked == 0 {
		t.Fatal("一个 T() 调用都没扫到：正则或文件名规则失效了")
	}
}

// TestLanguageResolution 钉死「空 = 中文、en = 英文」这条回落规则，
// 前端写回的 uiLang 只有两种取值，其它一律按中文处理。
func TestLanguageResolution(t *testing.T) {
	cases := map[string]string{"": "zh", "zh": "zh", "en": "en", "fr": "zh"}
	for uiLang, want := range cases {
		r := &runner{settings: &settingsStore{cur: Settings{UiLang: uiLang}}}
		if got := r.lang(); got != want {
			t.Errorf("uiLang=%q 解析成 %q，期望 %q", uiLang, got, want)
		}
	}
}
