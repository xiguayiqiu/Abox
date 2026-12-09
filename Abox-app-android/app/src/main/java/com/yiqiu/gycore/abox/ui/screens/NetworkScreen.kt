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
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.abox.InstanceRow
import com.yiqiu.gycore.abox.core.LanAddress
import com.yiqiu.gycore.abox.core.PortListen
import com.yiqiu.gycore.abox.ui.AboxViewModel
import com.yiqiu.gycore.abox.ui.components.LanChip
import com.yiqiu.gycore.abox.ui.components.MCard
import com.yiqiu.gycore.abox.ui.components.Mono
import com.yiqiu.gycore.abox.ui.components.PortChip
import com.yiqiu.gycore.abox.ui.components.StatusChip
import com.yiqiu.gycore.abox.ui.components.Tone

/**
 * 一个容器的网络页：模式、局域网地址、容器进程真正在监听的端口、以及 --fd 声明的端口。
 *
 * 分成这三块是因为它们各自回答不同的问题：「有没有网」、「从哪儿能连上」、
 * 「现在真的有人连着」。`--fd` 那一栏只是声明，abox 不做映射也不下发规则——
 * 把它和真实监听放一栏会让人以为声明过就等于通了。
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
        val list = c.cli.instances(all = false)
        row = list.data.orEmpty().firstOrNull { it.name == alias }
        val p = c.cli.networkPorts(alias)
        ports = p.data.orEmpty()
        note = if (!p.ok) p.error.orEmpty() else ""
        busy = false
    }

    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text(stringResource(R.string.network_title) + " · " + alias) },
                navigationIcon = {
                    IconButton(onClick = onBack) {
                        Icon(Icons.AutoMirrored.Filled.ArrowBack, stringResource(R.string.common_back))
                    }
                },
                actions = {
                    IconButton(onClick = { tick++ }, enabled = !busy) {
                        Icon(Icons.Filled.Refresh, stringResource(R.string.network_refresh))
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

            MCard(title = stringResource(R.string.network_listening_title)) {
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

/** 一条真实监听：端口 + 协议 + 绑定地址 + 「局域网能不能连上」。 */
@Composable
private fun PortRow(item: PortListen) {
    Row(
        Modifier.fillMaxWidth().padding(vertical = 4.dp),
        horizontalArrangement = Arrangement.spacedBy(10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Mono(item.port.toString())
        Text(
            item.proto,
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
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
