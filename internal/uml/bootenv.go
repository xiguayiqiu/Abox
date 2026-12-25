//go:build linux

package uml

import (
	"abox/internal/i18n"
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"abox/internal/environ"
	"abox/internal/shellinit"
)

// androidHostEnv 是登录 shell 从父进程（__uml 继承的 Android 宿主环境）漏进来的变量。
// 与类 chroot 模式一致：容器 profile 没重新赋值时，这些变量会让容器工具选到宿主的
// /system/bin 版本或动态库，直接清掉。
var androidHostEnv = map[string]bool{
	"BOOTCLASSPATH":        true,
	"DEX2OATBOOTCLASSPATH": true,
	"ANDROID_DATA":         true,
	"ANDROID_ROOT":         true,
	"ANDROID_ART_ROOT":     true,
	"ANDROID_RUNTIME_ROOT": true,
	"ANDROID_TZDATA_ROOT":  true,
	"ANDROID_I18N_ROOT":    true,
	"ANDROID_HOSTNAME":     true,
	"ASAN_OPTIONS":         true,
	"LD_LIBRARY_PATH":      true,
}

var androidPathDirs = []string{"/system", "/apex", "/vendor", "/product", "/odm", "/data/"}

// loadBootEnv 在 UML 客户机里模拟一次登录，拿到 /etc/profile 与 profile/rc 导出的变量，
// 供非交互 exec 与自启会话使用；交互 shell 自己也会读 profile/rc，因此不会再叠加一遍。
func loadBootEnv(r shellinit.Resolver) (bootEnv, pamEnv []string, envShell string) {
	pamEnv = shellinit.ReadPamEnv("/")
	shell := bootShellPath(r)
	if shell == "" {
		return nil, pamEnv, ""
	}
	seed := shellinit.SeedEnv(nil, "dumb", shell, false)
	seed = shellinit.OverlayEnv(seed, environ.From(os.Environ()))
	seed = shellinit.OverlayEnv(seed, pamEnv)
	out, err := captureShellEnv(shell, "-lic", seed)
	if err != nil {
		i18n.Fprintf(os.Stderr, "abox uml-init: 读取容器登录环境失败（%s）: %v\n", "abox uml-init: failed to read container login environment (%s): %v\n", shell, err)
		return nil, pamEnv, shell
	}
	env := shellinit.ParseShellEnv(out)
	if filepath.Base(shell) == "bash" {
		// 登录 bash 只读 profile 系文件，~/.bashrc 要交互非登录才读；补抓一次。
		seed2 := shellinit.OverlayEnv(seed, env)
		if extra, err := captureShellEnv(shell, "-ic", seed2); err == nil {
			env = shellinit.OverlayEnv(env, shellinit.ParseShellEnv(extra))
		}
	}
	if len(env) == 0 {
		return nil, pamEnv, shell
	}
	return sanitizeBootEnv(env), pamEnv, shell
}

func captureShellEnv(shell, flag string, seed []string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), shellinit.BootEnvTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, shell, flag, shellinit.BootEnvCommand)
	cmd.Env = seed
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return nil, i18n.Errorf("登录 shell 超时（%s）", "login shell timed out (%s)", shellinit.BootEnvTimeout)
		}
		return nil, err
	}
	return out.Bytes(), nil
}

func bootShellPath(r shellinit.Resolver) string {
	if p := r.Resolve(r.Shell); p != "" && shellinit.CaptureCapableShell(p) {
		return p
	}
	if p := r.PasswdShell(nil); p != "" && shellinit.CaptureCapableShell(p) {
		return p
	}
	for _, p := range []string{"/bin/bash", "/usr/bin/bash", "/bin/zsh", "/usr/bin/zsh", "/bin/sh"} {
		if shellinit.Exists("/", p) {
			return p
		}
	}
	return ""
}

func sanitizeBootEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || !shellinit.ValidEnvName(k) {
			continue
		}
		if androidHostEnv[k] {
			continue
		}
		if k == "PATH" {
			v = containerPath(v)
			if v == "" {
				continue
			}
		}
		out = append(out, k+"="+v)
	}
	return out
}

func containerPath(path string) string {
	seen := make(map[string]bool, 8)
	parts := make([]string, 0, 8)
	for _, d := range strings.Split(path, ":") {
		if d == "" || seen[d] || hostPathDir(d) {
			continue
		}
		seen[d] = true
		parts = append(parts, d)
	}
	if len(parts) == 0 {
		return shellinit.DefaultPath
	}
	return strings.Join(parts, ":")
}

func hostPathDir(dir string) bool {
	for _, p := range androidPathDirs {
		if strings.HasPrefix(dir, p) {
			return true
		}
	}
	return false
}
