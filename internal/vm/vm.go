// Package vm 负责 QEMU 虚拟机在磁盘上的状态与生命周期。
//
// 与容器（internal/inst）分开：容器靠 unshare/chroot，虚拟机靠一个用户态进程，
// 两者的状态目录、进程归属判断、清理方式都不一样，混在一起只会互相牵连。
//
// 一个虚拟机的全部可恢复信息都在 vms/<别名>/ 里：meta.json、串口与 QMP 的
// unix socket、qemu.log。进程被 kill -9 或设备断电之后，abox vm stop 仍能靠它回收。
package vm

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"abox/internal/inst"
)

// 虚拟机状态。
const (
	StateRunning = "running"
	StateStopped = "stopped"
)

// 客户机架构。
const (
	ArchX86_64  = "x86_64"
	ArchAArch64 = "aarch64"
)

// 加速方式。
const (
	AccelTCG = "tcg"
	AccelKVM = "kvm"
)

// maxSocketPath 是 Linux 对 unix socket 路径长度的硬限制（sun_path 108 含结尾 0）。
const maxSocketPath = 107

// PortMap 是一条端口映射：宿主端口 → 客户机端口。
//
// 客户机跑在 QEMU 的用户态网络（SLIRP）里，有自己独立的网络栈，
// 宿主与局域网只能通过这些映射端口访问虚拟机内部的服务。
type PortMap struct {
	Host  int    `json:"host"`
	Guest int    `json:"guest"`
	Proto string `json:"proto"`
}

// Meta 是虚拟机元数据，落盘为 meta.json。
type Meta struct {
	Name   string    `json:"name"`
	Image  string    `json:"image"`
	Format string    `json:"format"`
	Arch   string    `json:"arch"`
	Accel  string    `json:"accel"`
	MemMB  int       `json:"mem_mb"`
	CPUs   int       `json:"cpus"`
	Ports  []PortMap `json:"ports,omitempty"`
	// LAN 为真时映射端口绑 0.0.0.0（局域网可访问），否则只绑 127.0.0.1。
	LAN bool `json:"lan,omitempty"`
	// 设备模拟（空 = 架构默认）：Machine 是芯片组（q35/pc/virt），
	// NIC 是网卡型号（virtio/e1000/e1000e/rtl8139/none），
	// Sound 是声卡（none/hda/ac97/virtio，宿主音频后端为 none，客户机看得到声卡）。
	Machine string `json:"machine,omitempty"`
	NIC     string `json:"nic,omitempty"`
	Sound   string `json:"sound,omitempty"`
	// Share 是经 virtio-9p 共享给客户机的宿主目录（App 里选 Android 目录），
	// 挂载标签固定为 ShareMountTag。
	Share string `json:"share,omitempty"`
	// Tablet 为真时挂 usb-tablet；启用 VNC 时也会自动挂载，以保证远程指针可控。
	Tablet bool `json:"tablet,omitempty"`
	// VNC 为真时打开 VNC 显示并挂载可用的显示/输入设备；VNCDisplay 是 QEMU 的
	// display 号，端口 = 5900 + N（默认只绑 127.0.0.1）。
	VNC        bool `json:"vnc,omitempty"`
	VNCDisplay int  `json:"vnc_display,omitempty"`
	// ISO 是安装光盘（标准 Linux 发行版的安装 ISO）。挂上时优先从光盘引导，
	// 系统装进 Image 之后清掉它，才会从磁盘引导。
	ISO string `json:"iso,omitempty"`
	// Seed 是 cloud-init 的 NoCloud 种子盘（CIDATA），官方云镜像靠它设置 root 密码。
	Seed string `json:"seed,omitempty"`
	// BIOS 是 aarch64 客户机用的 UEFI 固件（edk2）。官方 aarch64 云镜像都是 UEFI 引导；
	// 直接内核引导（--kernel）时不需要。
	BIOS string `json:"bios,omitempty"`
	// 直接引导（-kernel/-initrd/-append）：aarch64 客户机没有 BIOS 时用得上。
	Kernel string `json:"kernel,omitempty"`
	Initrd string `json:"initrd,omitempty"`
	Append string `json:"append,omitempty"`
	// QemuBin 是启动时实际用的二进制，运行时目录换了也能对上号。
	QemuBin   string    `json:"qemu_bin,omitempty"`
	DataDir   string    `json:"data_dir,omitempty"`
	Pid       int       `json:"pid,omitempty"`
	State     string    `json:"state"`
	LastError string    `json:"last_error,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	Home      string    `json:"home"`
}

// ErrNoVM 表示状态目录里没有这个别名的登记。
var ErrNoVM = errors.New("没有该虚拟机")

// VMsDir 返回所有虚拟机目录的父目录。
func VMsDir() string { return filepath.Join(inst.Home(), "vms") }

// Dir 返回某个虚拟机的状态目录。
func Dir(name string) string { return filepath.Join(VMsDir(), name) }

// MetaPath 返回元数据文件路径。
func MetaPath(name string) string { return filepath.Join(Dir(name), "meta.json") }

// LogPath 返回 qemu 的输出日志。
func LogPath(name string) string { return filepath.Join(Dir(name), "qemu.log") }

func socketPath(name, file string) (string, error) {
	p := filepath.Join(Dir(name), file)
	if len(p) > maxSocketPath {
		return "", fmt.Errorf("状态目录 %s 太长（%d 字符，上限 %d），请用 --home 指定更短的路径",
			inst.Home(), len(p), maxSocketPath)
	}
	return p, nil
}

// ConsoleSock 是串口控制台的 socket：abox vm console 接的就是它。
func ConsoleSock(name string) (string, error) { return socketPath(name, "console.sock") }

// ResizeSock 是 virtio-console（hvc0）的 socket：App 终端 resize 走它，平时不接。
func ResizeSock(name string) (string, error) { return socketPath(name, "resize.sock") }

// QMPSock 是 QMP 控制 socket：状态查询与关机走它。
func QMPSock(name string) (string, error) { return socketPath(name, "qmp.sock") }

// EnsureHome 创建状态目录。
func EnsureHome() error {
	for _, d := range []string{inst.Home(), VMsDir()} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	return nil
}

// Save 原子写入元数据。
func (m *Meta) Save() error {
	m.UpdatedAt = time.Now()
	if err := os.MkdirAll(Dir(m.Name), 0o755); err != nil {
		return err
	}
	tmp := MetaPath(m.Name) + ".tmp"
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, MetaPath(m.Name))
}

// Load 读取指定别名的元数据。
func Load(name string) (*Meta, error) {
	if err := inst.ValidateName(name); err != nil {
		return nil, err
	}
	b, err := os.ReadFile(MetaPath(name))
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%w：没有找到别名 %q 的虚拟机（abox vm ps 看已有虚拟机）", ErrNoVM, name)
	}
	if err != nil {
		return nil, err
	}
	m := &Meta{}
	if err := json.Unmarshal(b, m); err != nil {
		return nil, fmt.Errorf("解析 %s 失败: %w", MetaPath(name), err)
	}
	return m, nil
}

// List 返回所有已登记的虚拟机，按创建时间排序。
func List() ([]*Meta, error) {
	entries, err := os.ReadDir(VMsDir())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := make([]*Meta, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		m, err := Load(e.Name())
		if err != nil {
			continue
		}
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

// Dir 用 meta 里记的 Home：换过 --home 之后旧虚拟机还在老地方，清理要落到真正存在的目录。
func (m *Meta) Dir() string {
	if m.Home != "" && m.Home != inst.Home() {
		return filepath.Join(m.Home, "vms", m.Name)
	}
	return Dir(m.Name)
}

// Delete 删除状态目录（meta.json、socket、日志）。
func (m *Meta) Delete() error { return os.RemoveAll(m.Dir()) }

// Running 判断虚拟机是不是真的在跑。
//
// 不用裸 pid 探活：pid 会被复用，断电之后 meta.json 里留下的 pid 可能已经属于
// 完全无关的进程。命令行里带着本虚拟机状态目录的 socket 路径，那才是真正的归属标记。
func (m *Meta) Running() bool {
	return m.State == StateRunning && m.Pid > 0 && CmdlineHas(m.Pid, Dir(m.Name))
}

// CmdlineHas 判断 pid 上的进程命令行里是否出现 marker。
func CmdlineHas(pid int, marker string) bool {
	if pid <= 0 || marker == "" {
		return false
	}
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
	if err != nil {
		return false
	}
	for _, f := range strings.Split(string(b), "\x00") {
		if strings.Contains(f, marker) {
			return true
		}
	}
	return false
}

// StateOf 以「进程是否真的在跑」为准，而不是只信 meta 里的 state。
func (m *Meta) StateOf() string {
	if m.Running() {
		return StateRunning
	}
	if m.State != StateStopped {
		return "stale"
	}
	return StateStopped
}

// ParsePorts 解析 -p 的取值：`宿主端口:客户机端口` 或 `宿主端口:客户机端口:协议`。
//
// 同一个宿主端口被映射两次会让 QEMU 直接起不来，所以这里先拒掉，
// 让报错停在参数上而不是停在半页 qemu 日志里。
func ParsePorts(specs []string) ([]PortMap, error) {
	var out []PortMap
	seen := map[int]bool{}
	for _, spec := range specs {
		parts := strings.Split(strings.TrimSpace(spec), ":")
		if len(parts) < 2 || len(parts) > 3 {
			return nil, fmt.Errorf("-p 需要 宿主端口:客户机端口[:tcp|udp]，收到 %q（例子：-p 2222:22）", spec)
		}
		host, err := parsePort(parts[0])
		if err != nil {
			return nil, fmt.Errorf("-p 的宿主端口：%w", err)
		}
		guest, err := parsePort(parts[1])
		if err != nil {
			return nil, fmt.Errorf("-p 的客户机端口：%w", err)
		}
		proto := "tcp"
		if len(parts) == 3 && parts[2] != "" {
			proto = strings.ToLower(parts[2])
			if proto != "tcp" && proto != "udp" {
				return nil, fmt.Errorf("-p 的协议只能是 tcp 或 udp，收到 %q", parts[2])
			}
		}
		if seen[host] {
			return nil, fmt.Errorf("宿主端口 %d 被映射了两次：一个端口只能转给一个客户机端口", host)
		}
		seen[host] = true
		out = append(out, PortMap{Host: host, Guest: guest, Proto: proto})
	}
	return out, nil
}

func parsePort(s string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < 1 || n > 65535 {
		return 0, fmt.Errorf("需要 1-65535 的端口号，收到 %q", s)
	}
	return n, nil
}

// VNCPort 返回这台虚拟机的 VNC 端口；没开 VNC 时是 0。
func (m *Meta) VNCPort() int {
	if !m.VNC {
		return 0
	}
	return 5900 + m.VNCDisplay
}

// NextVNCDisplay 找一个没被运行中虚拟机占用的 VNC display 号（端口 5900+N）。
func NextVNCDisplay() int {
	used := map[int]bool{}
	if list, err := List(); err == nil {
		for _, m := range list {
			if m.VNC && m.Running() {
				used[m.VNCDisplay] = true
			}
		}
	}
	for n := 0; n < 100; n++ {
		if !used[n] {
			return n
		}
	}
	return 0
}

// PortLine 把端口映射排成一行短文本（横幅与 status 共用）。
func PortLine(ports []PortMap) string {
	out := make([]string, 0, len(ports))
	for _, p := range ports {
		out = append(out, fmt.Sprintf("%d->%d/%s", p.Host, p.Guest, p.Proto))
	}
	return strings.Join(out, ", ")
}
