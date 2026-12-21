package com.yiqiu.gycore.abox.terminal

import java.util.Properties

/**
 * 终端「预设主题」：几套主流 Linux 发行版风格的完整色板。
 *
 * 每套包含背景、前景、光标与 ANSI 标准 16 色（8 常规 + 8 亮色），与模拟器
 * `TerminalColorScheme.updateWith` 的键一一对应。选中高亮色没有独立槽位：
 * 模拟器对选区用「前景/背景反转」渲染，色板里 fg/bg 换掉，选中底色与文字色
 * 就自动跟着这套预设走。
 *
 * 只定义色板本身，文案在 app 侧按 id 查字符串资源（发行版名不翻译）。
 */
object TermPresets {

    /** 预设 id 与内置键序：空串代表「不套预设，用内置默认色板」。 */
    const val DEFAULT = ""
    val PRESET_IDS = listOf("ubuntu", "kali", "debian", "matrix")

    /** 单个预设的完整色板。 */
    class Scheme(
        val id: String,
        /** 背景色（ARGB）。 */
        val background: Int,
        /** 前景色（ARGB）。 */
        val foreground: Int,
        /** 光标色（ARGB）。 */
        val cursor: Int,
        /** ANSI 标准 16 色，下标 0..7 常规、8..15 亮色。 */
        val ansi: IntArray,
    )

    /**
     * Ubuntu 经典终端（Aubergine 紫 + Tango 色板）：
     * 背景 #300A24 是 Ubuntu 官方的深紫，ANSI 用的就是 GNOME 的 Tango 标准 16 色。
     */
    val UBUNTU = Scheme(
        id = "ubuntu",
        background = 0xFF300A24.toInt(),
        foreground = 0xFFEEEEEC.toInt(),
        cursor = 0xFFFFFFFF.toInt(),
        ansi = intArrayOf(
            0xFF2E3436.toInt(), 0xFFCC0000.toInt(), 0xFF4E9A06.toInt(), 0xFFC4A000.toInt(),
            0xFF3465A4.toInt(), 0xFF75507B.toInt(), 0xFF06989A.toInt(), 0xFFD3D7CF.toInt(),
            0xFF555753.toInt(), 0xFFEF2929.toInt(), 0xFF8AE234.toInt(), 0xFFFCE94F.toInt(),
            0xFF729FCF.toInt(), 0xFFAD7FA8.toInt(), 0xFF34E2E2.toInt(), 0xFFEEEEEC.toInt(),
        ),
    )

    /**
     * Kali 黑底终端（Kali-Dark 风格）：纯黑底、灰白字，16 色是标准的 Kali 基础色板。
     */
    val KALI = Scheme(
        id = "kali",
        background = 0xFF000000.toInt(),
        foreground = 0xFFD4D4D4.toInt(),
        cursor = 0xFFFFFFFF.toInt(),
        ansi = intArrayOf(
            0xFF000000.toInt(), 0xFFA60000.toInt(), 0xFF00A600.toInt(), 0xFFA6A600.toInt(),
            0xFF0000A6.toInt(), 0xFFA600A6.toInt(), 0xFF00A6A6.toInt(), 0xFFA6A6A6.toInt(),
            0xFF3F3F3F.toInt(), 0xFFFF0000.toInt(), 0xFF00FF00.toInt(), 0xFFFFFF00.toInt(),
            0xFF0000FF.toInt(), 0xFFFF00FF.toInt(), 0xFF00FFFF.toInt(), 0xFFFFFFFF.toInt(),
        ),
    )

    /**
     * Debian 深色终端：近黑底，红色系沿用 Debian 品牌深红 #A80030 / 亮红 #D70751，
     * 其余沿用 Tango 标准色，整体比 Kali 更「暖」。
     */
    val DEBIAN = Scheme(
        id = "debian",
        background = 0xFF101010.toInt(),
        foreground = 0xFFE6E6E6.toInt(),
        cursor = 0xFFFFFFFF.toInt(),
        ansi = intArrayOf(
            0xFF2E3436.toInt(), 0xFFA80030.toInt(), 0xFF4E9A06.toInt(), 0xFFC4A000.toInt(),
            0xFF3465A4.toInt(), 0xFF75507B.toInt(), 0xFF06989A.toInt(), 0xFFD3D7CF.toInt(),
            0xFF555753.toInt(), 0xFFD70751.toInt(), 0xFF8AE234.toInt(), 0xFFFCE94F.toInt(),
            0xFF729FCF.toInt(), 0xFFAD7FA8.toInt(), 0xFF34E2E2.toInt(), 0xFFEEEEEC.toInt(),
        ),
    )

    /**
     * 黑客帝国（Matrix）风格：纯黑底 + 招牌绿，整组 ANSI 都是绿色系渐变，
     * 光标也是 Matrix 绿，一眼就是数字雨的味道。
     */
    val MATRIX = Scheme(
        id = "matrix",
        background = 0xFF000000.toInt(),
        foreground = 0xFF00FF41.toInt(),
        cursor = 0xFF00FF41.toInt(),
        ansi = intArrayOf(
            0xFF000000.toInt(), 0xFF003300.toInt(), 0xFF00FF00.toInt(), 0xFF41FF00.toInt(),
            0xFF00FF41.toInt(), 0xFF33FF00.toInt(), 0xFF00FF88.toInt(), 0xFFB7FF9F.toInt(),
            0xFF333333.toInt(), 0xFF66FF00.toInt(), 0xFF99FF33.toInt(), 0xFFCCFF00.toInt(),
            0xFF00FF66.toInt(), 0xFF66FF99.toInt(), 0xFF00FFCC.toInt(), 0xFFFFFFFF.toInt(),
        ),
    )

    private val ALL = listOf(UBUNTU, KALI, DEBIAN, MATRIX)

    /** 按 id 查预设；空串或未知 id 返回 null（用内置默认色板）。 */
    fun schemeOf(id: String?): Scheme? = ALL.firstOrNull { it.id == id }

    /** 终端视图的物理背景色：有预设用预设背景，否则用内置深色底。 */
    fun backgroundArgb(id: String?): Int = schemeOf(id)?.background ?: DEFAULT_BACKGROUND

    /** 模拟器用的默认深色底，与 `@color/term_bg`（#0C0E12）一致。 */
    const val DEFAULT_BACKGROUND = 0xFF0C0E12.toInt()

    /** 生成模拟器可直接消费的配色 Properties（键名见 TerminalColorScheme.updateWith）。 */
    fun propsOf(id: String?): Properties? {
        val s = schemeOf(id) ?: return null
        return Properties().apply {
            setProperty("foreground", argbHex(s.foreground))
            setProperty("background", argbHex(s.background))
            setProperty("cursor", argbHex(s.cursor))
            s.ansi.forEachIndexed { i, c -> setProperty("color$i", argbHex(c)) }
        }
    }

    /**
     * 内置默认色板的 Properties：未选任何预设时，把全局色板恢复到模拟器出厂值
     * （xterm 标准 16 色 + 白前景/黑底/白光标），避免上一次会话的预设残留在全局色板里。
     */
    fun defaultProps(): Properties = Properties().apply {
        setProperty("foreground", "#FFFFFF")
        setProperty("background", "#000000")
        setProperty("cursor", "#FFFFFF")
        intArrayOf(
            0xFF000000.toInt(), 0xFFCD0000.toInt(), 0xFF00CD00.toInt(), 0xFFCDCD00.toInt(),
            0xFF6495ED.toInt(), 0xFFCD00CD.toInt(), 0xFF00CDCD.toInt(), 0xFFE5E5E5.toInt(),
            0xFF7F7F7F.toInt(), 0xFFFF0000.toInt(), 0xFF00FF00.toInt(), 0xFFFFFF00.toInt(),
            0xFF5C5CFF.toInt(), 0xFFFF00FF.toInt(), 0xFF00FFFF.toInt(), 0xFFFFFFFF.toInt(),
        ).forEachIndexed { i, c -> setProperty("color$i", argbHex(c)) }
    }

    /** ARGB int → "#RRGGBB"（模拟器只认这个格式）。 */
    private fun argbHex(argb: Int): String = String.format("#%06X", argb and 0xFFFFFF)
}
