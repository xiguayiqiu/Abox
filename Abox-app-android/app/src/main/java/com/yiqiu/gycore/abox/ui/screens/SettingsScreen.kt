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
import com.yiqiu.gycore.abox.ui.components.StatusChip
import com.yiqiu.gycore.abox.ui.components.Tone
import com.yiqiu.gycore.abox.ui.components.Mono
import kotlinx.coroutines.launch

/**
 * 设置页：安装/环境/外观/容器默认值四组，字段与 Wails 版 SettingsView 一一对应。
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
            Row(verticalAlignment = androidx.compose.ui.Alignment.CenterVertically) {
                Switch(
                    checked = settings.useSu,
                    onCheckedChange = { v -> vm.updateSettings { it.copy(useSu = v) } },
                )
                Column(Modifier.padding(start = 8.dp)) {
                    Text(stringResource(R.string.settings_use_su_title))
                    Text(stringResource(R.string.settings_use_su_sub), style = MaterialTheme.typography.bodySmall)
                }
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

            Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.padding(top = 8.dp)) {
                OutlinedButton(onClick = {
                    scope.launch {
                        val st = vm.container.settings.load()
                        val (su, log) = vm.container.shell.su(st)
                        suResult = if (su.isNotEmpty()) context.getString(R.string.settings_su_ok, su)
                        else context.getString(R.string.settings_su_all_unavailable, log)
                    }
                }) { Text(stringResource(R.string.settings_test_su)) }
            }
            if (suResult.isNotEmpty()) {
                Mono(suResult, Modifier.padding(top = 8.dp))
            }
        }

        UpdateCard(vm)

        MCard(title = stringResource(R.string.terminal_entry_section_title)) {
            Text(
                stringResource(R.string.terminal_entry_section_desc),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            // 三个按钮放不进窄屏的一行：Row 会把每个压到最小宽度，
            // 中文标签就变成一字一行的竖排。FlowRow 让它换行而不是挤压。
            FlowRow(
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
                modifier = Modifier.padding(top = 10.dp),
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
            Row(verticalAlignment = androidx.compose.ui.Alignment.CenterVertically) {
                Switch(
                    checked = settings.defaultNet,
                    onCheckedChange = { v -> vm.updateSettings { it.copy(defaultNet = v) } },
                )
                Column(Modifier.padding(start = 8.dp)) {
                    Text(stringResource(R.string.settings_default_net_title))
                    Text(stringResource(R.string.settings_default_net_sub), style = MaterialTheme.typography.bodySmall)
                }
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

@Composable
private fun LanguageChip(value: String, label: String, selected: Boolean, onClick: () -> Unit) {
    if (selected) {
        Button(onClick = onClick) { Text(label) }
    } else {
        OutlinedButton(onClick = onClick) { Text(label) }
    }
}


/**
 * 检查更新：GitHub Releases 直连经常连得上但很慢，四个源共用 15 秒预算，
 * 超时就明确提示「超时请使用科学上网继续~」，不要让人对着转圈看到一分钟。
 */
@Composable
private fun UpdateCard(vm: AboxViewModel) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var info by remember { mutableStateOf<com.yiqiu.gycore.abox.update.UpdateInfo?>(null) }
    var checking by remember { mutableStateOf(false) }
    var downloading by remember { mutableStateOf(false) }

    MCard(title = stringResource(R.string.update_check_title), actions = {
        OutlinedButton(
            onClick = {
                checking = true
                scope.launch {
                    val res = vm.container.updater.check()
                    checking = false
                    if (res.ok) info = res.data else vm.setMessage(res.error)
                }
            },
            enabled = !checking && !downloading,
        ) { Text(if (checking) stringResource(R.string.update_entry_checking) else stringResource(R.string.update_check_btn)) }
    }) {
        val i = info
        if (i == null) {
            Text(
                stringResource(R.string.update_check_exception),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        } else {
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                Text(stringResource(R.string.update_current_version), style = MaterialTheme.typography.bodyMedium)
                Mono(i.current.ifEmpty { "—" })
            }
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                Text(stringResource(R.string.update_latest_version), style = MaterialTheme.typography.bodyMedium)
                Mono(i.latest.ifEmpty { "—" })
                StatusChip(
                    stringResource(if (i.hasUpdate) R.string.update_update_available else R.string.update_up_to_date),
                    if (i.hasUpdate) Tone.STALE else Tone.RUNNING,
                )
            }
            if (i.hasUpdate) {
                Button(
                    enabled = !downloading,
                    onClick = {
                        downloading = true
                        scope.launch {
                            val res = vm.container.updater.download(i.latest)
                            downloading = false
                            val file = res.data
                            if (file != null) {
                                vm.setMessage(context.getString(R.string.update_apk_downloaded))
                                runCatching {
                                    context.startActivity(vm.container.updater.installIntent(file.path))
                                }
                            } else {
                                vm.setMessage(res.error)
                            }
                        }
                    },
                ) { Text(stringResource(R.string.update_download_btn)) }
            }
        }
    }
}
