// Package img 实现 ext4 虚拟磁盘的创建、格式化、扩容，以及把发行版 rootfs 灌进磁盘。
//
// 制作 rootfs 走 mke2fs -d 路线：先在临时目录解包，再一次性写出 ext4，
// 因此不需要 loop 设备、也不需要 root，能在 PC 上做好镜像再推给设备。
//
// 工具本身由 internal/e2fs 定位：Android 构建把静态 e2fsprogs 打进 abox 自带，
// 不再依赖设备上的 Android/busybox 工具。
package img

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"abox/internal/e2fs"
)

// MinSize 是 PRD 规定的最小磁盘大小。
const MinSize = 50 << 20

// DefaultFSType 固定为 ext4，Android 内核普遍自带 ext4。
const DefaultFSType = "ext4"

// ParseSize 解析 50M / 2GB / 1.5G / 4096 这类大小写法，缺省单位是 MB。
func ParseSize(s string) (int64, error) {
	txt := strings.TrimSpace(s)
	if txt == "" {
		return 0, errors.New("大小为空的")
	}
	txt = strings.ReplaceAll(txt, "，", "")
	upper := strings.ToUpper(txt)
	mul := int64(1 << 20)
	switch {
	case strings.HasSuffix(upper, "KB"):
		mul, upper = 1<<10, upper[:len(upper)-2]
	case strings.HasSuffix(upper, "MB"):
		mul, upper = 1<<20, upper[:len(upper)-2]
	case strings.HasSuffix(upper, "GB"):
		mul, upper = 1<<30, upper[:len(upper)-2]
	case strings.HasSuffix(upper, "TB"):
		mul, upper = 1<<40, upper[:len(upper)-2]
	case strings.HasSuffix(upper, "K"):
		mul, upper = 1<<10, upper[:len(upper)-1]
	case strings.HasSuffix(upper, "M"):
		mul, upper = 1<<20, upper[:len(upper)-1]
	case strings.HasSuffix(upper, "G"):
		mul, upper = 1<<30, upper[:len(upper)-1]
	case strings.HasSuffix(upper, "T"):
		mul, upper = 1<<40, upper[:len(upper)-1]
	case strings.HasSuffix(upper, "B"):
		mul, upper = 1, upper[:len(upper)-1]
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(upper), 64)
	if err != nil {
		return 0, fmt.Errorf("无法解析大小 %q（例子：50M、2G、1.5G）", txt)
	}
	if f <= 0 {
		return 0, fmt.Errorf("大小必须大于 0，收到 %q", txt)
	}
	return int64(f * float64(mul)), nil
}

// FormatSize 把字节数渲染成人类可读形式。
func FormatSize(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%dB", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f%c", float64(b)/float64(div), "KMGTP"[exp])
}

// DefaultName 给磁盘名补上 .ext4 后缀。
func DefaultName(name string) string {
	if name == "" {
		return ""
	}
	if strings.HasSuffix(strings.ToLower(name), ".ext4") || strings.HasSuffix(strings.ToLower(name), ".img") {
		return name
	}
	return name + ".ext4"
}

// Create 生成一个指定大小的稀疏文件（不含文件系统）。
func Create(path string, size int64, force bool) error {
	if size < MinSize {
		return fmt.Errorf("磁盘最小 %s，当前 %s", FormatSize(MinSize), FormatSize(size))
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if _, err := os.Stat(path); err == nil && !force {
		return fmt.Errorf("%s 已存在（加 --force 覆盖）", path)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := f.Truncate(size); err != nil {
		return err
	}
	return f.Sync()
}

// FileSize 返回文件字节数。
func FileSize(path string) (int64, error) {
	st, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	if st.IsDir() {
		return 0, fmt.Errorf("%s 是目录", path)
	}
	return st.Size(), nil
}

// Mkfs 在镜像文件上建立 ext4 文件系统。
func Mkfs(path string, label string, quiet bool) error {
	if _, err := os.Stat(path); err != nil {
		return err
	}
	args := []string{"-F", "-t", DefaultFSType, "-E", "lazy_itable_init=1,lazy_journal_init=1"}
	if label != "" {
		args = append(args, "-L", label)
	}
	if quiet {
		args = append(args, "-q")
	}
	return run("mke2fs", append(args, path)...)
}

// Grow 扩容镜像：先把文件变大，再让 ext4 长满。只增不减。
func Grow(path string, newSize int64, quiet bool) error {
	cur, err := FileSize(path)
	if err != nil {
		return err
	}
	if newSize <= cur {
		return fmt.Errorf("新大小 %s 必须大于当前 %s（不支持缩容，缩容需要 loop 挂载 + e2fsck）",
			FormatSize(newSize), FormatSize(cur))
	}
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	if err := f.Truncate(newSize); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	f.Close()
	if !HasFS(path) {
		return nil // 还没有文件系统，只是文件变大
	}
	// e2fsck 返回 1 表示“已修正错误”，属于正常结果。
	if err := runAllow1("e2fsck", "-fy", path); err != nil {
		return err
	}
	// resize2fs 的裸数字单位是文件系统块（1K），这里显式写成 K 避免歧义。
	return run("resize2fs", "-f", path, strconv.FormatInt(newSize/1024, 10)+"K")
}

// populatedMarker 是上次记录下来的发行版标志文件，仅用于错误提示。
var populatedMarker = "/bin/sh"

// LooksPopulated 判断镜像里是否已经装过发行版（而不是刚 mkfs 的空盘）。
//
// abox img rootfs 的标准流程是 create -> mkfs -> rootfs，空盘必须放行，
// 只有装过东西的磁盘才需要 --reformat 确认。用 debugfs 只读查超级块下的真实路径，
// 比按“已用块数”猜可靠：一个 400M 的空盘光 inode 表就占 26M。
// 没有 debugfs 时退化成“有文件系统就拦”，宁可多问一句。
func LooksPopulated(path string) bool {
	if !HasFS(path) {
		return false
	}
	if !HasTool("debugfs") {
		return true
	}
	for _, marker := range []string{"/bin/sh", "/etc/os-release", "/usr/bin"} {
		if debugfsHas(path, marker) {
			populatedMarker = marker
			return true
		}
	}
	populatedMarker = "/bin/sh"
	return false
}

// DirLooksPopulated 判断 rootfs 目录里是否装了发行版。
//
// 目录模式没有超级块可查，只能看真实文件：一个解包成功的 rootfs 必有 /bin/sh，
// 空目录或只解了一半的情况必须挡下来，否则启动后 chroot 里连 sh 都没有。
func DirLooksPopulated(dir string) bool {
	for _, marker := range []string{"bin/sh", "etc/os-release", "usr/bin"} {
		if pathExists(dir, marker) {
			return true
		}
	}
	return false
}

// DirHasShell 判断 rootfs 目录里有没有 /bin/sh（exec 与登录 shell 都靠它）。
func DirHasShell(dir string) bool { return pathExists(dir, "bin/sh") }

// pathExists 判断目录下的相对路径在不在，悬空的符号链接也算在。
//
// Alpine 的 /bin/sh 是指向 /bin/busybox 的绝对链接：在 chroot 里完全正确，
// 但从宿主 stat 它会顺着链接解析到宿主根目录而失败，所以必须退回 Lstat。
func pathExists(dir, rel string) bool {
	p := filepath.Join(dir, rel)
	if _, err := os.Stat(p); err == nil {
		return true
	}
	_, err := os.Lstat(p)
	return err == nil
}

// DirSummary 渲染 rootfs 目录的摘要：路径 + 发行版名（能读到时）。
func DirSummary(dir string) string {
	if b, err := os.ReadFile(filepath.Join(dir, "etc/os-release")); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			if name, ok := strings.CutPrefix(line, "NAME="); ok {
				return dir + "  " + strings.Trim(strings.TrimSpace(name), "\"")
			}
		}
	}
	return dir
}

// debugfsHas 用 debugfs 只读查一个路径是否存在。
//
// debugfs 即使 “File not found” 也返回 0，所以必须看输出内容而不是退出码。
func debugfsHas(path, ino string) bool {
	cmd, err := e2fs.Cmd("debugfs", "-R", "stat "+ino, path)
	if err != nil {
		return false
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return false
	}
	txt := string(out)
	return strings.Contains(txt, "Inode: ") && !strings.Contains(txt, "not found")
}

// HasFS 粗略判断镜像里是否已经有 ext 文件系统（超级块 magic 0xEF53）。
func HasFS(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var buf [2]byte
	if _, err := f.ReadAt(buf[:], 1024+56); err != nil {
		return false
	}
	return buf[0] == 0x53 && buf[1] == 0xEF
}

// Allocated 返回文件真实占用的物理字节数。
//
// 稀疏文件（img create 的结果）会远小于逻辑大小；这也是设备上最容易看错的地方：
// `df /data` 少掉的是实占，而 ext4 自己报的「已用」把 inode 表和日志都算进去了。
func Allocated(path string) (int64, bool) {
	var st syscall.Stat_t
	if err := syscall.Stat(path, &st); err != nil {
		return 0, false
	}
	return int64(st.Blocks) * 512, true
}

// Usage 返回 ext4 镜像的容量使用情况。
type Usage struct {
	Total int64
	Free  int64
	Used  int64
}

// DiskUsage 用 dumpe2fs 读取镜像的块统计；失败时返回 nil。
func DiskUsage(path string) *Usage {
	cmd, err := e2fs.Cmd("dumpe2fs", "-h", path)
	if err != nil {
		return nil
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil
	}
	var blockCount, freeBlocks, blockSize int64
	for _, line := range strings.Split(string(out), "\n") {
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		n, _ := strconv.ParseInt(strings.TrimSpace(val), 10, 64)
		switch strings.TrimSpace(key) {
		case "Block count":
			blockCount = n
		case "Free blocks":
			freeBlocks = n
		case "Block size":
			blockSize = n
		}
	}
	if blockCount == 0 || blockSize == 0 {
		return nil
	}
	total := blockCount * blockSize
	free := freeBlocks * blockSize
	return &Usage{Total: total, Free: free, Used: total - free}
}

// BuildRootfs 把 src（rootfs 目录或压缩包）灌进镜像。
//
// out 为空或与 image 相同（含 "."）时原地制作，否则先复制一份再在新文件上制作。
func BuildRootfs(src, image, out string, opt BuildOptions) (string, error) {
	if src == "" {
		return "", errors.New("rootfs 来源为空")
	}
	if _, err := os.Stat(src); err != nil {
		return "", fmt.Errorf("rootfs 来源不可用: %w", err)
	}
	target, err := resolveTarget(image, out)
	if err != nil {
		return "", err
	}
	if LooksPopulated(target) && !opt.Reformat {
		return "", fmt.Errorf("%s 已经装有发行版（找到 %s），制作 rootfs 会覆盖它；确认请加 --reformat",
			target, populatedMarker)
	}
	stage, err := os.MkdirTemp(stagingDir(), "rootfs-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stage)

	logf := opt.LogfOrDefault()
	logf("解包 %s -> %s\n", src, stage)
	if err := Extract(src, stage, opt); err != nil {
		return "", err
	}
	logf("写入 ext4：%s\n", target)
	args := []string{"-F", "-t", DefaultFSType, "-d", stage, "-E", "lazy_itable_init=1,lazy_journal_init=1"}
	if opt.Label != "" {
		args = append(args, "-L", opt.Label)
	}
	if opt.Quiet {
		args = append(args, "-q")
	}
	if err := run("mke2fs", append(args, target)...); err != nil {
		return target, fmt.Errorf("写入 ext4 失败（镜像偏小？先 abox img resize 扩容）: %w", err)
	}
	if u := DiskUsage(target); u != nil {
		logf("完成：%s 已用 %s / 剩余 %s\n", target, FormatSize(u.Used), FormatSize(u.Free))
		if u.Free < 100<<20 {
			logf("提示：剩余空间不足 100MB，建议 abox img resize %s <更大的大小>\n", target)
		}
	}
	return target, nil
}

// BuildOptions 控制 rootfs 制作过程。
type BuildOptions struct {
	Label    string
	Quiet    bool
	Reformat bool
	Log      io.Writer
	Logf     func(format string, a ...any)
}

// LogfOrDefault 补齐日志函数。
func (o *BuildOptions) LogfOrDefault() func(string, ...any) {
	if o.Logf != nil {
		return o.Logf
	}
	w := o.Log
	if w == nil {
		w = os.Stderr
	}
	return func(format string, a ...any) { fmt.Fprintf(w, format, a...) }
}

func stagingDir() string {
	if h := os.Getenv("ABOX_TMPDIR"); h != "" {
		_ = os.MkdirAll(h, 0o755)
		return h
	}
	tmp := filepath.Join(os.TempDir(), "abox-build")
	_ = os.MkdirAll(tmp, 0o755)
	return tmp
}

func resolveTarget(image, out string) (string, error) {
	if image == "" {
		return "", errors.New("需要指定已创建的 Ext4 磁盘")
	}
	if _, err := os.Stat(image); err != nil {
		return "", err
	}
	if out == "" || out == "." || out == "./" || samePath(out, image) {
		return image, nil
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return "", err
	}
	if samePath(out, image) {
		return image, nil
	}
	info, err := os.Stat(out)
	if err == nil && info.IsDir() {
		out = filepath.Join(out, filepath.Base(image))
	}
	if _, err := os.Stat(out); err == nil {
		return "", fmt.Errorf("输出文件 %s 已存在（换一个 -o 路径或先删除）", out)
	}
	// 稀疏复制：只写有数据的段，避免 8GB 空盘真的写出 8GB。
	if err := copySparse(image, out); err != nil {
		return "", err
	}
	return out, nil
}

func samePath(a, b string) bool {
	aa, err1 := filepath.Abs(a)
	bb, err2 := filepath.Abs(b)
	if err1 != nil || err2 != nil {
		return false
	}
	return aa == bb
}

// LabelFor 用文件名推一个 ext4 卷标：去掉后缀、限长 16 字符。
func LabelFor(path string) string {
	base := filepath.Base(path)
	if i := strings.LastIndexByte(base, '.'); i > 0 {
		base = base[:i]
	}
	base = strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
			r == '-' || r == '_' || r == '.' {
			return r
		}
		return '-'
	}, base)
	if len(base) > 16 {
		base = base[:16]
	}
	if base == "" {
		base = "abox"
	}
	return base
}

// Show 渲染一个镜像的摘要信息（传入目录时按 rootfs 目录渲染）。
func Show(path string) string {
	if st, err := os.Stat(path); err == nil && st.IsDir() {
		return DirSummary(path)
	}
	size, err := FileSize(path)
	if err != nil {
		return err.Error()
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s  大小 %s", path, FormatSize(size))
	alloc, hasAlloc := Allocated(path)
	if hasAlloc {
		if alloc < size/2 {
			fmt.Fprintf(&b, "（实占 %s，稀疏文件）", FormatSize(alloc))
		} else if alloc >= size {
			b.WriteString("（实占已写满，没有空洞）")
		}
	}
	if HasFS(path) {
		b.WriteString("  ext4")
		if u := DiskUsage(path); u != nil {
			fmt.Fprintf(&b, "  已用 %s / 剩余 %s", FormatSize(u.Used), FormatSize(u.Free))
			// ext4 的「已用」含 inode 表与日志的记账，空盘也能占上几十 MB；
			// 与实占差得远时说明一句，否则很容易被当成磁盘被写满了。
			if hasAlloc && u.Used > alloc*4 && u.Used > 16<<20 {
				fmt.Fprintf(&b, "\n  注：ext4 报的已用是元数据记账（inode 表 + 日志），"+
					"文件真实占用是 %s", FormatSize(alloc))
			}
		}
	} else {
		b.WriteString("  未格式化")
	}
	return b.String()
}

// HasTool 检查 ext4 工具是否可用（abox 自带的内置副本优先，其次 PATH）。
func HasTool(name string) bool { return e2fs.Available(name) }

// ToolSource 返回工具来源，供 doctor 说明用的是哪一份：
// builtin（abox 自带）/ dir（ABOX_E2FSDIR）/ path（PATH）/ ""（没有）。
func ToolSource(name string) string { _, src := e2fs.Lookup(name); return src }

// RequireTools 在缺少 e2fsprogs 时给出可执行的提示。
func RequireTools(names ...string) error {
	missing := e2fs.Missing(names...)
	if len(missing) == 0 {
		return nil
	}
	if !e2fs.Embedded() {
		// PC / 其它架构的 abox 不带内置工具，用系统装的那份。
		return fmt.Errorf("缺少外部工具 %s；%s\n"+
			"Android 设备上请改用带内置 e2fsprogs 的构建（仓库根执行 make e2fsprogs 后 make android-arm64）",
			strings.Join(missing, ", "), e2fs.Problem())
	}
	// 带了内置却仍报缺，一般是解包目录不可写/挂载为 noexec。
	return fmt.Errorf("内置的 %s 用不了：%s（状态目录 %s 是否可写、是否挂载为 noexec？可用 "+
		"ABOX_E2FSDIR 指定别的解包目录）", strings.Join(missing, ", "), e2fs.Problem(), e2fs.CacheDir())
}

// run 执行 ext4 工具命令并把输出透传到 stderr。
func run(name string, args ...string) error {
	cmd, err := e2fs.Cmd(name, args...)
	if err != nil {
		return err
	}
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return fmt.Errorf("%s %s 失败（退出码 %d）: %w", name, strings.Join(args, " "),
				ee.ExitCode(), signalHint(ee))
		}
		return fmt.Errorf("执行 %s 失败: %w", name, err)
	}
	return nil
}

// runAllow1 容忍退出码 1（e2fsck 修正了问题）。
func runAllow1(name string, args ...string) error {
	cmd, err := e2fs.Cmd(name, args...)
	if err != nil {
		return err
	}
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	err = cmd.Run()
	if err == nil {
		return nil
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) && ee.ExitCode() == 1 {
		return nil
	}
	return err
}

func signalHint(err error) error {
	var ws syscall.WaitStatus
	if ee, ok := err.(*exec.ExitError); ok {
		if st, ok := ee.Sys().(syscall.WaitStatus); ok {
			ws = st
			if ws.Signaled() {
				return fmt.Errorf("被信号 %s 终止", signalName(int(ws.Signal())))
			}
		}
	}
	return err
}

func signalName(sig int) string {
	names := map[int]string{1: "SIGHUP", 2: "SIGINT", 3: "SIGQUIT", 6: "SIGABRT", 8: "SIGFPE", 9: "SIGKILL",
		11: "SIGSEGV", 13: "SIGPIPE", 14: "SIGALRM", 15: "SIGTERM"}
	if n, ok := names[sig]; ok {
		return n
	}
	return strconv.Itoa(sig)
}
