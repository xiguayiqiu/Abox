package main

import (
	"os"
	"strings"
)

// container_detect.go —— 检测当前进程是不是被 docker / podman 之类装进了一个容器运行时。
//
// ABox 的「容器」是 chroot 风格：没有 PID 命名空间，/proc/1 还是 Android 的 init，
// 所以下面这些特征只有在**真被 docker/podman 跑起来**时才出现。一旦出现就拒绝继续：
// arun 的生存依赖 ABox 侧的会话回收与安装时的目录约定，在 docker 里这些都没有，
// 跑起来只会留下一堆没人收的进程，不如一上来就说清楚。

// detectContainerRuntime 返回检测到的运行时名字；没检测到返回空串与 false。
// 顺序按可靠程度：显式环境变量最准，标志文件次之，/proc 线索兜底。
func detectContainerRuntime() (string, bool) {
	// docker / podman / oci 都会在容器里设 container= 环境变量
	if v := strings.TrimSpace(os.Getenv("container")); v != "" {
		return runtimeName(v), true
	}
	// docker 的标志文件
	if _, err := os.Stat("/.dockerenv"); err == nil {
		return "docker", true
	}
	// podman 的标志文件
	if _, err := os.Stat("/run/.containerenv"); err == nil {
		return "podman", true
	}
	// /proc/1/cgroup：被 docker/podman 装进去时，第一行就带运行时名字
	if b, err := os.ReadFile("/proc/1/cgroup"); err == nil {
		s := string(b)
		for _, k := range []string{"docker", "podman", "libpod", "lxc"} {
			if strings.Contains(s, k) {
				return k, true
			}
		}
	}
	// /proc/1/comm：init 进程换成运行时自带的那个了
	if b, err := os.ReadFile("/proc/1/comm"); err == nil {
		switch c := strings.TrimSpace(string(b)); c {
		case "docker-init", "containerd", "containerd-shim", "runc", "podman", "conmon", "crun":
			return c, true
		}
	}
	return "", false
}

// runtimeName 把 container= 环境变量的值归一成给人看的名字。
func runtimeName(v string) string {
	switch strings.ToLower(v) {
	case "docker", "docker-1":
		return "docker"
	case "podman", "oci", "libpod":
		return "podman"
	}
	return v
}

// refuseContainer 输出「不支持容器化程序」的提示并终止。
// 提示语是产品侧定死的文案，不随 --lang 变，检测到哪套运行时都原样输出。
func refuseContainer(runtime string) {
	line := "当前Abox不支持容器化程序（检测到 " + runtime + " 运行时）"
	if curLang == langEn {
		line = "ABox does not support containerized runtimes (detected " + runtime + ")"
	}
	// 中文主文案必须完整出现，英文环境也不能丢：拆两行，保证两种环境都看得懂
	if curLang == langEn {
		line = "当前Abox不支持容器化程序（detected " + runtime + "）\n" + line
	}
	os.Stderr.WriteString(line + "\n")
	os.Exit(1)
}
