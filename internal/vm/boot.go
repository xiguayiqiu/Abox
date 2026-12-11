package vm

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// bootKernelSuffix / bootInitrdSuffix 是「直接内核引导」的两个边车文件：
// 放在镜像旁边，abox vm start 看到它们就自动走 -kernel/-initrd。
const (
	bootKernelSuffix = ".vmlinuz"
	bootInitrdSuffix = ".initramfs"
)

// DefaultBootAppend 是注入盘直连引导的内核命令行：盘本身是裸 ext4，没有分区表，
// 所以 root 直接指向盘设备；tty0 给 VNC，ttyS0 给串口。
const DefaultBootAppend = "root=/dev/vda rw console=tty0 console=ttyS0,115200"

// BootSidecars 返回镜像对应的内核/initramfs 路径；不存在时返回空。
func BootSidecars(disk string) (kernel, initrd string) {
	if st, err := os.Stat(disk + bootKernelSuffix); err == nil && !st.IsDir() {
		kernel = disk + bootKernelSuffix
	}
	if st, err := os.Stat(disk + bootInitrdSuffix); err == nil && !st.IsDir() {
		initrd = disk + bootInitrdSuffix
	}
	return kernel, initrd
}

// ExtractBootFromImage 从一张可引导的云镜像里取出内核与 initramfs，放到注入盘旁边。
//
// 为什么不能直接从发行版仓库拼：Alpine 的 virt 内核把 ext4/virtio 编成模块，
// 仓库里的 linux-virt 包不带 initramfs，netboot 的 initramfs 又缺 ext4（要 modloop）。
// 云镜像 /boot 里的 initramfs 是 mkinitfs 为“从磁盘启动”生成的，模块齐全，
// 直接拿来引导我们的裸 ext4 注入盘最稳。
//
// 实现：qemu-img 转 raw（debugfs 只认裸文件系统）→ debugfs 列 /boot 并 dump 两个文件。
func ExtractBootFromImage(rt *Runtime, disk, fromImage string, logf func(string, ...any)) (string, string, error) {
	logf = logOrNoop(logf)
	if disk == "" || fromImage == "" {
		return "", "", fmt.Errorf("需要注入盘与内核来源镜像")
	}
	absDisk, err := filepath.Abs(disk)
	if err != nil {
		return "", "", err
	}
	absFrom, err := filepath.Abs(fromImage)
	if err != nil {
		return "", "", err
	}
	if st, serr := os.Stat(absDisk); serr != nil || st.IsDir() {
		return "", "", fmt.Errorf("注入盘 %s 不可用: %v", absDisk, serr)
	}
	if st, serr := os.Stat(absFrom); serr != nil || st.IsDir() {
		return "", "", fmt.Errorf("内核来源镜像 %s 不可用: %v", absFrom, serr)
	}
	if filepath.Clean(absDisk) == filepath.Clean(absFrom) {
		return "", "", fmt.Errorf("内核来源不能是注入盘自己")
	}
	raw := absDisk + ".boothdr.raw.tmp"
	defer os.Remove(raw)
	logf("从 %s 提取引导文件", filepath.Base(absFrom))
	if _, err := runTool(rt, logf, "qemu-img", "convert", "-S", "4k", "-f", "qcow2", "-O", "raw", absFrom, raw); err != nil {
		// 来源可能本来就是 raw
		if _, err2 := runTool(rt, logf, "qemu-img", "convert", "-S", "4k", "-O", "raw", absFrom, raw); err2 != nil {
			return "", "", err
		}
	}

	list, err := debugfsList(rt, raw, "/boot")
	if err != nil {
		return "", "", err
	}
	kernelName := pickBootFile(list, "vmlinuz")
	initrdName := pickBootFile(list, "initramfs")
	if kernelName == "" || initrdName == "" {
		return "", "", fmt.Errorf("来源镜像 /boot 里没有内核或 initramfs（现有：%s）", strings.Join(list, ", "))
	}
	kernelOut := absDisk + bootKernelSuffix
	initrdOut := absDisk + bootInitrdSuffix
	if err := debugfsDump(rt, raw, "/boot/"+kernelName, kernelOut); err != nil {
		return "", "", err
	}
	if err := debugfsDump(rt, raw, "/boot/"+initrdName, initrdOut); err != nil {
		_ = os.Remove(kernelOut)
		return "", "", err
	}
	logf("已提取 %s / %s", kernelName, initrdName)
	return kernelOut, initrdOut, nil
}

// debugfsList 列出镜像目录下的文件名。
func debugfsList(rt *Runtime, image, dir string) ([]string, error) {
	out, err := runDebugfs(rt, image, "ls -p "+dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "debugfs") {
			continue
		}
		fields := strings.Split(line, "/")
		if len(fields) < 6 {
			continue
		}
		name := fields[5]
		if name == "." || name == ".." || name == "" {
			continue
		}
		names = append(names, name)
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("debugfs 在 %s 里没列出文件（%s）", dir, strings.TrimSpace(out))
	}
	return names, nil
}

// pickBootFile 在 /boot 列表里挑内核或 initramfs：优先 virt，其次 lts，再其次任意。
func pickBootFile(names []string, prefix string) string {
	var candidates []string
	for _, n := range names {
		if strings.HasPrefix(n, prefix) {
			candidates = append(candidates, n)
		}
	}
	if len(candidates) == 0 {
		return ""
	}
	sort.Strings(candidates)
	for _, want := range []string{"virt", "lts"} {
		for _, n := range candidates {
			if strings.Contains(n, want) {
				return n
			}
		}
	}
	return candidates[0]
}

func debugfsDump(rt *Runtime, image, path, out string) error {
	// debugfs 的 dump 语法：dump [-p] <文件> <宿主输出路径>
	_, err := runDebugfs(rt, image, "dump -p "+path+" "+out)
	if err != nil {
		return err
	}
	if st, serr := os.Stat(out); serr != nil || st.Size() == 0 {
		return fmt.Errorf("debugfs 没导出 %s", path)
	}
	return nil
}

// runDebugfs 用运行时里的 debugfs 对 raw 镜像执行一条命令。
func runDebugfs(rt *Runtime, image, cmdline string) (string, error) {
	bin, err := toolPath(rt, "debugfs")
	if err != nil {
		return "", err
	}
	cmd := exec.Command(bin, "-R", cmdline, image)
	cmd.Env = append(os.Environ(), "MKE2FS_CONFIG="+filepath.Join(rt.Root, "share", "abox", "mke2fs.conf"))
	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		return text, fmt.Errorf("debugfs 失败: %v\n%s", err, text)
	}
	return text, nil
}

func logOrNoop(logf func(string, ...any)) func(string, ...any) {
	if logf != nil {
		return logf
	}
	return func(string, ...any) {}
}
