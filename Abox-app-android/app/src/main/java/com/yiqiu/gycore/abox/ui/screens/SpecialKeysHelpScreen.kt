package com.yiqiu.gycore.abox.ui.screens

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import com.yiqiu.gycore.abox.ui.AdaptiveScrollColumn
import com.yiqiu.gycore.abox.ui.components.AnimatedIconButton
import androidx.compose.material3.MaterialTheme
import com.yiqiu.gycore.abox.ui.components.AboxGlassScaffold
import androidx.compose.material3.Text
import com.yiqiu.gycore.abox.ui.components.AboxGlassTopBar
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.terminal.Keymap
import com.yiqiu.gycore.abox.ui.components.MCard
import com.yiqiu.gycore.abox.ui.components.Mono

/**
 * 全键盘映射参考页：从特殊按键编辑页的 toolbar 进来。
 *
 * 表的内容在 [Keymap]——两端共用一份，转义序列本身不是文案，不该各翻一遍；
 * 这里只把每节画成一张卡：键面靠左、写法靠右（等宽），节下最多一句注释。
 *
 * 之所以做成一页而不是弹窗：F1–F12 加 Ctrl+字母就是四十多行，塞进对话框既滚不动也读不完。
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SpecialKeysHelpScreen(onBack: () -> Unit, modifier: Modifier = Modifier) {
    AboxGlassScaffold(
        topBar = {
            AboxGlassTopBar(
                title = { Text(stringResource(R.string.keymap_title)) },
                navigationIcon = {
                    AnimatedIconButton(onClick = onBack) {
                        Icon(Icons.AutoMirrored.Filled.ArrowBack, stringResource(R.string.common_back))
                    }
                },
            )
        },
        modifier = modifier,
    ) { insets ->
        AdaptiveScrollColumn(
            modifier = Modifier.padding(insets),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Text(
                stringResource(R.string.keymap_intro),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            Keymap.SECTIONS.forEach { section ->
                MCard(title = stringResource(sectionTitle(section.id))) {
                    Column {
                        section.rows.forEach { row ->
                            Row(
                                Modifier.fillMaxWidth().padding(vertical = 5.dp),
                                horizontalArrangement = Arrangement.spacedBy(12.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                Text(
                                    row.key,
                                    style = MaterialTheme.typography.bodyMedium,
                                    modifier = Modifier.weight(1f),
                                )
                                Mono(row.code)
                            }
                        }
                        val note = sectionNote(section.id)
                        if (note != 0) {
                            Text(
                                stringResource(note),
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                                modifier = Modifier.padding(top = 6.dp),
                            )
                        }
                    }
                }
            }
        }
    }
}

private fun sectionTitle(id: String): Int = when (id) {
    "sticky" -> R.string.keymap_sec_sticky
    "named" -> R.string.keymap_sec_named
    "ctrl_letters" -> R.string.keymap_sec_ctrl_letters
    "ctrl_symbols" -> R.string.keymap_sec_ctrl_symbols
    "alt" -> R.string.keymap_sec_alt
    "function_keys" -> R.string.keymap_sec_function
    "editing" -> R.string.keymap_sec_editing
    "arrows" -> R.string.keymap_sec_arrows
    "numpad" -> R.string.keymap_sec_numpad
    "silent" -> R.string.keymap_sec_silent
    else -> R.string.keymap_sec_escape
}

private fun sectionNote(id: String): Int = when (id) {
    "sticky" -> R.string.keymap_note_sticky
    "named" -> R.string.keymap_note_named
    "ctrl_letters" -> R.string.keymap_note_ctrl_letters
    "ctrl_symbols" -> R.string.keymap_note_ctrl_symbols
    "alt" -> R.string.keymap_note_alt
    "function_keys" -> R.string.keymap_note_function
    "editing" -> R.string.keymap_note_editing
    "arrows" -> R.string.keymap_note_arrows
    "numpad" -> R.string.keymap_note_numpad
    "silent" -> R.string.keymap_note_silent
    else -> R.string.keymap_note_escape
}
