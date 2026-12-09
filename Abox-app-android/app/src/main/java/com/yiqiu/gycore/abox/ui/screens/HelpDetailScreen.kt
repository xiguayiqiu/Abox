package com.yiqiu.gycore.abox.ui.screens

import android.content.Intent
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
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.ui.components.Mono

/**
 * 帮助详情：一条问题的「原因 → 怎么办」。
 *
 * 与列表页同一份数据（[HelpTopic]），从帮助列表点进来；命令原文等宽、可长按复制，
 * 与帮助页、程序参考页同一形状。
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun HelpDetailScreen(topic: HelpTopic, onBack: () -> Unit, modifier: Modifier = Modifier) {
    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text(stringResource(R.string.help_detail_title)) },
                navigationIcon = {
                    IconButton(onClick = onBack) {
                        Icon(Icons.AutoMirrored.Filled.ArrowBack, stringResource(R.string.common_back))
                    }
                },
            )
        },
        modifier = modifier,
    ) { insets ->
        Column(
            Modifier.fillMaxSize().padding(insets).verticalScroll(rememberScrollState()).padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Text(stringResource(topic.q), style = MaterialTheme.typography.titleLarge)
            Text(stringResource(topic.a), style = MaterialTheme.typography.bodyMedium)
            topic.cmd?.let {
                SelectionContainer { Mono(stringResource(it)) }
            }
            topic.extra?.let {
                Text(stringResource(it), style = MaterialTheme.typography.bodyMedium)
            }
            if (topic.more != null && topic.target != null) {
                val ctx = LocalContext.current
                TextButton(
                    onClick = { ctx.startActivity(Intent(ctx, topic.target)) },
                    modifier = Modifier.padding(top = 4.dp),
                ) { Text(stringResource(topic.more)) }
            }
        }
    }
}
