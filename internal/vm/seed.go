package vm

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// cloud-init 的 NoCloud 数据源只认文件名精确为 user-data / meta-data 的种子盘，
// 卷标必须是 cidata（大小写不敏感）。普通 ISO9660 会把名字变成大写并带 ;1，
// 所以这里生成带 Rock Ridge 扩展的 ISO（NM 条目保留原始小写名字），
// 与 cloud-localds 产出的种子盘同构，Alpine / Debian 的官方云镜像都能吃。

const isoBlock = 2048

// SeedOptions 是生成种子盘需要的凭据。
type SeedOptions struct {
	Hostname     string
	RootPassword string
	SSHKey       string // 追加到 /root/.ssh/authorized_keys 的整行公钥
}

// WriteSeed 生成种子 ISO 并写到 path。
func WriteSeed(path string, o SeedOptions) error {
	img, err := BuildSeedISO(o)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, img, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// BuildSeedISO 生成 CIDATA 种子盘的字节。
func BuildSeedISO(o SeedOptions) ([]byte, error) {
	if o.Hostname == "" {
		o.Hostname = "abox-vm"
	}
	userData := seedUserData(o)
	metaData := "instance-id: " + sanitizeInstanceID(o.Hostname) + "\nlocal-hostname: " + yamlQuote(o.Hostname) + "\n"

	files := []struct {
		name string
		body []byte
	}{
		{"user-data", []byte(userData)},
		{"meta-data", []byte(metaData)},
	}

	// 布局：16 PVD / 17 终止符 / 18 L 路径表 / 19 M 路径表 / 20 根目录 / 21.. 文件内容
	const (
		pvdLBA    = 16
		lPathLBA  = 18
		mPathLBA  = 19
		rootLBA   = 20
		firstData = 21
	)
	extents := make([]uint32, len(files))
	next := uint32(firstData)
	for i, f := range files {
		extents[i] = next
		next += uint32((len(f.body) + isoBlock - 1) / isoBlock)
	}
	total := next

	img := make([]byte, int(total)*isoBlock)
	now := time.Now().UTC()

	writePVD(img[pvdLBA*isoBlock:], total, rootLBA, now)
	img[17*isoBlock] = 255
	copy(img[17*isoBlock+1:], "CD001")
	img[17*isoBlock+6] = 1
	writePathTable(img[lPathLBA*isoBlock:], rootLBA, false)
	writePathTable(img[mPathLBA*isoBlock:], rootLBA, true)

	var dir []byte
	dir = append(dir, dirRecord("\x00", rootLBA, isoBlock, true, now,
		suspSP(), suspER(), suspPX(0o40555, 2), suspTF(now))...)
	dir = append(dir, dirRecord("\x01", rootLBA, isoBlock, true, now,
		suspPX(0o40555, 2), suspTF(now))...)
	for i, f := range files {
		isoName := strings.ToUpper(f.name) + ";1"
		dir = append(dir, dirRecord(isoName, extents[i], uint32(len(f.body)), false, now,
			suspNM(f.name), suspPX(0o100644, 1), suspTF(now))...)
	}
	if len(dir) > isoBlock {
		return nil, fmt.Errorf("种子盘根目录超过一个扇区（%d 字节），文件太多", len(dir))
	}
	copy(img[rootLBA*isoBlock:], dir)
	for i, f := range files {
		copy(img[int(extents[i])*isoBlock:], f.body)
	}
	return img, nil
}

// dirRecord 生成一条 ISO9660 目录记录；nameLen 1 时 name 是 \x00 / \x01。
func dirRecord(name string, lba, size uint32, isDir bool, t time.Time, sua ...[]byte) []byte {
	rec := make([]byte, 33)
	rec[0] = 0 // 长度占位
	rec[1] = 0
	copy(rec[2:10], both32(lba))
	copy(rec[10:18], both32(size))
	isoTime7(rec[18:25], t)
	if isDir {
		rec[25] = 0x02
	}
	// rec[26]/rec[27] 文件单元大小、间隔大小都是 0
	copy(rec[28:32], both16(1))
	rec[32] = byte(len(name))
	rec = append(rec, name...)
	if len(rec)%2 == 1 {
		rec = append(rec, 0)
	}
	for _, s := range sua {
		rec = append(rec, s...)
	}
	if len(rec)%2 == 1 {
		rec = append(rec, 0)
	}
	if len(rec) > 255 {
		panic("目录记录超过 255 字节：SUSP 条目太长了")
	}
	rec[0] = byte(len(rec))
	return rec
}

// suspSP / suspER 只出现在根目录的 "." 记录里：内核靠它们确认这是 Rock Ridge 盘。
func suspSP() []byte { return []byte{'S', 'P', 7, 1, 0xBE, 0xEF, 0} }

func suspER() []byte {
	id := "RRIP_1991A"
	desc := ""
	src := ""
	b := []byte{'E', 'R', 0, 1, byte(len(id)), byte(len(desc)), byte(len(src)), 1}
	b = append(b, id...)
	b = append(b, desc...)
	b = append(b, src...)
	b[2] = byte(len(b))
	if len(b)%2 == 1 {
		b = append(b, 0)
	}
	return b
}

func suspNM(name string) []byte {
	b := []byte{'N', 'M', 0, 1, 0}
	b = append(b, name...)
	b[2] = byte(len(b))
	if len(b)%2 == 1 {
		b = append(b, 0)
	}
	return b
}

func suspPX(mode uint32, nlink uint32) []byte {
	b := []byte{'P', 'X', 36, 1}
	b = append(b, both32(mode)...)
	b = append(b, both32(nlink)...)
	b = append(b, both32(0)...) // uid
	b = append(b, both32(0)...) // gid
	b[2] = byte(len(b))
	return b
}

func suspTF(t time.Time) []byte {
	b := []byte{'T', 'F', 0, 1, 0x02, 0, 0, 0, 0, 0, 0, 0}
	isoTime7(b[5:12], t)
	b[2] = byte(len(b))
	if len(b)%2 == 1 {
		b = append(b, 0)
	}
	return b
}

func writePVD(dst []byte, volSectors, rootLBA uint32, t time.Time) {
	space := func(b []byte) []byte {
		for i := range b {
			b[i] = ' '
		}
		return b
	}
	dst[0] = 1
	copy(dst[1:6], "CD001")
	dst[6] = 1
	space(dst[8:40])
	vol := space(make([]byte, 32))
	copy(vol, "cidata")
	copy(dst[40:72], vol)
	copy(dst[80:88], both32(volSectors))
	copy(dst[120:124], both16(1))
	copy(dst[124:128], both16(1))
	copy(dst[128:132], both16(isoBlock))
	copy(dst[132:140], both32(10)) // 路径表大小：只有根一项
	binary.LittleEndian.PutUint32(dst[140:144], 18)
	binary.BigEndian.PutUint32(dst[148:152], 19)

	root := make([]byte, 33)
	root[0] = 34
	copy(root[2:10], both32(rootLBA))
	copy(root[10:18], both32(isoBlock))
	isoTime7(root[18:25], t)
	root[25] = 0x02
	copy(root[28:32], both16(1))
	root[32] = 1
	root = append(root, 0)
	copy(dst[156:190], root)

	for _, span := range [][2]int{{190, 318}, {318, 446}, {446, 574}, {574, 702}, {702, 739}, {739, 775}, {776, 812}} {
		space(dst[span[0]:span[1]])
	}
	volDate17(dst[813:830], t)
	volDate17(dst[830:847], t)
	// 过期/生效时间留全零（未指定），不是必填字段
	dst[881] = 1
}

func writePathTable(dst []byte, rootLBA uint32, bigEndian bool) {
	dst[0] = 1
	if bigEndian {
		binary.BigEndian.PutUint32(dst[2:6], rootLBA)
		binary.BigEndian.PutUint16(dst[6:8], 1)
	} else {
		binary.LittleEndian.PutUint32(dst[2:6], rootLBA)
		binary.LittleEndian.PutUint16(dst[6:8], 1)
	}
	dst[8] = 0
}

func both16(v uint16) []byte {
	b := make([]byte, 4)
	binary.LittleEndian.PutUint16(b, v)
	binary.BigEndian.PutUint16(b[2:], v)
	return b
}

func both32(v uint32) []byte {
	b := make([]byte, 8)
	binary.LittleEndian.PutUint32(b, v)
	binary.BigEndian.PutUint32(b[4:], v)
	return b
}

func isoTime7(dst []byte, t time.Time) {
	dst[0] = byte(t.Year() - 1900)
	dst[1] = byte(t.Month())
	dst[2] = byte(t.Day())
	dst[3] = byte(t.Hour())
	dst[4] = byte(t.Minute())
	dst[5] = byte(t.Second())
	dst[6] = 0
}

func volDate17(dst []byte, t time.Time) {
	s := t.Format("20060102150405") + "00"
	copy(dst[:16], s)
	dst[16] = 0
}

// seedUserData 是 cloud-config：放开 root、设置密码、需要时追加 SSH 公钥。
// 串口控制台是主要登录方式（无 GUI），SSH 只是顺带。
func seedUserData(o SeedOptions) string {
	var b strings.Builder
	b.WriteString("#cloud-config\n")
	fmt.Fprintf(&b, "hostname: %s\n", yamlQuote(o.Hostname))
	b.WriteString("manage_etc_hosts: true\n")
	b.WriteString("disable_root: false\n")
	b.WriteString("ssh_pwauth: true\n")
	b.WriteString("package_update: false\n")
	b.WriteString("chpasswd:\n  expire: false\n  list: |\n")
	fmt.Fprintf(&b, "    root:%s\n", o.RootPassword)
	if o.SSHKey != "" {
		b.WriteString("runcmd:\n")
		b.WriteString("  - [ sh, -c, \"mkdir -p /root/.ssh && chmod 700 /root/.ssh\" ]\n")
		fmt.Fprintf(&b, "  - [ sh, -c, %s ]\n",
			yamlQuote("printf '%s\\n' "+shellSingleQuote(o.SSHKey)+" >> /root/.ssh/authorized_keys && chmod 600 /root/.ssh/authorized_keys"))
	}
	return b.String()
}

// yamlQuote 用 YAML 单引号规则包一个字符串（单引号本身翻倍）。
func yamlQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// shellSingleQuote 把一段文本包成 shell 单引号字符串。
func shellSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func sanitizeInstanceID(s string) string {
	id := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '.':
			return r
		default:
			return '-'
		}
	}, s)
	if id == "" {
		return "abox-vm"
	}
	return id
}
