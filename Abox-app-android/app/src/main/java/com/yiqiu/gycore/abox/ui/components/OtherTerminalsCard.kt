package com.yiqiu.gycore.abox.ui.components

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.material3.MaterialTheme
import com.yiqiu.gycore.abox.ui.components.AnimatedOutlinedButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.guide.OtherTerminal
import com.yiqiu.gycore.abox.guide.SuGrant
import com.yiqiu.gycore.abox.ui.AboxViewModel
import kotlinx.coroutines.launch

/**
 * 「其它终端里用 abox」体检卡片。
 *
 * 用户报的是「Termux / MT 终端里敲不到 abox」，而这里没有东西可以「修好」——
 * 非 root 进程被 SELinux 挡在二进制外面，能做的只有把现状摊开：
 * root shell 里到底解析不解析得到、每个第三方终端在管理器里放没放行。
 *
 * 只留事实，不写教程：一屏里三段说明性文字就已经把结论挤到看不见了。
 * 唯一的例外是那句「先 su」——它解释了为什么卡片只谈 root，去掉会让人来报「卡片没说怎么办」。
 */
@Composable
fun OtherTerminalsCard(vm: AboxViewModel, modifier: Modifier = Modifier) {
    val report by vm.otherTerminals.collectAsState()
    val loading by vm.otherTerminalsLoading.collectAsState()
    val scope = rememberCoroutineScope()

    // 状态页每次进这一屏都探一次：授权是用户在管理器里点的，App 这边没有回调可等
    LaunchedEffect(Unit) { vm.refreshOtherTerminals() }

    MCard(title = stringResource(R.string.other_term_title), modifier = modifier, actions = {
        AnimatedOutlinedButton(
            onClick = { scope.launch { vm.refreshOtherTerminals() } },
            enabled = !loading,
        ) { Text(stringResource(R.string.other_term_recheck)) }
    }) {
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
    // 只显示「哪个终端 + 放没放行」：包名和 uid 是排障原文，留在日志与帮助页里核对，
    // 卡片里挂一行只会把气泡挤到下一行
    ChipRow(t.label) {
        StatusChip(chip, tone)
    }
}
