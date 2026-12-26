package cli

import (
	"abox/internal/daemon"
	"abox/internal/i18n"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"strings"
	"time"

	"abox/internal/environ"
	"abox/internal/inst"
	"abox/internal/wire"

	"github.com/spf13/cobra"
	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

// newExecCmd 执行一条容器内命令。
func newExecCmd() *cobra.Command {
	var (
		name     string
		jsonOut  bool
		tty      bool
		cwd      string
		env      []string
		rowsFlag int
		colsFlag int
	)
	cmd := &cobra.Command{
		Use:     i18n.T("exec -n <别名> -- <命令> [参数...]", "exec -n <alias> -- <command> [args...]"),
		Aliases: []string{"e"},
		Short:   i18n.T("在已启动的实例里执行命令", "Execute a command in a running instance"),
		Long: i18n.T(`在实例里执行一条命令，输出走 stdout/stderr，退出码原样透传。

也支持 PRD 写法 abox -n <别名> exec=<命令> [参数...]，两种写法等价。
命令整体被引号包成一段、或含管道与重定向时，交给容器内的 /bin/sh -c 执行。`, "Runs a command inside an instance; output goes to stdout/stderr and the exit code is passed through.\n\nThe PRD form abox -n <alias> exec=<command> [args...] is also supported and equivalent.\nWhen the command is quoted as one string or contains pipes/redirection, it is run through /bin/sh -c inside the container."),
		Example: i18n.T(`  abox -n ubuntu exec=uname -a
  abox -n ubuntu exec='cat /etc/os-release | head -3'
  abox exec -n ubuntu -- ls -la /root
  abox -n ubuntu exec='ps aux' -j          # 单行 JSON，给网站和 App 用
  abox -n ubuntu exec='echo hi' --tty      # 需要伪终端的程序`, "  abox -n ubuntu exec=uname -a\n  abox -n ubuntu exec='cat /etc/os-release | head -3'\n  abox exec -n ubuntu -- ls -la /root\n  abox -n ubuntu exec='ps aux' -j          # single-line JSON for websites and apps\n  abox -n ubuntu exec='echo hi' --tty      # programs that need a pseudo-terminal"),
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := needName(name, cmd); err != nil {
				return err
			}
			argv := buildArgv(args, cmd.ArgsLenAtDash())
			if len(argv) == 0 {
				return errors.New(i18n.T("需要命令，例如 abox -n ubuntu exec=uname -a", "a command is required, e.g. abox -n ubuntu exec=uname -a"))
			}
			if err := validSize("rows", rowsFlag); err != nil {
				return err
			}
			if err := validSize("cols", colsFlag); err != nil {
				return err
			}
			termCols, termRows := sessionSize(rowsFlag, colsFlag)
			code := sessionOp(name, wire.Request{
				// 客户端语言只当兜底：容器里的 /etc/environment 与 profile 优先，
				// 用户设了 zh_CN.UTF-8 不该被终端进程的 C.UTF-8 盖回去
				Op: wire.OpExec, Argv: argv, Cwd: cwd, Tty: tty,
				EnvFallback: environ.Pick(),
				Env:         env,
				Cols:        termCols, Rows: termRows, Term: os.Getenv("TERM"),
			}, jsonOut)
			if code != 0 {
				return &exitError{code: code}
			}
			return nil
		},
	}
	nameFlag(cmd, &name)
	cmd.Flags().IntVar(&rowsFlag, "rows", 0, i18n.T("窗口行数（管道客户端用得上；默认问自己的终端）", "terminal rows (for piped clients; defaults to querying your own terminal)"))
	cmd.Flags().IntVar(&colsFlag, "cols", 0, i18n.T("窗口列数（同上）", "terminal columns (same as above)"))
	cmd.Flags().BoolVarP(&jsonOut, "json", "j", false, i18n.T("输出单个 JSON 对象（含 stdout/stderr/code）", "output a single JSON object (with stdout/stderr/code)"))
	cmd.Flags().BoolVar(&tty, "tty", false, i18n.T("给命令一个伪终端", "allocate a pseudo-terminal for the command"))
	cmd.Flags().StringVar(&cwd, "cwd", "", i18n.T("容器内工作目录（默认 /）", "working directory inside the container (default /)"))
	cmd.Flags().StringArrayVar(&env, "env", nil, i18n.T("附加环境变量 KEY=VALUE，可重复", "extra environment variable KEY=VALUE, repeatable"))
	return cmd
}

// newEnterCmd 进入发行版的 shell 提示符。
func newEnterCmd() *cobra.Command {
	var (
		name     string
		session  string
		shell    string
		user     string
		rowsFlag int
		colsFlag int
	)
	cmd := &cobra.Command{
		Use:     i18n.T("enter -n <别名>", "enter -n <alias>"),
		Aliases: []string{"in"},
		Short:   i18n.T("进入实例的 shell 提示符", "Enter the instance's shell prompt"),
		Long: i18n.T(`接上（或新建）实例的主交互会话，会话号固定为 0。

退出 shell 或按 Ctrl-D 只会离开终端，实例本身继续运行；
再执行一次同样的命令就会接回同一个会话，并回放最近的输出。

默认以实例启动时的默认用户（abox start 的 -u）登录；用 -u 可以换成容器里的
另一个账号（或数字 uid），只对这一次会话生效，不改变实例默认。`, "Attaches to (or creates) the instance's main interactive session, fixed at session id 0.\n\nExiting the shell or pressing Ctrl-D only leaves the terminal; the instance keeps running;\nrunning the same command again reconnects to the same session and replays recent output.\n\nBy default it logs in as the instance's default user (-u of abox start); use -u to switch to\nanother account in the container (or a numeric uid) for this session only, without changing the instance default."),
		Example: i18n.T(`  abox -n ubuntu enter
  abox enter -n ubuntu --shell zsh
  abox enter -n ubuntu -u alice     # 以容器里的 alice 登录
  abox -n ubuntu shell 3     # 另开一个会话，互不干扰`, "  abox -n ubuntu enter\n  abox enter -n ubuntu --shell zsh\n  abox enter -n ubuntu -u alice     # log in as alice in the container\n  abox -n ubuntu shell 3     # open another independent session"),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := needName(name, cmd); err != nil {
				return err
			}
			if err := validSize("rows", rowsFlag); err != nil {
				return err
			}
			if err := validSize("cols", colsFlag); err != nil {
				return err
			}
			cols, rows := sessionSize(rowsFlag, colsFlag)
			code := sessionOp(name, wire.Request{
				Op: wire.OpShell, Session: session, Shell: shell, User: user, Tty: true,
				EnvFallback: environ.Pick(),
				Cols:        cols, Rows: rows, Term: os.Getenv("TERM"),
			}, false)
			if code != 0 {
				return &exitError{code: code}
			}
			return nil
		},
	}
	nameFlag(cmd, &name)
	cmd.Flags().StringVar(&session, "session", "0", i18n.T("会话号（默认 0，即主会话）", "session id (default 0, the main session)"))
	cmd.Flags().IntVar(&rowsFlag, "rows", 0, i18n.T("窗口行数（管道客户端用得上；默认问自己的终端）", "terminal rows (for piped clients; defaults to querying your own terminal)"))
	cmd.Flags().IntVar(&colsFlag, "cols", 0, i18n.T("窗口列数（同上）", "terminal columns (same as above)"))
	cmd.Flags().StringVar(&shell, "shell", "", i18n.T("本次会话使用的 shell，默认按实例元数据或容器内探测", "shell for this session, default from instance metadata or container detection"))
	cmd.Flags().StringVarP(&user, "user", "u", "", i18n.T("以容器里的这个账号登录（用户名或数字 uid；空 = 实例默认用户）", "log in as this account in the container (username or numeric uid; empty = instance default user)"))
	return cmd
}

// newShellCmd 建立或接回一个交互会话。
func newShellCmd() *cobra.Command {
	var (
		name     string
		shell    string
		rowsFlag int
		colsFlag int
	)
	cmd := &cobra.Command{
		Use:     i18n.T("shell [会话号] -n <别名>", "shell [session id] -n <alias>"),
		Aliases: []string{"sh"},
		Short:   i18n.T("建立或接回一个交互式 shell 会话", "Create or reconnect to an interactive shell session"),
		Long: i18n.T(`建立或接回交互式 shell 会话，会话号缺省为 1。

同一个会话号只有一个 shell：客户端断开后它继续运行，重连时会回放最近的输出
（上限 256KB），适合在多个终端之间来回切，或者接上被 ssh 掉线打断的会话。`, "Creates or reconnects to an interactive shell session, defaulting to session id 1.\n\nThere is only one shell per session id: it keeps running after the client disconnects, and replays recent output on reconnect\n(up to 256KB), handy for switching between terminals or resuming a session dropped by ssh."),
		Example: i18n.T(`  abox -n ubuntu shell        # 会话 1
  abox -n ubuntu shell 2      # 会话 2
  abox -n ubuntu shell 2      # 再次执行：接回会话 2 并回放历史`, "  abox -n ubuntu shell        # session 1\n  abox -n ubuntu shell 2      # session 2\n  abox -n ubuntu shell 2      # again: reconnect to session 2 and replay history"),
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := needName(name, cmd); err != nil {
				return err
			}
			id := "1"
			if len(args) == 1 {
				if !isNum(args[0]) {
					return i18n.Errorf("会话号必须是数字，收到 %q", "session id must be a number, got %q", args[0])
				}
				id = args[0]
			}
			if err := validSize("rows", rowsFlag); err != nil {
				return err
			}
			if err := validSize("cols", colsFlag); err != nil {
				return err
			}
			cols, rows := sessionSize(rowsFlag, colsFlag)
			code := sessionOp(name, wire.Request{
				Op: wire.OpShell, Session: id, Shell: shell, Tty: true,
				EnvFallback: environ.Pick(),
				Cols:        cols, Rows: rows, Term: os.Getenv("TERM"),
			}, false)
			if code != 0 {
				return &exitError{code: code}
			}
			return nil
		},
	}
	nameFlag(cmd, &name)
	cmd.Flags().StringVar(&shell, "shell", "", i18n.T("本次会话使用的 shell，默认按实例元数据或容器内探测", "shell for this session, default from instance metadata or container detection"))
	cmd.Flags().IntVar(&rowsFlag, "rows", 0, i18n.T("窗口行数（管道客户端用得上；默认问自己的终端）", "terminal rows (for piped clients; defaults to querying your own terminal)"))
	cmd.Flags().IntVar(&colsFlag, "cols", 0, i18n.T("窗口列数（同上）", "terminal columns (same as above)"))
	return cmd
}

// newResizeCmd 同步一个在跑的交互会话的窗口大小。
func newResizeCmd() *cobra.Command {
	var (
		name    string
		session string
		rows    int
		cols    int
	)
	cmd := &cobra.Command{
		Use:   i18n.T("resize -n <别名> --rows <行> --cols <列>", "resize -n <alias> --rows <rows> --cols <cols>"),
		Short: i18n.T("把窗口尺寸同步给正在运行的会话", "Sync the terminal size to a running session"),
		Long: i18n.T(`改一个在跑的交互会话的窗口大小：容器内会收到 SIGWINCH，vim 这类全屏程序自己重画。

终端 App 与网页终端都是管道客户端，abox 问不到它们的真实尺寸；建会话时用
`, "Changes the terminal size of a running interactive session: the container receives SIGWINCH and full-screen programs like vim redraw.\n\nTerminal apps and web terminals are pipe clients, so abox cannot query their real size; pass it when creating a session with\n") + "`--rows/--cols`" + i18n.T(`，之后尺寸变了（转屏、软键盘弹出、捏合字号）就用这条命令跟上。
不带这两个开关时不会去猜终端尺寸——那是没有意义的 80x24。`, ", and use this command whenever the size changes (rotation, soft keyboard, pinch zoom).\nWithout these flags abox does not guess the terminal size — a meaningless 80x24."),
		Example: `  abox -n ubuntu resize --rows 54 --cols 108
  abox -n ubuntu resize --session 2 --rows 54 --cols 108`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := needName(name, cmd); err != nil {
				return err
			}
			if rows < 1 || rows > maxSessionSize || cols < 1 || cols > maxSessionSize {
				return i18n.Errorf("--rows 与 --cols 需要在 1-%d 之间，收到 rows=%d cols=%d", "--rows and --cols must be between 1 and %d, got rows=%d cols=%d",
					maxSessionSize, rows, cols)
			}
			return daemon.ResizeSession(name, session, cols, rows)
		},
	}
	nameFlag(cmd, &name)
	cmd.Flags().StringVar(&session, "session", "0", i18n.T("会话号（默认 0，即 enter 的主会话）", "session id (default 0, the main enter session)"))
	cmd.Flags().IntVar(&rows, "rows", 0, i18n.T("窗口行数（必填）", "terminal rows (required)"))
	cmd.Flags().IntVar(&cols, "cols", 0, i18n.T("窗口列数（必填）", "terminal columns (required)"))
	return cmd
}

// maxSessionSize 是 --rows/--cols 的上限：仿真器按行列数分配行缓冲，
// 一个手抖打成的 100000 会把内存吃掉一大截，而真实屏幕不可能那么大。
const maxSessionSize = 4096

// validSize 校验显式给的 --rows/--cols；0 表示「没给」，交给终端尺寸去兜。
func validSize(kind string, v int) error {
	if v == 0 {
		return nil
	}
	if v < 0 || v > maxSessionSize {
		return i18n.Errorf("--%s 需要在 1-%d 之间，收到 %d", "--%s must be between 1 and %d, got %d", kind, maxSessionSize, v)
	}
	return nil
}

// sessionSize 定一次会话的初始窗口尺寸：显式给的 --rows/--cols 优先，其次问自己的终端
// （真 tty 场景），最后才是 80x24。
//
// App 与网页终端都是管道客户端，abox 问不到它们的真实尺寸——`--rows/--cols` 加
// `abox resize` 就是那条缺失的通道，否则容器里的 PTY 永远停在 80x24，
// vim 会按错误尺寸重画（状态行画在屏幕中间那种错位）。
func sessionSize(rowsFlag, colsFlag int) (cols, rows int) {
	if rowsFlag > 0 && colsFlag > 0 {
		return colsFlag, rowsFlag
	}
	return winsize()
}

// buildArgv 把位置参数还原成命令。-- 之前是 abox 的开关，之后全是命令内容。
func buildArgv(args []string, dashIdx int) []string {
	if len(args) == 0 {
		return nil
	}
	// 兼容 abox exec -n x "ls -la | wc"（没有 --，但整体是一段命令）
	if dashIdx < 0 {
		if len(args) == 1 && needsShell(args[0]) {
			return []string{"/bin/sh", "-c", args[0]}
		}
		return args
	}
	if len(args) == 1 && needsShell(args[0]) {
		return []string{"/bin/sh", "-c", args[0]}
	}
	return args
}

// needsShell 判断一条命令是否需要交给容器内的 shell。
func needsShell(s string) bool {
	return strings.ContainsAny(s, " |&;<>$\t")
}

// dialSession 连到实例的会话进程。exec/enter/shell 直连 holder，字节不经守护进程中转。
func dialSession(name string) (*wire.Conn, error) {
	sock, err := inst.SessionSocket(name)
	if err != nil {
		return nil, err
	}
	c, err := net.DialTimeout("unix", sock, 2*time.Second)
	if err != nil {
		if m, lerr := inst.Load(name); lerr != nil {
			return nil, i18n.Errorf("没有别名 %q 的实例（abox ps 看已有实例）；", "no instance with alias %q (see abox ps for existing instances);"+
				i18n.T("启动：abox start -r <rootfs 目录> -n %s\n%s", "Start with: abox start -r <rootfs directory> -n %s\n%s"), name, name, strings.Join(stateDirNotes(), "\n"))
		} else if !m.Running() {
			return nil, i18n.Errorf("实例 %q 已停止；先 abox start -r %s -n %s", "Instance %q is stopped; start it first: abox start -r %s -n %s", name, m.Image, name)
		}
		return nil, i18n.Errorf("实例 %q 在运行，但连不上它的会话进程: %w", "Instance %q is running, but cannot connect to its session process: %w", name, err)
	}
	return wire.NewConn(c), nil
}

// sessionOp 是 exec / enter / shell 的公共流程：发请求、双向转发、等退出。
// 返回容器内进程的退出码。
func sessionOp(name string, req wire.Request, jsonOut bool) int {
	conn, err := dialSession(name)
	if err != nil {
		fmt.Fprintf(os.Stderr, "abox: %v\n", err)
		return 1
	}
	defer conn.Close()
	start := time.Now()
	if err := conn.WriteJSON(wire.FrameReq, req); err != nil {
		fmt.Fprintf(os.Stderr, "abox: %v\n", err)
		return 1
	}
	ev, err := conn.ReadEvent()
	if err != nil {
		i18n.Fprintf(os.Stderr, "abox: 会话启动失败: %v\n", "abox: failed to start session: %v\n", err)
		return 1
	}
	if ev.Kind == wire.KindError {
		fmt.Fprintf(os.Stderr, "abox: %s\n", ev.Message)
		return 1
	}

	var outBuf, errBuf []byte
	code := 0
	restore := enterRawMode(req.Tty)
	defer restore()

	inputDone := make(chan struct{})
	go func() {
		defer close(inputDone)
		pumpInput(conn, req.Tty)
	}()
	// 交互会话的 stdin 结束只代表客户端要分离：收完尾巴就走，会话本身继续存活。
	drain := make(chan struct{})
	go func() {
		<-inputDone
		if req.Tty {
			time.Sleep(400 * time.Millisecond)
			close(drain)
		}
	}()
	stopWinch := watchWinsize(conn, req.Tty)
	defer stopWinch()

	frames := make(chan wire.Frame, 8)
	readErr := make(chan error, 1)
	go func() {
		for {
			t, payload, err := conn.ReadFrame()
			if err != nil {
				readErr <- err
				return
			}
			frames <- wire.Frame{Type: t, Payload: payload}
		}
	}()

	// 行内刷新（\r 进度条）合并：包管理器（apt / apk / dnf / xbps 等）用
	// "\r<空格>\r" 清行、隔几十毫秒再 "\r<新进度>\r" 重画同一行，是两次独立 write。
	// 若逐帧透传，App 终端会在两帧之间把「只清了半行」的残缺态画出来，表现为进度条
	// 一闪一闪。把连续的 \r 刷新帧攒一小段时间合并成一次写出，让终端一次渲染出完整
	// 的新进度；带 \n 的普通输出仍立即透传，不影响交互式回显与正常命令输出。
	var pendingRefresh []byte
	var refreshTimer *time.Timer
	var refreshC <-chan time.Time
	var refreshFirst time.Time
	flushRefresh := func() {
		if len(pendingRefresh) > 0 {
			_, _ = os.Stdout.Write(pendingRefresh)
			pendingRefresh = nil
		}
		if refreshTimer != nil {
			refreshTimer.Stop()
			refreshTimer = nil
			refreshC = nil
		}
	}
	defer flushRefresh()

	sessionCap := time.NewTimer(24 * time.Hour)
	defer sessionCap.Stop()
	for {
		select {
		case f := <-frames:
			switch f.Type {
			case wire.FrameStdout:
				if jsonOut {
					outBuf = append(outBuf, f.Payload...)
				} else if isInlineRefresh(f.Payload) && len(pendingRefresh)+len(f.Payload) <= 256<<10 {
					if len(pendingRefresh) == 0 {
						refreshFirst = time.Now()
					}
					pendingRefresh = append(pendingRefresh, f.Payload...)
					wait := refreshIdle
					if time.Since(refreshFirst) >= refreshCap {
						wait = 0
					}
					if refreshTimer == nil {
						refreshTimer = time.NewTimer(wait)
						refreshC = refreshTimer.C
					} else {
						refreshTimer.Reset(wait)
					}
				} else {
					flushRefresh()
					_, _ = os.Stdout.Write(f.Payload)
				}
			case wire.FrameStderr:
				flushRefresh()
				if jsonOut {
					errBuf = append(errBuf, f.Payload...)
				} else {
					_, _ = os.Stderr.Write(f.Payload)
				}
			case wire.FrameEvent:
				flushRefresh()
				var ev wire.Event
				if json.Unmarshal(f.Payload, &ev) == nil && ev.Kind == wire.KindExit {
					code = ev.Code
					if jsonOut {
						printJSON(ev, outBuf, errBuf, time.Since(start))
					} else if ev.Message != "" && ev.Code != 0 {
						fmt.Fprintf(os.Stderr, "\nabox: %s\n", ev.Message)
					}
					return code
				}
			}
		case <-refreshC:
			flushRefresh()
		case <-drain:
			if jsonOut {
				printJSON(wire.Event{Kind: wire.KindExit, Code: code, Session: ev.Session},
					outBuf, errBuf, time.Since(start))
			}
			return code
		case err := <-readErr:
			if !errors.Is(err, io.EOF) {
				i18n.Fprintf(os.Stderr, "abox: 连接中断: %v\n", "abox: connection interrupted: %v\n", err)
			}
			if jsonOut {
				printJSON(wire.Event{Kind: wire.KindExit, Code: code}, outBuf, errBuf, time.Since(start))
			}
			return code
		case <-sessionCap.C:
			fmt.Fprintln(os.Stderr, i18n.T("abox: 会话超过 24 小时未结束，主动断开", "abox: session has been open over 24 hours, disconnecting"))
			return code
		}
	}
}

const (
	// refreshIdle 是行内刷新帧的空闲合并窗口：相邻两次 \r 刷新（如清行与重绘）
	// 落在窗口内就合并为一次写出，避免终端渲染中间残缺态。
	refreshIdle = 70 * time.Millisecond
	// refreshCap 保证持续刷新的进度条最多攒这么久就输出一次，不会停住不动。
	refreshCap = 250 * time.Millisecond
)

// isInlineRefresh 报告 p 是否是行内刷新片段：含 \r 或 DECSC/DECRC（\e7 / \e8），
// 且不含 \n。典型是进度条用 "\r<空格>\r" 清行、"\r<新进度>\r" 重画同一行，
// 或 apk 用 "\e7...\e8\e[0K" 覆盖同一行。含 \n 的普通输出不合并，
// 保证命令行回显与常规输出即时到达。
func isInlineRefresh(p []byte) bool {
	refresh := false
	for i := 0; i < len(p); i++ {
		b := p[i]
		if b == '\n' {
			return false
		}
		if b == '\r' || (b == 0x1b && i+1 < len(p) && (p[i+1] == '7' || p[i+1] == '8')) {
			refresh = true
		}
	}
	return refresh
}

// pumpInput 转发本地 stdin；EOF 不代表会话该结束。
func pumpInput(conn *wire.Conn, tty bool) {
	buf := make([]byte, 32<<10)
	for {
		n, err := os.Stdin.Read(buf)
		if n > 0 {
			if werr := conn.WriteFrame(wire.FrameStdin, buf[:n]); werr != nil {
				return
			}
		}
		if err != nil {
			if !tty {
				// 非交互：空帧表示输入结束，让远端命令收到 EOF
				_ = conn.WriteFrame(wire.FrameStdin, nil)
			}
			return
		}
	}
}

// watchWinsize 把终端尺寸变化同步给会话。
func watchWinsize(conn *wire.Conn, tty bool) func() {
	if !tty || !term.IsTerminal(int(os.Stdin.Fd())) {
		return func() {}
	}
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, unix.SIGWINCH)
	stop := make(chan struct{})
	go func() {
		for {
			select {
			case <-ch:
				cols, rows := winsize()
				_ = conn.WriteJSON(wire.FrameWinch, wire.Winch{Cols: cols, Rows: rows})
			case <-stop:
				signal.Stop(ch)
				return
			}
		}
	}()
	return func() { close(stop) }
}

func winsize() (cols, rows int) {
	ws, err := unix.IoctlGetWinsize(int(os.Stdin.Fd()), unix.TIOCGWINSZ)
	if err != nil || ws.Col == 0 || ws.Row == 0 {
		return 80, 24
	}
	return int(ws.Col), int(ws.Row)
}

// enterRawMode 在交互会话时把终端切到原始模式，返回恢复函数。
func enterRawMode(tty bool) func() {
	if !tty || !term.IsTerminal(int(os.Stdin.Fd())) {
		return func() {}
	}
	old, err := term.MakeRaw(int(os.Stdin.Fd()))
	if err != nil {
		return func() {}
	}
	return func() { _ = term.Restore(int(os.Stdin.Fd()), old) }
}

// printJSON 输出给外部程序消费的单行结果。
func printJSON(ev wire.Event, stdout, stderr []byte, d time.Duration) {
	out := map[string]any{
		"ok":           ev.Code == 0,
		"code":         ev.Code,
		"stdout":       string(stdout),
		"stderr":       string(stderr),
		"duration_ms":  d.Milliseconds(),
		"session":      ev.Session,
		"message":      ev.Message,
		"abox_version": Version,
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(out)
}
