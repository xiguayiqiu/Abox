package cli

import (
	"abox/internal/i18n"
	"encoding/json"
	"fmt"

	"abox/internal/uml"

	"github.com/spf13/cobra"
)

// newMemCmd 输出这台设备可分配给 UML 容器的内存预算（JSON 给 App 用）。
func newMemCmd() *cobra.Command {
	var (
		jsonOut bool
		exclude string
	)
	cmd := &cobra.Command{
		Use:   "mem",
		Short: i18n.T("查看 UML 可用内存预算", "Show available UML memory budget"),
		Long: i18n.T(`读取设备物理内存，扣除预留给 Android 的部分后给出 UML 容器可用的内存上限。
预留规则：至少 1 GiB 且不低于总内存的 25%；所有运行中 UML 的内存之和不得超过上限。
--exclude 可在编辑某个已运行实例时排除它自己，得到该实例可分配的上限。`, "Reads the device's physical memory and subtracts the portion reserved for Android to show the memory limit available to UML containers.\nReservation rule: at least 1 GiB and at least 25%% of total memory; the sum of all running UML containers must not exceed the limit.\n--exclude skips a running instance when editing it, giving the limit available to that instance."),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			b, err := uml.MemBudgetOf(exclude)
			if err != nil {
				return err
			}
			if jsonOut {
				data, _ := json.MarshalIndent(b, "", "  ")
				fmt.Println(string(data))
				return nil
			}
			i18n.Printf("设备内存     %d MiB\n", "Device memory     %d MiB\n", b.TotalMb)
			i18n.Printf("Android 预留 %d MiB\n", "Android reserve   %d MiB\n", b.ReserveMb)
			i18n.Printf("容器上限     %d MiB\n", "Container max     %d MiB\n", b.MaxMb)
			i18n.Printf("已用         %d MiB\n", "Used              %d MiB\n", b.UsedMb)
			i18n.Printf("可用         %d MiB\n", "Available         %d MiB\n", b.AvailableMb)
			i18n.Printf("单容器范围   %d-%d MiB，步长 %d MiB，默认 %d MiB\n", "Per container     %d-%d MiB, step %d MiB, default %d MiB\n",
				b.MinMb, b.MaxMb, b.StepMb, b.DefaultMb)
			return nil
		},
	}
	cmd.Flags().BoolVarP(&jsonOut, "json", "j", false, i18n.T("输出 JSON", "Output JSON"))
	cmd.Flags().StringVar(&exclude, "exclude", "", i18n.T("排除某个别名（编辑已运行实例时用）", "Exclude an alias (when editing a running instance)"))
	return cmd
}
