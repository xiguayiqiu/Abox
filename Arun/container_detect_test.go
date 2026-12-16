package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// 容器运行时检测：docker/podman 的特征要么来自环境变量（可测），
// 要么来自 /proc 与标志文件（宿主上测不到，用探测函数本身兜底验证不误报）。
func TestDetectContainerRuntimeByEnv(t *testing.T) {
	for _, c := range []struct{ env, want string }{
		{"docker", "docker"},
		{"podman", "podman"},
		{"oci", "podman"},
	} {
		t.Setenv("container", c.env)
		got, ok := detectContainerRuntime()
		if !ok || got != c.want {
			t.Errorf("container=%s 该检出 %s，实际 %v/%v", c.env, c.want, got, ok)
		}
	}
}

func TestRuntimeNameNormalizes(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"DOCKER", "docker"},
		{"docker-1", "docker"},
		{"oci", "podman"},
		{"weird", "weird"},
	} {
		if got := runtimeName(c.in); got != c.want {
			t.Errorf("runtimeName(%q) = %q，期望 %q", c.in, got, c.want)
		}
	}
}

// 宿主（/proc/1 是 systemd）上不该误报——一旦误报，所有 arun 命令都会拒绝执行。
func TestNoFalsePositiveOnHost(t *testing.T) {
	t.Setenv("container", "")
	if _, err := os.Stat("/.dockerenv"); err == nil {
		t.Skip("测试机本身在 docker 里")
	}
	if _, err := os.Stat("/run/.containerenv"); err == nil {
		t.Skip("测试机本身在 podman 里")
	}
	if got, ok := detectContainerRuntime(); ok {
		t.Errorf("宿主上不该检出容器运行时，检出 %q", got)
	}
}

// refuseContainer 的子进程分支：被本测试以 env 标志拉起来，验证输出与退出码。
func TestRefuseContainerHelper(t *testing.T) {
	if os.Getenv("ARUN_REFUSE_HELPER") != "1" {
		return
	}
	refuseContainer("docker")
}

// refuseContainer 的输出必须包含产品定死的提示语，且以非零退出终止。
func TestRefuseContainerTerminates(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=TestRefuseContainerHelper")
	cmd.Env = append(os.Environ(), "ARUN_REFUSE_HELPER=1")
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatal("refuseContainer 该非零退出")
	}
	line := string(out)
	if !strings.Contains(line, "当前Abox不支持容器化程序") {
		t.Errorf("提示语不对：%q", line)
	}
	if !strings.Contains(line, "docker") {
		t.Errorf("该说出检出的运行时：%q", line)
	}
}
