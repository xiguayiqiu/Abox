package com.yiqiu.gycore.abox.ui.screens

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Slider
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.terminal.TermPrefs
import com.yiqiu.gycore.abox.ui.components.MCard

// 滚动区间沿用独立终端页的滑杆（activity_settings.xml 的 slider_scrollback）：
// 500..10000、步长 500。字号区间直接用 TermPrefs.MIN_FONT/MAX_FONT（10..28），
// 与 slider_font 的 valueFrom/valueTo 一致，不再另立一套数字。
private const val SCROLLBACK_MIN = 500
private const val SCROLLBACK_MAX = 10000
private const val SCROLLBACK_STEP = 500

private val FONT_KEYS = listOf("monospace", "sans", "serif", "0xproto", "jetbrains")
private val BELL_KEYS = listOf("silent", "vibrate", "sound")
private val THEME_KEYS = listOf("auto", "dark", "light")

/**
 * 终端设置页：外观（主题/字体/字号）、光标（样式/闪烁）、反馈与缓冲（响铃/回滚）、行为。
 *
 * `:terminal` 模块没有 Compose 依赖，界面只能放在主应用这边，通过 [TermPrefs] 那层
 * SharedPreferences 与终端通信——写完即落盘，但两边没有事件通道，生效时机见各条提示。
 * 选项集合与默认值对齐独立终端 App 的 SettingsActivity（pickTheme/pickFont/pickCursor/pickBell
 * 那几组 + 两条滑杆的区间）。
 *
 * 做成整页而不是弹窗：正文比一屏长，塞进 AlertDialog 后底部按钮会把可视区压到更小，
 * 选项也放不下横向排布。
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun TerminalSettingsScreen(onBack: () -> Unit, modifier: Modifier = Modifier) {
    val context = LocalContext.current
    val prefs = remember(context) { TermPrefs(context) }

    // TermPrefs 不可观察：SharedPreferences 变化不触发重组，所以进页面时把当前值抄进
    // Compose 状态作为唯一显示源，改值时「先落盘再更新状态」。setter 内部自带 apply()。
    var theme by remember { mutableStateOf(prefs.theme.normalizedTheme()) }
    var fontFamily by remember { mutableStateOf(prefs.fontFamily.normalizedFont()) }
    var fontSize by remember {
        mutableIntStateOf(prefs.fontSizeSp.coerceIn(TermPrefs.MIN_FONT, TermPrefs.MAX_FONT))
    }
    var cursorStyle by remember { mutableIntStateOf(prefs.cursorStyle.normalizedCursor()) }
    var cursorBlink by remember { mutableStateOf(prefs.cursorBlink) }
    var bell by remember { mutableStateOf(prefs.bell.normalizedBell()) }
    // 存量值可能不在步长上（历史版本或手改过），先对齐再挂滑杆
    var scrollback by remember { mutableIntStateOf(prefs.scrollback.snapped()) }
    var sttyOnResize by remember { mutableStateOf(prefs.sttyOnResize) }

    val themeOptions = THEME_KEYS.map {
        it to stringResource(
            when (it) {
                "light" -> R.string.terminal_settings_theme_light
                "auto" -> R.string.terminal_settings_theme_auto
                else -> R.string.terminal_settings_theme_dark
            }
        )
    }
    // Nerd 字体是品牌名，不译（独立版也是直接写字面量）
    val fontOptions = FONT_KEYS.map {
        it to stringResource(
            when (it) {
                "sans" -> R.string.terminal_settings_font_sans
                "serif" -> R.string.terminal_settings_font_serif
                "0xproto" -> R.string.terminal_settings_font_0xproto
                "jetbrains" -> R.string.terminal_settings_font_jetbrains
                else -> R.string.terminal_settings_font_mono
            }
        )
    }
    val cursorOptions = listOf(
        0 to stringResource(R.string.terminal_settings_cursor_block),
        1 to stringResource(R.string.terminal_settings_cursor_underline),
        2 to stringResource(R.string.terminal_settings_cursor_bar),
    )
    val bellOptions = BELL_KEYS.map {
        it to stringResource(
            when (it) {
                "silent" -> R.string.terminal_settings_bell_silent
                "sound" -> R.string.terminal_settings_bell_sound
                else -> R.string.terminal_settings_bell_vibrate
            }
        )
    }

    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text(stringResource(R.string.terminal_settings_title)) },
                navigationIcon = {
                    IconButton(onClick = onBack) {
                        Icon(Icons.AutoMirrored.Filled.ArrowBack, stringResource(R.string.common_back))
                    }
                },
            )
        },
        modifier = modifier,
    ) { insets ->
        Column(
            Modifier.fillMaxSize().padding(insets).verticalScroll(rememberScrollState()).padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            MCard(title = stringResource(R.string.terminal_settings_group_appearance)) {
                FieldHead(stringResource(R.string.terminal_settings_theme))
                ChipFlow(themeOptions, theme) { v ->
                    prefs.theme = v
                    theme = v
                }
                // 主题是 TerminalActivity.onCreate 里 setTheme 的，只能等 onResume 比出差异后整页重建
                Hint(stringResource(R.string.terminal_settings_theme_hint))

                FieldHead(stringResource(R.string.terminal_settings_font))
                ChipFlow(fontOptions, fontFamily) { v ->
                    prefs.fontFamily = v
                    fontFamily = v
                }

                FieldHead(
                    stringResource(R.string.terminal_settings_font_size),
                    stringResource(R.string.terminal_settings_font_size_value, fontSize),
                )
                Slider(
                    value = fontSize.toFloat(),
                    onValueChange = { v ->
                        val n = v.toInt().coerceIn(TermPrefs.MIN_FONT, TermPrefs.MAX_FONT)
                        if (n != fontSize) {
                            prefs.fontSizeSp = n
                            fontSize = n
                        }
                    },
                    valueRange = TermPrefs.MIN_FONT.toFloat()..TermPrefs.MAX_FONT.toFloat(),
                    // steps 是「中间档数」而不是档位总数：10..28 逐 1 共 19 档，中间 17 个
                    steps = (TermPrefs.MAX_FONT - TermPrefs.MIN_FONT) - 1,
                )
                Hint(stringResource(R.string.terminal_settings_appearance_hint))
            }

            MCard(title = stringResource(R.string.terminal_settings_group_cursor)) {
                FieldHead(stringResource(R.string.terminal_settings_cursor_style))
                ChipFlow(cursorOptions, cursorStyle) { v ->
                    prefs.cursorStyle = v
                    cursorStyle = v
                }
                // 光标样式由模拟器在 reset 时重新取（TerminalEmulator.setCursorStyle），
                // 不像字号那样 onResume 就套上去，所以单独提示
                Hint(stringResource(R.string.terminal_settings_cursor_style_hint))

                SwitchRow(
                    stringResource(R.string.terminal_settings_cursor_blink),
                    stringResource(R.string.terminal_settings_cursor_blink_sub),
                    cursorBlink,
                ) { v ->
                    prefs.cursorBlink = v
                    cursorBlink = v
                }
            }

            MCard(title = stringResource(R.string.terminal_settings_group_feedback)) {
                FieldHead(stringResource(R.string.terminal_settings_bell))
                ChipFlow(bellOptions, bell) { v ->
                    prefs.bell = v
                    bell = v
                }
                // 响铃在 onBell 里现读现用，改完下一次响铃就是新行为，无需提示

                FieldHead(
                    stringResource(R.string.terminal_settings_scrollback),
                    stringResource(R.string.terminal_settings_scrollback_value, scrollback),
                )
                Slider(
                    value = scrollback.toFloat(),
                    onValueChange = { v ->
                        val n = snapToStep(v.toInt(), SCROLLBACK_STEP, SCROLLBACK_MIN, SCROLLBACK_MAX)
                        if (n != scrollback) {
                            prefs.scrollback = n
                            scrollback = n
                        }
                    },
                    valueRange = SCROLLBACK_MIN.toFloat()..SCROLLBACK_MAX.toFloat(),
                    steps = (SCROLLBACK_MAX - SCROLLBACK_MIN) / SCROLLBACK_STEP - 1,
                )
                Hint(stringResource(R.string.terminal_settings_scrollback_sub))
                Hint(stringResource(R.string.terminal_settings_scrollback_hint))
            }

            MCard(title = stringResource(R.string.terminal_settings_group_behavior)) {
                SwitchRow(
                    stringResource(R.string.terminal_settings_stty),
                    stringResource(R.string.terminal_settings_stty_sub),
                    sttyOnResize,
                ) { v ->
                    prefs.sttyOnResize = v
                    sttyOnResize = v
                }
                // 响铃和 stty 开关都是用的时候现读，落盘即生效
                Hint(stringResource(R.string.terminal_settings_applies_hint))
            }
        }
    }
}

/** 项标题行：右侧带当前值（字号、回滚行数这类数字项用）。 */
@Composable
private fun FieldHead(title: String, value: String? = null) {
    Row(
        Modifier.fillMaxWidth().padding(top = 8.dp),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(title, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurface)
        if (value != null) {
            Text(
                value,
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.primary,
            )
        }
    }
}

@Composable
private fun Hint(text: String) {
    Text(
        text,
        style = MaterialTheme.typography.bodySmall,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
        modifier = Modifier.padding(top = 2.dp),
    )
}

/** 单选项做成胶囊而不是再套一层系统单选弹窗：少一次跳转，候选也看得见。 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun <T> ChipFlow(options: List<Pair<T, String>>, selected: T, onSelect: (T) -> Unit) {
    FlowRow(
        Modifier.fillMaxWidth().padding(top = 4.dp),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        options.forEach { (value, label) ->
            // 与 SettingsScreen 的主题切换同款：选中实心、未选中描边
            if (value == selected) {
                Button(onClick = { onSelect(value) }) { Text(label) }
            } else {
                OutlinedButton(onClick = { onSelect(value) }) { Text(label) }
            }
        }
    }
}

@Composable
private fun SwitchRow(title: String, sub: String, checked: Boolean, onChange: (Boolean) -> Unit) {
    Row(
        Modifier.fillMaxWidth().padding(vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Switch(checked = checked, onCheckedChange = onChange)
        Column(Modifier.padding(start = 10.dp)) {
            Text(title, style = MaterialTheme.typography.bodyMedium)
            Text(sub, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
}

/** 把值对齐到步长上，并夹在区间里（独立版 snap() 的 Compose 版）。 */
private fun snapToStep(v: Int, step: Int, min: Int, max: Int): Int =
    (v / step).coerceIn(min / step, max / step) * step

private fun Int.snapped(): Int = snapToStep(this, SCROLLBACK_STEP, SCROLLBACK_MIN, SCROLLBACK_MAX)

// 未知值按各自 getter/标签的 else 分支显示，别在 UI 里造第三套语义
private fun String.normalizedFont(): String = if (this in FONT_KEYS) this else "monospace"

private fun String.normalizedBell(): String = if (this in BELL_KEYS) this else "vibrate"

private fun String.normalizedTheme(): String = if (this == "light" || this == "auto") this else "dark"

private fun Int.normalizedCursor(): Int = if (this == 1 || this == 2) this else 0
