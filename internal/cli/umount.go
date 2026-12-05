package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"abox/internal/daemon"
	"abox/internal/inst"
	"abox/internal/loopdev"

	"github.com/spf13/cobra"
)

// newUmountCmd 卸载 abox 用到的挂载与 loop 设备。
func newUmountCmd() *cobra.Command {
	var (
		name    string
		force   bool
		jsonOut bool
	)
	cmd := &cobra.Command{
		Use:     "umount [-n <别名>]",
		Aliases: []string{"unmount"},
		Short:   "卸载 abox 的挂载点并释放它占用的 loop 设备",
		Long: `把 abox 挂上去的东西摘下来：容器里的 proc/dev/tmpfs 等子挂载、ext4 的挂载点，以及镜像对应的 loop 设备。

和 stop 的分工：
  abox stop -n <别名>   正常收尾：结束会话、卸载挂载、释放 loop、清除登记
  abox umount [-n 别名] 只卸载与解绑，适合守护进程已经死了/挂住、磁盘还挂着的残留
默认不碰正在运行的实例（会打断你的 exec/shell）；要连运行中的一起强拆就加 --force。
umount 不结束会话进程、也不清除登记；要一步到位就用 abox stop。`,
		Args: cobra.RangeArgs(0, 1),
		Example: `  abox umount                # 检查所有别名，卸载留下的残留
  abox umount -n ubuntu      # 只处理 ubuntu
  abox umount ubuntu --force # 运行中的也强拆
  abox umount -j             # JSON，给外部程序`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if name == "" && len(args) > 0 {
				name = args[0]
			}
			if err := requireRoot(); err != nil {
				return err
			}
			if name != "" {
				m, err := inst.Load(name)
				if err != nil {
					return err
				}
				res, err := daemon.Umount(m, force)
				if jerr := reportUmount([]daemon.UmountResult{res}, nil, nil, jsonOut, err); jerr != nil {
					return jerr
				}
				return nil
			}
			list, err := inst.List()
			if err != nil {
				return err
			}
			var results []daemon.UmountResult
			var errs []string
			for _, m := range list {
				res, uerr := daemon.Umount(m, force)
				results = append(results, res)
				if uerr != nil {
					errs = append(errs, m.Name+": "+uerr.Error())
				} else if strings.Contains(res.Skip, "仍被占用") {
					errs = append(errs, m.Name+": "+res.Skip)
				}
			}
			mounts, loops := daemon.Strays()
			var cleaned []string
			if force && len(mounts) > 0 {
				cleaned = daemon.CleanStrays(mounts)
				mounts = nil
			}
			if err := reportUmount(results, mounts, loops, jsonOut, nil); err != nil {
				return err
			}
			if force && len(cleaned) > 0 {
				fmt.Printf("顺手卸载了没有归属的挂载：%s\n", strings.Join(cleaned, ", "))
			}
			if len(errs) > 0 {
				return errors.New(strings.Join(errs, "; "))
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "运行中的实例也强拆；顺手卸载没有归属的 instances/ 挂载")
	cmd.Flags().BoolVarP(&jsonOut, "json", "j", false, "输出 JSON")
	nameFlag(cmd, &name)
	return cmd
}

// reportUmount 渲染卸载结果。
func reportUmount(results []daemon.UmountResult, strayMounts []string, strayLoops []loopdev.Device,
	jsonOut bool, err error) error {
	if jsonOut {
		data, _ := json.MarshalIndent(map[string]any{
			"umount": results, "stray_mounts": strayMounts, "stray_loops": strayLoops,
			"error": errString(err),
		}, "", "  ")
		fmt.Println(string(data))
		if err != nil {
			return err
		}
		return nil
	}
	touched, skipped := 0, 0
	for _, r := range results {
		switch {
		case r.Skip != "":
			skipped++
			fmt.Printf("  跳过 %-12s %s\n", r.Instance, r.Skip)
			continue
		case len(r.Mounts) == 0 && len(r.Loops) == 0:
			continue
		}
		touched++
		fmt.Printf("  卸载 %-12s 挂载 %d 个，loop %s\n", r.Instance, len(r.Mounts), orNone(r.Loops))
		if len(r.Loops) > 0 {
			fmt.Printf("               释放：%s\n", strings.Join(r.Loops, ", "))
		}
		if r.Killed > 0 {
			fmt.Printf("               清场：%d 个残留进程\n", r.Killed)
		}
	}
	if len(strayMounts) > 0 {
		fmt.Printf("  没有归属的挂载（实例已删除但还挂着）：%s\n", strings.Join(strayMounts, ", "))
		fmt.Printf("  处理：abox umount --force 会卸载它们\n")
	}
	for _, d := range strayLoops {
		fmt.Printf("  额外占用：%s = %s（不属于任何别名；确认没用再 losetup -d %s）\n",
			d.Dev, trimLong(d.Backing), d.Dev)
	}
	if touched == 0 && skipped == 0 && len(strayMounts) == 0 && len(strayLoops) == 0 {
		fmt.Printf("没有发现需要卸载的 abox 挂载或 loop 残留（状态目录 %s）\n", inst.Home())
		hint("正常收尾请用 abox stop -n <别名>（会结束会话并清除登记）")
		return err
	}
	if touched == 0 && skipped > 0 {
		fmt.Printf("没有卸载任何东西：%d 个别名按规则跳过\n", skipped)
		fmt.Printf("  要结束会话并清除登记就用 abox stop -n <别名> 或 abox stop all\n")
	}
	return err
}

func orNone(in []string) string {
	if len(in) == 0 {
		return "无"
	}
	return fmt.Sprintf("%d 个", len(in))
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func trimLong(s string) string {
	if len(s) > 40 {
		return "..." + s[len(s)-37:]
	}
	return s
}
