package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// 容器里的固定落点：与 App（Installer.installArun）保持一致，
// 两个入口装出来的布局必须是同一份。
const (
	installBinSub  = "usr/local/bin/arun"
	installInitSub = "etc/abox.init.d/00-arun"
	initScriptBody = "#!/bin/sh\nexec arun init\n"
)

// runInstall 把自己装进当前容器：二进制、目录结构与 /etc/abox.init.d/00-arun。
//
// App 建容器时会替用户做这一步；只用 abox 命令行、手上只有一个临时拷进来的 arun 的人，
// 容器里就没有 /etc/arun.d / /var/log/arun / 自启脚本，实例重启后监督进程也不会被带起来。
// 所以留一条自助命令：把 arun 拷进容器，跑一次 `arun install`，布局就齐了。
//
// --root 指到别的 rootfs 时同样可用（在宿主侧给目标 rootfs 装结构）。
func runInstall(l Layout, args []string) error {
	fs := flag.NewFlagSet("arun install", flag.ContinueOnError)
	fs.Usage = func() { fmt.Fprint(os.Stderr, msg(kUsage)) }
	force := fs.Bool("force", false, "版本一致也重装")
	if err := fs.Parse(args); err != nil {
		return err
	}

	self, err := os.Executable()
	if err != nil {
		return errors.New(msg(kInstallNoSelf))
	}
	bin := filepath.Join(l.Root, installBinSub)
	initPath := filepath.Join(l.Root, installInitSub)
	verPath := bin + ".version"

	// 目录结构与自启脚本无条件初始化/补齐：跳过复制二进制不等于跳过布局。
	// 用户可能只把 arun 拷进来、手工删过 /etc/arun.d，或者 App 装完后结构被清过。
	migrated, err := ensureLayout(l, initPath)
	if err != nil {
		return installErr(err)
	}

	already := !*force && isExecutable(bin) && sameVersionLine(readTrim(verPath))
	if already {
		fmt.Println(msg(kInstallAlready, VERSION, bin))
	} else {
		// 目标可能正被 arun init 用着：先拷成 .new 再 rename。
		// 原地覆盖一个正在执行的二进制会 ETXTBSY，rename 则只换名字、旧 inode 照常跑完。
		if !sameFile(self, bin) {
			if err := copyExecutable(self, bin); err != nil {
				return installErr(err)
			}
		}
		if err := os.WriteFile(verPath, []byte(VERSION+"\n"), 0o644); err != nil {
			return installErr(err)
		}
		fmt.Println(msg(kInstallOK, VERSION, bin))
	}
	fmt.Println(msg(kInstallLayout, layoutLine(l, initPath)))
	if migrated {
		fmt.Println(msg(kInstallMigrate, initPath))
	}
	return nil
}

// ensureLayout 建齐目录与 00-arun；返回自启脚本是否从旧写法迁移过来。
// systemd 模式的单元目录 /etc/systemd/system 与 openrc 模式的 /etc/init.d、
// /etc/conf.d 也在这里补齐：新装的容器默认跑 systemd 模式，但没有目录会让
// `arun add` 直接失败。
func ensureLayout(l Layout, initPath string) (migrated bool, err error) {
	for _, d := range []string{
		filepath.Join(l.Root, "usr/local/bin"),
		filepath.Dir(initPath),
		l.DefDir,
		l.systemdWantsDir(),
		l.openrcInitDir(),
		l.openrcConfDir(),
		l.LogDir,
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return false, err
		}
	}
	return ensureInitScript(initPath)
}

// layoutLine 排一行给输出看的结构清单：装完让人一眼确认该有的都在。
func layoutLine(l Layout, initPath string) string {
	return strings.Join([]string{
		l.DefDir, l.systemdWantsDir(), l.openrcInitDir(), l.LogDir, initPath,
	}, "  ")
}

// ensureInitScript 建 00-arun；只改写「还是旧默认内容」的那份，
// 用户自己动过的文件一律不碰（与 App 的安装脚本同一规则）。
func ensureInitScript(path string) (migrated bool, err error) {
	b, rerr := os.ReadFile(path)
	switch {
	case os.IsNotExist(rerr):
		if err := os.WriteFile(path, []byte(initScriptBody), 0o755); err != nil {
			return false, err
		}
		return false, os.Chmod(path, 0o755)
	case rerr != nil:
		return false, rerr
	}
	if strings.Contains(string(b), "exec arun supervise") {
		if err := os.WriteFile(path, []byte(initScriptBody), 0o755); err != nil {
			return false, err
		}
		return true, os.Chmod(path, 0o755)
	}
	// 已有且不是旧默认：内容不动，只补可执行位（手工建的脚本常忘了 chmod）
	if st, serr := os.Stat(path); serr == nil && st.Mode()&0o111 == 0 {
		_ = os.Chmod(path, 0o755)
	}
	return false, nil
}

// sameVersionLine 判断已装的版本标记是否同一版本线。
//
// App 装的那份带载荷后缀（如 0.1.0+p6，换了手册页也会变），同一个版本不该被打回无后缀：
// 只要前缀相同就当作一致，避免两边来回覆盖。
func sameVersionLine(marker string) bool {
	if marker == "" {
		return false
	}
	if marker == VERSION {
		return true
	}
	return strings.HasPrefix(marker, VERSION+"+")
}

func isExecutable(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir() && st.Mode()&0o111 != 0
}

func readTrim(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func sameFile(a, b string) bool {
	sa, err := os.Stat(a)
	if err != nil {
		return false
	}
	sb, err := os.Stat(b)
	if err != nil {
		return false
	}
	return os.SameFile(sa, sb)
}

func copyExecutable(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".new"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Chmod(tmp, 0o755); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// installErr 给权限类失败补一句「需要 root」：容器里默认是 root，
// 会撞上这条的多半是在宿主侧往别的 rootfs 里装、却没提权。
func installErr(err error) error {
	if errors.Is(err, os.ErrPermission) {
		return fmt.Errorf("%s: %w", msg(kInstallPerm), err)
	}
	return fmt.Errorf("%s: %w", msg(kInstallFail), err)
}
