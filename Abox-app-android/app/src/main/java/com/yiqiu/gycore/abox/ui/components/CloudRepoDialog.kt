package com.yiqiu.gycore.abox.ui.components

import androidx.compose.foundation.background
import com.yiqiu.gycore.abox.ui.components.tapClick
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
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material3.AlertDialog
import com.yiqiu.gycore.abox.ui.components.AnimatedButton
import androidx.compose.material3.Icon
import com.yiqiu.gycore.abox.ui.components.AnimatedIconButton
import com.yiqiu.gycore.abox.ui.components.AboxLinearProgress
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import com.yiqiu.gycore.abox.ui.components.AnimatedTextButton
import androidx.compose.runtime.Composable
import androidx.activity.compose.BackHandler
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.colorResource
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.cloud.CloudProgress
import com.yiqiu.gycore.abox.cloud.RemoteImage
import com.yiqiu.gycore.abox.ui.AboxViewModel
import kotlinx.coroutines.launch

/**
 * 云仓库：浏览 images.linuxcontainers.org 的发行版 → 版本 → 镜像信息 → 下载 rootfs。
 *
 * 布局是**单栏逐级进入**，不是左右两栏：两栏在竖屏上把每个列表压成半宽，发行版名一长就换行，
 * 而且右栏在选中发行版之前一直是空白占位，看着像坏了。逐级进入每屏只做一个决定，
 * 返回就是标题左边那一个箭头。
 */
@Composable
fun CloudRepoDialog(vm: AboxViewModel, onDismiss: () -> Unit, onDownloaded: (String) -> Unit) {
    val cloud = vm.container.cloud
    val scope = rememberCoroutineScope()

    var step by remember { mutableIntStateOf(1) }
    var distros by remember { mutableStateOf<List<String>>(emptyList()) }
    var distro by remember { mutableStateOf("") }
    var series by remember { mutableStateOf<List<String>>(emptyList()) }
    var selSeries by remember { mutableStateOf("") }
    var image by remember { mutableStateOf<RemoteImage?>(null) }
    var loading by remember { mutableStateOf(true) }
    var downloading by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf("") }
    var progress by remember { mutableStateOf<CloudProgress?>(null) }
    val failedText = stringResource(R.string.cloud_download_failed)

    LaunchedEffect(Unit) {
        loading = true
        val res = cloud.distros()
        distros = res.data ?: emptyList()
        error = res.error ?: ""
        loading = false
    }

    LaunchedEffect(distro) {
        if (distro.isEmpty()) return@LaunchedEffect
        loading = true
        val res = cloud.series(distro)
        series = res.data ?: emptyList()
        selSeries = ""
        image = null
        error = res.error ?: ""
        loading = false
    }

    LaunchedEffect(selSeries) {
        if (distro.isEmpty() || selSeries.isEmpty()) return@LaunchedEffect
        loading = true
        val res = cloud.latest(distro, selSeries)
        image = res.data
        error = res.error ?: ""
        loading = false
    }

    val title = when (step) {
        1 -> stringResource(R.string.cloud_title)
        2 -> distro
        else -> "$distro · $selSeries"
    }

    AlertDialog(
        // 点外面不再关：选到第三级（发行版→系列→镜像）被一次误触整块退回起点，等于白挑。
        onDismissRequest = onDismiss,
        properties = dialogStayOpen(backHandledInside = true),
        title = {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                if (step > 1) {
                    AnimatedIconButton(onClick = {
                        if (step == 2) {
                            step = 1
                            distro = ""
                        } else {
                            step = 2
                            selSeries = ""
                            image = null
                        }
                    }) {
                        Icon(
                            Icons.AutoMirrored.Filled.ArrowBack,
                            contentDescription = stringResource(R.string.common_back),
                        )
                    }
                }
                if (step > 1) DistroBadge(distro)
                Text(title, style = MaterialTheme.typography.titleMedium)
            }
        },
        text = {
            // 返回手势先退一级，退到第一级才关对话框：一路挑到版本再被一按退回起点，等于白挑。
            // 必须挂在对话框的内容里：BackHandler 注册在调用方的 composition 时拿到的是
            // Activity 的分发器，而返回事件进的是对话框自己的窗口，挂外面等于没接。
            BackHandler {
                when (step) {
                    1 -> onDismiss()
                    2 -> { step = 1; distro = "" }
                    else -> { step = 2; selSeries = ""; image = null }
                }
            }
            Column(
                Modifier.fillMaxWidth().heightIn(max = 420.dp).verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                if (step == 1) {
                    Text(
                        stringResource(R.string.cloud_download_hint),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.padding(bottom = 6.dp),
                    )
                    // UML 内核也走云仓库：发行版 rootfs 从 images.linuxcontainers.org，
                    // UML 内核从 GitHub Releases（国内镜像），同一入口一起下。
                    // 云仓库只管下载：不显示说明文字与「填写内核路径」（那是创建/编辑表单的事）
                    UmlKernelCard(
                        installer = vm.container.installer,
                        updater = vm.container.updater,
                        modifier = Modifier.padding(bottom = 6.dp),
                        downloadOnly = true,
                    )
                }
                if (error.isNotEmpty()) {
                    Text(error, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall)
                }
                // 拉云端列表没有总长度可算，用不确定进度条；没有它时点下去像没反应
                if (loading) {
                    AboxLinearProgress(Modifier.fillMaxWidth().padding(bottom = 6.dp))
                }

                when (step) {
                    1 -> distros.forEach { d ->
                        PickRow(label = d, badge = d, onClick = { distro = d; step = 2 })
                    }
                    2 -> series.forEach { s ->
                        PickRow(label = s, badge = null, onClick = { selSeries = s; step = 3 })
                    }
                    else -> image?.let { img ->
                        InfoRow(stringResource(R.string.cloud_k_arch), img.arch)
                        InfoRow(stringResource(R.string.cloud_k_variant), img.variant)
                        InfoRow(stringResource(R.string.cloud_k_build), img.build)
                        InfoRow(stringResource(R.string.cloud_k_size), humanSize(img.size))
                        val p = progress
                        if (downloading || p != null) {
                            AboxLinearProgress(
                                progress = {
                                    if (p != null && p.total > 0) {
                                        (p.done.toFloat() / p.total.toFloat()).coerceIn(0f, 1f)
                                    } else {
                                        0f
                                    }
                                },
                                modifier = Modifier.fillMaxWidth().padding(top = 8.dp),
                            )
                            Text(
                                phaseLabel(p) + if (p != null && p.total > 0) {
                                    " ${humanSize(p.done)} / ${humanSize(p.total)}"
                                } else {
                                    ""
                                },
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                    }
                }

                if (step == 1 && !loading && distros.isEmpty()) {
                    Text(stringResource(R.string.cloud_empty_distros), style = MaterialTheme.typography.bodySmall)
                }
                if (step == 2 && !loading && series.isEmpty()) {
                    Text(stringResource(R.string.cloud_empty_series), style = MaterialTheme.typography.bodySmall)
                }
            }
        },
        confirmButton = {
            if (step == 3) {
                AnimatedButton(
                    enabled = image != null && !downloading,
                    onClick = {
                        downloading = true
                        error = ""
                        progress = null
                        scope.launch {
                            val res = cloud.download(distro, selSeries, "") { pr -> progress = pr }
                            downloading = false
                            if (res.ok && res.data != null) {
                                onDownloaded(res.data!!)
                                onDismiss()
                            } else {
                                error = res.error ?: failedText
                            }
                        }
                    },
                ) { Text(stringResource(R.string.cloud_download_rootfs)) }
            } else {
                AnimatedTextButton(onClick = onDismiss) { Text(stringResource(R.string.cloud_close)) }
            }
        },
        dismissButton = {
            if (step == 3) AnimatedTextButton(onClick = onDismiss) { Text(stringResource(R.string.cloud_close)) }
        },
    )
}

/** 列表行：左边发行版标识（版本列表不需要），右边名称，整行可点。 */
@Composable
private fun PickRow(label: String, badge: String?, onClick: () -> Unit) {
    // 用可点的普通行而不是 TextButton：后者会把整行文字染成主色，
    // 一屏发行版名全是一个颜色，看着像链接列表而不是选择列表。
    Row(
        Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(10.dp))
            .tapClick(onClick = onClick)
            .padding(horizontal = 12.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        if (badge != null) DistroBadge(badge)
        Text(
            label,
            style = MaterialTheme.typography.bodyLarge,
            color = MaterialTheme.colorScheme.onSurface,
        )
    }
}

/**
 * 发行版标识：有 logo 用 logo，没有的画品牌色圆角块 + 缩写。
 *
 * 不统一用色块是因为 Simple Icons 那批单色 logo 辨识度明显更高（Arch 的蓝、Debian 的红），
 * 色块只是没有 logo 时的兜底。
 */
@Composable
fun DistroBadge(name: String, size: Dp = 26.dp) {
    val icon = DistroIcons.icon(name)
    val bg = colorResource(DistroIcons.colorRes(name))
    Box(Modifier.size(size).clip(RoundedCornerShape(6.dp)), contentAlignment = Alignment.Center) {
        if (icon != null) {
            Icon(
                painter = painterResource(icon),
                contentDescription = null,
                // 保留 SVG 自带的品牌色：用默认 tint 会被 onSurface 洗成一块黑，
                // 之前 Toolbar 那个「方块 logo」就是这么来的。
                tint = Color.Unspecified,
                modifier = Modifier.size(size),
            )
        } else {
            Box(Modifier.fillMaxSize().background(bg), contentAlignment = Alignment.Center) {
                Text(
                    DistroIcons.short(name),
                    color = Color.White,
                    fontSize = (size.value * 0.42f).sp,
                    fontWeight = FontWeight.Bold,
                )
            }
        }
    }
}

@Composable
private fun InfoRow(key: String, value: String) {
    Row(Modifier.fillMaxWidth().padding(vertical = 4.dp)) {
        Text(
            key,
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.weight(1f),
        )
        Text(value, modifier = Modifier.weight(1.6f))
    }
}

@Composable
private fun phaseLabel(p: CloudProgress?): String = when (p?.phase) {
    "done" -> stringResource(R.string.cloud_phase_done)
    "error" -> stringResource(R.string.cloud_phase_failed)
    "downloading" -> stringResource(R.string.cloud_phase_downloading)
    else -> stringResource(R.string.cloud_loading)
}

fun humanSize(bytes: Long): String = when {
    bytes <= 0 -> "—"
    bytes >= 1L shl 30 -> String.format("%.1f GiB", bytes.toDouble() / (1L shl 30))
    else -> String.format("%.1f MiB", bytes.toDouble() / (1L shl 20))
}
