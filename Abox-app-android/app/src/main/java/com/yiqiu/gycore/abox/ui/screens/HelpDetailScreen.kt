package com.yiqiu.gycore.abox.ui.screens

import android.content.Intent
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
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
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import com.yiqiu.gycore.abox.ui.components.AnimatedTextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.ui.components.Markdown

/**
 * 帮助详情：一条问题的「原因 → 怎么办」。
 *
 * 与列表页同一份数据（[HelpTopic]），从帮助列表点进来；正文全部走 Markdown 渲染，
 * 列表、代码块、加粗等排版在 strings_help.xml 里写（与列表页文案同源）。
 * 整个内容区包在 SelectionContainer 里，命令原文可长按复制。
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun HelpDetailScreen(topic: HelpTopic, onBack: () -> Unit, modifier: Modifier = Modifier) {
    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text(stringResource(R.string.help_detail_title)) },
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
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Markdown(stringResource(topic.q), style = MaterialTheme.typography.titleLarge)
            SelectionContainer {
                Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    Markdown(stringResource(topic.a))
                    topic.cmd?.let {
                        Markdown("```\n${stringResource(it)}\n```")
                    }
                    topic.extra?.let {
                        Markdown(stringResource(it))
                    }
                }
            }
            if (topic.more != null && topic.target != null) {
                val ctx = LocalContext.current
                AnimatedTextButton(
                    onClick = { ctx.startActivity(Intent(ctx, topic.target)) },
                    modifier = Modifier.padding(top = 4.dp),
                ) { Text(stringResource(topic.more)) }
            }
        }
    }
}
