package com.yiqiu.gycore.abox.ui.screens

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import kotlin.math.abs

/**
 * 颜色选择器的纯逻辑回归测试：换算与坐标映射都在 TermColorMath 里，
 * 单测直接跑在 JVM（不碰 Android 类），保证界面换色与模拟器色板是同一套数。
 */
class TermColorMathTest {

    @Test
    fun `已知色拆 HSV 符合直觉`() {
        // 纯红：h=0，s=1，v=1
        val red = argbToHsv(0xFFFF0000.toInt())
        assertEquals(0f, red[0], 1f)
        assertEquals(1f, red[1], 0.01f)
        assertEquals(1f, red[2], 0.01f)
        // 白：s=0，v=1（h 无定义也算 0）
        val white = argbToHsv(0xFFFFFFFF.toInt())
        assertEquals(0f, white[1], 0.01f)
        assertEquals(1f, white[2], 0.01f)
        // 黑：v=0
        val black = argbToHsv(0xFF000000.toInt())
        assertEquals(0f, black[2], 0.01f)
        // 纯绿：h≈120
        val green = argbToHsv(0xFF00FF00.toInt())
        assertEquals(120f, green[0], 1f)
    }

    @Test
    fun `HSV 回 ARGB 再拆 HSV 应还原`() {
        for (h in 0 until 360 step 15) {
            for (s in listOf(0f, 0.25f, 0.5f, 0.75f, 1f)) {
                for (v in listOf(0f, 0.3f, 0.7f, 1f)) {
                    val argb = hsvToArgb(h.toFloat(), s, v)
                    val back = argbToHsv(argb)
                    // 纯黑（v=0）时色相/饱和度都无定义，整体跳过；
                    // 其余情况饱和、亮度必须还原，色相在 s=0 时无定义单独跳过
                    if (v > 0f) {
                        assertEquals(s, back[1], 0.02f)
                        assertEquals(v, back[2], 0.02f)
                        if (s > 0.05f) {
                            assertEquals(h.toFloat(), back[0], 2f)
                        }
                    }
                }
            }
        }
    }

    @Test
    fun `色板输出恒为不透明`() {
        for (h in 0 until 360 step 10) {
            val argb = hsvToArgb(h.toFloat(), 0.5f, 0.5f)
            assertTrue("alpha 该是 0xFF", (argb ushr 24) and 0xFF == 0xFF)
        }
    }

    @Test
    fun `hex 标签只显示 RGB 分量`() {
        assertEquals("#FFFFFF", argbHexLabel(0xFFFFFFFF.toInt()))
        assertEquals("#00FF00", argbHexLabel(0xFF00FF00.toInt()))
        assertEquals("#000000", argbHexLabel(0xFF000000.toInt()))
    }

    @Test
    fun `色环坐标与拖拽互逆`() {
        // 圆心偏移 (0,0) 是饱和 0；半径处饱和 1
        val (h0, s0) = offsetToHueSat(0f, 0f, 100f)
        assertEquals(0f, s0, 0.01f)
        // 正右方向 = 0°，半径一半 = 饱和 0.5
        val (h1, s1) = offsetToHueSat(50f, 0f, 100f)
        assertEquals(0f, h1, 0.01f)
        assertEquals(0.5f, s1, 0.01f)
        // 正上方向 = 90°
        val (h2, _) = offsetToHueSat(0f, 50f, 100f)
        assertEquals(90f, h2, 0.01f)
        // 拖出圈外：方向保留，饱和夹到 1
        val (h3, s3) = offsetToHueSat(300f, 0f, 100f)
        assertEquals(1f, s3, 0.01f)
        assertEquals(0f, h3, 0.01f)
        // 坐标回推：把 (hue,sat) 放回圆心坐标系
        val (ox, oy) = wheelOffset(90f, 1f, 100f)
        assertTrue(abs(ox) < 0.5f)
        assertEquals(100f, oy, 0.5f)
    }

    @Test
    fun `预设色全部合法且不透明`() {
        assertTrue(TERMINAL_PRESET_COLORS.isNotEmpty())
        for (c in TERMINAL_PRESET_COLORS) {
            assertTrue("预设色该是不透明 ARGB", (c ushr 24) and 0xFF == 0xFF)
            val hsv = argbToHsv(c)
            assertFalse("灰色不该有饱和分量", hsv[1] > 0.05f && hsv[2] < 0.5f)
        }
    }
}
