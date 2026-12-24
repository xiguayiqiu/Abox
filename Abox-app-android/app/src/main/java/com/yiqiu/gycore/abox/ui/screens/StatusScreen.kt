package com.yiqiu.gycore.abox.ui.screens

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import com.yiqiu.gycore.abox.ui.components.AnimatedButton
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import com.yiqiu.gycore.abox.ui.components.AnimatedTextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.abox.EnvSummary
import com.yiqiu.gycore.abox.core.Versions
import com.yiqiu.gycore.abox.ui.AboxViewModel
import com.yiqiu.gycore.abox.ui.AdaptiveScrollColumn
import com.yiqiu.gycore.abox.ui.components.InstallCard
import com.yiqiu.gycore.abox.ui.components.ChipRow
import com.yiqiu.gycore.abox.ui.components.MCard
import com.yiqiu.gycore.abox.ui.components.Mono
import com.yiqiu.gycore.abox.ui.components.OtherTerminalsCard
import com.yiqiu.gycore.abox.ui.components.QemuRuntimeCard
import com.yiqiu.gycore.abox.ui.components.StatusChip
import com.yiqiu.gycore.abox.ui.components.Tone
import kotlinx.coroutines.launch

/** 状态页：环境总览 + 三个计数 + 安装卡片，对应 Vue 版 StatusView。 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun StatusScreen(vm: AboxViewModel, modifier: Modifier = Modifier) {
    // 环境状态归 ViewModel 持有：安装卡片的「重新检查」也要刷它，两张卡片才不会各说一套
    val sum by vm.env.collectAsState()
    val loading by vm.envLoading.collectAsState()
    val scope = rememberCoroutineScope()
    val rootAvail by vm.rootAvailable.collectAsState()

    // QEMU 虚拟机与第三方终端体检依赖 root，无 root 时这两张卡片不显示。
    val hasRoot = rootAvail == true

    var refreshing by remember { mutableStateOf(false) }
    suspend fun refresh() {
        refreshing = true
        try {
            vm.refreshRoot()
            if (vm.rootAvailable.value == true) {
                vm.refreshEnv()
                vm.refreshVmEnv()
            }
        } finally {
            refreshing = false
        }
    }

    LaunchedEffect(Unit) { refresh() }

    PullToRefreshBox(
        isRefreshing = refreshing,
        onRefresh = { scope.launch { refresh() } },
        modifier = modifier,
    ) {
    AdaptiveScrollColumn(
        modifier = Modifier.fillMaxSize(),
        maxWidth = 840.dp,
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            CountCard(
                stringResource(R.string.status_running),
                (sum?.running ?: 0).toString(),
                Tone.RUNNING,
                loading && sum == null,
                modifier = Modifier.weight(1f),
            )
            CountCard(
                stringResource(R.string.status_registered),
                (sum?.total ?: 0).toString(),
                Tone.NEUTRAL,
                loading && sum == null,
                modifier = Modifier.weight(1f),
            )
            CountCard(
                stringResource(if (sum?.runnable == true) R.string.status_runnable else R.string.status_not_runnable),
                if (sum?.runnable == true) "✓" else if (sum?.runnable == false) "✗" else "—",
                when (sum?.runnable) {
                    true -> Tone.RUNNING
                    false -> Tone.STALE
                    null -> Tone.STOPPED
                },
                loading && sum == null,
                modifier = Modifier.weight(1f),
            )
        }

        MCard(title = stringResource(R.string.status_env_title)) {
            val s = sum
            if (s == null) {
                Text(if (loading) stringResource(R.string.status_checking) else stringResource(R.string.status_unknown))
            } else {
                // 路径是长值：塞进气泡会在右列里折成两行，读起来像渲染坏了。
                // 标签一行、路径整行等宽一行，气泡只留给状态类短值
                Column(Modifier.fillMaxWidth().padding(vertical = 6.dp)) {
                    Text(
                        stringResource(R.string.status_env_binary),
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    if (s.found) {
                        Mono(s.aboxPath, Modifier.padding(top = 2.dp))
                    } else {
                        Text(
                            stringResource(R.string.status_env_not_found),
                            color = MaterialTheme.colorScheme.error,
                            style = MaterialTheme.typography.bodySmall,
                            modifier = Modifier.padding(top = 2.dp),
                        )
                    }
                }
                // `abox version` 的原文带构建时间（v0.2.1 (2026-12-08T04:09:56Z)）：
                // 气泡里只留版本号，构建时间是排障信息，留在安装日志与体检里看
                if (s.version.isNotEmpty()) ChipRow("version") {
                    StatusChip(Versions.parse(s.version), Tone.NEUTRAL)
                }
                ChipRow(stringResource(R.string.status_env_runnable)) {
                    StatusChip(
                        stringResource(if (s.runnable == true) R.string.status_runnable else R.string.status_not_runnable),
                        if (s.runnable == true) Tone.RUNNING else Tone.STALE,
                    )
                }
            }
        }

        InstallCard(vm)

        // 只有 root 模式才有 QEMU 运行时与第三方终端体检这两张卡片
        if (hasRoot) {
            QemuRuntimeCard(vm)
            OtherTerminalsCard(vm)
        }
    }
    }
}

@Composable
private fun CountCard(label: String, value: String, tone: Tone, loading: Boolean, modifier: Modifier = Modifier) {
    MCard(modifier = modifier) {
        Column(Modifier.fillMaxWidth()) {
            if (loading) {
                CircularProgressIndicator(Modifier.heightIn(18.dp), strokeWidth = 2.dp)
            } else {
                Text(value, style = MaterialTheme.typography.headlineSmall)
            }
            StatusChip(label, tone)
        }
    }
}
