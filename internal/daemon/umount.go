package daemon

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"abox/internal/inst"
	"abox/internal/loopdev"
	"abox/internal/mnt"

	"golang.org/x/sys/unix"
)

// UmountResult 是一次卸载的结果。
type UmountResult struct {
	Instance string   `json:"instance"`
	Rootfs   string   `json:"rootfs,omitempty"`
	Mounts   []string `json:"mounts,omitempty"` // 已经卸载的挂载点
	Loops    []string `json:"loops,omitempty"`  // 已经解绑的 loop 设备
	Killed   int      `json:"killed,omitempty"` // 强卸时清场的进程数
	Skip     string   `json:"skip,omitempty"`   // 非空表示没动它，以及原因
}

// Umount 卸载实例占用的挂载与 loop 设备，但不动 veth/NAT。
//
// 和 stop 的分工：stop 让守护进程正常收尾（网络、状态、日志一起处理）；
// Umount 是守护进程已经死了或挂住时的手工兜底，也用来「只想把磁盘摘下来」。
// 运行中的实例默认不碰——那会打断正在跑的 exec/shell，要 --force 才强拆。
func Umount(m *inst.Meta, force bool) (UmountResult, error) {
	res := UmountResult{Instance: m.Name, Rootfs: m.Rootfs()}
	alive := m.DaemonAlive() || m.HolderAlive()
	if alive && !force {
		res.Skip = fmt.Sprintf("实例正在运行（daemon=%d holder=%d）", m.DaemonPid, m.HolderPid)
		return res, nil
	}
	if !alive && !occupies(m) {
		return res, nil // 什么都不占，别去翻整个系统
	}
	if owner := otherUser(m); owner != "" {
		res.Skip = fmt.Sprintf("这块来源还被实例 %q 在用（同一个目录/磁盘不能两边同时卸）；"+
			"要卸它请先 abox umount -n %s", owner, owner)
		return res, nil
	}
	if alive {
		res.Killed += killRoles(m)
	}
	// 卸载前把还赖在目录里的进程清掉：没有 PID namespace 时，会话进程比 holder
	// 活得久是常态，MNT_DETACH 也会让超级块在它们退出前一直不放。
	res.Killed += killNamespace(m)
	res.Killed += killMountUsers(m.Rootfs())
	res.Mounts = umountAndList(m.Rootfs())
	if dev, bound := loopdev.BoundDevice(m.Image); bound || m.LoopDev != "" {
		if dev == "" {
			dev = m.LoopDev
		}
		if releaseLoop(m, dev) {
			res.Loops = append(res.Loops, dev)
		} else if still, ok := loopdev.BoundDevice(m.Image); ok {
			res.Skip = fmt.Sprintf("loop 设备 %s 仍被占用（还有进程在用它）；abox stop -n %s 会连角色进程一起收",
				still, m.Name)
		}
		m.LoopDev = ""
	}
	if !alive {
		m.State = inst.StateStopped
		m.DaemonPid, m.HolderPid = 0, 0
	}
	if err := m.Save(); err != nil {
		return res, err
	}
	return res, nil
}

// occupies 判断这个别名是否还占着系统资源。
func occupies(m *inst.Meta) bool {
	return hasLeftoverMounts(m) || loopdev.Bound(m.Image)
}

// Forget 在停止成功后清除别名的登记，让 abox ps 立刻干净。
//
// 两种情况故意不删：还留着挂载（说明回收没落地，删了 meta 就再没人清理它了），
// 以及实例锁还被活着的守护进程持有。rootfs 目录模式的目录本身在 instances/ 之外，
// 删除只会带走 meta.json、socket、日志这些 abox 自己的文件。
func Forget(m *inst.Meta) (bool, string) {
	dir := m.Dir()
	if mnt.MountedUnder(dir) || mnt.MountedUnder(m.Rootfs()) {
		return false, "还有挂载没卸载，保留登记以免资源失联"
	}
	if inst.Busy(m.Name) {
		return false, "实例锁还被进程持有（守护进程可能还没退），保留登记"
	}
	if err := m.Delete(); err != nil {
		return false, "清除登记失败: " + err.Error()
	}
	return true, ""
}

// otherUser 找出正在使用同一来源的其它运行中别名（没有则空）。
func otherUser(m *inst.Meta) string { return runningUserOf(m.Image, m.Name) }

// umountAndList 卸载 root 下的整棵挂载树，返回确实消失的挂载点。
func umountAndList(root string) []string {
	if root == "" {
		return nil
	}
	before := mountPointsUnder(root)
	_ = mnt.UnmountTree(root)
	for i := 0; i < 25 && len(mountPointsUnder(root)) > 0; i++ {
		time.Sleep(100 * time.Millisecond)
		_ = mnt.UnmountTree(root)
	}
	left := map[string]bool{}
	for _, p := range mountPointsUnder(root) {
		left[p] = true
	}
	var gone []string
	for _, p := range before {
		if !left[p] {
			gone = append(gone, p)
		}
	}
	return gone
}

func mountPointsUnder(root string) []string {
	infos, err := mnt.MountInfos()
	if err != nil {
		return nil
	}
	var out []string
	for _, mi := range mnt.ForPrefix(infos, root) {
		out = append(out, mi.MountPoint)
	}
	return out
}

// releaseLoop 解绑这块磁盘对应的 loop 设备，成功返回 true。
//
// 延迟卸载真正落地需要时间，所以要带重试；一直解不开说明还有进程持着文件系统。
func releaseLoop(m *inst.Meta, dev string) bool {
	for i := 0; i < 20; i++ {
		if dev != "" {
			_ = loopdev.Detach(dev)
		}
		loopdev.FreeBacking(m.Image)
		if !loopdev.Bound(m.Image) {
			return true
		}
		killMountUsers(m.Rootfs())
		time.Sleep(100 * time.Millisecond)
	}
	return false
}

// killRoles 结束确认属于本别名的角色进程，返回杀掉个数。
//
// 只用 cmdline 确认归属：裸 pid 可能已经被无关进程复用。
func killRoles(m *inst.Meta) int {
	killed := 0
	for _, r := range []struct {
		pid  int
		role string
	}{{m.HolderPid, "__holder"}, {m.DaemonPid, "__daemon"}} {
		if !inst.CmdlineMatches(r.pid, r.role, m.Name) {
			continue
		}
		_ = unix.Kill(r.pid, unix.SIGTERM)
		for i := 0; i < 20 && inst.CmdlineMatches(r.pid, r.role, m.Name); i++ {
			time.Sleep(100 * time.Millisecond)
		}
		if inst.CmdlineMatches(r.pid, r.role, m.Name) {
			_ = unix.Kill(r.pid, unix.SIGKILL)
			time.Sleep(100 * time.Millisecond)
		}
		killed++
	}
	return killed
}

// Strays 找出「abox 留下的、但不属于任何已登记别名」的残留。
//
// 两类残留可信度不同：instances/ 下的挂载点一定是 abox 自己建的（目录布局就是签名），
// 可以安全卸载；而一个随意的 loop 绑定可能是用户手工 losetup 的，只报告不动手。
func Strays() (mounts []string, loops []loopdev.Device) {
	list, err := inst.List()
	if err != nil {
		return nil, nil
	}
	owned := make(map[string]bool, len(list))
	images := make(map[string]bool, len(list))
	for _, m := range list {
		owned[m.Name] = true
		images[m.Image] = true
	}
	if infos, err := mnt.MountInfos(); err == nil {
		mounts = unownedMounts(infos, owned)
	}
	for _, d := range loopdev.BoundDevices() {
		if images[d.Backing] || !underAbox(d.Backing) {
			continue // 已登记实例自己占着的交给 umount -n；别人的不碰
		}
		loops = append(loops, d)
	}
	sort.Strings(mounts)
	return mounts, loops
}

// unownedMounts 挑出挂在 instances/ 下、但对应别名已经不在登记表里的挂载点。
//
// 实例目录被手工删掉、或 meta.json 损坏时就会这样：abox ps 看不见它，
// 但挂载与 loop 还占着系统资源。
func unownedMounts(infos []mnt.MountInfo, owned map[string]bool) []string {
	prefix := inst.InstancesDir() + "/"
	var out []string
	for _, mi := range infos {
		if !strings.HasPrefix(mi.MountPoint, prefix) {
			continue
		}
		alias := strings.SplitN(strings.TrimPrefix(mi.MountPoint, prefix), "/", 2)[0]
		if alias != "" && !owned[alias] {
			out = append(out, mi.MountPoint)
		}
	}
	return out
}

// underAbox 判断路径像不像 abox 自己的东西（状态目录或它的父目录，例如
// /data/local/tmp/alpine.ext4 这种和 ABOX_HOME 并排放的磁盘）。
func underAbox(path string) bool {
	home := inst.Home()
	return strings.HasPrefix(path, home+"/") ||
		strings.HasPrefix(path, filepath.Dir(home)+"/")
}

// CleanStrays 卸载没有归属的 instances/ 挂载点（只有 --force 时才调用）。
func CleanStrays(mounts []string) []string {
	var gone []string
	for _, p := range mounts {
		if got := umountAndList(p); len(got) > 0 {
			gone = append(gone, got...)
			continue
		}
		if !mnt.MountedUnder(p) {
			gone = append(gone, p)
		}
	}
	return gone
}
