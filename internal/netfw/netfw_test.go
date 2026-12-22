package netfw

import "testing"

// ChainName 要稳定：同一别名永远算出同一条链，超长别名截断后不能超过
// iptables 的 28 字符上限，否则 -N/-X 会报错、删除时也算不出同一条链。
func TestChainNameStableAndBounded(t *testing.T) {
	names := []string{
		"alpine",
		"kali",
		"my-container-01",
		"a", // 别名最短：单字符
	}
	for _, n := range names {
		want := "abox_" + n
		if got := ChainName(n); got != want {
			t.Errorf("ChainName(%q) = %q, want %q", n, got, want)
		}
	}
}

func TestChainNameTruncatesLongAlias(t *testing.T) {
	// 别名最长 32 字符：abox_ + 32 = 37，超出 28 上限，必须截断补 hash。
	long := "this-alias-is-deliberately-very-long-01" // 36 字符
	c1 := ChainName(long)
	c2 := ChainName(long)
	if c1 != c2 {
		t.Errorf("同一别名两次算出不同链名：%q vs %q", c1, c2)
	}
	if len(c1) > maxChainLen {
		t.Errorf("链名 %q 长度 %d 超过 iptables 上限 %d", c1, len(c1), maxChainLen)
	}
	if c1[:5] != "abox_" {
		t.Errorf("链名 %q 应该以 abox_ 开头", c1)
	}
	// 不同别名不能撞链：截断后靠 hash 区分。
	other := "this-alias-is-deliberately-very-long-02" // 只差末尾一位
	if ChainName(other) == c1 {
		t.Errorf("不同别名截断后撞了同一条链：%q", c1)
	}
}
