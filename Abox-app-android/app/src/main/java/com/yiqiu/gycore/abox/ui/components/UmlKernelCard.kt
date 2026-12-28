package com.yiqiu.gycore.abox.ui.components

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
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
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.core.Paths
import com.yiqiu.gycore.abox.install.Installer
import com.yiqiu.gycore.abox.ui.AboxViewModel
import com.yiqiu.gycore.abox.update.AppUpdater
import java.io.File
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch

/**
 * UML 内核区块：状态 + 下载/填写路径。
 *
 * 两种外壳，内容同一套：
 * - [framed] = true：标准 MCard 卡片（云仓库页用，与全 App 卡片同一套 iOS 分组风）；
 * - [framed] = false：裸标签行（新建/编辑容器表单用，与「内存」「CPU 核数」等
 *   表单区块同一套「左标签 + 右数值」样式，不额外套卡片）。
 *
 * 内核不再随 APK 内置。下载走 [AppUpdater.downloadKernel]（国内镜像），落点
 * /sdcard/Abox/uml-kernel/linux.uml；填写路径则把用户已下载的 linux.uml 复制到同一落点。
 * [downloadOnly] = true 时只保留下载按钮（云仓库只管下载）。
 */
@Composable
fun UmlKernelCard(
    installer: Installer?,
    updater: AppUpdater?,
    modifier: Modifier = Modifier,
    downloadOnly: Boolean = false,
    framed: Boolean = true,
    rootfs: String? = null,
    vm: AboxViewModel? = null,
) {
    val scope = rememberCoroutineScope()
    val downloadingLabel = stringResource(R.string.uml_kernel_downloading)
    val installFailedLabel = stringResource(R.string.uml_kernel_install_failed)
    val stateReadyLabel = stringResource(R.string.uml_kernel_state_ready)
    val stateLegacyLabel = stringResource(R.string.uml_kernel_state_legacy)
    val stateNoneLabel = stringResource(R.string.uml_kernel_state_none)
    val checkingLabel = stringResource(R.string.uml_kernel_checking)
    val pathHintLabel = stringResource(R.string.uml_kernel_card_hint)
    val releaseLabel = stringResource(R.string.uml_kernel_release_label)
    var state by remember { mutableStateOf("") } // "" = 检查中, sdcard / legacy / none
    var release by remember { mutableStateOf("") } // 来源 release tag（如 v0.3.5+p8）
    var downloading by remember { mutableStateOf(false) }
    var downloadJob by remember { mutableStateOf<Job?>(null) }
    var downloadPercentValue by remember { mutableStateOf(0f) }
    var downloadLabel by remember { mutableStateOf<String?>(null) }
    var pathInput by remember { mutableStateOf(false) }
    var kernelError by remember { mutableStateOf<String?>(null) }

    LaunchedEffect(Unit) {
        // 传了 rootfs（新建/编辑容器）：只看容器内 /boot/linux.uml 是否已装；
        // 不传（云仓库）：看 sdcard / 旧落点。
        state = if (installer != null) installer.umlKernelState(rootfs) else "none"
        // 来源版本标记是下载时写的（linux.uml.release）；读不到就留空，不报错
        release = runCatching {
            val f = File("${Paths.UML_KERNEL}.release")
            if (f.isFile) f.readText().trim() else ""
        }.getOrDefault("")
    }

    fun downloadKernel() {
        if (updater == null) return
        downloadJob = scope.launch {
            downloading = true
            kernelError = null
            downloadLabel = downloadingLabel
            downloadPercentValue = 0f
            val tag = updater.latestKernelTag()
            if (!tag.ok || tag.data == null) {
                downloading = false
                kernelError = tag.error
                return@launch
            }
            val res = updater.downloadKernel(tag.data) { written, total ->
                downloadLabel = if (total > 0) {
                    "${humanSize(written)} / ${humanSize(total)}"
                } else {
                    downloadingLabel
                }
                downloadPercentValue = if (total > 0) written.toFloat() / total else 0f
            }
            downloading = false
            kernelError = if (res.ok) null else (res.error ?: "")
            if (res.ok) {
                release = tag.data
                // 下载到 sdcard 后，若能定位到容器 rootfs 就马上装进容器 /boot
                if (!rootfs.isNullOrBlank()) installer?.installUmlKernelToRootfs(rootfs)
                state = installer?.umlKernelState(rootfs) ?: state
            }
        }
    }

    val stateText = kernelStateText(state, stateReadyLabel, stateLegacyLabel, stateNoneLabel, checkingLabel)
    val stateColor = when (state) {
        "none" -> MaterialTheme.colorScheme.error
        "container", "sdcard", "legacy" -> MaterialTheme.colorScheme.primary
        else -> MaterialTheme.colorScheme.onSurfaceVariant
    }

    val body: @Composable () -> Unit = {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            if (!downloadOnly) {
                Text(
                    pathHintLabel,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            if (downloading) {
                AboxLinearProgress(
                    progress = { downloadPercentValue.coerceIn(0f, 1f) },
                    modifier = Modifier.fillMaxWidth(),
                )
                Row(
                    Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(
                        downloadLabel ?: downloadingLabel,
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    AnimatedTextButton(onClick = {
                        downloadJob?.cancel()
                        downloadJob = null
                        downloading = false
                        downloadLabel = null
                        downloadPercentValue = 0f
                    }) { Text(stringResource(R.string.uml_kernel_cancel_download)) }
                }
            }
            if (release.isNotEmpty()) {
                Text(
                    "$releaseLabel $release",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                AnimatedButton(
                    onClick = { downloadKernel() },
                    enabled = !downloading,
                    modifier = Modifier.weight(1f),
                ) { Text(stringResource(R.string.uml_kernel_download_btn)) }
                if (!downloadOnly) {
                    AnimatedOutlinedButton(
                        onClick = { pathInput = true },
                        enabled = !downloading,
                        modifier = Modifier.weight(1f),
                    ) { Text(stringResource(R.string.uml_kernel_path_btn)) }
                }
            }
            if (kernelError != null) {
                Text(
                    kernelError!!,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.error,
                )
            }
        }
    }

    if (framed) {
        MCard(
            modifier = modifier,
            title = stringResource(R.string.uml_kernel_card_title),
            actions = {
                Text(
                    stateText,
                    style = MaterialTheme.typography.labelMedium,
                    color = stateColor,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            },
        ) { body() }
    } else {
        // 与表单「内存」「CPU 核数」区块同款：左标签（labelLarge 灰）+ 右数值（titleMedium 半粗）
        Column(modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Row(
                Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    stringResource(R.string.uml_kernel_card_title),
                    style = MaterialTheme.typography.labelLarge,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                Text(
                    stateText,
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = FontWeight.SemiBold,
                    color = stateColor,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            body()
        }
    }

    if (pathInput && !downloadOnly) {
        var path by remember { mutableStateOf("") }
        var pickerOpen by remember { mutableStateOf(false) }
        AlertDialog(
            onDismissRequest = { if (!downloading) pathInput = false },
            properties = dialogStayOpen(),
            title = { Text(stringResource(R.string.uml_kernel_path_title)) },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    OutlinedTextField(
                        value = path,
                        onValueChange = { path = it },
                        singleLine = true,
                        label = { Text(stringResource(R.string.uml_kernel_path_label)) },
                        placeholder = { Text(stringResource(R.string.uml_kernel_path_ph)) },
                        modifier = Modifier.fillMaxWidth(),
                    )
                    // 设备文件浏览器（root 域 ls），能看见 /data 下应用读不到的目录
                    if (vm != null) {
                        AnimatedOutlinedButton(
                            onClick = { pickerOpen = true },
                            modifier = Modifier.fillMaxWidth(),
                        ) { Text(stringResource(R.string.uml_kernel_pick_file)) }
                    }
                }
            },
            confirmButton = {
                AnimatedButton(
                    onClick = {
                        val p = path.trim()
                        if (p.isEmpty()) return@AnimatedButton
                        scope.launch {
                            val res = installer?.installUmlKernelFrom(p)
                            pathInput = false
                            if (res?.ok == true) {
                                if (!rootfs.isNullOrBlank()) installer?.installUmlKernelToRootfs(rootfs)
                                state = installer?.umlKernelState(rootfs) ?: "sdcard"
                                kernelError = null
                            } else {
                                kernelError = res?.error ?: installFailedLabel
                            }
                        }
                    },
                    enabled = path.trim().isNotEmpty(),
                ) { Text(stringResource(R.string.common_ok)) }
            },
            dismissButton = {
                AnimatedTextButton(onClick = { pathInput = false }) {
                    Text(stringResource(R.string.containers_cancel))
                }
            },
        )
        if (pickerOpen && vm != null) {
            PathPickerDialog(
                vm = vm,
                startPath = path.trim().ifEmpty { "/sdcard/Download" },
                title = stringResource(R.string.uml_kernel_pick_title),
                startInside = true,
                onDismiss = { pickerOpen = false },
                onPick = { picked -> path = picked; pickerOpen = false },
            )
        }
    }
}

private fun kernelStateText(
    state: String,
    readyLabel: String,
    legacyLabel: String,
    noneLabel: String,
    checkingLabel: String,
): String = when (state) {
    "container", "sdcard" -> readyLabel
    "legacy" -> legacyLabel
    "none" -> noneLabel
    else -> checkingLabel
}