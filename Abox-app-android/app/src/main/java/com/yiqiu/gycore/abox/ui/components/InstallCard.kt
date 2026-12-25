package com.yiqiu.gycore.abox.ui.components

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import com.yiqiu.gycore.abox.ui.components.AnimatedButton
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import com.yiqiu.gycore.abox.ui.components.AnimatedOutlinedButton
import androidx.compose.material3.Text
import com.yiqiu.gycore.abox.ui.components.AnimatedTextButton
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
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.core.LogLine
import com.yiqiu.gycore.abox.core.Paths
import com.yiqiu.gycore.abox.core.Versions
import com.yiqiu.gycore.abox.install.InstallStatus
import com.yiqiu.gycore.abox.ui.AboxViewModel
import kotlinx.coroutines.flow.filter
import kotlinx.coroutines.launch

/**
 * Abox 安装卡片：root 状态、落点二进制（路径 + 版本）、PATH 链接、旧模块残留，以及安装/移除。
 *
 * 装二进制与移除二进制都不弹重启窗：落点与 PATH 链接都在 /data 上，写完跑一次 version
 * 就是新版，删掉就干净。只有「清理旧模块」还可能因为 `/system/bin/abox` 那份 bind mount
 * 摘不掉而需要重启，所以重启选择只挂在那一个动作后面。
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun InstallCard(vm: AboxViewModel, modifier: Modifier = Modifier) {
    var status by remember { mutableStateOf<InstallStatus?>(null) }
    var lastError by remember { mutableStateOf("") }
    var showProbe by remember { mutableStateOf(false) }
    var loading by remember { mutableStateOf(false) }
    var busy by remember { mutableStateOf("") }
    var confirmReboot by remember { mutableStateOf(false) }
    var rebooting by remember { mutableStateOf(false) }
    var logOpen by remember { mutableStateOf(false) }
    var logSession by remember { mutableStateOf("install") }
    val logLines = remember { androidx.compose.runtime.mutableStateListOf<LogLine>() }
    val scope = rememberCoroutineScope()
    val installTick by vm.installTick.collectAsState()

    suspend fun refresh() {
        loading = true
        val res = vm.container.installer.status()
        status = res.data
        lastError = res.error ?: ""
        if (res.error != null) vm.setMessage(res.error)
        loading = false
        // 「重新检查」必须连状态页的「环境」卡片一起刷：两张卡片各自探一次，
        // 装完就会出现「安装卡片说已安装、环境卡片说未找到」。
        vm.refreshEnv()
    }

    LaunchedEffect(installTick) { refresh() }

    LaunchedEffect(logSession) {
        vm.logs.filter { it.session == logSession }.collect { logLines.add(it) }
    }

    // onClick / launch 不是组合上下文，兜底文案要先取成局部变量
    val installFailedText = stringResource(R.string.install_install_failed)
    val cleanupFailedText = stringResource(R.string.install_cleanup_failed)

    val s = status
    val installed = s?.installed == true
    // 只有「内置版本比已装更新」才提示更新：内置资产标记可能因手工换二进制短暂滞后，
    // 拿 != 0 判断会在已装比内置新时误报「需要更新」，点了又是装回同一份内置二进制，永远消不掉。
    val versionMismatch = s != null && s.aboxVersion.isNotEmpty() && s.embeddedVersion.isNotEmpty() &&
        Versions.cmp(s.embeddedVersion, s.aboxVersion) > 0

    MCard(modifier, title = stringResource(R.string.install_title), actions = {
        AnimatedTextButton(onClick = { scope.launch { refresh() } }, enabled = !loading) {
            if (loading) CircularProgressIndicator(Modifier.heightIn(14.dp), strokeWidth = 2.dp)
            else Text(stringResource(R.string.install_recheck))
        }
    }) {
        if (s == null) {
            Text(if (lastError.isNotEmpty()) lastError else stringResource(R.string.install_state_unavailable),
                color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(vertical = 8.dp))
            return@MCard
        }

        if (!s.suOk) {
            // 无 root：abox 需要 root 才能装（/data/local 落点与容器命名空间都要特权），
            // 给出探测日志让用户自己确认 su 为什么不可用。
            Text(
                stringResource(R.string.install_root_required),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.padding(vertical = 8.dp),
            )
            AnimatedTextButton(onClick = { showProbe = !showProbe }) {
                Text(stringResource(if (showProbe) R.string.install_diagnostics_hide else R.string.install_diagnostics_show))
            }
        } else {
            ChipRow("Root") { StatusChip(stringResource(R.string.install_root_granted), Tone.RUNNING) }
        }
        if (showProbe) {
            Mono(
                s.suProbeLog.ifEmpty { lastError.ifEmpty { stringResource(R.string.install_probe_empty) } },
                Modifier.fillMaxWidth().padding(vertical = 6.dp),
            )
        }

        ChipRow(stringResource(R.string.install_binary)) {
            StatusChip(
                stringResource(if (installed) R.string.install_state_installed else R.string.install_not_installed),
                if (installed) Tone.RUNNING else Tone.STOPPED,
            )
            // 落点路径不再单独显示：它是固定的那一条，卡片标题已经说明「装在哪」，
            // 气泡里换成两行的路径只是噪音（要核对真实路径看环境卡片或安装日志）
        }
        if (s.aboxVersion.isNotEmpty()) {
            ChipRow(stringResource(R.string.install_installed_version)) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    StatusChip(s.aboxVersion, Tone.NEUTRAL)
                    if (versionMismatch) {
                        StatusChip(s.embeddedVersion, Tone.STALE)
                    }
                }
            }
        }
        ChipRow(stringResource(R.string.install_path_link)) {
            // 只显示状态：链接建在哪个目录已经在安装日志里（install_linked_to_path），
            // 气泡里塞两个路径必然折行，读起来像渲染坏了
            StatusChip(
                stringResource(
                    if (s.linkPaths.isNotEmpty()) R.string.install_path_linked
                    else R.string.install_path_link_missing
                ),
                if (s.linkPaths.isNotEmpty()) Tone.RUNNING else Tone.STALE,
            )
        }
        if (s.managers.isNotEmpty()) {
            ChipRow(stringResource(R.string.install_root_managers)) {
                // 一个管理器一个气泡，多个并排；合成一串逗号文本会看不出装了几个
                Row(
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) { s.managers.forEach { StatusChip(it, Tone.NEUTRAL) } }
            }
        }
        // 旧模块只读探测：它在，命令就可能命中旧版，给一行说明 + 一个清理动作。
        if (s.legacyModulePresent) {
            Text(
                stringResource(R.string.install_legacy_detected, s.legacyModulePaths.joinToString(", ")),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.error,
                modifier = Modifier.padding(vertical = 6.dp),
            )
        }

        // 英文下「Reinstall abox binary (root)」+「Remove binary」已经放不进行宽，
        // Row 会把两个都压到最小宽度、文字竖着排；换行而不是挤压
        FlowRow(
            Modifier.fillMaxWidth().padding(top = 12.dp),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            AnimatedButton(
                onClick = {
                    busy = "install"
                    logSession = "install"
                    logLines.clear()
                    logOpen = true
                    scope.launch {
                        val res = vm.container.installer.install()
                        if (!res.ok) vm.setMessage(res.error ?: installFailedText)
                        busy = ""
                        refresh()
                    }
                },
                // 无 root 装不了 abox：install() 内部会直接报失败
                enabled = busy.isEmpty() && s.hasEmbedded,
            ) {
                if (busy == "install") CircularProgressIndicator(Modifier.heightIn(16.dp), strokeWidth = 2.dp)
                Text(
                    stringResource(
                        when {
                            !installed -> R.string.install_binary_install
                            versionMismatch -> R.string.install_binary_update
                            else -> R.string.install_binary_reinstall
                        }
                    )
                )
            }
            if (installed) {
                AnimatedOutlinedButton(
                    onClick = {
                        busy = "cleanup"
                        logSession = "uninstall"
                        logLines.clear()
                        scope.launch {
                            val res = vm.container.installer.cleanup()
                            // 成功不弹任何东西：卡片自己刷成「未安装」就是反馈，
                            // 落点与链接都在 /data 上，没有「必须重启才干净」这件事。
                            // 只有失败才报，否则用户不知道是没删掉还是没点动。
                            if (!res.ok) vm.setMessage(res.error ?: cleanupFailedText)
                            busy = ""
                            refresh()
                        }
                    },
                    enabled = busy.isEmpty(),
                ) { Text(stringResource(R.string.install_binary_remove), color = MaterialTheme.colorScheme.error) }
            }
            if (s.legacyModulePresent) {
                AnimatedOutlinedButton(
                    onClick = {
                        busy = "legacy"
                        logSession = "legacy"
                        logLines.clear()
                        scope.launch {
                            val res = vm.container.installer.cleanupLegacyModule()
                            if (res.ok) {
                                vm.setMessage(res.message ?: "")
                                confirmReboot = true
                            } else {
                                vm.setMessage(res.error ?: cleanupFailedText)
                            }
                            busy = ""
                            refresh()
                        }
                    },
                    enabled = busy.isEmpty(),
                ) { Text(stringResource(R.string.install_legacy_cleanup)) }
            }
        }

        // 安装日志单独一行：它挤在动作 Row 的末尾时，手机上会被前两个按钮压到
        // 只剩一个字的宽度，中文就竖着一列排下来（看着像渲染坏了）。
        if (logLines.isNotEmpty()) {
            AnimatedTextButton(
                onClick = { logOpen = true },
                modifier = Modifier.padding(top = 4.dp),
            ) { Text(stringResource(R.string.install_log_title)) }
        }

    }

    if (logOpen) {
        LogDialog(
            title = stringResource(R.string.install_log_title),
            lines = logLines.toList(),
            running = busy.isNotEmpty(),
            onDismiss = { logOpen = false },
            onRetry = {
                scope.launch {
                    refresh()
                    logLines.clear()
                }
            },
        )
    }

    // 发出重启后 App 自己会随框架一起被带走，正常路径看不到返回；只有失败才需要报出来。
    // 失败时不关弹窗：软重启在这台机器上可能被拒（Magisk / KernelSU 给的上下文不同），
    // 让用户当场改选硬件级重启，而不是回到卡片里再走一遍流程。
    val sendFailedText = stringResource(R.string.install_reboot_send_failed)
    val sendReboot: (String) -> Unit = { kind ->
        if (!rebooting) {
            rebooting = true
            scope.launch {
                val res = vm.container.installer.reboot(kind)
                if (res.ok) confirmReboot = false else vm.setMessage(res.error ?: sendFailedText)
                rebooting = false
            }
        }
    }

    // 清理旧模块后 /system/bin 的挂载视图可能还挂着，这不是拦截而是提示：
    // 可以直接关掉，也可以自己选软重启还是硬件重启。
    if (confirmReboot) {
        AlertDialog(
            onDismissRequest = { confirmReboot = false },
            properties = dialogStayOpen(),
            title = { Text(stringResource(R.string.install_reboot_title)) },
            text = { Text(stringResource(R.string.install_reboot_body)) },
            confirmButton = {
                // 两个按钮都带取舍说明，横排会被挤出对话框；整宽竖排。
                Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    AnimatedOutlinedButton(
                        onClick = { sendReboot("soft") },
                        enabled = !rebooting,
                        modifier = Modifier.fillMaxWidth(),
                    ) { Text(stringResource(R.string.install_reboot_soft)) }
                    AnimatedButton(
                        onClick = { sendReboot("hard") },
                        enabled = !rebooting,
                        modifier = Modifier.fillMaxWidth(),
                    ) { Text(stringResource(R.string.install_reboot_hard)) }
                    AnimatedTextButton(
                        onClick = { confirmReboot = false },
                        modifier = Modifier.fillMaxWidth(),
                    ) { Text(stringResource(R.string.install_reboot_later)) }
                }
            },
        )
    }
}

@Composable
private fun LogDialog(
    title: String,
    lines: List<LogLine>,
    running: Boolean,
    onDismiss: () -> Unit,
    onRetry: () -> Unit,
) {
    AlertDialog(
        onDismissRequest = onDismiss,
        properties = dialogStayOpen(),
        title = { Text(title) },
        text = {
            Column(
                Modifier
                    .fillMaxWidth()
                    .heightIn(max = 360.dp)
                    .verticalScroll(rememberScrollState()),
            ) {
                lines.forEach { line ->
                    Row(Modifier.padding(vertical = 1.dp)) {
                        Text(
                            line.ts,
                            fontSize = 11.sp,
                            fontFamily = FontFamily.Monospace,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                        Text(
                            " " + line.text,
                            fontSize = 12.sp,
                            fontFamily = FontFamily.Monospace,
                            color = when (line.kind) {
                                "fail" -> MaterialTheme.colorScheme.error
                                "ok" -> androidx.compose.ui.graphics.Color(0xFF386A20)
                                "cmd" -> MaterialTheme.colorScheme.primary
                                else -> MaterialTheme.colorScheme.onSurfaceVariant
                            },
                        )
                    }
                }
                if (running) {
                    HorizontalDivider(Modifier.padding(vertical = 6.dp))
                    Text(stringResource(R.string.install_running_hint), fontSize = 12.sp)
                }
            }
        },
        confirmButton = { AnimatedButton(onClick = onDismiss) { Text(stringResource(R.string.common_close)) } },
        dismissButton = {
            if (!running) AnimatedTextButton(onClick = onRetry) { Text(stringResource(R.string.common_retry)) }
        },
    )
}
