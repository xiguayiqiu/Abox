package com.yiqiu.gycore.abox.ui.components

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.AlertDialog
import com.yiqiu.gycore.abox.ui.components.AnimatedButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import com.yiqiu.gycore.abox.ui.components.AnimatedTextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.ui.AboxViewModel
import kotlinx.coroutines.launch

/**
 * 状态页的 QEMU 运行时卡片：装没装、版本、客户机目标、能不能 KVM；没装时给安装入口。
 *
 * 安装入口放在「状态」页（和 abox 二进制安装同处），「虚拟机」页只管虚拟机本身。
 */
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
        Text(stringResource(R.string.vm_runtime_version, e.version), style = MaterialTheme.typography.bodyMedium)
        if (e.arches.isNotEmpty()) {
            Text(
                stringResource(R.string.vm_runtime_arches, e.arches.joinToString(", ")),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        Text(
            if (e.kvm) stringResource(R.string.vm_runtime_kvm) else stringResource(R.string.vm_runtime_tcg),
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        Text(
            stringResource(if (e.virtfs) R.string.vm_runtime_virtfs_on else R.string.vm_runtime_virtfs_off),
            style = MaterialTheme.typography.bodySmall,
            color = if (e.virtfs) MaterialTheme.colorScheme.onSurfaceVariant else MaterialTheme.colorScheme.error,
        )
        Mono(e.root)
        // 卸载是破坏性操作：先确认再执行。有虚拟机在跑时禁用——
        // 运行时的进程已加载进内存，删目录不影响它们，但卸载后新虚拟机起不来。
        // 卸载不依赖 APK 是否内置运行时（手动推到 /data 的也能卸），只有重装才需要
        val anyRunning = rows.any { it.state == "running" }
        Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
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
