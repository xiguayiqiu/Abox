package cli

import "testing"

func TestIsInlineRefresh(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want bool
	}{
		{"apt clear line", "\r             \r", true},
		{"apt progress", "\rReading package lists... 95%\r", true},
		{"apt working", "\r0% [Working]", true},
		{"apk save cursor", "\x1b7[fetch https://x/APKINDEX.tar.gz]", true},
		{"apk restore clear", "\x1b8\x1b[0K", true},
		{"xbps progress", "[ 31%] aarch64-repodata: [2070KB 31%] \x1b[K\r", true},
		{"normal line", "hello world\r\n", false},
		{"prompt", "root@abox:/# ", false},
		{"ln followed by cr", "\r0% [Working]\r\n", false},
		{"empty", "", false},
	}
	for _, c := range cases {
		if got := isInlineRefresh([]byte(c.in)); got != c.want {
			t.Errorf("%s: isInlineRefresh(%q) = %v, want %v", c.name, c.in, got, c.want)
		}
	}
}
