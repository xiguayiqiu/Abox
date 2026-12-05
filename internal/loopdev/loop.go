// Package loopdev 把 ext4 镜像文件挂成 loop 块设备，供 abox start 使用。
package loopdev

import (
	"errors"
	"fmt"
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

const (
	loopSetFd        = unix.LOOP_SET_FD // 老内核的兜底绑定方式
	loopClrFd        = unix.LOOP_CLR_FD // 解绑
	maxProbeLoopDevs = 128              // 依次探测到 127
	maxAddedLoopDevs = 8                // 自己建设备时的上限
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
	// 先分析一遍：现有设备一个都不空闲、内核又不让新建时，直接给出「改用 -r」的结论，
	// 不用把 128 个节点试完才回一个 EBUSY。
	cands := candidates()
	if len(cands) == 0 {
		// 现有设备全被占满（原厂系统上 APEX 会吃掉 loop0-loopN）：
		// 内核支持动态分配时自己再加几个进来。
		if cands = growPool(); len(cands) > 0 {
			fmt.Fprintf(os.Stderr, "abox: loop 设备池已满，新分配了 %s\n", cands[0])
		}
	}
	if len(cands) == 0 {
		return "", Probe(image).Unavailable()
	}
	var lastErr error
	for _, dev := range cands {
		got, err := bind(dev, int(img.Fd()), readOnly)
		if err == nil {
			return got, nil
		}
		lastErr = err
		switch {
		case errors.Is(err, unix.ENOTBLK):
			return "", fmt.Errorf("镜像 %s 位于 tmpfs/内存盘上，loop 设备挂不了；"+
				"请用 ABOX_HOME 把状态目录指到真实存储（例如 /data/local/tmp/abox）", image)
		case errors.Is(err, unix.EACCES), errors.Is(err, unix.EPERM):
			return "", fmt.Errorf("无权限操作 loop 设备（SELinux 或需要 root）: %w", err)
		}
	}
	return "", fmt.Errorf("分配 loop 设备失败: %w%s", lastErr, Explain(image, len(cands)))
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
		b.WriteString("\n  可以 abox doctor 看完整清单；或者直接改用 rootfs 文件夹方式：" +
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
}

// Usable 判断现在能不能拿到一个可用设备：有空位的、那块盘自己还挂着能回收的、
// 或者内核允许动态新建的，都算能。
func (s Status) Usable() bool { return s.Free > 0 || s.Holder != "" || s.Dynamic }

// Probe 分析当前系统有没有可用的空闲 loop 设备，不产生任何副作用。
//
// 原厂 Android 上 loop 常被 APEX 占满，先问一次比在 Attach 里把 128 个节点试完
// 再报一个 EBUSY 有用得多：能立刻给出「改用 -r 目录模式」这条路。
func Probe(image string) Status {
	st := Scan(maxProbeLoopDevs)
	s := Status{Free: st.Free, Total: st.Total, Busy: st.BusyExamples, Dynamic: dynamicPool()}
	if image != "" {
		s.Holder = st.BackingOf(image)
	}
	return s
}

// Unavailable 是「没有可用 loop 设备」的统一说法，预检与真正分配失败共用。
func (s Status) Unavailable() error {
	var b strings.Builder
	switch {
	case s.Total == 0:
		b.WriteString("未发现可用 loop 设备：内核里一个 loop 设备都没有")
		b.WriteString("（/dev/loop-control 打不开或 LOOP_CTL_GET_FREE 不可用；" +
			"Android 上先 su，或加载 loop 模块：modprobe loop / insmod loop.ko）")
	default:
		fmt.Fprintf(&b, "未发现可用 loop 设备：%d 个全部被占用，内核也不允许再动态新建", s.Total)
	}
	if len(s.Busy) > 0 {
		fmt.Fprintf(&b, "（占用举例：%s）", strings.Join(s.Busy, ", "))
	}
	b.WriteString("\n  请改用 rootfs 文件夹方式启动，它完全不需要 loop 设备：\n" +
		"    abox start -r <rootfs 目录> -n <别名>\n" +
		"  目录就是发行版官方 tar 包解出来的那一层，例如\n" +
		"    tar -xpf alpine.tar.gz -C /data/local/tmp/alpine-rootfs\n" +
		"    abox start -r /data/local/tmp/alpine-rootfs -n alpine")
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

// candidates 给出候选设备路径：先问 loop-control 要空闲号，再补上系统里已有的节点。
//
// 只试一个号不够：被别的实例占用、或上一轮残留的设备也会被发回来。
func candidates() []string {
	seen := make(map[string]bool)
	out := make([]string, 0, 16)
	add := func(dev string) {
		if dev != "" && !seen[dev] {
			seen[dev] = true
			out = append(out, dev)
		}
	}
	addFree := func(n int) {
		if _, bound := backingOf(n); bound {
			return
		}
		if dev, ok := firstNode(n); ok {
			add(dev)
		}
	}
	if ctl, err := os.OpenFile("/dev/loop-control", os.O_RDWR, 0); err == nil {
		defer ctl.Close()
		for attempt := 0; attempt < 8; attempt++ {
			n, err := unix.IoctlRetInt(int(ctl.Fd()), unix.LOOP_CTL_GET_FREE)
			if err != nil {
				break
			}
			if n >= 0 {
				// 内核没建节点（Android 上常见）时补一个，失败也要继续用 /dev/block 下的路径。
				if _, derr := ensureNode(n); derr != nil && attempt < 2 {
					time.Sleep(100 * time.Millisecond)
				}
				addFree(n)
			}
		}
		// GET_FREE 一个都不给时，尝试自己建设备（CONFIG_BLK_DEV_LOOP_MIN_COUNT=0 的内核）。
		if len(out) == 0 {
			for i := 0; i < maxAddedLoopDevs; i++ {
				if err := unix.IoctlSetInt(int(ctl.Fd()), unix.LOOP_CTL_ADD, i); err != nil &&
					!errors.Is(err, unix.EEXIST) {
					break
				}
				_, _ = ensureNode(i)
				addFree(i)
			}
		}
	}
	for i := 0; i < maxProbeLoopDevs && len(out) < 16; i++ {
		addFree(i)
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

// growPool 用 LOOP_CTL_ADD 请求内核新建 loop 设备，返回可用节点。
//
// 只在 max_loop=0（动态分配）的内核上有效；固定 max_loop 的内核会直接报错，
// 那时只能回收已有设备。
func growPool() []string {
	ctl, err := os.OpenFile("/dev/loop-control", os.O_RDWR, 0)
	if err != nil {
		return nil
	}
	defer ctl.Close()
	high := highestIndex()
	out := make([]string, 0, maxAddedLoopDevs)
	for i := high + 1; i <= high+maxAddedLoopDevs; i++ {
		if err := unix.IoctlSetInt(int(ctl.Fd()), unix.LOOP_CTL_ADD, i); err != nil &&
			!errors.Is(err, unix.EEXIST) {
			break // 内核不允许再加设备（固定 max_loop 或权限不足）
		}
		if !waitForExists(i) {
			continue // 内核没真建出来，别去 mknod 假设备
		}
		if dev, derr := ensureNode(i); derr == nil {
			out = append(out, dev)
		}
	}
	return out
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
	if err := unix.Mknod(target, unix.S_IFBLK|0o660, int(want)); err != nil {
		return "", fmt.Errorf("创建 %s（设备号 %d:%d）失败: %w", target, major, minor, err)
	}
	return target, nil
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

// bind 在指定 loop 设备节点上绑定镜像 fd。
func bind(dev string, imgFd int, readOnly bool) (string, error) {
	lf, err := os.OpenFile(dev, os.O_RDWR, 0)
	if err != nil {
		return "", err
	}
	defer lf.Close()
	// LOOP_CONFIGURE 由内核自己回填 inode/device，只需要 fd 和块大小。
	conf := &unix.LoopConfig{Fd: uint32(imgFd), Size: 512}
	err = unix.IoctlLoopConfigure(int(lf.Fd()), conf)
	if err == nil {
		return dev, nil
	}
	if errors.Is(err, unix.EBUSY) {
		// 上一次实例留下的占用：先解绑再试一次。
		_ = detachFd(int(lf.Fd()))
		if err = unix.IoctlLoopConfigure(int(lf.Fd()), conf); err == nil {
			return dev, nil
		}
	}
	if e2 := unix.IoctlSetInt(int(lf.Fd()), loopSetFd, imgFd); e2 != nil {
		return "", errors.Join(err, e2)
	}
	return dev, nil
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
