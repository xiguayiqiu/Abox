package main

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const cloudBase = "https://images.linuxcontainers.org/images/"

// CloudProgress 云仓库下载进度事件。
type CloudProgress struct {
	Name  string `json:"name"`
	Phase string `json:"phase"` // fetching / downloading / done / error
	Done  int64  `json:"done"`
	Total int64  `json:"total"`
	URL   string `json:"url,omitempty"`
	Path  string `json:"path,omitempty"`
	Error string `json:"error,omitempty"`
}

// CloudService 浏览 images.linuxcontainers.org 并下载 arm64 rootfs 到设备。
type CloudService struct {
	r    *runner
	app  *application.App
	http *http.Client
}

func (c *CloudService) client() *http.Client {
	if c.http == nil {
		c.http = &http.Client{Timeout: 60 * time.Second}
	}
	return c.http
}

var hrefDir = regexp.MustCompile(`href="([^"/][^"]*?)/"`)

// listDirs 抓取一个 Apache 目录页，返回子目录名（去掉 ../ 与查询串）。
func (c *CloudService) listDirs(url string) ([]string, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "aboxapp/1.0")
	resp, err := c.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []string
	for _, m := range hrefDir.FindAllStringSubmatch(string(body), -1) {
		name := strings.TrimSuffix(m[1], "/")
		if name == "" || name == ".." || strings.Contains(name, "?") {
			continue
		}
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out, nil
}

// Distros 顶层发行版列表。
func (c *CloudService) Distros() Result {
	dirs, err := c.listDirs(cloudBase)
	if err != nil {
		return errResult(c.r.T("cloud.distro_list_failed", err))
	}
	sort.Strings(dirs)
	return okResult(dirs)
}

// Series 某发行版的版本列表。
func (c *CloudService) Series(distro string) Result {
	if distro == "" {
		return errResult(c.r.T("cloud.missing_distro"))
	}
	dirs, err := c.listDirs(cloudBase + distro + "/")
	if err != nil {
		return errResult(c.r.T("cloud.series_list_failed", distro, err))
	}
	sort.Strings(dirs)
	return okResult(dirs)
}

// CloudImage 解析出的可下载镜像。
type CloudImage struct {
	URL     string `json:"url"`
	Build   string `json:"build"`
	Arch    string `json:"arch"`
	Variant string `json:"variant"`
	Size    int64  `json:"size"`
}

// Latest 解析某发行版/版本的最新 arm64 rootfs.tar.xz（先 arm64，退回 armhf）。
func (c *CloudService) Latest(distro, series string) Result {
	if distro == "" || series == "" {
		return errResult(c.r.T("cloud.missing_distro_series"))
	}
	var arch string
	var variants []string
	for _, a := range []string{"arm64", "aarch64", "armhf", "armv7", "arm"} {
		v, err := c.listDirs(fmt.Sprintf("%s%s/%s/%s/", cloudBase, distro, series, a))
		if err == nil && len(v) > 0 {
			arch = a
			variants = v
			break
		}
	}
	if arch == "" {
		return errResult(c.r.T("cloud.no_arm_image"))
	}
	// 优先 default 变体
	variant := "default"
	if !containsStr(variants, "default") {
		sort.Strings(variants)
		variant = variants[0]
	}
	builds, err := c.listDirs(fmt.Sprintf("%s%s/%s/%s/%s/", cloudBase, distro, series, arch, variant))
	if err != nil || len(builds) == 0 {
		return errResult(c.r.T("cloud.no_builds"))
	}
	sort.Strings(builds)
	build := builds[len(builds)-1]
	dlURL := fmt.Sprintf("%s%s/%s/%s/%s/%s/rootfs.tar.xz", cloudBase, distro, series, arch, variant, build)
	displayBuild := build
	if dec, e := url.PathUnescape(build); e == nil {
		displayBuild = dec
	}
	// HEAD 取大小
	var size int64
	if hreq, e := http.NewRequest(http.MethodHead, dlURL, nil); e == nil {
		hreq.Header.Set("User-Agent", "aboxapp/1.0")
		if hr, e2 := c.client().Do(hreq); e2 == nil {
			size = hr.ContentLength
			hr.Body.Close()
		}
	}
	img := CloudImage{URL: dlURL, Build: displayBuild, Arch: arch, Variant: variant, Size: size}
	return okResult(img)
}

// Download 把 rootfs.tar.xz 下载到 /sdcard/Download/Abox/rootfs/（root 视角
// /data/media/0/Download/Abox/rootfs/）。Go 侧 HTTP 拉流，经 su stdin 写入，
// 全程发 cloud:progress 事件。
func (c *CloudService) Download(distro, series, name string) Result {
	if name == "" {
		name = distro + "-" + series
	}
	name = sanitizeName(name)
	const dlDir = "/storage/emulated/0/Download/Abox/rootfs"
	dest := dlDir + "/" + name + ".rootfs.tar.xz"

	res := c.Latest(distro, series)
	if !res.OK {
		c.emitProgress(name, "error", 0, 0, "", dest, res.Error)
		return res
	}
	// Latest 进程内返回的是 CloudImage 结构体（非 JSON map）；兼容两种形态取字段。
	var dlURL string
	var totalBytes int64
	switch v := res.Data.(type) {
	case CloudImage:
		dlURL = v.URL
		totalBytes = v.Size
	case *CloudImage:
		dlURL = v.URL
		totalBytes = v.Size
	case map[string]any:
		dlURL, _ = v["url"].(string)
		if sz, ok := v["size"].(float64); ok {
			totalBytes = int64(sz)
		}
	}
	if dlURL == "" {
		c.emitProgress(name, "error", 0, 0, "", dest, c.r.T("cloud.parse_dl_url_failed"))
		return errResult(c.r.T("cloud.parse_dl_url_failed"))
	}

	req, err := http.NewRequest(http.MethodGet, dlURL, nil)
	if err != nil {
		c.emitProgress(name, "error", 0, 0, dlURL, dest, err.Error())
		return errResult(err.Error())
	}
	req.Header.Set("User-Agent", "aboxapp/1.0")
	c.emitProgress(name, "fetching", 0, totalBytes, dlURL, dest, "")
	resp, err := c.client().Do(req)
	if err != nil {
		c.emitProgress(name, "error", 0, totalBytes, dlURL, dest, err.Error())
		return errResult(c.r.T("common.download_failed", err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		msg := fmt.Sprintf("HTTP %d", resp.StatusCode)
		c.emitProgress(name, "error", 0, totalBytes, dlURL, dest, msg)
		return errResult(msg)
	}
	if resp.ContentLength > 0 {
		totalBytes = resp.ContentLength
	}

	st := c.r.settings.load()
	// 先建目录（root 写 /data/media/0/Download/Abox/rootfs）
	if _, _, mcode, merr := c.r.runShell("mkdir -p "+shellQuote(dlDir), 15*time.Second); merr != nil || mcode != 0 {
		c.emitProgress(name, "error", 0, totalBytes, dlURL, dest, c.r.T("cloud.mkdir_failed"))
		return errResult(c.r.T("common.mkdir_failed", dlDir, c.r.suErrHint(st)))
	}
	cmdName, cmdArgs := c.r.shellCommand(st, "cat > "+shellQuote(dest))
	cmd := exec.Command(cmdName, cmdArgs...)
	cmd.Env = c.r.env(st)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return errResult(c.r.T("common.stdin_failed", err))
	}
	if err := cmd.Start(); err != nil {
		return errResult(c.r.T("common.su_start_failed", err, c.r.suErrHint(st)))
	}

	go func() {
		defer stdin.Close()
		buf := make([]byte, 64*1024)
		var done int64
		last := time.Now()
		for {
			n, rerr := resp.Body.Read(buf)
			if n > 0 {
				if _, werr := stdin.Write(buf[:n]); werr != nil {
					c.emitProgress(name, "error", done, totalBytes, dlURL, dest, c.r.T("common.write_failed", werr))
					return
				}
				done += int64(n)
				if time.Since(last) > 300*time.Millisecond {
					c.emitProgress(name, "downloading", done, totalBytes, dlURL, dest, "")
					last = time.Now()
				}
			}
			if rerr == io.EOF {
				break
			}
			if rerr != nil {
				c.emitProgress(name, "error", done, totalBytes, dlURL, dest, rerr.Error())
				return
			}
		}
		c.emitProgress(name, "downloading", done, totalBytes, dlURL, dest, "")
	}()

	if err := cmd.Wait(); err != nil {
		c.emitProgress(name, "error", 0, totalBytes, dlURL, dest, c.r.T("cloud.su_write_abnormal", err))
		return errResult(c.r.T("common.write_failed", err))
	}
	c.emitProgress(name, "done", totalBytes, totalBytes, dlURL, dest, "")
	return Result{OK: true, Message: c.r.T("common.downloaded", dest), Data: map[string]any{"path": dest, "size": totalBytes}}
}

func (c *CloudService) emitProgress(name, phase string, done, total int64, url, path, errStr string) {
	if c.app != nil {
		c.app.Event.Emit("cloud:progress", CloudProgress{
			Name: name, Phase: phase, Done: done, Total: total, URL: url, Path: path, Error: errStr,
		})
	}
}

func containsStr(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func sanitizeName(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		} else if r == ' ' || r == '/' {
			b.WriteRune('-')
		}
	}
	out := b.String()
	if out == "" {
		out = "rootfs"
	}
	return out
}
