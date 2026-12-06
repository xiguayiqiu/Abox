package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"
)

// AboxService 容器与宿主环境管理，前端主要绑定对象。
type AboxService struct {
	r *runner
}

// EnvSummary 环境总览，供欢迎页与状态首页使用。
type EnvSummary struct {
	AboxPath   string `json:"aboxPath"`
	Found      bool   `json:"found"`
	Version    string `json:"version,omitempty"`
	Error      string `json:"error,omitempty"`
	Runnable   *bool  `json:"runnable,omitempty"`
	Suggest    string `json:"suggest,omitempty"`
	Running    int    `json:"running"`
	Total      int    `json:"total"`
	AndroidApp bool   `json:"androidApp"`
}

// StartRequest 新建容器请求。
type StartRequest struct {
	Name   string   `json:"name"`
	Source string   `json:"source"` // ext4 磁盘或 rootfs 目录
	Kind   string   `json:"kind"`   // auto / image / dir
	Net    bool     `json:"net"`
	Shares []string `json:"shares"` // 宿主路径或 宿主:容器
	DNS    string   `json:"dns"`
	Shell  string   `json:"shell"` // 容器内交互 shell，如 bash / zsh
}

func (a *AboxService) Info() Result {
	st := a.r.settings.load()
	sum := EnvSummary{AboxPath: st.AboxPath, AndroidApp: isAndroid()}
	bin := a.r.detect()
	if bin == "" {
		sum.Error = "未找到 abox 二进制"
		return okResult(sum)
	}
	sum.Found = true
	sum.AboxPath = bin

	// 单次 su 调用取 version + check + ps，减少 Root 管理器的系统授权弹窗
	line := a.r.shellLine(bin)
	script := "echo @@VER@@; " + line + " version 2>/dev/null; " +
		"echo @@CHK@@; " + line + " check -j 2>/dev/null; " +
		"echo @@PS@@; " + line + " ps -j 2>/dev/null"
	stdout, _, _, err := a.r.runShell(script, 90*time.Second)
	if err != nil {
		return errResult("获取信息失败：" + err.Error())
	}
	ver, chk, ps := splitMarks(stdout)
	sum.Version = firstLine(ver)
	var checkMap map[string]any
	if json.Unmarshal([]byte(strings.TrimSpace(chk)), &checkMap) == nil {
		if v, ok := checkMap["runnable"].(bool); ok {
			sum.Runnable = &v
		}
		if v, ok := checkMap["suggest"].(string); ok {
			sum.Suggest = v
		}
	}
	var list []any
	if json.Unmarshal([]byte(strings.TrimSpace(ps)), &list) == nil {
		sum.Total = len(list)
		for _, it := range list {
			if m, ok := it.(map[string]any); ok {
				if s, _ := m["state"].(string); s == "running" {
					sum.Running++
				}
			}
		}
	}
	return okResult(sum)
}

// splitMarks 按 @@VER@@/@@CHK@@/@@PS@@ 切分批量输出。
func splitMarks(out string) (string, string, string) {
	i1 := strings.Index(out, "@@CHK@@")
	i2 := strings.Index(out, "@@PS@@")
	if i1 < 0 || i2 < 0 {
		return out, "", ""
	}
	ver := strings.TrimSpace(out[:i1])
	ver = strings.TrimSpace(strings.TrimPrefix(ver, "@@VER@@"))
	return ver,
		strings.TrimSpace(out[i1+len("@@CHK@@") : i2]),
		strings.TrimSpace(out[i2+len("@@PS@@"):])
}

func isAndroid() bool {
	_, err := os.Stat("/system/bin/getprop")
	return err == nil
}

// Check abox check -j：能不能跑、以什么方式跑。
func (a *AboxService) Check() Result {
	return a.r.runJSON(60*time.Second, "check", "-j")
}

// Doctor abox doctor -j：逐项自检。
func (a *AboxService) Doctor() Result {
	return a.r.runJSON(60*time.Second, "doctor", "-j")
}

// Instances abox ps -j（all=true 时含保留条目）。
func (a *AboxService) Instances(all bool) Result {
	args := []string{"ps", "-j"}
	if all {
		args = append(args, "-a")
	}
	return a.r.runJSON(30*time.Second, args...)
}

// InstanceDetail abox status -n <name> -j。
func (a *AboxService) InstanceDetail(name string) Result {
	if name == "" {
		return errResult("缺少别名")
	}
	return a.r.runJSON(30*time.Second, "status", "-n", name, "-j")
}

// Start 启动容器。
func (a *AboxService) Start(req StartRequest) Result {
	if req.Name == "" || req.Source == "" {
		return errResult("别名与来源路径不能为空")
	}
	if strings.ContainsAny(req.Name, " \t/\"'") {
		return errResult("别名不能包含空格、斜杠或引号")
	}
	args := []string{"start"}
	switch req.Kind {
	case "dir":
		args = append(args, "-r", req.Source)
	case "image":
		args = append(args, "-i", req.Source)
	default:
		args = append(args, req.Source)
	}
	args = append(args, "-n", req.Name)
	if req.Net {
		args = append(args, "--net")
	}
	for _, s := range req.Shares {
		if s != "" {
			args = append(args, "-s", s)
		}
	}
	if req.DNS != "" {
		args = append(args, "--dns", req.DNS)
	}
	if req.Shell != "" {
		args = append(args, "--shell", req.Shell)
	}
	stdout, stderr, code, err := a.r.run(120*time.Second, args...)
	if err != nil {
		return errResult(fmt.Sprintf("执行失败：%v", err))
	}
	msg := strings.TrimSpace(stdout)
	if msg == "" {
		msg = strings.TrimSpace(stderr)
	}
	if code != 0 {
		return failResult(msg, code)
	}
	return Result{OK: true, Message: msg}
}

// Stop 停止容器。
func (a *AboxService) Stop(name string, force bool, keep bool) Result {
	if name == "" {
		return errResult("缺少别名")
	}
	args := []string{"stop", "-n", name}
	if force {
		args = append(args, "--force")
	}
	if keep {
		args = append(args, "--keep")
	}
	return a.runText(args...)
}

// StopAll abox stop all。
func (a *AboxService) StopAll() Result {
	return a.runText("stop", "all")
}

// Umount 卸载挂载并释放 loop。
func (a *AboxService) Umount(name string) Result {
	args := []string{"umount"}
	if name != "" {
		args = append(args, "-n", name)
	}
	return a.runText(args...)
}

// Exec 在容器里执行一条命令（exec=... -j）。
func (a *AboxService) Exec(name string, command string) Result {
	if name == "" || command == "" {
		return errResult("别名与命令不能为空")
	}
	return a.r.runJSON(120*time.Second, "-n", name, "exec="+command, "-j")
}

// ListDir 浏览设备目录，用于容器来源选择。
func (a *AboxService) ListDir(path string) Result {
	if path == "" {
		path = "/data/local/tmp"
	}
	stdout, _, code, err := a.r.runShell("ls -p "+shellQuote(path), 15*time.Second)
	if err != nil {
		return Result{OK: false, Error: "列目录失败: " + err.Error()}
	}
	if code != 0 {
		return Result{OK: false, Error: "列目录失败: " + strings.TrimSpace(stdout)}
	}
	type Entry struct {
		Name  string `json:"name"`
		IsDir bool   `json:"isDir"`
	}
	entries := []Entry{}
	for _, line := range strings.Split(stdout, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "total") {
			continue
		}
		isDir := strings.HasSuffix(line, "/")
		name := strings.TrimSuffix(line, "/")
		if name == "" || name == "." || name == ".." {
			continue
		}
		entries = append(entries, Entry{Name: name, IsDir: isDir})
	}
	base := strings.TrimSuffix(path, "/")
	if base == "" {
		base = "/"
	}
	return Result{OK: true, Data: map[string]any{"path": base, "entries": entries}}
}

// ImgCreate 创建 ext4 磁盘文件（稀疏）。name 不带后缀自动补 .ext4，size 如 800M。
// mkfs=true 时顺手格式化为 ext4。
func (a *AboxService) ImgCreate(name string, size string, out string, mkfs bool, force bool) Result {
	if name == "" || size == "" {
		return errResult("名称与大小不能为空")
	}
	args := []string{"img", "create", name, size}
	if out != "" {
		args = append(args, "-o", out)
	}
	if mkfs {
		args = append(args, "--mkfs")
	}
	if force {
		args = append(args, "--force")
	}
	return a.runText(args...)
}

// ImgMkfs 在磁盘文件上建立 ext4 文件系统。
func (a *AboxService) ImgMkfs(disk string, label string) Result {
	if disk == "" {
		return errResult("磁盘路径不能为空")
	}
	args := []string{"img", "mkfs", disk}
	if label != "" {
		args = append(args, "--label", label)
	}
	return a.runText(args...)
}

// ImgRootfs 把 rootfs（目录或压缩包）注入磁盘。out 为空则原地写。
func (a *AboxService) ImgRootfs(source string, disk string, out string, reformat bool) Result {
	if source == "" || disk == "" {
		return errResult("rootfs 源与目标磁盘不能为空")
	}
	args := []string{"img", "rootfs", source, disk}
	if out != "" {
		args = append(args, "-o", out)
	}
	if reformat {
		args = append(args, "--reformat")
	}
	// 注入可能较久（解包 + mke2fs -d）
	stdout, stderr, code, err := a.r.run(300*time.Second, args...)
	if err != nil {
		return errResult(fmt.Sprintf("执行失败：%v", err))
	}
	msg := strings.TrimSpace(stdout)
	if msg == "" {
		msg = strings.TrimSpace(stderr)
	}
	if code != 0 {
		return failResult(msg, code)
	}
	return Result{OK: true, Message: msg}
}

// ImgResize 扩容磁盘（只增不减）。
func (a *AboxService) ImgResize(disk string, newSize string) Result {
	if disk == "" || newSize == "" {
		return errResult("磁盘与新大小不能为空")
	}
	return a.runText("img", "resize", disk, newSize)
}

// ImgInfo 查看磁盘信息。
func (a *AboxService) ImgInfo(disk string) Result {
	if disk == "" {
		return errResult("磁盘路径不能为空")
	}
	return a.runText("img", "info", disk)
}

// runText 执行并返回纯文本输出。
func (a *AboxService) runText(args ...string) Result {
	stdout, stderr, code, err := a.r.run(120*time.Second, args...)
	if err != nil {
		return errResult(fmt.Sprintf("执行失败：%v", err))
	}
	msg := strings.TrimSpace(stdout)
	if msg == "" {
		msg = strings.TrimSpace(stderr)
	}
	if code != 0 {
		return failResult(msg, code)
	}
	return Result{OK: true, Message: msg}
}

