package cli

import (
	"os"
	"os/exec"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"abox/internal/inst"
)

// TestCompatLegacyOps 覆盖 PRD 写法到规范子命令的翻译。
func TestCompatLegacyOps(t *testing.T) {
	cases := []struct {
		in   []string
		want []string
	}{
		{[]string{"-n", "ub", "enter"}, []string{"enter", "-n", "ub"}},
		{[]string{"-n", "ub", "shell"}, []string{"shell", "-n", "ub"}},
		{[]string{"-n", "ub", "shell", "3"}, []string{"shell", "3", "-n", "ub"}},
		{[]string{"-n", "ub", "exec=uname", "-a"}, []string{"exec", "-n", "ub", "--", "uname", "-a"}},
		{[]string{"-n", "ub", "exec=ls", "-la"}, []string{"exec", "-n", "ub", "--", "ls", "-la"}},
		{[]string{"-n", "ub", "exec", "ls", "-la"}, []string{"exec", "-n", "ub", "--", "ls", "-la"}},
		// abox 自己的开关要从命令里挑出来，-j 不能变成命令参数
		{[]string{"-n", "ub", "exec=ps", "aux", "-j"}, []string{"exec", "-n", "ub", "-j", "--", "ps", "aux"}},
		// 整段带空格的命令保持为一个 token，交给容器 shell 判断
		{[]string{"-n", "ub", "exec=cat /etc/os-release | head"},
			[]string{"exec", "-n", "ub", "--", "cat /etc/os-release | head"}},
		// 已经是规范写法时不动
		{[]string{"exec", "-n", "ub", "--", "ls", "-la"}, []string{"exec", "-n", "ub", "--", "ls", "-la"}},
		// start 也能写在最后：`abox -n 别名 [开关...] start [目录]`
		{[]string{"-n", "debian", "-r", "/data/local/Abox/Rootfs/debian/", "--net", "start"},
			[]string{"start", "-n", "debian", "-r", "/data/local/Abox/Rootfs/debian/", "--net"}},
		{[]string{"-n", "debian", "-net", "start", "-fd", "8080"},
			[]string{"start", "-n", "debian", "--net", "--fd", "8080"}},
		{[]string{"-n", "debian", "start", "/data/rootfs", "--net"},
			[]string{"start", "-n", "debian", "/data/rootfs", "--net"}},
	}
	for _, c := range cases {
		got := compat(c.in)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("compat(%v) = %v，期望 %v", c.in, got, c.want)
		}
	}
}

// TestCompatNetFlag 覆盖 `-net mode=nwic` 这类单横线长开关。
func TestCompatNetFlag(t *testing.T) {
	cases := []struct {
		in   []string
		want []string
	}{
		{[]string{"start", "a.ext4", "-n", "x", "-net"}, []string{"start", "a.ext4", "-n", "x", "--net"}},
		{[]string{"start", "a.ext4", "-n", "x", "-net", "mode=nwic"},
			[]string{"start", "a.ext4", "-n", "x", "--net=mode=nwic"}},
		{[]string{"start", "a.ext4", "-n", "x", "-net", "nwic"},
			[]string{"start", "a.ext4", "-n", "x", "--net=nwic"}},
		// -net 后面跟的是 shell 名时不该被吞掉
		{[]string{"start", "a.ext4", "-n", "x", "-net", "bash"},
			[]string{"start", "a.ext4", "-n", "x", "--net", "bash"}},
		// -- 之后原样透传，别把命令里的 -la 改了
		{[]string{"exec", "-n", "x", "--", "ls", "-la"},
			[]string{"exec", "-n", "x", "--", "ls", "-la"}},
	}
	for _, c := range cases {
		got := compat(c.in)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("compat(%v) = %v，期望 %v", c.in, got, c.want)
		}
	}
}

// TestRoutesToCommands 用 cobra 自己的查找确认翻译后的参数能落到正确的命令上。
func TestRoutesToCommands(t *testing.T) {
	cases := []struct {
		in   []string
		want []string // 命令路径，例如 img create
	}{
		{[]string{"-n", "ub", "enter"}, []string{"abox", "enter"}},
		{[]string{"-n", "ub", "shell", "2"}, []string{"abox", "shell"}},
		{[]string{"-n", "ub", "exec=uname", "-a"}, []string{"abox", "exec"}},
		{[]string{"start", "a.ext4", "-n", "x", "-net", "mode=nwic"}, []string{"abox", "start"}},
		{[]string{"ps"}, []string{"abox", "ps"}},
		{[]string{"stop", "-n", "x"}, []string{"abox", "stop"}},
	}
	root := newRoot()
	for _, c := range cases {
		args := compat(c.in)
		cmd, _, err := root.Find(args)
		if err != nil {
			t.Errorf("%v -> Find 失败: %v", c.in, err)
			continue
		}
		path := []string{cmd.Name()}
		for p := cmd.Parent(); p != nil; p = p.Parent() {
			path = append([]string{p.Name()}, path...)
		}
		if !reflect.DeepEqual(path, c.want) {
			t.Errorf("%v 解析成 %v，期望 %v", c.in, path, c.want)
		}
	}
}

func TestNetSpecValues(t *testing.T) {
	cases := []struct {
		raw     string
		given   bool
		want    string
		wantErr bool
	}{
		{"", false, "none", false},       // 省略 --net
		{"share", true, "shared", false}, // 裸 --net（pflag 的 NoOptDefVal）
		{"", true, "shared", false},      // --net= 空值
		{"mode=nwic", true, "", true},    // 网络隔离已移除，但要给看得懂的理由
		{"nwic", true, "", true},
		{"isolated", true, "", true},
		{"mode=share", true, "shared", false},
		{"mode=none", true, "none", false},
		{"whatever", true, "", true},
	}
	for _, c := range cases {
		got, err := netSpec(c.raw, c.given)
		if c.wantErr {
			if err == nil {
				t.Errorf("netSpec(%q,%v) 应报错", c.raw, c.given)
				continue
			}
			// nwic 这类老写法不能只说「无法识别」，要说明功能已移除并给出替代
			if strings.Contains(strings.ToLower(c.raw), "nwic") || c.raw == "isolated" {
				if !strings.Contains(err.Error(), "已移除") || !strings.Contains(err.Error(), "-net") {
					t.Errorf("netSpec(%q) 的报错该说明移除与出路: %v", c.raw, err)
				}
			}
			continue
		}
		if err != nil {
			t.Errorf("netSpec(%q,%v): %v", c.raw, c.given, err)
			continue
		}
		if got != c.want {
			t.Errorf("netSpec(%q,%v) = %s，期望 %s", c.raw, c.given, got, c.want)
		}
	}
}

func TestBuildArgv(t *testing.T) {
	// 一段整体命令走容器 shell
	if got := buildArgv([]string{"ls -la | wc"}, -1); !reflect.DeepEqual(got,
		[]string{"/bin/sh", "-c", "ls -la | wc"}) {
		t.Errorf("整段命令应交给 sh: %v", got)
	}
	// 分开的 token 直接 exec
	if got := buildArgv([]string{"ls", "-la"}, 0); !reflect.DeepEqual(got, []string{"ls", "-la"}) {
		t.Errorf("分开的参数不该套 shell: %v", got)
	}
	// 单个可执行文件名不套 shell
	if got := buildArgv([]string{"uname"}, 0); !reflect.DeepEqual(got, []string{"uname"}) {
		t.Errorf("单命令不该套 shell: %v", got)
	}
	if buildArgv(nil, -1) != nil {
		t.Error("空参数应返回 nil")
	}
}

func TestNeedsShellAndNum(t *testing.T) {
	for _, s := range []string{"ls -la", "a|b", "a&&b", "$HOME", "a>b"} {
		if !needsShell(s) {
			t.Errorf("%q 应判为需要 shell", s)
		}
	}
	for _, s := range []string{"ls", "/usr/bin/uname", "a-b_c"} {
		if needsShell(s) {
			t.Errorf("%q 不该需要 shell", s)
		}
	}
	if !isNum("12") || isNum("1a") || isNum("") {
		t.Error("isNum 判断不对")
	}
}

func TestDefaultAliasFor(t *testing.T) {
	if got := defaultAliasFor("/data/local/tmp/ubuntu.ext4"); got != "ubuntu" {
		t.Errorf("defaultAliasFor = %q", got)
	}
	if got := defaultAliasFor("/x/y"); got != "y" {
		t.Errorf("defaultAliasFor = %q", got)
	}
}

func TestStateOfAndStartBlocker(t *testing.T) {
	alive := helperRolePid(t, "__daemon", "x")
	holder := helperRolePid(t, "__holder", "x")
	cases := []struct {
		desc string
		m    *inst.Meta
		want string
	}{
		{"正常运行", &inst.Meta{Name: "x", State: inst.StateRunning, DaemonPid: alive}, "running"},
		{"只剩 holder", &inst.Meta{Name: "x", State: inst.StateRunning, HolderPid: holder}, "running"},
		{"正在启动", &inst.Meta{Name: "x", State: inst.StateStarting, DaemonPid: alive}, "starting"},
		{"元数据说在跑但进程没了", &inst.Meta{Name: "x", State: inst.StateRunning, DaemonPid: 4000000}, "stale"},
		{"pid 被无关进程复用", &inst.Meta{Name: "x", State: inst.StateRunning, DaemonPid: os.Getpid()}, "stale"},
		{"干净停止", &inst.Meta{Name: "x", State: inst.StateStopped}, "stopped"},
	}
	for _, c := range cases {
		if got := stateOf(c.m); got != c.want {
			t.Errorf("%s: stateOf = %s，期望 %s", c.desc, got, c.want)
		}
	}
	cases2 := []struct {
		desc string
		m    *inst.Meta
		want block
	}{
		{"真在跑", &inst.Meta{Name: "x", State: inst.StateRunning, DaemonPid: alive}, blockRunning},
		{"残留 running 不该锁死", &inst.Meta{Name: "x", State: inst.StateRunning, DaemonPid: 4000000}, blockCleanup},
		{"pid 被复用不该锁死", &inst.Meta{Name: "x", State: inst.StateRunning, DaemonPid: os.Getpid()}, blockCleanup},
		{"别的别名的进程不算", &inst.Meta{Name: "x", State: inst.StateRunning,
			DaemonPid: helperRolePid(t, "__daemon", "y")}, blockCleanup},
		{"干净停止", &inst.Meta{Name: "x", State: inst.StateStopped}, blockOK},
	}
	for _, c := range cases2 {
		got, err := startBlocker(c.m)
		if err != nil {
			t.Errorf("%s: %v", c.desc, err)
			continue
		}
		if got != c.want {
			t.Errorf("%s: startBlocker = %v，期望 %v", c.desc, got, c.want)
		}
	}
}

// TestHelperProcess 不是测试，是给上面的用例当“假角色进程”的子进程主体。
func TestHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") != "1" {
		return
	}
	defer os.Exit(0)
	time.Sleep(3 * time.Minute)
}

// helperRolePid 启动一个命令行里带 <role> --name <别名> 的常驻子进程，返回它的 pid。
func helperRolePid(t *testing.T, role, name string) int {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=TestHelperProcess", "--", role, "--name", name)
	cmd.Env = append(os.Environ(), "GO_WANT_HELPER_PROCESS=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	})
	// exec 之后 /proc/<pid>/cmdline 才写成新内容，等一下再返回，否则判活会误报。
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if inst.CmdlineMatches(cmd.Process.Pid, role, name) {
			return cmd.Process.Pid
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("假角色进程 %s/%s 的 cmdline 一直没就位", role, name)
	return 0
}

func TestHelpCoversPrdForms(t *testing.T) {
	// 帮助里必须能看到 PRD 的两种写法，否则用户只知道规范形式
	root := newRoot()
	buf := &strings.Builder{}
	root.SetOut(buf)
	root.SetErr(buf)
	root.SetArgs([]string{"--help"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{"abox -n ubuntu enter", "exec=uname", "实例生命周期", "rootfs 制作",
		"进入已启动的实例"} {
		if !strings.Contains(out, want) {
			t.Errorf("帮助里缺少 %q\n%s", want, out)
		}
	}
}

func TestHelpGroupsEveryCommand(t *testing.T) {
	// 每个可见命令都必须落在某个分组里，否则会被塞进英文的 Additional Commands
	root := newRoot()
	buf := &strings.Builder{}
	root.SetOut(buf)
	root.SetErr(buf)
	root.SetArgs([]string{"--help"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "Additional Commands") {
		t.Errorf("有命令没分组，落进了 Additional Commands:\n%s", buf.String())
	}
}

// -fd 是单横线长开关（与 -net 同一套写法），必须能落到 cobra 的 --fd 上。
// pflag 会把 `-fd` 拆成 -f -d 组合，所以这层翻译是功能本身的一部分，不是兼容装饰。
func TestCompatFdFlag(t *testing.T) {
	got := normalizeFlags([]string{"start", "alpine-rootfs", "-n", "alpine", "--net", "-fd", "8080,3000"})
	want := []string{"start", "alpine-rootfs", "-n", "alpine", "--net", "--fd", "8080,3000"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("翻译结果 %v，期望 %v", got, want)
	}
	// `-fd=8080` 这种等号写法也要翻成 --fd=8080
	got = normalizeFlags([]string{"start", "-fd=8080", "-n", "a"})
	if got[1] != "--fd=8080" {
		t.Fatalf("等号写法没翻译: %v", got)
	}
}

// compat 重组 `abox -n X shell …` 时必须把带值的开关连值一起搬走。
// 只搬 `--rows` 而把 44 当会话号，尺寸就静默丢了——容器里的 PTY 停在 80x24，
// vim 按错误尺寸排版，症状看起来像渲染 bug。
func TestCompatShellSizeFlags(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   []string
		want string
	}{
		{"号在前", []string{"-n", "x", "shell", "2", "--rows", "44", "--cols", "133"},
			"shell|2|--rows|44|--cols|133|-n|x"},
		{"开关在前", []string{"-n", "x", "shell", "--rows", "60", "3"},
			"shell|3|--rows|60|-n|x"},
		{"不带尺寸", []string{"-n", "x", "shell", "7"}, "shell|7|-n|x"},
	} {
		got, ok := legacyInstanceOp(tc.in)
		if !ok {
			t.Fatalf("%s: 没被识别成实例操作", tc.name)
		}
		// 顺序不敏感：只要求集合一致，cobra 不关心开关与位置参数的相对次序
		if strings.Join(sortedTokens(got), "|") != strings.Join(sortedTokens(strings.Split(tc.want, "|")), "|") {
			t.Errorf("%s: 得到 %v，期望含 %v", tc.name, got, strings.Split(tc.want, "|"))
		}
	}
}

// exec 的 --rows 值不能被当成容器命令的一部分。
func TestCompatExecSizeFlagNotEatenByCommand(t *testing.T) {
	got, ok := legacyInstanceOp([]string{"-n", "x", "exec", "--tty", "--rows", "44", "stty", "size"})
	if !ok {
		t.Fatal("没被识别")
	}
	joined := strings.Join(got, " ")
	if !strings.Contains(joined, "--rows 44") {
		t.Fatalf("尺寸开关丢了: %v", got)
	}
	// 命令部分必须只剩 stty size
	idx := -1
	for i, a := range got {
		if a == "stty" {
			idx = i
		}
	}
	if idx < 0 || idx+1 >= len(got) || got[idx+1] != "size" || idx+2 != len(got) {
		t.Fatalf("容器命令被尺寸值污染: %v", got)
	}
}

func sortedTokens(in []string) []string {
	out := append([]string(nil), in...)
	sort.Strings(out)
	return out
}

// PRD 式写法里 -x 的值必须跟着开关走：`abox start -r 目录 -n x -x 'runsvdir'`
// 少了这一步，那个命令串会被当成位置参数（shell 或来源）吃掉。
func TestCompatInitFlagKeepsValue(t *testing.T) {
	got := compat([]string{"start", "-r", "/data/alpine-rootfs", "-n", "x", "-x", "runsvdir -P /etc/sv"})
	joined := strings.Join(got, " ")
	if !strings.Contains(joined, "-x runsvdir -P /etc/sv") {
		t.Fatalf("-x 的值被拆开了: %v", got)
	}
	got = compat([]string{"start", "-r", "/data/alpine-rootfs", "-n", "x", "--exec=nginx -g 'off;'", "--no-init"})
	joined = strings.Join(got, " ")
	if !strings.Contains(joined, "--exec=nginx -g 'off;'") || !strings.Contains(joined, "--no-init") {
		t.Fatalf("--exec= / --no-init 没原样透传: %v", got)
	}
}
