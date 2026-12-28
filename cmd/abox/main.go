// abox：在已获取 Root 权限的 Android 设备上运行标准 Linux 发行版的类 chroot 方案。
//
// 单个二进制承担全部角色：用户敲的 CLI、实例守护进程 __daemon、容器会话进程
// __holder、以及命名空间入口 __entry，靠隐藏子命令区分，方便 push 到设备后使用。
package main

import (
	"os"
	"time"

	"abox/internal/cli"
)

// VERSION 是 abox 二进制的版本号，唯一来源。
//
// 放在这里而不是 internal/cli 里，是因为 package main 不能被 import：
// main 在启动时把它注入 cli.Version，Makefile 与 App 构建也都从这里取版本。
// App 的版本号另有来源（Abox-app-android/app/build.gradle 的 versionName，带 +pN 后缀）；
// 两边数字部分相同，+ 后缀不参与比较。改版本只改这一行，LOG.md 同步记一条。
const VERSION = "0.3.24"

func main() {
	// 全量固定上海时区（东八区，1991 年后无夏令时，恒定 UTC+8），
	// 不依赖设备系统时区；Android 上找不到 tzdata 时回退固定偏移。
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		loc = time.FixedZone("CST", 8*60*60)
	}
	time.Local = loc

	cli.Version = VERSION
	os.Exit(cli.Run(os.Args[1:]))
}
