package com.yiqiu.gycore.abox.terminal

/** 帮助页里的一行：键面写的字 + 真要发出去的字节（用本项目的转义写法表示）。 */
data class KeymapRow(val key: String, val code: String)

/** 帮助页里的一节：[id] 是语义标识，两端各自把它映射到自己的标题与注释。 */
data class KeymapSection(val id: String, val rows: List<KeymapRow>)

/**
 * 全键盘映射参考：标准 108 键（104 + 4  multimedia 之外）在 Linux 终端里到底发什么。
 *
 * 序列按 **xterm 系** 给——容器里 `TERM=xterm-256color`，程序读 terminfo 就是这一套。
 * 差别要提醒用户：Linux 控制台（真 tty）里 F1–F4 是 `\e[[A`…`\e[[D`，方向键在
 * cursor-app 模式（vim、less 会打开）里是 `\eO*` 而不是 `\e[*`——所以方向键推荐写
 * `@up` 这类名字，让终端自己按当前模式选。
 *
 * 这一份是两端共用的数据：转义序列本身不是文案，不该各翻一遍；标题和注释才走各自的字符串资源。
 */
object Keymap {

    /** 有 @ 名的键：推荐直接写名字，别手写转义。 */
    val NAMED: List<KeymapRow> = listOf(
        KeymapRow("Esc", "@esc"),
        KeymapRow("Tab", "@tab"),
        KeymapRow("Enter", "@enter"),
        KeymapRow("Backspace", "@bs"),
        KeymapRow("Delete", "@del"),
        KeymapRow("Insert", "@ins"),
        KeymapRow("Home", "@home"),
        KeymapRow("End", "@end"),
        KeymapRow("Page Up", "@pgup"),
        KeymapRow("Page Down", "@pgdn"),
        KeymapRow("↑", "@up"),
        KeymapRow("↓", "@down"),
        KeymapRow("←", "@left"),
        KeymapRow("→", "@right"),
    )

    val SECTIONS: List<KeymapSection> = listOf(
        KeymapSection("sticky", listOf(
            KeymapRow("Ctrl", "@ctrl"),
            KeymapRow("Alt", "@alt"),
            KeymapRow("Shift", "@shift"),
        )),
        KeymapSection("named", NAMED),
        KeymapSection("ctrl_letters", ('A'..'Z').map { c ->
            val octal = ("00" + (c - 'A' + 1).toString(8)).takeLast(3)
            KeymapRow("Ctrl + $c", "\\$octal")
        }),
        KeymapSection("ctrl_symbols", listOf(
            KeymapRow("Ctrl + Space", "\\000"),
            KeymapRow("Ctrl + @", "\\000"),
            KeymapRow("Ctrl + I", "\\011（＝Tab）"),
            KeymapRow("Ctrl + J", "\\012（换行 LF）"),
            KeymapRow("Ctrl + M", "\\015（＝Enter）"),
            KeymapRow("Ctrl + [", "\\033（＝Esc）"),
            KeymapRow("Ctrl + \\", "\\034"),
            KeymapRow("Ctrl + ]", "\\035"),
            KeymapRow("Ctrl + ^", "\\036（vim 重画、top 刷新）"),
            KeymapRow("Ctrl + _", "\\037（多数 shell 撤到行首）"),
            KeymapRow("Ctrl + Backspace", "\\010"),
        )),
        KeymapSection("alt", listOf(
            KeymapRow("Alt + 字母", "\\e + 字母，例 \\ea"),
            KeymapRow("Alt + Enter", "\\e\\r"),
            KeymapRow("Alt + Backspace", "\\e\\177"),
            KeymapRow("Alt + ↑", "\\e\\e[A"),
            KeymapRow("Alt + F4", "\\e\\eOS"),
        )),
        KeymapSection("function_keys", listOf(
            KeymapRow("F1", "\\eOP"),
            KeymapRow("F2", "\\eOQ"),
            KeymapRow("F3", "\\eOR"),
            KeymapRow("F4", "\\eOS"),
            KeymapRow("F5", "\\e[15~"),
            KeymapRow("F6", "\\e[17~"),
            KeymapRow("F7", "\\e[18~"),
            KeymapRow("F8", "\\e[19~"),
            KeymapRow("F9", "\\e[20~"),
            KeymapRow("F10", "\\e[21~"),
            KeymapRow("F11", "\\e[23~"),
            KeymapRow("F12", "\\e[24~"),
        )),
        KeymapSection("editing", listOf(
            KeymapRow("Shift + Tab", "\\e[Z（反向补全）"),
            KeymapRow("Insert", "\\e[2~"),
            KeymapRow("Delete", "\\e[3~"),
            KeymapRow("Home", "\\e[H"),
            KeymapRow("End", "\\e[F"),
            KeymapRow("Page Up", "\\e[5~"),
            KeymapRow("Page Down", "\\e[6~"),
            KeymapRow("Backspace", "\\177"),
        )),
        KeymapSection("arrows", listOf(
            KeymapRow("↑", "\\e[A 或 \\eOA"),
            KeymapRow("↓", "\\e[B 或 \\eOB"),
            KeymapRow("←", "\\e[D 或 \\eOD"),
            KeymapRow("→", "\\e[C 或 \\eOC"),
        )),
        KeymapSection("numpad", listOf(
            KeymapRow("Num Lock 开", "数字与 + - * / . 按字面发"),
            KeymapRow("小键盘 2/4/6/8", "Num Lock 关＝方向键"),
            KeymapRow("小键盘 7/1/3/9", "Num Lock 关＝Home/End/PageUp/PageDown"),
            KeymapRow("小键盘 0 / .", "Num Lock 关＝Insert / Delete"),
            KeymapRow("小键盘 Enter", "\\r（与主 Enter 同一个字符）"),
        )),
        KeymapSection("silent", listOf(
            KeymapRow("Caps Lock", "本地状态，不发字节"),
            KeymapRow("Num Lock / Scroll Lock", "同上"),
            KeymapRow("Print Screen / Pause", "终端一般收不到"),
            KeymapRow("多媒体键", "被系统截走，进不了容器"),
        )),
        KeymapSection("escape_syntax", listOf(
            KeymapRow("\\e", "ESC（0x1B）"),
            KeymapRow("\\n", "换行 LF（0x0A）"),
            KeymapRow("\\r", "回车 CR（0x0D）"),
            KeymapRow("\\t", "制表 TAB（0x09）"),
            KeymapRow("\\\\", "一个反斜杠"),
            KeymapRow("\\NNN", "八进制，最多三位"),
        )),
    )

    /** 帮助页要显示的节：粘键与命名键在 SpecialKeys 里已有语义，这里只补参考表。 */
    fun section(id: String): KeymapSection? = SECTIONS.firstOrNull { it.id == id }
}
