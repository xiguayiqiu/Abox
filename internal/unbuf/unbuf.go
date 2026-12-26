// Package unbuf 提供一个极小的 LD_PRELOAD shim，同时兼顾「密码提示立即可见」与
// 「包管理器进度条不闪烁」这两个相互矛盾的 stdio 缓冲需求。
//
// 背景一：TigerVNC 的 vncpasswd（以及同类程序）会 `fputs("Password: ", stdout)` 之后
// 关 ECHO、直接 `fgets` 读密码，既不写换行也不 `fflush`。glibc 在从行缓冲 stdin 读之前
// 会隐式 flush 行缓冲的 stdout，所以 Debian/Rocky(glibc) 上能看到提示；musl 不会，
// 于是 Alpine 上提示一直卡在 stdio 行缓冲里，App 终端看起来「没有任何密码交互」。
//
// 背景二：早期版本用 setvbuf(stdout, NULL, _IONBF, 0) 强制全无缓冲来修背景一，但这会
// 把 apk / apt / dnf / xbps 用 `\r` 或 `\e7...\e8\e[0K` 多次 fputs 拼出的单次进度条
// 刷新拆成一字节一帧，App 终端在帧间渲染出半截/擦除态，导致所有发行版的进度条一闪一闪。
//
// 现状：constructor 设回行缓冲 _IOLBF（让一次进度条刷新合并为一帧），并拦截 read(0)
// 与 tcsetattr 在阻塞读 / 关 ECHO 前 fflush(stdout)，补齐 musl 缺失的隐式 flush。
// 以 -nostdlib 编译，外部符号仅 stdout / setvbuf / fflush / dlsym，由 musl 或 glibc
// 在加载时解析。二进制嵌进 abox，启动时落到 /run（tmpfs），不改动用户 rootfs。
package unbuf

import (
	_ "embed"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

//go:embed libabox-unbuf-arm64.so
var arm64SO []byte

//go:embed libabox-unbuf-amd64.so
var amd64SO []byte

//go:embed libabox-unbuf-arm.so
var armSO []byte

// Name 是落到 /run 里的共享库文件名，也是 LD_PRELOAD 用的 soname。
const Name = "libabox-unbuf.so"

// Path 是容器内的固定落点（/run 是每次启动新挂的 tmpfs）。
const Path = "/run/" + Name

// Bytes 返回与当前 GOARCH 匹配的 shim；UML 客户机与宿主架构一致。
// 不认识的架构返回 nil，调用方直接跳过即可，不影响会话可用性。
func Bytes() []byte {
	switch runtime.GOARCH {
	case "arm64":
		return arm64SO
	case "amd64":
		return amd64SO
	case "arm":
		return armSO
	default:
		return nil
	}
}

// Install 把 shim 写到 dir（通常是容器内的 /run）并返回完整路径。
// 无匹配架构时返回空路径与 nil，调用方据此跳过 LD_PRELOAD。
func Install(dir string) (string, error) {
	b := Bytes()
	if len(b) == 0 {
		return "", nil
	}
	p := filepath.Join(dir, Name)
	if err := os.WriteFile(p, b, 0o644); err != nil {
		return "", err
	}
	return p, nil
}

// EnvValue 在原 LD_PRELOAD 值后追加 shim，去重并保留用户已有的预加载库。
func EnvValue(base string) string {
	if Bytes() == nil {
		return base
	}
	parts := strings.Fields(base)
	for _, p := range parts {
		if p == Path {
			return base
		}
	}
	parts = append(parts, Path)
	return strings.Join(parts, " ")
}

// PreloadEnv 返回要叠加到会话环境的 KEY=VALUE；没有匹配架构时返回 nil。
func PreloadEnv(existing string) []string {
	if Bytes() == nil {
		return nil
	}
	return []string{"LD_PRELOAD=" + EnvValue(existing)}
}

// PreloadEnvFor 从一份 KEY=VALUE 环境里取现有 LD_PRELOAD，叠加 shim 后返回增量环境。
func PreloadEnvFor(env []string) []string {
	existing := ""
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok && k == "LD_PRELOAD" {
			existing = v
			break
		}
	}
	return PreloadEnv(existing)
}
