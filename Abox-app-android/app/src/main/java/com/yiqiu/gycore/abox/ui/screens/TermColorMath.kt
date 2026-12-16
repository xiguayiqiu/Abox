package com.yiqiu.gycore.abox.ui.screens

import kotlin.math.atan2
import kotlin.math.sqrt

/**
 * 颜色数学工具：ARGB int 与 HSV 之间的换算，以及常用的终端预设色。
 *
 * 刻意不 import 任何 Android 类——这组函数要能在纯 JVM 单测里跑，
 * 换色与显示用同一份实现，界面和模拟器之间才不会出现「选的是 A 显示成 B」。
 *
 * 色板与终端模拟器一致：int 形态为 0xAARRGGBB，颜色分量各占 8 位。
 */

/** ARGB int → HSV。h ∈ [0,360)，s / v ∈ [0,1]。alpha 不参与换算。 */
fun argbToHsv(argb: Int): FloatArray {
    val r = ((argb ushr 16) and 0xFF) / 255f
    val g = ((argb ushr 8) and 0xFF) / 255f
    val b = (argb and 0xFF) / 255f
    val max = maxOf(r, g, b)
    val min = minOf(r, g, b)
    val d = max - min
    val v = max
    val s = if (max == 0f) 0f else d / max
    var h = 0f
    if (d != 0f) {
        h = when (max) {
            r -> ((g - b) / d) % 6f
            g -> (b - r) / d + 2f
            else -> (r - g) / d + 4f
        }
        h *= 60f
        if (h < 0f) h += 360f
    }
    return floatArrayOf(h, s, v)
}

/** HSV → ARGB int（0xFF000000 | 0xRRGGBB）。h ∈ [0,360)，s / v ∈ [0,1]。 */
fun hsvToArgb(h: Float, s: Float, v: Float): Int {
    val hh = (((h % 360f) + 360f) % 360f) / 60f
    val i = hh.toInt()
    val f = hh - i
    val p = v * (1f - s)
    val q = v * (1f - f * s)
    val t = v * (1f - (1f - f) * s)
    val (rr, gg, bb) = when (i) {
        0 -> Triple(v, t, p)
        1 -> Triple(q, v, p)
        2 -> Triple(p, v, t)
        3 -> Triple(p, q, v)
        4 -> Triple(t, p, v)
        else -> Triple(v, p, q)
    }
    val r = (rr.coerceIn(0f, 1f) * 255f).toInt()
    val g = (gg.coerceIn(0f, 1f) * 255f).toInt()
    val b = (bb.coerceIn(0f, 1f) * 255f).toInt()
    return 0xFF000000.toInt() or (r shl 16) or (g shl 8) or b
}

/** 给设置页右侧摘要用的短标签：默认回 "Default"，否则 #RRGGBB。 */
fun argbHexLabel(argb: Int): String = "#%06X".format(argb and 0xFFFFFF)

/** 终端常用预设前景色（ARGB）。顺序就是选择器里的展示顺序。 */
val TERMINAL_PRESET_COLORS: List<Int> = listOf(
    0xFFFFFFFF.toInt(), // 白（默认）
    0xFF00FF00.toInt(), // 经典终端绿
    0xFF00FFFF.toInt(), // 青
    0xFFFFFF00.toInt(), // 黄
    0xFFFF0000.toInt(), // 红
    0xFFFF00FF.toInt(), // 品红
    0xFF5C5CFF.toInt(), // 亮蓝
    0xFFFFAF00.toInt(), // 琥珀
    0xFF7F7F7F.toInt(), // 灰
)

/** 色环里把 (hue, saturation) 换算成以圆心为原点的像素偏移（hue 顺时针、0° 在三点钟方向）。 */
internal fun wheelOffset(hueDeg: Float, saturation: Float, radiusPx: Float): Pair<Float, Float> {
    val rad = Math.toRadians(hueDeg.toDouble())
    val dist = (saturation.coerceIn(0f, 1f) * radiusPx).toFloat()
    return (Math.cos(rad).toFloat() * dist) to (Math.sin(rad).toFloat() * dist)
}

/** 像素偏移 → (hue, saturation)；越出圆边就按方向夹到边缘（拖到圈外不丢颜色）。 */
internal fun offsetToHueSat(x: Float, y: Float, radiusPx: Float): Pair<Float, Float> {
    var dist = sqrt(x * x + y * y)
    if (dist > radiusPx && radiusPx > 0f) {
        dist = radiusPx // 只保留方向，把饱和夹到 1
    }
    val sat = if (radiusPx > 0f) (dist / radiusPx).coerceIn(0f, 1f) else 0f
    var hue = Math.toDegrees(atan2(y.toDouble(), x.toDouble())).toFloat()
    if (hue < 0f) hue += 360f
    return hue to sat
}
