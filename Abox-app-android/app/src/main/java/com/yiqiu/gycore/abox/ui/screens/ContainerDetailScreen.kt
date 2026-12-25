package com.yiqiu.gycore.abox.ui.screens

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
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
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.abox.ContainerInfo
import com.yiqiu.gycore.abox.ui.AboxViewModel
import com.yiqiu.gycore.abox.ui.AdaptiveScrollColumn
import com.yiqiu.gycore.abox.ui.components.AnimatedIconButton
import com.yiqiu.gycore.abox.ui.components.DistroBadge
import com.yiqiu.gycore.abox.ui.components.MCard
import com.yiqiu.gycore.abox.ui.components.Mono
import com.yiqiu.gycore.abox.ui.components.RefreshIconButton
import com.yiqiu.gycore.abox.ui.components.humanSize
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import androidx.compose.runtime.rememberCoroutineScope

/**
 * 容器详情页：fastfetch 风格的发行版/内核/CPU/内存/软件包/占用概览。
 *
 * 只对运行中的容器有内容（读信息要靠 abox exec 进容器）；读不到时把失败原因
 * 显示在卡片里，顶部可重试。Logo 由调用方按发行版键传入，认不出时退回首字母徽标。
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ContainerDetailScreen(
    vm: AboxViewModel,
    alias: String,
    source: String,
    distro: String,
    uml: Boolean = false,
    onBack: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val c = vm.container
    val scope = rememberCoroutineScope()
    var info by remember { mutableStateOf<ContainerInfo?>(null) }
    var sizeBytes by remember { mutableStateOf<Long?>(null) }
    var note by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(true) }
    var tick by remember { mutableStateOf(0) }

    // 首屏/手动刷新拉一次完整数据（含目录占用），之后在页面可见期间持续轮询实时指标：
    // 轮询只查容器内状态，不重算慢的 du，也不点亮顶栏刷新动画。
    LaunchedEffect(alias, tick) {
        busy = true
        note = ""
        val r = c.cli.containerInfo(alias)
        if (r.data != null) info = r.data
        if (!r.ok) note = r.error ?: c.tr[R.string.containers_detail_unavailable]
        if (source.isNotBlank()) {
            sizeBytes = c.cli.dirSizes(listOf(source))[source]
        }
        busy = false
        while (true) {
            delay(2000)
            val live = c.cli.containerInfo(alias)
            if (live.ok && live.data != null) {
                info = live.data
                note = ""
            } else if (!live.ok) {
                note = live.error ?: c.tr[R.string.containers_detail_unavailable]
            }
        }
    }

    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text(stringResource(R.string.containers_detail_title, alias)) },
                navigationIcon = {
                    AnimatedIconButton(onClick = onBack) {
                        Icon(Icons.AutoMirrored.Filled.ArrowBack, stringResource(R.string.common_back))
                    }
                },
                actions = {
                    RefreshIconButton(
                        spinning = busy,
                        onClick = { scope.launch { tick++ } },
                        stringResource(R.string.containers_detail_refresh),
                    )
                },
            )
        },
        modifier = modifier,
    ) { insets ->
        AdaptiveScrollColumn(
            modifier = Modifier.padding(insets),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            if (busy && info == null) {
                MCard {
                    LinearProgressIndicator(Modifier.fillMaxWidth())
                    Text(
                        stringResource(R.string.containers_detail_loading),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.padding(top = 8.dp),
                    )
                }
                return@AdaptiveScrollColumn
            }
            val i = info
            if (i == null) {
                MCard {
                    Text(
                        note.ifEmpty { stringResource(R.string.containers_detail_unavailable) },
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.error,
                    )
                }
                return@AdaptiveScrollColumn
            }

            // 头部主卡：大 logo + 别名 + 登录身份 + 发行版，底色稍作强调
            Card(
                modifier = Modifier.fillMaxWidth(),
                shape = RoundedCornerShape(24.dp),
                colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainer),
                border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant),
                elevation = CardDefaults.cardElevation(defaultElevation = 0.dp),
            ) {
                Column(
                    Modifier
                        .fillMaxWidth()
                        .background(
                            androidx.compose.ui.graphics.Brush.verticalGradient(
                                listOf(
                                    MaterialTheme.colorScheme.primary.copy(alpha = 0.10f),
                                    MaterialTheme.colorScheme.surfaceContainer,
                                ),
                            ),
                        )
                        .padding(20.dp),
                ) {
                    Row(
                        Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(16.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        DistroBadge(distro.ifEmpty { alias }, 68.dp)
                        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
                            Text(
                                alias,
                                style = MaterialTheme.typography.headlineSmall,
                                fontWeight = FontWeight.Bold,
                            )
                            val login = listOf(i.user, i.host).filter { it.isNotBlank() }.joinToString("@")
                            if (login.isNotEmpty()) {
                                Text(
                                    login,
                                    style = MaterialTheme.typography.bodyMedium,
                                    color = MaterialTheme.colorScheme.primary,
                                    fontWeight = FontWeight.Medium,
                                )
                            }
                            if (i.os.isNotBlank()) {
                                Text(
                                    i.os,
                                    style = MaterialTheme.typography.bodyMedium,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                        }
                    }
                }
            }

            // 关键指标：CPU 与软件包数量并排，内存与占用各占一块
            Row(
                Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                StatTile(
                    label = stringResource(R.string.containers_detail_cpu),
                    value = cpuLine(i.cpu, i.cores),
                    modifier = Modifier.weight(1f),
                )
                StatTile(
                    label = stringResource(R.string.containers_detail_pkg_count),
                    value = if (i.pkgCount > 0) i.pkgCount.toString() else "",
                    modifier = Modifier.weight(1f),
                )
            }

            val memTotal = i.memTotalKb * 1024
            val memUsed = (i.memTotalKb - i.memAvailKb.coerceIn(0, i.memTotalKb)) * 1024
            if (i.memTotalKb > 0) {
                Card(
                    modifier = Modifier.fillMaxWidth(),
                    shape = RoundedCornerShape(20.dp),
                    colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainer),
                    border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant),
                    elevation = CardDefaults.cardElevation(defaultElevation = 0.dp),
                ) {
                    Column(Modifier.fillMaxWidth().padding(16.dp)) {
                        Row(
                            Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.SpaceBetween,
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Text(
                                stringResource(R.string.containers_detail_memory),
                                style = MaterialTheme.typography.labelLarge,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                            Text(
                                memLine(i.memTotalKb, i.memAvailKb),
                                style = MaterialTheme.typography.titleMedium,
                                fontWeight = FontWeight.SemiBold,
                            )
                        }
                        Spacer(Modifier.height(10.dp))
                        val ratio = if (memTotal > 0) (memUsed.toFloat() / memTotal).coerceIn(0f, 1f) else 0f
                        LinearProgressIndicator(
                            progress = { ratio },
                            modifier = Modifier.fillMaxWidth().height(8.dp),
                            strokeCap = androidx.compose.ui.graphics.StrokeCap.Round,
                            color = MaterialTheme.colorScheme.primary,
                            trackColor = MaterialTheme.colorScheme.surfaceVariant,
                        )
                    }
                }
            }

            Card(
                modifier = Modifier.fillMaxWidth(),
                shape = RoundedCornerShape(20.dp),
                colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainer),
                border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant),
                elevation = CardDefaults.cardElevation(defaultElevation = 0.dp),
            ) {
                Row(
                    Modifier.fillMaxWidth().padding(16.dp),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(
                        stringResource(R.string.containers_detail_disk),
                        style = MaterialTheme.typography.labelLarge,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    Text(
                        sizeBytes?.let { humanSize(it) } ?: stringResource(R.string.containers_detail_none),
                        style = MaterialTheme.typography.titleMedium,
                        fontWeight = FontWeight.SemiBold,
                    )
                }
            }

            // 系统细节：标签在上、值在下，逐项分隔，长值（内核）也能完整换行
            Card(
                modifier = Modifier.fillMaxWidth(),
                shape = RoundedCornerShape(20.dp),
                colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainer),
                border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant),
                elevation = CardDefaults.cardElevation(defaultElevation = 0.dp),
            ) {
                SelectionContainer {
                    Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 6.dp)) {
                        DetailRow(stringResource(R.string.containers_detail_os), i.os)
                        DetailDivider()
                        DetailRow(stringResource(R.string.containers_detail_kernel), i.kernel)
                        DetailDivider()
                        DetailRow(stringResource(R.string.containers_detail_arch), i.arch)
                        DetailDivider()
                        DetailRow(stringResource(R.string.containers_detail_shell), i.shell)
                        DetailDivider()
                        DetailRow(stringResource(R.string.containers_detail_pkg_manager), i.pkgManager)
                        // 只有 UML 有独立内核，容器 /proc/uptime 才是自身启动至今的时长；
                        // 类 chroot 与 Android 共享内核，读到的只是宿主开机时长，不统计。
                        if (uml) {
                            DetailDivider()
                            DetailRow(
                                stringResource(R.string.containers_detail_uptime),
                                uptimeLine(i.uptimeSec),
                            )
                        }
                    }
                }
            }

            if (source.isNotBlank()) {
                Card(
                    modifier = Modifier.fillMaxWidth(),
                    shape = RoundedCornerShape(16.dp),
                    colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainerHigh),
                    elevation = CardDefaults.cardElevation(defaultElevation = 0.dp),
                ) {
                    Mono(source, Modifier.padding(horizontal = 16.dp, vertical = 12.dp))
                }
            }
        }
    }
}

/** 大号指标块：小标签 + 粗值，用于 CPU、运行时间、软件包数、占用这类主数据。 */
@Composable
private fun StatTile(label: String, value: String, modifier: Modifier = Modifier) {
    Card(
        modifier = modifier,
        shape = RoundedCornerShape(20.dp),
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainer),
        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant),
        elevation = CardDefaults.cardElevation(defaultElevation = 0.dp),
    ) {
        Column(Modifier.fillMaxWidth().padding(16.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Text(
                label,
                style = MaterialTheme.typography.labelLarge,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            Text(
                value.ifBlank { stringResource(R.string.containers_detail_none) },
                style = MaterialTheme.typography.titleLarge,
                fontWeight = FontWeight.SemiBold,
                maxLines = 2,
            )
        }
    }
}

/** 详情列表的一行：小标签在上、值在下，长值自动换行。 */
@Composable
private fun DetailRow(label: String, value: String) {
    Column(Modifier.fillMaxWidth().padding(vertical = 10.dp), verticalArrangement = Arrangement.spacedBy(3.dp)) {
        Text(
            label,
            style = MaterialTheme.typography.labelMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        Text(
            value.ifBlank { stringResource(R.string.containers_detail_none) },
            style = MaterialTheme.typography.bodyLarge,
            fontWeight = FontWeight.Medium,
        )
    }
}

@Composable
private fun DetailDivider() {
    HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.6f))
}

private fun cpuLine(cpu: String, cores: Int): String {
    val name = cpu.trim()
    return when {
        name.isNotEmpty() && cores > 0 -> "$name · ${cores}C"
        name.isNotEmpty() -> name
        cores > 0 -> "${cores}C"
        else -> ""
    }
}

private fun uptimeLine(sec: Long): String {
    if (sec <= 0) return ""
    val d = sec / 86400
    val h = (sec % 86400) / 3600
    val m = (sec % 3600) / 60
    val s = sec % 60
    return when {
        d > 0 -> if (h > 0) "${d}d ${h}h" else "${d}d"
        h > 0 -> if (m > 0) "${h}h ${m}m" else "${h}h"
        m > 0 -> "${m}m ${s}s"
        else -> "${s}s"
    }
}

private fun memLine(totalKb: Long, availKb: Long): String {
    if (totalKb <= 0) return ""
    val total = totalKb * 1024
    val avail = availKb.coerceIn(0, totalKb) * 1024
    val used = total - avail
    return if (availKb > 0) "${humanSize(used)} / ${humanSize(total)}" else humanSize(total)
}
