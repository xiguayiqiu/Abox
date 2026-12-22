package cli

import (
	"errors"
	"fmt"

	"abox/internal/inst"
	"abox/internal/netfw"

	"github.com/spf13/cobra"
)

// newNetCmd 运行时切换「全局开放网络」。
//
// 共享网络栈下容器与 Android 是同一个 network namespace，容器里 bind 0.0.0.0
// 的服务对局域网开放与否，取决于 abox 按 -fd 下发的拦截规则。这个命令在不重启
// 实例的前提下切换拦截状态，并把选择写进 meta.json（下次启动沿用）。
//
//	abox net -n alpine --open     全局开放：局域网可访问容器里全部端口
//	abox net -n alpine --closed   恢复拦截：只放行 -fd 声明的端口
func newNetCmd() *cobra.Command {
	var (
		name   string
		open   bool
		closed bool
	)
	cmd := &cobra.Command{
		Use:   "net -n <别名> --open | --closed",
		Short: "运行时切换全局开放网络（局域网是否可访问容器全部端口）",
		Long: `运行时切换「全局开放网络」，不需要重启实例。

共享网络栈（--net）下容器与 Android 是同一个 network namespace，abox 默认按 -fd
下发 iptables 拦截：只放行声明的端口，未声明的拒绝局域网访问。--open 全局开放
（跳过拦截，局域网可访问容器里 bind 0.0.0.0 的全部端口），--closed 恢复拦截。
选择写进 meta.json，下次启动沿用；只对共享网络有意义，无网络（省略 --net）的
实例会直接拒绝。`,
		Example: `  abox net -n alpine --open      # 全局开放：局域网可访问全部端口
  abox net -n alpine --closed    # 恢复拦截：只放行 -fd 声明的端口`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if name == "" {
				return needName(name, cmd)
			}
			if open == closed {
				return errors.New("必须二选一：--open 全局开放，或 --closed 恢复拦截")
			}
			m, err := inst.Load(name)
			if err != nil {
				return withStateDirNotes(err)
			}
			if m.Net != inst.NetShared {
				return fmt.Errorf("实例 %s 的网络是 %s：全局开放只对共享网络（--net）有意义，无网络实例只有 lo、不存在局域网访问", name, netLabel(m.Net))
			}
			if err := requireRoot(); err != nil {
				return err
			}
			m.OpenNet = open
			if err := m.Save(); err != nil {
				return err
			}
			if open {
				// 全局开放：清掉拦截链，回到「声明只是展示」的旧行为。
				if err := netfw.Remove(m.Name); err != nil {
					return fmt.Errorf("关闭拦截失败（%v），但已写进 meta.json：下次启动按 %s 生效", err, "全局开放")
				}
				fmt.Printf("实例 %s：全局开放网络，局域网可访问容器里 bind 0.0.0.0 的全部端口。\n", name)
			} else {
				if err := netfw.Install(m.Name, m.Ports); err != nil {
					return fmt.Errorf("下发拦截规则失败（%v），但已写进 meta.json：下次启动按 %s 生效", err, "仅放行 -fd 端口")
				}
				if len(m.Ports) == 0 {
					fmt.Printf("实例 %s：已拦截局域网访问（未声明端口）；要对外开放就加 -fd 或 --open。\n", name)
				} else {
					fmt.Printf("实例 %s：已恢复拦截，局域网只放行 %s。\n", name, portLine(m.Ports))
				}
			}
			return nil
		},
	}
	nameFlag(cmd, &name)
	cmd.Flags().BoolVar(&open, "open", false, "全局开放：局域网可访问容器里全部端口")
	cmd.Flags().BoolVar(&closed, "closed", false, "恢复拦截：只放行 -fd 声明的端口")
	return cmd
}
