package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const repoSlug = "xiguayiqiu/Abox"
const releasesAPI = "https://api.github.com/repos/" + repoSlug + "/releases"

// appApkPrefix 是本 App 的 APK 资产名前缀：Aboxapp-<版本号>.apk。
// 同一 release 里还有别的产物（含已废弃方案留下的模块 zip），更新流程只认这个前缀的 .apk，
// 找不到就报错，绝不退而去下 zip——那装不上，用户只会看到「下载成功但版本没变」。
const appApkPrefix = "aboxapp"

func isAppApk(name string) bool {
	n := strings.ToLower(name)
	return strings.HasPrefix(n, appApkPrefix) && strings.HasSuffix(n, ".apk")
}

// ghProxies：GitHub 直连不稳时走加速站；对 api 与下载 URL 均加前缀尝试。
var ghProxies = []string{
	"https://gh-proxy.com/",
	"https://ghproxy.net/",
	"https://mirror.ghproxy.com/",
	"", // 最后直连
}

// UpdateService 基于 GitHub Releases 检查更新、读发布说明、下载 APK 资产。
type UpdateService struct {
	r      *runner
	app    *application.App
	client *http.Client
}

func (u *UpdateService) httpClient() *http.Client {
	if u.client == nil {
		u.client = &http.Client{Timeout: 30 * time.Second}
	}
	return u.client
}

// UpdateLog 下载进度事件。
type UpdateLog struct {
	Kind  string `json:"kind"` // info/cmd/fetching/progress/ok/fail
	Line  string `json:"line"`
	TS    string `json:"ts"`
	Name  string `json:"name,omitempty"`
	Done  int64  `json:"done"`
	Total int64  `json:"total"`
	Path  string `json:"path,omitempty"`
}

func (u *UpdateService) logf(kind, line string) {
	if u.app != nil {
		u.app.Event.Emit("update:log", UpdateLog{Kind: kind, Line: line, TS: time.Now().Format("15:04:05")})
	}
}

type Asset struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	URL  string `json:"url"`
}

type Release struct {
	Tag    string  `json:"tag"`
	Name   string  `json:"name"`
	Date   string  `json:"date"`
	Body   string  `json:"body"`
	Assets []Asset `json:"assets"`
}

func firstN(s string, n int) string {
	if len(s) < n {
		return s
	}
	return s[:n]
}

// fetchReleases 依次用代理拉 releases API 并解析。
func (u *UpdateService) fetchReleases() ([]Release, string, error) {
	var lastErr string
	for _, p := range ghProxies {
		url := p + releasesAPI
		req, _ := http.NewRequest(http.MethodGet, url, nil)
		req.Header.Set("User-Agent", "aboxapp/1.0")
		req.Header.Set("Accept", "application/vnd.github+json")
		resp, err := u.httpClient().Do(req)
		if err != nil {
			lastErr = err.Error()
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if resp.StatusCode != 200 {
			proxyLabel := p
			if proxyLabel == "" {
				proxyLabel = u.r.T("update.proxy_direct")
			}
			lastErr = fmt.Sprintf("HTTP %d (%s)", resp.StatusCode, proxyLabel)
			continue
		}
		var raw []struct {
			TagName     string `json:"tag_name"`
			Name        string `json:"name"`
			PublishedAt string `json:"published_at"`
			Body        string `json:"body"`
			Assets      []struct {
				Name               string `json:"name"`
				Size               int64  `json:"size"`
				BrowserDownloadURL string `json:"browser_download_url"`
			} `json:"assets"`
		}
		if err := json.Unmarshal(body, &raw); err != nil {
			lastErr = u.r.T("update.parse_failed", err)
			continue
		}
		var out []Release
		for _, r := range raw {
			rel := Release{Tag: r.TagName, Name: r.Name, Body: r.Body, Date: firstN(strings.TrimSpace(r.PublishedAt), 10)}
			for _, a := range r.Assets {
				rel.Assets = append(rel.Assets, Asset{Name: a.Name, Size: a.Size, URL: a.BrowserDownloadURL})
			}
			out = append(out, rel)
		}
		return out, url, nil
	}
	return nil, "", errors.New(u.r.T("update.all_sources_failed", lastErr))
}

// versionRe 从 `abox version v0.2-beta (2026-12-07T08:42:54Z)` 这类输出里取出版本号。
// 不这么做的话，时间戳里的 2026 会被当成补丁号，比较结果直接失真（界面上永远「已最新」）。
var versionRe = regexp.MustCompile(`v?\d+(?:\.\d+)*(?:-[0-9A-Za-z.\-]+)?`)

// parseVersion 取出版本号；识别不了就原样返回，界面至少还有内容可显示。
func parseVersion(line string) string {
	if m := versionRe.FindString(line); m != "" {
		return m
	}
	return strings.TrimSpace(line)
}

func verParts(v string) []int {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	nums := regexp.MustCompile(`\d+`).FindAllString(v, -1)
	out := []int{0, 0, 0}
	for i := 0; i < len(nums) && i < 3; i++ {
		n, _ := strconv.Atoi(nums[i])
		out[i] = n
	}
	return out
}

func cmpVersion(a, b string) int {
	pa, pb := verParts(a), verParts(b)
	for i := 0; i < 3; i++ {
		if pa[i] != pb[i] {
			return pa[i] - pb[i]
		}
	}
	pre := func(s string) bool { return strings.Contains(s, "-") }
	if pre(a) && !pre(b) {
		return -1
	}
	if !pre(a) && pre(b) {
		return 1
	}
	return 0
}

// Check 返回当前/最新版本、是否有更新、发布列表（含资产）。
func (u *UpdateService) Check() Result {
	bin := u.r.detect()
	if bin == "" {
		bin = "abox"
	}
	current := ""
	if out, _, _, err := u.r.runShell(aboxLine(bin, []string{"version"}), 15*time.Second); err == nil {
		current = parseVersion(firstLine(out))
	}
	releases, src, err := u.fetchReleases()
	if err != nil {
		return errResult(u.r.T("update.check_failed", err))
	}
	latest := ""
	if len(releases) > 0 {
		latest = releases[0].Tag
	}
	hasUpdate := latest != "" && cmpVersion(latest, current) > 0
	type brief struct {
		Tag        string  `json:"tag"`
		Name       string  `json:"name"`
		Date       string  `json:"date"`
		HasApk     bool    `json:"hasApk"`
		AssetCount int     `json:"assetCount"`
		Assets     []Asset `json:"assets"`
	}
	var list []brief
	for _, r := range releases {
		hasApk := false
		for _, a := range r.Assets {
			if isAppApk(a.Name) {
				hasApk = true
			}
		}
		list = append(list, brief{r.Tag, r.Name, r.Date, hasApk, len(r.Assets), r.Assets})
	}
	return okResult(map[string]any{
		"current": current, "latest": latest, "hasUpdate": hasUpdate,
		"releases": list, "source": src,
	})
}

// Changelog 返回指定 tag 的发布说明（release body）。
func (u *UpdateService) Changelog(tag string) Result {
	releases, _, err := u.fetchReleases()
	if err != nil {
		return errResult(u.r.T("update.changelog_failed", err))
	}
	for _, r := range releases {
		if r.Tag == tag {
			body := strings.TrimSpace(r.Body)
			if body == "" {
				body = u.r.T("update.empty_changelog")
			}
			return okResult(map[string]any{"version": r.Tag, "date": r.Date, "content": body})
		}
	}
	return errResult(u.r.T("update.changelog_not_found", tag))
}

// pickAsset 选资产：显式名优先，否则只取 Aboxapp-<版本号>.apk。
// 没有匹配的 APK 就返回 nil，由调用方给出「该版本没有本应用 APK」的提示。
func pickAsset(rel *Release, assetName string) *Asset {
	if assetName != "" {
		for i := range rel.Assets {
			if rel.Assets[i].Name == assetName {
				return &rel.Assets[i]
			}
		}
		return nil
	}
	for i := range rel.Assets {
		if isAppApk(rel.Assets[i].Name) {
			return &rel.Assets[i]
		}
	}
	return nil
}

// Download 下载指定 tag 的资产到 /storage/emulated/0/Download/Abox/，发 update:log 事件。
func (u *UpdateService) Download(tag string, assetName string) Result {
	releases, _, err := u.fetchReleases()
	if err != nil {
		return errResult(u.r.T("update.release_fetch_failed", err))
	}
	var rel *Release
	for i := range releases {
		if releases[i].Tag == tag {
			rel = &releases[i]
			break
		}
	}
	if rel == nil {
		return errResult(u.r.T("update.tag_not_found", tag))
	}
	asset := pickAsset(rel, assetName)
	if asset == nil {
		if len(rel.Assets) == 0 {
			return errResult(u.r.T("update.no_assets"))
		}
		return errResult(u.r.T("update.no_app_apk"))
	}

	const dlDir = "/storage/emulated/0/Download/Abox"
	dest := dlDir + "/" + asset.Name
	u.logf("info", u.r.T("update.download_start", tag, asset.Name, asset.Size))
	if _, _, mc, me := u.r.runShell("mkdir -p "+shellQuote(dlDir), 15*time.Second); me != nil || mc != 0 {
		u.logf("fail", u.r.T("update.mkdir_dl_failed"))
		return errResult(u.r.T("common.mkdir_failed", dlDir, u.r.suErrHint(u.r.settings.load())))
	}

	// 依次尝试代理拼下载 URL
	var resp *http.Response
	var dlURL string
	var lastErr string
	for _, p := range ghProxies {
		dlURL = p + asset.URL
		req, _ := http.NewRequest(http.MethodGet, dlURL, nil)
		req.Header.Set("User-Agent", "aboxapp/1.0")
		u.logf("fetching", dlURL)
		r2, err := u.httpClient().Do(req)
		if err != nil {
			lastErr = err.Error()
			continue
		}
		if r2.StatusCode != 200 {
			r2.Body.Close()
			lastErr = fmt.Sprintf("HTTP %d", r2.StatusCode)
			continue
		}
		resp = r2
		break
	}
	if resp == nil {
		u.logf("fail", u.r.T("update.all_sources_dl_failed", lastErr))
		return errResult(u.r.T("common.download_failed", lastErr))
	}
	defer resp.Body.Close()
	total := resp.ContentLength
	if total <= 0 {
		total = asset.Size
	}

	st := u.r.settings.load()
	name, cmdArgs := u.r.shellCommand(st, "cat > "+shellQuote(dest))
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, cmdArgs...)
	cmd.Env = u.r.env(st)
	stdin, perr := cmd.StdinPipe()
	if perr != nil {
		return errResult(u.r.T("common.stdin_failed", perr))
	}
	if err := cmd.Start(); err != nil {
		return errResult(u.r.T("common.su_start_failed", err, u.r.suErrHint(st)))
	}
	done := int64(0)
	last := time.Now()
	buf := make([]byte, 64*1024)
	emitProgress := func() {
		if u.app != nil {
			u.app.Event.Emit("update:log", UpdateLog{Kind: "progress", Name: asset.Name, Done: done, Total: total, Path: dest, TS: time.Now().Format("15:04:05")})
		}
	}
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := stdin.Write(buf[:n]); werr != nil {
				_ = cmd.Process.Kill()
				u.logf("fail", u.r.T("common.write_failed", werr))
				return errResult(u.r.T("common.write_failed", werr))
			}
			done += int64(n)
			if time.Since(last) > 300*time.Millisecond {
				emitProgress()
				last = time.Now()
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			_ = cmd.Process.Kill()
			u.logf("fail", u.r.T("update.read_failed", rerr))
			return errResult(u.r.T("update.download_interrupted", rerr))
		}
	}
	_ = stdin.Close()
	if err := cmd.Wait(); err != nil {
		u.logf("fail", u.r.T("update.write_proc_abnormal", err))
		return errResult(u.r.T("common.write_failed", err))
	}
	emitProgress()
	u.logf("ok", u.r.T("common.downloaded", dest))
	return Result{OK: true, Message: u.r.T("update.downloaded_to", dest), Data: map[string]any{"path": dest, "size": done, "name": asset.Name, "isApk": strings.HasSuffix(strings.ToLower(asset.Name), ".apk")}}
}
