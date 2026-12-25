package daemon

import (
	"abox/internal/i18n"
	"abox/internal/inst"
	"abox/internal/mnt"
	"time"
)

// Forget 在停止成功后清除别名的登记，让 abox ps 立刻干净。
//
// 两种情况故意不删：还留着挂载（说明回收没落地，删了 meta 就再没人清理它了），
// 以及实例锁还被活着的守护进程持有。rootfs 目录模式的目录本身在 instances/ 之外，
// 删除只会带走 meta.json、socket、日志这些 abox 自己的文件。
func Forget(m *inst.Meta) (bool, string) {
	dir := m.Dir()
	if mnt.MountedUnder(dir) || mnt.MountedUnder(m.Rootfs()) {
		return false, i18n.T("还有挂载没卸载，保留登记以免资源失联", "some mounts are still present; keeping registration to avoid losing track of resources")
	}
	if inst.Busy(m.Name) {
		return false, i18n.T("实例锁还被进程持有（守护进程可能还没退），保留登记", "instance lock is still held by a process (daemon may not have exited); keeping registration")
	}
	if err := m.Delete(); err != nil {
		return false, i18n.T("清除登记失败: ", "failed to clear registration: ") + err.Error()
	}
	return true, ""
}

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
