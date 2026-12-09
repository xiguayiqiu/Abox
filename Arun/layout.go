package main

import (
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
