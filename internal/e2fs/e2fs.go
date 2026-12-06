// Package e2fs 负责定位 ext4 工具（mke2fs/e2fsck/resize2fs/…）：优先用 abox 自带的那份，
// 找不到才退回 PATH。
//
// 为什么要自带：stock Android 根本没有可用的 e2fsprogs——toolbox 里没有 mke2fs，
// busybox 的精简 mke2fs 不支持 -d 目录播种，而「在发行版里 apt install e2fsprogs」
// 又要求容器已经起得来，成了循环依赖。交叉编译好的静态二进制用 go:embed 打进 abox，
// 第一次用到时解包到状态目录，所以 `adb push` 单个文件就能在设备上做磁盘。
package e2fs

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"abox/internal/inst"
)

// Tools 是随 abox 自带的 e2fsprogs 工具，也是 scripts/build-e2fsprogs.sh 的构建清单。
var Tools = []string{"mke2fs", "e2fsck", "resize2fs", "tune2fs", "debugfs", "dumpe2fs"}

// 工具来源。
const (
	SourceBuiltin = "builtin" // abox 自带（go:embed 解包到状态目录）
	SourceDir     = "dir"     // ABOX_E2FSDIR 指向的目录
	SourcePath    = "path"    // PATH 里找到的（PC 上的发行版 e2fsprogs、App 装的目录）
)

var (
	once       sync.Once
	builtinDir string
	builtinErr string
)

// Embedded 表示当前这个 abox 二进制是否带着本架构的工具。
// PC（GOARCH=amd64/arm 之外的组合）构建不带，用系统装的 e2fsprogs。
func Embedded() bool { return dataDir != "" && hasEmbeddedTools() }

// Version 返回内置 e2fsprogs 的版本号；没内置时返回空。
func Version() string {
	if dataDir == "" {
		return ""
	}
	b, err := fs.ReadFile(dataFS, dataDir+"/VERSION")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// Arch 返回内置工具的目标架构（arm64/arm），没内置时为空。
func Arch() string { return dataArch }

// Problem 返回内置工具不可用的原因，供 doctor 和报错文案用；可用时返回空。
func Problem() string {
	if dataDir == "" {
		return "本次构建未内置 e2fsprogs"
	}
	if !hasEmbeddedTools() {
		return "本次构建未内置 e2fsprogs（执行 make e2fsprogs 后重新 make android-arm64）"
	}
	ensureBuiltin()
	return builtinErr
}

// CacheDir 是内置工具的解包目录：ABOX_E2FSDIR 优先，否则 $ABOX_HOME/e2fs。
func CacheDir() string {
	if d := os.Getenv("ABOX_E2FSDIR"); d != "" {
		return d
	}
	return filepath.Join(inst.Home(), "e2fs")
}

// Lookup 返回 name 的可执行路径与来源；全都找不到时返回空串。
func Lookup(name string) (path, source string) {
	if d := os.Getenv("ABOX_E2FSDIR"); d != "" {
		if p := executableIn(d, name); p != "" {
			return p, SourceDir
		}
	}
	if d := builtinDirIfAny(); d != "" {
		if p := executableIn(d, name); p != "" {
			return p, SourceBuiltin
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p, SourcePath
	}
	return "", ""
}

// Path 只关心路径，找不到返回空。
func Path(name string) string { p, _ := Lookup(name); return p }

// Available 判断工具是否可用。
func Available(name string) bool { return Path(name) != "" }

// Missing 返回 names 里不可用的那些，顺序保持不变。
func Missing(names ...string) []string {
	var out []string
	for _, n := range names {
		if !Available(n) {
			out = append(out, n)
		}
	}
	return out
}

// Cmd 组装一条外部命令，并在用内置 mke2fs 时把随包的 mke2fs.conf 通过
// MKE2FS_CONFIG 传进去——设备上没有 /etc/mke2fs.conf，不指定的话各版本
// 默认值不一致，做出来的镜像特性会随 abox 版本漂移。
func Cmd(name string, args ...string) (*exec.Cmd, error) {
	path, source := Lookup(name)
	if path == "" {
		return nil, fmt.Errorf("找不到 %s：%s", name, Problem())
	}
	cmd := exec.Command(path, args...)
	if name == "mke2fs" && source == SourceBuiltin {
		if conf := filepath.Join(dirOf(path), "mke2fs.conf"); fileExists(conf) {
			cmd.Env = append(os.Environ(), "MKE2FS_CONFIG="+conf)
		}
	}
	return cmd, nil
}

// Describe 用一句话说明现在用的是哪份 e2fsprogs，供 doctor 与自检输出。
func Describe() string {
	p, src := Lookup("mke2fs")
	switch src {
	case SourceBuiltin:
		return fmt.Sprintf("abox 内置 e2fsprogs %s（%s），解包在 %s", Version(), Arch(), CacheDir())
	case SourceDir:
		return "ABOX_E2FSDIR: " + filepath.Dir(p)
	case SourcePath:
		return "PATH: " + p
	default:
		return "不可用：" + Problem()
	}
}

// ensureBuiltin 惰性解包：一个进程只做一次。
func ensureBuiltin() string {
	once.Do(func() {
		dir, err := extract()
		builtinDir = dir
		if err != nil {
			builtinErr = err.Error()
		}
	})
	return builtinDir
}

// builtinDirIfAny 允许在没内置的情况下直接跳过解包。
func builtinDirIfAny() string {
	if !Embedded() {
		return ""
	}
	return ensureBuiltin()
}

func extract() (string, error) {
	if dataDir == "" || !hasEmbeddedTools() {
		return "", nil
	}
	dir := CacheDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("无法创建解包目录 %s: %w", dir, err)
	}
	names := append(append([]string{}, Tools...), "mke2fs.conf")
	if ready(dir, names) {
		return dir, nil
	}
	for _, n := range names {
		b, err := fs.ReadFile(dataFS, dataDir+"/"+n)
		if err != nil {
			continue // mke2fs.conf 可能没有，工具缺则在下面统一报错
		}
		mode := os.FileMode(0o644)
		if n != "mke2fs.conf" {
			mode = 0o755
		}
		if err := writeFileAtomic(filepath.Join(dir, n), b, mode); err != nil {
			return "", fmt.Errorf("解包 %s 失败: %w", n, err)
		}
	}
	for _, n := range Tools {
		if executableIn(dir, n) == "" {
			return "", fmt.Errorf("解包后 %s 仍不可执行（%s 不可写或挂载为 noexec？）", n, dir)
		}
	}
	markReady(dir)
	return dir, nil
}

// ready 判断解包目录是否已经是当前这份内置工具：版本标记对得上且文件都在。
// 升级 abox 后内置版本会变，标记不匹配就重新解包。
func ready(dir string, names []string) bool {
	b, err := os.ReadFile(filepath.Join(dir, ".ready"))
	if err != nil || strings.TrimSpace(string(b)) != readyToken() {
		return false
	}
	for _, n := range names {
		if !fileExists(filepath.Join(dir, n)) {
			return false
		}
	}
	return true
}

func markReady(dir string) {
	_ = os.WriteFile(filepath.Join(dir, ".ready"), []byte(readyToken()+"\n"), 0o644)
}

func readyToken() string { return fmt.Sprintf("%s/%s", dataArch, Version()) }

// hasEmbeddedTools 检查这次构建到底有没有把工具真打进来。
// data 目录只有 .gitkeep 时（没跑 make e2fsprogs 就编了 Android 二进制）返回 false，
// 让上层退回 PATH 并在 doctor 里说清楚原因。
func hasEmbeddedTools() bool {
	if dataDir == "" {
		return false
	}
	for _, n := range Tools {
		if _, err := fs.Stat(dataFS, dataDir+"/"+n); err != nil {
			return false
		}
	}
	return true
}

// executableIn 在 dir 里找 name，要求是普通文件且带执行位。
func executableIn(dir, name string) string {
	p := filepath.Join(dir, name)
	st, err := os.Stat(p)
	if err != nil || st.IsDir() || st.Mode()&0o111 == 0 {
		return ""
	}
	return p
}

func dirOf(path string) string { return filepath.Dir(path) }

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// writeFileAtomic 先写临时文件再 rename：并发跑多个 abox 时不会看到半个二进制。
func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Chmod(name, mode); err != nil {
		os.Remove(name)
		return err
	}
	return os.Rename(name, path)
}
