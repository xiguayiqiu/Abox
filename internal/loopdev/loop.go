// Package loopdev 把 ext4 镜像文件挂成 loop 块设备，供 abox start 使用。
package loopdev

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

type syscallStat = syscall.Stat_t

// ErrIOBlocked 表示 loop 设备能绑定、但内核读写直接失败。
//
// 加密的 /data（fscrypt + inlinecrypt，原厂机型常见）上会出现这种情况：
// losetup 成功、sysfs 里也认了这个文件，可读写的 bio 却全部 EIO。
// 这不是 abox 能绕过去的，唯一出路是不用 loop 的目录模式。
var ErrIOBlocked = errors.New("loop 设备能绑定但内核读写返回 I/O error")

const (
	loopSetFd        = unix.LOOP_SET_FD // 老内核的兜底绑定方式
	loopClrFd        = unix.LOOP_CLR_FD // 解绑
	maxProbeLoopDevs = 128              // 依次探测到 127
	maxAddedLoopDevs = 8                // 自己建设备时的上限
	getFreeTries     = 4                // GET_FREE 拿到正在释放的设备时重试几次
)

// Attach 把镜像挂到一个空闲 loop 设备，返回内核认得的设备路径。
//
// 刻意不用 LO_FLAGS_AUTOCLEAR：自动清理的设备在内核真正放开之前仍可能被
// LOOP_CTL_GET_FREE 发回来，紧接着的 LOOP_CONFIGURE 就会 EBUSY；
// 释放交给守护进程显式的 LOOP_CLR_FD + 重试。
func Attach(image string, readOnly bool) (string, error) {
	ensureModule()
	FreeBacking(image)
	if dev, bound := BoundDevice(image); bound {
		return "", fmt.Errorf("镜像 %s 仍被 %s 占用（另一个实例还挂着它，或上次没清理干净）", image, dev)
	}
	img, err := os.OpenFile(image, os.O_RDWR, 0)
	if err != nil {
		img, err = os.Open(image)
		if err != nil {
			return "", fmt.Errorf("打开镜像失败: %w", err)
		}
		readOnly = true
	}
	defer img.Close()
	st, err := img.Stat()
	if err != nil {
		return "", err
	}
	if !st.Mode().IsRegular() {
		return "", fmt.Errorf("%s 不是普通文件", image)
	}
	dev, note, err := acquire(int(img.Fd()), readOnly, image)
	if err != nil {
		if errors.Is(err, unix.ENOTBLK) {
			return "", fmt.Errorf("镜像 %s 位于 tmpfs/内存盘上，loop 设备挂不了；"+
				"请用 ABOX_HOME 把状态目录指到真实存储（Android 上默认已在 /data/adb/abox）", image)
		}
		if errors.Is(err, unix.EACCES) || errors.Is(err, unix.EPERM) {
			return "", fmt.Errorf("无权限操作 loop 设备（SELinux 或需要 root）: %w", err)
		}
		return "", err
	}
	if note != "" {
		fmt.Fprintf(os.Stderr, "abox: %s\n", note)
	}
	return dev, nil
}

// acquire 按 loop-control 的优先级要一个设备并把镜像绑上去，返回设备路径与说明。
//
// 四条路按顺序走，全走完才认输——「loop 被 APEX 占满」在动态内核上从来不是死路：
//  1. LOOP_CTL_GET_FREE：内核给空闲号（池子里没有且允许动态时它自己会新建）；
//  2. LOOP_CTL_ADD：GET_FREE 明确说没了，就按上限往池子里加新序号；
//  3. 解绑回收：把「绑着已消失文件」的僵尸设备（崩溃/断电/镜像改名留下的）用
//     LOOP_CLR_FD 解开，序号立刻当空闲槽复用。挂载中或被别人握着会 EBUSY，不误伤；
//  4. 扫描 /dev 与 /dev/block 下已有节点：/dev/loop-control 打不开的老内核/无 root 场景。
func acquire(imgFd int, readOnly bool, image string) (dev string, note string, err error) {
	var tried []string
	ioBlocked := false
	ctl, ctlErr := openControl()
	if ctlErr != nil {
		tried = append(tried, "/dev/loop-control 打不开: "+ctlErr.Error())
	} else {
		defer ctl.close()

		for attempt := 0; attempt < getFreeTries; attempt++ {
			n, ferr := ctl.getFree()
			if ferr != nil {
				tried = append(tried, "LOOP_CTL_GET_FREE: "+ferr.Error())
				break
			}
			d, berr := bindIndex(n, imgFd, readOnly, image)
			if berr == nil {
				return d, "", nil
			}
			tried = append(tried, fmt.Sprintf("loop%d 绑定失败: %v", n, berr))
			if errors.Is(berr, ErrIOBlocked) {
				ioBlocked = true
			}
			if !errors.Is(berr, unix.EBUSY) {
				break
			}
			// 拿到的号其实还被占着（多半是别人的 AUTOCLEAR 还没走完）：等一下再问。
			time.Sleep(150 * time.Millisecond)
		}

		if d, n, gerr := grow(ctl, imgFd, readOnly, image); gerr == nil {
			return d, fmt.Sprintf("loop 池已满，用 LOOP_CTL_ADD 新建了 loop%d", n), nil
		} else {
			tried = append(tried, "LOOP_CTL_ADD: "+gerr.Error())
			if errors.Is(gerr, ErrIOBlocked) {
				ioBlocked = true
			}
		}

		got := ctl.reclaim()
		if len(got) == 0 {
			tried = append(tried, "没有可回收的僵尸绑定")
		} else {
			names := make([]string, 0, len(got))
			for _, n := range got {
				names = append(names, "loop"+strconv.Itoa(n))
			}
			tried = append(tried, fmt.Sprintf("回收了 %d 个失效绑定（%s）", len(got), strings.Join(names, ", ")))
			for _, n := range got {
				d, berr := bindIndex(n, imgFd, readOnly, image)
				if berr == nil {
					return d, fmt.Sprintf("回收了 %d 个绑着已消失文件的 loop 设备：%s", len(got), strings.Join(names, ", ")), nil
				}
				if errors.Is(berr, ErrIOBlocked) {
					ioBlocked = true
				}
			}
		}
	}

	for _, cand := range scanNodes() {
		d, berr := bind(cand, imgFd, readOnly, image)
		if berr == nil {
			return d, "", nil
		}
		if errors.Is(berr, ErrIOBlocked) {
			ioBlocked = true
		}
	}
	if ioBlocked {
		// 绑定都成功、一读就 EIO：这是内核不允许把 loop 叠在这台机器的文件上，
		// 换设备号也没用，直接给出结论，别让调用方以为再重试几次就行。
		return "", "", fmt.Errorf("%w：这台机器的内核不能用 loop 挂载该位置的文件"+
			"（/data 用了 fscrypt/inlinecrypt 加密时就是这样）。\n"+
			"  出路是用不依赖 loop 的目录模式：abox start -r <rootfs 目录> -n <别名>", ErrIOBlocked)
	}
	return "", "", fmt.Errorf("分配 loop 设备失败: %w%s", errNoDevice(tried), Explain(image, 0))
}

// errNoDevice 把「试过哪几条路」拼进错误里，排查时不用再去猜是不是没 root。
func errNoDevice(tried []string) error {
	if len(tried) == 0 {
		return errors.New("没有可用的 loop 设备")
	}
	return fmt.Errorf("没有可用的 loop 设备（已尝试：%s）", strings.Join(tried, "；"))
}

// grow 用 LOOP_CTL_ADD 扩池并绑定，返回设备路径与新建的序号。
func grow(ctl *control, imgFd int, readOnly bool, image string) (string, int, error) {
	limit, dynamic := ctl.poolLimit()
	high := highestIndex()
	if high+1 >= limit {
		return "", 0, fmt.Errorf("已到内核上限 %d（现有 %d 个）", limit, high+1)
	}
	top := high + maxAddedLoopDevs
	if top >= limit {
		top = limit - 1
	}
	var last error
	for i := high + 1; i <= top; i++ {
		if err := ctl.add(i); err != nil {
			last = err
			if !dynamic && errors.Is(err, unix.EINVAL) {
				break // 固定 max_loop 的内核不让加，再试也是同样结果
			}
			continue
		}
		if !waitForExists(i) {
			last = fmt.Errorf("loop%d 内核里没建出来", i)
			continue
		}
		d, err := bindIndex(i, imgFd, readOnly, image)
		if err == nil {
			return d, i, nil
		}
		last = err
	}
	if last == nil {
		last = errors.New("内核没有接受新设备")
	}
	return "", 0, last
}

// bindIndex 先保证设备节点在（必要时按内核分配的设备号补 mknod），再绑定镜像。
func bindIndex(n, imgFd int, readOnly bool, image string) (string, error) {
	dev, err := ensureNode(n)
	if err != nil {
		return "", err
	}
	return bind(dev, imgFd, readOnly, image)
}

// SelfTest 做一次真实的自检：写一个小文件、绑上 loop、读一次，再释放。
//
// 只看 loop 设备数量会给出错误结论：有些原厂内核（/data 用 fscrypt+inlinecrypt 的机型）
// 允许绑定但每个 bio 都回 EIO，只有真读一次才知道。返回 nil 表示磁盘模式现在能用。
func SelfTest(dir string) error {
	if dir == "" {
		dir = os.TempDir()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	probe := filepath.Join(dir, "loop-probe.img")
	f, err := os.OpenFile(probe, os.O_CREATE|os.O_TRUNC|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(make([]byte, 1<<20)); err != nil {
		f.Close()
		os.Remove(probe)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(probe)
		return err
	}
	defer os.Remove(probe)
	dev, err := Attach(probe, true)
	if err != nil {
		return err
	}
	_ = Detach(dev)
	return nil
}

// Explain 在分配失败后补一句“到底是没设备还是被占着”，并给出可执行的下一步。
//
// 原厂 Android 内核上 loop 设备常被 APEX 挂载占满，光看 EBUSY 分不出这两种情况。
func Explain(image string, tried int) string {
	st := Scan(maxProbeLoopDevs)
	var b strings.Builder
	fmt.Fprintf(&b, "\n  loop 设备：%d 个可用 / %d 个存在", st.Free, st.Total)
	if tried > 0 {
		fmt.Fprintf(&b, "（本次试过 %d 个）", tried)
	}
	if busy := st.BackingOf(image); busy != "" {
		fmt.Fprintf(&b, "\n  这块镜像已经挂在 %s 上：先 abox ps 找到占用它的别名并 abox stop，"+
			"或手工 losetup -d %s", busy, busy)
		return b.String()
	}
	if st.Free == 0 {
		b.WriteString("\n  没有空闲 loop 设备（常见于原厂系统：APEX 把 loop0-loopN 占满了）。")
		if len(st.BusyExamples) > 0 {
			fmt.Fprintf(&b, " 现有占用举例：%s", strings.Join(st.BusyExamples, ", "))
		}
		b.WriteString("\n  abox 已经依次试过 LOOP_CTL_GET_FREE / LOOP_CTL_ADD 扩容 / LOOP_CTL_REMOVE 回收；")
		b.WriteString("\n  看细节用 abox doctor，或者直接改用 rootfs 文件夹方式：" +
			"abox start -r <rootfs 目录> -n <别名>，它不需要 loop 设备。")
	}
	return b.String()
}

// ScanStats 是一次 loop 设备扫描的结果。
type ScanStats struct {
	Total        int
	Free         int
	Bound        int
	BusyExamples []string
	nodes        map[int]string
	backings     map[int]string
}

// Status 是对「这台机器现在能不能用 loop 设备」的结论。
type Status struct {
	Free    int      // 现有空闲设备数
	Total   int      // 内核里存在的设备数
	Busy    []string // 占用举例（loopN=路径）
	Dynamic bool     // 内核允许动态新建（max_loop=0）
	Holder  string   // 目标镜像当前挂在哪个设备上（解绑后可复用）
	Ctl     bool     // /dev/loop-control 能否打开（不能就只能扫节点）
	Limit   int      // 内核允许的池子上限，读不到时为 0
	Zombies int      // 绑着已消失文件的设备数，可以用 LOOP_CTL_REMOVE 回收
}

// Usable 判断现在能不能拿到一个可用设备：有空位的、那块盘自己还挂着能回收的、
// 内核允许动态新建的、或者存在可回收僵尸绑定的，都算能。
func (s Status) Usable() bool {
	return s.Free > 0 || s.Holder != "" || s.Dynamic || s.Zombies > 0
}

// Probe 分析当前系统有没有可用的空闲 loop 设备，不产生任何副作用。
//
// 原厂 Android 上 loop 常被 APEX 占满，先问一次比在 Attach 里把 128 个节点试完
// 再报一个 EBUSY 有用得多：能立刻给出「改用 -r 目录模式」这条路。
func Probe(image string) Status {
	st := Scan(maxProbeLoopDevs)
	s := Status{Free: st.Free, Total: st.Total, Busy: st.BusyExamples, Dynamic: dynamicPool()}
	if ctl, err := openControl(); err == nil {
		s.Ctl = true
		s.Limit, s.Dynamic = ctl.poolLimit()
		// 僵尸数始终要报：即使现在还有空位，它们也是永久占着槽位的浪费。
		s.Zombies = countZombies()
		ctl.close()
	}
	if image != "" {
		s.Holder = st.BackingOf(image)
	}
	return s
}

// countZombies 数一下有多少设备绑着已经不存在的文件（可被 LOOP_CTL_REMOVE 回收）。
func countZombies() int {
	n := 0
	for i := 0; i < maxProbeLoopDevs; i++ {
		if exists(i) {
			if _, dead := zombie(i); dead {
				n++
			}
		}
	}
	return n
}

// Unavailable 是「没有可用 loop 设备」的统一说法，预检与真正分配失败共用。
func (s Status) Unavailable() error {
	var b strings.Builder
	switch {
	case s.Total == 0 && !s.Ctl:
		b.WriteString("未发现可用 loop 设备：/dev/loop-control 打不开，内核里一个 loop 设备都没有")
		b.WriteString("（Android 上先 su；或加载 loop 模块：modprobe loop / insmod loop.ko）")
	case s.Total == 0:
		b.WriteString("未发现可用 loop 设备：内核里一个 loop 设备都没有")
		b.WriteString("（LOOP_CTL_GET_FREE 与 LOOP_CTL_ADD 都没给出设备；" +
			"Android 上先 su，或加载 loop 模块：modprobe loop / insmod loop.ko）")
	default:
		fmt.Fprintf(&b, "未发现可用 loop 设备：%d 个全部被占用", s.Total)
		if s.Limit > 0 {
			fmt.Fprintf(&b, "，内核池子上限 %d，不允许再新建", s.Limit)
		} else {
			b.WriteString("，内核也不允许再动态新建")
		}
	}
	if len(s.Busy) > 0 {
		fmt.Fprintf(&b, "（占用举例：%s）", strings.Join(s.Busy, ", "))
	}
	if s.Zombies > 0 {
		fmt.Fprintf(&b, "\n  另有 %d 个设备绑着已经消失的文件，可回收：%s",
			s.Zombies, "su -c 'losetup -d /dev/loopN'（abox 启动时会自动回收，无需手工）")
	}
	b.WriteString("\n  请改用 rootfs 文件夹方式启动，它完全不需要 loop 设备：\n" +
		"    abox start -r <rootfs 目录> -n <别名>\n" +
		"  目录就是发行版官方 tar 包解出来的那一层，例如\n" +
		"    tar -xpf alpine.tar.gz -C /data/adb/abox/alpine-rootfs\n" +
		"    abox start -r /data/adb/abox/alpine-rootfs -n alpine")
	if s.Total > 0 {
		b.WriteString("\n  想继续用磁盘也可以先腾设备：abox ps 找出没在用的别名后 abox stop；" +
			"系统镜像占用的 loop 无法释放时只能走目录模式")
	}
	return errors.New(b.String())
}

// dynamicPool 报告内核是否允许动态增加 loop 设备：/sys/module/loop/parameters/max_loop
// 为 0 表示不限量（LOOP_CTL_ADD / GET_FREE 会自己扩），读不到时按允许处理，
// 真正的判断交给 LOOP_CTL_ADD 的返回值。
func dynamicPool() bool {
	b, err := os.ReadFile("/sys/module/loop/parameters/max_loop")
	if err != nil {
		return true
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		return true
	}
	return n == 0
}

// BackingOf 返回该镜像当前挂在哪个设备上（没挂则空）。
func (s ScanStats) BackingOf(image string) string {
	abs, err := filepath.Abs(image)
	if err != nil {
		abs = image
	}
	for i, bp := range s.backings {
		if bp == abs || strings.HasPrefix(bp, abs+" (deleted)") {
			if dev, ok := s.nodes[i]; ok {
				return dev
			}
			return "loop" + strconv.Itoa(i)
		}
	}
	return ""
}

// Device 是一个已绑定镜像的 loop 设备。
type Device struct {
	Dev     string `json:"dev"`
	Backing string `json:"backing"`
}

// Devices 返回扫描到的已绑定设备，按 loop 序号排序。
//
// abox umount 用它找「不属于任何别名」的残留绑定：崩溃或断电之后，
// 挂载已经没了但 loop 还绑着，下一次分配就 EBUSY。
func (s ScanStats) Devices() []Device {
	out := make([]Device, 0, len(s.backings))
	for i, bp := range s.backings {
		dev, ok := s.nodes[i]
		if !ok {
			dev = "/sys/class/block/loop" + strconv.Itoa(i)
		}
		out = append(out, Device{Dev: dev, Backing: bp})
	}
	sort.Slice(out, func(i, j int) bool { return index(out[i].Dev) < index(out[j].Dev) })
	return out
}

// BoundDevices 只关心「现在被占用的设备」，供残留检查使用。
func BoundDevices() []Device { return Scan(maxProbeLoopDevs).Devices() }

// Scan 枚举系统里的 loop 设备，统计空闲与占用情况。
func Scan(limit int) ScanStats {
	st := ScanStats{nodes: make(map[int]string), backings: make(map[int]string)}
	for i := 0; i < limit; i++ {
		if !exists(i) {
			continue // 内核里没有这个设备，节点是残留也不算
		}
		if dev, ok := firstNode(i); ok {
			st.nodes[i] = dev
		}
		st.Total++
		bp, busy := backingOf(i)
		if !busy {
			st.Free++
			continue
		}
		st.Bound++
		if bp != "" {
			st.backings[i] = bp
		}
		if len(st.BusyExamples) < 3 {
			label := fmt.Sprintf("loop%d", i)
			if bp != "" {
				label += "=" + trimPath(bp)
			} else {
				label += "=已绑定(路径读不到)"
			}
			st.BusyExamples = append(st.BusyExamples, label)
		}
	}
	return st
}

func trimPath(p string) string {
	if len(p) > 34 {
		return "..." + p[len(p)-31:]
	}
	return p
}

// exists 以内核为准：/sys/class/block/loopN 存在才说明真有这么个设备。
//
// 只看设备节点会踩坑——我们曾经为没有内核设备的序号 mknod 过节点，
// 之后每次分配都会选中这种“假设备”并报 ENXIO。
func exists(n int) bool {
	_, err := os.Stat("/sys/class/block/loop" + strconv.Itoa(n))
	return err == nil
}

// firstNode 返回该序号实际存在的设备节点（内核设备必须真的在）。
func firstNode(n int) (string, bool) {
	if !exists(n) {
		return "", false
	}
	for _, p := range nodePaths(n) {
		if _, err := os.Stat(p); err == nil {
			return p, true
		}
	}
	return "", false
}

// scanNodes 扫描系统里已存在且未绑定的设备节点（loop-control 不可用时的兜底）。
//
// 只认 /sys/class/block/loopN 存在的序号：节点可能是残留的假设备，
// 选中它打开只会拿到 ENXIO。
func scanNodes() []string {
	seen := make(map[string]bool)
	out := make([]string, 0, 16)
	for i := 0; i < maxProbeLoopDevs && len(out) < 16; i++ {
		if _, bound := backingOf(i); bound {
			continue
		}
		dev, ok := firstNode(i)
		if !ok || seen[dev] {
			continue
		}
		seen[dev] = true
		out = append(out, dev)
	}
	return out
}

// nodePaths 返回某个 loop 序号可能存在的设备路径，按可用性排序。
//
// Android 的 devtmpfs 把块设备建在 /dev/block/loopN；手动 mknod 出来的 /dev/loopN
// 在这类内核上打开会 ENXIO，所以 /dev/block 优先。PC 上 udev 建的 /dev/loopN 也照样支持。
func nodePaths(n int) []string {
	name := "loop" + strconv.Itoa(n)
	return []string{filepath.Join("/dev/block", name), filepath.Join("/dev", name)}
}

// waitForExists 给 devtmpfs/sysfs 一点时间把新设备建出来。
func waitForExists(n int) bool {
	for i := 0; i < 10; i++ {
		if exists(n) {
			return true
		}
		time.Sleep(50 * time.Millisecond)
	}
	return exists(n)
}

// highestIndex 返回当前已存在的最大 loop 序号。
func highestIndex() int {
	high := -1
	for i := 0; i < maxProbeLoopDevs; i++ {
		if exists(i) {
			high = i
		}
	}
	return high
}

// ensureNode 找到（必要时补建）设备节点。
//
// 关键：节点必须用内核真正分配的设备号。loop 的次设备号不是序号本身
// （内核按 index*8 之类分配，loop116 可能是 7:928），
// 用 (7, 序号) mknod 出来的节点打开只会 ENXIO，还会在 /dev 里留下永久垃圾。
func ensureNode(n int) (string, error) {
	major, minor, err := sysDev(n)
	if err != nil {
		return "", err
	}
	want := unix.Mkdev(major, minor)
	for _, p := range nodePaths(n) {
		st, err := os.Stat(p)
		if err != nil {
			continue
		}
		if dev, ok := nodeRdev(st); ok && dev == want {
			return p, nil
		}
		// 设备号对不上：多半是早期版本 mknod 错的残留，删掉重建。
		_ = os.Remove(p)
	}
	dir := "/dev/block"
	if st, err := os.Stat("/dev/block"); err != nil || !st.IsDir() {
		dir = "/dev"
	}
	target := filepath.Join(dir, "loop"+strconv.Itoa(n))
	// devtmpfs 会在设备新建后异步补节点，和我们的 mknod 抢：抢输了直接用它的，
	// 节点设备号对不上（早期版本 mknod 错的残留）就删掉重来一次。
	for attempt := 0; attempt < 3; attempt++ {
		err := unix.Mknod(target, unix.S_IFBLK|0o660, int(want))
		if err == nil {
			return target, nil
		}
		if !errors.Is(err, unix.EEXIST) {
			return "", fmt.Errorf("创建 %s（设备号 %d:%d）失败: %w", target, major, minor, err)
		}
		st, serr := os.Stat(target)
		if serr != nil {
			time.Sleep(50 * time.Millisecond) // 正建到一半，等一下再看
			continue
		}
		if dev, ok := nodeRdev(st); ok && dev == want {
			return target, nil
		}
		_ = os.Remove(target)
	}
	return "", fmt.Errorf("%s 一直是设备号不对的残留节点（内核要 %d:%d）", target, major, minor)
}

// sysDev 读内核给 loopN 分配的主/次设备号。
func sysDev(n int) (major, minor uint32, err error) {
	b, err := os.ReadFile(fmt.Sprintf("/sys/class/block/loop%d/dev", n))
	if err != nil {
		return 0, 0, fmt.Errorf("内核里没有 loop%d 设备: %w", n, err)
	}
	maj, min, ok := strings.Cut(strings.TrimSpace(string(b)), ":")
	if !ok {
		return 0, 0, fmt.Errorf("解析 loop%d 设备号失败: %q", n, string(b))
	}
	mv, err1 := strconv.ParseUint(maj, 10, 32)
	nv, err2 := strconv.ParseUint(min, 10, 32)
	if err1 != nil || err2 != nil {
		return 0, 0, fmt.Errorf("解析 loop%d 设备号失败: %q", n, string(b))
	}
	return uint32(mv), uint32(nv), nil
}

// nodeRdev 取节点自身携带的设备号。
func nodeRdev(st os.FileInfo) (uint64, bool) {
	sys, ok := st.Sys().(*syscallStat)
	if !ok || sys == nil {
		return 0, false
	}
	return sys.Rdev, true
}

// ensureModule 尽力准备好 loop 支持：编译成模块时可能要加载。失败不致命，
// 后面的 ioctl 会给出真正的错误。
func ensureModule() {
	if _, err := os.Stat("/sys/module/loop"); err == nil {
		return
	}
	if _, err := exec.LookPath("modprobe"); err == nil {
		_ = exec.Command("modprobe", "loop").Run()
	}
}

// bind 在指定 loop 设备节点上绑定镜像 fd，并把镜像路径写进内核。
//
// 路径必须记上：`losetup -a` 和僵尸判断都读它，缺了就只能看到「已绑定但说不出文件」。
func bind(dev string, imgFd int, readOnly bool, image string) (string, error) {
	lf, err := os.OpenFile(dev, os.O_RDWR, 0)
	if err != nil {
		return "", err
	}
	defer lf.Close()
	// LOOP_CONFIGURE 由内核自己回填 inode/device，只需要 fd、块大小和名字。
	conf := &unix.LoopConfig{Fd: uint32(imgFd), Size: 512}
	setLoopName(&conf.Info, image)
	err = unix.IoctlLoopConfigure(int(lf.Fd()), conf)
	if err == nil {
		return dev, verifyIO(dev)
	}
	if errors.Is(err, unix.EBUSY) {
		// 上一次实例留下的占用：先解绑再试一次。
		_ = detachFd(int(lf.Fd()))
		if err = unix.IoctlLoopConfigure(int(lf.Fd()), conf); err == nil {
			return dev, verifyIO(dev)
		}
	}
	if e2 := unix.IoctlSetInt(int(lf.Fd()), loopSetFd, imgFd); e2 != nil {
		return "", errors.Join(err, e2)
	}
	recordBacking(int(lf.Fd()), image)
	return dev, verifyIO(dev)
}

// verifyIO 从 loop 节点读一次数据：绑定成功不代表内核真能通过它访问镜像。
//
// 失败时返回包装了 ErrIOBlocked 的错误，调用方据此换下一个设备或明确放弃，
// 而不是把 EIO 留给 mount 去撞（那时已经看不出是 loop 的问题还是文件系统的问题）。
// 读不通就顺手解绑：否则会留下「绑着但没用」的设备，
// 自检跑几次就把 loop 池占满（真机上调了 25 次 check 就积了 25 个绑定）。
func verifyIO(dev string) error {
	f, err := os.OpenFile(dev, os.O_RDONLY, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	var buf [4096]byte
	if _, err := f.ReadAt(buf[:], 0); err != nil && !errors.Is(err, io.EOF) {
		_ = detachFd(int(f.Fd()))
		if errors.Is(err, unix.EIO) {
			return fmt.Errorf("%w（%s）: %w", ErrIOBlocked, dev, err)
		}
		return err
	}
	return nil
}

// setLoopName 把镜像路径填进 loop_info64（内核字段是 64 字节，超长就截断，
// 所以 zombie() 认不出完整路径时会保守处理）。
func setLoopName(info *unix.LoopInfo64, image string) {
	_ = copy(info.File_name[:], image)
}

// recordBacking 给走 LOOP_SET_FD 兜底的老内核补一次状态，把路径写进去。
// 先读回现有信息再改，免得把 offset/flags 清零。
func recordBacking(fd int, image string) {
	info, err := unix.IoctlLoopGetStatus64(fd)
	if err != nil || info == nil {
		return
	}
	setLoopName(info, image)
	_ = unix.IoctlLoopSetStatus64(fd, info)
}

// backingOf 返回设备绑定的镜像路径与是否被占用。
func backingOf(n int) (string, bool) {
	p := backingPath(n)
	if p != "" {
		return p, true
	}
	// sysfs 的 backing_file 可能读不到（SELinux 限制）或滞后，
	// 再问一次内核：losetup -a 用的就是 LOOP_GET_STATUS64。
	return p, statusBound(n)
}

// statusBound 用 LOOP_GET_STATUS64 判断设备是否已经绑定了文件。
//
// 原厂设备上常见“僵尸空闲”：sysfs 的 size 是 0、backing_file 读不到，
// 但内核里这个 loop 设备还绑着一个已消失的 inode，直接 LOOP_CONFIGURE 会 EBUSY。
func statusBound(n int) bool {
	dev, ok := firstNode(n)
	if !ok {
		return false
	}
	f, err := os.OpenFile(dev, os.O_RDWR, 0)
	if err != nil {
		return false
	}
	defer f.Close()
	st, err := unix.IoctlLoopGetStatus64(int(f.Fd()))
	if err != nil {
		return false
	}
	return st != nil && st.Device != 0
}

// backingPath 返回某个 loop 设备当前绑定的镜像路径。
func backingPath(n int) string {
	b, err := os.ReadFile("/sys/class/block/loop" + strconv.Itoa(n) + "/loop/backing_file")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// index 从设备路径里取出 loop 序号。
func index(dev string) int {
	n, err := strconv.Atoi(strings.TrimPrefix(filepath.Base(dev), "loop"))
	if err != nil {
		return -1
	}
	return n
}

// FreeBacking 释放所有绑定到该镜像的 loop 设备，返回释放个数。
//
// 崩溃或延迟卸载留下的绑定会让下一次挂载报 EBUSY，这里负责自愈。
func FreeBacking(image string) int {
	abs, err := filepath.Abs(image)
	if err != nil {
		abs = image
	}
	freed := 0
	for i := 0; i < maxProbeLoopDevs; i++ {
		bp := backingPath(i)
		// 匹配路径，或镜像已被删除（残留的 (deleted) 绑定同样会挡住新分配）。
		if bp != abs && !strings.HasPrefix(bp, abs+" (deleted)") {
			continue
		}
		dev, derr := ensureNode(i)
		if derr != nil {
			continue
		}
		if derr := Detach(dev); derr == nil {
			freed++
		}
	}
	return freed
}

// BoundDevice 返回占用该镜像的 loop 设备序号（找不到具体节点时用 /sys 路径表示）。
func BoundDevice(image string) (string, bool) {
	abs, err := filepath.Abs(image)
	if err != nil {
		abs = image
	}
	for i := 0; i < maxProbeLoopDevs; i++ {
		bp := backingPath(i)
		if bp == abs || strings.HasPrefix(bp, abs+" (deleted)") {
			for _, p := range nodePaths(i) {
				if _, err := os.Stat(p); err == nil {
					return p, true
				}
			}
			return "/sys/class/block/loop" + strconv.Itoa(i), true
		}
	}
	return "", false
}

// Bound 报告镜像是否仍被某个 loop 设备占用。
func Bound(image string) bool {
	abs, err := filepath.Abs(image)
	if err != nil {
		abs = image
	}
	for i := 0; i < maxProbeLoopDevs; i++ {
		bp := backingPath(i)
		if bp == abs || strings.HasPrefix(bp, abs+" (deleted)") {
			return true
		}
	}
	return false
}

// Detach 主动释放 loop 设备（不依赖 AUTOCLEAR）。
func Detach(dev string) error {
	if dev == "" {
		return nil
	}
	f, err := os.OpenFile(dev, os.O_RDWR, 0)
	if err != nil {
		// 节点都没了说明设备已经不存在，视作已释放。
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	defer f.Close()
	return detachFd(int(f.Fd()))
}

func detachFd(fd int) error {
	if err := unix.IoctlSetInt(fd, loopClrFd, 0); err != nil && !errors.Is(err, unix.ENXIO) {
		return err
	}
	return nil
}

// FirstExistingNode 返回该序号实际存在的设备节点（供自检判断节点在 /dev 还是 /dev/block）。
func FirstExistingNode(n int) (string, bool) { return firstNode(n) }

// ControlProbe 检查 /dev/loop-control 能否打开并问出空闲号，返回失败原因。
func ControlProbe() error {
	ctl, err := os.OpenFile("/dev/loop-control", os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer ctl.Close()
	if _, err := unix.IoctlRetInt(int(ctl.Fd()), unix.LOOP_CTL_GET_FREE); err != nil {
		return err
	}
	return nil
}
