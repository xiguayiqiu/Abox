package com.yiqiu.gycore.abox.ui.screens

import android.content.Intent
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.Devices
import androidx.compose.material.icons.filled.Download
import androidx.compose.material.icons.filled.KeyboardArrowRight
import androidx.compose.material.icons.filled.Lock
import androidx.compose.material.icons.filled.Settings
import androidx.compose.material.icons.filled.Terminal
import androidx.compose.material.icons.filled.Wifi
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.ui.AdaptiveScrollColumn
import com.yiqiu.gycore.abox.ui.components.AboxGlassScaffold
import com.yiqiu.gycore.abox.ui.components.AboxGlassTopBar
import com.yiqiu.gycore.abox.ui.components.AnimatedIconButton
import com.yiqiu.gycore.abox.ui.components.AnimatedOutlinedButton
import com.yiqiu.gycore.abox.ui.components.MCard
import com.yiqiu.gycore.abox.ui.components.Markdown

/**
 * 帮助详情：一条问题的「原因 → 怎么办」。
 *
 * 与列表页同一份数据（[HelpTopic]），从帮助列表点进来；正文全部走 Markdown 渲染，
 * 列表、代码块、加粗等排版在 strings_help.xml 里写（与列表页文案同源）。
 * 问题标题单独成卡、正文独立成卡、命令块带标签，整页包在 SelectionContainer 里可长按复制。
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun HelpDetailScreen(topic: HelpTopic, onBack: () -> Unit, modifier: Modifier = Modifier) {
    val ctx = LocalContext.current
    val scheme = MaterialTheme.colorScheme
    val groupIcon = when (topic.group) {
        HelpGroup.INSTALL -> Icons.Filled.Download
        HelpGroup.RUNTIME -> Icons.Filled.Terminal
        HelpGroup.NETWORK -> Icons.Filled.Wifi
        HelpGroup.ISOLATION -> Icons.Filled.Lock
        HelpGroup.HARDWARE -> Icons.Filled.Devices
        HelpGroup.SETTINGS -> Icons.Filled.Settings
    }

    AboxGlassScaffold(
        topBar = {
            AboxGlassTopBar(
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
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            // 问题头：分类徽章 + 大标题，与正文拉开层次
            MCard {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Box(
                        Modifier
                            .size(22.dp)
                            .clip(CircleShape)
                            .background(scheme.primary.copy(alpha = 0.12f)),
                        contentAlignment = Alignment.Center,
                    ) {
                        Icon(
                            groupIcon,
                            contentDescription = null,
                            tint = scheme.primary,
                            modifier = Modifier.size(13.dp),
                        )
                    }
                    Text(
                        stringResource(topic.group.title),
                        style = MaterialTheme.typography.labelMedium,
                        color = scheme.primary,
                    )
                }
                Text(
                    stringResource(topic.q),
                    style = MaterialTheme.typography.titleLarge,
                    color = scheme.onSurface,
                    modifier = Modifier.padding(top = 10.dp),
                )
            }

            // 正文 + 命令 + 补充：独立成卡，行距与代码块由 Markdown 统一排版
            MCard {
                SelectionContainer {
                    Column(
                        Modifier.fillMaxWidth(),
                        verticalArrangement = Arrangement.spacedBy(14.dp),
                    ) {
                        Markdown(stringResource(topic.a))
                        topic.cmd?.let {
                            Markdown(
                                "```\n${stringResource(it)}\n```",
                                codeLabel = stringResource(R.string.help_cmd_label),
                            )
                        }
                        topic.extra?.let {
                            HorizontalDivider(
                                color = scheme.outlineVariant.copy(alpha = 0.5f),
                            )
                            Markdown(stringResource(it))
                        }
                    }
                }
            }

            if (topic.more != null && topic.target != null) {
                AnimatedOutlinedButton(
                    onClick = { ctx.startActivity(Intent(ctx, topic.target)) },
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Column(
                        Modifier.fillMaxWidth(),
                        verticalArrangement = Arrangement.spacedBy(2.dp),
                    ) {
                        Text(
                            stringResource(R.string.help_more_label),
                            style = MaterialTheme.typography.labelSmall,
                            color = scheme.primary,
                        )
                        Row(
                            Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.SpaceBetween,
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Text(
                                stringResource(topic.more),
                                style = MaterialTheme.typography.bodyMedium,
                                color = scheme.onSurface,
                            )
                            Icon(
                                Icons.Filled.KeyboardArrowRight,
                                contentDescription = null,
                                tint = scheme.primary,
                                modifier = Modifier.size(18.dp),
                            )
                        }
                    }
                }
            }
        }
    }
}
