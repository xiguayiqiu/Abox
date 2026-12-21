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
import com.yiqiu.gycore.abox.abox.CheckResult
import com.yiqiu.gycore.abox.abox.DoctorResult
import com.yiqiu.gycore.abox.ui.components.ChipRow
import com.yiqiu.gycore.abox.ui.components.MCard
import com.yiqiu.gycore.abox.ui.components.Mono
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
        Column(
            Modifier.fillMaxSize().padding(insets).verticalScroll(rememberScrollState()).padding(16.dp),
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
                return@Column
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
                MCard(title = stringResource(R.string.doctor_items_title)) {
                    d.checks.forEachIndexed { i, item ->
                        if (i > 0) ItemDivider()
                        ItemRow(item.level, item.name, item.info, item.fix)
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
                        ItemRow(level, it.name, it.info, it.fix)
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

/**
 * 一条检测项：项目名 + 级别气泡一行，设备原文与「怎么做」各一行。
 *
 * 三层要一眼分得开：项目名用 onSurface（这条的主信息），设备原文用等宽 + 压暗的
 * `onSurfaceVariant`，建议用主色/错误色。之前项目名也走 `ChipRow` 的 onSurfaceVariant，
 * 三行同色同粗度，整页就是一坨文字。
 */
@Composable
private fun ItemRow(level: String, name: String, info: String, fix: String) {
    // 三档：通过 / 可忽略 / 缺失。abox 侧的 warn 与 info 都不影响跑，归「可忽略」；
    // 只有 fail 是真缺东西，值得用错误色
    val (label, tone) = when (level) {
        "ok" -> stringResource(R.string.doctor_level_ok) to Tone.RUNNING
        "fail" -> stringResource(R.string.doctor_level_missing) to Tone.FAIL
        else -> stringResource(R.string.doctor_level_ignorable) to Tone.STALE
    }
    Column(Modifier.fillMaxWidth().padding(vertical = 10.dp)) {
        Row(
            Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(12.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                name,
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurface,
                modifier = Modifier.weight(1f),
            )
            StatusChip(label, tone)
        }
        if (info.isNotEmpty()) {
            Mono(info, Modifier.padding(top = 3.dp))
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
