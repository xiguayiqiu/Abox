package daemon

import (
	"abox/internal/i18n"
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
	"abox/internal/mnt"
	"abox/internal/netcfg"
	"abox/internal/uml"
	"abox/internal/wire"

	"golang.org/x/sys/unix"
)

// holderWaitTime 是等待容器就绪的上限：首次挂载与网络编排可能较慢。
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
		return i18n.Errorf("启动守护进程失败: %w", "failed to start daemon: %w", err)
	}
	m.DaemonPid = cmd.Process.Pid
	cmd.Process.Release()
	_ = logf.Close()
	return m.Save()
}

// StartAndWait 启动实例并等到就绪，失败时把日志尾巴带回来便于排错。
// 等待期间把 daemon/holder 写入的阶段进度实时打印到 stdout，供终端与 App 弹窗显示。
func StartAndWait(m *inst.Meta, timeout time.Duration) error {
	resetProgress(m.Name)
	pr := &progressReader{name: m.Name}
	emit := func(line string) { fmt.Println(line) }
	if err := Spawn(m); err != nil {
		return err
	}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		pr.drain(emit)
		cur, err := inst.Load(m.Name)
		if err == nil {
			switch cur.State {
			case inst.StateRunning:
				pr.drain(emit)
				return nil
			case inst.StateStopped:
				pr.drain(emit)
				return i18n.Errorf("实例启动失败：%s", "instance failed to start: %s", startFailure(m, cur))
			}
		}
		time.Sleep(120 * time.Millisecond)
	}
	pr.drain(emit)
	return i18n.Errorf("等待实例就绪超时（%s）：%s", "timed out waiting for instance to become ready (%s): %s", timeout, tail(inst.DaemonLog(m.Name), 1200))
}

// RunDaemon 实现隐藏的 __daemon 子命令：实例生命周期归它管。
func RunDaemon(args []string) error {
	name := flagValue(args, "--name")
	if name == "" {
		return errors.New(i18n.T("__daemon 需要 --name", "__daemon requires --name"))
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
	i18n.Fprintf(os.Stderr, "abox daemon(%s) 启动，pid=%d\n", "abox daemon(%s) starting, pid=%d\n", d.m.Name, os.Getpid())
	lock, err := inst.AcquireLock(d.m.Name)
	if err != nil {
		return i18n.Errorf("别名 %s 已被另一个守护进程占用: %w", "alias %s is already held by another daemon: %w", d.m.Name, err)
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

// setup 准备好 chroot 根（rootfs 目录）、拉起 holder、编排网络。
func (d *supervisor) setup() error {
	m := d.m
	progress(m.Name, "正在初始化容器 %s", "Initializing container %s", m.Name)
	if err := d.checkRootfs(); err != nil {
		return err
	}
	if err := d.startHolder(); err != nil {
		return err
	}
	return m.Save()
}

// checkRootfs 确认那个目录真能当 chroot 根。
//
// 代价是发行版就住在宿主目录里：容器看到的 /bin/sh 就是那个目录下的文件。
func (d *supervisor) checkRootfs() error {
	m := d.m
	st, err := os.Stat(m.Image)
	if err != nil {
		return i18n.Errorf("rootfs 目录不可用: %w", "rootfs directory unavailable: %w", err)
	}
	if !st.IsDir() {
		return i18n.Errorf("%s 不是目录：先解包成目录再启动（abox rootfs <压缩包> <目录>，然后 abox start -r <目录>）", "%s is not a directory: unpack into a directory before starting (abox rootfs <archive> <directory>, then abox start -r <directory>)", m.Image)
	}
	if !img.DirLooksPopulated(m.Image) {
		return i18n.Errorf("%s 里不像装了发行版（找不到 /bin/sh、/etc/os-release、/usr/bin）；", "%s does not look like a Linux distribution (missing /bin/sh, /etc/os-release, /usr/bin);"+
			i18n.T("先把 rootfs 解包进去，例如 tar -xpf alpine.tar.gz -C %s", "unpack rootfs first, e.g. tar -xpf alpine.tar.gz -C %s"), m.Image, m.Image)
	}
	// chroot 根就是目录本身，不新建挂载点。
	m.Mount = m.Image
	progress(m.Name, "正在检查 rootfs 目录", "Checking rootfs directory")
	return nil
}

// initSpecFor 把元数据翻译成 holder 听得懂的自启意图。
//
// 优先级写死在这里而不是 holder 里：`--no-init` 压过 `--exec`，`--exec` 压过
// 容器目录，命令行上一条 `-x` 就能盖掉镜像里那一堆脚本，试起来不用改 rootfs。
func initSpecFor(m *inst.Meta) initSpec {
	switch {
	case m.NoInit:
		return initSpec{Mode: initModeOff}
	case len(m.Init) > 0:
		return initSpec{Mode: initModeCmds, Cmds: m.Init}
	case m.NativeInit:
		// 发行版原版服务管理器：不扫 /etc/abox.init.d（里面有 arun 的 00-arun），
		// 把发行版自己的 /sbin/init 拉起来，arun 直接休息。
		return initSpec{Mode: initModeCmds, Cmds: []string{"/sbin/init"}}
	default:
		return initSpec{Mode: initModeDir}
	}
}

// startHolder 用 unshare 直接创建容器命名空间，并等它报告就绪。
func (d *supervisor) startHolder() error {
	m := d.m
	progress(m.Name, "正在创建隔离命名空间", "Creating isolated namespaces")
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
	init, _ := json.Marshal(initSpecFor(m))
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
			"--init", string(init),
			"--open-dev", fmt.Sprintf("%t", m.OpenDev),
			"--self", selfPath(),
			// holder 在 cgroup 命名空间里读到的是相对路径，算不出全局路径；
			// 守护进程在命名空间外，把全局路径传过去当建组的退路父目录。
			"--cgroup-base", ownCgroupPath(),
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
	progress(m.Name, "正在编排网络与 DNS", "Configuring network and DNS")
	d.upstreams = netcfg.Upstreams(m.DNS)
	spec := specMsg{Resolv: d.resolvFor(m.Net)}
	if m.Net == inst.NetShared && spec.Resolv != "" {
		i18n.Fprintf(os.Stderr, "abox daemon: 容器 DNS 上游 %s（共享 Android 网络）\n", "abox daemon: container DNS upstreams %s (shared Android network)\n",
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
			i18n.Fprintf(os.Stderr, "abox daemon: 容器会话进程已退出，开始回收实例\n", "abox daemon: container session process exited, reclaiming instance\n")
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
			errs <- i18n.Errorf("等待容器就绪失败: %w", "failed to wait for container readiness: %w", err)
			return
		}
		state, ns, _ := strings.Cut(strings.TrimSpace(line), " ")
		if state != "READY" {
			errs <- i18n.Errorf("容器返回了意外内容: %q", "container returned unexpected content: %q", line)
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
		return "", i18n.Errorf("容器在 %s 内没有就绪", "container did not become ready within %s", holderWaitTime)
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
	i18n.Fprintf(os.Stderr, "abox daemon(%s) 就绪：rootfs=%s net=%s\n", "abox daemon(%s) ready: rootfs=%s net=%s\n", d.m.Name, d.m.Mount, d.m.Net)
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
		_ = c.WriteEvent(wire.Event{Kind: wire.KindOK, Message: i18n.T("实例正在停止", "instance is stopping")})
		d.stopOnce.Do(func() { close(d.stop) })
	default:
		_ = c.WriteEvent(wire.Event{Kind: wire.KindError, Message: i18n.T("未知的守护进程操作 ", "unknown daemon operation ") + req.Op})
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

// cleanup 释放挂载与网络设备。
func (d *supervisor) cleanup() {
	m := d.m
	progress(m.Name, "正在回收守护进程资源", "Reclaiming supervisor resources")
	i18n.Fprintf(os.Stderr, "abox daemon(%s) 回收资源\n", "abox daemon(%s) reclaiming resources\n", m.Name)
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
	// holder 退出后，仍留在容器 mount ns 里的会话进程会把 rootfs 占住，先清场。
	if n := killNamespace(m); n > 0 {
		i18n.Fprintf(os.Stderr, "abox daemon: 回收了 %d 个残留的容器进程\n", "abox daemon: reclaimed %d leftover container processes\n", n)
	}
	if n := killMountUsers(m.Mount); n > 0 {
		i18n.Fprintf(os.Stderr, "abox daemon: 回收了 %d 个仍在使用 %s 的进程\n", "abox daemon: reclaimed %d processes still using %s\n", n, m.Mount)
	}
	progress(m.Name, "正在卸载容器子挂载", "Unmounting container submounts")
	unmountAndWait(m.Mount)
	// 容器进程都清完后再删限额组；holder 自己收尾没删掉的空组在这里兜底
	progress(m.Name, "正在清理限额组与登记", "Cleaning up cgroups and registration")
	cleanupInstanceCgroups(m.Name)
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
	m.LastError = ""
	m.DegradeNote = ""
	if fail != nil {
		m.LastError = fail.Error()
	}
	_ = m.Save()
}

// Stop 停止实例：优先让守护进程自己收尾，进程没了就做手工清理。
// 等待期间把 daemon/holder 写入的阶段进度实时打印到 stdout，供终端与 App 弹窗显示。
func Stop(name string, wait time.Duration) error {
	m, err := inst.Load(name)
	if err != nil {
		return err
	}
	resetProgress(name)
	pr := &progressReader{name: name}
	emit := func(line string) { fmt.Println(line) }
	sock, err := inst.CtlSocket(name)
	if err != nil {
		return err
	}
	stopped := false
	if c, derr := net.DialTimeout("unix", sock, time.Second); derr == nil {
		progress(name, "正在通知容器优雅停止", "Requesting graceful container stop")
		pr.drain(emit)
		w := wire.NewConn(c)
		_ = w.WriteJSON(wire.FrameReq, wire.Request{Op: wire.OpStop})
		_, _ = w.ReadEvent()
		w.Close()
		deadline := time.Now().Add(wait)
		for time.Now().Before(deadline) {
			pr.drain(emit)
			cur, lerr := inst.Load(name)
			if lerr == nil && cur.State == inst.StateStopped {
				pr.drain(emit)
				stopped = true
				break
			}
			time.Sleep(120 * time.Millisecond)
		}
	}
	if stopped {
		return nil
	}
	if !inst.Alive(m.HolderPid) && !inst.Alive(m.DaemonPid) && !hasLeftoverMounts(m) {
		cleanupInstanceCgroups(m.Name)
		m.State = inst.StateStopped
		pr.drain(emit)
		return m.Save()
	}
	progress(name, "正在强制回收容器进程与挂载", "Force reclaiming container processes and mounts")
	r := Cleanup(m)
	pr.drain(emit)
	return r
}

// Residue 判断一个已停止的实例是否还留着实际资源（挂载、实例锁）。
//
// 只有真有残留才需要 Cleanup，避免对正常停止的别名报“正在回收”这种误导性输出。
func Residue(m *inst.Meta) bool {
	if m == nil {
		return false
	}
	if hasLeftoverMounts(m) {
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
// rootfs 目录本身不是挂载点，但容器要用的 dev/proc/sys/tmp 都挂在它下面，
// 所以得看整棵子树才知道有没有卸干净。
func hasLeftoverMounts(m *inst.Meta) bool {
	root := m.Rootfs()
	if root == "" {
		return false
	}
	return mnt.MountedUnder(root)
}

// Cleanup 手工回收一个失去守护进程的实例。
func Cleanup(m *inst.Meta) error {
	var errs []string
	progress(m.Name, "正在回收容器进程与挂载", "Reclaiming container processes and mounts")
	// 只杀“确认属于本别名”的角色进程：裸 pid 可能已经被别的进程复用。
	if inst.CmdlineMatches(m.HolderPid, "__holder", m.Name) {
		_ = unix.Kill(m.HolderPid, unix.SIGTERM)
		time.Sleep(300 * time.Millisecond)
		if inst.CmdlineMatches(m.HolderPid, "__holder", m.Name) {
			_ = unix.Kill(m.HolderPid, unix.SIGKILL)
		}
	}
	if inst.CmdlineMatches(m.DaemonPid, "__daemon", m.Name) ||
		inst.CmdlineMatches(m.DaemonPid, "__uml", m.Name) {
		_ = unix.Kill(m.DaemonPid, unix.SIGTERM)
		for i := 0; i < 20 &&
			(inst.CmdlineMatches(m.DaemonPid, "__daemon", m.Name) ||
				inst.CmdlineMatches(m.DaemonPid, "__uml", m.Name)); i++ {
			time.Sleep(100 * time.Millisecond)
		}
		if inst.CmdlineMatches(m.DaemonPid, "__daemon", m.Name) ||
			inst.CmdlineMatches(m.DaemonPid, "__uml", m.Name) {
			_ = unix.Kill(m.DaemonPid, unix.SIGKILL)
		}
	}
	// UML 内核进程按 rootfs 归属核对后再杀，避免 pid 复用误伤别的进程。
	if m.IsUML() && uml.IsUMLKernel(m.HolderPid, m.Rootfs()) {
		_ = unix.Kill(m.HolderPid, unix.SIGTERM)
		time.Sleep(300 * time.Millisecond)
		if uml.IsUMLKernel(m.HolderPid, m.Rootfs()) {
			_ = unix.Kill(m.HolderPid, unix.SIGKILL)
		}
	}
	if inst.Busy(m.Name) {
		return i18n.Errorf("别名 %s 的实例锁还被进程 %d 持有；先 abox stop -n %s，", "alias %s's instance lock is still held by process %d; run abox stop -n %s first,"+
			i18n.T("确认该进程已退出后重试", "then retry after confirming that process has exited"), m.Name, m.DaemonPid, m.Name)
	}
	killNamespace(m)
	if l, ok := legacyNetOf(m.Name); ok {
		if cleaned := CleanupLegacyNet(l); len(cleaned) > 0 {
			i18n.Fprintf(os.Stderr, "abox: 清理了旧版本隔离网络的残留：%s\n", "abox: cleaned leftovers from old isolated networking: %s\n", strings.Join(cleaned, ", "))
		}
	}
	if m.Mount != "" {
		killMountUsers(m.Mount)
		unmountAndWait(m.Mount)
	}
	// 兜底：进程可能已经脱离挂载空间但还留在实例 cgroup 里。
	cleanupInstanceCgroups(m.Name)
	m.State = inst.StateStopped
	m.DaemonPid = 0
	m.HolderPid = 0
	m.DegradeNote = ""
	_ = m.Save()
	if len(errs) > 0 {
		return errors.New(i18n.T("部分资源需要手动清理 -> ", "some resources need manual cleanup -> ") + strings.Join(errs, "; "))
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
		return wire.Event{}, i18n.Errorf("实例 %s 没有运行（连不上会话 socket）", "instance %s is not running (cannot connect to session socket)", name)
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

// ResizeSession 改实例里某个会话的窗口大小：holder 对它的 PTY 发 TIOCSWINSZ，
// 内核给前台进程组发 SIGWINCH，程序自己重画。
//
// 这是给**管道客户端**（App、网页终端）准备的通道：它们没有 tty，abox 问不到尺寸，
// 少了这条容器里的 PTY 就永远停在 80x24，vim 之类的全屏程序按错误尺寸排版。
func ResizeSession(name, id string, cols, rows int) error {
	_, err := sessionControl(name, wire.Request{Op: wire.OpResize, Session: id, Cols: cols, Rows: rows})
	return err
}

// startFailure 组织启动失败原因：优先用守护进程写回元数据的错误，其次日志尾巴。
func startFailure(requested, current *inst.Meta) string {
	if current.LastError != "" {
		return current.LastError
	}
	_ = requested
	return i18n.T("未见错误记录，日志：", "no error recorded, log:") + tail(inst.DaemonLog(current.Name), 800)
}

// holdersOf 列出仍然把 root 目录或工作目录指在 mount 下的进程（pid, 命令行）。
//
// 延迟卸载（MNT_DETACH）会让超级块在这些进程退出前一直存活。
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
		i18n.Fprintf(os.Stderr, "abox: mount namespace %s 里有 %d 个进程证明不属于实例 %s，", "abox: mount namespace %s has %d processes that do not belong to instance %s,"+
			i18n.T("不动它们（namespace id 会被内核复用）\n", "leaving them alone (namespace ids are reused by the kernel)\n"), nsID, foreign, m.Name)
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
		i18n.Fprintf(os.Stderr, "abox daemon: 卸载 %s 报错（继续尝试）: %v\n", "abox daemon: error unmounting %s (continuing): %v\n", target, err)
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
		return i18n.T("无日志", "no log")
	}
	b = b[min(len(b), max):]
	s := strings.TrimSpace(string(b))
	if s == "" {
		return i18n.T("日志为空", "log is empty")
	}
	return s
}
