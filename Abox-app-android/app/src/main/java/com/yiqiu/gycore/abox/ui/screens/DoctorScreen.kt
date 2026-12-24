package com.yiqiu.gycore.abox.ui.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import com.yiqiu.gycore.abox.ui.AdaptiveScrollColumn
import com.yiqiu.gycore.abox.ui.components.AnimatedIconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import com.yiqiu.gycore.abox.ui.components.AnimatedTextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.abox.CgroupIsolationStatus
import com.yiqiu.gycore.abox.abox.CheckResult
import com.yiqiu.gycore.abox.abox.DoctorResult
import com.yiqiu.gycore.abox.abox.NamespaceStatus
import com.yiqiu.gycore.abox.abox.PKVMAVFStatus
import com.yiqiu.gycore.abox.ui.components.ChipRow
import com.yiqiu.gycore.abox.ui.components.MCard
import com.yiqiu.gycore.abox.ui.components.StatusChip
import com.yiqiu.gycore.abox.ui.components.Tone

/**
 * 设备检测页：`abox doctor` 的逐项自检 + `abox check` 的启动能力结论。
 *
 * 数据由 Activity 跑完再传进来——这一页要发 su 调用，和「关于」「帮助」那种纯静态页不同，
 * 所以结果、错误、加载态都归调用方管，这里只渲染。
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun DoctorScreen(
    doctor: DoctorResult?,
    check: CheckResult?,
    error: String?,
    loading: Boolean,
    onBack: () -> Unit,
    onRerun: () -> Unit,
    modifier: Modifier = Modifier,
) {
    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text(stringResource(R.string.doctor_title)) },
                navigationIcon = {
                    AnimatedIconButton(onClick = onBack) {
                        Icon(Icons.AutoMirrored.Filled.ArrowBack, stringResource(R.string.common_back))
                    }
                },
                actions = {
                    AnimatedTextButton(onClick = onRerun, enabled = !loading) {
                        Text(stringResource(R.string.doctor_rerun))
                    }
                },
            )
        },
        modifier = modifier,
    ) { insets ->
        AdaptiveScrollColumn(
            modifier = Modifier.padding(insets),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            error?.let {
                Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall)
            }

            if (doctor == null && check == null) {
                Text(
                    stringResource(R.string.doctor_running),
                    style = MaterialTheme.typography.bodyMedium,
                )
                return@AdaptiveScrollColumn
            }

            doctor?.let { d ->
                MCard(title = stringResource(R.string.doctor_overview)) {
                    ChipRow(stringResource(R.string.doctor_abox_version)) {
                        StatusChip(d.version.ifEmpty { "—" }, Tone.NEUTRAL)
                    }
                    ChipRow(stringResource(R.string.doctor_result)) {
                        StatusChip(
                            when {
                                d.fail > 0 -> stringResource(R.string.doctor_missing_count, d.fail)
                                d.warn > 0 -> stringResource(R.string.doctor_ignorable_count, d.warn)
                                else -> stringResource(R.string.doctor_all_ok)
                            },
                            when {
                                d.fail > 0 -> Tone.FAIL
                                d.warn > 0 -> Tone.STALE
                                else -> Tone.RUNNING
                            },
                        )
                    }
                }
            }

            // 内核命名空间：需要 / 可忽略 / 不需要逐项摊开，全部支持时标成最佳情况。
            // check 与 doctor 都带这份列表，任一份先到就先显示，避免等两条命令都跑完。
            val namespaces = check?.namespaces?.takeIf { it.isNotEmpty() }
                ?: doctor?.namespaces.orEmpty()
            if (namespaces.isNotEmpty()) KernelSpaceCard(namespaces)

            val isolation = check?.cgroupIsolation ?: doctor?.cgroupIsolation
            if (isolation != null) ProcessIsolationCard(isolation)

            val pkvmAvf = check?.pkvmAvf ?: doctor?.pkvmAvf
            if (pkvmAvf != null) PKVMAVFCard(pkvmAvf)

            doctor?.let { d ->
                // 上面的卡片已经逐项展示命名空间、进程隔离与 pKVM+AVF；原始清单不再重复那几行。
                val rows = d.checks.filterNot {
                    (namespaces.isNotEmpty() && (it.need.isNotEmpty() || it.name == "内核空间")) ||
                        (isolation != null && it.name == "进程隔离") ||
                        (pkvmAvf != null && it.name == "pKVM + AVF")
                }
                if (rows.isNotEmpty()) {
                    MCard(title = stringResource(R.string.doctor_items_title)) {
                        rows.forEachIndexed { i, item ->
                            if (i > 0) ItemDivider()
                            ItemRow(item.level, item.name, item.fix, item.need)
                        }
                    }
                }
            }

            check?.let { c ->
                MCard(title = stringResource(R.string.doctor_check_title)) {
                    ChipRow(stringResource(R.string.doctor_result)) {
                        StatusChip(
                            stringResource(
                                if (c.runnable) R.string.doctor_check_runnable
                                else R.string.doctor_check_not_runnable
                            ),
                            if (c.runnable) Tone.RUNNING else Tone.FAIL,
                        )
                    }
                    val items = c.blocked.map { (if (it.ok) "ok" else "fail") to it } +
                        c.notes.map { "info" to it }
                    items.forEachIndexed { i, (level, it) ->
                        if (i > 0) ItemDivider()
                        ItemRow(level, it.name, it.fix, it.need)
                    }
                    if (c.degraded.isNotEmpty()) {
                        Text(
                            stringResource(R.string.doctor_check_degraded, c.degraded),
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.tertiary,
                            modifier = Modifier.padding(top = 8.dp),
                        )
                    }
                    if (c.suggest.isNotEmpty()) {
                        Text(
                            stringResource(R.string.doctor_suggest),
                            style = MaterialTheme.typography.bodyMedium,
                            modifier = Modifier.padding(top = 8.dp),
                        )
                        Text(
                            c.suggest,
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                }
            }
        }
    }
}

/** 条目之间的细线：只用四成透明度的 outlineVariant，别把卡片切成一格一格。 */
@Composable
private fun ItemDivider() {
    Box(
        Modifier
            .fillMaxWidth()
            .height(1.dp)
            .background(MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.45f)),
    )
}

/** 需求分类的中文/英文文案；空或未知值返回 null（不显示分类胶囊）。 */
@Composable
private fun needLabel(need: String): String? = when (need) {
    "required" -> stringResource(R.string.doctor_need_required)
    "ignorable" -> stringResource(R.string.doctor_need_ignorable)
    "unused" -> stringResource(R.string.doctor_need_unused)
    else -> null
}

/**
 * 内核空间卡片：八项 Linux 命名空间一次列全。
 *
 * 顶栏直接给结论：全部支持是最佳情况；缺失时按「需要 / 可忽略 / 不需要」着不同颜色——
 * 只有需要项（mount）缺失才是红，其余缺失只是黄，让用户知道不影响运行。
 */
@Composable
private fun KernelSpaceCard(namespaces: List<NamespaceStatus>) {
    val okCount = namespaces.count { it.ok }
    val allOK = okCount == namespaces.size
    val requiredMissing = namespaces.any { !it.ok && it.need == "required" }
    MCard(title = stringResource(R.string.doctor_ns_title)) {
        ChipRow(stringResource(R.string.doctor_ns_summary)) {
            StatusChip(
                if (allOK) stringResource(R.string.doctor_ns_all_ok, namespaces.size)
                else stringResource(R.string.doctor_ns_partial, okCount, namespaces.size),
                when {
                    allOK -> Tone.RUNNING
                    requiredMissing -> Tone.FAIL
                    else -> Tone.STALE
                },
            )
        }
        namespaces.forEachIndexed { i, ns ->
            if (i > 0) ItemDivider()
            NamespaceRow(ns)
        }
    }
}

/**
 * 单个命名空间：名称 + 需求分类 + 是否可用。
 *
 * 只留结构化的三样：名称、需求分类（需要/可忽略/不需要）、可用性。
 * 含义与 errno 原文不摆在这里——那是 abox 的中文说明，摆进英文界面只会夹中文。
 */
@Composable
private fun NamespaceRow(ns: NamespaceStatus) {
    val need = needLabel(ns.need)
    val stateTone = when {
        ns.ok -> Tone.RUNNING
        ns.need == "required" -> Tone.FAIL
        else -> Tone.STALE
    }
    Column(Modifier.fillMaxWidth().padding(vertical = 10.dp)) {
        Row(
            Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                ns.label.ifEmpty { ns.key },
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurface,
                modifier = Modifier.weight(1f),
            )
            if (need != null) {
                StatusChip(need, if (ns.need == "unused") Tone.STOPPED else Tone.NEUTRAL)
            }
            StatusChip(
                stringResource(
                    if (ns.ok) R.string.doctor_ns_available else R.string.doctor_ns_unavailable
                ),
                stateTone,
            )
        }
    }
}

/**
 * 进程隔离卡片：cgroup 归属 + seccomp user_notif 两层各自是否可用。
 *
 * 状态分三档，不能只分「启用/未启用」：
 *   - 设备支持且这条路径用得上：跨 cgroup 的操作会被拒绝；
 *   - 设备支持但这条路径继承了 seccomp 链（App 经 su 启动就是）：实例里那层拦截不会生效，
 *     但这不是「设备没有这个能力」，所以状态写「设备支持」，路径单独一行说明；
 *   - 设备确实不支持：保持原有行为，容器照常启动。
 */
@Composable
private fun ProcessIsolationCard(iso: CgroupIsolationStatus) {
    MCard(title = stringResource(R.string.doctor_iso_title)) {
        ChipRow(stringResource(R.string.doctor_iso_state)) {
            StatusChip(
                stringResource(
                    when {
                        iso.ready && iso.inheritedSeccomp != true -> R.string.doctor_iso_ready
                        iso.ready -> R.string.doctor_iso_supported
                        // 探针被打断只是「测不出来」，不能报成设备没有这一层。
                        iso.continueProbe == "blocked" -> R.string.doctor_iso_unverified
                        else -> R.string.doctor_iso_fallback
                    }
                ),
                if (iso.ready) Tone.RUNNING else Tone.STALE,
            )
        }
        ChipRow(stringResource(R.string.doctor_iso_cgroup)) {
            StatusChip(
                if (iso.available) iso.path.ifEmpty { stringResource(R.string.doctor_ns_available) }
                else stringResource(R.string.doctor_ns_unavailable),
                if (iso.available) Tone.RUNNING else Tone.STALE,
            )
        }
        ChipRow(stringResource(R.string.doctor_iso_user_notif)) {
            StatusChip(
                stringResource(
                    if (iso.seccompUserNotif) R.string.doctor_ns_available else R.string.doctor_ns_unavailable
                ),
                if (iso.seccompUserNotif) Tone.RUNNING else Tone.STALE,
            )
        }
        ChipRow("CONTINUE") {
            StatusChip(
                stringResource(
                    when {
                        iso.seccompContinue -> R.string.doctor_ns_available
                        // 探针被打断：测不出来 ≠ 不可用。
                        iso.continueProbe == "blocked" -> R.string.doctor_iso_continue_unknown
                        else -> R.string.doctor_ns_unavailable
                    }
                ),
                if (iso.seccompContinue) Tone.RUNNING else Tone.STALE,
            )
        }
        // 启动路径：设备支持 ≠ 这条路径用得上。App 经 su 启动的实例带着 Android 的
        // 应用级 seccomp 链，装不了拦截层，这一条要单独讲清楚。
        // 字段为空说明设备上的 abox 二进制是旧版、没这个信息——那就只显示状态，不猜路径。
        if (iso.inheritedSeccomp != null) {
            ChipRow(stringResource(R.string.doctor_iso_path)) {
                StatusChip(
                    stringResource(
                        if (iso.inheritedSeccomp == true) R.string.doctor_iso_path_inherited
                        else R.string.doctor_iso_path_clean
                    ),
                    if (iso.inheritedSeccomp == true) Tone.STALE else Tone.RUNNING,
                )
            }
        }
    }
}

/**
 * pKVM + AVF 卡片：Android 侧受保护虚拟机能力，与 abox 容器是否可运行无关。
 * 逐项摊开 bootloader 声明、/dev/kvm 与 AVF 组件，缺什么一眼可见。
 */
@Composable
private fun PKVMAVFCard(st: PKVMAVFStatus) {
    MCard(title = stringResource(R.string.doctor_pkvm_title)) {
        ChipRow(stringResource(R.string.doctor_pkvm_state)) {
            StatusChip(
                stringResource(
                    if (st.supported) R.string.doctor_pkvm_supported else R.string.doctor_pkvm_unsupported
                ),
                if (st.supported) Tone.RUNNING else Tone.STALE,
            )
        }
        ChipRow("pKVM") {
            StatusChip(
                stringResource(if (st.pkvm) R.string.doctor_ns_available else R.string.doctor_ns_unavailable),
                if (st.pkvm) Tone.RUNNING else Tone.STALE,
            )
        }
        ChipRow(stringResource(R.string.doctor_pkvm_avf)) {
            StatusChip(
                stringResource(if (st.avf) R.string.doctor_ns_available else R.string.doctor_ns_unavailable),
                if (st.avf) Tone.RUNNING else Tone.STALE,
            )
        }
        ChipRow(stringResource(R.string.doctor_pkvm_kvm)) {
            StatusChip(
                stringResource(if (st.kvmDevice) R.string.doctor_ns_available else R.string.doctor_ns_unavailable),
                if (st.kvmDevice) Tone.RUNNING else Tone.STALE,
            )
        }
        ChipRow(stringResource(R.string.doctor_pkvm_vm)) {
            StatusChip(
                stringResource(if (st.vmSupported) R.string.doctor_ns_available else R.string.doctor_ns_unavailable),
                if (st.vmSupported) Tone.RUNNING else Tone.STALE,
            )
        }
        ChipRow(stringResource(R.string.doctor_pkvm_protected_vm)) {
            StatusChip(
                stringResource(if (st.protectedVMSupported) R.string.doctor_ns_available else R.string.doctor_ns_unavailable),
                if (st.protectedVMSupported) Tone.RUNNING else Tone.STALE,
            )
        }
        if (st.hypervisor.isNotEmpty()) {
            ChipRow(stringResource(R.string.doctor_pkvm_hypervisor)) {
                StatusChip(st.hypervisor, Tone.NEUTRAL)
            }
        }
    }
}

/**
 * 一条检测项：项目名 + 级别胶囊一行，出问题时再给一行「怎么做」。
 *
 * 设备原文不摆在这一页——abox 那边的原文是中文，英文界面里夹中文反而更难读；
 * 页面只保留结构化结论（名称、需求分类、级别）与可执行的建议。
 */
@Composable
private fun ItemRow(level: String, name: String, fix: String, need: String = "") {
    // 三档：通过 / 可忽略 / 缺失。abox 侧的 warn 与 info 都不影响跑，归「可忽略」；
    // 只有 fail 是真缺东西，值得用错误色
    val (label, tone) = when (level) {
        "ok" -> stringResource(R.string.doctor_level_ok) to Tone.RUNNING
        "fail" -> stringResource(R.string.doctor_level_missing) to Tone.FAIL
        else -> stringResource(R.string.doctor_level_ignorable) to Tone.STALE
    }
    val needText = needLabel(need)
    Column(Modifier.fillMaxWidth().padding(vertical = 10.dp)) {
        Row(
            Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                name,
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurface,
                modifier = Modifier.weight(1f),
            )
            if (needText != null) {
                StatusChip(needText, if (need == "unused") Tone.STOPPED else Tone.NEUTRAL)
            }
            StatusChip(label, tone)
        }
        // 通过项不重复刷一遍建议：一屏全是同一句「正常」就是噪音
        if (fix.isNotEmpty() && level != "ok") {
            Text(
                stringResource(R.string.doctor_fix, fix),
                style = MaterialTheme.typography.bodySmall,
                color = if (level == "fail") MaterialTheme.colorScheme.error
                else MaterialTheme.colorScheme.primary,
                modifier = Modifier.padding(top = 3.dp),
            )
        }
    }
}
