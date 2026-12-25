// Package backup 实现容器的整机备份与导入校验。
//
// 备份产物是一个标准 tar（可选 gzip / xz 压缩），rootfs 目录树直接放在归档根，
// 另外带一个 backup.txt：
//
//	format=abox-backup
//	version=1
//	alias=ubuntu
//	image=/data/local/Abox/Rootfs/ubuntu
//	created=2026-12-24T19:00:00+08:00
//	fingerprint=<sha256(格式 + 版本 + 别名 + 来源 + 创建时间)>
//	sha256=<rootfs 目录树的内容哈希>
//	entries=<条目数>
//	bytes=<常规文件总字节数>
//
// 导入先扫描 backup.txt 并校验指纹（拒绝普通 rootfs 压缩包），再解包并重算
// 目录树哈希比对 sha256，确保归档没有损坏或被改动。
package backup

import (
	"abox/internal/i18n"
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"abox/internal/img"

	"github.com/ulikunitz/xz"
)

const (
	// ManifestName 是备份归档根部的说明文件，也是「这是 Abox 备份」的唯一凭据。
	ManifestName = "backup.txt"
	// FormatName / FormatVersion 固定写入 backup.txt 并与这里比对。
	FormatName    = "abox-backup"
	FormatVersion = "1"
)

// Manifest 是 backup.txt 的结构化表示。
type Manifest struct {
	Format      string
	Version     string
	Alias       string
	Image       string
	Created     string
	Fingerprint string
	SHA256      string
	Entries     int64
	Bytes       int64
}

// FingerprintOf 计算容器指纹：绑定别名、来源路径与创建时间，任何一个字段对不上都算不同容器。
func FingerprintOf(alias, image, created string) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{
		FormatName, FormatVersion, alias, image, created,
	}, "\n")))
	return hex.EncodeToString(sum[:])
}

// NewManifest 组装一份带指纹的 manifest（SHA256 由调用方在算出目录树哈希后填入）。
func NewManifest(alias, image, created string) Manifest {
	return Manifest{
		Format:      FormatName,
		Version:     FormatVersion,
		Alias:       alias,
		Image:       image,
		Created:     created,
		Fingerprint: FingerprintOf(alias, image, created),
	}
}

// Encode 输出 backup.txt 的文本内容（固定键顺序，便于人读与 diff）。
func (m Manifest) Encode() []byte {
	lines := []string{
		"format=" + m.Format,
		"version=" + m.Version,
		"alias=" + m.Alias,
		"image=" + m.Image,
		"created=" + m.Created,
		"fingerprint=" + m.Fingerprint,
		"sha256=" + m.SHA256,
		"entries=" + strconv.FormatInt(m.Entries, 10),
		"bytes=" + strconv.FormatInt(m.Bytes, 10),
	}
	return []byte(strings.Join(lines, "\n") + "\n")
}

// ParseManifest 解析 backup.txt；缺少必需字段或格式不符都返回错误。
func ParseManifest(data []byte) (Manifest, error) {
	m := Manifest{}
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch k {
		case "format":
			m.Format = v
		case "version":
			m.Version = v
		case "alias":
			m.Alias = v
		case "image":
			m.Image = v
		case "created":
			m.Created = v
		case "fingerprint":
			m.Fingerprint = v
		case "sha256":
			m.SHA256 = v
		case "entries":
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil || n < 0 {
				return m, errors.New(i18n.T("备份校验信息已损坏，无法导入", "Backup manifest is corrupt and cannot be imported"))
			}
			m.Entries = n
		case "bytes":
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil || n < 0 {
				return m, errors.New(i18n.T("备份校验信息已损坏，无法导入", "Backup manifest is corrupt and cannot be imported"))
			}
			m.Bytes = n
		}
	}
	if err := m.Validate(); err != nil {
		return m, err
	}
	return m, nil
}

// Validate 校验格式签名、必填字段与指纹自洽。
func (m Manifest) Validate() error {
	if m.Format != FormatName {
		return errors.New(i18n.T("没有校验文件，无法导入", "No manifest file, cannot import"))
	}
	if m.Version != FormatVersion {
		return errors.New(i18n.T("不支持的备份包版本，无法导入", "Unsupported backup format version, cannot import"))
	}
	if m.Alias == "" {
		return errors.New(i18n.T("备份校验信息不完整，无法导入", "Backup manifest is incomplete, cannot import"))
	}
	if m.Image == "" {
		return errors.New(i18n.T("备份校验信息不完整，无法导入", "Backup manifest is incomplete, cannot import"))
	}
	if m.Created == "" {
		return errors.New(i18n.T("备份校验信息不完整，无法导入", "Backup manifest is incomplete, cannot import"))
	}
	if !isHex64(m.SHA256) {
		return errors.New(i18n.T("备份校验信息已损坏，无法导入", "Backup manifest is corrupt and cannot be imported"))
	}
	if !isHex64(m.Fingerprint) {
		return errors.New(i18n.T("备份校验信息已损坏，无法导入", "Backup manifest is corrupt and cannot be imported"))
	}
	want := FingerprintOf(m.Alias, m.Image, m.Created)
	if subtle.ConstantTimeCompare([]byte(strings.ToLower(m.Fingerprint)), []byte(want)) != 1 {
		return errors.New(i18n.T("备份校验失败：备份包已损坏或被修改，无法导入", "Backup verification failed: the archive is corrupt or has been modified, cannot import"))
	}
	return nil
}

func isHex64(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

// treeEntry 是备份/导入统一的条目视图。哈希只依赖类型、相对路径、大小、内容（或链接目标）。
type treeEntry struct {
	rel  string
	abs  string
	kind byte // 'd' 目录 / 'f' 常规文件 / 'l' 符号链接
	info os.FileInfo
	link string
}

// collectTree 按相对路径字典序收集 rootfs 里的可备份条目；特殊文件（设备、FIFO、socket）跳过。
func collectTree(root string) ([]treeEntry, int64, error) {
	var out []treeEntry
	var total int64
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == root {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		typ := info.Mode().Type()
		switch {
		case typ.IsRegular():
			out = append(out, treeEntry{rel: rel, abs: p, kind: 'f', info: info})
			total += info.Size()
		case typ.IsDir():
			out = append(out, treeEntry{rel: rel, abs: p, kind: 'd', info: info})
		case typ&os.ModeSymlink != 0:
			link, err := os.Readlink(p)
			if err != nil {
				return err
			}
			out = append(out, treeEntry{rel: rel, abs: p, kind: 'l', info: info, link: link})
		default:
			// 设备节点 / FIFO / socket：跳过（与 img.Extract 的统计口径一致）
		}
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].rel < out[j].rel })
	return out, total, nil
}

// writeHashHeader 把条目的元信息写进哈希流。导入侧用同样的顺序与格式重放。
func writeHashHeader(h hash.Hash, kind byte, rel string, size int64, extra string) {
	fmt.Fprintf(h, "%c\n%s\n%d\n", kind, rel, size)
	if extra != "" {
		io.WriteString(h, extra)
		io.WriteString(h, "\n")
	}
}

// hashEntries 计算目录树的内容哈希，同时返回条目数与常规文件字节数。
func hashEntries(entries []treeEntry) (string, int64, error) {
	h := sha256.New()
	var totalBytes int64
	for _, e := range entries {
		switch e.kind {
		case 'd':
			writeHashHeader(h, 'd', e.rel, 0, "")
		case 'l':
			writeHashHeader(h, 'l', e.rel, 0, e.link)
		case 'f':
			writeHashHeader(h, 'f', e.rel, e.info.Size(), "")
			f, err := os.Open(e.abs)
			if err != nil {
				return "", 0, i18n.Errorf("读取 %s 失败: %w", "Failed to read %s: %w", e.abs, err)
			}
			n, err := io.Copy(h, f)
			_ = f.Close()
			if err != nil {
				return "", 0, i18n.Errorf("读取 %s 失败: %w", "Failed to read %s: %w", e.abs, err)
			}
			if n != e.info.Size() {
				return "", 0, i18n.Errorf("%s 在备份过程中被改动（大小 %d → %d），请停止容器内写入后重试", "%s changed during backup (size %d → %d); stop writes inside the container and retry", e.rel, e.info.Size(), n)
			}
			totalBytes += n
		}
	}
	return hex.EncodeToString(h.Sum(nil)), totalBytes, nil
}

// CreateOptions 控制备份过程。
type CreateOptions struct {
	Alias    string
	Image    string
	Source   string
	Out      string
	Created  string
	Gzip     bool
	Progress func(done, total int64)
}

// Create 把 Source 整个目录树打包成 Out（.tar.gz 或 .tar.xz），并在归档里写入 backup.txt。
// 返回写入的 manifest（含 sha256）。
func Create(opt CreateOptions) (*Manifest, error) {
	if opt.Alias == "" || opt.Source == "" || opt.Out == "" {
		return nil, errors.New(i18n.T("备份缺少别名、来源目录或输出路径", "Backup requires an alias, source directory and output path"))
	}
	st, err := os.Stat(opt.Source)
	if err != nil {
		return nil, i18n.Errorf("rootfs 目录不可用：%w", "rootfs directory unavailable: %w", err)
	}
	if !st.IsDir() {
		return nil, i18n.Errorf("%s 不是目录，无法备份", "%s is not a directory, cannot back up", opt.Source)
	}
	created := opt.Created
	if created == "" {
		created = time.Now().Format(time.RFC3339)
	}
	entries, total, err := collectTree(opt.Source)
	if err != nil {
		return nil, err
	}
	// 先算完目录树哈希，backup.txt 才能作为归档第一个条目写进去：
	// 导入时读到第一个条目就能判定是不是 Abox 备份，不需要先把普通 rootfs 整包解出来。
	digest, nbytes, err := hashEntries(entries)
	if err != nil {
		return nil, err
	}
	m := NewManifest(opt.Alias, opt.Image, created)
	m.SHA256 = digest
	m.Entries = int64(len(entries))
	m.Bytes = nbytes

	if err := os.MkdirAll(filepath.Dir(opt.Out), 0o755); err != nil {
		return nil, err
	}
	tmp := opt.Out + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return nil, err
	}
	cleanup := func() {
		_ = f.Close()
		_ = os.Remove(tmp)
	}

	var compressor io.WriteCloser
	if opt.Gzip {
		compressor = gzip.NewWriter(f)
	} else {
		xw, xerr := xz.NewWriter(f)
		if xerr != nil {
			cleanup()
			return nil, xerr
		}
		compressor = xw
	}
	tw := tar.NewWriter(compressor)

	// backup.txt 放第一个条目
	manifestBytes := m.Encode()
	if err := tw.WriteHeader(&tar.Header{
		Name:     ManifestName,
		Mode:     0o644,
		Size:     int64(len(manifestBytes)),
		Typeflag: tar.TypeReg,
		ModTime:  time.Now(),
	}); err != nil {
		cleanup()
		return nil, err
	}
	if _, err := tw.Write(manifestBytes); err != nil {
		cleanup()
		return nil, err
	}

	// 只有常规文件计入进度总量里的字节推进；目录/链接条目权重为 0。
	var done int64
	report := func() {
		if opt.Progress != nil {
			opt.Progress(done, total)
		}
	}
	for _, e := range entries {
		var link string
		if e.kind == 'l' {
			link = e.link
		}
		hdr, err := tar.FileInfoHeader(e.info, link)
		if err != nil {
			cleanup()
			return nil, err
		}
		hdr.Name = e.rel
		if e.kind == 'd' && !strings.HasSuffix(hdr.Name, "/") {
			hdr.Name += "/"
		}
		if err := tw.WriteHeader(hdr); err != nil {
			cleanup()
			return nil, i18n.Errorf("写入 %s 失败: %w", "Failed to write %s: %w", e.rel, err)
		}
		if e.kind != 'f' {
			continue
		}
		src, err := os.Open(e.abs)
		if err != nil {
			cleanup()
			return nil, i18n.Errorf("读取 %s 失败: %w", "Failed to read %s: %w", e.rel, err)
		}
		n, cerr := io.Copy(tw, &progressReader{r: src, onRead: func(k int64) {
			done += k
			report()
		}})
		cerr2 := src.Close()
		if cerr != nil {
			cleanup()
			return nil, i18n.Errorf("打包 %s 失败: %w", "Failed to pack %s: %w", e.rel, cerr)
		}
		if cerr2 != nil {
			cleanup()
			return nil, cerr2
		}
		if n != hdr.Size {
			cleanup()
			return nil, i18n.Errorf("%s 在备份过程中被改动（大小 %d → %d），请停止容器内写入后重试", "%s changed during backup (size %d → %d); stop writes inside the container and retry", e.rel, hdr.Size, n)
		}
	}
	report()
	if err := tw.Close(); err != nil {
		cleanup()
		return nil, err
	}
	if err := compressor.Close(); err != nil {
		cleanup()
		return nil, err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return nil, err
	}
	if err := os.Rename(tmp, opt.Out); err != nil {
		_ = os.Remove(tmp)
		return nil, err
	}
	return &m, nil
}

// progressReader 在读取文件内容时按块回调，用于写出备份进度。
type progressReader struct {
	r      io.Reader
	onRead func(int64)
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	if n > 0 && p.onRead != nil {
		p.onRead(int64(n))
	}
	return n, err
}

// countingWriter 在写出时累计字节并回调，用于导入进度。
type countingWriter struct {
	w       io.Writer
	onWrite func(int64)
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	if n > 0 && c.onWrite != nil {
		c.onWrite(int64(n))
	}
	return n, err
}

// ImportOptions 控制导入过程。
type ImportOptions struct {
	Archive  string
	Dest     string
	Progress func(done, total int64)
}

// ImportResult 是导入成功后的摘要。
type ImportResult struct {
	Manifest Manifest
	Entries  int64
	Bytes    int64
}

// ReadManifest 只扫描归档里的 backup.txt 并校验格式/指纹，不解包任何文件。
// 返回归档大小（供进度条使用）。
func ReadManifest(archive string) (*Manifest, int64, error) {
	f, err := os.Open(archive)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, 0, err
	}
	rc, _, err := img.OpenArchive(f)
	if err != nil {
		return nil, 0, err
	}
	defer rc.Close()
	tr := tar.NewReader(rc)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil, st.Size(), errors.New(i18n.T("没有校验文件，无法导入", "No manifest file, cannot import"))
		}
		if err != nil {
			return nil, st.Size(), i18n.Errorf("读取归档失败: %w", "Failed to read archive: %w", err)
		}
		if cleanTarName(hdr.Name) != ManifestName {
			continue
		}
		const maxManifest = 64 << 10
		data, err := io.ReadAll(io.LimitReader(tr, maxManifest+1))
		if err != nil {
			return nil, st.Size(), i18n.Errorf("读取校验信息失败: %w", "Failed to read manifest: %w", err)
		}
		if len(data) > maxManifest {
			return nil, st.Size(), errors.New(i18n.T("备份校验信息异常，无法导入", "Backup manifest is invalid, cannot import"))
		}
		m, err := ParseManifest(data)
		if err != nil {
			return nil, st.Size(), err
		}
		return &m, st.Size(), nil
	}
}

// Import 校验归档并解包到 Dest（必须不存在或为空目录）。
// 校验失败时不留下半成品：由调用方传入临时目录，成功后自行改名。
func Import(opt ImportOptions) (*ImportResult, error) {
	if opt.Archive == "" || opt.Dest == "" {
		return nil, errors.New(i18n.T("导入缺少压缩包或目标目录", "Import requires an archive and a target directory"))
	}
	m, _, err := ReadManifest(opt.Archive)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(opt.Dest, 0o755); err != nil {
		return nil, err
	}
	f, err := os.Open(opt.Archive)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	rc, _, err := img.OpenArchive(f)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	tr := tar.NewReader(rc)

	h := sha256.New()
	var done, entries, bytes int64
	total := m.Bytes
	report := func() {
		if opt.Progress != nil && total > 0 {
			opt.Progress(done, total)
		}
	}
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, i18n.Errorf("解包失败: %w", "Failed to unpack: %w", err)
		}
		rel := cleanTarName(hdr.Name)
		if rel == "" || rel == "." {
			continue
		}
		if rel == ManifestName {
			// 说明文件不落进 rootfs
			continue
		}
		if !safeRel(rel) {
			return nil, i18n.Errorf("归档里有越界路径：%s", "Archive contains out-of-bounds path: %s", hdr.Name)
		}
		target := filepath.Join(opt.Dest, filepath.FromSlash(rel))
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return nil, err
			}
			if err := os.Chmod(target, unixMode(hdr.Mode)|0o700); err != nil {
				return nil, err
			}
			writeHashHeader(h, 'd', rel, 0, "")
			entries++
		case tar.TypeReg, tar.TypeRegA:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return nil, err
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
			if err != nil {
				return nil, err
			}
			writeHashHeader(h, 'f', rel, hdr.Size, "")
			cw := &countingWriter{w: out, onWrite: func(k int64) {
				done += k
				report()
			}}
			n, cerr := io.Copy(io.MultiWriter(cw, h), tr)
			_ = out.Close()
			if cerr != nil {
				return nil, i18n.Errorf("解包 %s 失败: %w", "Failed to unpack %s: %w", rel, cerr)
			}
			if n != hdr.Size {
				return nil, i18n.Errorf("归档条目 %s 大小不符（声明 %d，实际 %d）", "Archive entry %s size mismatch (declared %d, actual %d)", rel, hdr.Size, n)
			}
			if err := os.Chmod(target, unixMode(hdr.Mode)); err != nil {
				return nil, err
			}
			entries++
			bytes += n
		case tar.TypeSymlink:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return nil, err
			}
			_ = os.RemoveAll(target)
			if err := os.Symlink(hdr.Linkname, target); err != nil {
				return nil, i18n.Errorf("创建符号链接 %s 失败: %w", "Failed to create symlink %s: %w", rel, err)
			}
			writeHashHeader(h, 'l', rel, 0, hdr.Linkname)
			entries++
		case tar.TypeXHeader, tar.TypeXGlobalHeader:
			// PAX 扩展头由 archive/tar 自行消费，不落盘也不算目录树条目
		default:
			return nil, i18n.Errorf("备份里有不支持的条目类型 %d：%s", "Unsupported entry type %d in backup: %s", hdr.Typeflag, hdr.Name)
		}
	}
	report()
	got := hex.EncodeToString(h.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(got), []byte(strings.ToLower(m.SHA256))) != 1 {
		return nil, errors.New(i18n.T("备份校验失败：归档内容已损坏或被修改，无法导入", "Backup verification failed: archive contents are corrupt or have been modified, cannot import"))
	}
	if m.Entries > 0 && entries != m.Entries {
		return nil, i18n.Errorf("备份校验失败：归档内容不完整，无法导入", "Backup verification failed: archive contents are incomplete, cannot import")
	}
	return &ImportResult{Manifest: *m, Entries: entries, Bytes: bytes}, nil
}

// cleanTarName 归一化归档条目名：去掉 ./ 前缀与结尾斜杠，使用正斜杠。
func cleanTarName(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	c := path.Clean("/" + name)
	c = strings.TrimPrefix(c, "/")
	if c == "." {
		return ""
	}
	return c
}

// safeRel 拒绝 .. 与绝对路径，避免归档条目逃出目标目录。
func safeRel(rel string) bool {
	if rel == "" || strings.HasPrefix(rel, "/") {
		return false
	}
	for _, seg := range strings.Split(rel, "/") {
		if seg == ".." {
			return false
		}
	}
	return true
}

// unixMode 把 tar 头里的权限位（含 setuid/setgid/sticky）转成 os.FileMode。
func unixMode(m int64) os.FileMode {
	mode := os.FileMode(m & 0o777)
	if m&0o4000 != 0 {
		mode |= os.ModeSetuid
	}
	if m&0o2000 != 0 {
		mode |= os.ModeSetgid
	}
	if m&0o1000 != 0 {
		mode |= os.ModeSticky
	}
	return mode
}
