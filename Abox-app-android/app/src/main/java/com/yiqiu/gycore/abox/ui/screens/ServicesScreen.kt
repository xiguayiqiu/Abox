package com.yiqiu.gycore.abox.ui.screens

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.abox.ServiceRow
import com.yiqiu.gycore.abox.ui.AboxViewModel
import com.yiqiu.gycore.abox.ui.components.MCard
import com.yiqiu.gycore.abox.ui.components.Mono
import com.yiqiu.gycore.abox.ui.components.StatusChip
import com.yiqiu.gycore.abox.ui.components.Tone
import kotlinx.coroutines.launch

/**
 * 容器内的服务管理页（arun）。
 *
 * 数据一律走 `abox exec='arun … -j'`：这页因此不需要新的传输通道，而且「容器在不在跑」
 * 「arun 装没装」「监督进程活没活」都直接反映成命令的结果，不是界面上猜出来的状态。
 * 页里没有输入框——建服务是容器里的事（`arun add`，或往 /etc/arun.d 放目录）。
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ServicesScreen(
    vm: AboxViewModel,
    alias: String,
    onBack: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val c = vm.container
    val scope = rememberCoroutineScope()
    var rows by remember { mutableStateOf<List<ServiceRow>>(emptyList()) }
    var note by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var missing by remember { mutableStateOf(false) }
    var logFor by remember { mutableStateOf<String?>(null) }
    var logText by remember { mutableStateOf("") }
    var tick by remember { mutableStateOf(0) }

    LaunchedEffect(alias, tick) {
        busy = true
        val r = c.cli.arunList(alias)
        busy = false
        missing = r.missing
        rows = r.rows
        note = when {
            r.error != null -> r.error!!
            r.supervisorDown -> c.tr[R.string.services_no_supervisor]
            else -> ""
        }
    }

    fun act(op: String, name: String) {
        busy = true
        scope.launch {
            val err = c.cli.arunRun(alias, op, name)
            busy = false
            note = err ?: ""
            tick++
        }
    }

    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text(stringResource(R.string.services_title) + " · " + alias) },
                navigationIcon = {
                    IconButton(onClick = onBack) {
                        Icon(Icons.AutoMirrored.Filled.ArrowBack, stringResource(R.string.common_back))
                    }
                },
                actions = {
                    IconButton(onClick = { tick++ }, enabled = !busy) {
                        Icon(Icons.Filled.Refresh, stringResource(R.string.services_refresh))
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
            if (note.isNotEmpty()) {
                Text(
                    note,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            if (missing) {
                // 没装 arun 是这个页最常见的第一屏：给一个动作，而不是一句错误
                MCard {
                    Text(stringResource(R.string.services_not_installed), style = MaterialTheme.typography.bodyMedium)
                    Button(
                        onClick = {
                            busy = true
                            scope.launch {
                                val rootfs = c.cli.instances(all = true)
                                    .data.orEmpty().firstOrNull { it.name == alias }?.image.orEmpty()
                                note = if (rootfs.isEmpty()) {
                                    c.tr[R.string.abox_rootfs_missing]
                                } else {
                                    val r = c.installer.installArun(rootfs)
                                    if (r.ok) c.tr[R.string.services_installed, r.data.orEmpty()]
                                    else r.error ?: ""
                                }
                                busy = false
                                tick++
                            }
                        },
                        enabled = !busy,
                        modifier = Modifier.padding(top = 8.dp),
                    ) { Text(stringResource(R.string.services_install_btn)) }
                }
            }
            if (rows.isEmpty() && !missing && !busy) {
                MCard {
                    Text(stringResource(R.string.services_empty), style = MaterialTheme.typography.bodySmall)
                }
            }
            rows.forEach { row ->
                MCard {
                    Row(
                        Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text(row.name, style = MaterialTheme.typography.titleMedium)
                        StatusChip(stateText(row), toneForService(row.state))
                    }
                    Text(
                        detail(row),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    Row(Modifier.padding(top = 8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Button(
                            onClick = { act("start", row.name) },
                            enabled = !busy && row.state != "running",
                        ) { Text(stringResource(R.string.services_start)) }
                        OutlinedButton(
                            onClick = { act("stop", row.name) },
                            enabled = !busy && row.state == "running",
                        ) { Text(stringResource(R.string.services_stop)) }
                        TextButton(
                            onClick = { act("restart", row.name) },
                            enabled = !busy,
                        ) { Text(stringResource(R.string.services_restart)) }
                        TextButton(
                            onClick = {
                                logFor = row.name
                                logText = "…"
                                scope.launch { logText = c.cli.arunLogs(alias, row.name).orEmpty() }
                            },
                        ) { Text(stringResource(R.string.services_logs)) }
                    }
                }
            }
        }
    }

    logFor?.let { which ->
        AlertDialog(
            onDismissRequest = { logFor = null },
            title = { Text(stringResource(R.string.services_log_title, which)) },
            text = {
                Column(Modifier.verticalScroll(rememberScrollState())) {
                    SelectionContainer { Mono(logText.ifEmpty { "—" }) }
                }
            },
            confirmButton = { TextButton(onClick = { logFor = null }) { Text(stringResource(R.string.common_close)) } },
        )
    }
}

/** 状态短标签：backoff 要把「还要等多久」一起说出来，否则只剩「重开中」看不出它在退避。 */
@Composable
private fun stateText(row: ServiceRow): String = when (row.state) {
    "running" -> if (row.down) stringResource(R.string.services_state_down_running)
        else stringResource(R.string.services_state_running)
    "backoff" -> stringResource(R.string.services_state_backoff, row.nextRetry.ifEmpty { "1s" })
    "failed" -> stringResource(R.string.services_state_failed)
    "disabled" -> stringResource(R.string.services_state_disabled)
    else -> stringResource(R.string.services_state_stopped)
}

private fun toneForService(state: String): Tone = when (state) {
    "running" -> Tone.RUNNING
    "backoff" -> Tone.STALE
    "failed" -> Tone.FAIL
    "disabled" -> Tone.NEUTRAL
    else -> Tone.STOPPED
}

@Composable
private fun detail(row: ServiceRow): String {
    val parts = mutableListOf<String>()
    if (row.pid > 0) parts += "pid ${row.pid}"
    if (row.up.isNotEmpty()) parts += stringResource(R.string.services_col_up, row.up)
    if (row.exits > 0) parts += "exits ${row.exits}"
    if (row.user.isNotBlank()) parts += "user=${row.user}"
    if (row.listen.isNotEmpty()) parts += "listen=${row.listen.joinToString(",")}"
    if (row.lastSignal.isNotEmpty()) parts += row.lastSignal
    else if (row.exits > 0) parts += "code ${row.lastCode}"
    parts += "restart=${row.restart}"
    return parts.joinToString(" · ")
}
