package main

import (
	"fmt"
	"os"
	"path/filepath"
)

// Layout 是 arun 在容器里用到的路径。
//
// Root 默认是 "/"，测试时用 `--root` 或 ARUN_ROOT 指到临时目录：
// 没有这一层，监督逻辑就得靠 root 权限才能测，而 root 权限下测出来的
// 「成功」往往只是「没被权限挡」，不代表逻辑对。
type Layout struct {
	Root    string
	DefDir  string
	RunDir  string
	LogDir  string
	CtlSock string
}

func newLayout(root string) Layout {
	if root == "" {
		root = os.Getenv("ARUN_ROOT")
	}
	if root == "" {
		root = "/"
	}
	root = filepath.Clean(root)
	run := filepath.Join(root, "run", "arun")
	return Layout{
		Root:    root,
		DefDir:  filepath.Join(root, "etc", "arun.d"),
		RunDir:  run,
		LogDir:  filepath.Join(root, "var", "log", "arun"),
		CtlSock: filepath.Join(run, "ctl.sock"),
	}
}

// logPath 是一个服务的日志文件。名字已经过定义校验（只允许安全字符），
// 这里仍再走一遍净化：定义目录可能被手工建出来，名字里带 ".." 不能把日志写出 Root。
func (l Layout) logPath(name string) string {
	return filepath.Join(l.LogDir, sanitize(name)+".log")
}

// ensureRuntimeDirs 补齐服务运行所需的基础目录。
//
// arun 跑在容器的 systemd 环境下，容器把 /run 挂成 tmpfs（每次启动清空），
// 而 rootfs 里 /run/lock 这些目录不会自动出现——脚本类服务（apache2ctl 的
// mktemp、postgres 的 lockfile 等）会直接报错。systemd 原生靠 tmpfiles.d 兜底，
// arun 作为容器里的服务管理器，在 supervisor 启动时同样兜一遍底：
//   - /run/lock   0755 root：Debian 系脚本服务的锁目录
//   - /run/openrc 0755 root：OpenRC 的 flock 锁目录（缺它 rc-service 报
//     "failed to acquire lock: Bad file descriptor"），softlevel 标记 boot 完成
//   - /tmp        1777：容器可能没把 /tmp 挂 tmpfs，得保证可写
//
// 只增不抢：已存在且权限更宽松的目录不动；建目录失败不致命，记到 stderr 继续。
func (l Layout) ensureRuntimeDirs() {
	dirs := []struct {
		path string
		mode os.FileMode
	}{
		{filepath.Join(l.Root, "run", "lock"), 0o755},
		{filepath.Join(l.Root, "run", "openrc"), 0o755},
		// Go 的 os.FileMode 里 sticky 是 os.ModeSticky 标志位，直接写 0o1777
		// 会被 syscallMode 丢掉 S_ISVTX（实测 chmod 后 sticky 位丢失），必须显式带上。
		{filepath.Join(l.Root, "tmp"), 0o777 | os.ModeSticky},
	}
	for _, d := range dirs {
		st, err := os.Stat(d.path)
		if err == nil && st.IsDir() {
			continue
		}
		if err := os.MkdirAll(d.path, d.mode); err != nil {
			fmt.Fprintf(os.Stderr, "arun: 无法创建运行目录 %s: %v\n", d.path, err)
			continue
		}
		_ = os.Chmod(d.path, d.mode) // MkdirAll 受 umask 影响，sticky/写位必须显式保证
	}
	// softlevel 标记 OpenRC 已 boot（rc-service 没有它会拒绝 start 依赖的服务）
	soft := filepath.Join(l.Root, "run", "openrc", "softlevel")
	if _, err := os.Stat(soft); err != nil {
		_ = os.WriteFile(soft, []byte("default\n"), 0o644)
	}
}

// safeName 判断服务名能不能安全地当文件名用
func safeName(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == '-', r == '_', r == '.':
		default:
			return false
		}
	}
	return s != "." && s != ".." && !filepath.IsAbs(s)
}

// sanitize 把不安全字符换成下划线（只用于日志名，不改服务名本身）
func sanitize(s string) string {
	out := make([]rune, 0, len(s))
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == '-', r == '_', r == '.':
			out = append(out, r)
		default:
			out = append(out, '_')
		}
	}
	if len(out) > 48 {
		out = out[:48]
	}
	if len(out) == 0 {
		return "service"
	}
	return string(out)
}
