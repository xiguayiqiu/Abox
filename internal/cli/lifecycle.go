package cli

import (
	"abox/internal/i18n"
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
	"abox/internal/uml"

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
		Use:   i18n.T("stop -n <别名> | stop all", "stop -n <alias> | stop all"),
		Short: i18n.T("停止实例并回收容器进程与挂载", "Stop an instance and reclaim container processes and mounts"),
		Long: i18n.T(`停止实例：让 holder 结束会话进程，再卸载容器里的子挂载（dev/proc/sys/tmp 等），并清除该别名的登记。

守护进程已经被 kill -9 或断电的情况下，本命令同样会把残留回收干净；
旧版本（网络隔离还在时）留下的 veth 与 NAT 链也会一并清掉。
别名写 all（或加 --all）就一次停掉所有还在运行/starting/残留状态的实例。

停止成功后默认会清除该别名的登记（instances/<别名>/ 目录），所以 abox ps 立刻干净、
也不会留下「已停止但还挂着」的噪音。要保留 meta.json 与日志用于排查就加 --keep，
之后 abox ps -a 能看到它们；对已经停止的别名再执行一次 stop 就是清除登记。`, "Stops an instance: ends the holder's session process, unmounts container submounts (dev/proc/sys/tmp, etc.), and clears the alias registration.\n\nEven if the daemon was killed with kill -9 or the device lost power, this command reclaims leftovers;\nveth and NAT chains left by older versions (when isolated networking existed) are also cleaned up.\nUse alias all (or --all) to stop every running/starting/leftover instance at once.\n\nOn success the alias registration (instances/<alias>/) is cleared by default, so abox ps is clean right away\nwith no \"stopped but still mounted\" noise. Pass --keep to retain meta.json and logs for troubleshooting\n(visible with abox ps -a); running stop again on an already stopped alias clears the registration."),
		Args: cobra.RangeArgs(0, 1),
		Example: i18n.T(`  abox stop -n ubuntu
  abox stop ubuntu        # 别名也可以直接写在后面
  abox stop all           # 一次停干净
  abox stop -n ubuntu --keep   # 停止但保留登记与日志（abox ps -a 可见）`, "  abox stop -n ubuntu\n  abox stop ubuntu        # the alias can also be given directly\n  abox stop all           # stop everything at once\n  abox stop -n ubuntu --keep   # stop but keep registration and logs (visible with abox ps -a)"),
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
	cmd.Flags().BoolVar(&all, "all", false, i18n.T("停止所有实例（等价于 abox stop all）", "Stop all instances (equivalent to abox stop all)"))
	cmd.Flags().DurationVar(&waitFor, "wait", 20*time.Second, i18n.T("等待优雅停止的上限", "Maximum wait for graceful stop"))
	cmd.Flags().BoolVar(&forceKill, "force", false, i18n.T("跳过守护进程，直接强制回收", "Skip the daemon and force cleanup directly"))
	cmd.Flags().BoolVarP(&keep, "keep", "k", false, i18n.T("保留登记与日志（默认停止后清除，让 abox ps 干净）", "Keep registration and logs (cleared on stop by default so abox ps stays clean)"))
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
			i18n.Printf("实例 %s 的进程已不在（pid=%d/%d），回收残留资源\n", "Processes of instance %s are gone (pid=%d/%d), reclaiming leftover resources\n",
				m.Name, m.DaemonPid, m.HolderPid)
			if err := requireRoot(); err != nil {
				return err
			}
			daemon.ResetProgress(m.Name)
			err := daemon.Cleanup(m)
			daemon.FlushProgress(m.Name)
			if err != nil {
				return err
			}
			forget(m, keep)
			return nil
		case daemon.Residue(m):
			// 状态 stopped 但挂载/loop/网络还在：崩溃或断电留下的残留。
			i18n.Printf("实例 %s 已停止但还有残留资源，回收中\n", "Instance %s is stopped but still has leftover resources, reclaiming\n", m.Name)
			if err := requireRoot(); err != nil {
				return err
			}
			daemon.ResetProgress(m.Name)
			err := daemon.Cleanup(m)
			daemon.FlushProgress(m.Name)
			if err != nil {
				return err
			}
			forget(m, keep)
			return nil
		default:
			i18n.Printf("实例 %s 已是停止状态\n", "Instance %s is already stopped\n", m.Name)
			forget(m, keep) // 对已停止的别名再 stop 一次，就是清除登记
			return nil
		}
	}
	if err := requireRoot(); err != nil {
		return err
	}
	if forceKill {
		daemon.ResetProgress(m.Name)
		err := daemon.Cleanup(m)
		daemon.FlushProgress(m.Name)
		if err != nil {
			return err
		}
		forget(m, keep)
		return nil
	}
	i18n.Printf("停止实例 %s ...\n", "Stopping instance %s ...\n", m.Name)
	if err := daemon.Stop(m.Name, waitFor); err != nil {
		return err
	}
	i18n.Printf("实例 %s 已停止：容器子挂载已回收\n", "Instance %s stopped: container submounts reclaimed\n", m.Name)
	forget(m, keep)
	return nil
}

// forget 处理「停止之后登记怎么办」。
//
// 默认清除：残留的 stopped 条目既让 abox ps 变吵，又会在 ABOX_HOME 变更后
// 被当成幽灵别名反复回收。保留（--keep）时把日志位置说清楚，方便排查。
func forget(m *inst.Meta, keep bool) {
	if keep {
		i18n.Printf("  保留登记：meta.json 与日志在 %s（abox ps -a 可见）\n", "  Registration kept: meta.json and logs in %s (visible with abox ps -a)\n", inst.Dir(m.Name))
		return
	}
	if ok, why := daemon.Forget(m); !ok {
		i18n.Printf("  保留登记：%s\n", "  Registration kept: %s\n", why)
		return
	}
	i18n.Printf("  已清除登记：abox ps 不再列出 %s\n", "  Registration cleared: abox ps no longer lists %s\n", m.Name)
}

// stopAll 一次停掉所有不在停止态的实例，并把结果汇总出来。
func stopAll(waitFor time.Duration, forceKill, keep bool) error {
	list, err := inst.List()
	if err != nil {
		return err
	}
	targets := stopTargets(list, daemon.Residue)
	if len(targets) == 0 {
		i18n.Printf("没有在运行或有残留的实例（状态目录 %s）\n", "No running or leftover instances (state directory %s)\n", inst.Home())
		return nil
	}
	names := make([]string, 0, len(targets))
	for _, m := range targets {
		names = append(names, m.Name)
	}
	i18n.Printf("停止全部实例（%d 个：%s）\n", "Stopping all instances (%d: %s)\n", len(targets), strings.Join(names, ", "))
	failed := make([]string, 0, len(targets))
	for _, m := range targets {
		if err := stopOne(m, waitFor, forceKill, keep); err != nil {
			failed = append(failed, m.Name)
			i18n.Printf("  实例 %s 停止失败: %v\n", "  Failed to stop instance %s: %v\n", m.Name, err)
		}
	}
	left := 0
	if after, lerr := inst.List(); lerr == nil {
		left = countRunning(after)
	}
	i18n.Printf("已停止 %d 个，失败 %d 个；现在还有 %d 个在运行\n", "Stopped %d, failed %d; %d still running\n", len(targets)-len(failed), len(failed), left)
	if len(failed) > 0 {
		return i18n.Errorf("这些别名没能停止：%s；先看 abox doctor，再试 abox stop all --force", "These aliases could not be stopped: %s; check abox doctor first, then try abox stop all --force",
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
		Short:   i18n.T("列出实例与运行状态", "List instances and their running state"),
		Args:    cobra.NoArgs,
		Example: i18n.T(`  abox ps
  abox ps -a            # 也显示已停止但保留登记的别名
  abox ps -j            # 给外部程序用的 JSON`, "  abox ps\n  abox ps -a            # also show stopped aliases with registration kept\n  abox ps -j            # JSON for external programs"),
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
					i18n.Printf("没有在运行或有残留的实例（另有 %d 个保留登记的停止条目：abox ps -a）\n", "No running or leftover instances (%d stopped entries with registration kept: abox ps -a)\n", hidden)
					return nil
				}
				fmt.Println(i18n.T("还没有实例。创建一个：abox start -r <rootfs 目录> -n <别名>", "No instances yet. Create one: abox start -r <rootfs directory> -n <alias>"))
				printStateDirNotes()
				return nil
			}
			w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, i18n.T("别名\t模式\t状态\t网络\t来源\t会话\tholder\t创建时间", "Alias\tMode\tState\tNetwork\tSource\tSessions\tholder\tCreated"))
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
				fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%d\t%s\n", m.Name, m.ModeLabel(), state, netLabelShort(m.Net),
					shorten(sourceShown(m), 34), sessions, m.HolderPid, m.CreatedAt.Format("01-02 15:04"))
			}
			_ = w.Flush()
			if hidden > 0 {
				i18n.Printf("（已隐藏 %d 个停止条目：abox ps -a 查看全部）\n", "(%d stopped entries hidden: abox ps -a shows all)\n", hidden)
			}
			if running := countRunning(visible); running > 0 {
				hint(i18n.T("进入实例：abox -n <别名> enter；停止并清除登记：abox stop -n <别名>", "Enter instance: abox -n <alias> enter; stop and clear registration: abox stop -n <alias>"))
			}
			return nil
		},
	}
	cmd.Flags().BoolVarP(&jsonOut, "json", "j", false, i18n.T("输出 JSON", "Output JSON"))
	cmd.Flags().BoolVarP(&showAll, "all", "a", false, i18n.T("也显示已停止但保留登记的别名", "Also show stopped aliases whose registration is kept"))
	return cmd
}

// newStatusCmd 单个实例的详情。
func newStatusCmd() *cobra.Command {
	var (
		name    string
		jsonOut bool
	)
	cmd := &cobra.Command{
		Use:   i18n.T("status -n <别名>", "status -n <alias>"),
		Short: i18n.T("查看实例详情与会话列表", "Show instance details and session list"),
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
	cmd.Flags().StringVarP(&name, "name", "n", "", i18n.T("运行别名", "Run alias"))
	cmd.Flags().BoolVarP(&jsonOut, "json", "j", false, i18n.T("输出 JSON", "Output JSON"))
	return cmd
}

// isolationLine 把实例的进程隔离状态压成一行。
//
// 「没起来」和「设备没有这个能力」是两件事：前者是路径或内核的限制，
// 原文给全，别压成一句「未启用」。
func isolationLine(iso *inst.Isolation) string {
	if iso.Guard {
		line := i18n.T("已启用：跨 cgroup 的 kill/ptrace 等会被拒绝", "Enabled: cross-cgroup kill/ptrace etc. are denied")
		if iso.Cgroup != "" {
			line += i18n.T("（cgroup ", " (cgroup ") + iso.Cgroup + i18n.T("）", ")")
		}
		return line
	}
	if iso.Reason != "" {
		return i18n.T("未启用：", "Disabled:") + iso.Reason
	}
	return i18n.T("未启用", "Disabled")
}

func printStatus(m *inst.Meta, state string, sessions []struct {
	ID      string `json:"id"`
	Pid     int    `json:"pid"`
	Tty     bool   `json:"tty"`
	Command string `json:"command"`
	Clients int    `json:"clients"`
	Buffer  int    `json:"buffered"`
}) {
	i18n.Printf("别名      %s\n", "Alias      %s\n", m.Name)
	i18n.Printf("模式      %s\n", "Mode      %s\n", m.ModeLabel())
	if m.UmlKernel != "" {
		i18n.Printf("UML 内核  %s\n", "UML kernel  %s\n", m.UmlKernel)
	}
	if m.IsUML() {
		if m.Cpus > 0 {
			i18n.Printf("CPU 核数  %d\n", "CPU cores  %d\n", m.Cpus)
		} else {
			i18n.Printf("CPU 核数  %d（默认）\n", "CPU cores  %d (default)\n", uml.MaxCpus())
		}
	}
	i18n.Printf("状态      %s\n", "State      %s\n", state)
	fmt.Printf("rootfs    %s\n", img.DirSummary(m.Image))
	i18n.Printf("网络      %s\n", "Network    %s\n", netLabel(m.Net))
	if m.DegradeNote != "" {
		i18n.Printf("退让      %s\n", "Fallback   %s\n", m.DegradeNote)
	}
	if iso := inst.LoadIsolation(m.Name); iso != nil {
		i18n.Printf("进程隔离  %s\n", "Isolation  %s\n", isolationLine(iso))
	}
	if m.Shell != "" {
		fmt.Printf("Shell     %s\n", m.Shell)
	}
	if m.User != "" && m.User != "root" {
		i18n.Printf("用户      %s\n", "User       %s\n", m.User)
	}
	if line := initLine(m); line != "" {
		i18n.Printf("自启      %s\n", "Init       %s\n", line)
	}
	if len(m.Ports) > 0 {
		i18n.Printf("暴露端口  %s\n", "Ports      %s\n", portLine(m.Ports))
	}
	if len(m.Shares) > 0 {
		i18n.Printf("共享      %s\n", "Shares     %s\n", shareLine(m.Shares))
	}
	i18n.Printf("进程      daemon=%d holder=%d\n", "Processes  daemon=%d holder=%d\n", m.DaemonPid, m.HolderPid)
	i18n.Printf("目录      %s\n", "Directory  %s\n", inst.Dir(m.Name))
	if m.LastError != "" {
		i18n.Printf("上次失败  %s\n", "Last error %s\n", m.LastError)
	}
	if state != "running" {
		i18n.Printf("\n启动它：abox start -r %s -n %s\n", "\nStart it: abox start -r %s -n %s\n", m.Image, m.Name)
		return
	}
	if len(sessions) == 0 {
		i18n.Printf("会话      无（abox -n %s enter 开一个）\n", "Sessions   none (abox -n %s enter to open one)\n", m.Name)
		return
	}
	sort.Slice(sessions, func(i, j int) bool { return sessions[i].ID < sessions[j].ID })
	fmt.Println(i18n.T("会话:", "Sessions:"))
	for _, s := range sessions {
		kind := i18n.T("管道", "pipe")
		if s.Tty {
			kind = i18n.T("终端", "tty")
		}
		i18n.Printf("  %-8s pid=%-7d %-4s 客户端=%d 缓冲=%dB  %s\n", "  %-8s pid=%-7d %-4s clients=%d buffer=%dB  %s\n",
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
		return i18n.T("残留", "leftover")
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
