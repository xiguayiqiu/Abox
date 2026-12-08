package com.yiqiu.gycore.abox.terminal

import android.content.Context
import android.content.SharedPreferences
import android.graphics.Typeface

/** 终端外观与行为偏好，全部落在 SharedPreferences。独立于主应用可能已有的 Prefs。 */
class TermPrefs(context: Context) {

    private val appContext = context.applicationContext
    private val sp: SharedPreferences =
        context.getSharedPreferences("abox_terminal", Context.MODE_PRIVATE)
    private val typefaceCache = HashMap<String, Typeface>()

    /** auto / dark / light */
    var theme: String
        get() = sp.getString("theme", "dark") ?: "dark"
        set(v) = sp.edit().putString("theme", v).apply()

    /** 字体族：monospace / sans / serif / 0xproto / jetbrains（后两个为内置 Nerd Font） */
    var fontFamily: String
        get() = sp.getString("font_family", "monospace") ?: "monospace"
        set(v) = sp.edit().putString("font_family", v).apply()

    val typeface: Typeface
        get() = when (fontFamily) {
            "sans" -> Typeface.SANS_SERIF
            "serif" -> Typeface.SERIF
            "0xproto" -> assetTypeface("fonts/0xProtoNerdFont-Regular.ttf")
            "jetbrains" -> assetTypeface("fonts/JetBrainsMonoNerdFont-Regular.ttf")
            else -> Typeface.MONOSPACE
        }

    /** createFromAsset 每次都要解析整个 TTF，按路径缓存。 */
    private fun assetTypeface(path: String): Typeface = typefaceCache.getOrPut(path) {
        try {
            Typeface.createFromAsset(appContext.assets, path)
        } catch (e: Exception) {
            Typeface.MONOSPACE
        }
    }

    /** 默认字号（sp）。 */
    var fontSizeSp: Int
        get() = sp.getInt("font_size", 15)
        set(v) = sp.edit().putInt("font_size", v).apply()

    /** 光标样式：0 块 / 1 下划线 / 2 竖线（对齐 TerminalEmulator 常量）。 */
    var cursorStyle: Int
        get() = sp.getInt("cursor_style", 0)
        set(v) = sp.edit().putInt("cursor_style", v).apply()

    /** 光标闪烁。 */
    var cursorBlink: Boolean
        get() = sp.getBoolean("cursor_blink", true)
        set(v) = sp.edit().putBoolean("cursor_blink", v).apply()

    /** 响铃：silent / vibrate / sound。 */
    var bell: String
        get() = sp.getString("bell", "vibrate") ?: "vibrate"
        set(v) = sp.edit().putString("bell", v).apply()

    /** 滚动行上限（回滚缓冲）。 */
    var scrollback: Int
        get() = sp.getInt("scrollback", 2000)
        set(v) = sp.edit().putInt("scrollback", v).apply()

    /** 列数变化（转屏/分屏）后自动写 stty + 清屏。 */
    var sttyOnResize: Boolean
        get() = sp.getBoolean("stty_on_resize", true)
        set(v) = sp.edit().putBoolean("stty_on_resize", v).apply()

    companion object {
        const val MIN_FONT = 10
        const val MAX_FONT = 28
        // 光标闪烁周期（ms），落在 TerminalView 允许区间内
        const val CURSOR_BLINK_RATE_MS = 500
    }
}
