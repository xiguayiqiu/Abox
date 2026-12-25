package cli

import (
	"abox/internal/i18n"
	"encoding/json"
	"fmt"

	"abox/internal/uml"

	"github.com/spf13/cobra"
)

// newCpuCmd 输出这台设备可分配给 UML 容器的 CPU 核数（JSON 给 App 用）。
func newCpuCmd() *cobra.Command {
	var jsonOut bool
	cmd := &cobra.Command{
		Use:   "cpu",
		Short: i18n.T("查看 UML 可用 CPU 核数", "Show available UML CPU cores"),
		Long: i18n.T(`读取设备在线 CPU 核数，扣除留给 Android 的至少 1 核并受内核 CONFIG_NR_CPUS 限制后，
给出单个 UML 容器可分配的核数上限（传给内核 ncpus=）。App 的 CPU 滑块以此为准，与 --cpus 校验同源。`, "Reads the device's online CPU cores, reserves at least 1 core for Android, and caps at the kernel CONFIG_NR_CPUS limit to give the maximum core count for a single UML container (passed as ncpus=). The App's CPU slider uses this same source as --cpus validation."),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			b := uml.CpuBudgetOf()
			if jsonOut {
				data, _ := json.MarshalIndent(b, "", "  ")
				fmt.Println(string(data))
				return nil
			}
			i18n.Printf("设备 CPU 核数   %d\n", "Host CPU cores   %d\n", b.HostCpus)
			i18n.Printf("UML 最大核数    %d\n", "UML max cores    %d\n", b.MaxCpus)
			i18n.Printf("内核上限        %d\n", "Kernel limit     %d\n", b.Limit)
			return nil
		},
	}
	cmd.Flags().BoolVarP(&jsonOut, "json", "j", false, i18n.T("输出 JSON", "Output JSON"))
	return cmd
}
