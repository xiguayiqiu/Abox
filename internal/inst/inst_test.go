package inst

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func withHome(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("ABOX_HOME", dir)
	if err := EnsureHome(); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestValidateName(t *testing.T) {
	for _, ok := range []string{"ubuntu", "a.b-c_1", "X9", strings.Repeat("n", 32)} {
		if err := ValidateName(ok); err != nil {
			t.Errorf("%q 应合法: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "-x", ".hidden", "a b", "../etc", "名字", strings.Repeat("n", 33)} {
		if err := ValidateName(bad); err == nil {
			t.Errorf("%q 应被拒绝", bad)
		}
	}
}

func TestParseShare(t *testing.T) {
	cases := []struct {
		in    string
		host  string
		guest string
		bad   bool
	}{
		// /sdcard 是 /storage/emulated/0 的软链接，解析时归一到真身：留着两种写法，
		// 「内部存储子目录默认挂 /storage」这条判断就会一边认出一边认不出
		{"/sdcard", "/storage/emulated/0", "/storage/emulated/0", false},
		{"/data/x:/mnt/x", "/data/x", "/mnt/x", false},
		{"/tmp/", "/tmp", "/tmp", false},
		// 相对路径按当前目录展开，避免把 ./shared 原样 bind 进容器
		{"/data/x:relative", "", "", true},
		{"", "", "", true},
	}
	for _, c := range cases {
		got, err := ParseShare(c.in)
		if c.bad {
			if err == nil {
				t.Errorf("ParseShare(%q) 应报错", c.in)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseShare(%q): %v", c.in, err)
			continue
		}
		if !filepath.IsAbs(got.Host) {
			t.Errorf("ParseShare(%q) 的宿主路径应是绝对路径: %s", c.in, got.Host)
		}
		if got.Host != c.host || got.Guest != c.guest {
			t.Errorf("ParseShare(%q) = %+v，期望 %s/%s", c.in, got, c.host, c.guest)
		}
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	withHome(t)
	m := &Meta{
		Name: "unit", Image: "/data/unit.ext4", Net: NetShared, Shell: "/bin/bash",
		Shares: []Share{{Host: "/sdcard", Guest: "/mnt/sdcard"}},
		DNS:    []string{"114.114.114.114", "223.5.5.5"},
		State:  StateRunning, CreatedAt: time.Now(),
	}
	if err := m.Save(); err != nil {
		t.Fatal(err)
	}
	got, err := Load("unit")
	if err != nil {
		t.Fatal(err)
	}
	if got.Image != m.Image || got.Net != NetShared || len(got.Shares) != 1 ||
		got.Shares[0].Guest != "/mnt/sdcard" || got.State != StateRunning {
		t.Fatalf("往返结果不一致: %+v", got)
	}
	if len(got.DNS) != 2 || got.DNS[0] != "114.114.114.114" {
		t.Fatalf("--dns 该随元数据持久化: %+v", got.DNS)
	}
	if got.UpdatedAt.IsZero() {
		t.Error("UpdatedAt 应在 Save 时刷新")
	}
	list, err := List()
	if err != nil || len(list) != 1 || list[0].Name != "unit" {
		t.Fatalf("List 结果不对: %v %v", list, err)
	}
	if _, err := Load("missing"); err == nil {
		t.Error("不存在的别名应报错")
	}
}

// Rootfs() 是卸载与回收要找的 chroot 根：优先 meta 里写的 Mount，没写时就是来源目录。
func TestRootfsPath(t *testing.T) {
	withHome(t)
	if got := (&Meta{Name: "a", Image: "/data/alpine-rootfs", Mount: "/data/alpine-rootfs"}).Rootfs(); got != "/data/alpine-rootfs" {
		t.Errorf("Mount 写明了就该用它: %s", got)
	}
	if got := (&Meta{Name: "b", Image: "/data/dir-rootfs"}).Rootfs(); got != "/data/dir-rootfs" {
		t.Errorf("没写 Mount 时根就是目录本身: %s", got)
	}
}

func TestSocketPathLengthGuard(t *testing.T) {
	dir := t.TempDir()
	deep := filepath.Join(dir, strings.Repeat("verylongsegment", 8), strings.Repeat("another", 10))
	t.Setenv("ABOX_HOME", deep)
	if _, err := SocketPath("inst", "session.sock"); err == nil {
		t.Fatal("超长状态目录应给出明确提示，而不是等到 bind 才失败")
	}
	t.Setenv("ABOX_HOME", "/data/local/tmp/abox")
	p, err := SocketPath("ubuntu", "session.sock")
	if err != nil {
		t.Fatal(err)
	}
	if len(p) > 107 {
		t.Fatalf("socket 路径过长: %d", len(p))
	}
}

func TestLockDetectsBusy(t *testing.T) {
	withHome(t)
	f, err := AcquireLock("busy")
	if err != nil {
		t.Fatal(err)
	}
	if !Busy("busy") {
		t.Error("持锁期间 Busy 应为 true")
	}
	if Busy("other") {
		t.Error("未加锁的别名不该被判为占用")
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if Busy("busy") {
		t.Error("释放后 Busy 应为 false")
	}
}

func TestCmdlineMatches(t *testing.T) {
	cases := []struct {
		fields []string
		role   string
		name   string
		want   bool
	}{
		{[]string{"/data/local/tmp/abox/bin/abox", "__daemon", "--name", "alpine"}, "__daemon", "alpine", true},
		{[]string{"/abox", "__holder", "--name", "alpine", "--rootfs", "/x"}, "__holder", "alpine", true},
		// 角色或别名不同都不能算同一个实例
		{[]string{"/abox", "__daemon", "--name", "alpine"}, "__holder", "alpine", false},
		{[]string{"/abox", "__daemon", "--name", "alpine"}, "__daemon", "ubuntu", false},
		// pid 复用：完全无关的进程占了老 pid
		{[]string{"/system/bin/surfaceflinger"}, "__daemon", "alpine", false},
		{[]string{"/system/bin/sh", "-c", "--name"}, "__daemon", "alpine", false},
		{[]string{"/abox", "__daemon", "--name"}, "__daemon", "x", false},
	}
	for _, c := range cases {
		if got := cmdlineHas(c.fields, c.role, c.name); got != c.want {
			t.Errorf("cmdlineHas(%v,%s,%s) = %v，期望 %v", c.fields, c.role, c.name, got, c.want)
		}
	}
	// 真实 /proc 读取：本测试进程不是 abox 角色进程
	if CmdlineMatches(os.Getpid(), "__daemon", "alpine") {
		t.Error("测试进程不该被认成守护进程")
	}
	if CmdlineMatches(0, "__daemon", "alpine") || CmdlineMatches(-1, "__daemon", "alpine") {
		t.Error("非法 pid 不该匹配")
	}
}

func TestRunningUsesCmdlineNotBarePid(t *testing.T) {
	// 关键回归：meta 里留下的 pid 被别的进程复用后不能判成 running，
	// 否则 start 说“已在运行”、stop 说“已停止”，别名彻底锁死。
	m := &Meta{Name: "alpine", State: StateRunning, DaemonPid: os.Getpid(), HolderPid: os.Getpid()}
	if m.Running() || m.DaemonAlive() || m.HolderAlive() {
		t.Fatal("无关进程占用的 pid 不该让实例判为在跑")
	}
	if (&Meta{Name: "x", State: StateStarting, DaemonPid: os.Getpid()}).Starting() {
		t.Error("同上，starting 也不该误判")
	}
	if Alive(0) || Alive(-1) {
		t.Error("非法 pid 不该判为存活")
	}
	if !Alive(os.Getpid()) {
		t.Error("本进程应判为存活")
	}
}

func TestPathsUnderHome(t *testing.T) {
	root := withHome(t)
	if got := InstancesDir(); got != filepath.Join(root, "instances") {
		t.Errorf("InstancesDir = %s", got)
	}
	if got := Dir("x"); !strings.HasPrefix(got, root) {
		t.Errorf("Dir(x) = %s 不在状态目录下", got)
	}
	if got := MetaPath("x"); filepath.Base(got) != "meta.json" {
		t.Errorf("MetaPath = %s", got)
	}
	if got := LockPath("x"); filepath.Base(got) != "lock" {
		t.Errorf("LockPath = %s", got)
	}
}

func TestParsePorts(t *testing.T) {
	got, err := ParsePorts([]string{"8080,3000", " 22 ", "8080"})
	if err != nil {
		t.Fatal(err)
	}
	// 去重 + 升序：meta.json 与界面展示都要稳定，不能随传参顺序变
	if len(got) != 3 || got[0] != 22 || got[1] != 3000 || got[2] != 8080 {
		t.Fatalf("端口解析异常: %v", got)
	}
	if empty, err := ParsePorts(nil); err != nil || len(empty) != 0 {
		t.Fatalf("空值应为空列表: %v %v", empty, err)
	}
	for _, bad := range []string{"0", "65536", "abc", "8080,", "1e3", "-1"} {
		if _, err := ParsePorts([]string{bad}); err == nil {
			t.Errorf("%q 应被拒绝", bad)
		}
	}
	// 错误信息要点名坏值：`-fd 80,abc` 只说「格式不对」等于让人重新猜一遍
	_, err = ParsePorts([]string{"80,abc"})
	if err == nil || !strings.Contains(err.Error(), `"abc"`) {
		t.Fatalf("错误信息应点名坏值，收到: %v", err)
	}
}

// 自启声明要跟着 meta.json 存下来：卡片重启、App 透传都靠它把 -x 带回去。
func TestInitRoundTrip(t *testing.T) {
	withHome(t)
	m := &Meta{Name: "initsrc", Image: "/data/alpine-rootfs", Net: NetShared, State: StateStopped,
		Init: []string{"runsvdir -P /etc/sv", "nginx"}, NoInit: true}
	if err := m.Save(); err != nil {
		t.Fatal(err)
	}
	got, err := Load("initsrc")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Init) != 2 || got.Init[1] != "nginx" || !got.NoInit {
		t.Fatalf("自启声明没存下来: %+v", got)
	}
	clean, err := CleanInit(got.Init)
	if err != nil || len(clean) != 2 {
		t.Fatalf("已存声明回读校验失败: %v %#v", err, clean)
	}
}

// 内部存储的子目录默认挂到 /storage，其余仍走同路径：
// 这条默认是在 abox 侧兜的，不是只在 App 表单里写死——老方案存的是不带 guest 的裸路径，
// 每次启动都会在容器里长出 /storage/emulated/0/Download 那种深路。
func TestParseShareStorageDefault(t *testing.T) {
	for _, c := range []struct {
		spec  string
		host  string
		guest string
	}{
		{"/sdcard/Download", "/storage/emulated/0/Download", "/storage"},
		{"/storage/emulated/0/Abox", "/storage/emulated/0/Abox", "/storage"},
		{"/storage/emulated/0", "/storage/emulated/0", "/storage/emulated/0"}, // 整个根不特殊对待
		{"/data/local/tmp/share", "/data/local/tmp/share", "/data/local/tmp/share"},
		{"/sdcard/Download:/mnt/dl", "/storage/emulated/0/Download", "/mnt/dl"},
	} {
		sh, err := ParseShare(c.spec)
		if err != nil {
			t.Fatalf("%s: %v", c.spec, err)
		}
		if sh.Host != c.host || sh.Guest != c.guest {
			t.Errorf("ParseShare(%q) = %s → %s，期望 %s → %s", c.spec, sh.Host, sh.Guest, c.host, c.guest)
		}
	}
}

// 同一个容器内落点被两条 -s 抢时：内部存储的换名字，其余直接报错而不是悄悄叠上去。
func TestParseSharesGuestCollision(t *testing.T) {
	got, err := ParseShares([]string{"/sdcard/Download", "/sdcard/Abox"})
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Guest != "/storage" || got[1].Guest != "/storage/Abox" {
		t.Errorf("第二条该换落点: %+v", got)
	}
	if _, err := ParseShares([]string{"/data/x", "/data/x"}); err == nil {
		t.Error("同一路径挂两次该报错，而不是叠起来让人以为都生效了")
	}
	// 显式写了同一个 guest 也要拦住
	if _, err := ParseShares([]string{"/sdcard/a:/mnt/s", "/sdcard/b:/mnt/s"}); err == nil {
		t.Error("显式冲突该报错")
	}
	if got, err := ParseShares(nil); err != nil || len(got) != 0 {
		t.Errorf("没有 -s 时该是空列表: %v %v", got, err)
	}
}
