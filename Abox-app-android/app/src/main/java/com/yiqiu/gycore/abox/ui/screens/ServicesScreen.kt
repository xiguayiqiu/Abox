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
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material.icons.filled.Search
import com.yiqiu.gycore.abox.ui.components.AnimatedButton
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import com.yiqiu.gycore.abox.ui.components.AnimatedIconButton
import com.yiqiu.gycore.abox.ui.components.AboxLinearProgress
import androidx.compose.material3.MaterialTheme
import com.yiqiu.gycore.abox.ui.components.AnimatedOutlinedButton
import com.yiqiu.gycore.abox.ui.components.fieldFeedback
import androidx.compose.material3.OutlinedTextField
import com.yiqiu.gycore.abox.ui.components.AboxGlassScaffold
import androidx.compose.material3.Text
import com.yiqiu.gycore.abox.ui.components.AnimatedTextButton
import com.yiqiu.gycore.abox.ui.components.AboxGlassTopBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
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
import com.yiqiu.gycore.abox.ServiceLogActivity
import com.yiqiu.gycore.abox.abox.ServiceRow
import com.yiqiu.gycore.abox.ui.AboxViewModel
import com.yiqiu.gycore.abox.ui.AdaptiveScrollColumn
import com.yiqiu.gycore.abox.ui.components.MCard
import com.yiqiu.gycore.abox.ui.components.RefreshIconButton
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
@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)
@Composable
fun ServicesScreen(
    vm: AboxViewModel,
    alias: String,
    nativeInit: Boolean = false,
    onBack: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val c = vm.container
    val scope = rememberCoroutineScope()
    val ctx = LocalContext.current
    var rows by remember { mutableStateOf<List<ServiceRow>>(emptyList()) }
    var note by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var loading by remember { mutableStateOf(true) }
    var missing by remember { mutableStateOf(false) }
    var tick by remember { mutableStateOf(0) }
    var query by remember { mutableStateOf("") }

    LaunchedEffect(alias, tick, nativeInit) {
        busy = true
        loading = true
        val r = c.cli.arunList(alias, nativeInit)
        loading = false
        busy = false
        missing = r.missing
        rows = r.rows
        note = when {
            r.error != null -> r.error!!
            r.supervisorDown -> c.tr[R.string.services_no_supervisor]
            else -> ""
        }
    }

    // 服务可能很多（systemd 一个发行版几百个单元），列表里留一个本地过滤：
    // 名字和运行账号都能搜，大小写不敏感，纯本地不重发命令。
    val q = query.trim()
    val filtered = if (q.isEmpty()) rows
    else rows.filter { it.name.contains(q, ignoreCase = true) || it.user.contains(q, ignoreCase = true) }

    fun act(op: String, name: String) {
        busy = true
        scope.launch {
            val err = c.cli.arunRun(alias, op, name, nativeInit)
            busy = false
            note = err ?: ""
            tick++
        }
    }

    AboxGlassScaffold(
        topBar = {
            AboxGlassTopBar(
                title = { Text(stringResource(R.string.services_title) + " · " + alias) },
                navigationIcon = {
                    AnimatedIconButton(onClick = onBack) {
                        Icon(Icons.AutoMirrored.Filled.ArrowBack, stringResource(R.string.common_back))
                    }
                },
                actions = {
                    RefreshIconButton(spinning = busy, onClick = { tick++ }, stringResource(R.string.services_refresh))
                },
            )
        },
        modifier = modifier,
    ) { insets ->
        AdaptiveScrollColumn(
            modifier = Modifier.padding(insets),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            if (loading) {
                MCard {
                    Text(
                        stringResource(R.string.services_loading),
                        style = MaterialTheme.typography.bodyMedium,
                    )
                    AboxLinearProgress(
                        Modifier.fillMaxWidth().padding(top = 8.dp),
                    )
                }
            }
            if (note.isNotEmpty()) {
                Text(
                    note,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            // 有服务才给搜索框：arun 没装或一个服务都没有时，框里啥也搜不出，纯占地方
            if (rows.isNotEmpty()) {
                OutlinedTextField(
                    value = query,
                    onValueChange = { query = it },
                    placeholder = { Text(stringResource(R.string.services_search_hint)) },
                    singleLine = true,
                    leadingIcon = { Icon(Icons.Filled.Search, null) },
                    trailingIcon = {
                        if (query.isNotEmpty()) {
                            AnimatedIconButton(onClick = { query = "" }) {
                                Icon(
                                    Icons.Filled.Close,
                                    stringResource(R.string.services_search_clear),
                                )
                            }
                        }
                    },
                    modifier = Modifier.fillMaxWidth().fieldFeedback(),
                )
            }
            if (missing && !nativeInit) {
                // 没装 arun 是这个页最常见的第一屏：给一个动作，而不是一句错误
                MCard {
                    Text(stringResource(R.string.services_not_installed), style = MaterialTheme.typography.bodyMedium)
                    AnimatedButton(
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
                    Text(
                        stringResource(if (nativeInit) R.string.services_native_empty else R.string.services_empty),
                        style = MaterialTheme.typography.bodySmall,
                    )
                }
            }
            // 服务在但搜不到：提示一下「过滤结果为空」，免得以为列表坏了
            if (filtered.isEmpty() && rows.isNotEmpty()) {
                MCard {
                    Text(
                        stringResource(R.string.services_search_empty),
                        style = MaterialTheme.typography.bodySmall,
                    )
                }
            }
            filtered.forEach { row ->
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
                    // 五个动作在窄屏放不进一行：Row 会把每个压到最小宽度，
                    // 中文标签就一字一字竖起来。与容器卡/设置页同一个坑，用 FlowRow 换行。
                    FlowRow(
                        modifier = Modifier.padding(top = 8.dp),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                        verticalArrangement = Arrangement.spacedBy(4.dp),
                    ) {
                        // systemd 模式的 active 等价于 runit 的 running（systemd 是默认模式）
                        AnimatedButton(
                            onClick = { act("start", row.name) },
                            enabled = !busy && !serviceActive(row.state),
                        ) { Text(stringResource(R.string.services_start)) }
                        AnimatedOutlinedButton(
                            onClick = { act("stop", row.name) },
                            enabled = !busy && serviceActive(row.state),
                        ) { Text(stringResource(R.string.services_stop)) }
                        // 启停是「这一下」，启停用是「开机要不要拉」：down 标记存在就是已停用。
                        // 三种模式统一由 arun 的 SetEnabled 处理（runit 写 down 文件、
                        // systemd 管理 wants symlink、openrc 管 runlevel symlink）。
                        if (row.down) {
                            AnimatedButton(
                                onClick = { act("enable", row.name) },
                                enabled = !busy,
                            ) { Text(stringResource(R.string.services_enable)) }
                        } else {
                            AnimatedOutlinedButton(
                                onClick = { act("disable", row.name) },
                                enabled = !busy,
                            ) { Text(stringResource(R.string.services_disable)) }
                        }
                        AnimatedTextButton(
                            onClick = { act("restart", row.name) },
                            enabled = !busy,
                        ) { Text(stringResource(R.string.services_restart)) }
                        // 日志整页显示（ServiceLogActivity），不放弹窗：几百行的日志
                        // 在 AlertDialog 里既挤又费操作，独立页还能顶部刷新重读文件。
                        AnimatedTextButton(
                            onClick = {
                                ctx.startActivity(ServiceLogActivity.intent(ctx, alias, row.name, nativeInit))
                            },
                        ) { Text(stringResource(R.string.services_logs)) }
                    }
                }
            }
        }
    }
}

/** 状态短标签：backoff 要把「还要等多久」一起说出来，否则只剩「重开中」看不出它在退避。 */
@Composable
private fun stateText(row: ServiceRow): String = when (row.state) {
    "running", "active" -> if (row.down) stringResource(R.string.services_state_down_running)
        else stringResource(R.string.services_state_running)
    "backoff" -> stringResource(R.string.services_state_backoff, row.nextRetry.ifEmpty { "1s" })
    "failed" -> stringResource(R.string.services_state_failed)
    "disabled" -> stringResource(R.string.services_state_disabled)
    "waiting" -> stringResource(R.string.services_state_waiting)
    else -> stringResource(R.string.services_state_stopped)
}

/** 该状态算不算「正在跑」：runit 的 running 与 systemd 的 active 都算，用于启停按钮的可用性。 */
private fun serviceActive(state: String): Boolean =
    state == "running" || state == "active"

private fun toneForService(state: String): Tone = when (state) {
    "running", "active" -> Tone.RUNNING
    "backoff", "waiting" -> Tone.STALE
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
