// Package img 负责 rootfs 目录的解包与查看：从压缩包/目录还原出一份可用的发行版根目录，
// 并回答「这个目录装过发行版没有」「里面是哪个发行版」这类启动前必须确认的问题。
//
// 纯 Go 实现，不需要 root，也不依赖任何外部工具（e2fsprogs、busybox 都不用），
// 因此在 PC 上解好再 push 到设备同样可行。
package img

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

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

// DirLooksPopulated 判断 rootfs 目录里是否装了发行版。
//
// 只能看真实文件：一个解包成功的 rootfs 必有 /bin/sh，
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

// BuildOptions 控制解包过程。
type BuildOptions struct {
	Quiet bool
	Log   io.Writer
	Logf  func(format string, a ...any)
	// Progress 在解压归档时按读取进度回调：done/total 是压缩包字节。
	// 目录复制没有总字节数，不会调用它（调用方按“不确定进度”处理）。
	Progress func(done, total int64)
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
