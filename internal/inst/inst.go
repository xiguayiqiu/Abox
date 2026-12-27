// Package inst 负责实例（已启动的发行版）在磁盘上的状态：目录布局、元数据、注册表。
//
// 一个实例的全部可恢复信息都在 instances/<别名>/ 里，进程崩溃后 abox stop 也能靠它清理。
package inst

import (
	"abox/internal/i18n"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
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

// 实例运行模式。
//
// chroot 是原有方式（mount namespace + chroot，共享 Android 内核）；
// uml 是 User-Mode Linux（独立的 Linux 内核作为普通用户态进程运行，
// 有独立 PID/文件系统/网络视图，隔离更强但 syscall 陷入带来性能牺牲）。
const (
	ModeChroot = "chroot"
	ModeUML    = "uml"
)

// maxSocketPath 是 Linux 对 unix socket 路径长度的硬限制（sun_path 108 含结尾 0）。
const maxSocketPath = 107

var nameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,31}$`)

// PortForward 是一条 -fd 端口映射：Android 宿主监听 Host 端口，转发到容器里的 Guest 端口。
// 多个 UML 容器各有独立内核与网络栈，客户机内部 IP 都是 10.0.2.15、内部服务端口也各用各的，
// 对外靠不同的 Host 端口区分（例如容器1 `-fd 2222:22`、容器2 `-fd 2223:22`）。
type PortForward struct {
	Host  int `json:"host"`
	Guest int `json:"guest"`
}

// ParsePortForwards 解析 -fd：支持 `8080`（Host=Guest=8080）与 `2222:22`（宿主 2222 → 容器 22）。
// 接受逗号分隔与重复传两种写法；按宿主端口去重（同一宿主端口不能映射到两个不同容器端口）。
// 坏值直接报错并点名是哪一段：暴露端口这件事上静默少一个端口，比整个启动失败难查得多。
func ParsePortForwards(specs []string) ([]PortForward, error) {
	seen := make(map[int]int)
	for _, spec := range specs {
		for _, token := range strings.Split(spec, ",") {
			token = strings.TrimSpace(token)
			if token == "" {
				// 空项当笔误处理：`-fd 8080,` 少一个端口比整个启动失败更难查
				return nil, i18n.Errorf("-fd 端口列表里有空项（例子：-fd 8080,2222:22）", "-fd port list contains an empty item (e.g. -fd 8080,2222:22)")
			}
			parts := strings.Split(token, ":")
			if len(parts) > 2 {
				return nil, i18n.Errorf("-fd 端口映射格式不对，收到 %q（例子：-fd 8080 或 -fd 2222:22）", "-fd port mapping format invalid, got %q (e.g. -fd 8080 or -fd 2222:22)", token)
			}
			host, err := strconv.Atoi(strings.TrimSpace(parts[0]))
			if err != nil || host < 1 || host > 65535 {
				return nil, i18n.Errorf("-fd 需要 1-65535 的宿主端口，收到 %q（例子：-fd 8080,2222:22）", "-fd needs a host port in 1-65535, got %q (e.g. -fd 8080,2222:22)", parts[0])
			}
			guest := host
			if len(parts) == 2 {
				guest, err = strconv.Atoi(strings.TrimSpace(parts[1]))
				if err != nil || guest < 1 || guest > 65535 {
					return nil, i18n.Errorf("-fd 需要 1-65535 的容器端口，收到 %q（例子：-fd 2222:22）", "-fd needs a container port in 1-65535, got %q (e.g. -fd 2222:22)", parts[1])
				}
			}
			if prev, ok := seen[host]; ok && prev != guest {
				return nil, i18n.Errorf("-fd 宿主端口 %d 被重复映射到容器端口 %d 和 %d", "-fd host port %d is mapped to both container ports %d and %d", host, prev, guest)
			}
			seen[host] = guest
		}
	}
	out := make([]PortForward, 0, len(seen))
	for h, g := range seen {
		out = append(out, PortForward{Host: h, Guest: g})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Host < out[j].Host })
	return out, nil
}

// ParsePorts 是 ParsePortForwards 的兼容包装，只取宿主监听端口列表（类 chroot 的 iptables 用）。
func ParsePorts(specs []string) ([]int, error) {
	forwards, err := ParsePortForwards(specs)
	if err != nil {
		return nil, err
	}
	out := make([]int, 0, len(forwards))
	for _, f := range forwards {
		out = append(out, f.Host)
	}
	return out, nil
}

// InitDirInContainer 是容器内的自启脚本目录：里面的可执行文件按文件名顺序起，
// 每个一份日志落在实例目录的 init/ 下。跟着 rootfs 走，换机器也不用重配。
const InitDirInContainer = "/etc/abox.init.d"

// MaxInitEntries 是一次启动最多带起的自启条目数：某个 rootfs 里塞进几百个脚本
// 不该把会话表和日志一起冲爆。
const MaxInitEntries = 32

// maxInitCmdLen 是自启命令的长度上限：它是命令行，不是脚本，长了就该写进容器目录。
const maxInitCmdLen = 2048

// CleanInit 校验并整理 --exec 送进来的自启命令。
//
// 空项直接报错而不是悄悄丢掉：自启少跑一个程序比整个启动失败难查得多。
func CleanInit(cmds []string) ([]string, error) {
	out := make([]string, 0, len(cmds))
	for _, c := range cmds {
		t := strings.TrimSpace(c)
		if t == "" {
			return nil, i18n.Errorf("自启命令不能是空的（例子：-x 'runsvdir -P /etc/sv'）", "init command cannot be empty (e.g. -x 'runsvdir -P /etc/sv')")
		}
		if len(t) > maxInitCmdLen {
			return nil, i18n.Errorf("自启命令太长（%d 字符，上限 %d）：这种长度该写成容器里的脚本放进 %s", "init command too long (%d chars, limit %d): write something this long as a script in the container under %s",
				len(t), maxInitCmdLen, InitDirInContainer)
		}
		out = append(out, t)
	}
	if len(out) > MaxInitEntries {
		return nil, i18n.Errorf("自启命令最多 %d 条，收到 %d 条", "at most %d init commands allowed, got %d", MaxInitEntries, len(out))
	}
	return out, nil
}

// Share 描述一条 Android 目录挂载。
type Share struct {
	Host  string `json:"host"`
	Guest string `json:"guest"`
}

// Meta 是实例元数据，落盘为 meta.json。
//
// Image 是发行版来源：解包好的 rootfs 目录。
type Meta struct {
	Name  string `json:"name"`
	Image string `json:"image"`
	Shell string `json:"shell,omitempty"`
	// User 是容器内的默认账号（-u）；空或 root 都按 root 跑。
	User   string   `json:"user,omitempty"`
	Net    string   `json:"net"`
	Shares []Share  `json:"shares,omitempty"`
	DNS    []string `json:"dns,omitempty"`
	// Ports 是 -fd 声明的对外暴露端口。共享网络栈下容器与 Android 是同一个
	// network namespace，启动时会据此下发 iptables 规则：只放行这些端口，
	// 未声明的端口拒绝局域网访问（见 netfw 包）。
	Ports []int `json:"ports,omitempty"`
	// PortMap 是完整的 -fd 映射（Host=Android 监听端口，Guest=容器端口）。
	// 老实例没有该字段时按 Host==Guest 从 Ports 推导，见 PortForwards。
	PortMap []PortForward `json:"port_map,omitempty"`
	// OpenNet 全局开放网络：为真时跳过 iptables 拦截，局域网可访问容器里
	// bind 0.0.0.0 的全部端口（回到「声明只是展示」的旧行为）。只对共享网络有意义。
	OpenNet bool `json:"open_net,omitempty"`
	// OpenDev 硬件连接（--open-dev）：为真时把 Android 的 /dev 绑定进容器 /dev，
	// 容器能看到 block/loop/bus 等全部设备节点；默认关闭，容器只挂一份最小 /dev
	// （null/zero/urandom/tty/console 等标准节点），不暴露 Android 设备。
	OpenDev bool `json:"open_dev,omitempty"`
	// Mode 是实例运行模式：ModeUML 为 User-Mode Linux，空或 ModeChroot 为类 chroot。
	// 老实例的 meta.json 没有这个字段，按类 chroot 处理。
	Mode string `json:"mode,omitempty"`
	// MemMb 是 UML 客户机内存（MiB），0 表示未指定、退回默认 512M。只对 UML 有意义。
	MemMb int `json:"mem_mb,omitempty"`
	// Cpus 是 UML 客户机 CPU 核数（传给内核 ncpus=），0 表示未指定、
	// 由 SMP 内核按 clamp(host-1, 1, NR_CPUS) 自行决定。只对 UML 有意义。
	Cpus int `json:"cpus,omitempty"`
	// UmlKernel 是 --uml-kernel 指定的 UML 内核路径（绝对路径）。只对 UML 有意义；
	// 留空时按默认顺序查找容器 /boot/linux.uml 与全局安装的内核。
	UmlKernel string `json:"uml_kernel,omitempty"`
	// UmlSwap 表示 UML 客户机内存是否共享 Android 的 swap（宿主 zRAM）。
	// nil 表示老实例未显式设置，按 UmlSwapEnabled 的默认值开启处理。
	UmlSwap *bool `json:"uml_swap,omitempty"`
	// NativeInit 表示使用发行版原版服务管理器：arun 休息，不参与服务管理。
	NativeInit bool `json:"native_init,omitempty"`
	// Init 是 --exec 声明的自启命令，实例就绪后按顺序各起一个分离会话。
	// 一条都没写时 holder 会退回去扫容器里的 /etc/abox.init.d。
	Init []string `json:"init,omitempty"`
	// NoInit 完全跳过自启（--no-init）：容器里放坏了脚本时用它把自己救出来。
	NoInit    bool   `json:"no_init,omitempty"`
	Mount     string `json:"mount,omitempty"`
	DaemonPid int    `json:"daemon_pid,omitempty"`
	HolderPid int    `json:"holder_pid,omitempty"`
	MntNs     string `json:"mnt_ns,omitempty"`
	State     string `json:"state"`
	LastError string `json:"last_error,omitempty"`
	// DegradeNote 记录命名空间退让（例如这台机器不允许 CLONE_NEWUTS）。
	DegradeNote string    `json:"degrade_note,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	Home        string    `json:"home"`
}

// UmlSwapEnabled 返回 UML 实例是否共享 Android swap；老实例（字段缺失）按开启处理。
func (m *Meta) UmlSwapEnabled() bool {
	return m == nil || m.UmlSwap == nil || *m.UmlSwap
}

// PortForwards 返回完整的端口映射：优先 PortMap，老实例回退到 Host==Guest 的 Ports。
func (m *Meta) PortForwards() []PortForward {
	if len(m.PortMap) > 0 {
		return m.PortMap
	}
	out := make([]PortForward, 0, len(m.Ports))
	for _, p := range m.Ports {
		out = append(out, PortForward{Host: p, Guest: p})
	}
	return out
}

// 状态根目录的位置。
const (
	// HomeAndroid 落在 /data/adb：Magisk/APatch/KernelSU 都用这个目录，
	// 重启保留、root 域可读写可执行。
	HomeAndroid = "/data/adb/abox"
	// LegacyHomeAndroid 是旧默认值。Android 11+ 会在开机（以及文件闲置一段时间后）
	// 清理 /data/local/tmp，实例状态放那里会凭空消失——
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

// Isolation 是实例的进程隔离状态：实例 cgroup 落在哪、跨 cgroup 的拦截层有没有装上。
//
// 单独存一份而不是塞进 meta.json：结果只有 holder 启动后才知道，
// 而 meta.json 由守护进程与 CLI 共同写，混在一起容易两边互相覆盖。
// 状态文件放在实例目录里，谁都能读，App 也拿得到。
type Isolation struct {
	// Cgroup 是实例 cgroup 的全局路径；空表示没建起来。
	Cgroup string `json:"cgroup,omitempty"`
	// Guard 为真表示跨 cgroup 的进程操作拦截层已经装上。
	Guard bool `json:"guard"`
	// Reason 是没装上（或退让）时的原因，一句话。
	Reason string `json:"reason,omitempty"`
	// CPUQuota 是 CFS 时间配额生效时的 quota（微秒）；空表示没生效。
	CPUQuota int64 `json:"cpu_quota,omitempty"`
	// CPUCpuset 是 cpuset 限核集合的实际取值（如 "0-6"）；空表示没限。
	CPUCpuset string `json:"cpu_cpuset,omitempty"`
	// CPUUclamp 是 uclamp 单任务封顶的实际取值（如 "90%"）；空表示没设。
	// 它封的是 CPU capacity（核选择/频率），不是 CPU 时间配额。
	CPUUclamp string `json:"cpu_uclamp,omitempty"`
	// CPULimitNote 说明 CPU 限额整体没生效时的原因。
	CPULimitNote string `json:"cpu_limit_note,omitempty"`
}

// IsolationPath 返回进程隔离状态文件的位置。
func IsolationPath(name string) string { return filepath.Join(Dir(name), "isolation.json") }

// SaveIsolation 落盘实例的进程隔离状态。
func SaveIsolation(name string, iso *Isolation) error {
	b, err := json.Marshal(iso)
	if err != nil {
		return err
	}
	return os.WriteFile(IsolationPath(name), b, 0o644)
}

// LoadIsolation 读回实例的进程隔离状态。
//
// 文件不在或读不出来都返回 nil：老版本实例没有这个文件，
// 那是「没记录」，不是「记录了没起来」。
func LoadIsolation(name string) *Isolation {
	b, err := os.ReadFile(IsolationPath(name))
	if err != nil {
		return nil
	}
	var iso Isolation
	if err := json.Unmarshal(b, &iso); err != nil {
		return nil
	}
	return &iso
}

// SocketPath 返回实例内部 socket 路径，并检查 Linux 的路径长度限制。
func SocketPath(name, file string) (string, error) {
	p := filepath.Join(Dir(name), file)
	if len(p) > maxSocketPath {
		return "", i18n.Errorf("状态目录 %s 太长（%d 字符，上限 %d），请用 ABOX_HOME 指定更短的路径", "state directory %s is too long (%d chars, limit %d); set ABOX_HOME to a shorter path",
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

// ProgressLog 返回面向用户的启动/关闭阶段进度日志路径。
// 与排查用的 daemon.log/holder.log 分开，避免把技术日志倒进进度弹窗。
func ProgressLog(name string) string { return filepath.Join(Dir(name), "progress.log") }

// ResolvConf 返回隔离网络模式下给容器用的 resolv.conf。
func ResolvConf(name string) string { return filepath.Join(Dir(name), "resolv.conf") }

// ValidateName 检查运行别名是否合法。
func ValidateName(name string) error {
	if name == "" {
		return errors.New(i18n.T("必须用 -n 指定运行别名", "must specify a run alias with -n"))
	}
	if !nameRe.MatchString(name) {
		return i18n.Errorf("别名 %q 不合法：只允许字母、数字、. _ -，且以字母或数字开头，最长 32 字符", "alias %q is invalid: only letters, digits, . _ - are allowed, must start with a letter or digit, max 32 chars", name)
	}
	return nil
}

// EnsureHome 创建状态目录。
func EnsureHome() error {
	for _, d := range []string{Home(), InstancesDir()} {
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
var ErrNoInstance = errors.New(i18n.T("没有该实例", "no such instance"))

func Load(name string) (*Meta, error) {
	if err := ValidateName(name); err != nil {
		return nil, err
	}
	b, err := os.ReadFile(MetaPath(name))
	if errors.Is(err, os.ErrNotExist) {
		return nil, i18n.Errorf("%w：没有找到别名 %q 的实例（abox ps 查看已有实例）", "%w: no instance found with alias %q (see abox ps for existing instances)", ErrNoInstance, name)
	}
	if err != nil {
		return nil, err
	}
	m := &Meta{}
	if err := json.Unmarshal(b, m); err != nil {
		return nil, i18n.Errorf("解析 %s 失败: %w", "failed to parse %s: %w", MetaPath(name), err)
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

// UMLAlive 确认记录的 UML 守护进程还在这个别名上干活。
func (m *Meta) UMLAlive() bool { return CmdlineMatches(m.DaemonPid, "__uml", m.Name) }

// IsUML 报告实例是否运行在 User-Mode Linux 模式。
func (m *Meta) IsUML() bool { return m.Mode == ModeUML }

// ModeLabel 返回模式名，老实例（空）按类 chroot 处理。
func (m *Meta) ModeLabel() string {
	if m.IsUML() {
		return ModeUML
	}
	return ModeChroot
}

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
	return m.State == StateRunning && (m.DaemonAlive() || m.HolderAlive() || m.UMLAlive())
}

// Starting 判断实例是否还在启动过程中。
func (m *Meta) Starting() bool { return m.State == StateStarting && (m.DaemonAlive() || m.UMLAlive()) }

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

// Rootfs 返回容器的 chroot 根，就是那个 rootfs 目录。
//
// Mount 是启动时写下的落点，历史 meta 里可能为空，此时直接看 Image。
func (m *Meta) Rootfs() string {
	if m.Mount != "" {
		return m.Mount
	}
	return m.Image
}

// AndroidStorageRoot 是内部存储的真身；/sdcard 只是它的软链接。
const AndroidStorageRoot = "/storage/emulated/0"

// StorageGuest 是内部存储子目录在容器里的默认落点：选中的目录的**内容**直接挂在 /storage 下。
const StorageGuest = "/storage"

// ParseShare 解析一条 -s，支持 host 或 host:guest 两种写法。
//
// 没写容器内路径时不再一律「同路径」：内部存储下的目录挂成 /storage/emulated/0/Download
// 那种深路，用户在容器里每次都要敲全串，而且看起来像是整个 /storage/emulated/0 被共享了。
// 所以内部存储的子目录默认挂到 /storage，其余宿主路径仍保持同路径（PC 上的 e2e、
// 共享 /data 某处这类用法不受影响）。显式写了 :guest 就照用户的。
func ParseShare(spec string) (Share, error) {
	if spec == "" {
		return Share{}, errors.New(i18n.T("共享目录为空", "shared directory path is empty"))
	}
	host, guest, found := strings.Cut(spec, ":")
	if !filepath.IsAbs(host) {
		abs, err := filepath.Abs(host)
		if err != nil {
			return Share{}, err
		}
		host = abs
	}
	host = filepath.Clean(normalizeStorageHost(host))
	if !found || guest == "" {
		if isStorageSubdir(host) {
			guest = StorageGuest
		} else {
			guest = host
		}
	}
	if !filepath.IsAbs(guest) {
		return Share{}, i18n.Errorf("容器内路径必须是绝对路径：%s", "container path must be absolute: %s", guest)
	}
	return Share{Host: host, Guest: filepath.Clean(guest)}, nil
}

// ParseShares 解析整串 -s 并解决落点冲突。
//
// 两条都默认挂 /storage 时，第二条会盖在前一条上面（bind 是可以叠的），
// 结果就是「加了却没生效」这种最难查的现象。所以第二条自动挪到 /storage/<目录名>，
// 那个也被占了就直接报错而不是悄悄叠上去。
func ParseShares(specs []string) ([]Share, error) {
	var out []Share
	taken := map[string]bool{}
	for _, spec := range specs {
		sh, err := ParseShare(spec)
		if err != nil {
			return nil, err
		}
		explicit := strings.Contains(spec, ":")
		if !explicit && taken[sh.Guest] {
			if !strings.HasPrefix(sh.Guest, StorageGuest) {
				return nil, i18n.Errorf("容器内 %s 被两个共享目录同时占用：%s 与 %s", "container path %s is used by two shared directories: %s and %s",
					sh.Guest, out[len(out)-1].Host, sh.Host)
			}
			sh.Guest = StorageGuest + "/" + filepath.Base(sh.Host)
			if sh.Guest == StorageGuest || taken[sh.Guest] {
				return nil, i18n.Errorf("容器内 %s 已被别的共享目录占用：%s", "container path %s is already used by another shared directory: %s", sh.Guest, sh.Host)
			}
		}
		if taken[sh.Guest] {
			return nil, i18n.Errorf("容器内 %s 已被别的共享目录占用：%s", "container path %s is already used by another shared directory: %s", sh.Guest, sh.Host)
		}
		taken[sh.Guest] = true
		out = append(out, sh)
	}
	return out, nil
}

// normalizeStorageHost 把 /sdcard 归一到真身：同一个目录留两种写法，
// 默认落点的判断就会一边认出一边认不出。
func normalizeStorageHost(host string) string {
	switch {
	case host == "/sdcard":
		return AndroidStorageRoot
	case strings.HasPrefix(host, "/sdcard/"):
		return AndroidStorageRoot + strings.TrimPrefix(host, "/sdcard")
	default:
		return host
	}
}

// isStorageSubdir 判断是不是内部存储里的某个目录（整个根本身不算：
// 那是把全部内部存储递进一个 root 容器）。
func isStorageSubdir(host string) bool {
	return strings.HasPrefix(host, AndroidStorageRoot+"/")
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
