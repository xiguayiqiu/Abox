package daemon

import (
	"abox/internal/i18n"
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"abox/internal/inst"
	"abox/internal/mnt"
	"abox/internal/netcfg"
	"abox/internal/passwd"
	"abox/internal/audio"
	"abox/internal/unbuf"
	"abox/internal/wire"

	"golang.org/x/sys/unix"
)

// holderOpts 是 __holder 子命令的入参。
// resolveUser 把 -u 传进来的名字换成数字身份。
//
// 查的是 rootfs 里的 etc/passwd：holder 还在宿主这一侧，chroot 的是会话进程。
// 查不到就说明容器里没这个人——宁可启动失败并写清原因，也不要每个会话都
// 报一句「执行 /bin/sh 失败」。
func (h *holder) resolveUser() error {
	if h.user == "" || h.user == "root" {
		return nil
	}
	u, err := passwd.Lookup(h.rootfs, h.user)
	if err != nil {
		return i18n.Errorf("会话默认用户不可用: %w", "Session default user unavailable: %w", err)
	}
	h.acct = u
	i18n.Fprintf(os.Stderr, "abox holder(%s): 默认用户 %s uid=%d gid=%d\n", "abox holder(%s): default user %s uid=%d gid=%d\n", h.name, u.Name, u.UID, u.GID)
	return nil
}

type holderOpts struct {
	Name   string
	Rootfs string
	Sock   string
	Shell  string
	User   string
	Net    string
	Self   string
	Shares []inst.Share
	Init   initSpec
	// OpenDev 为真时把 Android 的 /dev 整棵绑定进容器；默认只建最小 /dev。
	OpenDev bool
	// CgroupBase 是 holder 自己所在的 cgroup（全局路径，相对 /sys/fs/cgroup）。
	// 由守护进程算好传进来：holder 在 cgroup 命名空间里读到的是相对路径，
	// 算不出全局路径，也就没法在它下面建退路组。
	CgroupBase string
}

// initSpec 是守护进程交给 holder 的自启意图。
//
// 三种模式而不是「一个布尔 + 一个列表」：`--exec` 是覆盖容器目录的显式入口，
// 而 `--no-init` 是容器里放坏了脚本时的逃生门，三者语义互斥，混在一个字段里迟早串味。
type initSpec struct {
	Mode string   `json:"mode"`
	Cmds []string `json:"cmds,omitempty"`
}

const (
	initModeDir  = "dir"  // 扫容器里的 /etc/abox.init.d
	initModeCmds = "cmds" // 只用 --exec 给的命令
	initModeOff  = "off"  // --no-init：什么都不起
)

// specMsg 是守护进程通过 stdin 交给 holder 的网络结果。
type specMsg struct {
	Resolv string `json:"resolv"`
}

// RunHolder 是 abox 在容器命名空间里的常驻会话进程（容器 PID 1）。
//
// holder 自己刻意不 chroot：chroot 由每个会话的 __entry 完成，
// 这样 holder 仍能访问宿主的 /dev/ptmx 与状态目录，
// 而它一旦退出，容器 PID namespace 里的所有进程都会被内核收掉。
func RunHolder(args []string) error {
	opts, err := parseHolderArgs(args)
	if err != nil {
		return err
	}
	h := &holder{
		name:     opts.Name,
		rootfs:   opts.Rootfs,
		sock:     opts.Sock,
		shell:    opts.Shell,
		user:     opts.User,
		net:      opts.Net,
		shares:   opts.Shares,
		self:     opts.Self,
		init:     opts.Init,
		openDev:  opts.OpenDev,
		cgBase:   opts.CgroupBase,
		sessions: make(map[string]*session),
		reaper:   newReaper(),
	}
	if h.self == "" {
		h.self = selfPath()
	}
	return h.serve()
}

type holder struct {
	name   string
	rootfs string
	sock   string
	shell  string
	user   string
	// acct 是 user 解析出来的容器账号；nil 就是 root（不改身份）。
	acct    *passwd.User
	net     string
	self    string
	shares  []inst.Share
	resolv  string
	init    initSpec
	openDev bool
	// 容器启动时按标准登录流程抓到的环境：/etc/environment + 登录 shell 的 profile/rc。
	// 非交互会话（exec、自启脚本）直接用它，等价于「在容器里登录一次再跑命令」。
	bootEnv  []string
	pamEnv   []string
	envShell string
	// audioWrapReady 表示 /run/asound/libasound.so.2 包装库已成功安装到本实例。
	// 只有为 true 时才给会话注入 LD_PRELOAD/LD_LIBRARY_PATH，避免未装 alsa-lib 的
	// rootfs 每条命令都报 "cannot be preloaded (cannot open shared object file)"。
	audioWrapReady bool
	// 资源限额与进程归组的落点（cgroup v2 memory / v1 cpuctl / cpuset），shutdown 时清理
	cgMemoryDir string
	cgCPUDir    string
	cgCPUSetDir string
	cgUclampDir string
	// cpuSetApplied / uclampApplied 是实际写进 cgroup 的 CPU 限额值。
	// 写进 isolation.json，CLI 与 App 都能直接看到限额到底生效没有。
	cpuSetApplied string
	uclampApplied string
	// cpuQuotaApplied 是生效的 CFS 时间配额（微秒）。
	cpuQuotaApplied int64
	// cgBase 是 holder 自己所在的 cgroup（全局路径，相对 /sys/fs/cgroup）。
	// 首选父目录建不了组时的退路：在它下面建组、迁入一定被允许。
	cgBase string
	// cgIdentity 是本实例 cgroup 的归属行；nil 表示 cgroup 不可用，进程隔离整体退让。
	cgIdentity *cgroupIdentity

	ln       net.Listener
	mu       sync.Mutex
	sessions map[string]*session
	reaper   *reaper
	closing  bool
	execSeq  int
}

// serve 读网络编排 → 准备文件系统 → 监听 socket → 循环接受会话请求。
func (h *holder) serve() error {
	i18n.Fprintf(os.Stderr, "abox holder(%s): 启动，rootfs=%s net=%s\n", "abox holder(%s): starting, rootfs=%s net=%s\n", h.name, h.rootfs, h.net)
	if err := h.resolveUser(); err != nil {
		return err
	}
	spec, err := readSpec(os.Stdin)
	if err != nil {
		return err
	}
	h.resolv = spec.Resolv
	if h.net == inst.NetNone {
		// 无网络模式：新 netns 里只有 lo，起起来让 127.0.0.1 可用。
		if err := netcfg.BringUpLoop(); err != nil {
			return err
		}
	}
	if err := h.prepareFS(); err != nil {
		return i18n.Errorf("准备容器文件系统失败: %w", "Failed to prepare container filesystem: %w", err)
	}
	// 先限额/归组，再交给会话入口做 seccomp：后面的登录环境抓取与所有会话都继承这些约束。
	progress(h.name, "正在配置 cgroup 与进程隔离", "Configuring cgroups and process guard")
	h.setupCgroups()
	h.hardenHolder()
	// 用真实 user_notif 探针确认内核支持 CONTINUE；不通过就清掉 cgIdentity
	h.prepareProcessGuard()
	// 标准 Linux 的登录环境在 init/PAM 之后才成立；这里没有 init，就在容器就绪后
	// 用登录 shell 抓一次，供 exec 与自启使用。抓不到只记日志，不影响启动。
	progress(h.name, "正在加载登录环境", "Loading login environment")
	h.loadBootEnv()
	if err := os.Remove(h.sock); err != nil && !errors.Is(err, os.ErrNotExist) {
		return i18n.Errorf("清理旧会话 socket %s: %w", "Failed to clean old session socket %s: %w", h.sock, err)
	}
	i18n.Fprintf(os.Stderr, "abox holder(%s): 文件系统与网络就绪，开始监听\n", "abox holder(%s): filesystem and network ready, listening\n", h.name)
	progress(h.name, "正在建立会话监听", "Starting session listener")
	ln, err := net.Listen("unix", h.sock)
	if err != nil {
		return i18n.Errorf("监听 %s 失败: %w", "Failed to listen on %s: %w", h.sock, err)
	}
	h.ln = ln
	_ = os.Chmod(h.sock, 0o660)

	go h.reaper.run()
	h.watchSignals()
	h.notifyReady()
	progress(h.name, "正在执行自启服务", "Running init scripts")
	h.startInit()

	for {
		c, err := ln.Accept()
		if err != nil {
			h.mu.Lock()
			closing := h.closing
			h.mu.Unlock()
			if closing {
				return nil
			}
			return err
		}
		go h.handleConn(wire.NewConn(c))
	}
}

func (h *holder) watchSignals() {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, unix.SIGTERM, unix.SIGINT, unix.SIGHUP)
	go func() {
		sig := <-ch
		h.shutdown(i18n.Sprintf("收到 %s", "Received %s", sig))
	}()
}

// readSpec 读守护进程写来的那一行 JSON。
func readSpec(r io.Reader) (specMsg, error) {
	line, err := bufio.NewReader(r).ReadString('\n')
	if err != nil {
		return specMsg{}, i18n.Errorf("读取网络编排失败: %w", "Failed to read network orchestration: %w", err)
	}
	var spec specMsg
	if err := json.Unmarshal([]byte(line), &spec); err != nil {
		return specMsg{}, i18n.Errorf("解析网络编排失败: %w", "Failed to parse network orchestration: %w", err)
	}
	return spec, nil
}

// prepareFS 在新的 mount namespace 里准备 chroot 所需的最小挂载集合。
func (h *holder) prepareFS() error {
	progress(h.name, "正在挂载容器文件系统", "Mounting container filesystem")
	// 先切断传播，容器内的挂载不会漏回 Android 侧。
	if err := mnt.MakePrivate("/"); err != nil {
		return i18n.Errorf("隔离挂载传播: %w", "Isolate mount propagation: %w", err)
	}
	for _, d := range []string{"dev", "proc", "sys", "tmp", "run", "etc", "var"} {
		if err := mnt.EnsureDir(filepath.Join(h.rootfs, d), 0o755); err != nil {
			return i18n.Errorf("创建容器目录 %s: %w", "Failed to create container directory %s: %w", d, err)
		}
	}
	if h.openDev {
		progress(h.name, "正在挂载 /dev（连接 Android 设备）", "Mounting /dev (Android devices)")
		// --open-dev：硬件连接打开，把 Android 的 /dev 整棵借进容器。
		// 发行版里没有 Android 的 loop/dm 设备，蓝牙/USB/Wi-Fi 也都在宿主 /dev 下。
		if err := mnt.Bind("/dev", filepath.Join(h.rootfs, "dev"), true); err != nil {
			return err
		}
		if err := mnt.EnsureDir(filepath.Join(h.rootfs, "dev/pts"), 0o755); err != nil {
			return i18n.Errorf("创建容器目录 dev/pts: %w", "Failed to create container directory dev/pts: %w", err)
		}
		if err := mnt.EnsureDir(filepath.Join(h.rootfs, "dev/shm"), 0o755); err != nil {
			return i18n.Errorf("创建容器目录 dev/shm: %w", "Failed to create container directory dev/shm: %w", err)
		}
	} else {
		progress(h.name, "正在挂载 /dev（最小设备集）", "Mounting /dev (minimal device set)")
		if err := h.mountMinimalDev(); err != nil {
			return err
		}
	}
	if err := mnt.Mount("devpts", filepath.Join(h.rootfs, "dev/pts"), "devpts", 0,
		"mode=620,ptmxmode=0666,newinstance"); err != nil {
		return err
	}
	// nosuid/nodev/noexec 属于 VFS 通用 flag，必须走 flags 参数而不是 data 字符串。
	if err := mnt.Mount("tmpfs", filepath.Join(h.rootfs, "dev/shm"), "tmpfs",
		uintptr(unix.MS_NOSUID|unix.MS_NODEV), ""); err != nil {
		return err
	}
	progress(h.name, "正在挂载 /proc、/sys", "Mounting /proc and /sys")
	if err := mnt.Mount("proc", filepath.Join(h.rootfs, "proc"), "proc", 0, ""); err != nil {
		return err
	}
	if err := mnt.Mount("sysfs", filepath.Join(h.rootfs, "sys"), "sysfs",
		uintptr(unix.MS_NOSUID|unix.MS_NODEV|unix.MS_NOEXEC), ""); err != nil {
		return err
	}
	progress(h.name, "正在挂载 /tmp、/run", "Mounting /tmp and /run")
	for _, d := range []string{"tmp", "run"} {
		if err := mnt.Mount("tmpfs", filepath.Join(h.rootfs, d), "tmpfs", 0, "mode=1777"); err != nil {
			return err
		}
	}
	for _, s := range h.shares {
		progress(h.name, "正在挂载共享目录 %s", "Mounting shared directory %s", s.Host)
		if err := h.bindShare(s); err != nil {
			return err
		}
	}
	if h.net == inst.NetShared {
		progress(h.name, "正在配置 DNS", "Configuring DNS")
	}
	// 交互提示符无缓冲 shim 落到 /run（tmpfs），不污染 rootfs；见 internal/unbuf。
	if _, err := unbuf.Install(filepath.Join(h.rootfs, "run")); err != nil {
		i18n.Fprintf(os.Stderr, "abox holder(%s): 安装 stdout 无缓冲 shim 失败，交互提示可能延迟: %v\n", "abox holder(%s): failed to install stdout unbuffered shim: %v\n", h.name, err)
	}
	// ALSA 音频转发包装库同样落到 /run/asound（tmpfs），并 bind 到系统库目录，
	// 让容器内 ffmpeg/mpv/vlc 等的声音经 App AudioTrack 输出。
	wrap, wrapReal, sysLib, err := audio.InstallWrap(h.rootfs)
	if err != nil {
		i18n.Fprintf(os.Stderr, "abox holder(%s): 安装 libasound 包装库失败，VLC 可能无声: %v\n", "abox holder(%s): failed to install libasound wrapper: %v\n", h.name, err)
	} else if wrap != "" {
		// 包装库确实落到 /run/asound，才允许会话预加载它（见 baseEnv）。
		h.audioWrapReady = true
		// VLC 的 ALSA 模块按句柄 dlopen libasound.so.2，绕过 LD_PRELOAD 与
		// LD_LIBRARY_PATH（进程中可能已加载系统库）。把包装库与真实库副本 bind
		// 到系统库目录，保证任何打开方式都命中带实时节拍的包装库，且不动用户 rootfs。
		dir := filepath.Dir(sysLib)
		if err := mnt.BindFile(wrapReal, filepath.Join(dir, "libasound-r.so")); err != nil {
			i18n.Fprintf(os.Stderr, "abox holder(%s): 绑定真实 libasound 失败: %v\n", "abox holder(%s): failed to bind real libasound: %v\n", h.name, err)
		}
		if err := mnt.BindFile(wrap, sysLib); err != nil {
			i18n.Fprintf(os.Stderr, "abox holder(%s): 绑定 libasound 包装库失败: %v\n", "abox holder(%s): failed to bind libasound wrapper: %v\n", h.name, err)
		}
	}
	// bash 的启动脚本放 /run（刚挂上的 tmpfs）：交互 bash 用它一次读全 profile 与 ~/.bashrc。
	if err := writeBashStartup(filepath.Join(h.rootfs, "run")); err != nil {
		i18n.Fprintf(os.Stderr, "abox holder(%s): 写入 bash 启动文件失败，交互 bash 退回仅登录配置: %v\n", "abox holder(%s): failed to write bash startup files, interactive bash falls back to login config only: %v\n", h.name, err)
	}
	return h.writeResolv()
}

// minimalDevNode 是默认（未开 --open-dev）时容器 /dev 里提供的标准字符设备。
type minimalDevNode struct {
	name         string
	major, minor uint32
	mode         uint32
}

// minimalDevNodes 是默认最小 /dev：只够发行版与常见程序跑起来（stdin/stdout、
// 终端、随机数），不包含任何块设备、loop/dm、bus/usb 或 Android 专有节点。
var minimalDevNodes = []minimalDevNode{
	{"null", 1, 3, 0o666},
	{"zero", 1, 5, 0o666},
	{"full", 1, 7, 0o666},
	{"random", 1, 8, 0o666},
	{"urandom", 1, 9, 0o666},
	{"tty", 5, 0, 0o666},
	{"console", 5, 1, 0o600},
}

// mountMinimalDev 在容器 /dev 上挂一份独立的 tmpfs 并填上最小设备集。
//
// 不绑定 Android 的 /dev 是默认隔离的一部分：容器内即使拿到 root，也看不到
// Android 的块设备、loop/dm、USB/蓝牙等设备节点，避免误操作直刷分区或接管硬件。
// 需要这些设备时由 --open-dev（App 里的硬件连接开关）显式打开。
func (h *holder) mountMinimalDev() error {
	devDir := filepath.Join(h.rootfs, "dev")
	// 先挂 tmpfs 盖住 rootfs 里可能残留的 /dev 内容，容器退出时随挂载树一起卸掉。
	if err := mnt.Mount("tmpfs", devDir, "tmpfs", uintptr(unix.MS_NOSUID), "mode=755"); err != nil {
		return i18n.Errorf("挂载容器 /dev: %w", "Failed to mount container /dev: %w", err)
	}
	for _, d := range []string{"pts", "shm"} {
		if err := mnt.EnsureDir(filepath.Join(devDir, d), 0o755); err != nil {
			return i18n.Errorf("创建容器目录 dev/%s: %w", "Failed to create container directory dev/%s: %w", d, err)
		}
	}
	for _, n := range minimalDevNodes {
		target := filepath.Join(devDir, n.name)
		err := unix.Mknod(target, unix.S_IFCHR|n.mode, int(unix.Mkdev(n.major, n.minor)))
		if err != nil {
			// 某些 ROM 的 SELinux 策略会拦住 mknod：退回到绑定宿主同名的单个设备节点。
			// 绑单节点不暴露 Android /dev 目录里的其它设备，效果等同。
			if berr := mnt.BindFile(filepath.Join("/dev", n.name), target); berr != nil {
				return i18n.Errorf("创建容器设备 /dev/%s 失败: %v（回退绑定宿主节点也失败: %w）", "Failed to create container device /dev/%s: %v (fallback bind of host node also failed: %w)",
					n.name, err, berr)
			}
			continue
		}
		// mknod 受 umask 影响，权限位显式补一次，保证 /dev/null 等对普通用户可读写。
		if err := os.Chmod(target, os.FileMode(n.mode)); err != nil {
			return i18n.Errorf("设置容器设备 /dev/%s 权限: %w", "Failed to set permissions on container device /dev/%s: %w", n.name, err)
		}
	}
	// /dev/ptmx 指向新 devpts 实例自带的 pts/ptmx，容器内开终端才落在自己的实例上。
	if err := os.Symlink("pts/ptmx", filepath.Join(devDir, "ptmx")); err != nil {
		return i18n.Errorf("创建容器 /dev/ptmx: %w", "Failed to create container /dev/ptmx: %w", err)
	}
	for name, target := range map[string]string{
		"fd":     "/proc/self/fd",
		"stdin":  "/proc/self/fd/0",
		"stdout": "/proc/self/fd/1",
		"stderr": "/proc/self/fd/2",
	} {
		if err := os.Symlink(target, filepath.Join(devDir, name)); err != nil {
			return i18n.Errorf("创建容器 /dev/%s: %w", "Failed to create container /dev/%s: %w", name, err)
		}
	}
	return nil
}

// bindShare 把 Android 目录共享进容器，容器侧路径不存在时创建。
func (h *holder) bindShare(s inst.Share) error {
	if _, err := os.Stat(s.Host); err != nil {
		return i18n.Errorf("共享目录 %s 不可用: %w", "Shared directory %s unavailable: %w", s.Host, err)
	}
	return mnt.Bind(s.Host, filepath.Join(h.rootfs, filepath.Clean("/"+s.Guest)), true)
}

// writeResolv 给容器写 DNS 配置。
//
// 只在共享 Android 网络时生效：容器里那份 resolv.conf 没有可用 nameserver 才补，
// 用户自己配好的不动。写的是 bind 进来的实例目录文件，
// 停止实例后发行版自己的配置原样回来。
//
// Debian/Ubuntu 的 rootfs 里这份是 systemd-resolved 的软链（→ /run/systemd/resolve/stub-resolv.conf），
// 而容器里 /run 是新挂的 tmpfs、也没有 resolved 在跑，链过去就是死链：bind 和写都会 ENOENT，
// holder 在就绪握手前退出，界面上只剩一句「等待容器就绪失败: EOF」。
// 所以死链先删掉换成普通文件；链的目标真存在就不动它。
// 最后仍然写不进去就当非致命——为 DNS 杀掉整个实例是放大故障，
// 容器照旧能跑，只是解析不了域名；原因写进 holder 日志，abox doctor 也会报。
func (h *holder) writeResolv() error {
	if h.resolv == "" {
		return nil
	}
	target := filepath.Join(h.rootfs, "etc/resolv.conf")
	if netcfg.HasNameserver(target) {
		return nil
	}
	if err := unlinkDangling(target); err != nil {
		i18n.Fprintf(os.Stderr, "abox holder(%s): 处理 %s 的软链失败: %v\n", "abox holder(%s): failed to handle symlink %s: %v\n", h.name, target, err)
	}
	path := filepath.Join(filepath.Dir(h.sock), "resolv.conf")
	if err := os.WriteFile(path, []byte(h.resolv), 0o644); err != nil {
		// 连实例目录都写不了就不是「发行版自己的配置难搞」，是真出问题，保持致命
		return i18n.Errorf("写实例 resolv.conf: %w", "Failed to write instance resolv.conf: %w", err)
	}
	if err := mnt.BindFile(path, target); err == nil {
		return nil
	}
	if err := os.WriteFile(target, []byte(h.resolv), 0o644); err != nil {
		i18n.Fprintf(os.Stderr, "abox holder(%s): 容器 DNS 没补上(%v)；实例继续启动，", "abox holder(%s): container DNS not added (%v); instance continues starting,"+
			i18n.T("容器里会解析不了域名，可用 --dns 指定或设 ABOX_DNS\n", "domain names will not resolve in the container; specify --dns or set ABOX_DNS\n"), h.name, err)
	}
	return nil
}

// unlinkDangling 删掉指向不存在位置的软链；普通文件和能解析到的软链都不碰。
func unlinkDangling(p string) error {
	st, err := os.Lstat(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if st.Mode()&os.ModeSymlink == 0 {
		return nil
	}
	if _, err := os.Stat(p); err == nil {
		return nil
	}
	return os.Remove(p)
}

// handleConn 处理一个客户端连接。
func (h *holder) handleConn(c *wire.Conn) {
	defer c.Close()
	req, err := c.ReadRequest()
	if err != nil {
		_ = c.WriteEvent(wire.Event{Kind: wire.KindError, Message: err.Error()})
		return
	}
	switch req.Op {
	case wire.OpExec:
		h.opExec(c, req)
	case wire.OpShell:
		h.opShell(c, req)
	case wire.OpList:
		h.opList(c)
	case wire.OpKill:
		h.opKill(c, req)
	case wire.OpResize:
		h.opResize(c, req)
	case wire.OpStatus:
		h.opStatus(c)
	case "shutdown":
		_ = c.WriteEvent(wire.Event{Kind: wire.KindOK})
		go func() { sleepMs(80); h.shutdown(i18n.T("收到 shutdown 请求", "Received shutdown request")) }()
	default:
		_ = c.WriteEvent(wire.Event{Kind: wire.KindError, Message: i18n.T("未知操作 ", "Unknown operation ") + req.Op})
	}
}

func (h *holder) opExec(c *wire.Conn, req wire.Request) {
	if len(req.Argv) == 0 {
		_ = c.WriteEvent(wire.Event{Kind: wire.KindError, Message: i18n.T("exec 需要至少一条命令", "exec needs at least one command")})
		return
	}
	id := req.Session
	if id == "" {
		h.mu.Lock()
		h.execSeq++
		id = "exec-" + strconv.Itoa(h.execSeq)
		h.mu.Unlock()
	}
	s, err := h.newSession(sessionSpec{ID: id, Argv: req.Argv, Cwd: req.Cwd, Env: req.Env,
		EnvFallback: req.EnvFallback, User: req.User,
		Tty: req.Tty, Cols: req.Cols, Rows: req.Rows, Term: req.Term, LoginEnv: true})
	if err != nil {
		_ = c.WriteEvent(wire.Event{Kind: wire.KindError, Message: err.Error()})
		return
	}
	_ = c.WriteEvent(wire.Event{Kind: wire.KindStarted, Session: s.id, Pid: s.pid})
	s.addClient(c)
	// 阻塞在这里，连接才不会被 handleConn 的 defer 提前关掉。
	s.pumpClientInput(c)
}

// opShell 建立或复用一个交互式会话：会话号相同就接回去并回放历史。
func (h *holder) opShell(c *wire.Conn, req wire.Request) {
	id := req.Session
	if id == "" {
		id = "1"
	}
	// 指定账号（-u）的会话不复用已有进程：接回一个身份对不上的会话不是用户要的，
	// 尤其 enter 默认会话 0 通常是实例默认用户的。一律新建独立会话号，
	// 既不影响「enter 回到默认用户」的语义，也不会覆盖正在跑的其他会话。
	if req.User != "" {
		h.mu.Lock()
		h.execSeq++
		n := h.execSeq
		h.mu.Unlock()
		id = "u-" + strconv.Itoa(n)
	}
	s := h.session(id)
	// 进程已经没了但没人报退出（SIGCHLD 那条路没走到）时，绝不能 attach 上去：
	// 那正是「Ctrl+D 之后终端废掉」的形态——界面连着一具尸体，怎么敲都没回显。
	if s != nil && s.finished() {
		h.dropSession(id)
		s = nil
	} else if s != nil && s.processGone() {
		s.abandon()
		s = nil
	}
	if s != nil {
		_ = c.WriteEvent(wire.Event{Kind: wire.KindAttached, Session: s.id, Pid: s.pid,
			Replay: s.buffered()})
		s.addClient(c)
		s.pumpClientInput(c)
		return
	}
	created, err := h.newSession(sessionSpec{ID: id, Argv: h.shellArgv(req.Shell, req.User), Cwd: req.Cwd,
		Env: req.Env, EnvFallback: req.EnvFallback, User: req.User,
		Tty: true, Cols: req.Cols, Rows: req.Rows, Term: req.Term, Persist: true})
	if err != nil {
		_ = c.WriteEvent(wire.Event{Kind: wire.KindError, Message: err.Error()})
		return
	}
	_ = c.WriteEvent(wire.Event{Kind: wire.KindStarted, Session: created.id, Pid: created.pid})
	created.addClient(c)
	created.pumpClientInput(c)
}

func (h *holder) opList(c *wire.Conn) {
	// 先把「进程已经没了但没人报退出」的会话清掉再列：否则列表把尸体报成活会话，
	// 界面就会一直显示一个再也接不回去的会话号。
	for _, s := range h.sessionsSnapshot() {
		if !s.finished() && s.processGone() {
			s.abandon()
		}
	}
	items := make([]wire.SessionInfo, 0)
	for _, s := range h.sessionsSnapshot() {
		items = append(items, s.info())
	}
	data, _ := json.Marshal(items)
	_ = c.WriteEvent(wire.Event{Kind: wire.KindData, Message: "sessions", Data: data})
}

// sessionsSnapshot 拷一份会话指针：巡检要调 abandon，不能持着 h.sessions 的锁做。
func (h *holder) sessionsSnapshot() []*session {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]*session, 0, len(h.sessions))
	for _, s := range h.sessions {
		out = append(out, s)
	}
	return out
}

func (h *holder) opKill(c *wire.Conn, req wire.Request) {
	s := h.session(req.Session)
	if s == nil {
		_ = c.WriteEvent(wire.Event{Kind: wire.KindError, Message: i18n.T("会话 ", "Session ") + req.Session + i18n.T(" 不存在", " does not exist")})
		return
	}
	// 先按「把终端关掉」发 SIGHUP：交互式 shell 会忽略 SIGTERM（防止被误杀），
	// 拿 SIGTERM 结束会话只会得到一个还在的会话号。撑 1.5s 不走就 SIGKILL。
	if !req.Force {
		s.kill(unix.SIGHUP)
		for i := 0; i < 15 && !s.processGone() && !s.finished(); i++ {
			sleepMs(100)
		}
	}
	s.kill(unix.SIGKILL)
	for i := 0; i < 5 && !s.processGone() && !s.finished(); i++ {
		sleepMs(100)
	}
	if !s.processGone() && !s.finished() {
		_ = c.WriteEvent(wire.Event{Kind: wire.KindError,
			Message: i18n.T("会话 ", "Session ") + s.id + i18n.T(" 收到 SIGKILL 后仍在（进程多半卡在不可中断状态），", " still exists after SIGKILL (process likely stuck in uninterruptible state),") +
				i18n.T("要清干净只能 abox stop -n ", " the only way to clear it is abox stop -n ") + h.name + " --force"})
		return
	}
	_ = c.WriteEvent(wire.Event{Kind: wire.KindOK, Session: s.id})
}

// opResize 改一个已存在会话的窗口大小：holder 对它持有的 PTY 发 TIOCSWINSZ，
// 内核随即给前台进程组发 SIGWINCH，vim 这类程序自己重画。
//
// 会话号不存在必须报错，不能静默成功：App 在会话已经退出后仍可能发来一次 resize，
// 回一句 OK 会让它以为尺寸已经同步好，之后每一行错位都会被算到渲染层头上。
func (h *holder) opResize(c *wire.Conn, req wire.Request) {
	id := req.Session
	if id == "" {
		id = "1" // 与 opShell 的缺省会话号一致
	}
	s := h.session(id)
	if s == nil || s.finished() {
		_ = c.WriteEvent(wire.Event{Kind: wire.KindError,
			Message: i18n.T("会话 ", "Session ") + id + i18n.T(" 不存在（abox sessions -n ", " does not exist (see abox sessions -n ") + h.name + i18n.T(" 看现有会话）", " for existing sessions)")})
		return
	}
	if err := s.resize(req.Cols, req.Rows); err != nil {
		_ = c.WriteEvent(wire.Event{Kind: wire.KindError, Message: err.Error()})
		return
	}
	_ = c.WriteEvent(wire.Event{Kind: wire.KindOK, Session: id})
}

func (h *holder) opStatus(c *wire.Conn) {
	h.mu.Lock()
	n := len(h.sessions)
	h.mu.Unlock()
	st := struct {
		Name     string `json:"name"`
		Pid      int    `json:"pid"`
		Net      string `json:"net"`
		Rootfs   string `json:"rootfs"`
		Sessions int    `json:"sessions"`
	}{Name: h.name, Pid: os.Getpid(), Net: h.net, Rootfs: h.rootfs, Sessions: n}
	data, _ := json.Marshal(st)
	_ = c.WriteEvent(wire.Event{Kind: wire.KindData, Message: "holder", Data: data})
}

func (h *holder) session(id string) *session {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.sessions[id]
}

func (h *holder) dropSession(id string) {
	h.mu.Lock()
	delete(h.sessions, id)
	h.mu.Unlock()
}

// shutdown 结束所有会话并退出；容器 PID namespace 会随之解体。
func (h *holder) shutdown(reason string) {
	h.mu.Lock()
	if h.closing {
		h.mu.Unlock()
		return
	}
	h.closing = true
	list := make([]*session, 0, len(h.sessions))
	for _, s := range h.sessions {
		list = append(list, s)
	}
	h.mu.Unlock()

	i18n.Fprintf(os.Stderr, "abox holder(%s) 退出：%s\n", "abox holder(%s) exited: %s\n", h.name, reason)
	progress(h.name, "正在停止容器会话进程", "Stopping container session processes")
	for _, s := range list {
		s.kill(unix.SIGTERM)
	}
	_ = h.ln.Close()
	sleepMs(200)
	for _, s := range list {
		s.kill(unix.SIGKILL)
	}
	sleepMs(100)
	progress(h.name, "正在清理 cgroup", "Cleaning up cgroups")
	h.cleanupCgroups()
	progress(h.name, "正在卸载容器文件系统", "Unmounting container filesystem")
	_ = mnt.UnmountTree(h.rootfs)
	_ = os.Remove(h.sock)
	unix.Exit(0)
}

// notifyReady 通过 fd 3 告诉守护进程容器已可用，并带上 mount namespace id。
//
// ns id 让守护进程在 holder 退出后仍能找出残留在容器挂载空间里的进程：
// 没有 PID namespace 时，会话进程比 holder 活得久是常态。
func (h *holder) notifyReady() {
	f := os.NewFile(3, "abox-ready")
	if f == nil {
		return
	}
	ns, _ := os.Readlink("/proc/self/ns/mnt")
	_, _ = io.WriteString(f, "READY "+ns+"\n")
	_ = f.Close()
}

// selfPath 返回当前可执行文件路径，供 fork 出下一个角色的进程使用。
//
// 用 cp 原地覆盖二进制（adb push 之后常见）会让 /proc/self/exe 变成
// 「/path/abox (deleted)」——那个字符串没法 exec，而同名文件其实已经在原位，
// 所以要去掉后缀再确认存在，否则 holder 会以 ENOENT 起不来。
func selfPath() string {
	if p, err := os.Readlink("/proc/self/exe"); err == nil {
		if trimmed, had := strings.CutSuffix(p, " (deleted)"); had {
			if _, serr := os.Stat(trimmed); serr == nil {
				return trimmed
			}
		} else if _, serr := os.Stat(p); serr == nil {
			return p
		}
	}
	if p, err := os.Executable(); err == nil {
		return p
	}
	// /proc 与 os.Executable 都读不到时的兜底：按状态目录猜一个（App 快速安装的位置）。
	return filepath.Join(inst.Home(), "bin", "abox")
}

func parseHolderArgs(args []string) (holderOpts, error) {
	o := holderOpts{}
	for i := 0; i < len(args); i++ {
		a, val, ok := splitFlag(args, i)
		if !ok {
			continue
		}
		i++
		switch a {
		case "--name":
			o.Name = val
		case "--rootfs":
			o.Rootfs = val
		case "--sock":
			o.Sock = val
		case "--shell":
			o.Shell = val
		case "--user":
			o.User = val
		case "--net":
			o.Net = val
		case "--shares":
			if err := json.Unmarshal([]byte(val), &o.Shares); err != nil {
				return o, i18n.Errorf("解析共享目录失败: %w", "Failed to parse shared directories: %w", err)
			}
		case "--self":
			o.Self = val
		case "--init":
			if err := json.Unmarshal([]byte(val), &o.Init); err != nil {
				return o, i18n.Errorf("解析自启配置失败: %w", "Failed to parse init config: %w", err)
			}
		case "--cgroup-base":
			o.CgroupBase = val
		case "--open-dev":
			b, err := strconv.ParseBool(val)
			if err != nil {
				return o, i18n.Errorf("解析 --open-dev 失败: %w", "Failed to parse --open-dev: %w", err)
			}
			o.OpenDev = b
		}
	}
	if o.Rootfs == "" || o.Sock == "" {
		return o, errors.New(i18n.T("__holder 需要 --rootfs 与 --sock", "__holder requires --rootfs and --sock"))
	}
	if o.Init.Mode == "" {
		// 旧守护进程不会传 --init：默认按容器目录走
		o.Init.Mode = initModeDir
	}
	return o, nil
}

// splitFlag 取出 --name value 形式的参数值。
func splitFlag(args []string, i int) (name, val string, ok bool) {
	if !strings.HasPrefix(args[i], "--") {
		return "", "", false
	}
	if n, v, has := strings.Cut(args[i], "="); has {
		return n, v, true
	}
	if i+1 >= len(args) {
		return "", "", false
	}
	return args[i], args[i+1], true
}

// existsInRootfs 判断容器内某个绝对路径是否存在。
//
// 指向容器内绝对路径的符号链接（Alpine 的 /bin/sh -> /bin/busybox）在宿主上 stat
// 会解析到宿主根目录，所以悬空链接也要算存在。
func existsInRootfs(rootfs, p string) bool {
	full := filepath.Join(rootfs, filepath.Clean("/"+p))
	if _, err := os.Stat(full); err == nil {
		return true
	}
	_, err := os.Lstat(full)
	return err == nil
}

// initLogDir 是本次实例的自启日志目录：socket 就在实例目录里，从它反推最稳。
func (h *holder) initLogDir() string {
	return filepath.Join(filepath.Dir(h.sock), "init")
}

// pickInitScripts 列出容器自启目录里要跑的东西，按文件名升序。
//
// 返回的第二个值是「被跳过的项与原因」，全部写进 holder 日志：一个脚本没跑起来
// 却查不到为什么，是自启功能最容易让人放弃的地方。
// 目录不存在不算错——绝大多数容器根本不会放东西进去。
func pickInitScripts(rootfs string) (run []string, skipped []string) {
	dir := filepath.Join(rootfs, inst.InitDirInContainer)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil
	}
	for _, e := range entries {
		name := e.Name()
		rel := inst.InitDirInContainer + "/" + name
		switch {
		case e.IsDir():
			// 子目录是给人分组用的（我们不递归），当异常报只会刷屏
			continue
		case strings.HasPrefix(name, "."):
			continue // 编辑器留下的 .swp/.orig 之类，不值得单独解释
		case strings.HasSuffix(name, ".disabled"), strings.HasSuffix(name, "~"):
			skipped = append(skipped, rel+i18n.T(" 已停用（后缀 .disabled / ~）", " disabled (suffix .disabled / ~)"))
			continue
		}
		// 符号链接要跟到目标：rc.d 那套「启用=建软链」的做法在这里照样能用。
		st, serr := os.Stat(filepath.Join(rootfs, rel))
		if serr != nil || st.IsDir() {
			skipped = append(skipped, rel+i18n.T(" 指向不存在或是目录", " points to a non-existent path or is a directory"))
			continue
		}
		if st.Mode()&0o111 == 0 {
			skipped = append(skipped, rel+i18n.T(" 没有可执行位（chmod +x ", " lacks executable bit (chmod +x ")+rel+i18n.T("）", ")"))
			continue
		}
		run = append(run, rel)
	}
	return run, skipped
}

// startInit 在容器就绪后把自启项各起成一个分离会话。
//
// 只负责「起一次」，不负责「挂了就再拉起来」：重启策略、依赖顺序、日志轮转是
// runit / s6 那类监督器的活，用户在容器目录里放一个 `exec runsvdir -P /etc/sv`
// 就全有了。ABox 多做一套期望态只会多出第二个要 debug 的监督器。
func (h *holder) startInit() {
	if h.init.Mode == initModeOff {
		i18n.Fprintf(os.Stderr, "abox holder(%s): 已按 --no-init 跳过自启\n", "abox holder(%s): init skipped by --no-init\n", h.name)
		return
	}
	var items []initItem
	switch h.init.Mode {
	case initModeCmds:
		for _, c := range h.init.Cmds {
			items = append(items, initItem{Label: "exec", Argv: []string{"/bin/sh", "-c", c}, Show: c})
		}
	default:
		run, skipped := pickInitScripts(h.rootfs)
		for _, rel := range skipped {
			i18n.Fprintf(os.Stderr, "abox holder(%s): 自启跳过 %s\n", "abox holder(%s): init skipped %s\n", h.name, rel)
		}
		for _, rel := range run {
			items = append(items, initItem{
				Label: filepath.Base(rel), Argv: []string{rel}, Show: rel,
			})
		}
	}
	if len(items) == 0 {
		return
	}
	if len(items) > inst.MaxInitEntries {
		i18n.Fprintf(os.Stderr, "abox holder(%s): 自启条目 %d 个，只起前 %d 个\n", "abox holder(%s): %d init entries, only starting the first %d\n",
			h.name, len(items), inst.MaxInitEntries)
		items = items[:inst.MaxInitEntries]
	}
	logDir := h.initLogDir()
	for i, it := range items {
		n := i + 1
		log := filepath.Join(logDir, fmt.Sprintf("%d-%s.log", n, sanitizeLogPart(it.Label)))
		s, err := h.newSession(sessionSpec{
			ID:       fmt.Sprintf("init-%d", n),
			Argv:     it.Argv,
			Persist:  true,
			LogFile:  log,
			LoginEnv: true,
		})
		if err != nil {
			i18n.Fprintf(os.Stderr, "abox holder(%s): 自启 %d) %s 起不来: %v\n", "abox holder(%s): init %d) %s failed to start: %v\n", h.name, n, it.Show, err)
			continue
		}
		i18n.Fprintf(os.Stderr, "abox holder(%s): 自启 %d) %s -> pid=%d 日志 %s\n", "abox holder(%s): init %d) %s -> pid=%d log %s\n",
			h.name, n, it.Show, s.pid, log)
	}
}

// initItem 是一条自启记录：容器目录里的脚本，或 --exec 给出的一行命令。
type initItem struct {
	Label string
	Argv  []string
	Show  string
}

// sanitizeLogPart 把日志文件名里的字符收进安全集：别名与脚本名不该能逃出目录。
func sanitizeLogPart(s string) string {
	out := make([]rune, 0, len(s))
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			out = append(out, r)
		default:
			out = append(out, '_')
		}
	}
	if len(out) > 40 {
		out = out[:40]
	}
	if len(out) == 0 {
		return "init"
	}
	return string(out)
}
