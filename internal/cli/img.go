package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"abox/internal/img"

	"github.com/spf13/cobra"
)

// newImgCmd 是 `abox img ...`：Ext4 磁盘管理与发行版制作。
func newImgCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "img",
		Short:   "Ext4 磁盘管理与发行版 rootfs 制作",
		GroupID: "image",
		Long: `管理 abox 使用的 Ext4 虚拟磁盘。

全部命令都不需要 root，也不需要 loop 挂载：制作 rootfs 走 mke2fs -d。
Android 构建的 abox 自带静态 e2fsprogs（首次使用时解包到状态目录），设备上直接做盘即可；
PC 上构建的 abox 用发行版装的 e2fsprogs，做好磁盘再 adb push 也行。`,
		Example: `  abox img create ubuntu 4G -o ~/            # 建一块 4G 稀疏磁盘
  abox img mkfs ~/ubuntu.ext4                 # 格式化 ext4
  abox img rootfs ubuntu.tar.gz ~/ubuntu.ext4 -o .   # 灌入发行版
  abox img resize ~/ubuntu.ext4 8G            # 扩容
  abox img info ~/ubuntu.ext4                 # 看容量与已用`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(newImgCreateCmd(), newImgMkfsCmd(), newImgRootfsCmd(),
		newImgResizeCmd(), newImgInfoCmd())
	return cmd
}

func newImgCreateCmd() *cobra.Command {
	var (
		out   string
		mkfs  bool
		force bool
		size  string
	)
	cmd := &cobra.Command{
		Use:   "create <名称> <大小>",
		Short: "创建 Ext4 磁盘（稀疏文件）",
		Args:  cobra.RangeArgs(1, 2),
		Example: `  abox img create ubuntu 4G
  abox img create ubuntu 4G -o /data/adb/abox --mkfs
  abox img create ~/disks/alpine.ext4 800M --force`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 2 {
				size = args[1]
			}
			if size == "" {
				return errors.New("需要大小，例如 abox img create ubuntu 4G")
			}
			n, err := img.ParseSize(size)
			if err != nil {
				return err
			}
			if n < img.MinSize {
				return fmt.Errorf("磁盘最小 %s，收到 %s", img.FormatSize(img.MinSize), img.FormatSize(n))
			}
			name := img.DefaultName(args[0])
			path, err := targetPath(name, out, true)
			if err != nil {
				return err
			}
			if err := img.Create(path, n, force); err != nil {
				return err
			}
			alloc, hasAlloc := img.Allocated(path)
			if hasAlloc && alloc >= n/2 {
				// 目标文件系统不吃空洞（fuse/sdcard 常见）：必须当场说，
				// 否则用户看到的是「一创建就把整块空间占死了」。
				fmt.Printf("已创建 %s（%s，实际占用 %s）\n", path, img.FormatSize(n), img.FormatSize(alloc))
				hint("%s 所在的文件系统不支持稀疏文件（例如 /sdcard 的 fuse），这块盘会立刻占满标称大小；"+
					"换到 /data/adb/abox 这类真实存储上就是按需占用", path)
			} else {
				fmt.Printf("已创建 %s（%s，稀疏文件，实际占用 %s，随写入增长）\n",
					path, img.FormatSize(n), img.FormatSize(alloc))
			}
			if !mkfs {
				hint("下一步 abox img mkfs %s", path)
				return nil
			}
			if err := img.RequireTools("mke2fs"); err != nil {
				return err
			}
			if err := img.Mkfs(path, img.LabelFor(path), globals.quiet); err != nil {
				return err
			}
			fmt.Printf("已格式化 ext4：%s\n", path)
			hint("下一步 abox img rootfs <rootfs目录或压缩包> %s -o .", path)
			return nil
		},
	}
	cmd.Flags().StringVarP(&out, "out", "o", "", "输出目录或文件路径（默认当前目录）")
	cmd.Flags().StringVar(&size, "size", "", "大小（也可作为第 2 个位置参数，如 4G / 50M）")
	cmd.Flags().BoolVar(&mkfs, "mkfs", false, "顺手格式化为 ext4")
	cmd.Flags().BoolVar(&force, "force", false, "覆盖已存在的文件")
	filterDisks(cmd)
	return cmd
}

func newImgMkfsCmd() *cobra.Command {
	var label string
	cmd := &cobra.Command{
		Use:     "mkfs <磁盘>",
		Aliases: []string{"format"},
		Short:   "在已有磁盘上建立 ext4 文件系统",
		Args:    cobra.ExactArgs(1),
		Example: `  abox img mkfs ~/ubuntu.ext4
  abox img mkfs ~/ubuntu.ext4 --label ubuntu`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := img.RequireTools("mke2fs"); err != nil {
				return err
			}
			path := args[0]
			if label == "" {
				label = img.LabelFor(path)
			}
			if err := img.Mkfs(path, label, globals.quiet); err != nil {
				return err
			}
			fmt.Printf("%s 已格式化为 ext4（卷标 %s）\n", path, label)
			hint("下一步 abox img rootfs <rootfs目录或压缩包> %s -o .", path)
			return nil
		},
	}
	cmd.Flags().StringVar(&label, "label", "", "卷标（默认取文件名）")
	return cmd
}

func newImgRootfsCmd() *cobra.Command {
	var (
		out      string
		reformat bool
		label    string
	)
	cmd := &cobra.Command{
		Use:     "rootfs <rootfs目录或压缩包> <磁盘>",
		Aliases: []string{"inject"},
		Short:   "把发行版 rootfs 灌进 Ext4 磁盘",
		Args:    cobra.RangeArgs(1, 2),
		Long: `把发行版 rootfs 写入 Ext4 磁盘。

--out 指向别处时先做一次稀疏复制，再在副本上制作；写 "." 或省略表示原地制作。
磁盘里已经装过发行版时会拒绝，需要 --reformat 确认，避免覆盖已装好软件的环境。`,
		Example: `  abox img rootfs alpine.tar.gz ~/alpine.ext4 -o .
  abox img rootfs ./rootfs-dir ~/alpine.ext4 -o ~/alpine-with-tools.ext4
  abox img rootfs ubuntu.tar.xz ~/ubuntu.ext4 -o . --reformat`,
		RunE: func(cmd *cobra.Command, args []string) error {
			src := args[0]
			disk := ""
			if len(args) == 2 {
				disk = args[1]
			} else {
				disk = src
				src = "."
			}
			if err := img.RequireTools("mke2fs"); err != nil {
				return err
			}
			if label == "" {
				label = img.LabelFor(disk)
			}
			opt := img.BuildOptions{Label: label, Quiet: globals.quiet, Reformat: reformat,
				Log: os.Stderr}
			target, err := img.BuildRootfs(src, disk, out, opt)
			if err != nil {
				return err
			}
			fmt.Printf("rootfs 已写入 %s\n%s\n", target, img.Show(target))
			hint("启动：abox start %s -n %s", target, defaultAliasFor(target))
			return nil
		},
	}
	cmd.Flags().StringVarP(&out, "out", "o", "", "输出路径（. 表示原地制作）")
	cmd.Flags().BoolVar(&reformat, "reformat", false, "允许覆盖磁盘里已有的发行版")
	cmd.Flags().StringVar(&label, "label", "", "卷标（默认取磁盘文件名）")
	return cmd
}

func newImgResizeCmd() *cobra.Command {
	var size string
	cmd := &cobra.Command{
		Use:     "resize <磁盘> <新大小>",
		Aliases: []string{"grow", "extend"},
		Short:   "扩容 Ext4 磁盘（只增不减）",
		Args:    cobra.RangeArgs(1, 2),
		Example: `  abox img resize ~/ubuntu.ext4 8G`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 2 {
				size = args[1]
			}
			if size == "" {
				return errors.New("需要新大小，例如 abox img resize ubuntu.ext4 8G")
			}
			if err := img.RequireTools("resize2fs", "e2fsck"); err != nil {
				return err
			}
			path := args[0]
			n, err := img.ParseSize(size)
			if err != nil {
				return err
			}
			before, err := img.FileSize(path)
			if err != nil {
				return err
			}
			if err := img.Grow(path, n, globals.quiet); err != nil {
				return err
			}
			fmt.Printf("%s: %s -> %s\n", path, img.FormatSize(before), img.FormatSize(n))
			if u := img.DiskUsage(path); u != nil {
				fmt.Printf("文件系统已用 %s / 可用 %s\n", img.FormatSize(u.Used), img.FormatSize(u.Free))
			}
			hint("缩容需要 loop 挂载后手工执行 e2fsck -f 与 resize2fs，abox 不提供")
			return nil
		},
	}
	cmd.Flags().StringVar(&size, "size", "", "新大小（必须大于当前大小）")
	return cmd
}

func newImgInfoCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "info <磁盘> [...]",
		Aliases: []string{"show"},
		Short:   "查看磁盘大小、文件系统与占用",
		Args:    cobra.MinimumNArgs(1),
		Example: `  abox img info ~/ubuntu.ext4 ~/alpine.ext4`,
		RunE: func(cmd *cobra.Command, args []string) error {
			for _, path := range args {
				fmt.Println(img.Show(path))
			}
			return nil
		},
	}
}

// targetPath 决定 create 的输出位置：目录则拼文件名，否则当完整路径。
func targetPath(name, out string, mkdir bool) (string, error) {
	if out == "" {
		return name, nil
	}
	if st, err := os.Stat(out); err == nil && st.IsDir() {
		return filepath.Join(out, filepath.Base(name)), nil
	}
	if mkdir {
		if dir := filepath.Dir(out); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return "", err
			}
		}
	}
	return out, nil
}

// defaultAliasFor 从磁盘名推一个能直接用的别名。
func defaultAliasFor(path string) string {
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	base = filepath.Base(base)
	if base == "" || base == "." {
		return "mydistro"
	}
	return base
}

// filterDisks 给位置参数补上磁盘文件提示。
func filterDisks(cmd *cobra.Command) {
	cmd.ValidArgsFunction = func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
		return []string{"ext4", "img"}, cobra.ShellCompDirectiveFilterFileExt
	}
}
