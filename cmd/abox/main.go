// abox：在已获取 Root 权限的 Android 设备上运行标准 Linux 发行版的类 chroot 方案。
//
// 单个二进制承担全部角色：用户敲的 CLI、实例守护进程 __daemon、容器会话进程
// __holder、以及命名空间入口 __entry，靠隐藏子命令区分，方便 push 到设备后使用。
package main

import (
	"os"

	"abox/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:]))
}
