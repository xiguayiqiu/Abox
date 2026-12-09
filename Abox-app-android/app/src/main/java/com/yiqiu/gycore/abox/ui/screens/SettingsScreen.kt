package com.yiqiu.gycore.abox.ui.screens

import android.content.Intent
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
import androidx.compose.material3.Button
import androidx.compose.material3.TextButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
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
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun SettingsScreen(vm: AboxViewModel, modifier: Modifier = Modifier) {
    val settings by vm.settings.collectAsState()
    val scope = rememberCoroutineScope()
    val context = LocalContext.current
    var suResult by remember { mutableStateOf("") }

    Column(
        modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp),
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
                modifier = Modifier.fillMaxWidth().padding(top = 8.dp),
            )
            OutlinedTextField(
                value = settings.suPath,
                onValueChange = { v -> vm.updateSettings { it.copy(suPath = v) } },
                label = { Text(stringResource(R.string.settings_su_path)) },
                placeholder = { Text(stringResource(R.string.settings_detect_placeholder)) },
                singleLine = true,
                modifier = Modifier.fillMaxWidth().padding(top = 8.dp),
            )
            OutlinedTextField(
                value = settings.aboxHome,
                onValueChange = { v -> vm.updateSettings { it.copy(aboxHome = v) } },
                label = { Text(stringResource(R.string.settings_abox_home)) },
                singleLine = true,
                modifier = Modifier.fillMaxWidth().padding(top = 8.dp),
            )

            OutlinedButton(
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
                Button(onClick = { vm.openTerminal("") }) { Text(stringResource(R.string.terminal_entry_open)) }
                OutlinedButton(onClick = {
                    when (vm.pinTerminalShortcut(context)) {
                        AboxViewModel.PinResult.REQUESTED -> vm.setMessage(context.getString(R.string.terminal_entry_pinned))
                        AboxViewModel.PinResult.UNSUPPORTED -> vm.setMessage(context.getString(R.string.terminal_entry_pin_unsupported))
                        AboxViewModel.PinResult.FAILED -> vm.setMessage(context.getString(R.string.terminal_entry_pin_failed))
                    }
                }) { Text(stringResource(R.string.terminal_entry_pin)) }
                TextButton(onClick = {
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
                modifier = Modifier.fillMaxWidth().padding(top = 8.dp),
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
        Switch(checked = checked, onCheckedChange = onChange)
    }
}

@Composable
private fun LanguageChip(value: String, label: String, selected: Boolean, onClick: () -> Unit) {
    if (selected) {
        Button(onClick = onClick) { Text(label) }
    } else {
        OutlinedButton(onClick = onClick) { Text(label) }
    }
}


