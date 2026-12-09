// Package inst 负责实例（已启动的发行版）在磁盘上的状态：目录布局、元数据、注册表。
//
// 一个实例的全部可恢复信息都在 instances/<别名>/ 里，进程崩溃后 abox stop 也能靠它清理。
package inst

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// 实例状态。
const (
	StateStarting = "starting"
	StateRunning  = "running"
	StateStopped  = "stopped"
)

// 网络模式。
//
// 「独立网络空间 + NAT」（PRD 的 mode=nwic）已在 0.2.0 移除：实测的几台
// ColorOS/OxygenOS 设备在 eBPF 层只放行应用 socket 的流量，容器 netns 出来的包
// 连本机投递都被丢，隔离出来的网络用不了。
const (
	NetShared = "shared" // 直接共享 Android 的网络栈
	NetNone   = "none"   // 不准备网络，容器内只有 lo
)

// 发行版来源（Meta.Source）。
const (
	SrcImage = "image" // ext4 镜像：loop 挂载后 chroot
	SrcDir   = "dir"   // rootfs 目录：直接 chroot，不占 loop 设备
)

// maxSocketPath 是 Linux 对 unix socket 路径长度的硬限制（sun_path 108 含结尾 0）。
const maxSocketPath = 107

var nameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,31}$`)

// Share 描述一条 Android 目录挂载。
type Share struct {
	Host  string `json:"host"`
	Guest string `json:"guest"`
}

// Meta 是实例元数据，落盘为 meta.json。
//
// Image 是发行版来源路径：ext4 镜像文件，或 Source=dir 时的 rootfs 目录。
type Meta struct {
	Name      string   `json:"name"`
	Image     string   `json:"image"`
	Source    string   `json:"source,omitempty"` // image / dir，空按 image 处理（兼容旧 meta）
	Shell     string   `json:"shell,omitempty"`
	// User 是容器内的默认账号（-u）；空或 root 都按 root 跑。
	User string `json:"user,omitempty"`
	Net       string   `json:"net"`
	Shares    []Share  `json:"shares,omitempty"`
	DNS       []string `json:"dns,omitempty"`
	LoopDev   string   `json:"loop_dev,omitempty"`
	Mount     string   `json:"mount,omitempty"`
	DaemonPid int      `json:"daemon_pid,omitempty"`
	HolderPid int      `json:"holder_pid,omitempty"`
	MntNs     string   `json:"mnt_ns,omitempty"`
	State     string   `json:"state"`
	LastError string   `json:"last_error,omitempty"`
	// DegradeNote 记录命名空间退让（例如这台机器不允许 CLONE_NEWUTS）。
	DegradeNote string    `json:"degrade_note,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	Home        string    `json:"home"`
}

// 状态根目录的位置。
const (
	// HomeAndroid 落在 /data/adb：Magisk/APatch/KernelSU 都用这个目录，
	// 重启保留、root 域可读写可执行。
	HomeAndroid = "/data/adb/abox"
	// LegacyHomeAndroid 是旧默认值。Android 11+ 会在开机（以及文件闲置一段时间后）
	// 清理 /data/local/tmp，实例状态和 ext4 磁盘放那里会凭空消失——
	// 现在只用来让 doctor 认出「老东西还在原地」并给出搬家命令。
	LegacyHomeAndroid = "/data/local/tmp/abox"
)

// Home 返回 abox 的状态根目录。
//
// 优先级：ABOX_HOME > /data/adb/abox > /data/local/tmp/abox（Android 上没有 /data/adb 时）
// > ~/.abox。
func Home() string {
	if h := os.Getenv("ABOX_HOME"); h != "" {
		return h
	}
	if dirExists("/data/adb") {
		return HomeAndroid
	}
	if dirExists("/data/local/tmp") {
		return LegacyHomeAndroid
	}
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		return filepath.Join(h, ".abox")
	}
	return "/tmp/abox"
}

// LegacyHome 返回「还留着旧数据」的目录：新默认已指向 /data/adb，而老目录还在。
// 不需要搬迁（PC、被 ABOX_HOME 覆盖、或老目录本来就没有）时返回空。
func LegacyHome() string {
	home := Home()
	if home != HomeAndroid {
		return ""
	}
	if dirExists(LegacyHomeAndroid) {
		return LegacyHomeAndroid
	}
	return ""
}

// HomeIsVolatile 报告状态目录是不是落在会被系统开机清理的位置。
func HomeIsVolatile() bool {
	h := Home()
	return h == LegacyHomeAndroid || h == "/tmp/abox"
}

func dirExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// InstancesDir 返回所有实例目录的父目录。
func InstancesDir() string { return filepath.Join(Home(), "instances") }

// Dir 返回某个实例的工作目录。
func Dir(name string) string { return filepath.Join(InstancesDir(), name) }

// MetaPath 返回元数据文件路径。
func MetaPath(name string) string { return filepath.Join(Dir(name), "meta.json") }

// RootfsDir 返回 ext4 镜像的挂载点。
func RootfsDir(name string) string { return filepath.Join(Dir(name), "rootfs") }

// StagingDir 返回制作 rootfs 时的解包目录。
func StagingDir() string { return filepath.Join(Home(), "tmp") }

// SocketPath 返回实例内部 socket 路径，并检查 Linux 的路径长度限制。
func SocketPath(name, file string) (string, error) {
	p := filepath.Join(Dir(name), file)
	if len(p) > maxSocketPath {
		return "", fmt.Errorf("状态目录 %s 太长（%d 字符，上限 %d），请用 ABOX_HOME 指定更短的路径",
			Home(), len(p), maxSocketPath)
	}
	return p, nil
}

// CtlSocket 是守护进程（生命周期）的控制 socket。
func CtlSocket(name string) (string, error) { return SocketPath(name, "ctl.sock") }

// SessionSocket 是容器会话进程（exec/shell）的 socket。
func SessionSocket(name string) (string, error) { return SocketPath(name, "session.sock") }

// DaemonLog 返回守护进程日志路径。
func DaemonLog(name string) string { return filepath.Join(Dir(name), "daemon.log") }

// HolderLog 返回容器会话进程日志路径。
func HolderLog(name string) string { return filepath.Join(Dir(name), "holder.log") }

// ResolvConf 返回隔离网络模式下给容器用的 resolv.conf。
func ResolvConf(name string) string { return filepath.Join(Dir(name), "resolv.conf") }

// ValidateName 检查运行别名是否合法。
func ValidateName(name string) error {
	if name == "" {
		return errors.New("必须用 -n 指定运行别名")
	}
	if !nameRe.MatchString(name) {
		return fmt.Errorf("别名 %q 不合法：只允许字母、数字、. _ -，且以字母或数字开头，最长 32 字符", name)
	}
	return nil
}

// EnsureHome 创建状态目录。
func EnsureHome() error {
	for _, d := range []string{Home(), InstancesDir(), StagingDir()} {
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
	tmp := m.MetaPath() + ".tmp"
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, m.MetaPath())
}

// MetaPath 返回自身对应的元数据文件路径。
func (m *Meta) MetaPath() string { return filepath.Join(Dir(m.Name), "meta.json") }

// Load 读取指定别名的元数据。
// ErrNoInstance 表示「当前状态目录里没有这个别名的登记」。
// 调用方靠它区分「真的没有」和「读到了但坏了」，从而决定要不要补状态目录诊断。
var ErrNoInstance = errors.New("没有该实例")

func Load(name string) (*Meta, error) {
	if err := ValidateName(name); err != nil {
		return nil, err
	}
	b, err := os.ReadFile(MetaPath(name))
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%w：没有找到别名 %q 的实例（abox ps 查看已有实例）", ErrNoInstance, name)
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

// List 返回所有已登记实例，按创建时间排序。
func List() ([]*Meta, error) {
	entries, err := os.ReadDir(InstancesDir())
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

// Alive 只判断 pid 存在。裸 pid 会被复用，实例是否存活必须用 CmdlineMatches 确认，
// 这个函数只留给“进程肯定归我们”的场景（比如刚 fork 出来的子进程）。
func Alive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall_kill(pid)
	return err == nil || errors.Is(err, os.ErrPermission)
}

// CmdlineMatches 判断 pid 上的进程是不是指定别名的那个角色进程
// （命令行里同时出现 __daemon/__holder 与 --name <别名>）。
//
// 只用 signal 0 探活会被 pid 复用骗到：断电或 kill -9 之后 meta.json 里留下的
// pid 可能被完全无关的进程占用，于是 start 说“已在运行”、stop 说“已停止”，
// 别名就再也动不了了。
func CmdlineMatches(pid int, role, name string) bool {
	if pid <= 0 {
		return false
	}
	b, err := os.ReadFile("/proc/" + itoa(pid) + "/cmdline")
	if err != nil {
		return false
	}
	fields := strings.Split(strings.TrimRight(string(b), "\x00"), "\x00")
	return cmdlineHas(fields, role, name)
}

// cmdlineHas 是 CmdlineMatches 的纯逻辑部分，便于单测。
func cmdlineHas(fields []string, role, name string) bool {
	sawRole, sawName := false, false
	for i, f := range fields {
		if f == role {
			sawRole = true
		}
		if f == "--name" && i+1 < len(fields) && fields[i+1] == name {
			sawName = true
		}
	}
	return sawRole && sawName
}

// DaemonAlive 确认记录的守护进程还在这个别名上干活。
func (m *Meta) DaemonAlive() bool { return CmdlineMatches(m.DaemonPid, "__daemon", m.Name) }

// HolderAlive 确认记录的会话进程还在这个别名上干活。
func (m *Meta) HolderAlive() bool { return CmdlineMatches(m.HolderPid, "__holder", m.Name) }

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

// Running 判断实例是否真的在跑：状态是 running，且至少有一个角色进程确认归属本别名。
//
// 不用裸 pid 探活：pid 会被复用，那样 start 会误判“已在运行”，
// 而按 state 判断的 stop 又说“已停止”，别名就再也动不了。
func (m *Meta) Running() bool {
	return m.State == StateRunning && (m.DaemonAlive() || m.HolderAlive())
}

// Starting 判断实例是否还在启动过程中。
func (m *Meta) Starting() bool { return m.State == StateStarting && m.DaemonAlive() }

// Dir 返回该别名自己的状态目录。
//
// 用 meta 里记录的 Home：换过 ABOX_HOME 之后，旧实例的目录还在老地方，
// 清理必须落到真正存在的那个目录上。
func (m *Meta) Dir() string {
	if m.Home != "" && m.Home != Home() {
		return filepath.Join(m.Home, "instances", m.Name)
	}
	return Dir(m.Name)
}

// Delete 删除实例目录（meta.json、socket、日志、resolv.conf）。
func (m *Meta) Delete() error { return os.RemoveAll(m.Dir()) }

// SourceKind 返回来源类型，旧 meta 没写 Source 时按 ext4 处理。
func (m *Meta) SourceKind() string {
	if m.Source == SrcDir {
		return SrcDir
	}
	return SrcImage
}

// FromDir 判断实例是不是直接跑在一个 rootfs 目录上（不占 loop 设备）。
func (m *Meta) FromDir() bool { return m.SourceKind() == SrcDir }

// Rootfs 返回容器的 chroot 根：镜像模式是实例目录下的挂载点，
// 目录模式就是那个目录本身。旧 meta 没写 Mount 时按目录布局推。
func (m *Meta) Rootfs() string {
	if m.Mount != "" {
		return m.Mount
	}
	if m.FromDir() {
		return m.Image
	}
	return RootfsDir(m.Name)
}

// ParseShare 解析 -s 参数，支持 host 或 host:guest 两种写法。
func ParseShare(spec string) (Share, error) {
	if spec == "" {
		return Share{}, errors.New("共享目录为空")
	}
	host, guest, found := strings.Cut(spec, ":")
	if !filepath.IsAbs(host) {
		abs, err := filepath.Abs(host)
		if err != nil {
			return Share{}, err
		}
		host = abs
	}
	if !found || guest == "" {
		guest = host
	}
	if !filepath.IsAbs(guest) {
		return Share{}, fmt.Errorf("容器内路径必须是绝对路径：%s", guest)
	}
	return Share{Host: filepath.Clean(host), Guest: filepath.Clean(guest)}, nil
}

// LockPath 返回实例的排他锁文件路径。
func LockPath(name string) string { return filepath.Join(Dir(name), "lock") }

// AcquireLock 尝试持有实例锁（守护进程调用，文件描述符需存活到进程结束）。
func AcquireLock(name string) (*os.File, error) {
	if err := os.MkdirAll(Dir(name), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(LockPath(name), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	if err := unix_flock(int(f.Fd())); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

// Busy 判断某个别名是否被活着的守护进程占着——即使 meta.json 已被删掉。
func Busy(name string) bool {
	f, err := AcquireLock(name)
	if err != nil {
		return true
	}
	_ = f.Close()
	return false
}
