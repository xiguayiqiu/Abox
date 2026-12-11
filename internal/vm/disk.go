package vm

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"abox/internal/img"
	"abox/internal/inst"
)

// DefaultImagesDir 是「只给容量」自动建盘的落点：Android 上与 App 的 Images
// 目录一致；其它平台（本机 e2e）放到状态目录下，不碰系统路径。
//
// 不能看 runtime.GOOS：Android 版是用 GOOS=linux 交叉编译的，GOOS 仍是 linux。
func DefaultImagesDir() string {
	if _, err := os.Stat("/system/build.prop"); err == nil {
		return "/data/local/Abox/Images"
	}
	return filepath.Join(inst.Home(), "images")
}

// MinDiskSize 是一次新建磁盘的下限：再小连一个最小的 ext4 都放不下。
const MinDiskSize = 16 << 20

// DiskCreateOptions 描述一次 qcow2/raw 磁盘创建。
type DiskCreateOptions struct {
	Path   string
	Size   int64
	Format string // qcow2（默认）或 raw
	FS     string // ext4；空 = 不格式化
	Label  string
	Rootfs string // 目录或 tar/tar.gz/tar.xz/tar.zst；给了就在格式化时注入
	Logf   func(string, ...any)
	// Stage 报告当前阶段（create / format / inject / convert / done），给界面画步骤条用。
	Stage func(string)
}

// DiskInfo 是 `abox vm disk info` 的机器面结果。
type DiskInfo struct {
	Path        string `json:"path"`
	Format      string `json:"format"`
	VirtualSize int64  `json:"virtual_size"`
	ActualSize  int64  `json:"actual_size"`
	FS          string `json:"fs,omitempty"`
	Label       string `json:"label,omitempty"`
	BlockSize   int64  `json:"block_size,omitempty"`
	Blocks      int64  `json:"blocks,omitempty"`
	FreeBlocks  int64  `json:"free_blocks,omitempty"`
}

var sizeRe = regexp.MustCompile(`(?i)^\s*([0-9]+(?:\.[0-9]+)?)\s*([KMGTP]?)(i?B)?\s*$`)

// ParseSize 解析 512M / 4G / 1T 这类写法（大小写不敏感，可带 B/iB）。
// 不写单位时按 MiB 处理——镜像大小用 M/G 表达最自然，裸数字当 MiB 比当字节安全。
func ParseSize(s string) (int64, error) {
	m := sizeRe.FindStringSubmatch(s)
	if m == nil {
		return 0, fmt.Errorf("大小 %q 不合法（例子：512M、4G、1T）", s)
	}
	n, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0, err
	}
	unit := strings.ToUpper(m[2])
	if unit == "" {
		unit = "M"
	}
	shift := map[string]uint{"K": 10, "M": 20, "G": 30, "T": 40, "P": 50}[unit]
	bytes := int64(n * float64(int64(1)<<shift))
	if bytes <= 0 {
		return 0, fmt.Errorf("大小 %q 太小了", s)
	}
	return bytes, nil
}

// toolPath 返回运行时里的外部工具（qemu-img / mke2fs / e2fsck / resize2fs）。
func toolPath(rt *Runtime, name string) (string, error) {
	if rt == nil {
		return "", fmt.Errorf("没有 QEMU 运行时")
	}
	p := filepath.Join(rt.Root, "bin", name)
	if st, err := os.Stat(p); err != nil || st.IsDir() {
		return "", fmt.Errorf("运行时里缺少 %s：重装 QEMU 运行时（新版运行时带磁盘工具）", name)
	}
	return p, nil
}

func runTool(rt *Runtime, logf func(string, ...any), name string, args ...string) (string, error) {
	p, err := toolPath(rt, name)
	if err != nil {
		return "", err
	}
	cmd := exec.Command(p, args...)
	cmd.Env = append(os.Environ(),
		"MKE2FS_CONFIG="+filepath.Join(rt.Root, "share", "abox", "mke2fs.conf"))
	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		return text, fmt.Errorf("%s 失败: %v\n%s", name, err, text)
	}
	if logf != nil && text != "" {
		logf("%s", text)
	}
	return text, nil
}

// qemuImgInfo 取 qemu-img info --output=json 的结论。
func qemuImgInfo(rt *Runtime, path string) (DiskInfo, error) {
	out, err := runTool(rt, nil, "qemu-img", "info", "--output=json", path)
	if err != nil {
		return DiskInfo{}, err
	}
	var raw struct {
		Format      string `json:"format"`
		VirtualSize int64  `json:"virtual-size"`
		ActualSize  int64  `json:"actual-size"`
	}
	if err := json.Unmarshal([]byte(out), &raw); err != nil {
		return DiskInfo{}, fmt.Errorf("解析 qemu-img info 失败: %w\n%s", err, out)
	}
	return DiskInfo{Path: path, Format: raw.Format, VirtualSize: raw.VirtualSize, ActualSize: raw.ActualSize}, nil
}

// CreateDisk 新建一块磁盘：qcow2（默认）或 raw，可选 ext4 格式化与 rootfs 注入。
//
// 全程用户态、不碰 loop：raw 先用稀疏文件定尺寸，mke2fs -d 直接把 rootfs 写进去，
// 需要 qcow2 时再用 qemu-img convert 转过去。
func CreateDisk(rt *Runtime, o DiskCreateOptions) error {
	if o.Path == "" {
		return fmt.Errorf("必须指定输出文件")
	}
	format := strings.ToLower(strings.TrimSpace(o.Format))
	if format == "" {
		format = "qcow2"
	}
	if format != "qcow2" && format != "raw" {
		return fmt.Errorf("磁盘格式只能是 qcow2 或 raw，收到 %q", o.Format)
	}
	fs := strings.ToLower(strings.TrimSpace(o.FS))
	if fs != "" && fs != "ext4" {
		return fmt.Errorf("目前只支持 ext4，收到 %q", o.FS)
	}
	if fs == "" && o.Rootfs != "" {
		return fmt.Errorf("注入 rootfs 需要同时格式化（--fs ext4）")
	}
	if o.Size < MinDiskSize {
		return fmt.Errorf("磁盘太小了：至少 %d MiB", MinDiskSize>>20)
	}
	stage := func(s string) {
		if o.Stage != nil {
			o.Stage(s)
		}
	}
	abs, err := filepath.Abs(o.Path)
	if err != nil {
		return err
	}
	if _, err := os.Stat(abs); err == nil {
		return fmt.Errorf("%s 已存在：换一个路径，或先删掉旧镜像", abs)
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return err
	}

	// 不格式化且要 qcow2：qemu-img 直接建，不用中间文件。
	if fs == "" && format == "qcow2" {
		stage("create")
		if _, err := runTool(rt, o.Logf, "qemu-img", "create", "-q", "-f", "qcow2", abs, strconv.FormatInt(o.Size, 10)); err != nil {
			return err
		}
		stage("done")
		return nil
	}

	raw := abs
	if format == "qcow2" {
		raw = abs + ".raw.tmp"
	}
	stage("create")
	f, err := os.OpenFile(raw, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	err = f.Truncate(o.Size)
	_ = f.Close()
	if err != nil {
		_ = os.Remove(raw)
		return fmt.Errorf("创建稀疏镜像失败: %w", err)
	}
	if raw != abs {
		defer os.Remove(raw)
	}

	if fs == "ext4" {
		rootDir := ""
		if o.Rootfs != "" {
			stage("inject")
			tmp, terr := os.MkdirTemp(filepath.Dir(abs), ".abox-rootfs-")
			if terr != nil {
				return terr
			}
			defer os.RemoveAll(tmp)
			if eerr := img.Extract(o.Rootfs, tmp, img.BuildOptions{}); eerr != nil {
				return fmt.Errorf("解包 rootfs 失败: %w", eerr)
			}
			rootDir = tmp
		}
		stage("format")
		args := []string{"-q", "-F", "-t", "ext4"}
		if o.Label != "" {
			args = append(args, "-L", o.Label)
		}
		if rootDir != "" {
			args = append(args, "-d", rootDir)
		}
		args = append(args, raw)
		if _, err := runTool(rt, o.Logf, "mke2fs", args...); err != nil {
			return err
		}
	}

	if format == "qcow2" {
		stage("convert")
		if _, err := runTool(rt, o.Logf, "qemu-img", "convert", "-f", "raw", "-O", "qcow2", raw, abs); err != nil {
			return err
		}
	}
	stage("done")
	return nil
}

// ResizeDisk 扩容磁盘（只增不减）。growFS 为真时连文件系统一起扩。
//
// qcow2 的文件系统扩容要先转 raw（resize2fs 只认裸设备/文件），扩完再转回；
// 因此需要约两倍镜像空间的临时文件，且要求这块盘当前没有虚拟机在用。
func ResizeDisk(rt *Runtime, path string, newSize int64, growFS bool, logf func(string, ...any)) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	info, err := qemuImgInfo(rt, abs)
	if err != nil {
		return err
	}
	if newSize <= info.VirtualSize {
		return fmt.Errorf("只支持扩容：当前 %d MiB，目标 %d MiB", info.VirtualSize>>20, newSize>>20)
	}
	if owner := runningVMUsing(abs); owner != "" {
		return fmt.Errorf("镜像正被虚拟机 %q 使用：先 abox vm stop -n %s 再扩容", owner, owner)
	}
	if _, err := runTool(rt, logf, "qemu-img", "resize", abs, strconv.FormatInt(newSize, 10)); err != nil {
		return err
	}
	if !growFS {
		return nil
	}
	switch info.Format {
	case "qcow2":
		raw := abs + ".resize.tmp"
		defer os.Remove(raw)
		if _, err := runTool(rt, logf, "qemu-img", "convert", "-S", "4k", "-f", "qcow2", "-O", "raw", abs, raw); err != nil {
			return err
		}
		if err := growFilesystem(rt, raw, logf); err != nil {
			return err
		}
		next := abs + ".new"
		defer os.Remove(next)
		if _, err := runTool(rt, logf, "qemu-img", "convert", "-S", "4k", "-f", "raw", "-O", "qcow2", raw, next); err != nil {
			return err
		}
		return os.Rename(next, abs)
	case "raw":
		return growFilesystem(rt, abs, logf)
	default:
		return fmt.Errorf("%s 不是可扩容的磁盘镜像（格式 %s）", abs, info.Format)
	}
}

func growFilesystem(rt *Runtime, file string, logf func(string, ...any)) error {
	// e2fsck 退出码 1 = 修了错误，仍然算成功；2 及以上才是失败。
	p, err := toolPath(rt, "e2fsck")
	if err != nil {
		return err
	}
	cmd := exec.Command(p, "-f", "-y", file)
	cmd.Env = append(os.Environ(), "MKE2FS_CONFIG="+filepath.Join(rt.Root, "share", "abox", "mke2fs.conf"))
	out, _ := cmd.CombinedOutput()
	code := 0
	if ee, ok := cmd.ProcessState.Sys().(interface{ ExitStatus() int }); ok {
		code = ee.ExitStatus()
	}
	if code > 1 {
		return fmt.Errorf("e2fsck 失败: %v\n%s", err, strings.TrimSpace(string(out)))
	}
	if logf != nil {
		logf("%s", strings.TrimSpace(string(out)))
	}
	_, err = runTool(rt, logf, "resize2fs", file)
	return err
}

// FormatDisk 格式化一块已有的 raw 镜像；qcow2 请重新 create（避免大镜像来回转换）。
func FormatDisk(rt *Runtime, path, fs, label, rootfs string, logf func(string, ...any)) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if st, serr := os.Stat(abs); serr != nil || st.IsDir() {
		return fmt.Errorf("镜像 %s 不可用: %v", abs, serr)
	}
	format, err := DetectFormat(abs)
	if err != nil {
		return err
	}
	if format != "raw" {
		return fmt.Errorf("%s 是 %s：格式化请用 abox vm disk create 重新生成（可带 --rootfs）", abs, format)
	}
	if fs != "ext4" {
		return fmt.Errorf("目前只支持 ext4")
	}
	rootDir := ""
	if rootfs != "" {
		tmp, terr := os.MkdirTemp(filepath.Dir(abs), ".abox-rootfs-")
		if terr != nil {
			return terr
		}
		defer os.RemoveAll(tmp)
		if eerr := img.Extract(rootfs, tmp, img.BuildOptions{}); eerr != nil {
			return fmt.Errorf("解包 rootfs 失败: %w", eerr)
		}
		rootDir = tmp
	}
	args := []string{"-q", "-F", "-t", "ext4"}
	if label != "" {
		args = append(args, "-L", label)
	}
	if rootDir != "" {
		args = append(args, "-d", rootDir)
	}
	args = append(args, abs)
	_, err = runTool(rt, logf, "mke2fs", args...)
	return err
}

// ReadDiskInfo 汇总 qemu-img 与（raw 镜像的）ext4 信息。
func ReadDiskInfo(rt *Runtime, path string) (DiskInfo, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return DiskInfo{}, err
	}
	info, err := qemuImgInfo(rt, abs)
	if err != nil {
		return DiskInfo{}, err
	}
	if info.Format != "raw" {
		return info, nil
	}
	// dumpe2fs 只对 ext4/raw 有意义；不是 ext4 就只回 qemu-img 的结论。
	out, err := runTool(rt, nil, "dumpe2fs", "-h", abs)
	if err != nil {
		return info, nil
	}
	info.FS = "ext4"
	for _, line := range strings.Split(out, "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		switch strings.TrimSpace(k) {
		case "Filesystem volume name":
			info.Label = v
		case "Block count":
			info.Blocks, _ = strconv.ParseInt(v, 10, 64)
		case "Block size":
			info.BlockSize, _ = strconv.ParseInt(v, 10, 64)
		case "Free blocks":
			info.FreeBlocks, _ = strconv.ParseInt(v, 10, 64)
		}
	}
	return info, nil
}

// runningVMUsing 找出正在使用该镜像的虚拟机；没有就返回空串。
func runningVMUsing(image string) string {
	list, err := List()
	if err != nil {
		return ""
	}
	for _, m := range list {
		if m.Running() && m.Image == image {
			return m.Name
		}
	}
	return ""
}

// ImageDeletionRoots 是「彻底删除虚拟机」允许连带删除的镜像目录。
// 与容器的 rootfs 删除同一套思路：只碰 abox 自己管理的落点，用户自己放的镜像一律不删，
// 毁掉别人的数据比留一个孤儿文件严重得多。
func ImageDeletionRoots() []string {
	return []string{
		filepath.Join(inst.Home(), "images"),
		"/data/local/Abox/Images",
	}
}

// CheckImageDeletable 在删除登记前校验镜像能否连带删除：目录在白名单内，
// 且没有别的虚拟机（含已停止的登记）还在用同一个镜像文件。
func CheckImageDeletable(name, image string) error {
	abs := filepath.Clean(image)
	allowed := false
	for _, root := range ImageDeletionRoots() {
		if abs == root || strings.HasPrefix(abs, root+string(os.PathSeparator)) {
			allowed = true
			break
		}
	}
	if !allowed {
		return fmt.Errorf("镜像 %s 不在允许删除的目录（%s）：只删登记不动文件",
			abs, strings.Join(ImageDeletionRoots(), "、"))
	}
	list, err := List()
	if err != nil {
		return err
	}
	for _, m := range list {
		if m.Name == name {
			continue
		}
		if filepath.Clean(m.Image) == abs {
			return fmt.Errorf("镜像还被虚拟机 %q 使用；先删掉那台，或只删登记", m.Name)
		}
	}
	return nil
}
