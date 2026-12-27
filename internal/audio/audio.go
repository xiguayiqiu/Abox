// Package audio 提供一个 libasound.so.2 包装库（并作为 LD_PRELOAD 预加载），
// 把容器内 ALSA 播放流转发给 Abox App 的 AudioTrack 桥，从而让
// ffmpeg / mpv / vlc 等媒体的声音从 Android 扬声器正常输出。
//
// 背景：Android 上声音必须经 audioserver（AudioTrack）才能由 HAL 路由到扬声器、
// 受媒体音量与耳机/蓝牙切换控制；容器直接写 /dev/snd 的 ALSA PCM 节点
// 不会真正出声，还会和 audioserver 抢设备。
//
// 包装库与真实 alsa-lib 同名（soname libasound.so.2），接管少量 snd_pcm_*，
// 把播放打开到内置 "null" 插件，按协商采样率做实时节拍（避免整段 PCM 瞬间
// 灌满 TCP 导致进度条定格/停止延迟），把样本转成 S16_LE 经 127.0.0.1:47130
// 送给 App；其余 alsa-lib 符号沿 DT_NEEDED 的真实库（libasound-r.so）透传。
// 同时放行 vlc / cvlc 的 root 检查。以 -nostdlib 编译，只依赖 libc 基础函数，
// 二进制嵌进 abox，启动时落到 /run/asound（tmpfs）并 bind 到系统库目录，
// 不改动用户 rootfs；App 未运行时静默降级，绝不阻断媒体程序本身。
package audio

import (
	"bytes"
	_ "embed"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

//go:embed libabox-asound-arm64.so
var wrapArm64SO []byte

//go:embed libabox-asound-amd64.so
var wrapAmd64SO []byte

//go:embed libabox-asound-arm.so
var wrapArmSO []byte

// Name 是 libasound.so.2 包装库的 soname，也是 LD_PRELOAD 用的库名。
// 用它直接预加载：既能在 VLC 的 root 检查之前生效（geteuid 放行），
// 又能以同一套实现接管所有程序的 ALSA 输出，避免 musl 下 RTLD_NEXT 的坑。
const Name = "libasound.so.2"

// WrapDir 是 libasound.so.2 包装库与真实 alsa-lib 副本的落点。
const WrapDir = "/run/asound"

// Path 是容器内包装库的固定落点（/run 是每次启动新挂的 tmpfs）。
const Path = WrapDir + "/" + Name

// DefaultAddr 是 App 音频桥在 Android 宿主上的监听地址，shim 内置同值兜底。
const DefaultAddr = "127.0.0.1:47130"

// Bytes 返回与当前 GOARCH 匹配的 libasound.so.2 包装库；不认识则返回 nil。
func Bytes() []byte {
	return WrapBytes()
}

// WrapBytes 返回与当前 GOARCH 匹配的 libasound.so.2 包装库；不认识则返回 nil。
func WrapBytes() []byte {
	switch runtime.GOARCH {
	case "arm64":
		return wrapArm64SO
	case "amd64":
		return wrapAmd64SO
	case "arm":
		return wrapArmSO
	default:
		return nil
	}
}

func findRealLibasound(rootfs string) string {
	cands := []string{
		"usr/lib/libasound.so.2", "lib/libasound.so.2",
		"usr/lib64/libasound.so.2", "lib64/libasound.so.2",
		"usr/lib/aarch64-linux-gnu/libasound.so.2", "lib/aarch64-linux-gnu/libasound.so.2",
		"usr/lib/arm-linux-gnueabihf/libasound.so.2", "lib/arm-linux-gnueabihf/libasound.so.2",
		"usr/lib/x86_64-linux-gnu/libasound.so.2", "lib/x86_64-linux-gnu/libasound.so.2",
	}
	for _, rel := range cands {
		p := filepath.Join(rootfs, rel)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

// InstallWrap 在容器 /run/asound 下布置 libasound.so.2 包装库与真实 alsa-lib 副本，
// 返回 (包装库路径, 真实库副本路径, rootfs 内真实库路径)。
// 只写 tmpfs，不改用户 rootfs；找不到真实库时静默跳过（不影响其它程序）。
func InstallWrap(rootfs string) (string, string, string, error) {
	b := WrapBytes()
	if len(b) == 0 {
		return "", "", "", nil
	}
	real := findRealLibasound(rootfs)
	if real == "" {
		return "", "", "", nil
	}
	data, err := os.ReadFile(real)
	if err != nil {
		return "", "", "", err
	}
	dir := filepath.Join(rootfs, "run", "asound")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", "", "", err
	}
	realCopy := filepath.Join(dir, "libasound-r.so")
	wrapPath := filepath.Join(dir, "libasound.so.2")
	// 真实 alsa-lib 的 DT_SONAME 仍是 libasound.so.2，与包装库同名会让 musl
	// 按 soname 去重、跳过真实库。原地改成等长的 libasound-r.so（15 字节），
	// 使包装库的 DT_NEEDED 与内部 dlopen 都能正确拿到真实符号。
	patched := bytes.Replace(data, []byte("libasound.so.2\x00"), []byte("libasound-r.so\x00"), 1)
	if err := os.WriteFile(realCopy, patched, 0o644); err != nil {
		return "", "", "", err
	}
	if err := os.WriteFile(wrapPath, b, 0o644); err != nil {
		return "", "", "", err
	}
	return wrapPath, realCopy, real, nil
}

// WrapLibraryPathEnv 把 /run/asound 前置到会话 LD_LIBRARY_PATH，供 dlopen 查找。
func WrapLibraryPathEnv(env []string) []string {
	if WrapBytes() == nil {
		return nil
	}
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "LD_LIBRARY_PATH="); ok {
			if strings.Contains(v, WrapDir) {
				return nil
			}
			return []string{"LD_LIBRARY_PATH=" + WrapDir + ":" + v}
		}
	}
	return []string{"LD_LIBRARY_PATH=" + WrapDir}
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

// SeedEnv 返回音频转发所需的基础环境：shim 预加载与桥地址。
// 两者都只是底线值，会话显式 -e 或容器 profile 可覆盖。
func SeedEnv(env []string) []string {
	var out []string
	out = append(out, "ABOX_AUDIO_ADDR="+DefaultAddr)
	out = append(out, "SDL_AUDIODRIVER=alsa")
	out = append(out, PreloadEnvFor(env)...)
	return out
}
