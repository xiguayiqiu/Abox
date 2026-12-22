package com.yiqiu.gycore.abox.ui.screens

import android.content.Intent
import android.util.Log
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.asPaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.imeNestedScroll
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.ui.ExperimentalComposeUiApi
import com.yiqiu.gycore.abox.ui.components.AnimatedButton
import com.yiqiu.gycore.abox.ui.components.AnimatedTextButton
import androidx.compose.material3.MaterialTheme
import com.yiqiu.gycore.abox.ui.components.AnimatedOutlinedButton
import com.yiqiu.gycore.abox.ui.components.AnimatedSwitch
import com.yiqiu.gycore.abox.ui.components.fieldFeedback
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.TerminalSettingsActivity
import com.yiqiu.gycore.abox.core.Language
import com.yiqiu.gycore.abox.ui.AboxViewModel
import com.yiqiu.gycore.abox.ui.components.MCard
import com.yiqiu.gycore.abox.ui.components.Mono
import kotlinx.coroutines.launch

/**
 * 设置页：外观/环境/内置终端/容器默认值四组。检查更新在「关于 Abox」页。
 *
 * 语言用系统的 per-app locales（真相在 AppCompatDelegate，不在设置文件里），
 * 所以这里只负责「切换」，不做二次持久化。
 */
@OptIn(ExperimentalLayoutApi::class, ExperimentalComposeUiApi::class)
@Composable
fun SettingsScreen(vm: AboxViewModel, modifier: Modifier = Modifier) {
    val settings by vm.settings.collectAsState()
    val scope = rememberCoroutineScope()
    val context = LocalContext.current
    var suResult by remember { mutableStateOf("") }
    val scrollState = rememberScrollState()

    // 调试：确认 insets 是否到达 Compose、scrollState 行为（键盘弹出时应打印变化）
    val imeBottom = WindowInsets.ime.asPaddingValues().calculateBottomPadding()
    LaunchedEffect(imeBottom) {
        Log.d("AboxIme", "ime bottom=$imeBottom scroll=${scrollState.value} max=${scrollState.maxValue}")
    }

    Column(
        // imeNestedScroll 必须在 verticalScroll 外层（先写）：它通过嵌套滚动机制
        // 把 IME insets 转化为对内部 scrollable 的滚动请求，键盘弹出时把聚焦输入框
        // 滚进收缩后的视口。若写在 verticalScroll 内层（后写），insets 无法驱动滚动。
        modifier.fillMaxSize().imeNestedScroll().verticalScroll(scrollState).padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        MCard(title = stringResource(R.string.settings_group_look)) {
            Text(stringResource(R.string.settings_language), style = MaterialTheme.typography.bodyMedium)
            // 语言与主题的候选都是短标签，但换到英文后 "System default / 简体中文 / English"
            // 三个按钮放不进一行：Row 会把每个压到最小宽度，"English" 就竖成三行。
            // 和「内置终端」那张卡片同一个坑，所以两处都用 FlowRow 换行而不是挤压。
            FlowRow(
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
                modifier = Modifier.padding(top = 4.dp),
            ) {
                LanguageChip(Language.SYSTEM, stringResource(R.string.settings_lang_system), Language.normalize(settings.language) == Language.SYSTEM) {
                    Language.apply(Language.SYSTEM)
                    vm.updateSettings { it.copy(language = Language.SYSTEM) }
                }
                LanguageChip("zh", "简体中文", Language.normalize(settings.language) == Language.ZH) {
                    Language.apply(Language.ZH)
                    vm.updateSettings { it.copy(language = Language.ZH) }
                }
                LanguageChip("en", "English", Language.normalize(settings.language) == Language.EN) {
                    Language.apply(Language.EN)
                    vm.updateSettings { it.copy(language = Language.EN) }
                }
            }

            Text(stringResource(R.string.settings_sec_theme), style = MaterialTheme.typography.bodyMedium, modifier = Modifier.padding(top = 12.dp))
            FlowRow(
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
                modifier = Modifier.padding(top = 4.dp),
            ) {
                LanguageChip("system", stringResource(R.string.settings_theme_system), settings.theme == "system") {
                    vm.updateSettings { it.copy(theme = "system") }
                }
                LanguageChip("light", stringResource(R.string.settings_theme_light), settings.theme == "light") {
                    vm.updateSettings { it.copy(theme = "light") }
                }
                LanguageChip("dark", stringResource(R.string.settings_theme_dark), settings.theme == "dark") {
                    vm.updateSettings { it.copy(theme = "dark") }
                }
            }

            Text(stringResource(R.string.settings_sec_theme_color), style = MaterialTheme.typography.bodyMedium, modifier = Modifier.padding(top = 12.dp))
            FlowRow(
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
                modifier = Modifier.padding(top = 4.dp),
            ) {
                ThemeColorChip(
                    label = stringResource(R.string.settings_theme_color_default),
                    selected = settings.themeColor == "default",
                ) { vm.updateSettings { it.copy(themeColor = "default") } }
                ThemeColorChip(
                    label = stringResource(R.string.settings_theme_color_green),
                    color = 0xFF386A20.toInt(),
                    selected = settings.themeColor == "green",
                ) { vm.updateSettings { it.copy(themeColor = "green") } }
                ThemeColorChip(
                    label = stringResource(R.string.settings_theme_color_blue),
                    color = 0xFF1565C0.toInt(),
                    selected = settings.themeColor == "blue",
                ) { vm.updateSettings { it.copy(themeColor = "blue") } }
                ThemeColorChip(
                    label = stringResource(R.string.settings_theme_color_orange),
                    color = 0xFFB84A00.toInt(),
                    selected = settings.themeColor == "orange",
                ) { vm.updateSettings { it.copy(themeColor = "orange") } }
                ThemeColorChip(
                    label = stringResource(R.string.settings_theme_color_red),
                    color = 0xFFB3261E.toInt(),
                    selected = settings.themeColor == "red",
                ) { vm.updateSettings { it.copy(themeColor = "red") } }
                ThemeColorChip(
                    label = stringResource(R.string.settings_theme_color_teal),
                    color = 0xFF00696D.toInt(),
                    selected = settings.themeColor == "teal",
                ) { vm.updateSettings { it.copy(themeColor = "teal") } }
            }
        }

        MCard(title = stringResource(R.string.settings_group_env)) {
            SwitchRow(stringResource(R.string.settings_use_su_title), settings.useSu) { v ->
                vm.updateSettings { it.copy(useSu = v) }
            }

            OutlinedTextField(
                value = settings.aboxPath,
                onValueChange = { v -> vm.updateSettings { it.copy(aboxPath = v) } },
                label = { Text(stringResource(R.string.settings_abox_path)) },
                placeholder = { Text(stringResource(R.string.settings_auto_detect)) },
                singleLine = true,
                modifier = Modifier.fillMaxWidth().padding(top = 8.dp).fieldFeedback(),
            )
            OutlinedTextField(
                value = settings.suPath,
                onValueChange = { v -> vm.updateSettings { it.copy(suPath = v) } },
                label = { Text(stringResource(R.string.settings_su_path)) },
                placeholder = { Text(stringResource(R.string.settings_detect_placeholder)) },
                singleLine = true,
                modifier = Modifier.fillMaxWidth().padding(top = 8.dp).fieldFeedback(),
            )
            OutlinedTextField(
                value = settings.aboxHome,
                onValueChange = { v -> vm.updateSettings { it.copy(aboxHome = v) } },
                label = { Text(stringResource(R.string.settings_abox_home)) },
                singleLine = true,
                modifier = Modifier.fillMaxWidth().padding(top = 8.dp).fieldFeedback(),
            )

            AnimatedOutlinedButton(
                onClick = {
                    scope.launch {
                        val st = vm.container.settings.load()
                        val (su, log) = vm.container.shell.su(st)
                        suResult = if (su.isNotEmpty()) context.getString(R.string.settings_su_ok, su)
                        else context.getString(R.string.settings_su_all_unavailable, log)
                    }
                },
                modifier = Modifier.padding(top = 8.dp),
            ) { Text(stringResource(R.string.settings_test_su)) }
            if (suResult.isNotEmpty()) {
                Mono(suResult, Modifier.padding(top = 8.dp))
            }
        }

        MCard(title = stringResource(R.string.terminal_entry_section_title)) {
            // 三个按钮放不进窄屏的一行：Row 会把每个压到最小宽度，
            // 中文标签就变成一字一行的竖排。FlowRow 让它换行而不是挤压。
            FlowRow(
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                AnimatedButton(onClick = { vm.openTerminal("") }) { Text(stringResource(R.string.terminal_entry_open)) }
                AnimatedOutlinedButton(onClick = {
                    when (vm.pinTerminalShortcut(context)) {
                        AboxViewModel.PinResult.REQUESTED -> vm.setMessage(context.getString(R.string.terminal_entry_pinned))
                        AboxViewModel.PinResult.UNSUPPORTED -> vm.setMessage(context.getString(R.string.terminal_entry_pin_unsupported))
                        AboxViewModel.PinResult.FAILED -> vm.setMessage(context.getString(R.string.terminal_entry_pin_failed))
                    }
                }) { Text(stringResource(R.string.terminal_entry_pin)) }
                AnimatedTextButton(onClick = {
                    context.startActivity(Intent(context, TerminalSettingsActivity::class.java))
                }) {
                    Text(stringResource(R.string.terminal_entry_settings))
                }
            }
        }

        MCard(title = stringResource(R.string.settings_group_container)) {
            SwitchRow(stringResource(R.string.settings_default_net_title), settings.defaultNet) { v ->
                vm.updateSettings { it.copy(defaultNet = v) }
            }
            OutlinedTextField(
                value = settings.defaultDns,
                onValueChange = { v -> vm.updateSettings { it.copy(defaultDns = v) } },
                label = { Text(stringResource(R.string.settings_default_dns)) },
                singleLine = true,
                modifier = Modifier.fillMaxWidth().padding(top = 8.dp).fieldFeedback(),
            )
        }
    }
}

/** 标题靠左、开关靠右：设置页里的开关都长这样，别一处左一处右。 */
@Composable
private fun SwitchRow(title: String, checked: Boolean, onChange: (Boolean) -> Unit) {
    Row(
        Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(title, style = MaterialTheme.typography.bodyMedium, modifier = Modifier.weight(1f))
        AnimatedSwitch(checked = checked, onCheckedChange = onChange)
    }
}

@Composable
private fun LanguageChip(value: String, label: String, selected: Boolean, onClick: () -> Unit) {
    if (selected) {
        AnimatedButton(onClick = onClick) { Text(label) }
    } else {
        AnimatedOutlinedButton(onClick = onClick) { Text(label) }
    }
}

/**
 * 亮色模式主题色选择 chip：左侧一个色点（default 是 M3 紫），右侧文字标签。
 * 选中/未选中复用 LanguageChip 那套实体/描边按钮样式，交互反馈一致。
 */
@Composable
private fun ThemeColorChip(
    label: String,
    color: Int = 0xFF6750A4.toInt(),
    selected: Boolean,
    onClick: () -> Unit,
) {
    val dot: @Composable () -> Unit = {
        Box(
            Modifier
                .size(12.dp)
                .clip(CircleShape)
                .background(Color(color)),
        )
    }
    if (selected) {
        AnimatedButton(onClick = onClick) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                dot()
                Text(label, modifier = Modifier.padding(start = 6.dp))
            }
        }
    } else {
        AnimatedOutlinedButton(onClick = onClick) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                dot()
                Text(label, modifier = Modifier.padding(start = 6.dp))
            }
        }
    }
}


