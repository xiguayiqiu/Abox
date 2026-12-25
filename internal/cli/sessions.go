package cli

import (
	"abox/internal/i18n"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"text/tabwriter"

	"abox/internal/daemon"
	"abox/internal/wire"

	"github.com/spf13/cobra"
)

// newSessionsCmd 列出或结束实例里的交互式会话。
func newSessionsCmd() *cobra.Command {
	var (
		name    string
		jsonOut bool
		force   bool
		kill    []string
	)
	cmd := &cobra.Command{
		Use:     i18n.T("sessions -n <别名>", "sessions -n <alias>"),
		Aliases: []string{"sess"},
		Short:   i18n.T("列出或结束实例里的会话", "List or end sessions in an instance"),
		Long: i18n.T(`列出一个实例里活着的 shell 会话，或按会话号结束它们。

会话由 abox enter（固定 0 号）与 abox shell <会话号> 建立，客户端断开后继续存活。
结束会话等于「把那台终端关掉」：先给会话发 SIGHUP，撑不住再 SIGKILL，
连带它名下的前台命令一起收。实例本身的挂载和网络照旧——连实例一起清是 abox stop。`, "Lists live shell sessions in an instance, or ends them by session id.\n\nSessions are created by abox enter (always id 0) and abox shell <session id>, and survive client disconnects.\nEnding a session is like closing that terminal: send SIGHUP first, then SIGKILL if needed,\nalong with its foreground commands. The instance's mounts and network stay intact — use abox stop to remove the whole instance."),
		Example: i18n.T(`  abox sessions -n ubuntu
  abox sessions -n ubuntu -j          # JSON 数组，给 App 和脚本用
  abox sessions -n ubuntu --kill 2    # 结束会话 2
  abox sessions -n ubuntu --kill 2 --kill 3 --force`, "  abox sessions -n ubuntu\n  abox sessions -n ubuntu -j          # JSON array for apps and scripts\n  abox sessions -n ubuntu --kill 2    # end session 2\n  abox sessions -n ubuntu --kill 2 --kill 3 --force"),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := needName(name, cmd); err != nil {
				return err
			}
			if len(kill) > 0 {
				return killSessions(name, kill, force)
			}
			return listSessions(name, jsonOut)
		},
	}
	nameFlag(cmd, &name)
	cmd.Flags().BoolVarP(&jsonOut, "json", "j", false, i18n.T("输出 JSON", "Output JSON"))
	cmd.Flags().StringArrayVar(&kill, "kill", nil, i18n.T("结束这个会话号，可重复", "End this session id, repeatable"))
	cmd.Flags().BoolVar(&force, "force", false, i18n.T("跳过 SIGHUP，直接 SIGKILL", "Skip SIGHUP and send SIGKILL directly"))
	return cmd
}

func listSessions(name string, jsonOut bool) error {
	ss, err := daemon.Sessions(name)
	if err != nil {
		return withStateDirNotes(err)
	}
	if jsonOut {
		// 空列表给 [] 而不是 null，调用方可以直接当数组遍历
		if len(ss) == 0 {
			fmt.Println("[]")
			return nil
		}
		data, _ := json.MarshalIndent(ss, "", "  ")
		fmt.Println(string(data))
		return nil
	}
	if len(ss) == 0 {
		i18n.Printf("实例 %s 没有活着的会话。开一个：abox -n %s enter\n", "Instance %s has no live sessions. Open one: abox -n %s enter\n", name, name)
		return nil
	}
	sortSessions(ss)
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, i18n.T("会话号\t进程\t类型\t客户端\t缓冲\t命令", "Session\tProcess\tType\tClients\tBuffer\tCommand"))
	for _, s := range ss {
		kind := i18n.T("管道", "pipe")
		if s.Tty {
			kind = i18n.T("终端", "tty")
		}
		fmt.Fprintf(w, "%s\t%d\t%s\t%d\t%dB\t%s\n", s.ID, s.Pid, kind, s.Clients, s.Buffered,
			shorten(s.Command, 40))
	}
	_ = w.Flush()
	hint(i18n.T("接回会话：abox -n %s shell <会话号>（0 是 enter 的主会话）；结束：abox sessions -n %s --kill <会话号>", "Reconnect: abox -n %s shell <session id> (0 is the main enter session); end: abox sessions -n %s --kill <session id>"),
		name, name)
	return nil
}

func killSessions(name string, ids []string, force bool) error {
	var failed []string
	for _, id := range ids {
		if !isNum(id) {
			return i18n.Errorf("会话号必须是数字，收到 %q", "session id must be a number, got %q", id)
		}
		if err := daemon.KillSession(name, id, force); err != nil {
			failed = append(failed, id)
			i18n.Fprintf(os.Stderr, "abox: 结束会话 %s 失败: %v\n", "abox: failed to end session %s: %v\n", id, err)
			continue
		}
		i18n.Printf("已结束会话 %s（之后 abox -n %s shell %s 会新建一个）\n", "Ended session %s (abox -n %s shell %s will create a new one)\n", id, name, id)
	}
	if len(failed) > 0 {
		// 明细已经逐条打到 stderr 了，这里只负责把退出码变成非 0。
		return &exitError{code: 1}
	}
	return nil
}

// sortSessions 按会话号排，exec-* 这类非数字号排在后面。
func sortSessions(ss []wire.SessionInfo) {
	num := func(s string) int {
		n, err := strconv.Atoi(s)
		if err != nil {
			return -1
		}
		return n
	}
	sort.Slice(ss, func(i, j int) bool {
		a, b := num(ss[i].ID), num(ss[j].ID)
		if a >= 0 && b >= 0 {
			return a < b
		}
		if (a >= 0) != (b >= 0) {
			return a >= 0
		}
		return ss[i].ID < ss[j].ID
	})
}
