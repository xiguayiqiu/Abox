#!/usr/bin/env bash
# 组装 Magisk 模块 zip：Abox-module/ 的源文件 + dist 里的 Android 产物 + 生成的版本号。
#
# 产物只进 dist/（已 gitignore），源码目录里不会留下二进制。
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
SRC="$ROOT/Abox-module"
OUT="$ROOT/dist"
STAGE="$OUT/module-stage"
ROOTGO="$ROOT/internal/cli/root.go"

VERSION=$(sed -n 's/^const Version = "\(.*\)"/\1/p' "$ROOTGO")
if [ -z "$VERSION" ]; then
	echo "读不到 internal/cli/root.go 里的 Version" >&2
	exit 1
fi
# versionCode：0.2.10 -> 20010，够 Magisk 判断新旧
CODE=$(awk -F. 'BEGIN{s=0} {s = $1*10000 + $2*100 + $3} END{print s}' <<<"$VERSION")

ARM64="$OUT/abox-android-arm64"
ARM32="$OUT/abox-android-arm"
if [ ! -f "$ARM64" ]; then
	echo "缺少 $ARM64，先执行 make android-arm64" >&2
	exit 1
fi

ZIP="$OUT/abox-module-v$VERSION.zip"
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

# 版本信息由构建注入，源码里的 module.prop 保持占位值。
python3 - "$STAGE/module.prop" "$VERSION" "$CODE" <<'PY'
import sys
path, version, code = sys.argv[1], sys.argv[2], sys.argv[3]
lines = []
for line in open(path, encoding="utf-8"):
    if line.startswith("version="):
        line = f"version=v{version}\n"
    elif line.startswith("versionCode="):
        line = f"versionCode={code}\n"
    lines.append(line)
open(path, "w", encoding="utf-8").write("".join(lines))
PY

chmod 755 "$STAGE/customize.sh" "$STAGE/META-INF/com/google/android/update-binary"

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
echo "  内含 $(du -h "$ZIP" | cut -f1)，version=v$VERSION versionCode=$CODE"
echo "  安装：Magisk → 模块 → 从本地安装，或 make module-install"
