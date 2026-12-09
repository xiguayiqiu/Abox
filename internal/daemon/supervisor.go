package daemon

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"abox/internal/img"
	"abox/internal/inst"
	"abox/internal/loopdev"
	"abox/internal/mnt"
	"abox/internal/netcfg"
	"abox/internal/wire"

	"golang.org/x/sys/unix"
)

// holderWaitTime 是等待容器就绪的上限：首次挂载 ext4 + 网络编排可能较慢。
const holderWaitTime = 60 * time.Second

// Spawn 以脱离终端的方式启动实例守护进程，父进程立即返回。
func Spawn(m *inst.Meta) error {
	self := selfPath()
	logf, err := os.OpenFile(inst.DaemonLog(m.Name), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	cmd := exec.Command(self, "__daemon", "--name", m.Name)
	cmd.Stdout = logf
	cmd.Stderr = logf
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		logf.Close()
		return fmt.Errorf("启动守护进程失败: %w", err)
	}
	m.DaemonPid = cmd.Process.Pid
	cmd.Process.Release()
	_ = logf.Close()
	return m.Save()
}

// StartAndWait 启动实例并等到就绪，失败时把日志尾巴带回来便于排错。
func StartAndWait(m *inst.Meta, timeout time.Duration) error {
	if err := Spawn(m); err != nil {
		return err
	}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		cur, err := inst.Load(m.Name)
		if err == nil {
			switch cur.State {
			case inst.StateRunning:
				return nil
			case inst.StateStopped:
				return fmt.Errorf("实例启动失败：%s", startFailure(m, cur))
			}
		}
		time.Sleep(150 * time.Millisecond)
	}
	return fmt.Errorf("等待实例就绪超时（%s）：%s", timeout, tail(inst.DaemonLog(m.Name), 1200))
}

// RunDaemon 实现隐藏的 __daemon 子命令：实例生命周期归它管。
func RunDaemon(args []string) error {
	name := flagValue(args, "--name")
	if name == "" {
		return errors.New("__daemon 需要 --name")
	}
	m, err := inst.Load(name)
	if err != nil {
		return err
	}
	d := &supervisor{m: m, stop: make(chan struct{})}
	return d.run()
}

type supervisor struct {
	m         *inst.Meta
	lock      *os.File
	holderCmd *exec.Cmd
	ln        net.Listener
	specW     *os.File
	upstreams []string
	stop      chan struct{}
	stopOnce  sync.Once
}

func (d *supervisor) run() error {
	fmt.Fprintf(os.Stderr, "abox daemon(%s) 启动，pid=%d\n", d.m.Name, os.Getpid())
	lock, err := inst.AcquireLock(d.m.Name)
	if err != nil {
		return fmt.Errorf("别名 %s 已被另一个守护进程占用: %w", d.m.Name, err)
	}
	d.lock = lock
	defer lock.Close()
	if err := d.setup(); err != nil {
		d.cleanup()
		d.markStopped(err)
		return err
	}
	if err := d.listen(); err != nil {
		d.cleanup()
		d.markStopped(err)
		return err
	}
	waitErr := d.wait()
	d.cleanup()
	d.markStopped(nil)
	return waitErr
}

// setup 准备好 chroot 根（ext4 挂载或 rootfs 目录）、拉起 holder、编排网络。
func (d *supervisor) setup() error {
	m := d.m
	if m.FromDir() {
		if err := d.prepareDirRootfs(); err != nil {
			return err
		}
	} else if err := d.attachImage(); err != nil {
		return err
	}
	if err := d.startHolder(); err != nil {
		return err
	}
	return m.Save()
}

// attachImage 把 ext4 镜像挂到 loop 设备并挂载成 chroot 根。
func (d *supervisor) attachImage() error {
	m := d.m
	if err := img.RequireTools(); err != nil {
		return err
	}
	if _, err := os.Stat(m.Image); err != nil {
		return fmt.Errorf("镜像不可用: %w", err)
	}
	if err := mnt.EnsureDir(m.Mount, 0o755); err != nil {
		return err
	}
	// 磁盘还挂在别的 loop 设备上：通常是另一个实例（或上一轮没回收干净的进程）在用。
	if busy, ok := loopdev.BoundDevice(m.Image); ok {
		return fmt.Errorf("磁盘 %s 已经挂在 %s 上：用 abox ps 找出对应别名后 abox stop，"+
			"或手工 losetup -d %s", m.Image, busy, busy)
	}
	dev, err := loopdev.Attach(m.Image, false)
	if err != nil {
		return err
	}
	m.LoopDev = dev
	if err := mnt.Mount(dev, m.Mount, "ext4", 0, "discard"); err != nil {
		_ = loopdev.Detach(dev)
		m.LoopDev = ""
		if errors.Is(err, syscall.EIO) {
			return fmt.Errorf("挂载 ext4 时内核返回 I/O error：%s 读不出数据。"+
				"这台机器的内核可能不允许把 loop 叠在该位置的文件上（/data 用 fscrypt/inlinecrypt 加密时就是这样），"+
				"也可能只是这块镜像坏了。前者改用目录模式：abox start -r <rootfs 目录> -n <别名>；"+
				"后者用 abox img mkfs 重新格式化。底层错误: %w", dev, err)
		}
		return fmt.Errorf("挂载 ext4 失败（内核可能没有 ext4 或 loop 模块）: %w", err)
	}
	return nil
}

// prepareDirRootfs 直接用一个解包好的 rootfs 目录当 chroot 根。
//
// 这条路径不碰 loop 设备也不碰 e2fsprogs，原厂内核上 loop 被 APEX 占满的机器照样能跑，
// 代价是发行版就住在宿主目录里：容器看到的 /bin/sh 就是那个目录下的文件。
func (d *supervisor) prepareDirRootfs() error {
	m := d.m
	st, err := os.Stat(m.Image)
	if err != nil {
		return fmt.Errorf("rootfs 目录不可用: %w", err)
	}
	if !st.IsDir() {
		return fmt.Errorf("%s 不是目录：目录模式用 abox start -r，镜像模式直接把它当位置参数", m.Image)
	}
	if !img.DirLooksPopulated(m.Image) {
		return fmt.Errorf("%s 里不像装了发行版（找不到 /bin/sh、/etc/os-release、/usr/bin）；"+
			"先把 rootfs 解包进去，例如 tar -xpf alpine.tar.gz -C %s", m.Image, m.Image)
	}
	if m.Mount != m.Image {
		m.Mount = m.Image
	}
	return nil
}

// startHolder 用 unshare 直接创建容器命名空间，并等它报告就绪。
func (d *supervisor) startHolder() error {
	m := d.m
	sock, err := inst.SessionSocket(m.Name)
	if err != nil {
		return err
	}
	readyR, readyW, err := os.Pipe()
	if err != nil {
		return err
	}
	specR, specW, err := os.Pipe()
	if err != nil {
		return err
	}
	// 刻意不含 CLONE_NEWPID：unshare 出的 PID 命名空间处于“待激活”状态，
	// Go 运行时此时创建线程会 EINVAL。发行版进程共享内核 PID 视图，符合类 chroot 定位。
	shares, _ := json.Marshal(m.Shares)
	hlog, err := os.OpenFile(inst.HolderLog(m.Name), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	needNet := m.Net != inst.NetShared
	var cmd *exec.Cmd
	var used nsAttempt
	var tried []string
	attempts := nsAttempts(needNet)
	// 循环里可能改写 attempts：第一档失败后先探测，再把后面的尝试收窄成
	// 「不含被拒空间」的组合（原厂内核没编 CONFIG_IPC_NS 时就不用盲试三次）。
	for i := 0; i < len(attempts); i++ {
		a := attempts[i]
		c := exec.Command(selfPath(), "__holder",
			"--name", m.Name,
			"--rootfs", m.Mount,
			"--sock", sock,
			"--shell", m.Shell,
			"--user", m.User,
			"--net", m.Net,
			"--shares", string(shares),
			"--self", selfPath(),
		)
		c.Stdin = specR
		c.Stdout = hlog
		c.Stderr = hlog
		// fd 3 是 ready pipe，holder 用它在容器可用时通知守护进程。
		c.ExtraFiles = []*os.File{readyW}
		c.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Unshareflags: a.flags}
		if err := c.Start(); err != nil {
			tried = append(tried, fmt.Sprintf("unshare(%s): %v", a.label, err))
			// 自身可执行文件都起不来时，换一组命名空间也解决不了，直接给结论。
			if isSelfPathErr(err) {
				_ = readyW.Close()
				_ = specR.Close()
				return holderStartError(m, tried, err)
			}
			if i == 0 {
				if narrowed := refineAttempts(attempts[1:], refused()); len(narrowed) > 0 {
					attempts = append(attempts[:1], narrowed...)
				}
			}
			continue
		}
		cmd, used = c, a
		break
	}
	if cmd == nil {
		_ = readyW.Close()
		_ = specR.Close()
		return holderStartError(m, tried, nil)
	}
	if !used.full {
		m.DegradeNote = degradeNote(used, tried)
		fmt.Fprintf(os.Stderr, "abox daemon: %s\n", m.DegradeNote)
	}
	_ = readyW.Close()
	_ = specR.Close()
	d.holderCmd = cmd
	m.HolderPid = cmd.Process.Pid

	// 上游只解析一次：容器 resolv.conf 用的就是这一份列表。
	d.upstreams = netcfg.Upstreams(m.DNS)
	spec := specMsg{Resolv: d.resolvFor(m.Net)}
	if m.Net == inst.NetShared && spec.Resolv != "" {
		fmt.Fprintf(os.Stderr, "abox daemon: 容器 DNS 上游 %s（共享 Android 网络）\n",
			strings.Join(d.upstreams, ", "))
	}
	if err := writeLine(specW, spec); err != nil {
		return err
	}
	// specW 保持打开：holder 靠 stdin EOF 察觉守护进程消失。
	d.specW = specW
	ns, err := waitReady(readyR)
	if err != nil {
		_ = cmd.Process.Kill()
		return err
	}
	m.MntNs = ns
	_ = readyR.Close()
	go func() {
		_ = cmd.Wait()
		select {
		case <-d.stop:
		default:
			fmt.Fprintf(os.Stderr, "abox daemon: 容器会话进程已退出，开始回收实例\n")
			close(d.stop)
		}
	}()
	return nil
}

// resolvFor 按网络模式拼出容器里的 resolv.conf；无网络模式返回空，不动发行版自己的配置。
func (d *supervisor) resolvFor(mode string) string {
	if mode == inst.NetShared {
		return netcfg.ResolvConfShared(d.upstreams)
	}
	return ""
}

func writeLine(w *os.File, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = w.Write(append(b, '\n'))
	return err
}

// waitReady 等 holder 报 READY，并取回它的 mount namespace id。
func waitReady(r *os.File) (string, error) {
	done := make(chan string, 1)
	errs := make(chan error, 1)
	go func() {
		line, err := bufio.NewReader(r).ReadString('\n')
		if err != nil {
			errs <- fmt.Errorf("等待容器就绪失败: %w", err)
			return
		}
		state, ns, _ := strings.Cut(strings.TrimSpace(line), " ")
		if state != "READY" {
			errs <- fmt.Errorf("容器返回了意外内容: %q", line)
			return
		}
		done <- ns
	}()
	select {
	case ns := <-done:
		return ns, nil
	case err := <-errs:
		return "", err
	case <-time.After(holderWaitTime):
		return "", fmt.Errorf("容器在 %s 内没有就绪", holderWaitTime)
	}
}

// listen 打开实例生命周期控制 socket。
func (d *supervisor) listen() error {
	sock, err := inst.CtlSocket(d.m.Name)
	if err != nil {
		return err
	}
	_ = os.Remove(sock)
	ln, err := net.Listen("unix", sock)
	if err != nil {
		return err
	}
	d.ln = ln
	d.m.State = inst.StateRunning
	d.m.UpdatedAt = time.Now()
	if err := d.m.Save(); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "abox daemon(%s) 就绪：rootfs=%s net=%s\n", d.m.Name, d.m.Mount, d.m.Net)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go d.handleCtl(wire.NewConn(c))
		}
	}()
	return nil
}

// handleCtl 只处理生命周期类请求；exec/shell 由客户端直连 holder。
func (d *supervisor) handleCtl(c *wire.Conn) {
	defer c.Close()
	req, err := c.ReadRequest()
	if err != nil {
		_ = c.WriteEvent(wire.Event{Kind: wire.KindError, Message: err.Error()})
		return
	}
	switch req.Op {
	case wire.OpStatus:
		data, _ := json.Marshal(d.m)
		_ = c.WriteEvent(wire.Event{Kind: wire.KindData, Message: "meta", Data: data})
	case wire.OpList:
		// 会话列表在 holder 那边，代它问一次。
		if ev, err := d.askHolder(req); err == nil {
			_ = c.WriteEvent(ev)
		} else {
			_ = c.WriteEvent(wire.Event{Kind: wire.KindError, Message: err.Error()})
		}
	case wire.OpStop:
		_ = c.WriteEvent(wire.Event{Kind: wire.KindOK, Message: "实例正在停止"})
		d.stopOnce.Do(func() { close(d.stop) })
	default:
		_ = c.WriteEvent(wire.Event{Kind: wire.KindError, Message: "未知的守护进程操作 " + req.Op})
	}
}

// askHolder 向 holder 转发一个查询。
func (d *supervisor) askHolder(req wire.Request) (wire.Event, error) {
	sock, err := inst.SessionSocket(d.m.Name)
	if err != nil {
		return wire.Event{}, err
	}
	c, err := net.DialTimeout("unix", sock, 2*time.Second)
	if err != nil {
		return wire.Event{}, err
	}
	w := wire.NewConn(c)
	defer w.Close()
	if err := w.WriteJSON(wire.FrameReq, req); err != nil {
		return wire.Event{}, err
	}
	return w.ReadEvent()
}

// flagValue 从参数列表里取 --name value / --name=value。
func flagValue(args []string, name string) string {
	for i, a := range args {
		if a == name && i+1 < len(args) {
			return args[i+1]
		}
		if n, v, ok := strings.Cut(a, "="); ok && n == name {
			return v
		}
	}
	return ""
}

// killMountUsers 杀掉仍把工作目录/根目录/exe 指在挂载点下的进程，返回杀掉个数。
func killMountUsers(mount string) int {
	if mount == "" {
		return 0
	}
	killed := 0
	for _, pid := range holdersOf(mount) {
		if err := unix.Kill(pid, unix.SIGKILL); err == nil {
			killed++
		}
	}
	if killed > 0 {
		time.Sleep(150 * time.Millisecond)
	}
	return killed
}

func (d *supervisor) wait() error {
	<-d.stop
	return nil
}

// cleanup 释放挂载、loop、网络设备。
// aliveHolders 给错误信息用：还活着的占用者 pid。
func aliveHolders(mount string) []int {
	var out []int
	for _, pid := range holdersOf(mount) {
		if inst.Alive(pid) {
			out = append(out, pid)
		}
	}
	return out
}

func (d *supervisor) cleanup() {
	m := d.m
	fmt.Fprintf(os.Stderr, "abox daemon(%s) 回收资源\n", m.Name)
	if d.holderCmd != nil && d.holderCmd.Process != nil {
		pid := d.holderCmd.Process.Pid
		if inst.Alive(pid) {
			_ = unix.Kill(pid, unix.SIGTERM)
			for i := 0; i < 30 && inst.Alive(pid); i++ {
				time.Sleep(100 * time.Millisecond)
			}
			if inst.Alive(pid) {
				_ = unix.Kill(pid, unix.SIGKILL)
			}
		}
	}
	if d.specW != nil {
		_ = d.specW.Close()
	}
	if d.ln != nil {
		_ = d.ln.Close()
	}
	// holder 退出后，仍留在容器 mount ns 里的会话进程会把 ext4 挂载占住，先清场。
	if n := killNamespace(m); n > 0 {
		fmt.Fprintf(os.Stderr, "abox daemon: 回收了 %d 个残留的容器进程\n", n)
	}
	if n := killMountUsers(m.Mount); n > 0 {
		fmt.Fprintf(os.Stderr, "abox daemon: 回收了 %d 个仍在使用 %s 的进程\n", n, m.Mount)
	}
	unmountAndWait(m.Mount)
	if m.LoopDev != "" {
		var err error
		// 延迟卸载落地需要时间，重试到内核真正把设备放开。
		for i := 0; i < 25; i++ {
			if err = loopdev.Detach(m.LoopDev); err == nil && !loopdev.Bound(m.Image) {
				break
			}
			killMountUsers(m.Mount)
			time.Sleep(100 * time.Millisecond)
		}
		if loopdev.Bound(m.Image) {
			fmt.Fprintf(os.Stderr, "abox daemon: %s 仍被占用，占用进程: %v\n",
				m.Image, aliveHolders(m.Mount))
		} else if err != nil {
			fmt.Fprintf(os.Stderr, "abox daemon: 释放 %s 失败: %v\n", m.LoopDev, err)
		}
		m.LoopDev = ""
	}
	for _, f := range []string{"ctl.sock", "session.sock", "resolv.conf"} {
		_ = os.Remove(filepath.Join(inst.Dir(m.Name), f))
	}
	if d.lock != nil {
		_ = d.lock.Close()
		d.lock = nil
	}
}

func (d *supervisor) markStopped(fail error) {
	m := d.m
	m.State = inst.StateStopped
	m.DaemonPid = 0
	m.HolderPid = 0
	m.LoopDev = ""
	m.LastError = ""
	m.DegradeNote = ""
	if fail != nil {
		m.LastError = fail.Error()
	}
	_ = m.Save()
}

// Stop 停止实例：优先让守护进程自己收尾，进程没了就做手工清理。
func Stop(name string, wait time.Duration) error {
	m, err := inst.Load(name)
	if err != nil {
		return err
	}
	sock, err := inst.CtlSocket(name)
	if err != nil {
		return err
	}
	if c, derr := net.DialTimeout("unix", sock, time.Second); derr == nil {
		w := wire.NewConn(c)
		_ = w.WriteJSON(wire.FrameReq, wire.Request{Op: wire.OpStop})
		_, _ = w.ReadEvent()
		w.Close()
		deadline := time.Now().Add(wait)
		for time.Now().Before(deadline) {
			cur, lerr := inst.Load(name)
			if lerr == nil && cur.State == inst.StateStopped {
				return nil
			}
			time.Sleep(150 * time.Millisecond)
		}
	}
	if !inst.Alive(m.HolderPid) && !inst.Alive(m.DaemonPid) && !hasLeftoverMounts(m) {
		m.State = inst.StateStopped
		return m.Save()
	}
	return Cleanup(m)
}

// Residue 判断一个已停止的实例是否还留着实际资源（挂载、loop 绑定、实例锁）。
//
// 只有真有残留才需要 Cleanup，避免对正常停止的别名报“正在回收”这种误导性输出。
func Residue(m *inst.Meta) bool {
	if m == nil {
		return false
	}
	if hasLeftoverMounts(m) {
		return true
	}
	if !m.FromDir() && loopdev.Bound(m.Image) && runningUserOf(m.Image, m.Name) == "" {
		return true
	}
	// 旧版本（网络隔离尚未移除时）启动的实例可能还留着 veth 与 NAT 链。
	if l, ok := legacyNetOf(m.Name); ok && legacyNetLeft(l) {
		return true
	}
	return inst.Busy(m.Name)
}

// hasLeftoverMounts 看实例还占着哪些挂载。
//
// ext4 模式看挂载点本身；rootfs 目录模式下目录不是挂载点，
// 但容器要用的 dev/proc/sys/tmp 都挂在它下面，得看整棵子树。
func hasLeftoverMounts(m *inst.Meta) bool {
	root := m.Rootfs()
	if root == "" {
		return false
	}
	if m.FromDir() {
		return mnt.MountedUnder(root)
	}
	return mnt.Mounted(root)
}

// Cleanup 手工回收一个失去守护进程的实例。
func Cleanup(m *inst.Meta) error {
	var errs []string
	// 只杀“确认属于本别名”的角色进程：裸 pid 可能已经被别的进程复用。
	if inst.CmdlineMatches(m.HolderPid, "__holder", m.Name) {
		_ = unix.Kill(m.HolderPid, unix.SIGTERM)
		time.Sleep(300 * time.Millisecond)
		if inst.CmdlineMatches(m.HolderPid, "__holder", m.Name) {
			_ = unix.Kill(m.HolderPid, unix.SIGKILL)
		}
	}
	if inst.CmdlineMatches(m.DaemonPid, "__daemon", m.Name) {
		_ = unix.Kill(m.DaemonPid, unix.SIGTERM)
		for i := 0; i < 20 && inst.CmdlineMatches(m.DaemonPid, "__daemon", m.Name); i++ {
			time.Sleep(100 * time.Millisecond)
		}
		if inst.CmdlineMatches(m.DaemonPid, "__daemon", m.Name) {
			_ = unix.Kill(m.DaemonPid, unix.SIGKILL)
		}
	}
	if inst.Busy(m.Name) {
		return fmt.Errorf("别名 %s 的实例锁还被进程 %d 持有；先 abox stop -n %s，"+
			"确认该进程已退出后重试", m.Name, m.DaemonPid, m.Name)
	}
	killNamespace(m)
	if l, ok := legacyNetOf(m.Name); ok {
		if cleaned := CleanupLegacyNet(l); len(cleaned) > 0 {
			fmt.Fprintf(os.Stderr, "abox: 清理了旧版本隔离网络的残留：%s\n", strings.Join(cleaned, ", "))
		}
	}
	if m.Mount != "" {
		killMountUsers(m.Mount)
		unmountAndWait(m.Mount)
	}
	// loop 释放要等延迟卸载真正落地；meta 里的 LoopDev 可能已经丢了，
	// 所以再按镜像文件本身兜一遍。rootfs 目录模式压根没有 loop 设备。
	var loopErr error
	if !m.FromDir() && runningUserOf(m.Image, m.Name) == "" {
		for i := 0; i < 20; i++ {
			if m.LoopDev != "" {
				loopErr = loopdev.Detach(m.LoopDev)
			}
			loopdev.FreeBacking(m.Image)
			if !loopdev.Bound(m.Image) {
				loopErr = nil
				break
			}
			killMountUsers(m.Mount)
			time.Sleep(100 * time.Millisecond)
		}
		if loopdev.Bound(m.Image) {
			errs = append(errs, fmt.Sprintf("loop 仍被占用（%v）", loopErr))
		}
	} else if owner := runningUserOf(m.Image, m.Name); owner != "" && !m.FromDir() {
		fmt.Fprintf(os.Stderr, "abox: %s 正被实例 %q 使用，loop 设备保持不动\n", m.Image, owner)
	}
	m.State = inst.StateStopped
	m.DaemonPid = 0
	m.HolderPid = 0
	m.LoopDev = ""
	m.DegradeNote = ""
	_ = m.Save()
	if len(errs) > 0 {
		return errors.New("部分资源需要手动清理 -> " + strings.Join(errs, "; "))
	}
	return nil
}

// sessionControl 给实例的会话进程发一个控制请求并等一条事件回复。
func sessionControl(name string, req wire.Request) (wire.Event, error) {
	sock, err := inst.SessionSocket(name)
	if err != nil {
		return wire.Event{}, err
	}
	c, err := net.DialTimeout("unix", sock, 2*time.Second)
	if err != nil {
		return wire.Event{}, fmt.Errorf("实例 %s 没有运行（连不上会话 socket）", name)
	}
	w := wire.NewConn(c)
	defer w.Close()
	if err := w.WriteJSON(wire.FrameReq, req); err != nil {
		return wire.Event{}, err
	}
	ev, err := w.ReadEvent()
	if err != nil {
		return wire.Event{}, err
	}
	if ev.Kind == wire.KindError {
		return wire.Event{}, errors.New(ev.Message)
	}
	return ev, nil
}

// Sessions 列出实例里的会话。
func Sessions(name string) ([]wire.SessionInfo, error) {
	ev, err := sessionControl(name, wire.Request{Op: wire.OpList})
	if err != nil {
		return nil, err
	}
	var out []wire.SessionInfo
	if len(ev.Data) > 0 {
		err = json.Unmarshal(ev.Data, &out)
	}
	return out, err
}

// KillSession 结束实例里的一个会话：只收会话进程，挂载与网络照旧，
// 要连实例一起清是 abox stop。
func KillSession(name, id string, force bool) error {
	_, err := sessionControl(name, wire.Request{Op: wire.OpKill, Session: id, Force: force})
	return err
}

// startFailure 组织启动失败原因：优先用守护进程写回元数据的错误，其次日志尾巴。
func startFailure(requested, current *inst.Meta) string {
	if current.LastError != "" {
		return current.LastError
	}
	_ = requested
	return "未见错误记录，日志：" + tail(inst.DaemonLog(current.Name), 800)
}

// runningUserOf 返回正在使用该来源的别名（排除自己）。
//
// 一块磁盘可以被多个别名的 meta 引用（复制过、手工改过 meta、崩溃留下的残留），
// 而「按镜像解绑 loop」是按路径全局查找的：不做这一步就会把别人正在挂载使用的
// 文件系统从底下抽掉。
func runningUserOf(image, self string) string {
	if image == "" {
		return ""
	}
	list, err := inst.List()
	if err != nil {
		return ""
	}
	for _, x := range list {
		if x.Name != self && x.Image == image && x.Running() {
			return x.Name
		}
	}
	return ""
}

// holdersOf 列出仍然把 root 目录或工作目录指在 mount 下的进程（pid, 命令行）。
//
// 延迟卸载（MNT_DETACH）会让超级块在这些进程退出前一直存活，loop 设备因此解不开。
func holdersOf(mount string) []int {
	var out []int
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return out
	}
	prefix := strings.TrimRight(mount, "/") + "/"
	for _, e := range entries {
		pid := atoiStrict(e.Name())
		if pid <= 0 || pid == os.Getpid() {
			continue
		}
		for _, key := range []string{"cwd", "root", "exe"} {
			link, err := os.Readlink(filepath.Join("/proc", e.Name(), key))
			if err != nil {
				continue
			}
			// 被卸载的目录在 readlink 里会带 " (deleted)"
			trimmed := strings.TrimSuffix(link, " (deleted)")
			if trimmed == strings.TrimRight(mount, "/") || strings.HasPrefix(trimmed, prefix) {
				out = append(out, pid)
				break
			}
		}
	}
	return out
}

func atoiStrict(s string) int {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return -1
		}
		n = n*10 + int(r-'0')
	}
	return n
}

// killNamespace 杀掉仍挂在「本实例 mount 空间」里的进程，返回杀掉个数。
//
// 没有 PID namespace 时这是唯一的清场方式，但 namespace id 是 nsfs 的 inode 号，
// 空间销毁后会被内核复用：只按 id 匹配会把另一个正在运行的实例杀干净（我们踩过）。
// 所以每个候选都要再拿一条归属证据：角色进程的命令行里带着本别名，
// 或者它的根目录正好是本实例的 rootfs。
func killNamespace(m *inst.Meta) int {
	nsID := m.MntNs
	if nsID == "" {
		return 0
	}
	self, _ := os.Readlink("/proc/self/ns/mnt")
	if self == nsID {
		return 0 // 自己就在同一挂载空间，不能自杀
	}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return 0
	}
	root := strings.TrimRight(m.Rootfs(), "/")
	killed, foreign := 0, 0
	for _, e := range entries {
		pid := atoiStrict(e.Name())
		if pid <= 0 || pid == os.Getpid() {
			continue
		}
		link, err := os.Readlink(filepath.Join("/proc", e.Name(), "ns/mnt"))
		if err != nil || link != nsID {
			continue
		}
		owned := inst.CmdlineMatches(pid, "__daemon", m.Name) ||
			inst.CmdlineMatches(pid, "__holder", m.Name) ||
			(root != "" && rootOf(pid) == root)
		if !owned {
			foreign++
			continue
		}
		if err := unix.Kill(pid, unix.SIGKILL); err == nil {
			killed++
		}
	}
	if foreign > 0 && killed == 0 {
		fmt.Fprintf(os.Stderr, "abox: mount namespace %s 里有 %d 个进程证明不属于实例 %s，"+
			"不动它们（namespace id 会被内核复用）\n", nsID, foreign, m.Name)
	}
	return killed
}

// rootOf 返回进程的根目录（chroot 后的会话进程用它确认归属）。
func rootOf(pid int) string {
	r, err := os.Readlink(fmt.Sprintf("/proc/%d/root", pid))
	if err != nil {
		return ""
	}
	return strings.TrimSuffix(r, " (deleted)")
}

// unmountAndWait 卸载挂载点子树，并等到内核确认。
//
// rootfs 目录模式下目录本身不是挂载点，要看整棵子树才知道有没有卸干净。
func unmountAndWait(target string) {
	if target == "" {
		return
	}
	if err := mnt.UnmountTree(target); err != nil {
		fmt.Fprintf(os.Stderr, "abox daemon: 卸载 %s 报错（继续尝试）: %v\n", target, err)
	}
	for i := 0; i < 25 && mnt.MountedUnder(target); i++ {
		time.Sleep(100 * time.Millisecond)
		_ = mnt.UnmountTree(target)
	}
}

// tail 取日志尾部，供错误信息使用。
func tail(path string, max int) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return "无日志"
	}
	b = b[min(len(b), max):]
	s := strings.TrimSpace(string(b))
	if s == "" {
		return "日志为空"
	}
	return s
}
