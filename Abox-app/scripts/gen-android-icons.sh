#!/usr/bin/env bash
# 生成 Abox App 的 Android 启动图标（覆盖 build/android 的模板 W 图标）。
#
# 分层依据 logo.svg：
#   background  = 对角渐变（#3D55E8 → #6236CC → #1E1B4B），全出血
#   foreground  = 玻璃盒子生物，缩放 62% 居中，落在自适应图标 66% 安全区内
#   monochrome  = Material You 主题图标变体（白色轮廓）
#   legacy      = API 21–25 用 logo.svg 整块圆角板；round 版加圆形蒙版
#
# 依赖：rsvg-convert、python3-PIL。由 `make app` 自动调用。
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
RES="$ROOT/build/android/app/src/main/res"
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT

command -v rsvg-convert >/dev/null || { echo "缺少 rsvg-convert" >&2; exit 1; }

# ---------- 分层 SVG ----------
cat > "$TMP/bg.svg" <<'SVG'
<svg xmlns="http://www.w3.org/2000/svg" width="192" height="192" viewBox="0 0 192 192">
  <defs><linearGradient id="bg" x1="0" y1="0" x2="192" y2="192" gradientUnits="userSpaceOnUse">
    <stop offset=".15" stop-color="#3D55E8"/><stop offset=".6" stop-color="#6236CC"/>
    <stop offset="1" stop-color="#1E1B4B"/></linearGradient></defs>
  <rect width="192" height="192" fill="url(#bg)"/>
</svg>
SVG

cat > "$TMP/fg.svg" <<'SVG'
<svg xmlns="http://www.w3.org/2000/svg" width="192" height="192" viewBox="0 0 192 192" fill="none">
  <defs><linearGradient id="glass" x1="96" y1="26" x2="96" y2="166" gradientUnits="userSpaceOnUse">
    <stop stop-color="#fff" stop-opacity=".45"/><stop offset=".55" stop-color="#fff" stop-opacity=".24"/>
    <stop offset="1" stop-color="#fff" stop-opacity=".12"/></linearGradient></defs>
  <g transform="translate(96 96) scale(0.62) translate(-96 -96)">
    <path fill="url(#glass)" fill-rule="nonzero" stroke="#fff" stroke-opacity=".75" stroke-width="2.5"
      d="M54 88a42 42 0 0 1 17.6-34.2L58.7 33.5a5 5 0 0 1 8.6-5L78.6 49.8a42 42 0 0 1 34.8 0l11.3-21.3a5 5 0 0 1 8.6 5l-12.9 20.3a42 42 0 0 1 17.6 34.2l14 64a12 12 0 0 1-24 0l-3.1-14h-57.8l-3.1 14a12 12 0 0 1-24 0zM74 88l-6 36h56l-6-36z"/>
    <path d="M68 74a31 31 0 0 1 17-16" stroke="#fff" stroke-opacity=".85" stroke-width="4" stroke-linecap="round"/>
    <circle cx="82" cy="72" r="5.5" fill="#0B1233"/><circle cx="110" cy="72" r="5.5" fill="#0B1233"/>
  </g>
</svg>
SVG

cat > "$TMP/mono.svg" <<'SVG'
<svg xmlns="http://www.w3.org/2000/svg" width="192" height="192" viewBox="0 0 192 192" fill="none">
  <g transform="translate(96 96) scale(0.62) translate(-96 -96)">
    <path fill="#fff" fill-rule="nonzero"
      d="M54 88a42 42 0 0 1 17.6-34.2L58.7 33.5a5 5 0 0 1 8.6-5L78.6 49.8a42 42 0 0 1 34.8 0l11.3-21.3a5 5 0 0 1 8.6 5l-12.9 20.3a42 42 0 0 1 17.6 34.2l14 64a12 12 0 0 1-24 0l-3.1-14h-57.8l-3.1 14a12 12 0 0 1-24 0zM74 88l-6 36h56l-6-36z"/>
  </g>
</svg>
SVG

# ---------- 自适应图标各密度层 ----------
declare -A ADAPTIVE=( [mdpi]=108 [hdpi]=162 [xhdpi]=216 [xxhdpi]=324 [xxxhdpi]=432 )
declare -A LEGACY=( [mdpi]=48 [hdpi]=72 [xhdpi]=96 [xxhdpi]=144 [xxxhdpi]=192 )

for d in "${!ADAPTIVE[@]}"; do
  s=${ADAPTIVE[$d]}
  mkdir -p "$RES/mipmap-$d"
  rsvg-convert -w "$s" -h "$s" "$TMP/bg.svg"   -o "$RES/mipmap-$d/ic_launcher_background.png"
  rsvg-convert -w "$s" -h "$s" "$TMP/fg.svg"   -o "$RES/mipmap-$d/ic_launcher_foreground.png"
  rsvg-convert -w "$s" -h "$s" "$TMP/mono.svg" -o "$RES/mipmap-$d/ic_launcher_monochrome.png"
done

# ---------- legacy 整块图标 + 圆形变体 ----------
for d in "${!LEGACY[@]}"; do
  s=${LEGACY[$d]}
  rsvg-convert -w "$s" -h "$s" "$ROOT/Abox-app/logo.svg" -o "$RES/mipmap-$d/ic_launcher.png" 2>/dev/null \
    || rsvg-convert -w "$s" -h "$s" "$ROOT/logo.svg" -o "$RES/mipmap-$d/ic_launcher.png"
done
python3 - "$RES" "${LEGACY[mdpi]}" "${LEGACY[hdpi]}" "${LEGACY[xhdpi]}" "${LEGACY[xxhdpi]}" "${LEGACY[xxxhdpi]}" <<'PY'
import sys
from PIL import Image, ImageDraw
res = sys.argv[1]
sizes = {"mdpi":48,"hdpi":72,"xhdpi":96,"xxhdpi":144,"xxxhdpi":192}
for d, s in sizes.items():
    im = Image.open(f"{res}/mipmap-{d}/ic_launcher.png").convert("RGBA")
    mask = Image.new("L", (s*4, s*4), 0)
    ImageDraw.Draw(mask).ellipse((0,0,s*4-1,s*4-1), fill=255)
    mask = mask.resize((s, s), Image.LANCZOS)
    out = Image.new("RGBA", (s, s), (0,0,0,0))
    out.paste(im, (0,0), mask)
    out.save(f"{res}/mipmap-{d}/ic_launcher_round.png")
PY

# ---------- 自适应图标 XML（API 26+） ----------
mkdir -p "$RES/mipmap-anydpi-v26"
for name in ic_launcher ic_launcher_round; do
cat > "$RES/mipmap-anydpi-v26/$name.xml" <<'XML'
<?xml version="1.0" encoding="utf-8"?>
<adaptive-icon xmlns:android="http://schemas.android.com/apk/res/android">
    <background android:drawable="@mipmap/ic_launcher_background" />
    <foreground android:drawable="@mipmap/ic_launcher_foreground" />
    <monochrome android:drawable="@mipmap/ic_launcher_monochrome" />
</adaptive-icon>
XML
done

echo "Android 图标已生成到 $RES/mipmap-*"
