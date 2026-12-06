// control.go —— /dev/loop-control 那一层的封装。
//
// 分配 loop 设备只有三个正经渠道（都在 /dev/loop-control 上）：
//
//	LOOP_CTL_GET_FREE (0x4C82)  要一个空闲号；内核没有空闲且允许动态时会顺手新建
//	LOOP_CTL_ADD      (0x4C80)  按指定序号新建（max_loop=0 的动态内核才接受）
//	LOOP_CTL_REMOVE   (0x4C81)  销毁**已解绑**的设备（还绑着文件时会直接 EBUSY）
//	LOOP_CTL_GET_MAX  (0x4C83)  问内核这个池最多能到多少（x/sys 没定义，本地补）
//
// 「loop 满了」在这些内核上不是死路：要么 ADD 扩容，要么把绑着已删除文件的
// 僵尸设备 REMOVE 掉再复用。只有固定 max_loop 且全部真被占着才是真的没辙。
package loopdev

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

const loopCtlGetMax = 0x4c83

// 动态内核上 loop 的实际上限（drivers/block/loop.c 里 MAX_LOOP = 1<<20），
// 但我们自己加设备时远用不到这个数。
const dynamicPoolCeiling = 1 << 20

// maxReclaimPerRun 限制一次回收多少个僵尸设备：宁可少动，别把别人正在用的池子清空。
const maxReclaimPerRun = 8

// control 是打开的 /dev/loop-control。
type control struct{ f *os.File }

func openControl() (*control, error) {
	f, err := os.OpenFile("/dev/loop-control", os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	return &control{f: f}, nil
}

func (c *control) close() {
	if c != nil && c.f != nil {
		_ = c.f.Close()
	}
}

// getFree 问内核要一个空闲序号。返回 -ENOSPC/EBUSY 表示池子确实满了。
func (c *control) getFree() (int, error) {
	n, err := unix.IoctlRetInt(int(c.f.Fd()), unix.LOOP_CTL_GET_FREE)
	if err != nil {
		return -1, err
	}
	if n < 0 {
		return -1, fmt.Errorf("内核返回了非法的 loop 序号 %d", n)
	}
	return n, nil
}

// add 按序号新建 loop 设备；已存在视作成功。
// EINVAL 是内核不让加（固定 max_loop 已满），ENOMEM 是真没内存。
func (c *control) add(idx int) error {
	err := unix.IoctlSetInt(int(c.f.Fd()), unix.LOOP_CTL_ADD, idx)
	if err != nil && errors.Is(err, unix.EEXIST) {
		return nil
	}
	return err
}

// poolLimit 返回内核允许的 loop 设备上限，以及它是不是动态的。
//
// 注意 GET_MAX 在动态内核上返回的是编译期天花板（MAX_LOOP = 1<<20），
// 那不是「固定池」——是否动态只能看模块参数 max_loop。
func (c *control) poolLimit() (limit int, dynamic bool) {
	dynamic = dynamicPool()
	if b, err := os.ReadFile("/sys/module/loop/parameters/max_loop"); err == nil {
		if v, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && v > 0 {
			return v, false
		}
	}
	if n, err := unix.IoctlRetInt(int(c.f.Fd()), loopCtlGetMax); err == nil && n > 0 {
		return n, dynamic
	}
	return dynamicPoolCeiling, dynamic
}

// zombie 判断某个序号是不是「绑着已经不存在的文件」的僵尸设备。
//
// sysfs 的 backing_file 优先：那是内核按 inode 反推的完整路径，还会带 " (deleted)"。
// 原厂 SELinux 挡住 sysfs 时才退回 LOOP_GET_STATUS64 的 lo_file_name——
// 那个字段只有 64 字节，长路径会被截断，所以名字看起来被截时一律不动。
func zombie(n int) (path string, dead bool) {
	if p := backingPath(n); p != "" {
		return p, backingDead(p, statErr(p), strings.HasSuffix(p, " (deleted)"))
	}
	info, err := statusOf(n)
	if err != nil || info == nil || info.Device == 0 {
		return "", false // 没绑定就是空闲设备
	}
	path = cstring(info.File_name[:])
	if path == "" || len(path) >= len(info.File_name)-1 {
		return path, false // 说不出完整路径就不回收，别拆别人正在用的盘
	}
	return path, backingDead(path, statErr(path), strings.HasSuffix(path, " (deleted)"))
}

func statErr(path string) error {
	_, err := os.Stat(strings.TrimSuffix(path, " (deleted)"))
	return err
}

// backingDead 判断「绑定还在、后端文件已经没了」。只有这种设备才允许回收：
// 文件还在的一律不动（APEX、别人的镜像），读不动（EACCES/EPERM）也不算没了。
func backingDead(path string, err error, deletedFlag bool) bool {
	switch {
	case path == "":
		return false
	case deletedFlag:
		return true
	case err != nil && (errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) ||
		errors.Is(err, syscall.ESTALE)):
		return true
	default:
		return false
	}
}

// mounted 判断某个设备节点当前是不是被挂进了文件系统树。
func mounted(dev string) bool {
	b, err := os.ReadFile("/proc/mounts")
	if err != nil {
		return false
	}
	return mountsMention(string(b), dev)
}

// mountsMention 在 /proc/mounts 的内容里找这个设备（第一列，精确匹配）。
func mountsMention(content, dev string) bool {
	base := filepath.Base(dev)
	for _, line := range strings.Split(content, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		if fields[0] == dev {
			return true
		}
		// 同一个内核设备可能有多个节点名（/dev/block/loopN 与手建的 /dev/loopN）。
		if strings.HasPrefix(fields[0], "/dev/") && filepath.Base(fields[0]) == base &&
			strings.HasPrefix(base, "loop") {
			return true
		}
	}
	return false
}

// statusOf 打开设备节点读 LOOP_GET_STATUS64。
func statusOf(n int) (*unix.LoopInfo64, error) {
	dev, ok := firstNode(n)
	if !ok {
		return nil, os.ErrNotExist
	}
	return loopStatus(dev)
}

// reclaim 回收「绑着已消失文件」的设备，返回腾出来的序号。
//
// 顺序很关键：内核的 LOOP_CTL_REMOVE 对 lo_state == Lo_bound 的设备直接回 EBUSY，
// 哪怕后端文件早就没了。所以先 LOOP_CLR_FD 解绑（谁真的还在用就会 EBUSY，安全边界
// 由内核把），解绑成功后**故意留着这个设备**——它变成一个正常的空闲槽位，
// 后续 GET_FREE 会直接复用，比拆掉再建更省事。
func (c *control) reclaim() []int {
	var got []int
	for i := 0; i < maxProbeLoopDevs && len(got) < maxReclaimPerRun; i++ {
		if !exists(i) {
			continue
		}
		if _, dead := zombie(i); !dead {
			continue // 空闲的、或后端文件还在的，都不碰
		}
		dev, ok := firstNode(i)
		if !ok {
			continue
		}
		// 正在挂载着的设备绝对不能拆：OTA 之后常见「文件已删除但文件系统还挂在上面」，
		// 这时内核的 EBUSY 是最后一道保险，别把运气当机制。
		if mounted(dev) {
			continue
		}
		if err := Detach(dev); err != nil {
			continue
		}
		if _, still := zombie(i); still {
			continue
		}
		got = append(got, i)
	}
	return got
}

// loopStatus 用 LOOP_GET_STATUS64 读设备当前的绑定信息。
func loopStatus(dev string) (*unix.LoopInfo64, error) {
	f, err := os.OpenFile(dev, os.O_RDONLY, 0)
	if err != nil {
		// 某些 ROM 上只读打开块设备会被拒，试一次读写。
		f, err = os.OpenFile(dev, os.O_RDWR, 0)
		if err != nil {
			return nil, err
		}
	}
	defer f.Close()
	return unix.IoctlLoopGetStatus64(int(f.Fd()))
}

// cstring 把内核定长字符数组按 NUL 截断读出来。
func cstring(b []byte) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		return string(b[:i])
	}
	return string(b)
}
