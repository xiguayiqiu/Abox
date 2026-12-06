#!/usr/bin/env bash
# 组装 Magisk 模块 zip：Abox-module/ 的源文件 + dist 里的 Android 产物 + 生成的版本号。
#
# 产物只进 dist/（已 gitignore），源码目录里不会留下二进制。
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
SRC="$ROOT/Abox-module"
OUT="$ROOT/dist"
STAGE="$OUT/module-stage"
MAIN="$ROOT/cmd/abox/main.go"

VERSION=$(sed -n 's/^const VERSION = "\(.*\)"/\1/p' "$MAIN")
if [ -z "$VERSION" ]; then
	echo "读不到 cmd/abox/main.go 里的 VERSION" >&2
	exit 1
fi
# versionCode 只取数字部分：v0.1-beta -> 100，v0.2-beta -> 200，v0.2.10 -> 20010。
# 预发布后缀（beta/rc）不参与比较，Magisk 只看 versionCode 判断新旧。
CODE=$(sed 's/^v//' <<<"$VERSION" | awk -F'[.-]' '{printf "%d%02d%02d", $1, $2, $3==""?0:$3}')

ARM64="$OUT/abox-android-arm64"
ARM32="$OUT/abox-android-arm"
if [ ! -f "$ARM64" ]; then
	echo "缺少 $ARM64，先执行 make android-arm64" >&2
	exit 1
fi

ZIP="$OUT/abox-magisk-$VERSION.zip"
rm -rf "$STAGE"
mkdir -p "$STAGE/system/bin"
cp -a "$SRC"/. "$STAGE"/
rm -rf "$STAGE/build"
# 源码目录里放 .gitkeep 只是为了让 git 保留空的 system/bin；不该进包
find "$STAGE" -name '.gitkeep' -delete

cp "$ARM64" "$STAGE/system/bin/abox"
chmod 755 "$STAGE/system/bin/abox"
if [ -f "$ARM32" ]; then
	cp "$ARM32" "$STAGE/system/bin/abox.armv7"
	chmod 755 "$STAGE/system/bin/abox.armv7"
else
	echo "! 没有 $ARM32：32 位设备会装不上（make android-arm32 可补上）" >&2
fi

# 模块装的 abox 必须自带 e2fsprogs：stock Android 没有 mke2fs，没内置就做不了磁盘。
# 查的是二进制里有没有 embed 的文件名元数据（用 debugfs 这个不会和 mke2fs.conf
	# 撞前缀的名字），而不是 data/ 目录存不存在——
# 先 make e2fsprogs 之前编出来的 abox 是空的，只看目录会放过它。
check_embed() {
	local bin="$1" marker="$2" label="$3"
	[ -f "$bin" ] || return 0
	if ! grep -qa "$marker" "$bin"; then
		echo "! $label 里没有内置 e2fsprogs（$marker）：设备上做不了 ext4 磁盘" >&2
		if [ "${ABOX_ALLOW_NO_E2FS:-0}" != 1 ]; then
			echo "  先执行 make e2fsprogs 再 make module；确认要打包没有内置工具的版本：" >&2
			echo "  ABOX_ALLOW_NO_E2FS=1 make module" >&2
			exit 1
		fi
	else
		echo "  $label 已内置 e2fsprogs"
	fi
}
check_embed "$STAGE/system/bin/abox" "data/arm64/debugfs" "arm64"
check_embed "$STAGE/system/bin/abox.armv7" "data/arm/debugfs" "armv7"

# 版本信息由构建注入，源码里的 module.prop 保持占位值。
python3 - "$STAGE/module.prop" "$VERSION" "$CODE" <<'PY'
import sys
path, version, code = sys.argv[1], sys.argv[2], sys.argv[3]
if not version.startswith("v"):
    version = "v" + version
lines = []
for line in open(path, encoding="utf-8"):
    if line.startswith("version="):
        line = f"version={version}\n"
    elif line.startswith("versionCode="):
        line = f"versionCode={code}\n"
    lines.append(line)
open(path, "w", encoding="utf-8").write("".join(lines))
PY

chmod 755 "$STAGE/customize.sh" "$STAGE/META-INF/com/google/android/update-binary"
[ -f "$STAGE/service.sh" ] && chmod 755 "$STAGE/service.sh"

if command -v zip >/dev/null 2>&1; then
	rm -f "$ZIP"
	(cd "$STAGE" && zip -q -r -9 "$ZIP" .)
else
	# 没有 zip 命令时退回 python，保证 make module 在最小环境里也能出包
	python3 - "$STAGE" "$ZIP" <<'PY'
import os, sys, zipfile
stage, out = sys.argv[1], sys.argv[2]
with zipfile.ZipFile(out, "w", zipfile.ZIP_DEFLATED, compresslevel=9) as z:
    for root, _, files in os.walk(stage):
        for name in files:
            full = os.path.join(root, name)
            z.write(full, os.path.relpath(full, stage))
PY
fi

echo "Magisk 模块：$ZIP"
echo "  内含 $(du -h "$ZIP" | cut -f1)，version=$VERSION versionCode=$CODE"
echo "  安装：Magisk → 模块 → 从本地安装，或 make module-install"
