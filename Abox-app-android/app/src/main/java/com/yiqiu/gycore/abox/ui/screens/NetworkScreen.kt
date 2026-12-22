package com.yiqiu.gycore.abox.ui.screens

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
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
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import com.yiqiu.gycore.abox.ui.components.AnimatedIconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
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
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.abox.InstanceRow
import com.yiqiu.gycore.abox.core.LanAddress
import com.yiqiu.gycore.abox.core.PortListen
import com.yiqiu.gycore.abox.ui.AboxViewModel
import com.yiqiu.gycore.abox.ui.components.AnimatedSwitch
import com.yiqiu.gycore.abox.ui.components.LanChip
import com.yiqiu.gycore.abox.ui.components.MCard
import com.yiqiu.gycore.abox.ui.components.Mono
import com.yiqiu.gycore.abox.ui.components.PortChip
import com.yiqiu.gycore.abox.ui.components.RefreshIconButton
import com.yiqiu.gycore.abox.ui.components.StatusChip
import com.yiqiu.gycore.abox.ui.components.Tone
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/**
 * 一个容器的网络页：模式、局域网地址、容器进程真正在监听的端口、以及 --fd 声明的端口。
 *
 * 分成这三块是因为它们各自回答不同的问题：「有没有网」、「从哪儿能连上」、
 * 「现在真的有人连着」。`--fd` 那一栏既是声明也是局域网放行名单：启动时 abox
 * 会按它下发 iptables 规则，未声明的端口拒绝局域网访问——但别把它和真实监听
 * 放一栏，声明过不等于服务已经监听。
 *
 * 真实监听每 3 秒自动刷新（与 arun 的服务重扫同一节奏），服务起来/退出后端口列表
 * 自己跟着变，不用手动点刷新；右上角的按钮仍然可以立刻刷一次。
 */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)
@Composable
fun NetworkScreen(
    vm: AboxViewModel,
    alias: String,
    onBack: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val c = vm.container
    var row by remember { mutableStateOf<InstanceRow?>(null) }
    var ports by remember { mutableStateOf<List<PortListen>>(emptyList()) }
    var note by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(true) }
    var tick by remember { mutableStateOf(0) }
    val lan = remember(tick) { LanAddress.get() }

    LaunchedEffect(alias, tick) {
        busy = true
        try {
            val list = c.cli.instances(all = false)
            row = list.data.orEmpty().firstOrNull { it.name == alias }
            val p = c.cli.networkPorts(alias)
            ports = p.data.orEmpty()
            note = if (!p.ok) p.error.orEmpty() else ""
        } catch (t: Throwable) {
            // 探测过程任何一步出错都不能把页面钉死在 loading 上：显示错误，等下一轮自动重试。
            note = t.message ?: t.javaClass.simpleName
        } finally {
            busy = false
        }
    }

    // 实时：进入页面后每 3 秒自动刷一次，直到离开页面。
    LaunchedEffect(alias) {
        while (true) {
            delay(3_000)
            tick++
        }
    }

    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text(stringResource(R.string.network_title) + " · " + alias) },
                navigationIcon = {
                    AnimatedIconButton(onClick = onBack) {
                        Icon(Icons.AutoMirrored.Filled.ArrowBack, stringResource(R.string.common_back))
                    }
                },
                actions = {
                    RefreshIconButton(spinning = busy, onClick = { tick++ }, stringResource(R.string.network_refresh))
                },
            )
        },
        modifier = modifier,
    ) { insets ->
        Column(
            Modifier.fillMaxSize().padding(insets).verticalScroll(rememberScrollState()).padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            val shared = row?.net == "shared"
            MCard(title = stringResource(R.string.network_mode_title), actions = {
                StatusChip(
                    stringResource(if (shared) R.string.network_mode_shared else R.string.network_mode_loopback),
                    if (shared) Tone.RUNNING else Tone.NEUTRAL,
                )
            }) {
                if (shared && lan.isNotEmpty()) {
                    SelectionContainer {
                        FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                            LanChip(stringResource(R.string.containers_lan_label), lan)
                        }
                    }
                } else if (shared) {
                    Text(
                        stringResource(R.string.containers_lan_none),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
                Text(
                    stringResource(if (shared) R.string.network_mode_shared_help else R.string.network_mode_loopback_help),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.padding(top = 6.dp),
                )
            }

            // 全局开放网络：只对共享网络有意义。切换走 abox net（立即生效），
            // 失败不钉死页面——显示错误，下一轮自动刷新会带回真实状态。
            if (shared) {
                var openBusy by remember { mutableStateOf(false) }
                val scope = rememberCoroutineScope()
                val openFailedText = stringResource(R.string.network_open_failed)
                MCard(title = stringResource(R.string.network_open_title)) {
                    Row(
                        Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        AnimatedSwitch(
                            checked = row?.openNet == true,
                            onCheckedChange = { want ->
                                if (openBusy) return@AnimatedSwitch
                                openBusy = true
                                scope.launch {
                                    val r = c.cli.netOpen(alias, want)
                                    if (!r.ok) vm.setMessage(r.error ?: openFailedText)
                                    openBusy = false
                                    tick++
                                }
                            },
                            enabled = !openBusy,
                        )
                        Text(
                            stringResource(R.string.network_open_help),
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                }
            }

            MCard(title = stringResource(R.string.network_listening_title), actions = {
                Text(
                    stringResource(R.string.network_listening_live),
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }) {
                if (note.isNotEmpty()) {
                    Text(note, style = MaterialTheme.typography.bodySmall)
                } else if (ports.isEmpty() && !busy) {
                    Text(
                        stringResource(R.string.network_listening_empty),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                } else {
                    ports.forEach { PortRow(it) }
                }
            }

            val declared = row?.ports.orEmpty()
            MCard(title = stringResource(R.string.network_declared_title)) {
                if (declared.isEmpty()) {
                    Text(
                        stringResource(R.string.network_declared_empty),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                } else {
                    FlowRow(
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                        verticalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        declared.forEach { PortChip(it) }
                    }
                }
                Text(
                    stringResource(R.string.network_declared_help),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.padding(top = 6.dp),
                )
            }
        }
    }
}

/** 一条真实监听：服务（进程）+ 协议/端口 + 绑定地址 + 「局域网能不能连上」。 */
@Composable
private fun PortRow(item: PortListen) {
    Row(
        Modifier.fillMaxWidth().padding(vertical = 4.dp),
        horizontalArrangement = Arrangement.spacedBy(10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            item.process.ifEmpty { "?" },
            style = MaterialTheme.typography.bodyMedium,
            fontWeight = FontWeight.Medium,
        )
        Mono("${item.proto}:${item.port}")
        Text(
            item.bind,
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.weight(1f),
        )
        StatusChip(
            stringResource(if (item.lanReachable) R.string.network_reach_lan else R.string.network_reach_local),
            if (item.lanReachable) Tone.RUNNING else Tone.NEUTRAL,
        )
    }
}
