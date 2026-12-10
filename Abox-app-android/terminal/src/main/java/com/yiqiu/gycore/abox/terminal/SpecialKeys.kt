package com.yiqiu.gycore.abox.terminal

import android.view.KeyEvent
import org.json.JSONArray
import org.json.JSONObject

/**
 * 终端底部那排特殊按键里的一颗。
 *
 * @param label 键面上显示的字
 * @param payload 点一下发什么，三种形态见 [SpecialKeys]
 * @param longPayload 长按发的内容，空＝没有长按行为
 */
data class SpecialKey(
    val label: String,
    val payload: String,
    val longPayload: String = "",
)

/**
 * 特殊按键表：整张表以 JSON 字符串存在终端的 SharedPreferences 里（`special_keys`）。
 *
 * 行数不固定，每行 [PER_ROW] 颗，超出自动换行；顺序就是列表顺序，编辑器只做增删与上下移。
 *
 * payload 的三种形态：
 * - `@ctrl` / `@alt` / `@shift`：粘键开关，点亮后下一个按键带修饰，发完自动熄灭；
 * - [FUNCTIONS] 里的 `@esc`、`@up`、`@ins`…：交给 TerminalView 的功能键派发，
 *   会跟着终端的 cursor-app 模式和粘键修饰走——所以方向键请写 `@up`，
 *   写 `\\e[A` 在 vim/less 里是错的（它们要 `\\eOA`）；
 * - 其余是文本，转义按 Linux 终端习惯写：`\\e` ESC、`\\n` 换行、`\\r` 回车、`\\t` 制表、
 *   `\\\\` 反斜杠、`\\NNN` 八进制（最多三位），所以「Ctrl-C」是 `\\003`。
 */
object SpecialKeys {

    /** 每行几颗：沿用改动前那两行七键的宽度，键面才不会忽大忽小。 */
    const val PER_ROW = 7

    /**
     * 长按应连续发送的功能键：方向/翻页/删除。
     *
     * ESC/Enter/Tab 长按连发只会把命令提前执行或刷屏，不算在内。
     */
    val REPEATABLE = setOf("@up", "@down", "@left", "@right", "@home", "@end", "@pgup", "@pgdn", "@ins", "@del", "@bs")

    fun isRepeatable(payload: String): Boolean = payload in REPEATABLE

    /** 粘键开关。 */
    val STICKY = listOf("@ctrl", "@alt", "@shift")

    /** 功能键：值直接交给 TerminalView.handleKeyCode，别自己拼转义序列。 */
    val FUNCTIONS: Map<String, Int> = linkedMapOf(
        "@esc" to KeyEvent.KEYCODE_ESCAPE,
        "@tab" to KeyEvent.KEYCODE_TAB,
        "@enter" to KeyEvent.KEYCODE_ENTER,
        "@bs" to KeyEvent.KEYCODE_DEL,
        "@del" to KeyEvent.KEYCODE_FORWARD_DEL,
        "@ins" to KeyEvent.KEYCODE_INSERT,
        "@home" to KeyEvent.KEYCODE_MOVE_HOME,
        "@end" to KeyEvent.KEYCODE_MOVE_END,
        "@pgup" to KeyEvent.KEYCODE_PAGE_UP,
        "@pgdn" to KeyEvent.KEYCODE_PAGE_DOWN,
        "@up" to KeyEvent.KEYCODE_DPAD_UP,
        "@down" to KeyEvent.KEYCODE_DPAD_DOWN,
        "@left" to KeyEvent.KEYCODE_DPAD_LEFT,
        "@right" to KeyEvent.KEYCODE_DPAD_RIGHT,
    )

    /**
     * 出厂表照搬 Termux 的经典默认（`extra-keys` 两行七颗）：
     * 第一行 `ESC / - HOME ↑ END PGUP`，第二行 `↹ CTRL ALT ← ↓ → PGDN`。
     *
     * 换行是按位置每 7 颗一切，所以这张表的位置就是屏上的位置，改动时要按行成对地动。
     * SHIFT / INS / DEL 不在默认里（Termux 也没有），但 `@shift`/`@ins`/`@del` 都支持，
     * 想要就在编辑页自己加——默认表跟主流一致，比保留我们的偏好更有价值。
     */
    val DEFAULT: List<SpecialKey> = listOf(
        SpecialKey("ESC", "@esc"),
        SpecialKey("/", "/"),
        SpecialKey("-", "-", "|"),
        SpecialKey("HOME", "@home"),
        SpecialKey("↑", "@up"),
        SpecialKey("END", "@end"),
        SpecialKey("PGUP", "@pgup"),
        SpecialKey("↹", "@tab"),
        SpecialKey("CTRL", "@ctrl"),
        SpecialKey("ALT", "@alt"),
        SpecialKey("←", "@left"),
        SpecialKey("↓", "@down"),
        SpecialKey("→", "@right"),
        SpecialKey("PGDN", "@pgdn"),
    )

    /**
     * 曾经当过出厂表的几版：14 颗那版第二行多了一颗 ↓，13 颗那版是我们自己的排法。
     * 留着只为让存过旧默认的设备自动归位——不然改完代码它们仍是旧表，
     * 还会被标成「已自定义」，用户根本不知道去哪儿修。真自己改过的表不在这里，不受影响。
     */
    private val LEGACY_DEFAULTS = listOf(
        listOf(
            SpecialKey("ESC", "@esc"), SpecialKey("↹", "@tab"),
            SpecialKey("CTRL", "@ctrl"), SpecialKey("ALT", "@alt"),
            SpecialKey("—", "-", "|"), SpecialKey("↑", "@up"), SpecialKey("↓", "@down"),
            SpecialKey("INS", "@ins"), SpecialKey("END", "@end"),
            SpecialKey("SHIFT", "@shift"), SpecialKey(":", ":"),
            SpecialKey("←", "@left"), SpecialKey("↓", "@down"), SpecialKey("→", "@right"),
        ),
        listOf(
            SpecialKey("ESC", "@esc"), SpecialKey("↹", "@tab"),
            SpecialKey("CTRL", "@ctrl"), SpecialKey("ALT", "@alt"),
            SpecialKey("—", "-", "|"), SpecialKey("↑", "@up"), SpecialKey("↓", "@down"),
            SpecialKey("INS", "@ins"), SpecialKey("END", "@end"),
            SpecialKey("SHIFT", "@shift"), SpecialKey(":", ":"),
            SpecialKey("←", "@left"), SpecialKey("→", "@right"),
        ),
    )

    /**
     * 看着像「功能键名」的写法：`@` 开头、后面全是字母。
     *
     * 只有这种才要求必须在 STICKY/FUNCTIONS 里；单独一颗发 `@` 的键、或 `@foo bar` 这种文本
     * 不该被当成拼错的功能键拦下来（真要发字面 `@foo` 可以写 `\100foo`）。
     */
    fun looksLikeName(payload: String): Boolean =
        payload.length > 1 && payload[0] == '@' && payload.all { it == '@' || it.isLetter() }

    fun encode(keys: List<SpecialKey>): String {
        val arr = JSONArray()
        for (k in keys) {
            val o = JSONObject()
            o.put("l", k.label)
            o.put("s", k.payload)
            if (k.longPayload.isNotEmpty()) o.put("x", k.longPayload)
            arr.put(o)
        }
        return arr.toString()
    }

    /**
     * 解析表里的数据。
     *
     * 坏数据（没这功能时的旧偏好、被手改过的字符串、空表）一律回落到 [DEFAULT] 而不是空列表：
     * 底部一排键全没了，用户只会以为终端坏了。
     */
    fun decode(text: String?): List<SpecialKey> {
        if (text.isNullOrEmpty()) return DEFAULT
        return runCatching {
            val arr = JSONArray(text)
            val out = ArrayList<SpecialKey>(arr.length())
            for (i in 0 until arr.length()) {
                val o = arr.optJSONObject(i) ?: continue
                val label = o.optString("l")
                val payload = o.optString("s")
                if (label.isEmpty() || payload.isEmpty()) continue
                out.add(SpecialKey(label, payload, o.optString("x")))
            }
            when {
                out.isEmpty() || LEGACY_DEFAULTS.any { it == out } -> DEFAULT
                else -> out
            }
        }.getOrDefault(DEFAULT)
    }

    /** 把转义写法变成真要发出去的字符串；认不出的转义按字面保留，不吞字符。 */
    fun expand(text: String): String {
        val sb = StringBuilder(text.length + 8)
        var i = 0
        while (i < text.length) {
            val c = text[i]
            if (c != '\\' || i + 1 >= text.length) {
                sb.append(c)
                i++
                continue
            }
            val n = text[i + 1]
            when (n) {
                'e' -> { sb.append(0x1b.toChar()); i += 2 }
                'n' -> { sb.append('\n'); i += 2 }
                'r' -> { sb.append('\r'); i += 2 }
                't' -> { sb.append('\t'); i += 2 }
                '\\' -> { sb.append('\\'); i += 2 }
                else -> {
                    // \NNN 八进制，最多三位：\003 就是 Ctrl-C
                    var j = i + 1
                    var v = 0
                    var digits = 0
                    while (j < text.length && digits < 3 && text[j] in '0'..'7') {
                        v = v * 8 + (text[j] - '0')
                        j++
                        digits++
                    }
                    if (digits == 0) {
                        sb.append(n)
                        i += 2
                    } else {
                        sb.append(v.toChar())
                        i = j
                    }
                }
            }
        }
        return sb.toString()
    }

    /** 一行颗数，用于编辑器算「这条在第几行第几颗」。 */
    fun rowsOf(keys: List<SpecialKey>): List<List<SpecialKey>> =
        keys.chunked(PER_ROW).ifEmpty { listOf(DEFAULT.take(PER_ROW)) }
}
