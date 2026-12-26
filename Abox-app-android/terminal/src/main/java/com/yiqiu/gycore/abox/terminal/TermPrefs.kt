package com.yiqiu.gycore.abox.terminal

import android.content.Context
import android.content.SharedPreferences
import android.graphics.Bitmap
import android.graphics.Typeface
import android.os.Build
import android.os.VibrationEffect
import android.os.Vibrator
import android.provider.Settings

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

    /**
     * 终端预设配色方案 id（见 [TermPresets]）；空串 = 不套预设，用内置默认色板。
     * 与 [theme] 独立：theme 管界面明暗，colorScheme 管终端色板，两者可任意组合。
     */
    var colorScheme: String
        get() = sp.getString("color_scheme", "") ?: ""
        set(v) = sp.edit().putString("color_scheme", v).apply()

    /** 字体族：monospace / sans / serif / 0xproto / jetbrains（内置 Nerd Font）或 `file:` 用户字体 */
    var fontFamily: String
        get() = sp.getString("font_family", "monospace") ?: "monospace"
        set(v) = sp.edit().putString("font_family", v).apply()

    val typeface: Typeface
        get() = when (fontFamily) {
            "sans" -> Typeface.SANS_SERIF
            "serif" -> Typeface.SERIF
            "0xproto" -> assetTypeface("fonts/0xProtoNerdFont-Regular.ttf")
            "jetbrains" -> assetTypeface("fonts/JetBrainsMonoNerdFont-Regular.ttf")
            else -> userTypefaceOrMono()
        }

    /**
     * 用户自放字体（`file:` 前缀）读不到就回落等宽：文件被删、存储权限被收回、
     * 字体本身损坏，都不该让终端渲染起不来。
     */
    private fun userTypefaceOrMono(): Typeface =
        if (UserFonts.isUserKey(fontFamily)) UserFonts.typeface(fontFamily) ?: Typeface.MONOSPACE
        else Typeface.MONOSPACE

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
        get() = sp.getInt("font_size", 15).coerceIn(MIN_FONT, MAX_FONT)
        set(v) = sp.edit().putInt("font_size", v).apply()

    /** 背景图片：`/storage/emulated/0/Abox/Background/` 里某张图的绝对路径；空串就是不用背景。 */
    var backgroundImage: String
        get() = sp.getString("background_image", "") ?: ""
        set(v) = sp.edit().putString("background_image", v).apply()

    /**
     * 背景视频：同一目录里某个视频文件的绝对路径，空串就是不用。
     * 与 [backgroundImage] 互斥（选一个会清空另一个），但分成两个键存：
     * 图片那条已经发出去了，动它的语义会把老用户的设置读成视频路径。
     */
    var backgroundVideo: String
        get() = sp.getString("background_video", "") ?: ""
        set(v) = sp.edit().putString("background_video", v).apply()

    /** 背景透明度：0 = 图片完全显示，100 = 完全透明。存的是「透明度」而不是 alpha，界面上才不用反着说。 */
    var backgroundAlpha: Int
        get() = sp.getInt("background_alpha", DEFAULT_TRANSPARENCY)
        set(v) = sp.edit().putInt("background_alpha", v.coerceIn(MIN_TRANSPARENCY, MAX_TRANSPARENCY)).apply()

    /**
     * 自定义终端字体颜色（ARGB，与模拟器色板同一个 int 形态，如 0xFFFFFFFF）。
     * 0 = 不自定义，用主题默认前景色（白）。设置页「恢复默认」就是把它删掉。
     */
    var foregroundColor: Int
        get() = sp.getInt("foreground_color", 0)
        set(v) = sp.edit().putInt("foreground_color", v).apply()

    /** 恢复默认终端字体颜色（删除自定义值，回到主题默认前景色）。 */
    fun resetForegroundColor() {
        sp.edit().remove("foreground_color").apply()
    }

    /** 解码与缓存都在 [UserImages]；读不到（文件被删、权限被收回、格式不认识）就当没有背景。 */
    val backgroundBitmap: Bitmap?
        get() = UserImages.bitmap(backgroundImage)

    /** 光标样式：0 块 / 1 下划线 / 2 竖线（对齐 TerminalEmulator 常量）。 */
    var cursorStyle: Int
        get() = sp.getInt("cursor_style", 0)
        set(v) = sp.edit().putInt("cursor_style", v).apply()

    /** 光标闪烁。 */
    var cursorBlink: Boolean
        get() = sp.getBoolean("cursor_blink", true)
        set(v) = sp.edit().putBoolean("cursor_blink", v).apply()

    /**
     * 特殊按键的振动档位：off / light / normal / heavy。默认 normal。
     *
     * 走 Vibrator + VibrationEffect 明确指定时长与振幅，而不是 View.performHapticFeedback
     * 的系统常量（KEYBOARD_TAP / VIRTUAL_KEY 在很多 ROM 上轻到几乎无感，且无法调幅）。
     * 仍然尊重系统的「触摸反馈」开关，见 [performKeyHaptic]。
     *
     * 旧版只有布尔 key_haptics（默认开）：没写过新键时按它翻译一次，关→off、开→normal。
     */
    var keyHaptics: String
        get() {
            sp.getString(KEY_HAPTICS_LEVEL, null)?.let {
                return if (it in KEY_HAPTICS_LEVELS) it else LEVEL_NORMAL
            }
            return if (sp.getBoolean(LEGACY_KEY_HAPTICS, true)) LEVEL_NORMAL else LEVEL_OFF
        }
        set(v) = sp.edit()
            .putString(KEY_HAPTICS_LEVEL, if (v in KEY_HAPTICS_LEVELS) v else LEVEL_NORMAL)
            .apply()

    /** 档位对应的触感 (时长 ms, 振幅 1-255)；off 返回 null。 */
    fun keyHapticPulse(level: String = keyHaptics): Pair<Long, Int>? = when (level) {
        LEVEL_OFF -> null
        LEVEL_LIGHT -> 30L to 90
        LEVEL_HEAVY -> 80L to 255
        else -> 50L to 180
    }

    /** 响铃：silent / vibrate / sound。 */
    var bell: String
        get() = sp.getString("bell", "vibrate") ?: "vibrate"
        set(v) = sp.edit().putString("bell", v).apply()

    /**
     * 响铃音量（sound 模式）：0-100 的强度档位。
     * 与 [bellVibration] 分开存：两种模式各自记自己的强度，
     * 切换模式后回到各自的档位，不会串。
     */
    var bellVolume: Int
        get() = sp.getInt("bell_volume", 70).coerceIn(0, 100)
        set(v) = sp.edit().putInt("bell_volume", v.coerceIn(0, 100)).apply()

    /**
     * 振动强度（vibrate 模式）：0-100 的强度档位，
     * 终端响铃时按它换算 VibrationEffect 的振幅（1-255）。
     */
    var bellVibration: Int
        get() = sp.getInt("bell_vibration", 60).coerceIn(0, 100)
        set(v) = sp.edit().putInt("bell_vibration", v.coerceIn(0, 100)).apply()

    /**
     * 音量键行为：
     * - [VOLUME_FUNCTION]（默认，沿用旧行为）：音量上键开关左侧会话侧边栏、音量下键开关右侧工具
     *   侧边栏，按键事件整段吞掉，不调系统音量；
     * - [VOLUME_VOLUME]：还原系统音量调节，侧边栏只能用顶栏按钮或边缘滑出。
     */
    var volumeKeys: String
        get() = sp.getString(KEY_VOLUME_KEYS, VOLUME_FUNCTION)
            ?.takeIf { it in VOLUME_KEY_MODES } ?: VOLUME_FUNCTION
        set(v) = sp.edit()
            .putString(KEY_VOLUME_KEYS, if (v in VOLUME_KEY_MODES) v else VOLUME_FUNCTION)
            .apply()

    /**
     * 软键盘开关（终端顶栏按钮）：
     * - true：用户手动允许软键盘，忽略「外接 / scrcpy / adb 键盘」抑制，触摸终端任意处即弹软键盘；
     * - false（默认）：交由 [ExternalKeyboard] 自动判定，接了物理键盘或刚用过 adb 时不弹。
     * 持久化，避免每次重进终端都要重新打开。
     */
    var softKeyboardEnabled: Boolean
        get() = sp.getBoolean("soft_keyboard_enabled", false)
        set(v) = sp.edit().putBoolean("soft_keyboard_enabled", v).apply()

    /** 滚动行上限（回滚缓冲）。 */
    var scrollback: Int
        get() = sp.getInt("scrollback", 2000)
        set(v) = sp.edit().putInt("scrollback", v).apply()

    /** 底部特殊按键表（JSON 字符串）；没配过或配坏了都用 SpecialKeys.DEFAULT。 */
    var specialKeys: String
        get() = sp.getString("special_keys", "") ?: ""
        set(v) = sp.edit().putString("special_keys", v).apply()

    /**
     * 首次启动有没有问过存储权限。只问一次：「所有文件访问」要跳系统设置页，
     * 每次冷启动都拦一道会被当成 bug；没给的人之后从「下载字体」页里自己进去。
     */
    var storageAsked: Boolean
        get() = sp.getBoolean("storage_asked", false)
        set(v) = sp.edit().putBoolean("storage_asked", v).apply()

    /** 每个实例上次用的会话号：下次打开终端回到同一台会话前，而不是从头再来。 */
    fun lastSession(instance: String): Int = sp.getInt("last_session_$instance", 0)

    fun setLastSession(instance: String, session: Int) =
        sp.edit().putInt("last_session_$instance", session).apply()

    companion object {
        // 字号区间：2sp 到 40sp。下限留给「一屏塞下整份输出的」极端需求，
        // 上限到 40 是因为再大就只剩几个字，编辑类操作已经没法用了。
        const val MIN_FONT = 2
        const val MAX_FONT = 40
        // 光标闪烁周期（ms），落在 TerminalView 允许区间内
        const val CURSOR_BLINK_RATE_MS = 500

        // 背景透明度区间与默认值：默认压到 30% 是因为图片直接铺满会吃掉文字对比度
        const val MIN_TRANSPARENCY = 0
        const val MAX_TRANSPARENCY = 100
        const val DEFAULT_TRANSPARENCY = 30

        // 特殊按键振动档位，顺序就是设置页里的选项顺序。
        const val LEVEL_OFF = "off"
        const val LEVEL_LIGHT = "light"
        const val LEVEL_NORMAL = "normal"
        const val LEVEL_HEAVY = "heavy"
        val KEY_HAPTICS_LEVELS = listOf(LEVEL_OFF, LEVEL_LIGHT, LEVEL_NORMAL, LEVEL_HEAVY)

        // 音量键行为，顺序就是设置页里的选项顺序。
        const val VOLUME_FUNCTION = "function"
        const val VOLUME_VOLUME = "volume"
        val VOLUME_KEY_MODES = listOf(VOLUME_FUNCTION, VOLUME_VOLUME)
        private const val KEY_VOLUME_KEYS = "volume_keys"

        private const val KEY_HAPTICS_LEVEL = "key_haptics_level"
        private const val LEGACY_KEY_HAPTICS = "key_haptics"
    }
}

/**
 * 触发一次特殊按键触感：尊重系统「触摸反馈」总开关（系统关了就不硬震）；
 * 按档位给出明确的时长与振幅，比系统预定义 HapticFeedback 常量明显更强。
 * 缺 VIBRATE 权限或 Vibrator 服务异常时静默跳过，不影响终端会话。
 *
 * TerminalActivity 的按键与设置页的档位预览共用这一条路径，保证所见即所得。
 */
fun Context.performKeyHaptic(level: String) {
    val pulse = TermPrefs(this).keyHapticPulse(level) ?: return
    if (Settings.System.getInt(contentResolver, Settings.System.HAPTIC_FEEDBACK_ENABLED, 1) == 0) return
    runCatching {
        val v = getSystemService(Vibrator::class.java) ?: return
        val (durationMs, amplitude) = pulse
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            v.vibrate(VibrationEffect.createOneShot(durationMs, amplitude))
        } else {
            @Suppress("DEPRECATION")
            v.vibrate(durationMs)
        }
    }
}
