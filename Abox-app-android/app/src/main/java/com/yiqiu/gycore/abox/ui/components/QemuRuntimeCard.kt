package com.yiqiu.gycore.abox.ui.components

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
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
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.ui.AboxViewModel
import kotlinx.coroutines.launch

/**
 * 状态页的 QEMU 运行时卡片：装没装、能不能 KVM、宿主/客户机架构、9p 共享与安装目录；
 * 没装时给安装入口，装了可以重装/卸载。
 *
 * 安装入口放在「状态」页（和 abox 二进制安装同处），「虚拟机」页只管虚拟机本身。
 * 布局与安装卡片对齐：标题右侧给状态，正文按「标签靠左 + 气泡靠右」逐行排列，
 * 路径这种长值单独占一行等宽显示。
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

    val e = env
    MCard(modifier, title = stringResource(R.string.vm_runtime_title), actions = {
        when {
            loading -> CircularProgressIndicator(Modifier.heightIn(14.dp), strokeWidth = 2.dp)
            e?.found == true -> StatusChip(
                stringResource(R.string.vm_runtime_ready),
                Tone.RUNNING,
            )
            e != null || err.isNotEmpty() -> StatusChip(
                stringResource(R.string.vm_runtime_not_installed),
                Tone.STOPPED,
            )
        }
    }) {
        if (loading && e == null) {
            Text(
                stringResource(R.string.vm_runtime_loading),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            return@MCard
        }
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

        // 加速方式：能 KVM 是绿（接近原生），TCG 是黄（全模拟）
        ChipRow(stringResource(R.string.vm_runtime_accel)) {
            StatusChip(
                stringResource(if (e.kvm) R.string.vm_runtime_kvm else R.string.vm_runtime_tcg),
                if (e.kvm) Tone.RUNNING else Tone.STALE,
            )
        }
        // 宿主架构 + 镜像认不出架构时的默认兜底架构
        ChipRow(stringResource(R.string.vm_runtime_host_arch)) {
            FlowRow(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(6.dp, Alignment.End),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                if (e.hostArch.isNotEmpty()) {
                    StatusChip(e.hostArch, Tone.NEUTRAL)
                }
                if (e.default.isNotEmpty() && e.default != e.hostArch) {
                    StatusChip(
                        stringResource(R.string.vm_runtime_default_arch_value, e.default),
                        Tone.NEUTRAL,
                    )
                }
            }
        }
        // 客户机架构：运行时带了哪些 qemu-system-<arch>
        ChipRow(stringResource(R.string.vm_runtime_guest_arches)) {
            FlowRow(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(6.dp, Alignment.End),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                if (e.arches.isEmpty()) {
                    StatusChip(stringResource(R.string.vm_runtime_none), Tone.STOPPED)
                } else {
                    e.arches.forEach { arch -> StatusChip(arch, Tone.NEUTRAL) }
                }
            }
        }
        // 目录共享
        ChipRow(stringResource(R.string.vm_runtime_virtfs_label)) {
            StatusChip(
                stringResource(if (e.virtfs) R.string.vm_runtime_virtfs_on else R.string.vm_runtime_virtfs_off),
                if (e.virtfs) Tone.RUNNING else Tone.FAIL,
            )
        }
        // 安装目录是长路径：单独占一行，不塞进右侧气泡里折行
        Column(Modifier.fillMaxWidth().padding(vertical = 6.dp)) {
            Text(
                stringResource(R.string.vm_runtime_root),
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            Mono(e.root, Modifier.padding(top = 2.dp))
        }
        // 卸载是破坏性操作：先确认再执行。有虚拟机在跑时禁用——
        // 运行时的进程已加载进内存，删目录不影响它们，但卸载后新虚拟机起不来。
        // 卸载不依赖 APK 是否内置运行时（手动推到 /data 的也能卸），只有重装才需要
        val anyRunning = rows.any { it.state == "running" }
        Row(
            Modifier.padding(top = 4.dp),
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
            properties = dialogStayOpen(),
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
