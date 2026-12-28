package com.yiqiu.gycore.abox.ui.components

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.install.Installer
import com.yiqiu.gycore.abox.ui.AboxViewModel
import com.yiqiu.gycore.abox.update.AppUpdater
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch

/**
 * UML 模式开关 + 开启前的性能牺牲确认 + UML 内核引导。
 *
 * 内核不再随 APK 内置：开启 UML 时若 [Installer.umlKernelState] 报「没有」，
 * 先弹内核引导——从云仓库下载（[AppUpdater.downloadKernel]，经国内镜像）到
 * /sdcard/Abox/uml-kernel/linux.uml，或手动填写已下载内核的路径——装好才真正打开开关。
 */
@Composable
fun UmlSwitch(
    checked: Boolean,
    onCheckedChange: (Boolean) -> Unit,
    installer: Installer? = null,
    updater: AppUpdater? = null,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    rootfs: String? = null,
    vm: AboxViewModel? = null,
) {
    val scope = rememberCoroutineScope()
    val downloadingLabel = stringResource(R.string.uml_kernel_downloading)
    val installingLabel = stringResource(R.string.uml_kernel_installing)
    val installFailedLabel = stringResource(R.string.uml_kernel_install_failed)
    var asking by remember { mutableStateOf(false) }
    var kernelMissing by remember { mutableStateOf(false) }
    var kernelError by remember { mutableStateOf<String?>(null) }
    var pathInput by remember { mutableStateOf(false) }
    var downloading by remember { mutableStateOf(false) }
    var downloadJob by remember { mutableStateOf<Job?>(null) }
    var downloadPercentValue by remember { mutableStateOf(0f) }
    var downloadLabel by remember { mutableStateOf<String?>(null) }

    val onSwitch: (Boolean) -> Unit = { want ->
        if (want && !checked) {
            asking = true
        } else {
            onCheckedChange(want)
        }
    }

    /** 性能确认通过后查内核：缺了就转引导，装好了才真正打开开关。 */
    fun requestKernelThenEnable() {
        if (installer == null || updater == null) {
            onCheckedChange(true)
            return
        }
        scope.launch {
            // 只看容器内 /boot/linux.uml 是否已装（传了 rootfs 时）
            when (installer.umlKernelState(rootfs)) {
                "container", "sdcard", "legacy" -> onCheckedChange(true)
                else -> {
                    kernelError = null
                    kernelMissing = true
                }
            }
        }
    }

    /** 从云仓库下载 UML 内核（国内镜像），完成或失败都收掉进度框。 */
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
                kernelMissing = true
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
            if (res.ok) {
                // 下载到 sdcard 后，有容器 rootfs 就顺手装进容器 /boot
                if (!rootfs.isNullOrBlank()) installer?.installUmlKernelToRootfs(rootfs)
                onCheckedChange(true)
            } else {
                kernelError = res.error
                kernelMissing = true
            }
        }
    }

    ExpressiveSwitchRow(
        title = stringResource(R.string.containers_f_uml_title),
        checked = checked,
        onCheckedChange = onSwitch,
        modifier = modifier,
        enabled = enabled,
    )

    if (asking) {
        AlertDialog(
            onDismissRequest = { asking = false },
            properties = dialogStayOpen(),
            title = { Text(stringResource(R.string.containers_uml_warn_title)) },
            text = { Text(stringResource(R.string.containers_uml_warn_body)) },
            confirmButton = {
                AnimatedButton(onClick = {
                    asking = false
                    requestKernelThenEnable()
                }) { Text(stringResource(R.string.containers_uml_warn_confirm)) }
            },
            dismissButton = {
                AnimatedTextButton(onClick = { asking = false }) {
                    Text(stringResource(R.string.containers_cancel))
                }
            },
        )
    }

    if (kernelMissing && !downloading) {
        AlertDialog(
            onDismissRequest = { kernelMissing = false },
            properties = dialogStayOpen(),
            title = { Text(stringResource(R.string.uml_kernel_missing_title)) },
            // 不在弹窗里放说明文字：只留两个并排操作（下载 / 填写路径），失败原因才显示
            text = kernelError?.let { err ->
                { Text(err, style = MaterialTheme.typography.bodySmall) }
            },
            confirmButton = {
                Row(
                    Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    AnimatedButton(
                        onClick = {
                            kernelMissing = false
                            downloadKernel()
                        },
                        modifier = Modifier.weight(1f),
                    ) { Text(stringResource(R.string.uml_kernel_download_btn)) }
                    AnimatedOutlinedButton(
                        onClick = {
                            kernelMissing = false
                            pathInput = true
                        },
                        modifier = Modifier.weight(1f),
                    ) { Text(stringResource(R.string.uml_kernel_path_btn)) }
                }
            },
            dismissButton = {},
        )
    }

    if (pathInput) {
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
                    if (downloadLabel != null) {
                        Text(downloadLabel!!, style = MaterialTheme.typography.bodySmall)
                    }
                }
            },
            confirmButton = {
                AnimatedButton(
                    onClick = {
                        val p = path.trim()
                        if (p.isEmpty()) return@AnimatedButton
                        scope.launch {
                            downloadLabel = installingLabel
                            val res = installer?.installUmlKernelFrom(p)
                            downloadLabel = null
                            pathInput = false
                            if (res?.ok == true) {
                                if (!rootfs.isNullOrBlank()) installer?.installUmlKernelToRootfs(rootfs)
                                onCheckedChange(true)
                            } else {
                                kernelError = res?.error ?: installFailedLabel
                                kernelMissing = true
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

    if (downloading) {
        AlertDialog(
            onDismissRequest = {},
            properties = dialogStayOpen(),
            title = { Text(stringResource(R.string.uml_kernel_download_title)) },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(
                        downloadLabel ?: downloadingLabel,
                        style = MaterialTheme.typography.bodyMedium,
                    )
                    AboxLinearProgress(
                        progress = { downloadPercentValue.coerceIn(0f, 1f) },
                        modifier = Modifier.fillMaxWidth(),
                    )
                }
            },
            // 下载可取消：取消协程 → 流式写入停循环并杀掉 cat，半截 .new 由 downloadKernel 清理
            confirmButton = {
                AnimatedTextButton(onClick = {
                    downloadJob?.cancel()
                    downloadJob = null
                    downloading = false
                    downloadLabel = null
                    downloadPercentValue = 0f
                }) { Text(stringResource(R.string.uml_kernel_cancel_download)) }
            },
        )
    }
}
