package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"abox/internal/daemon"
	"abox/internal/inst"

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
		return fmt.Errorf("状态目录 %s 不可用: %w", abs, err)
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
		Short: "在已 Root 的 Android 上运行标准 Linux 发行版（类 chroot）",
		Long: `abox —— 在已经获取 Root 权限的 Android 设备上运行标准 Linux 发行版的类 chroot 方案。

单个静态二进制同时是 CLI、实例守护进程和容器会话进程，push 到设备就能用。

  # 1. 制作 rootfs 目录（纯 Go 解包，不需要 root，也不依赖外部工具）
  abox rootfs ubuntu.tar.gz /data/adb/abox/ubuntu-rootfs
  abox start -r /data/adb/abox/ubuntu-rootfs -n ubuntu --net

  # 2. 推到设备（/data/local/tmp 只当中转：Android 11+ 开机就清）
  adb push dist/abox-android-arm64 /data/local/tmp/abox.new
  adb shell su -c 'mkdir -p /data/local/abox/bin && mv /data/local/tmp/abox.new /data/local/abox/bin/abox && chmod 755 /data/local/abox/bin/abox'

  #    make push 会原子写到 /data/local/abox/bin/abox，并把软链接补进 root shell 的 PATH
  #    来源只有一个：解包好的 rootfs 目录，直接 chroot 那个目录
  abox start -r /data/adb/abox/ubuntu-rootfs -n ubuntu -net

  # 3. 用起来
  abox -n ubuntu enter              # 直接进发行版的 shell 提示符
  abox -n ubuntu exec=uname -a      # 执行命令并拿输出
  abox -n ubuntu exec='ps aux' -j   # 单行 JSON，给网站和 App 用
  abox stop -n ubuntu

网络模式：省略 --net 是独立 netns 且只有 lo（出不去）；--net 共享 Android 网络栈
（能看到宿主全部网卡，abox 会在容器里没有可用 nameserver 时补 /etc/resolv.conf）。
网络隔离（PRD 的 --net mode=nwic：veth + NAT + DNS 中继）已移除——实测的
ColorOS/OxygenOS 设备在 eBPF 层丢掉容器 netns 的流量，做出来也用不了。

状态目录：$ABOX_HOME，Android 默认 /data/adb/abox（/data/local/tmp 会被开机清理，
别把状态放那儿），PC 默认 ~/.abox。`,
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
		"状态目录（覆盖 $ABOX_HOME；实例运行期间不要改）")
	root.PersistentFlags().BoolVarP(&globals.quiet, "quiet", "q", false, "少说话：只输出结果，省略提示与下一步建议")
	root.PersistentPreRunE = func(cmd *cobra.Command, args []string) error {
		return applyGlobals()
	}
	_ = root.RegisterFlagCompletionFunc("home", func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
		return nil, cobra.ShellCompDirectiveFilterDirs
	})

	root.AddGroup(
		&cobra.Group{ID: "image", Title: "rootfs 制作（可在 PC 做完再 push 到设备）"},
		&cobra.Group{ID: "instance", Title: "实例生命周期（需要 root）"},
		&cobra.Group{ID: "use", Title: "进入已启动的实例"},
		&cobra.Group{ID: "vm", Title: "QEMU 虚拟机（无 GUI 的标准 Linux）"},
		&cobra.Group{ID: "misc", Title: "其它"},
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
		withGroup(newVMCmd(), "vm"),
		withGroup(newDoctorCmd(), "misc"),
		withGroup(newCheckCmd(), "misc"),
		withGroup(newVersionCmd(), "misc"),
	)
	root.InitDefaultCompletionCmd()
	root.InitDefaultHelpCmd()
	for _, c := range root.Commands() {
		switch c.Name() {
		case "completion":
			c.GroupID = "misc"
			c.Short = "生成 shell 补全脚本（bash / zsh / fish / powershell）"
			c.Long = `生成 abox 的命令行补全脚本。

  # bash
  abox completion bash | sudo tee /etc/bash_completion.d/abox
  # zsh（需要已开启 compinit）
  abox completion zsh > "${fpath[1]}/_abox"`
		case "help":
			c.GroupID = "misc"
			c.Short = "查看任意命令的帮助"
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
		Short:              "打印版本",
		Args:               cobra.NoArgs,
		DisableFlagParsing: true,
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Print(versionTemplate())
		},
	}
}

// Run 是 CLI 入口，返回进程退出码。
func Run(args []string) int {
	// 内部角色由 abox 自己 exec，参数属于私有协议，不进 cobra：
	// 避免启动开销，也避免和真实命令的 flag 名字冲突。
	if len(args) > 0 {
		switch args[0] {
		case "__daemon":
			return fail(daemon.RunDaemon(args[1:]))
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
	fmt.Fprintf(os.Stderr, "提示: "+format+"\n", a...)
}

// nameFlag 是所有实例级命令共用的别名参数。
func nameFlag(cmd *cobra.Command, name *string) {
	cmd.Flags().StringVarP(name, "name", "n", "", "运行别名（abox ps 可查看）")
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
		return fmt.Errorf("必须用 -n 指定运行别名（abox ps 看有哪些实例）\n用法：%s", cmd.UseLine())
	}
	return instValidate(name)
}

// instValidate 校验运行别名（复用 inst 层的规则，避免两处标准不一致）。
func instValidate(name string) error { return inst.ValidateName(name) }
