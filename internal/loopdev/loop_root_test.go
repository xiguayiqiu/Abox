package loopdev

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

// TestReclaimZombieBinding 验证「绑着已消失文件的设备能被 LOOP_CTL_REMOVE 回收」。
//
// 这是 loop 池被占满时的第二条出路：崩溃、断电或镜像改名之后，绑定还挂在一个
// 序号上，GET_FREE 不会再把它发出来，那个槽位就永久废了。回收的判据必须保守，
// 所以这里用真 ioctl 走一遍完整链路（建设备 → 绑文件 → 删文件 → 回收）。
func TestReclaimZombieBinding(t *testing.T) {
	if unix.Geteuid() != 0 {
		t.Skip("需要 root：要真的建/删 loop 设备")
	}
	ctl, err := openControl()
	if err != nil {
		t.Skip("打不开 /dev/loop-control: " + err.Error())
	}
	defer ctl.close()

	idx := highestIndex() + 1
	if idx <= 0 || idx > 511 {
		t.Skipf("loop 序号 %d 不合理", idx)
	}
	if err := ctl.add(idx); err != nil {
		t.Skipf("内核不让新建 loop%d: %v", idx, err)
	}
	// 用例失败时也别把设备留在内核里：先解绑，再 LOOP_CTL_REMOVE。
	defer func() {
		if dev, ok := firstNode(idx); ok {
			_ = Detach(dev)
		}
		_ = unix.IoctlSetInt(int(ctl.f.Fd()), unix.LOOP_CTL_REMOVE, idx)
	}()

	file := filepath.Join(t.TempDir(), "zombie.img")
	if err := os.WriteFile(file, make([]byte, 4<<20), 0o644); err != nil {
		t.Fatal(err)
	}
	img, err := os.OpenFile(file, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	dev, err := bindIndex(idx, int(img.Fd()), false, file)
	img.Close()
	if err != nil {
		t.Fatalf("绑定 loop%d 失败: %v", idx, err)
	}
	if _, dead := zombie(idx); dead {
		t.Fatal("文件还在时不该判成僵尸")
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	path, dead := zombie(idx)
	if !dead {
		t.Fatalf("删掉镜像后 loop%d 仍被判定为可用（backing=%q）", idx, path)
	}

	got := ctl.reclaim()
	found := false
	for _, n := range got {
		if n == idx {
			found = true
		}
	}
	if !found {
		t.Fatalf("reclaim 没回收 loop%d（回收了 %v）", idx, got)
	}
	// 回收的正确结果是「解绑但保留设备」：它变成正常空闲槽位，GET_FREE 会复用。
	if _, still := zombie(idx); still {
		t.Fatalf("loop%d 回收后仍被判定为僵尸", idx)
	}
	if bound := statusBoundForTest(idx); bound {
		t.Fatalf("loop%d 回收后还绑着东西", idx)
	}
	_ = dev
}

func statusBoundForTest(n int) bool {
	_, bound := backingOf(n)
	return bound
}

// TestAttachDetachRoundTrip 把 acquire 的四条路走一遍真实回归：
// 建镜像 → Attach（应当通过 GET_FREE 拿到设备）→ 确认内核确实绑上了 → Detach 后必须释放。
func TestAttachDetachRoundTrip(t *testing.T) {
	if unix.Geteuid() != 0 {
		t.Skip("需要 root")
	}
	image := filepath.Join(t.TempDir(), "roundtrip.ext4")
	f, err := os.Create(image)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(64 << 20); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	dev, err := Attach(image, false)
	if err != nil {
		t.Fatalf("Attach 失败: %v", err)
	}
	defer func() { _ = Detach(dev) }()
	if dev == "" {
		t.Fatal("Attach 返回了空设备路径")
	}
	if got, ok := BoundDevice(image); !ok {
		t.Errorf("内核里查不到 %s 的绑定（%s）", image, dev)
	} else if got != dev {
		t.Logf("绑定路径与返回值不同：返回 %s，查到 %s（节点别名，不算问题）", dev, got)
	}
	if err := Detach(dev); err != nil {
		t.Errorf("Detach 失败: %v", err)
	}
	if Bound(image) {
		t.Errorf("Detach 后 %s 仍显示被占用", dev)
	}
}

// TestPoolLimit 校验两点：上限必须是正数，而且「是否动态」只能由 max_loop 决定——
// GET_MAX 在动态内核上返回的是编译期天花板（1<<20），把它当固定池会让 grow 提前放弃。
func TestPoolLimit(t *testing.T) {
	ctl, err := openControl()
	if err != nil {
		t.Skip("打不开 /dev/loop-control: " + err.Error())
	}
	defer ctl.close()
	limit, dynamic := ctl.poolLimit()
	if limit <= 0 {
		t.Errorf("poolLimit = %d，应该是正数", limit)
	}
	if want := dynamicPool(); dynamic != want {
		t.Errorf("poolLimit 的 dynamic = %v，但 max_loop 说的是 %v", dynamic, want)
	}
	t.Logf("loop 池：上限 %d，动态 %v（现有 %d 个）", limit, dynamic, highestIndex()+1)
}
