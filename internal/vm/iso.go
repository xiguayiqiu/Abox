package vm

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ISO 直连引导：不少 aarch64 安装 ISO 的 GRUB 只把控制台留在串口
// （Alpine 就是 `quiet`，没有 console=tty0），固件引导后客户机没有活动
// 显示输出，VNC 只能看到 QEMU 的 "Display output is not active."。
//
// 这里从 ISO 里按 GRUB 配置取出内核与 initramfs，启动时用 -kernel/-initrd
// 直接引导，并补上 console=tty0（串口同时保留），VNC 才看得到安装器。
// ISO 本身仍然挂成光驱，initramfs 靠它找 live 系统。

// isoEntry 是 ISO9660 目录里的一项。
type isoEntry struct {
	name string
	lba  uint32
	size uint32
	dir  bool
}

// isoImage 是最小只读 ISO9660（带 Rock Ridge 名字）访问器。
type isoImage struct {
	f     *os.File
	block uint32
	root  isoEntry
}

func openISO(path string) (*isoImage, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	pvd := make([]byte, 2048)
	if _, err := f.ReadAt(pvd, 16*2048); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("读 ISO 主卷描述符失败: %w", err)
	}
	if string(pvd[1:6]) != "CD001" || pvd[0] != 1 {
		_ = f.Close()
		return nil, fmt.Errorf("%s 不是 ISO9660 镜像", path)
	}
	block := uint32(binary.LittleEndian.Uint16(pvd[128:130]))
	if block == 0 {
		block = 2048
	}
	root, ok := parseISORecord(pvd[156:])
	if !ok {
		_ = f.Close()
		return nil, fmt.Errorf("ISO 根目录记录损坏")
	}
	return &isoImage{f: f, block: block, root: root}, nil
}

func (img *isoImage) Close() error { return img.f.Close() }

// parseISORecord 解析一条目录记录；Rock Ridge 的 NM 项给出真实文件名。
func parseISORecord(b []byte) (isoEntry, bool) {
	if len(b) < 34 || b[0] < 34 {
		return isoEntry{}, false
	}
	l := int(b[0])
	if l > len(b) {
		l = len(b)
	}
	e := isoEntry{
		lba:  binary.LittleEndian.Uint32(b[2:6]),
		size: binary.LittleEndian.Uint32(b[10:14]),
		dir:  b[25]&0x02 != 0,
	}
	nameLen := int(b[32])
	if 33+nameLen > l {
		return isoEntry{}, false
	}
	rawName := b[33 : 33+nameLen]
	e.name = string(rawName)
	// 系统使用区（Rock Ridge）：NM 项可能分多段，flags 的 0x01 表示后续还有。
	off := 33 + nameLen
	if off%2 == 1 {
		off++
	}
	var rr strings.Builder
	for off+4 <= l {
		sig := string(b[off : off+2])
		ln := int(b[off+2])
		if ln < 4 || off+ln > l {
			break
		}
		if sig == "NM" && ln >= 5 {
			flags := b[off+4]
			if flags&0x02 == 0 {
				rr.Write(b[off+5 : off+ln])
			}
			if flags&0x01 == 0 {
				break
			}
		}
		off += ln
	}
	if rr.Len() > 0 {
		e.name = rr.String()
	}
	if e.name == "\x00" {
		e.name = "."
	}
	if e.name == "\x01" {
		e.name = ".."
	}
	e.name = strings.TrimSuffix(e.name, ";1")
	return e, true
}

// list 读出目录项。目录数据按扇区对齐，长度字节为 0 表示跳到下一扇区。
func (img *isoImage) list(dir isoEntry) ([]isoEntry, error) {
	if !dir.dir {
		return nil, fmt.Errorf("%s 不是目录", dir.name)
	}
	data := make([]byte, dir.size)
	if _, err := img.f.ReadAt(data, int64(dir.lba)*int64(img.block)); err != nil {
		return nil, err
	}
	var out []isoEntry
	for off := 0; off < len(data); {
		if data[off] == 0 {
			sector := int64(img.block)
			off = int((int64(off)/sector + 1) * sector)
			continue
		}
		e, ok := parseISORecord(data[off:])
		if !ok {
			break
		}
		if e.name != "." && e.name != ".." {
			out = append(out, e)
		}
		off += int(data[off])
	}
	return out, nil
}

// lookup 按路径找文件/目录（大小写不敏感，兼容没有 Rock Ridge 的大写名）。
func (img *isoImage) lookup(path string) (isoEntry, error) {
	cur := img.root
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) == 1 && parts[0] == "" {
		return cur, nil
	}
	for i, part := range parts {
		entries, err := img.list(cur)
		if err != nil {
			return isoEntry{}, err
		}
		var found *isoEntry
		for j := range entries {
			if strings.EqualFold(entries[j].name, part) {
				found = &entries[j]
				break
			}
		}
		if found == nil {
			return isoEntry{}, fmt.Errorf("ISO 里没有 %s", strings.Join(parts[:i+1], "/"))
		}
		cur = *found
	}
	return cur, nil
}

func (img *isoImage) read(e isoEntry) ([]byte, error) {
	data := make([]byte, e.size)
	if _, err := img.f.ReadAt(data, int64(e.lba)*int64(img.block)); err != nil {
		return nil, err
	}
	return data, nil
}

// parseGRUBBoot 从 grub.cfg 里取第一条 linux/initrd 的路径与内核命令行。
func parseGRUBBoot(cfg string) (kernelPath, initrdPath, args string, ok bool) {
	for _, line := range strings.Split(cfg, "\n") {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		f := strings.Fields(t)
		if len(f) < 2 {
			continue
		}
		clean := func(s string) string { return strings.Trim(s, "\"'") }
		switch f[0] {
		case "linux", "linuxefi":
			if kernelPath == "" {
				kernelPath = clean(f[1])
				args = strings.Join(f[2:], " ")
			}
		case "initrd", "initrdefi":
			if kernelPath != "" && initrdPath == "" {
				initrdPath = clean(f[1])
			}
		}
		if kernelPath != "" && initrdPath != "" {
			break
		}
	}
	return kernelPath, initrdPath, args, kernelPath != ""
}

// ISOInstallMedia 标记这是从 ISO 提取的内核，方便排查。
func isoExtract(isoPath, dir string) (kernelPath, initrdPath, appendLine string, err error) {
	img, err := openISO(isoPath)
	if err != nil {
		return "", "", "", err
	}
	defer img.Close()

	var cfg string
	for _, p := range []string{"boot/grub/grub.cfg", "EFI/boot/grub.cfg", "boot/grub2/grub.cfg", "grub/grub.cfg"} {
		if e, lerr := img.lookup(p); lerr == nil && !e.dir {
			if b, rerr := img.read(e); rerr == nil {
				cfg = string(b)
				break
			}
		}
	}
	kernelRel, initrdRel, args, ok := parseGRUBBoot(cfg)
	if !ok {
		return "", "", "", fmt.Errorf("ISO 里没有可解析的 GRUB 启动项")
	}
	ke, err := img.lookup(kernelRel)
	if err != nil {
		return "", "", "", err
	}
	var ie isoEntry
	if initrdRel != "" {
		ie, err = img.lookup(initrdRel)
		if err != nil {
			return "", "", "", err
		}
	} else {
		// 没有 initrd 行：在 /boot 里找 initramfs*/initrd*。
		bootDir, berr := img.lookup("boot")
		if berr == nil {
			entries, _ := img.list(bootDir)
			for _, e := range entries {
				n := strings.ToLower(e.name)
				if !e.dir && (strings.HasPrefix(n, "initramfs") || strings.HasPrefix(n, "initrd")) {
					ie = e
					break
				}
			}
		}
		if ie.name == "" {
			return "", "", "", fmt.Errorf("ISO 里找不到 initramfs")
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", "", "", err
	}
	kernelPath = filepath.Join(dir, "iso-vmlinuz")
	initrdPath = filepath.Join(dir, "iso-initramfs")
	kb, err := img.read(ke)
	if err != nil {
		return "", "", "", err
	}
	ib, err := img.read(ie)
	if err != nil {
		return "", "", "", err
	}
	if err := os.WriteFile(kernelPath, kb, 0o644); err != nil {
		return "", "", "", err
	}
	if err := os.WriteFile(initrdPath, ib, 0o644); err != nil {
		return "", "", "", err
	}

	// 保留 GRUB 原有的参数（Alpine 要靠 modules=... 找 live 介质），再补控制台。
	appendLine = strings.TrimSpace(args)
	if !strings.Contains(appendLine, "console=tty0") {
		appendLine += " console=tty0"
	}
	if !strings.Contains(appendLine, "console=ttyAMA0") && !strings.Contains(appendLine, "console=ttyS0") {
		appendLine += " console=ttyAMA0,115200"
	}
	return kernelPath, initrdPath, strings.TrimSpace(appendLine), nil
}

// ExtractISOBoot 把 ISO 的内核/initramfs 取到 dstDir，并返回带 tty0 的命令行。
func ExtractISOBoot(isoPath, dstDir string) (kernel, initrd, appendLine string, err error) {
	if _, err := os.Stat(isoPath); err != nil {
		return "", "", "", err
	}
	return isoExtract(isoPath, dstDir)
}
