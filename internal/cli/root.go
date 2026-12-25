package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"abox/internal/daemon"
	"abox/internal/i18n"
	"abox/internal/inst"
	"abox/internal/uml"

	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// Version 是 abox 的版本号，由 cmd/abox/main.go 的 VERSION 常量在启动时注入
// （package main 不能被 import，所以这里只能是 var）。
// 未注入时说明有人绕过 main 直接用了这个包，明确报 unknown 而不是假装一个版本号。
var Version = "0.0.0-unknown"

// BuildTime 由 make 通过 -ldflags 注入。
var BuildTime = ""

// exitError 把容器内命令的退出码带回进程出口，而不是当成错误打印。
type exitError struct{ code int }

func (e *exitError) Error() string { return fmt.Sprintf("exit %d", e.code) }

// globalOpts 是跨子命令共享的控制。
type globalOpts struct {
	home  string
	quiet bool
}

// applyGlobals 把全局开关落到运行环境里。状态目录必须在任何 inst.Home() 之前生效。
func applyGlobals() error {
	if globals.home == "" {
		return nil
	}
	abs, err := filepath.Abs(globals.home)
	if err != nil {
		return err
	}
	if _, err := os.Stat(abs); err != nil {
		return i18n.Errorf("状态目录 %s 不可用: %w", "state directory %s unavailable: %w", abs, err)
	}
	return os.Setenv("ABOX_HOME", abs)
}

var globals globalOpts

// newRoot 组装命令树。
//
// PRD 里的 `abox -n 别名 exec=命令 / enter / shell N` 由 compat() 映射成规范子命令，
// 两种写法都能用；帮助信息按分组展示。
func newRoot() *cobra.Command {
	root := &cobra.Command{
		Use:   "abox",
		Short: i18n.T("在已 Root 的 Android 上运行标准 Linux 发行版（类 chroot）", "Run standard Linux distributions on rooted Android (chroot-like)"),
		Long: i18n.T(`abox —— 在已经获取 Root 权限的 Android 设备上运行标准 Linux 发行版的类 chroot 方案。

单个静态二进制同时是 CLI、实例守护进程和容器会话进程，push 到设备就能用。
`, "abox — a chroot-like solution for running standard Linux distributions on rooted Android devices.\n\nA single static binary acts as the CLI, instance daemon and container session process; just push it to the device.\n"),
		Version:       Version,
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
	}

	root.SetVersionTemplate(versionTemplate())
	root.PersistentFlags().StringVar(&globals.home, "home", "",
		i18n.T("状态目录（覆盖 $ABOX_HOME；实例运行期间不要改）", "state directory (overrides $ABOX_HOME; do not change while instances run)"))
	root.PersistentFlags().BoolVarP(&globals.quiet, "quiet", "q", false, i18n.T("少说话：只输出结果，省略提示与下一步建议", "quiet: only print results, omit hints and next steps"))
	root.PersistentPreRunE = func(cmd *cobra.Command, args []string) error {
		return applyGlobals()
	}
	_ = root.RegisterFlagCompletionFunc("home", func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
		return nil, cobra.ShellCompDirectiveFilterDirs
	})

	root.AddGroup(
		&cobra.Group{ID: "image", Title: i18n.T("rootfs 制作（可在 PC 做完再 push 到设备）", "rootfs preparation (can be done on PC then pushed to device)")},
		&cobra.Group{ID: "instance", Title: i18n.T("实例生命周期（需要 root）", "instance lifecycle (requires root)")},
		&cobra.Group{ID: "use", Title: i18n.T("进入已启动的实例", "enter running instances")},
		&cobra.Group{ID: "misc", Title: i18n.T("其它", "Other")},
	)

	// 自动生成的 completion / help 也归到「其它」分组，避免出现英文的 Additional Commands
	root.AddCommand(
		withGroup(newRootfsCmd(), "image"),
		withGroup(newStartCmd(), "instance"),
		withGroup(newStopCmd(), "instance"),
		withGroup(newPsCmd(), "instance"),
		withGroup(newStatusCmd(), "instance"),
		withGroup(newNetCmd(), "instance"),
		withGroup(newBackupCmd(), "instance"),
		withGroup(newImportCmd(), "image"),
		withGroup(newExecCmd(), "use"),
		withGroup(newEnterCmd(), "use"),
		withGroup(newShellCmd(), "use"),
		withGroup(newSessionsCmd(), "use"),
		withGroup(newResizeCmd(), "use"),
		withGroup(newDoctorCmd(), "misc"),
		withGroup(newCheckCmd(), "misc"),
		withGroup(newMemCmd(), "misc"),
		withGroup(newCpuCmd(), "misc"),
		withGroup(newVersionCmd(), "misc"),
	)
	root.InitDefaultCompletionCmd()
	root.InitDefaultHelpCmd()
	for _, c := range root.Commands() {
		switch c.Name() {
		case "completion":
			c.GroupID = "misc"
			c.Short = i18n.T("生成 shell 补全脚本（bash / zsh / fish / powershell）", "Generate shell completion scripts (bash / zsh / fish / powershell)")
			c.Long = i18n.T(`生成 abox 的命令行补全脚本。

  # bash
  abox completion bash | sudo tee /etc/bash_completion.d/abox
  # zsh（需要已开启 compinit）
  abox completion zsh > "${fpath[1]}/_abox"`, "Generate shell completion scripts for abox.\n\n  # bash\n  abox completion bash | sudo tee /etc/bash_completion.d/abox\n  # zsh (requires compinit enabled)\n  abox completion zsh > \"${fpath[1]}/_abox\"")
		case "help":
			c.GroupID = "misc"
			c.Short = i18n.T("查看任意命令的帮助", "Show help for any command")
		}
	}
	return root
}

func withGroup(cmd *cobra.Command, id string) *cobra.Command {
	cmd.GroupID = id
	return cmd
}

func versionTemplate() string {
	if BuildTime == "" {
		return "abox version " + Version + "\n"
	}
	return "abox version " + Version + " (" + BuildTime + ")\n"
}

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:                "version",
		Short:              i18n.T("打印版本", "Print version"),
		Args:               cobra.NoArgs,
		DisableFlagParsing: true,
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Print(versionTemplate())
		},
	}
}

// Run 是 CLI 入口，返回进程退出码。
func Run(args []string) int {
	// 先按 Android 系统语言确定文案语言，之后构造的命令树与隐藏角色都用它。
	i18n.Init()
	// UML 客户机里 PID 1 是复制到 rootfs 的 abox 副本，按文件名进入客户机 init。
	if len(os.Args) > 0 && filepath.Base(os.Args[0]) == "uml-init" {
		return fail(uml.RunGuestInit())
	}
	// 内部角色由 abox 自己 exec，参数属于私有协议，不进 cobra：
	// 避免启动开销，也避免和真实命令的 flag 名字冲突。
	if len(args) > 0 {
		switch args[0] {
		case "__daemon":
			return fail(daemon.RunDaemon(args[1:]))
		case "__uml":
			return fail(uml.RunDaemon(args[1:]))
		case "__holder":
			return fail(daemon.RunHolder(args[1:]))
		case "__entry":
			return fail(daemon.RunEntry(args[1:]))
		case "__guard-probe":
			return fail(daemon.RunGuardProbe(args[1:]))
		case "__nsprobe":
			return fail(daemon.RunNSProbe(args[1:]))
		}
	}

	root := newRoot()
	if msg, ok := unknownOperationMessage(args); ok {
		fmt.Fprintf(os.Stderr, "abox: %s\n", msg)
		return 1
	}
	root.SetArgs(compat(args))
	if err := root.Execute(); err != nil {
		return reportErr(err)
	}
	return 0
}

// reportErr 统一错误风格，并把容器退出码原样传出去。
func reportErr(err error) int {
	var ee *exitError
	if errors.As(err, &ee) {
		return ee.code
	}
	fmt.Fprintf(os.Stderr, "abox: %v\n", err)
	return 1
}

func fail(err error) int {
	if err == nil {
		return 0
	}
	fmt.Fprintf(os.Stderr, "abox: %v\n", err)
	return 1
}

// hint 补一句下一步操作。只在交互式终端里说：
// 脚本和外部程序（abox ps -j、CI、Web 后端）不该被提示行干扰。
func hint(format string, a ...any) {
	if globals.quiet || !term.IsTerminal(int(os.Stderr.Fd())) {
		return
	}
	i18n.Fprintf(os.Stderr, "提示: ", "Tip: "+format+"\n", a...)
}

// nameFlag 是所有实例级命令共用的别名参数。
func nameFlag(cmd *cobra.Command, name *string) {
	cmd.Flags().StringVarP(name, "name", "n", "", i18n.T("运行别名（abox ps 可查看）", "run alias (see abox ps)"))
	_ = cmd.RegisterFlagCompletionFunc("name", func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
		list, err := instanceNames()
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		return list, cobra.ShellCompDirectiveNoFileComp
	})
}

// needName 校验别名；比 cobra 的 required-flag 提示更具体。
func needName(name string, cmd *cobra.Command) error {
	if name == "" {
		return i18n.Errorf("必须用 -n 指定运行别名（abox ps 看有哪些实例）\n用法：%s", "Use -n to specify the run alias (see abox ps for existing instances)\nUsage: %s", cmd.UseLine())
	}
	return instValidate(name)
}

// instValidate 校验运行别名（复用 inst 层的规则，避免两处标准不一致）。
func instValidate(name string) error { return inst.ValidateName(name) }
