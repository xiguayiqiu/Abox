package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"abox/internal/daemon"
	"abox/internal/e2fs"
	"abox/internal/img"
	"abox/internal/inst"
	"abox/internal/loopdev"
	"abox/internal/mnt"
	"abox/internal/netcfg"

	"github.com/spf13/cobra"
	"golang.org/x/sys/unix"
)

// newDoctorCmd 自检当前环境能不能跑 abox，把失败原因说清楚。
func newDoctorCmd() *cobra.Command {
	var (
		image   string
		jsonOut bool
	)
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "自检运行环境（loop、ext4、SELinux、网络工具、状态目录）",
		Long: `逐项检查 abox 依赖的内核与系统条件，给出可执行的下一步。

启动失败、或者换一台设备不确定能不能用时先跑这个：
  abox doctor                       # 只看通用条件
  abox doctor -i /data/adb/abox/alpine.ext4    # 连这块磁盘一起检查
  abox doctor -i /data/adb/abox/alpine-rootfs # 连这个 rootfs 目录一起检查
  abox doctor -j                    # JSON，给外部程序用

输出在终端下按级别着色（通过绿 / 警告黄 / 不通过红 / 建议暗色）；
管道、重定向与 -j 始终是纯文本。ABOX_COLOR=0 强制关闭，=1 强制开启。`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			r := runDoctor(image)
			if jsonOut {
				data, _ := json.MarshalIndent(r, "", "  ")
				fmt.Println(string(data))
				return nil
			}
			printDoctor(r)
			return nil
		},
	}
	cmd.Flags().StringVarP(&image, "image", "i", "", "顺带检查这个 Ext4 磁盘或 rootfs 目录")
	cmd.Flags().BoolVarP(&jsonOut, "json", "j", false, "输出 JSON")
	return cmd
}

// check 是一条自检结果。
type check struct {
	Level string `json:"level"` // ok / warn / fail
	Name  string `json:"name"`
	Info  string `json:"info,omitempty"`
	Fix   string `json:"fix,omitempty"`
}

// doctorReport 是完整自检结果。
type doctorReport struct {
	Version string  `json:"version"`
	Checks  []check `json:"checks"`
	Fail    int     `json:"fail"`
	Warn    int     `json:"warn"`
}

func (r *doctorReport) add(level, name, info, fix string) {
	r.Checks = append(r.Checks, check{Level: level, Name: name, Info: info, Fix: fix})
	switch level {
	case "fail":
		r.Fail++
	case "warn":
		r.Warn++
	}
}

func runDoctor(image string) *doctorReport {
	r := &doctorReport{Version: Version}
	r.add("ok", "abox", fmt.Sprintf("%s，状态目录 %s", Version, inst.Home()), "")
	r.addKernelInfo()
	r.addNamespaces()
	r.addRoot()
	r.addExt4()
	r.addLoop()
	r.addTools()
	r.addHome()
	r.addNet()
	r.addInstances()
	if image != "" {
		r.addImage(image)
	}
	return r
}

// addNamespaces 逐项确认这台机器允许 abox 新建哪些命名空间。
//
// 探测靠 fork 一个 __nsprobe 子进程：unshare 由 Go 在 exec 之前调用，
// 探针起不来就说明这个空间被内核或 SELinux 拒了。「启动容器会话进程失败」
// 的根因基本都在这一行里。
func (r *doctorReport) addNamespaces() {
	if unix.Geteuid() != 0 {
		// 非 root 时四项都会 EPERM，报四行反而看不出重点，直接说明要提权。
		r.add("warn", "命名空间", "当前不是 root，无法探测（unshare 一律 EPERM）",
			"用 su 或 sudo 执行 abox doctor 才能看到真实结论；启动实例本来也需要 root")
		return
	}
	var refused []string
	for _, st := range daemon.ProbeNamespaces() {
		switch {
		case st.OK:
			r.add("ok", "命名空间 "+st.Key, st.Label+" 可用（"+st.Meaning+"）", "")
		case st.Key == "ipc" || st.Key == "uts":
			r.add("warn", "命名空间 "+st.Key, st.Label+" 建不起来："+st.Err,
				"不影响启动：abox 会自动退让，只是容器与 Android 共享"+nsSharedWhat(st.Key))
		default:
			r.add("fail", "命名空间 "+st.Key, st.Label+" 建不起来："+st.Err, nsFix(st.Key))
			refused = append(refused, st.Key)
		}
	}
	if len(refused) > 0 {
		r.add("fail", "启动能力", "这些启动实例必需的命名空间不可用: "+strings.Join(refused, ", "),
			"abox start 会在拉起容器会话进程时报错；按上面的逐项建议处理后再试")
	}
}

// nsSharedWhat 说明退让之后和 Android 共享的是什么。
func nsSharedWhat(key string) string {
	if key == "uts" {
		return "主机名"
	}
	return "System V IPC"
}

// nsFix 是每个命名空间被拒时的下一步。
func nsFix(key string) string {
	switch key {
	case "mount":
		return "确认已经 su 进 root 域（getenforce=Enforcing 时 shell 域不允许 unshare）；" +
			"或在 Magisk/APatch/KernelSU 里给这个 shell 放行"
	case "net":
		return "内核没编 CONFIG_NET_NS 或被策略拒绝：无网络模式（只有 lo）建不起来，" +
			"改用共享 Android 网络启动：abox start <磁盘或 -r 目录> -n <别名> -net"
	default:
		return "内核没编 " + strings.ToUpper(key) + "_NS：不影响使用"
	}
}

func (r *doctorReport) addKernelInfo() {
	var u unix.Utsname
	if err := unix.Uname(&u); err != nil {
		r.add("warn", "内核", "读取 uname 失败: "+err.Error(), "")
		return
	}
	rel := unix.ByteSliceToString(u.Release[:])
	machine := unix.ByteSliceToString(u.Machine[:])
	r.add("ok", "内核", rel+" / "+machine, "")
	out, err := exec.Command("uname", "-a").Output()
	if err == nil {
		r.Checks[len(r.Checks)-1].Info = cstr(out)
	}
}

func (r *doctorReport) addRoot() {
	uid := unix.Getuid()
	if uid != 0 {
		r.add("fail", "root 权限", fmt.Sprintf("当前 uid=%d", uid),
			"start / stop 需要 root：Android 上 su（Magisk/APatch/KernelSU），PC 上 sudo")
		return
	}
	label := "?"
	if b, err := os.ReadFile("/proc/self/attr/current"); err == nil {
		label = cstr(b)
	}
	enforce := ""
	if b, err := os.ReadFile("/sys/fs/selinux/enforce"); err == nil && len(b) > 0 {
		enforce = map[bool]string{true: "Enforcing", false: "Permissive"}[b[0] == '1']
	}
	info := "uid=0"
	if label != "" {
		info += "，SELinux 上下文 " + label
	}
	if enforce != "" {
		info += "（" + enforce + "）"
	}
	if enforce == "Enforcing" && strings.Contains(label, "shell") {
		r.add("warn", "root 权限", info,
			"Enforcing 且仍在 shell 域时，挂载 loop 与 chroot 可能被 SELinux 拒绝；"+
				"用 su 进入 root 域（magisk/apatch）再运行，或临时 setenforce 0 验证是不是策略问题")
		return
	}
	r.add("ok", "root 权限", info, "")
}

func (r *doctorReport) addExt4() {
	b, err := os.ReadFile("/proc/filesystems")
	if err != nil {
		r.add("warn", "ext4 支持", "读不到 /proc/filesystems: "+err.Error(), "")
		return
	}
	if strings.Contains(string(b), "ext4") {
		r.add("ok", "ext4 支持", "内核已支持 ext4", "")
		return
	}
	r.add("fail", "ext4 支持", "内核没有 ext4",
		"原厂内核通常自带；没有的话需要 modprobe ext4 或换带 ext4 的内核。"+
			"只用 rootfs 文件夹的话不需要 ext4：abox start -r <目录> -n <别名>")
}

func (r *doctorReport) addLoop() {
	st := loopdev.Probe("")
	nodeKind := "没有 /dev/loop* 也没有 /dev/block/loop* 节点"
	if n, ok := loopdev.FirstExistingNode(0); ok {
		switch {
		case strings.HasPrefix(n, "/dev/block/"):
			nodeKind = "设备节点在 /dev/block/loopN（Android 常见）"
		default:
			nodeKind = "设备节点在 /dev/loopN"
		}
	}
	ctlErr := loopdev.ControlProbe()
	if ctlErr != nil {
		r.add("fail", "loop 控制设备", "/dev/loop-control 不可用: "+ctlErr.Error(),
			"需要 root；或加载 loop 模块（modprobe loop / insmod loop.ko）；"+
				"磁盘用不了时可以改用 rootfs 文件夹：abox start -r <目录> -n <别名>")
		return
	}
	pool := ""
	switch {
	case st.Limit > 0 && !st.Dynamic:
		pool = fmt.Sprintf("；池子上限 %d（固定）", st.Limit)
	case st.Dynamic:
		pool = "；内核允许动态新建"
	}
	if st.Zombies > 0 {
		pool += fmt.Sprintf("；%d 个绑着已消失的文件（启动时会自动解绑回收）", st.Zombies)
	}
	info := fmt.Sprintf("%d 空闲 / %d 存在%s；%s", st.Free, st.Total, pool, nodeKind)
	switch {
	case st.Total == 0:
		r.add("fail", "loop 设备", "系统里一个 loop 设备都没有",
			"modprobe loop（部分内核参数 max_loop=0 且未动态创建时会出现）；"+
				"或者改用 rootfs 文件夹：abox start -r <目录> -n <别名>")
	case st.Free == 0 && st.Dynamic:
		r.add("warn", "loop 设备", info+"（现有设备全部被占用，启动时按 loop-control 扩容）",
			"启动顺序是 LOOP_CTL_GET_FREE → LOOP_CTL_ADD 新建 → 解绑回收僵尸绑定；"+
				"都不行就改用 rootfs 文件夹：abox start -r <目录> -n <别名>")
	case st.Free == 0 && st.Zombies > 0:
		r.add("warn", "loop 设备", info+"（没有空闲，但有僵尸绑定可回收）",
			"启动时 abox 会先 LOOP_CTL_REMOVE 拆掉绑着已消失文件的设备再复用；"+
				"手工做：su -c 'losetup -a' 找出 (deleted) 的条目后 losetup -d /dev/loopN")
	case st.Free == 0:
		r.add("fail", "loop 设备", fmt.Sprintf("%d 个 loop 设备全部被占用，内核不允许新建，也没有可回收的僵尸绑定；%s", st.Total, nodeKind),
			"原厂系统常见：APEX/系统镜像把 loop 占满了。先 abox ps 停掉自己的实例，或 losetup -d 释放；"+
				"系统占用无法释放时改用 rootfs 文件夹方式：abox start -r <目录> -n <别名>，它不需要 loop")
	default:
		r.add("ok", "loop 设备", info, "")
	}
	r.addLoopIO()
}

// addLoopIO 真做一次「绑定 → 读」：有设备号不代表这台机器的内核肯让 loop 读加密文件。
func (r *doctorReport) addLoopIO() {
	if os.Geteuid() != 0 {
		r.add("info", "loop 读写", "未自检（需要 root）", "su 之后再跑一次 abox doctor")
		return
	}
	err := loopdev.SelfTest(inst.StagingDir())
	switch {
	case err == nil:
		r.add("ok", "loop 读写", "绑定后能正常读出数据，磁盘方式可用", "")
	case errors.Is(err, loopdev.ErrIOBlocked):
		r.add("fail", "loop 读写", "能绑定但内核读写返回 I/O error（/data 用 fscrypt/inlinecrypt 加密的原机型就是这样）",
			"这台机器的磁盘方式不可用，改用 rootfs 目录：abox start -r <目录> -n <别名>（不需要 loop）")
	default:
		r.add("warn", "loop 读写", "自检失败: "+strings.ReplaceAll(err.Error(), "\n", " "),
			"abox check 看整体结论；仍想用磁盘可以先 abox img mkfs 重建这块盘")
	}
}

func (r *doctorReport) addTools() {
	var missing []string
	for _, t := range []string{"mke2fs", "resize2fs", "debugfs"} {
		if !img.HasTool(t) {
			missing = append(missing, t)
		}
	}
	switch {
	case len(missing) == 0:
		r.add("ok", "e2fsprogs", "mke2fs / resize2fs / debugfs 都有 —— "+e2fs.Describe(), "")
	case len(missing) == 3:
		r.add("warn", "e2fsprogs", "缺少 "+strings.Join(missing, ", ")+
			"：无法在本机制作磁盘（可以只在 PC 上做好再 push）\n  当前来源："+e2fs.Describe(),
			"Android 设备上 make e2fsprogs 后重新 make module / make app，把工具打进 abox；"+
				"PC 上装 e2fsprogs 包即可")
	default:
		r.add("warn", "e2fsprogs", "缺少 "+strings.Join(missing, ", ")+"（"+e2fs.Describe()+"）", "")
	}
}

func (r *doctorReport) addHome() {
	home := inst.Home()
	if err := inst.EnsureHome(); err != nil {
		r.add("fail", "状态目录", home+" 无法创建: "+err.Error(), "换 ABOX_HOME 到有写作的目录")
		return
	}
	st, err := os.Stat(home)
	if err != nil {
		r.add("fail", "状态目录", err.Error(), "")
		return
	}
	fs := fsName(home)
	info := fmt.Sprintf("%s（%s，属主 uid=%d）", home, fs, homeUID(st))
	if _, perr := inst.SocketPath("sample", "session.sock"); perr != nil {
		r.add("fail", "状态目录", info+"：路径太长", perr.Error())
		return
	}
	switch fs {
	case "tmpfs", "ramfs":
		r.add("fail", "状态目录", info+"：tmpfs 上挂不了 loop 设备",
			"把 ABOX_HOME 指到真实存储，Android 上用默认的 "+inst.HomeAndroid)
	default:
		if inst.HomeIsVolatile() {
			r.add("warn", "状态目录", info+"：这个位置会被系统在开机或闲置后清理",
				"实例状态与磁盘会凭空消失；改用 "+inst.HomeAndroid+
					"（su -c 'mkdir -p "+inst.HomeAndroid+"'），或 export ABOX_HOME 指过去")
		} else {
			r.add("ok", "状态目录", info, "")
		}
	}
	if legacy := inst.LegacyHome(); legacy != "" && dirHasData(legacy) {
		r.add("warn", "旧状态目录", legacy+" 里还有内容，而现在用的是 "+home,
			"重启后 /data/local/tmp 会被清空。搬迁：su -c 'mkdir -p "+home+" && mv "+legacy+
				"/* "+home+"/' && abox ps 确认实例还在")
	}
	if avail, total := fsSpace(home); total > 0 && avail < 1<<30 {
		r.add("warn", "剩余空间", fmt.Sprintf("%s 只剩 %s", home, img.FormatSize(int64(avail))),
			"发行版磁盘动辄几 GB，建议留 2G 以上")
	}
}

// dirHasData 判断旧状态目录里是否还留着 abox 的东西（实例注册表、磁盘、解包的工具）。
func dirHasData(dir string) bool {
	for _, sub := range []string{"instances", "e2fs", "bin"} {
		if st, err := os.Stat(filepath.Join(dir, sub)); err == nil && st.IsDir() {
			return true
		}
	}
	if ms, err := filepath.Glob(filepath.Join(dir, "*.ext4")); err == nil {
		return len(ms) > 0
	}
	return false
}

func (r *doctorReport) addNet() {
	// NAT 工具与 ip_forward 不再检查：网络隔离（veth + MASQUERADE）已移除，
	// 容器要么共享 Android 网络栈，要么只有 lo，两者都不碰转发规则。
	up := netcfg.UpstreamResolvers()
	r.add("ok", "DNS 上游", strings.Join(up, ", ")+
		"（启动时可 --dns 114.114.114.114,223.5.5.5 指定，或设 ABOX_DNS）", "")
}

func (r *doctorReport) addInstances() {
	list, err := inst.List()
	if err != nil {
		r.add("warn", "已登记实例", "读取失败: "+err.Error(), "")
		return
	}
	if len(list) == 0 {
		r.add("ok", "已登记实例", "无", "")
		return
	}
	var running, stale, badDNS []string
	for _, m := range list {
		state := stateOf(m)
		if state == "running" {
			running = append(running, m.Name)
			// 运行中的实例，容器里的 /etc/resolv.conf 就是这个文件 bind 过去的。
			if p := inst.ResolvConf(m.Name); exists(p) && !netcfg.HasNameserver(p) {
				badDNS = append(badDNS, m.Name)
			}
			continue
		}
		if leftoverMount(m) {
			stale = append(stale, m.Name)
		}
	}
	info := fmt.Sprintf("共 %d 个", len(list))
	if len(running) > 0 {
		info += "，运行中: " + strings.Join(running, ", ")
	}
	r.add("ok", "已登记实例", info, "")
	if len(stale) > 0 {
		r.add("fail", "残留挂载", "这些别名状态是 stopped 但挂载点还挂着: "+strings.Join(stale, ", "),
			"逐个 abox stop -n <别名>（会手工回收挂载与 loop 设备）")
	}
	if len(badDNS) > 0 {
		r.add("fail", "容器 DNS", "这些实例的 resolv.conf 里没有可用的 nameserver 行: "+
			strings.Join(badDNS, ", "),
			"容器里解析会直接报 bad address。先 abox stop 再 abox start 重启实例"+
				"（升级二进制后常驻进程还是旧的，resolv.conf 只在启动时生成）")
	}
}

// leftoverMount 判断停止状态的实例还占着挂载。
//
// rootfs 目录模式下目录本身不是挂载点，得看它下面那棵树。
func leftoverMount(m *inst.Meta) bool {
	root := m.Rootfs()
	if root == "" {
		return false
	}
	if m.FromDir() {
		return mnt.MountedUnder(root)
	}
	return mnt.Mounted(root)
}

// exists 只看路径在不在，用于区分“没有这个文件”和“文件内容不对”。
func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func (r *doctorReport) addImage(image string) {
	abs, err := filepath.Abs(image)
	if err != nil {
		r.add("fail", "磁盘", err.Error(), "")
		return
	}
	st, err := os.Stat(abs)
	if err != nil {
		r.add("fail", "磁盘", abs+" 不可用: "+err.Error(), "")
		return
	}
	if st.IsDir() {
		r.addImageDir(abs)
		return
	}
	r.add("ok", "磁盘", img.Show(abs), "")
	if !img.HasFS(abs) {
		r.add("fail", "磁盘文件系统", abs+" 里没有 ext4", "先 abox img mkfs "+abs)
		return
	}
	if dev, ok := loopdev.BoundDevice(abs); ok {
		r.add("warn", "磁盘占用", abs+" 当前挂在 "+dev+" 上（有实例正在用它）",
			"要并行开第二个实例请复制一块盘：abox img rootfs <来源> "+abs+" -o "+abs+".2")
	}
	if fs := fsName(abs); fs == "tmpfs" || fs == "ramfs" {
		r.add("fail", "磁盘位置", abs+" 在 "+fs+" 上，loop 设备无法绑定",
			"把磁盘放到 /data 之类的真实存储上")
	}
}

// addImageDir 自检一个 rootfs 目录来源（abox start -r）。
//
// 目录模式不碰 loop 与 ext4，所以要查的是另一件事：里面有没有发行版、
// 所在文件系统能不能 chroot。
func (r *doctorReport) addImageDir(dir string) {
	r.add("ok", "rootfs 目录", img.DirSummary(dir), "")
	if !img.DirLooksPopulated(dir) {
		r.add("fail", "rootfs 内容", dir+" 里找不到 /bin/sh、/etc/os-release、/usr/bin",
			"先把发行版解包进去：tar -xpf rootfs.tar.gz -C "+dir)
	}
	switch fs := fsName(dir); fs {
	case "fuse", "sdcardfs":
		r.add("fail", "目录位置", dir+" 在 "+fs+" 上，chroot 需要的权限与设备节点不支持",
			"把 rootfs 放到 /data 之类的真实存储上；sdcard 目录用 -s 共享进容器即可")
	case "tmpfs", "ramfs":
		r.add("warn", "目录位置", dir+" 在 "+fs+" 上：能跑，但重启就没了",
			"要长期使用请放到 /data 或 ext4 磁盘里")
	}
	if entries, err := os.ReadDir(dir); err == nil && len(entries) == 0 {
		r.add("fail", "目录内容", dir+" 是空目录", "先解包 rootfs，或改用 abox img rootfs 制作 ext4 磁盘")
	}
	if !img.DirHasShell(dir) {
		r.add("warn", "/bin/sh", "容器里没有 /bin/sh，exec 与 shell 会失败",
			"确认 rootfs 解包完整（很多 tar 包解开后根在子目录里，需要 -r 指向那一层）")
	}
}

// printDoctor 按级别渲染结果（终端下带颜色，管道与 -j 输出保持纯文本）。
func printDoctor(r *doctorReport) {
	mark := map[string]string{"ok": " OK ", "warn": "WARN", "fail": "FAIL", "info": "INFO"}
	fmt.Printf("%s %s\n\n", paint("bold", "abox 环境自检"), paint("dim", r.Version))
	for _, c := range r.Checks {
		fmt.Printf("  %s %s %s\n", paintMark(c.Level, mark[c.Level]), paint("bold", padTo(c.Name, 12)), c.Info)
		if c.Fix != "" {
			fmt.Printf("         %s\n", paint("dim", "-> "+c.Fix))
		}
	}
	fmt.Printf("\n结论：%s 项通过，%s 项警告，%s 项不通过\n",
		paintCount("ok", len(r.Checks)-r.Fail-r.Warn), paintCount("warn", r.Warn), paintCount("fail", r.Fail))
	if r.Fail > 0 {
		fmt.Println(paint("fail", "有不通过项时 abox start 大概率会失败") + "；按上面的 -> 建议处理后再试。")
	}
}

// cstr 去掉内核文件里常见的结尾 NUL 与空白：/proc/self/attr/current 这类
// 内容带 \0，混进输出会让管道把结果当二进制文件。
func cstr(b []byte) string {
	return strings.Trim(strings.TrimRight(string(b), "\x00"), " \t\r\n")
}

// homeUID 取目录属主。os.Stat 返回的是 syscall.Stat_t，不是 unix.Stat_t。
func homeUID(st os.FileInfo) int {
	if sys, ok := st.Sys().(*syscall.Stat_t); ok {
		return int(sys.Uid)
	}
	return -1
}

// fsName 返回路径所在文件系统的名子（认不出的魔数返回十六进制）。
func fsName(path string) string {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return "unknown"
	}
	magic := st.Type
	// Linux statfs 魔数在不同架构上可能是 int64/uint64，统一成 uint64 比较。
	m := uint64(magic)
	switch m {
	case 0x01021994:
		return "tmpfs"
	case 0xef53:
		return "ext4"
	case 0x4d446263:
		return "btrfs"
	case 0x58465342:
		return "xfs"
	case 0x9fa0:
		return "proc"
	case 0x65735546:
		return "fuse"
	case 0x794c7630:
		return "overlay"
	case 0xf97cff8c:
		return "fusectl"
	case 0x012ff7b4:
		return "selinuxfs"
	case 0xbeefbacd:
		return "sdcardfs"
	case 0xf2f52010:
		return "f2fs"
	}
	return "fs-0x" + strconv.FormatUint(m, 16)
}

// fsSpace 返回路径所在文件系统的可用与总容量。
func fsSpace(path string) (avail, total uint64) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return 0, 0
	}
	return uint64(st.Bavail) * uint64(st.Bsize), uint64(st.Blocks) * uint64(st.Bsize)
}
