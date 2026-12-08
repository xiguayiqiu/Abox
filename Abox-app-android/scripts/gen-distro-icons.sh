#!/usr/bin/env bash
# 从 Abox-app/frontend/src/distroLogos.ts + distroBrand.ts 生成发行版图标资源。
#
# 为什么用脚本而不是手写：logo 的真相只有一处（Simple Icons 的单路径 SVG + 品牌色表）。
# 手抄进 drawable 就会出现「前端有、原生没有」或颜色不一致，而这类问题只在列表里看得见。
# 改发行版品牌请改那两个 TS 文件，然后重跑本脚本。
#
# 产物：
#   res/drawable/ic_distro_<name>.xml            有 logo 的发行版（品牌色单色填充）
#   res/values/distro_brands.xml                 全部发行版的品牌色（没有 logo 时画色块徽标）
#   java/.../ui/components/DistroIcons.kt        name → 图标资源 / 品牌色资源 / 缩写
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
SRC=$(dirname "$ROOT")
LOGOS="$SRC/Abox-app/frontend/src/distroLogos.ts"
BRAND="$SRC/Abox-app/frontend/src/distroBrand.ts"
RES="$ROOT/app/src/main/res"
KT="$ROOT/app/src/main/java/com/yiqiu/gycore/abox/ui/components"

[ -f "$LOGOS" ] || { echo "缺少 $LOGOS"; exit 1; }
[ -f "$BRAND" ] || { echo "缺少 $BRAND"; exit 1; }
mkdir -p "$RES/drawable" "$KT"
rm -f "$RES"/drawable/ic_distro_*.xml

python3 - "$LOGOS" "$BRAND" "$RES" "$KT" <<'PY'
import pathlib, re, sys

logos_p, brand_p, res, kt = map(pathlib.Path, sys.argv[1:5])
src = logos_p.read_text()
brand = brand_p.read_text()

# name -> (color, path)
logos = {}
for name, color, path in re.findall(
    r'^\s*([a-z0-9_]+):\s*\{\s*color:\s*"([^"]+)",\s*path:\s*"(.*?)"\s*\}', src, re.M
):
    logos[name] = (color, path)

# name -> (color, fg, short)
brands = {}
for name, color, fg, short in re.findall(
    r'^\s*([a-z0-9_]+):\s*\{\s*color:\s*"([^"]+)",\s*fg:\s*"([^"]+)",\s*short:\s*"([^"]*)"\s*\}',
    brand, re.M,
):
    brands[name] = (color, fg, short)

names = sorted(set(logos) | set(brands))

for name, (color, path) in sorted(logos.items()):
    (res / "drawable" / f"ic_distro_{name}.xml").write_text(
        '<?xml version="1.0" encoding="utf-8"?>\n'
        '<!-- 由 scripts/gen-distro-icons.sh 从 distroLogos.ts 生成（Simple Icons, CC0-BY 4.0），勿手改 -->\n'
        '<vector xmlns:android="http://schemas.android.com/apk/res/android"\n'
        '    android:width="24dp"\n    android:height="24dp"\n'
        '    android:viewportWidth="24"\n    android:viewportHeight="24">\n'
        f'    <path android:fillColor="{color}" android:pathData="{path}" />\n'
        "</vector>\n"
    )

xml = [
    '<!-- 由 scripts/gen-distro-icons.sh 从 distroBrand.ts 生成，勿手改 -->',
    "<resources>",
]
for n in names:
    c = brands[n][0] if n in brands else logos[n][0]
    xml.append(f'    <color name="distro_color_{n}">{c}</color>')
xml.append("</resources>")
(res / "values" / "distro_brands.xml").write_text("\n".join(xml) + "\n")

k = [
    "package com.yiqiu.gycore.abox.ui.components",
    "",
    "import com.yiqiu.gycore.abox.R",
    "",
    "/** 由 scripts/gen-distro-icons.sh 生成，勿手改：改品牌表后重跑脚本。 */",
    "object DistroIcons {",
    "    fun icon(name: String): Int? = when (name.lowercase()) {",
]
for n in sorted(logos):
    k.append(f'        "{n}" -> R.drawable.ic_distro_{n}')
k += [
    '        else -> null',
    "    }",
    "",
    "    /** 没有 logo 时的兜底徽标文字（品牌表里的缩写，空则取首字母）。 */",
    "    fun short(name: String): String = when (name.lowercase()) {",
]
for n in sorted(brands):
    short = brands[n][2].replace('"', '\\"')
    k.append(f'        "{n}" -> "{short}"')
k += [
    '        else -> name.take(1).uppercase()',
    "    }",
    "",
    "    fun colorRes(name: String): Int = when (name.lowercase()) {",
]
for n in names:
    k.append(f'        "{n}" -> R.color.distro_color_{n}')
k += [
    '        else -> R.color.distro_color_fallback',
    "    }",
    "}",
    "",
]
pathlib.Path(kt / "DistroIcons.kt").write_text("\n".join(k))
print(f"图标 {len(logos)} 个、品牌 {len(names)} 条")
PY

# 兜底色：品牌表里的 fallback
grep -q 'distro_color_fallback' "$RES/values/distro_brands.xml" || {
    python3 - "$RES/values/distro_brands.xml" <<'PY'
import pathlib, sys
p = pathlib.Path(sys.argv[1]); s = p.read_text()
s = s.replace("</resources>", '    <color name="distro_color_fallback">#625B71</color>\n</resources>')
p.write_text(s)
PY
}
echo "已生成：$RES/drawable/ic_distro_*.xml、$RES/values/distro_brands.xml、$KT/DistroIcons.kt"
