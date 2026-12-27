package com.yiqiu.gycore.abox.ui.components

import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.ExpandLess
import androidx.compose.material.icons.filled.ExpandMore
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.guide.OtherTerminal
import com.yiqiu.gycore.abox.guide.SuGrant
import com.yiqiu.gycore.abox.ui.AboxViewModel
import kotlinx.coroutines.launch

/**
 * 「其它终端里用 abox」体检卡片。
 *
 * 属排障细节，默认收起，避免占据首屏；点标题右侧箭头展开。
 * 只留事实，不写教程：一屏里三段说明性文字就已经把结论挤到看不见了。
 */
@Composable
fun OtherTerminalsCard(vm: AboxViewModel, modifier: Modifier = Modifier) {
    val report by vm.otherTerminals.collectAsState()
    val loading by vm.otherTerminalsLoading.collectAsState()
    val scope = rememberCoroutineScope()
    var expanded by remember { mutableStateOf(false) }

    LaunchedEffect(Unit) { vm.refreshOtherTerminals() }

    MCard(
        title = stringResource(R.string.other_term_title),
        modifier = modifier,
        titleBottomPadding = if (expanded) 8.dp else 0.dp,
        actions = {
        androidx.compose.foundation.layout.Row(
            horizontalArrangement = androidx.compose.foundation.layout.Arrangement.spacedBy(4.dp),
            verticalAlignment = androidx.compose.ui.Alignment.CenterVertically,
        ) {
            AnimatedOutlinedButton(
                onClick = { scope.launch { vm.refreshOtherTerminals() } },
                enabled = !loading,
            ) { Text(stringResource(R.string.other_term_recheck)) }
            AnimatedIconButton(onClick = { expanded = !expanded }) {
                Icon(
                    if (expanded) Icons.Filled.ExpandLess else Icons.Filled.ExpandMore,
                    stringResource(R.string.other_term_title),
                )
            }
        }
    }) {
        if (!expanded) return@MCard
        val r = report
        if (r == null) {
            Text(
                stringResource(R.string.other_term_probing),
                style = MaterialTheme.typography.bodyMedium,
            )
            return@MCard
        }

        ChipRow(stringResource(R.string.other_term_root_abox)) {
            StatusChip(
                stringResource(
                    if (r.rootAbox.isNotEmpty()) R.string.other_term_root_abox_ok
                    else R.string.other_term_root_abox_missing
                ),
                if (r.rootAbox.isNotEmpty()) Tone.RUNNING else Tone.STALE,
            )
        }

        r.terminals.forEach { TerminalRow(it) }
        if (!r.grantTableReadable) {
            Text(
                stringResource(R.string.other_term_grant_table_unreadable),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.error,
            )
        }

        Text(
            stringResource(R.string.other_term_note_su_first),
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
}

@Composable
private fun TerminalRow(t: OtherTerminal) {
    val (chip, tone) = when {
        !t.installed -> stringResource(R.string.other_term_not_installed) to Tone.STOPPED
        t.grant == SuGrant.ALLOWED -> stringResource(R.string.other_term_grant_allowed) to Tone.RUNNING
        t.grant == SuGrant.DENIED -> stringResource(R.string.other_term_grant_denied) to Tone.STALE
        else -> stringResource(R.string.other_term_grant_unknown) to Tone.NEUTRAL
    }
    ChipRow(t.label) {
        StatusChip(chip, tone)
    }
}
