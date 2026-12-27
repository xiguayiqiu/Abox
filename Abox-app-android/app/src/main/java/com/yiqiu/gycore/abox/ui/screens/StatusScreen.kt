package com.yiqiu.gycore.abox.ui.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import com.yiqiu.gycore.abox.ui.components.AboxCircularProgress
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.abox.EnvSummary
import com.yiqiu.gycore.abox.core.Versions
import com.yiqiu.gycore.abox.ui.AboxViewModel
import com.yiqiu.gycore.abox.ui.AdaptiveScrollColumn
import com.yiqiu.gycore.abox.ui.components.InstallCard
import com.yiqiu.gycore.abox.ui.components.MCard
import com.yiqiu.gycore.abox.ui.components.Mono
import com.yiqiu.gycore.abox.ui.components.OtherTerminalsCard
import com.yiqiu.gycore.abox.ui.components.StatusChip
import com.yiqiu.gycore.abox.ui.components.Tone
import kotlinx.coroutines.launch

/** 状态页：核心结论总览 + 安装卡片，对应 Vue 版 StatusView。 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun StatusScreen(
    vm: AboxViewModel,
    modifier: Modifier = Modifier,
    active: Boolean = true,
) {
    val sum by vm.env.collectAsState()
    val loading by vm.envLoading.collectAsState()
    val scope = rememberCoroutineScope()
    val rootAvail by vm.rootAvailable.collectAsState()

    val hasRoot = rootAvail == true

    var refreshing by remember { mutableStateOf(false) }
    suspend fun refresh() {
        refreshing = true
        try {
            vm.refreshRoot()
            if (vm.rootAvailable.value == true) vm.refreshEnv()
        } finally {
            refreshing = false
        }
    }

    // 容器可能在终端、其它 App 或 su 里被启动/停止；只靠首次进入刷一次会让
    // 主页的「运行中/已登记」一直是旧数字。回到前台、切回状态页都要重探一次。
    // 首次组合与 ON_RESUME 常常连着触发，用短节流避免同一秒里连打两次 su。
    var lastTrigger by remember { mutableStateOf(0L) }
    fun triggerRefresh() {
        val now = System.currentTimeMillis()
        if (now - lastTrigger < 800L) return
        lastTrigger = now
        scope.launch { refresh() }
    }
    LaunchedEffect(active) { if (active) triggerRefresh() }
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { if (active) triggerRefresh() }

    PullToRefreshBox(
        isRefreshing = refreshing,
        onRefresh = { scope.launch { refresh() } },
        modifier = modifier,
    ) {
    AdaptiveScrollColumn(
        modifier = Modifier.fillMaxSize(),
        maxWidth = 840.dp,
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        SummaryCard(sum, loading)

        InstallCard(vm)

        if (hasRoot) OtherTerminalsCard(vm)
    }
    }
}

/** 一眼看到核心结论：能否运行、运行中/已登记数量、版本与二进制路径。 */
@Composable
private fun SummaryCard(sum: EnvSummary?, loading: Boolean, modifier: Modifier = Modifier) {
    val s = sum
    val runnable = s?.runnable
    val scheme = MaterialTheme.colorScheme
    val (fg, dot) = when (runnable) {
        true -> Color(0xFF248A3D) to Color(0xFF34C759)
        false -> scheme.error to scheme.error
        null -> scheme.onSurfaceVariant to scheme.outline
    }
    MCard(modifier = modifier) {
        Column(Modifier.fillMaxWidth()) {
            Row(
                Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Box(Modifier.size(10.dp).clip(CircleShape).background(dot))
                    if (loading && s == null) {
                        AboxCircularProgress(Modifier.heightIn(20.dp))
                    } else {
                        Text(
                            stringResource(if (runnable == true) R.string.status_runnable else R.string.status_not_runnable),
                            style = MaterialTheme.typography.titleMedium,
                            color = fg,
                            fontWeight = FontWeight.SemiBold,
                        )
                    }
                }
                if (s != null && s.version.isNotEmpty()) {
                    StatusChip(Versions.parse(s.version), Tone.NEUTRAL)
                }
            }
            Row(
                Modifier.fillMaxWidth().padding(top = 12.dp),
                horizontalArrangement = Arrangement.spacedBy(32.dp),
            ) {
                Metric(stringResource(R.string.status_running), (s?.running ?: 0).toString())
                Metric(stringResource(R.string.status_registered), (s?.total ?: 0).toString())
            }
            if (s != null) {
                if (s.found) {
                    Mono(s.aboxPath, Modifier.padding(top = 10.dp))
                } else {
                    Text(
                        stringResource(R.string.status_env_not_found),
                        color = scheme.error,
                        style = MaterialTheme.typography.bodySmall,
                        modifier = Modifier.padding(top = 6.dp),
                    )
                }
            }
        }
    }
}

@Composable
private fun Metric(label: String, value: String) {
    Column {
        Text(value, style = MaterialTheme.typography.headlineMedium, fontWeight = FontWeight.SemiBold)
        Text(label, style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}
