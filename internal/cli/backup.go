package cli

import (
	"abox/internal/i18n"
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
		Use:   i18n.T("backup -n <别名> [-o <输出文件>]", "backup -n <alias> [-o <output file>]"),
		Short: i18n.T("把容器整个 rootfs 备份成 tar.xz / tar.gz（附带校验信息）", "Back up an entire container rootfs as tar.xz / tar.gz (with a manifest)"),
		Long: i18n.T(`把停止状态的容器 rootfs 目录整棵树打包，归档内附带校验信息。

导入（abox import）会先校验备份信息与内容完整性，校验不通过的压缩包无法导入。
容器还在运行时会拒绝备份——先 abox stop -n <别名>。

输出文件默认是当前目录下的 <别名>.tar.xz；加 --gz 或用 .tar.gz/.tgz 后缀输出 gzip。`, "Packs the whole rootfs directory tree of a stopped container, with a manifest inside the archive.\n\nImport (abox import) verifies the manifest and content integrity first; an archive that fails verification cannot be imported.\nBacking up a running container is refused — run abox stop -n <alias> first.\n\nThe output defaults to <alias>.tar.xz in the current directory; pass --gz or use a .tar.gz/.tgz suffix for gzip."),
		Example: i18n.T(`  abox stop -n ubuntu
  abox backup -n ubuntu                       # 生成 ./ubuntu.tar.xz
  abox backup -n ubuntu -o /sdcard/Abox/Backups/ubuntu.tar.gz --gz
  abox import /sdcard/Abox/Backups/ubuntu.tar.gz /data/local/Abox/Rootfs/ubuntu`, "  abox stop -n ubuntu\n  abox backup -n ubuntu                       # creates ./ubuntu.tar.xz\n  abox backup -n ubuntu -o /sdcard/Abox/Backups/ubuntu.tar.gz --gz\n  abox import /sdcard/Abox/Backups/ubuntu.tar.gz /data/local/Abox/Rootfs/ubuntu"),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if name == "" {
				return errors.New(i18n.T("必须用 -n 指定要备份的容器别名，例如 abox backup -n ubuntu", "Use -n to specify the container alias to back up, e.g. abox backup -n ubuntu"))
			}
			if err := inst.ValidateName(name); err != nil {
				return err
			}
			created := ""
			image := source
			m, err := inst.Load(name)
			if err == nil {
				if m.Running() || m.Starting() {
					return i18n.Errorf("实例 %s 正在运行：请先 abox stop -n %s 再备份（运行中的文件系统拷贝出来不可靠）", "Instance %s is running: run abox stop -n %s before backing up (copying a live filesystem is unreliable)", name, name)
				}
				if image == "" {
					image = m.Image
				}
				if !m.CreatedAt.IsZero() {
					created = m.CreatedAt.Format(time.RFC3339)
				}
			} else if image == "" {
				return i18n.Errorf("%w；也可以用 -r <rootfs 目录> 直接指定要备份的容器目录", "%w; or pass -r <rootfs directory> to specify the container directory directly", err)
			}
			if image == "" {
				return i18n.Errorf("实例 %s 没有记录 rootfs 来源，请用 -r <rootfs 目录> 指定", "Instance %s has no recorded rootfs source; specify it with -r <rootfs directory>", name)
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
			i18n.Printf("正在备份 %s → %s\n", "Backing up %s → %s\n", name, out)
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
			i18n.Printf("备份完成：%s\n", "Backup complete: %s\n", absOut)
			i18n.Printf("  容器      %s\n", "  Container  %s\n", mf.Alias)
			i18n.Printf("  指纹      %s\n", "  Fingerprint  %s\n", mf.Fingerprint)
			fmt.Printf("  SHA-256   %s\n", mf.SHA256)
			i18n.Printf("  内容      %d 个条目，数据 %s\n", "  Contents   %d entries, %s of data\n", mf.Entries, img.FormatSize(mf.Bytes))
			return nil
		},
	}
	cmd.Flags().StringVarP(&name, "name", "n", "", i18n.T("要备份的容器别名", "Container alias to back up"))
	cmd.Flags().StringVarP(&source, "rootfs", "r", "", i18n.T("rootfs 目录（实例已停止/已清理登记时可直接指定）", "rootfs directory (can be given directly if the instance is stopped or unregistered)"))
	cmd.Flags().StringVarP(&out, "out", "o", "", i18n.T("输出文件，默认 ./<别名>.tar.xz", "Output file, default ./<alias>.tar.xz"))
	cmd.Flags().BoolVar(&gz, "gz", false, i18n.T("用 gzip 压缩（默认 xz，体积更小）", "Compress with gzip (default xz, smaller)"))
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
		Use:   i18n.T("import <备份压缩包> <目标目录>", "import <backup archive> <target directory>"),
		Short: i18n.T("校验并导入 Abox 备份容器", "Verify and import an Abox container backup"),
		Long: i18n.T(`导入 abox backup 生成的备份压缩包：

1. 先校验备份信息，缺失或不匹配（例如普通 rootfs 压缩包、被改过的归档）直接拒绝；
2. 解包到临时目录并校验内容完整性；
3. 全部通过后才原子替换到目标目录。

目标目录已存在且非空时需要 --force（会用备份内容整体替换）。`, "Import an archive created by abox backup:\n\n1. Verify the backup manifest first; reject missing or mismatched ones (such as plain rootfs archives or tampered archives);\n2. Unpack into a temporary directory and verify content integrity;\n3. Only after all checks pass, atomically replace the target directory.\n\nIf the target directory already exists and is not empty, --force is required (replaces it entirely with the backup contents)."),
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
				return i18n.Errorf("备份压缩包不可用: %w", "Backup archive unavailable: %w", err)
			}
			if st.IsDir() {
				return i18n.Errorf("%s 是目录，import 需要 .tar.xz / .tar.gz 备份压缩包", "%s is a directory; import needs a .tar.xz / .tar.gz backup archive", archive)
			}
			if ents, rerr := os.ReadDir(dst); rerr == nil && len(ents) > 0 && !force {
				return i18n.Errorf("目标目录 %s 非空；确认要覆盖导入请加 --force", "Target directory %s is not empty; pass --force to overwrite it", dst)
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
				return i18n.Errorf("无法清理目标目录 %s: %w", "Cannot clean target directory %s: %w", dst, err)
			}
			if err := os.Rename(work, dst); err != nil {
				_ = os.RemoveAll(work)
				return i18n.Errorf("移动到目标目录失败: %w", "Failed to move into target directory: %w", err)
			}
			i18n.Printf("已导入到 %s\n", "Imported to %s\n", dst)
			i18n.Printf("  备份别名  %s\n", "  Backup alias  %s\n", res.Manifest.Alias)
			i18n.Printf("  创建时间  %s\n", "  Created  %s\n", res.Manifest.Created)
			i18n.Printf("  容器指纹  %s\n", "  Fingerprint  %s\n", res.Manifest.Fingerprint)
			i18n.Printf("  SHA-256   %s（校验通过）\n", "  SHA-256   %s (verified)\n", res.Manifest.SHA256)
			i18n.Printf("  内容      %d 个条目，数据 %s\n", "  Contents   %d entries, %s of data\n", res.Entries, img.FormatSize(res.Bytes))
			if name != "" {
				hint(i18n.T("启动：abox start -r %s -n %s --net", "Start with: abox start -r %s -n %s --net"), dst, name)
			} else {
				hint(i18n.T("启动：abox start -r %s -n <别名> --net", "Start with: abox start -r %s -n <alias> --net"), dst)
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&name, "name", "n", "", i18n.T("导入后准备使用的别名（只用于输出启动提示，目标目录以位置参数为准）", "Alias to use after import (only for the start hint; the target directory comes from the positional argument)"))
	cmd.Flags().BoolVar(&force, "force", false, i18n.T("目标目录非空时整体替换", "Replace a non-empty target directory entirely"))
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
