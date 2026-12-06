//go:build linux && arm

package e2fs

import (
	"embed"
	"io/fs"
)

// embeddedData 是 abox 自带的 armv7 e2fsprogs，见 embed_arm64.go 的说明。
//
//go:embed all:data/arm
var embeddedData embed.FS

var dataFS fs.FS = embeddedData

var dataDir = "data/arm"
var dataArch = "arm"
