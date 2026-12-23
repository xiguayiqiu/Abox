package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	"abox/internal/daemon"
	"abox/internal/img"
	"abox/internal/inst"
	"abox/internal/netfw"

	"github.com/spf13/cobra"
)

// newStopCmd 停止实例并回收资源。
func newStopCmd() *cobra.Command {
	var (
		name      string
		waitFor   time.Duration
		forceKill bool
		all       bool
		keep      bool
	)
	cmd := &cobra.Command{
		Use:   "stop -n <别名> | stop all",
		Short: "停止实例并回收容器进程与挂载",
		Long: `停止实例：让 holder 结束会话进程，再卸载容器里的子挂载（dev/proc/sys/tmp 等），并清除该别名的登记。

守护进程已经被 kill -9 或断电的情况下，本命令同样会把残留回收干净；
旧版本（网络隔离还在时）留下的 veth 与 NAT 链也会一并清掉。
别名写 all（或加 --all）就一次停掉所有还在运行/starting/残留状态的实例。

停止成功后默认会清除该别名的登记（instances/<别名>/ 目录），所以 abox ps 立刻干净、
也不会留下「已停止但还挂着」的噪音。要保留 meta.json 与日志用于排查就加 --keep，
之后 abox ps -a 能看到它们；对已经停止的别名再执行一次 stop 就是清除登记。`,
		Args: cobra.RangeArgs(0, 1),
		Example: `  abox stop -n ubuntu
  abox stop ubuntu        # 别名也可以直接写在后面
  abox stop all           # 一次停干净
  abox stop -n ubuntu --keep   # 停止但保留登记与日志（abox ps -a 可见）`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if name == "" && len(args) > 0 {
				name = args[0]
			}
			if all || strings.EqualFold(name, "all") {
				return stopAll(waitFor, forceKill, keep)
			}
			if name == "" {
				return needName(name, cmd)
			}
			m, err := inst.Load(name)
			if err != nil {
				return withStateDirNotes(err)
			}
			return stopOne(m, waitFor, forceKill, keep)
		},
	}
	nameFlag(cmd, &name)
	cmd.Flags().BoolVar(&all, "all", false, "停止所有实例（等价于 abox stop all）")
	cmd.Flags().DurationVar(&waitFor, "wait", 20*time.Second, "等待优雅停止的上限")
	cmd.Flags().BoolVar(&forceKill, "force", false, "跳过守护进程，直接强制回收")
	cmd.Flags().BoolVarP(&keep, "keep", "k", false, "保留登记与日志（默认停止后清除，让 abox ps 干净）")
	return cmd
}

// stopOne 停止单个实例。
func stopOne(m *inst.Meta, waitFor time.Duration, forceKill, keep bool) error {
	// 无论走哪条停止路径都要清掉实例的防火墙链，避免设备上留下没人认领的规则。
	defer func() { _ = netfw.Remove(m.Name) }()
	state := stateOf(m)
	if state != "running" {
		switch {
		case m.State != inst.StateStopped:
			// 元数据 running + 进程不在：把状态纠正过来并回收残留资源。
			fmt.Printf("实例 %s 的进程已不在（pid=%d/%d），回收残留资源\n",
				m.Name, m.DaemonPid, m.HolderPid)
			if err := requireRoot(); err != nil {
				return err
			}
			if err := daemon.Cleanup(m); err != nil {
				return err
			}
			forget(m, keep)
			return nil
		case daemon.Residue(m):
			// 状态 stopped 但挂载/loop/网络还在：崩溃或断电留下的残留。
			fmt.Printf("实例 %s 已停止但还有残留资源，回收中\n", m.Name)
			if err := requireRoot(); err != nil {
				return err
			}
			if err := daemon.Cleanup(m); err != nil {
				return err
			}
			forget(m, keep)
			return nil
		default:
			fmt.Printf("实例 %s 已是停止状态\n", m.Name)
			forget(m, keep) // 对已停止的别名再 stop 一次，就是清除登记
			return nil
		}
	}
	if err := requireRoot(); err != nil {
		return err
	}
	if forceKill {
		if err := daemon.Cleanup(m); err != nil {
			return err
		}
		forget(m, keep)
		return nil
	}
	fmt.Printf("停止实例 %s ...\n", m.Name)
	if err := daemon.Stop(m.Name, waitFor); err != nil {
		return err
	}
	fmt.Printf("实例 %s 已停止：容器子挂载已回收\n", m.Name)
	forget(m, keep)
	return nil
}

// forget 处理「停止之后登记怎么办」。
//
// 默认清除：残留的 stopped 条目既让 abox ps 变吵，又会在 ABOX_HOME 变更后
// 被当成幽灵别名反复回收。保留（--keep）时把日志位置说清楚，方便排查。
func forget(m *inst.Meta, keep bool) {
	if keep {
		fmt.Printf("  保留登记：meta.json 与日志在 %s（abox ps -a 可见）\n", inst.Dir(m.Name))
		return
	}
	if ok, why := daemon.Forget(m); !ok {
		fmt.Printf("  保留登记：%s\n", why)
		return
	}
	fmt.Printf("  已清除登记：abox ps 不再列出 %s\n", m.Name)
}

// stopAll 一次停掉所有不在停止态的实例，并把结果汇总出来。
func stopAll(waitFor time.Duration, forceKill, keep bool) error {
	list, err := inst.List()
	if err != nil {
		return err
	}
	targets := stopTargets(list, daemon.Residue)
	if len(targets) == 0 {
		fmt.Printf("没有在运行或有残留的实例（状态目录 %s）\n", inst.Home())
		return nil
	}
	names := make([]string, 0, len(targets))
	for _, m := range targets {
		names = append(names, m.Name)
	}
	fmt.Printf("停止全部实例（%d 个：%s）\n", len(targets), strings.Join(names, ", "))
	failed := make([]string, 0, len(targets))
	for _, m := range targets {
		if err := stopOne(m, waitFor, forceKill, keep); err != nil {
			failed = append(failed, m.Name)
			fmt.Printf("  实例 %s 停止失败: %v\n", m.Name, err)
		}
	}
	left := 0
	if after, lerr := inst.List(); lerr == nil {
		left = countRunning(after)
	}
	fmt.Printf("已停止 %d 个，失败 %d 个；现在还有 %d 个在运行\n", len(targets)-len(failed), len(failed), left)
	if len(failed) > 0 {
		return fmt.Errorf("这些别名没能停止：%s；先看 abox doctor，再试 abox stop all --force",
			strings.Join(failed, ", "))
	}
	return nil
}

// newPsCmd 列出实例。
func newPsCmd() *cobra.Command {
	var (
		jsonOut bool
		showAll bool
	)
	cmd := &cobra.Command{
		Use:     "ps",
		Aliases: []string{"ls", "list"},
		Short:   "列出实例与运行状态",
		Args:    cobra.NoArgs,
		Example: `  abox ps
  abox ps -a            # 也显示已停止但保留登记的别名
  abox ps -j            # 给外部程序用的 JSON`,
		RunE: func(cmd *cobra.Command, args []string) error {
			list, err := inst.List()
			if err != nil {
				return err
			}
			visible, hidden := visibleInstances(list, showAll)
			if jsonOut {
				list = visible
				// 空列表也要给 [] 而不是 null，外部程序可以直接当数组用
				if len(list) == 0 {
					fmt.Println("[]")
					return nil
				}
				// 每行带上这个实例的隔离状态（实例 cgroup、拦截层起没起、CPU 限额）。
				// 界面要一次拿到所有实例的隔离情况，不用为每个实例再单独发一次 status -j。
				rows := make([]map[string]any, 0, len(list))
				for _, m := range list {
					row := map[string]any{}
					if b, err := json.Marshal(m); err == nil {
						_ = json.Unmarshal(b, &row)
					}
					row["isolation"] = inst.LoadIsolation(m.Name)
					rows = append(rows, row)
				}
				data, _ := json.MarshalIndent(rows, "", "  ")
				fmt.Println(string(data))
				return nil
			}
			if len(visible) == 0 {
				if hidden > 0 {
					fmt.Printf("没有在运行或有残留的实例（另有 %d 个保留登记的停止条目：abox ps -a）\n", hidden)
					return nil
				}
				fmt.Println("还没有实例。创建一个：abox start -r <rootfs 目录> -n <别名>")
				printStateDirNotes()
				return nil
			}
			w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "别名\t状态\t网络\t来源\t会话\tholder\t创建时间")
			for _, m := range visible {
				state := displayState(m)
				sessions := "-"
				if state == "running" {
					if ss, serr := daemon.Sessions(m.Name); serr == nil {
						sessions = fmt.Sprint(len(ss))
					} else {
						sessions = "?"
					}
				}
				fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%d\t%s\n", m.Name, state, netLabelShort(m.Net),
					shorten(sourceShown(m), 34), sessions, m.HolderPid, m.CreatedAt.Format("01-02 15:04"))
			}
			_ = w.Flush()
			if hidden > 0 {
				fmt.Printf("（已隐藏 %d 个停止条目：abox ps -a 查看全部）\n", hidden)
			}
			if running := countRunning(visible); running > 0 {
				hint("进入实例：abox -n <别名> enter；停止并清除登记：abox stop -n <别名>")
			}
			return nil
		},
	}
	cmd.Flags().BoolVarP(&jsonOut, "json", "j", false, "输出 JSON")
	cmd.Flags().BoolVarP(&showAll, "all", "a", false, "也显示已停止但保留登记的别名")
	return cmd
}

// newStatusCmd 单个实例的详情。
func newStatusCmd() *cobra.Command {
	var (
		name    string
		jsonOut bool
	)
	cmd := &cobra.Command{
		Use:   "status -n <别名>",
		Short: "查看实例详情与会话列表",
		Args:  cobra.RangeArgs(0, 1),
		Example: `  abox status -n ubuntu
  abox status ubuntu -j`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if name == "" && len(args) > 0 {
				name = args[0]
			}
			if name == "" {
				return needName(name, cmd)
			}
			m, err := inst.Load(name)
			if err != nil {
				return withStateDirNotes(err)
			}
			state := stateOf(m)
			var sessions []struct {
				ID      string `json:"id"`
				Pid     int    `json:"pid"`
				Tty     bool   `json:"tty"`
				Command string `json:"command"`
				Clients int    `json:"clients"`
				Buffer  int    `json:"buffered"`
			}
			if state == "running" {
				if ss, serr := daemon.Sessions(name); serr == nil {
					for _, s := range ss {
						sessions = append(sessions, struct {
							ID      string `json:"id"`
							Pid     int    `json:"pid"`
							Tty     bool   `json:"tty"`
							Command string `json:"command"`
							Clients int    `json:"clients"`
							Buffer  int    `json:"buffered"`
						}{s.ID, s.Pid, s.Tty, s.Command, s.Clients, s.Buffered})
					}
				}
			}
			if jsonOut {
				data, _ := json.MarshalIndent(map[string]any{
					"meta": m, "state": state, "sessions": sessions,
					// 进程隔离状态：实例 cgroup 与跨 cgroup 拦截层起没起。
					"isolation": inst.LoadIsolation(name),
				}, "", "  ")
				fmt.Println(string(data))
				return nil
			}
			printStatus(m, state, sessions)
			return nil
		},
	}
	cmd.Flags().StringVarP(&name, "name", "n", "", "运行别名")
	cmd.Flags().BoolVarP(&jsonOut, "json", "j", false, "输出 JSON")
	return cmd
}

// isolationLine 把实例的进程隔离状态压成一行。
//
// 「没起来」和「设备没有这个能力」是两件事：前者是路径或内核的限制，
// 原文给全，别压成一句「未启用」。
func isolationLine(iso *inst.Isolation) string {
	if iso.Guard {
		line := "已启用：跨 cgroup 的 kill/ptrace 等会被拒绝"
		if iso.Cgroup != "" {
			line += "（cgroup " + iso.Cgroup + "）"
		}
		return line
	}
	if iso.Reason != "" {
		return "未启用：" + iso.Reason
	}
	return "未启用"
}

func printStatus(m *inst.Meta, state string, sessions []struct {
	ID      string `json:"id"`
	Pid     int    `json:"pid"`
	Tty     bool   `json:"tty"`
	Command string `json:"command"`
	Clients int    `json:"clients"`
	Buffer  int    `json:"buffered"`
}) {
	fmt.Printf("别名      %s\n", m.Name)
	fmt.Printf("状态      %s\n", state)
	fmt.Printf("rootfs    %s\n", img.DirSummary(m.Image))
	fmt.Printf("网络      %s\n", netLabel(m.Net))
	if m.DegradeNote != "" {
		fmt.Printf("退让      %s\n", m.DegradeNote)
	}
	if iso := inst.LoadIsolation(m.Name); iso != nil {
		fmt.Printf("进程隔离  %s\n", isolationLine(iso))
	}
	if m.Shell != "" {
		fmt.Printf("Shell     %s\n", m.Shell)
	}
	if m.User != "" && m.User != "root" {
		fmt.Printf("用户      %s\n", m.User)
	}
	if line := initLine(m); line != "" {
		fmt.Printf("自启      %s\n", line)
	}
	if len(m.Ports) > 0 {
		fmt.Printf("暴露端口  %s\n", portLine(m.Ports))
	}
	if len(m.Shares) > 0 {
		fmt.Printf("共享      %s\n", shareLine(m.Shares))
	}
	fmt.Printf("进程      daemon=%d holder=%d\n", m.DaemonPid, m.HolderPid)
	fmt.Printf("目录      %s\n", inst.Dir(m.Name))
	if m.LastError != "" {
		fmt.Printf("上次失败  %s\n", m.LastError)
	}
	if state != "running" {
		fmt.Printf("\n启动它：abox start -r %s -n %s\n", m.Image, m.Name)
		return
	}
	if len(sessions) == 0 {
		fmt.Printf("会话      无（abox -n %s enter 开一个）\n", m.Name)
		return
	}
	sort.Slice(sessions, func(i, j int) bool { return sessions[i].ID < sessions[j].ID })
	fmt.Println("会话:")
	for _, s := range sessions {
		kind := "管道"
		if s.Tty {
			kind = "终端"
		}
		fmt.Printf("  %-8s pid=%-7d %-4s 客户端=%d 缓冲=%dB  %s\n",
			s.ID, s.Pid, kind, s.Clients, s.Buffer, s.Command)
	}
}

// visibleInstances 按 abox ps 的默认口径过滤：干净停止的条目只在 -a 时显示。
//
// 之所以默认隐藏：abox stop 已经清掉了资源，留在列表里只会让人以为还有东西在跑。
// 但「状态写着 stopped 却还占着挂载/loop/旧 veth」必须显示出来，
// 否则崩溃或断电留下的资源就成了看不见的幽灵。
func visibleInstances(list []*inst.Meta, showAll bool) ([]*inst.Meta, int) {
	out := make([]*inst.Meta, 0, len(list))
	hidden := 0
	for _, m := range list {
		if cleanStopped(m) && !showAll {
			hidden++
			continue
		}
		out = append(out, m)
	}
	return out, hidden
}

// cleanStopped 判断这个别名是不是真的收尾干净了。
func cleanStopped(m *inst.Meta) bool {
	return stateOf(m) == "stopped" && !daemon.Residue(m)
}

// displayState 是 ps 表格里的状态列：干净停止叫 stopped，
// 状态是 stopped 但资源还在就叫「残留」。
func displayState(m *inst.Meta) string {
	if stateOf(m) == "stopped" && daemon.Residue(m) {
		return "残留"
	}
	return stateOf(m)
}

// sourceShown 给 ps 表格用：带个尾斜杠，一眼看出来源是目录。
func sourceShown(m *inst.Meta) string {
	return strings.TrimRight(m.Image, "/") + "/"
}

// instanceNames 给 --name 补全用。
func instanceNames() ([]string, error) {
	list, err := inst.List()
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(list))
	for _, m := range list {
		out = append(out, m.Name)
	}
	return out, nil
}

// stopTargets 挑出 abox stop all 需要处理的别名：还在跑/正在启动/状态残留的，
// 以及状态是 stopped 但仍占着挂载或 loop 的（崩溃、断电留下的）。
func stopTargets(list []*inst.Meta, residue func(*inst.Meta) bool) []*inst.Meta {
	out := make([]*inst.Meta, 0, len(list))
	for _, m := range list {
		if stateOf(m) != "stopped" || (residue != nil && residue(m)) {
			out = append(out, m)
		}
	}
	return out
}

func countRunning(list []*inst.Meta) int {
	n := 0
	for _, m := range list {
		if stateOf(m) == "running" {
			n++
		}
	}
	return n
}

// stateOf 以“进程是否真的在跑”为准，而不是只看元数据里的 state 字段。
//
// 断电或 kill -9 之后 meta.json 会停在 running，此时必须显示 stale，
// 否则 start 说在运行、stop 说已停止，用户没有任何出路。
func stateOf(m *inst.Meta) string {
	switch {
	case m.Running():
		return "running"
	case m.Starting():
		return "starting"
	case m.State != inst.StateStopped:
		return "stale"
	}
	return "stopped"
}

func shareLine(shares []inst.Share) string {
	out := make([]string, 0, len(shares))
	for _, s := range shares {
		if s.Host == s.Guest {
			out = append(out, s.Host)
		} else {
			out = append(out, s.Host+" -> "+s.Guest)
		}
	}
	return strings.Join(out, ", ")
}

func shorten(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return "..." + s[len(s)-n+3:]
}
