package img

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 稀疏文件必须能被看出来：Create 之后实占接近 0，Show 要写清「实占」。
func TestAllocatedSparse(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "s.ext4")
	if err := Create(p, 1<<30, true); err != nil {
		t.Fatal(err)
	}
	alloc, ok := Allocated(p)
	if !ok {
		t.Skip("这个内核/文件系统不报 st_blocks")
	}
	if alloc > 1<<20 {
		t.Errorf("新建的 1G 稀疏文件实占 %s，应该接近 0", FormatSize(alloc))
	}
	if out := Show(p); !strings.Contains(out, "稀疏文件") {
		t.Errorf("Show 该标明稀疏: %s", out)
	}
}

func TestParseSize(t *testing.T) {
	cases := []struct {
		in   string
		want int64
		bad  bool
	}{
		{"50M", 50 << 20, false},
		{"50mb", 50 << 20, false},
		{"2G", 2 << 30, false},
		{"1.5G", 1536 << 20, false},
		{"512K", 512 << 10, false},
		{"4096", 4096 << 20, false}, // 裸数字按 MB
		{" 8 GB ", 8 << 30, false},
		{"0", 0, true},
		{"-1G", 0, true},
		{"abc", 0, true},
		{"", 0, true},
	}
	for _, c := range cases {
		got, err := ParseSize(c.in)
		if c.bad {
			if err == nil {
				t.Errorf("ParseSize(%q) 应该报错，得到 %d", c.in, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseSize(%q) 意外报错: %v", c.in, err)
			continue
		}
		if got != c.want {
			t.Errorf("ParseSize(%q) = %d，期望 %d", c.in, got, c.want)
		}
	}
}

func TestDefaultName(t *testing.T) {
	for in, want := range map[string]string{
		"ubuntu":      "ubuntu.ext4",
		"ubuntu.ext4": "ubuntu.ext4",
		"a.img":       "a.img",
	} {
		if got := DefaultName(in); got != want {
			t.Errorf("DefaultName(%q) = %q，期望 %q", in, got, want)
		}
	}
}

func TestCreateRejectsTiny(t *testing.T) {
	dir := t.TempDir()
	err := Create(filepath.Join(dir, "x.ext4"), 10<<20, true)
	if err == nil {
		t.Fatal("小于 50MB 应该被拒绝")
	}
}

func TestCreateSparseAndHasFS(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "disk.ext4")
	if err := Create(path, 64<<20, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".tmp"); err == nil {
		t.Fatal("不该留下临时文件")
	}
	if HasFS(path) {
		t.Fatal("create 之后不应有文件系统")
	}
	// 稀疏：实际占用的块应远小于标称 64MB。
	if allocated(path) > 4<<20 {
		t.Errorf("create 应是稀疏文件，实际占用 %d 字节", allocated(path))
	}
	if err := Create(path, 64<<20, false); err == nil {
		t.Fatal("已存在且未加 force 时应报错")
	}
	if err := Create(path, 64<<20, true); err != nil {
		t.Fatal(err)
	}
}

func TestMkfsGrow(t *testing.T) {
	if testing.Short() {
		t.Skip("需要 mke2fs")
	}
	if err := RequireTools("mke2fs", "resize2fs"); err != nil {
		t.Skip(err.Error())
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "fs.ext4")
	if err := Create(path, 64<<20, true); err != nil {
		t.Fatal(err)
	}
	if err := Mkfs(path, "test", true); err != nil {
		t.Fatal(err)
	}
	if !HasFS(path) {
		t.Fatal("mkfs 后应识别出 ext 超级块")
	}
	u := DiskUsage(path)
	if u == nil || u.Total <= 0 {
		t.Fatalf("DiskUsage 读取失败: %+v", u)
	}
	if err := Grow(path, 128<<20, true); err != nil {
		t.Fatal(err)
	}
	if sz, _ := FileSize(path); sz != 128<<20 {
		t.Fatalf("扩容后大小 = %d", sz)
	}
	if u := DiskUsage(path); u == nil || u.Total < 120<<20 {
		t.Fatalf("文件系统没跟着变大: %+v", u)
	}
	if err := Grow(path, 8<<20, true); err == nil {
		t.Fatal("缩容应报错")
	}
}

func TestResolveTargetInPlace(t *testing.T) {
	dir := t.TempDir()
	img := filepath.Join(dir, "a.ext4")
	if err := os.WriteFile(img, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, out := range []string{"", ".", "./", img} {
		got, err := resolveTarget(img, out)
		if err != nil {
			t.Fatal(err)
		}
		if got != img {
			t.Errorf("out=%q 时应原地制作，得到 %s", out, got)
		}
	}
	cp := filepath.Join(dir, "b.ext4")
	got, err := resolveTarget(img, cp)
	if err != nil {
		t.Fatal(err)
	}
	if got != cp {
		t.Errorf("应返回复制后的路径，得到 %s", got)
	}
	if b, _ := os.ReadFile(cp); string(b) != "hello" {
		t.Errorf("复制内容不对: %q", b)
	}
	if _, err := resolveTarget(img, cp); err == nil {
		t.Error("目标已存在时应报错")
	}
}

// allocated 返回文件实际占用的字节数（st_blocks * 512）。
func allocated(path string) int64 {
	st, err := os.Stat(path)
	if err != nil {
		return 1 << 40
	}
	sys, ok := st.Sys().(*syscallStat)
	if !ok || sys == nil {
		return 0
	}
	return int64(sys.Blocks) * 512
}
