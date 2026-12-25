package cli

import (
	"abox/internal/i18n"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"abox/internal/img"

	"github.com/spf13/cobra"
)

// newRootfsCmd 是 `abox rootfs <压缩包或目录> <解压路径>`：
// 把发行版 rootfs 解压成可 chroot 的目录，产物直接喂 `abox start -r`。
// 纯 Go 解包（tar/gz/xz/zst），不需要 root，也不依赖任何外部工具。
func newRootfsCmd() *cobra.Command {
	var force bool
	cmd := &cobra.Command{
		Use:   i18n.T("rootfs <压缩包或目录> <解压路径>", "rootfs <archive or directory> <target directory>"),
		Short: i18n.T("把 rootfs 压缩包/目录解压成可 chroot 的目录", "Unpack a rootfs archive/directory into a chrootable directory"),
		Args:  cobra.ExactArgs(2),
		Long: i18n.T(`把 tar / tar.gz / tar.xz / tar.zst 压缩包解压到目标目录；源是目录时整树复制。

解出来的目录就是唯一来源，直接 abox start -r 启动。
设备节点/FIFO 等特殊文件会被跳过并在统计里说明。目标目录非空时需要 --force 确认。`, "Unpacks tar / tar.gz / tar.xz / tar.zst archives into a target directory; when the source is a directory, copies the tree.\n\nThe unpacked directory is the only source; start it directly with abox start -r.\nSpecial files like device nodes/FIFOs are skipped and reported in the summary. A non-empty target requires --force."),
		Example: `  abox rootfs alpine.tar.gz /data/local/Abox/Rootfs/alpine
  abox start -r /data/local/Abox/Rootfs/alpine -n alpine --net`,
		RunE: func(cmd *cobra.Command, args []string) error {
			src, dst := args[0], args[1]
			if err := checkUnpackTarget(dst, force); err != nil {
				return err
			}
			opt := img.BuildOptions{Quiet: globals.quiet, Log: os.Stderr}
			if !globals.quiet {
				// 进度行用稳定前缀给 App 解析；人读起来也只是一行百分比。
				lastPct := -1
				opt.Progress = func(done, total int64) {
					if total <= 0 {
						return
					}
					pct := int(done * 100 / total)
					if pct < 0 {
						pct = 0
					} else if pct > 100 {
						pct = 100
					}
					if pct == lastPct {
						return
					}
					lastPct = pct
					fmt.Fprintf(os.Stderr, "ABOX_PROGRESS=%d\n", pct)
				}
			}
			if err := img.Extract(src, dst, opt); err != nil {
				return err
			}
			i18n.Printf("rootfs 已解压到 %s\n", "rootfs unpacked to %s\n", dst)
			hint(i18n.T("启动：abox start -r %s -n <别名> --net", "Start with: abox start -r %s -n <alias> --net"), dst)
			return nil
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, i18n.T("允许解压进非空目录（同名条目覆盖）", "Allow unpacking into a non-empty directory (same-name entries overwritten)"))
	return cmd
}

func checkUnpackTarget(dst string, force bool) error {
	ents, err := os.ReadDir(dst)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if len(ents) > 0 && !force {
		return i18n.Errorf("目标目录 %s 非空；确认要覆盖解压请加 --force", "Target directory %s is not empty; pass --force to overwrite", dst)
	}
	return nil
}

// defaultAliasFor 从路径推一个能直接用的别名（status/hint 与测试共用）。
func defaultAliasFor(path string) string {
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	base = filepath.Base(base)
	if base == "" || base == "." {
		return "mydistro"
	}
	return base
}
