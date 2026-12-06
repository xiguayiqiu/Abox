//go:build !(linux && (arm64 || arm))

package e2fs

import "io/fs"

// 其它平台（PC 的 amd64、macOS、测试用的 host 构建）不内置工具：
// 发行版自带的 e2fsprogs 更全，Lookup 直接走 PATH。
var dataFS fs.FS

var dataDir = ""
var dataArch = ""
