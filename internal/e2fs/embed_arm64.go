//go:build linux && arm64

package e2fs

import (
	"embed"
	"io/fs"
)

// embeddedData 是 abox 自带的 arm64 e2fsprogs。data/ 下的内容由
// scripts/build-e2fsprogs.sh 生成，仓库里只留 .gitkeep；all: 前缀既保证空目录
// 也能编译，也能把后放进来的二进制收进来。
//
//go:embed all:data/arm64
var embeddedData embed.FS

// dataFS 用 fs.FS 而不是 embed.FS，测试才能塞一份假进去验证解包逻辑。
var dataFS fs.FS = embeddedData

var dataDir = "data/arm64"
var dataArch = "arm64"
