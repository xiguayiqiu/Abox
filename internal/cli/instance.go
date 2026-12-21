package cli

import (
	"abox/internal/daemon"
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
		Use:     "exec -n <别名> -- <命令> [参数...]",
		Aliases: []string{"e"},
		Short:   "在已启动的实例里执行命令",
		Long: `在实例里执行一条命令，输出走 stdout/stderr，退出码原样透传。

也支持 PRD 写法 abox -n <别名> exec=<命令> [参数...]，两种写法等价。
命令整体被引号包成一段、或含管道与重定向时，交给容器内的 /bin/sh -c 执行。`,
		Example: `  abox -n ubuntu exec=uname -a
  abox -n ubuntu exec='cat /etc/os-release | head -3'
  abox exec -n ubuntu -- ls -la /root
  abox -n ubuntu exec='ps aux' -j          # 单行 JSON，给网站和 App 用
  abox -n ubuntu exec='echo hi' --tty      # 需要伪终端的程序`,
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := needName(name, cmd); err != nil {
				return err
			}
			argv := buildArgv(args, cmd.ArgsLenAtDash())
			if len(argv) == 0 {
				return errors.New("需要命令，例如 abox -n ubuntu exec=uname -a")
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
	cmd.Flags().IntVar(&rowsFlag, "rows", 0, "窗口行数（管道客户端用得上；默认问自己的终端）")
	cmd.Flags().IntVar(&colsFlag, "cols", 0, "窗口列数（同上）")
	cmd.Flags().BoolVarP(&jsonOut, "json", "j", false, "输出单个 JSON 对象（含 stdout/stderr/code）")
	cmd.Flags().BoolVar(&tty, "tty", false, "给命令一个伪终端")
	cmd.Flags().StringVar(&cwd, "cwd", "", "容器内工作目录（默认 /）")
	cmd.Flags().StringArrayVar(&env, "env", nil, "附加环境变量 KEY=VALUE，可重复")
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
		Use:     "enter -n <别名>",
		Aliases: []string{"in"},
		Short:   "进入实例的 shell 提示符",
		Long: `接上（或新建）实例的主交互会话，会话号固定为 0。

退出 shell 或按 Ctrl-D 只会离开终端，实例本身继续运行；
再执行一次同样的命令就会接回同一个会话，并回放最近的输出。

默认以实例启动时的默认用户（abox start 的 -u）登录；用 -u 可以换成容器里的
另一个账号（或数字 uid），只对这一次会话生效，不改变实例默认。`,
		Example: `  abox -n ubuntu enter
  abox enter -n ubuntu --shell zsh
  abox enter -n ubuntu -u alice     # 以容器里的 alice 登录
  abox -n ubuntu shell 3     # 另开一个会话，互不干扰`,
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
	cmd.Flags().StringVar(&session, "session", "0", "会话号（默认 0，即主会话）")
	cmd.Flags().IntVar(&rowsFlag, "rows", 0, "窗口行数（管道客户端用得上；默认问自己的终端）")
	cmd.Flags().IntVar(&colsFlag, "cols", 0, "窗口列数（同上）")
	cmd.Flags().StringVar(&shell, "shell", "", "本次会话使用的 shell，默认按实例元数据或容器内探测")
	cmd.Flags().StringVarP(&user, "user", "u", "", "以容器里的这个账号登录（用户名或数字 uid；空 = 实例默认用户）")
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
		Use:     "shell [会话号] -n <别名>",
		Aliases: []string{"sh"},
		Short:   "建立或接回一个交互式 shell 会话",
		Long: `建立或接回交互式 shell 会话，会话号缺省为 1。

同一个会话号只有一个 shell：客户端断开后它继续运行，重连时会回放最近的输出
（上限 256KB），适合在多个终端之间来回切，或者接上被 ssh 掉线打断的会话。`,
		Example: `  abox -n ubuntu shell        # 会话 1
  abox -n ubuntu shell 2      # 会话 2
  abox -n ubuntu shell 2      # 再次执行：接回会话 2 并回放历史`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := needName(name, cmd); err != nil {
				return err
			}
			id := "1"
			if len(args) == 1 {
				if !isNum(args[0]) {
					return fmt.Errorf("会话号必须是数字，收到 %q", args[0])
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
	cmd.Flags().StringVar(&shell, "shell", "", "本次会话使用的 shell，默认按实例元数据或容器内探测")
	cmd.Flags().IntVar(&rowsFlag, "rows", 0, "窗口行数（管道客户端用得上；默认问自己的终端）")
	cmd.Flags().IntVar(&colsFlag, "cols", 0, "窗口列数（同上）")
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
		Use:   "resize -n <别名> --rows <行> --cols <列>",
		Short: "把窗口尺寸同步给正在运行的会话",
		Long: `改一个在跑的交互会话的窗口大小：容器内会收到 SIGWINCH，vim 这类全屏程序自己重画。

终端 App 与网页终端都是管道客户端，abox 问不到它们的真实尺寸；建会话时用
` + "`--rows/--cols`" + `，之后尺寸变了（转屏、软键盘弹出、捏合字号）就用这条命令跟上。
不带这两个开关时不会去猜终端尺寸——那是没有意义的 80x24。`,
		Example: `  abox -n ubuntu resize --rows 54 --cols 108
  abox -n ubuntu resize --session 2 --rows 54 --cols 108`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := needName(name, cmd); err != nil {
				return err
			}
			if rows < 1 || rows > maxSessionSize || cols < 1 || cols > maxSessionSize {
				return fmt.Errorf("--rows 与 --cols 需要在 1-%d 之间，收到 rows=%d cols=%d",
					maxSessionSize, rows, cols)
			}
			return daemon.ResizeSession(name, session, cols, rows)
		},
	}
	nameFlag(cmd, &name)
	cmd.Flags().StringVar(&session, "session", "0", "会话号（默认 0，即 enter 的主会话）")
	cmd.Flags().IntVar(&rows, "rows", 0, "窗口行数（必填）")
	cmd.Flags().IntVar(&cols, "cols", 0, "窗口列数（必填）")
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
		return fmt.Errorf("--%s 需要在 1-%d 之间，收到 %d", kind, maxSessionSize, v)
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
			return nil, fmt.Errorf("没有别名 %q 的实例（abox ps 看已有实例）；"+
				"启动：abox start -r <rootfs 目录> -n %s\n%s", name, name, strings.Join(stateDirNotes(), "\n"))
		} else if !m.Running() {
			return nil, fmt.Errorf("实例 %q 已停止；先 abox start -r %s -n %s", name, m.Image, name)
		}
		return nil, fmt.Errorf("实例 %q 在运行，但连不上它的会话进程: %w", name, err)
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
		fmt.Fprintf(os.Stderr, "abox: 会话启动失败: %v\n", err)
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

	sessionCap := time.NewTimer(24 * time.Hour)
	defer sessionCap.Stop()
	for {
		select {
		case f := <-frames:
			switch f.Type {
			case wire.FrameStdout:
				if jsonOut {
					outBuf = append(outBuf, f.Payload...)
				} else {
					_, _ = os.Stdout.Write(f.Payload)
				}
			case wire.FrameStderr:
				if jsonOut {
					errBuf = append(errBuf, f.Payload...)
				} else {
					_, _ = os.Stderr.Write(f.Payload)
				}
			case wire.FrameEvent:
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
		case <-drain:
			if jsonOut {
				printJSON(wire.Event{Kind: wire.KindExit, Code: code, Session: ev.Session},
					outBuf, errBuf, time.Since(start))
			}
			return code
		case err := <-readErr:
			if !errors.Is(err, io.EOF) {
				fmt.Fprintf(os.Stderr, "abox: 连接中断: %v\n", err)
			}
			if jsonOut {
				printJSON(wire.Event{Kind: wire.KindExit, Code: code}, outBuf, errBuf, time.Since(start))
			}
			return code
		case <-sessionCap.C:
			fmt.Fprintln(os.Stderr, "abox: 会话超过 24 小时未结束，主动断开")
			return code
		}
	}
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
