package netcfg

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultResolversOrder(t *testing.T) {
	// 国内网络里 8.8.8.8 / 1.1.1.1 的 UDP/53 经常被掐，
	// 排前面等于每次解析都先撞几秒超时，114 与阿里 DNS 必须优先。
	if DefaultResolvers[0] != "114.114.114.114" {
		t.Fatalf("默认上游应以 114.114.114.114 开头，得到 %v", DefaultResolvers)
	}
	if len(DefaultResolvers) < 3 {
		t.Fatalf("兜底上游太少: %v", DefaultResolvers)
	}
	for _, ip := range DefaultResolvers {
		if net0 := strings.TrimSpace(ip); net0 == "" {
			t.Errorf("默认上游里有空项")
		}
	}
}

func TestUpstreamEnvOverride(t *testing.T) {
	t.Setenv("ABOX_DNS", "192.168.2.1, 10.0.0.1;223.5.5.5")
	got := UpstreamResolvers()
	if got[0] != "192.168.2.1" || got[1] != "10.0.0.1" || got[2] != "223.5.5.5" {
		t.Fatalf("ABOX_DNS 应优先生效并保序，得到 %v", got)
	}
	// 显式指定时不再混入自动发现结果，只补一条公共兜底
	for _, v := range got[3:] {
		if v != DefaultResolvers[0] {
			t.Errorf("显式指定后多余的上游 %q 不该出现（只应补 %s）", v, DefaultResolvers[0])
		}
	}
}

func TestUpstreamsExplicitWins(t *testing.T) {
	t.Setenv("ABOX_DNS", "8.8.8.8")
	got := Upstreams([]string{"114.114.114.114", "114.114.114.114", "bad", "223.5.5.5"})
	if len(got) != 2 || got[0] != "114.114.114.114" || got[1] != "223.5.5.5" {
		t.Fatalf("--dns 应优先、去重、去掉非法地址，得到 %v", got)
	}
	// 用户没给公共兜底时补一条，避免全部上游被掐时无路可走
	got = Upstreams([]string{"8.8.4.4"})
	if len(got) != 2 || got[1] != DefaultResolvers[0] {
		t.Fatalf("应补一条 %s 兜底: %v", DefaultResolvers[0], got)
	}
}

func TestUpstreamResolversNotEmpty(t *testing.T) {
	// 任何主机上都该有兜底结果，否则容器里连一个 nameserver 都写不出来。
	t.Setenv("ABOX_DNS", "")
	if len(UpstreamResolvers()) == 0 {
		t.Fatal("UpstreamResolvers 返回空")
	}
}

func TestResolvConfShared(t *testing.T) {
	got := ResolvConfShared([]string{"192.168.2.1", "114.114.114.114", "223.5.5.5", "8.8.8.8"})
	if strings.Count(got, "nameserver") != MaxNameservers {
		t.Fatalf("共享模式该写满 %d 条上游: %q", MaxNameservers, got)
	}
	if !strings.Contains(got, "nameserver 192.168.2.1\nnameserver 114.114.114.114") {
		t.Fatalf("上游顺序应保持发现顺序: %q", got)
	}
	if !strings.Contains(got, "options timeout:") {
		t.Fatalf("该有超时选项: %q", got)
	}
	// 一个上游都没发现时返回空串，让 holder 保留发行版自己的配置而不是写个空文件。
	if ResolvConfShared(nil) != "" || ResolvConfShared([]string{"bad", ""}) != "" {
		t.Error("没有合法上游时不该生成内容")
	}
	if dedup := ResolvConfShared([]string{"8.8.8.8", "8.8.8.8"}); strings.Count(dedup, "8.8.8.8") != 1 {
		t.Errorf("重复上游该去掉: %q", dedup)
	}
	// 共享模式下容器和宿主同一个网络栈，宿主的回环 DNS 是能用的，不该被过滤。
	if !strings.Contains(ResolvConfShared([]string{"127.0.0.53"}), "127.0.0.53") {
		t.Error("共享模式可以保留宿主回环 DNS")
	}
	// 网络隔离移除后不该再出现任何中继地址写法
	if strings.Contains(got, "10.99.") {
		t.Errorf("不该再有中继地址: %q", got)
	}
}

func TestHasNameserver(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "resolv.conf")
	cases := map[string]bool{
		"nameserver 8.8.8.8\n":                          true,
		"# c\nnameserver 127.0.0.53\noptions ndots:2\n": true,
		"\n":                           false,
		"nameaerver 114.114.114.114\n": false, // 拼错的键等于没有 DNS
		"nameserver localhost\n":       false,
		"nameserver\n":                 false,
	}
	for content, want := range cases {
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := HasNameserver(p); got != want {
			t.Errorf("HasNameserver(%q) = %v，期望 %v", content, got, want)
		}
	}
	if HasNameserver(filepath.Join(dir, "missing")) {
		t.Error("文件不存在时应为 false")
	}
}
