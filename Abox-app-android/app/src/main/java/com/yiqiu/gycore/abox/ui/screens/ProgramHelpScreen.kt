package com.yiqiu.gycore.abox.ui.screens

import androidx.annotation.StringRes
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import com.yiqiu.gycore.abox.ui.AdaptiveScrollColumn
import com.yiqiu.gycore.abox.ui.components.AnimatedIconButton
import androidx.compose.material3.MaterialTheme
import com.yiqiu.gycore.abox.ui.components.AboxGlassScaffold
import androidx.compose.material3.Text
import com.yiqiu.gycore.abox.ui.components.AboxGlassTopBar
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.ui.components.MCard
import com.yiqiu.gycore.abox.ui.components.Mono

private data class ProgSection(
    @StringRes val title: Int,
    @StringRes val body: Int,
    @StringRes val cmd: Int? = null,
)

/**
 * 「如何管理容器里的程序」参考页。
 *
 * 做成独立一页而不是帮助列表里的一条：这一题要连着讲自启来源、脚本规则、日志位置、
 * 谁来自动重启、哪些命令在容器里会重启手机，压缩成一段就没人会读完。
 * 命令原文单独等宽、可长按复制（与帮助页、全键盘映射页同一形状）。
 */
private val SECTIONS = listOf(
    ProgSection(R.string.prog_src_title, R.string.prog_src_body, R.string.prog_src_cmd),
    ProgSection(R.string.prog_dir_title, R.string.prog_dir_body, R.string.prog_dir_cmd),
    ProgSection(R.string.prog_log_title, R.string.prog_log_body, R.string.prog_log_cmd),
    ProgSection(R.string.prog_run_title, R.string.prog_run_body, R.string.prog_run_cmd),
    ProgSection(R.string.prog_init_title, R.string.prog_init_body),
    ProgSection(R.string.prog_edge_title, R.string.prog_edge_body),
    ProgSection(R.string.prog_stop_title, R.string.prog_stop_body, R.string.prog_stop_cmd),
)

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ProgramHelpScreen(onBack: () -> Unit, modifier: Modifier = Modifier) {
    AboxGlassScaffold(
        topBar = {
            AboxGlassTopBar(
                title = { Text(stringResource(R.string.prog_title)) },
                navigationIcon = {
                    AnimatedIconButton(onClick = onBack) {
                        Icon(Icons.AutoMirrored.Filled.ArrowBack, stringResource(R.string.common_back))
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
            Text(
                stringResource(R.string.prog_intro),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            SECTIONS.forEach { sec ->
                MCard(title = stringResource(sec.title)) {
                    Text(stringResource(sec.body), style = MaterialTheme.typography.bodySmall)
                    sec.cmd?.let {
                        SelectionContainer {
                            Mono(stringResource(it), Modifier.padding(top = 8.dp))
                        }
                    }
                }
            }
        }
    }
}
