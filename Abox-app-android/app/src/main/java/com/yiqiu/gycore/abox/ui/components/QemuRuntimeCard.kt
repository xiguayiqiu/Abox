package com.yiqiu.gycore.abox.ui.components

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.ui.AboxViewModel
import kotlinx.coroutines.launch

/**
 * 状态页的 QEMU 运行时卡片：装没装、版本、客户机目标、能不能 KVM；没装时给安装入口。
 *
 * 安装入口放在「状态」页（和 abox 二进制安装同处），「虚拟机」页只管虚拟机本身。
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun QemuRuntimeCard(vm: AboxViewModel, modifier: Modifier = Modifier) {
    val env by vm.vmEnv.collectAsState()
    val loading by vm.vmEnvLoading.collectAsState()
    val err by vm.vmEnvError.collectAsState()
    val rows by vm.vms.collectAsState()
    val scope = rememberCoroutineScope()
    val embedded = vm.qemuEmbedded
    var confirmUninstall by remember { mutableStateOf(false) }

    MCard(modifier, title = stringResource(R.string.vm_runtime_title)) {
        if (loading) {
            LinearProgressIndicator(Modifier.fillMaxWidth())
            return@MCard
        }
        val e = env
        if (e == null) {
            Text(
                if (err.isNotEmpty()) err else stringResource(R.string.vm_runtime_loading),
                style = MaterialTheme.typography.bodySmall,
                color = if (err.isNotEmpty()) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant,
            )
            if (embedded) {
                AnimatedTextButton(onClick = { scope.launch { vm.installQemu() } }) {
                    Text(stringResource(R.string.vm_runtime_install))
                }
            } else {
                Text(
                    stringResource(R.string.vm_runtime_not_embedded),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.error,
                    modifier = Modifier.padding(top = 6.dp),
                )
            }
            return@MCard
        }
        if (!e.found) {
            Text(
                stringResource(R.string.vm_runtime_missing, e.qemuError),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            if (!embedded) {
                Text(
                    stringResource(R.string.vm_runtime_not_embedded),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.error,
                    modifier = Modifier.padding(top = 6.dp),
                )
            }
            AnimatedButton(
                onClick = { scope.launch { vm.installQemu() } },
                enabled = embedded,
                modifier = Modifier.padding(top = 8.dp),
            ) { Text(stringResource(R.string.vm_runtime_install)) }
            return@MCard
        }
        // 版本大字 + 右侧加速方式胶囊：能 KVM 是绿（接近原生），TCG 是黄（全模拟）
        Row(
            Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                e.version,
                style = MaterialTheme.typography.headlineSmall,
                fontWeight = FontWeight.SemiBold,
            )
            StatusChip(
                if (e.kvm) stringResource(R.string.vm_runtime_kvm) else stringResource(R.string.vm_runtime_tcg),
                if (e.kvm) Tone.RUNNING else Tone.STALE,
            )
        }
        // 客户机目标 + 目录共享 9p：一排胶囊，比三行文本清爽
        FlowRow(
            modifier = Modifier.padding(top = 8.dp),
            horizontalArrangement = Arrangement.spacedBy(6.dp),
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            e.arches.forEach { arch ->
                StatusChip(arch, Tone.NEUTRAL)
            }
            StatusChip(
                stringResource(if (e.virtfs) R.string.vm_runtime_virtfs_on else R.string.vm_runtime_virtfs_off),
                if (e.virtfs) Tone.RUNNING else Tone.FAIL,
            )
        }
        e.pkvmAvf?.let { avf ->
            Row(
                Modifier.fillMaxWidth().padding(top = 8.dp),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    stringResource(R.string.vm_runtime_pkvm_avf),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                StatusChip(
                    stringResource(
                        if (avf.supported) R.string.vm_runtime_pkvm_supported
                        else R.string.vm_runtime_pkvm_unsupported
                    ),
                    if (avf.supported) Tone.RUNNING else Tone.STALE,
                )
            }
            if (avf.detail.isNotEmpty()) {
                Mono(avf.detail, Modifier.padding(top = 3.dp).alpha(0.6f))
            }
        }
        Mono(e.root, Modifier.padding(top = 8.dp).alpha(0.6f))
        // 卸载是破坏性操作：先确认再执行。有虚拟机在跑时禁用——
        // 运行时的进程已加载进内存，删目录不影响它们，但卸载后新虚拟机起不来。
        // 卸载不依赖 APK 是否内置运行时（手动推到 /data 的也能卸），只有重装才需要
        val anyRunning = rows.any { it.state == "running" }
        Row(
            Modifier.padding(top = 8.dp),
            horizontalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            if (embedded) {
                AnimatedTextButton(onClick = { scope.launch { vm.installQemu() } }) {
                    Text(stringResource(R.string.vm_runtime_reinstall))
                }
            }
            AnimatedTextButton(
                onClick = { confirmUninstall = true },
                enabled = !anyRunning,
            ) {
                Text(stringResource(R.string.vm_runtime_uninstall))
            }
        }
        if (anyRunning) {
            Text(
                stringResource(R.string.vm_runtime_uninstall_running),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
    if (confirmUninstall) {
        AlertDialog(
            onDismissRequest = { confirmUninstall = false },
            title = { Text(stringResource(R.string.vm_runtime_uninstall_title)) },
            text = { Text(stringResource(R.string.vm_runtime_uninstall_body)) },
            confirmButton = {
                AnimatedTextButton(onClick = {
                    confirmUninstall = false
                    scope.launch { vm.uninstallQemu() }
                }) {
                    Text(stringResource(R.string.vm_runtime_uninstall))
                }
            },
            dismissButton = {
                AnimatedTextButton(onClick = { confirmUninstall = false }) {
                    Text(stringResource(R.string.vm_cancel))
                }
            },
        )
    }
}
