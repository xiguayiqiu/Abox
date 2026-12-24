package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"abox/internal/backup"
	"abox/internal/img"
	"abox/internal/inst"

	"github.com/spf13/cobra"
)

// newBackupCmd 是 `abox backup -n <别名>`：把停止状态的容器整机打包成
// `<别名>.tar.xz`（或 `--gz` 的 `.tar.gz`），归档内附带校验用 backup.txt。
func newBackupCmd() *cobra.Command {
	var (
		name   string
		source string
		out    string
		gz     bool
	)
	cmd := &cobra.Command{
		Use:   "backup -n <别名> [-o <输出文件>]",
		Short: "把容器整个 rootfs 备份成 tar.xz / tar.gz（附带校验信息）",
		Long: `把停止状态的容器 rootfs 目录整棵树打包，归档内附带校验信息。

导入（abox import）会先校验备份信息与内容完整性，校验不通过的压缩包无法导入。
容器还在运行时会拒绝备份——先 abox stop -n <别名>。

输出文件默认是当前目录下的 <别名>.tar.xz；加 --gz 或用 .tar.gz/.tgz 后缀输出 gzip。`,
		Example: `  abox stop -n ubuntu
  abox backup -n ubuntu                       # 生成 ./ubuntu.tar.xz
  abox backup -n ubuntu -o /sdcard/Abox/Backups/ubuntu.tar.gz --gz
  abox import /sdcard/Abox/Backups/ubuntu.tar.gz /data/local/Abox/Rootfs/ubuntu`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if name == "" {
				return errors.New("必须用 -n 指定要备份的容器别名，例如 abox backup -n ubuntu")
			}
			if err := inst.ValidateName(name); err != nil {
				return err
			}
			created := ""
			image := source
			m, err := inst.Load(name)
			if err == nil {
				if m.Running() || m.Starting() {
					return fmt.Errorf("实例 %s 正在运行：请先 abox stop -n %s 再备份（运行中的文件系统拷贝出来不可靠）", name, name)
				}
				if image == "" {
					image = m.Image
				}
				if !m.CreatedAt.IsZero() {
					created = m.CreatedAt.Format(time.RFC3339)
				}
			} else if image == "" {
				return fmt.Errorf("%w；也可以用 -r <rootfs 目录> 直接指定要备份的容器目录", err)
			}
			if image == "" {
				return fmt.Errorf("实例 %s 没有记录 rootfs 来源，请用 -r <rootfs 目录> 指定", name)
			}
			absSrc, err := filepath.Abs(image)
			if err != nil {
				return err
			}
			image = absSrc

			if out == "" {
				if gz {
					out = name + ".tar.gz"
				} else {
					out = name + ".tar.xz"
				}
			}
			lower := strings.ToLower(out)
			useGz := gz || strings.HasSuffix(lower, ".gz") || strings.HasSuffix(lower, ".tgz")
			if strings.HasSuffix(lower, ".xz") {
				useGz = false
			}

			var progress func(done, total int64)
			if !globals.quiet {
				progress = progressPrinter()
			}
			fmt.Printf("正在备份 %s → %s\n", name, out)
			mf, err := backup.Create(backup.CreateOptions{
				Alias:    name,
				Image:    image,
				Source:   image,
				Out:      out,
				Created:  created,
				Gzip:     useGz,
				Progress: progress,
			})
			if err != nil {
				_ = os.Remove(out)
				return err
			}
			absOut, _ := filepath.Abs(out)
			fmt.Printf("备份完成：%s\n", absOut)
			fmt.Printf("  容器      %s\n", mf.Alias)
			fmt.Printf("  指纹      %s\n", mf.Fingerprint)
			fmt.Printf("  SHA-256   %s\n", mf.SHA256)
			fmt.Printf("  内容      %d 个条目，数据 %s\n", mf.Entries, img.FormatSize(mf.Bytes))
			return nil
		},
	}
	cmd.Flags().StringVarP(&name, "name", "n", "", "要备份的容器别名")
	cmd.Flags().StringVarP(&source, "rootfs", "r", "", "rootfs 目录（实例已停止/已清理登记时可直接指定）")
	cmd.Flags().StringVarP(&out, "out", "o", "", "输出文件，默认 ./<别名>.tar.xz")
	cmd.Flags().BoolVar(&gz, "gz", false, "用 gzip 压缩（默认 xz，体积更小）")
	return cmd
}

// newImportCmd 是 `abox import <压缩包> <目标目录>`：只接受校验通过的 Abox 备份，
// 解包成可启动的 rootfs 目录。
func newImportCmd() *cobra.Command {
	var (
		name  string
		force bool
	)
	cmd := &cobra.Command{
		Use:   "import <备份压缩包> <目标目录>",
		Short: "校验并导入 Abox 备份容器",
		Long: `导入 abox backup 生成的备份压缩包：

1. 先校验备份信息，缺失或不匹配（例如普通 rootfs 压缩包、被改过的归档）直接拒绝；
2. 解包到临时目录并校验内容完整性；
3. 全部通过后才原子替换到目标目录。

目标目录已存在且非空时需要 --force（会用备份内容整体替换）。`,
		Example: `  abox import /sdcard/Abox/Backups/ubuntu.tar.xz /data/local/Abox/Rootfs/ubuntu
  abox start -r /data/local/Abox/Rootfs/ubuntu -n ubuntu --net`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			archive, dst := args[0], args[1]
			if name != "" {
				if err := inst.ValidateName(name); err != nil {
					return err
				}
			}
			st, err := os.Stat(archive)
			if err != nil {
				return fmt.Errorf("备份压缩包不可用: %w", err)
			}
			if st.IsDir() {
				return fmt.Errorf("%s 是目录，import 需要 .tar.xz / .tar.gz 备份压缩包", archive)
			}
			if ents, rerr := os.ReadDir(dst); rerr == nil && len(ents) > 0 && !force {
				return fmt.Errorf("目标目录 %s 非空；确认要覆盖导入请加 --force", dst)
			}
			absDst, err := filepath.Abs(dst)
			if err != nil {
				return err
			}
			dst = absDst
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return err
			}
			work := dst + ".importing"
			_ = os.RemoveAll(work)
			var progress func(done, total int64)
			if !globals.quiet {
				progress = progressPrinter()
			}
			res, err := backup.Import(backup.ImportOptions{
				Archive:  archive,
				Dest:     work,
				Progress: progress,
			})
			if err != nil {
				_ = os.RemoveAll(work)
				return err
			}
			if err := os.RemoveAll(dst); err != nil {
				_ = os.RemoveAll(work)
				return fmt.Errorf("无法清理目标目录 %s: %w", dst, err)
			}
			if err := os.Rename(work, dst); err != nil {
				_ = os.RemoveAll(work)
				return fmt.Errorf("移动到目标目录失败: %w", err)
			}
			fmt.Printf("已导入到 %s\n", dst)
			fmt.Printf("  备份别名  %s\n", res.Manifest.Alias)
			fmt.Printf("  创建时间  %s\n", res.Manifest.Created)
			fmt.Printf("  容器指纹  %s\n", res.Manifest.Fingerprint)
			fmt.Printf("  SHA-256   %s（校验通过）\n", res.Manifest.SHA256)
			fmt.Printf("  内容      %d 个条目，数据 %s\n", res.Entries, img.FormatSize(res.Bytes))
			if name != "" {
				hint("启动：abox start -r %s -n %s --net", dst, name)
			} else {
				hint("启动：abox start -r %s -n <别名> --net", dst)
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&name, "name", "n", "", "导入后准备使用的别名（只用于输出启动提示，目标目录以位置参数为准）")
	cmd.Flags().BoolVar(&force, "force", false, "目标目录非空时整体替换")
	return cmd
}

// progressPrinter 输出 App 可解析的进度行 ABOX_PROGRESS=<0..100>，按整数百分比去重。
func progressPrinter() func(done, total int64) {
	last := -1
	return func(done, total int64) {
		if total <= 0 {
			return
		}
		pct := int(done * 100 / total)
		if pct < 0 {
			pct = 0
		} else if pct > 100 {
			pct = 100
		}
		if pct == last {
			return
		}
		last = pct
		fmt.Fprintf(os.Stderr, "ABOX_PROGRESS=%d\n", pct)
	}
}
