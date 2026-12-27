package com.yiqiu.gycore.abox.ui.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.Devices
import androidx.compose.material.icons.filled.Download
import androidx.compose.material.icons.filled.KeyboardArrowRight
import androidx.compose.material.icons.filled.Lock
import androidx.compose.material.icons.filled.Search
import androidx.compose.material.icons.filled.Settings
import androidx.compose.material.icons.filled.Terminal
import androidx.compose.material.icons.filled.Wifi
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.yiqiu.gycore.abox.HelpDetailActivity
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.ui.AdaptiveScrollColumn
import com.yiqiu.gycore.abox.ui.components.AboxGlassScaffold
import com.yiqiu.gycore.abox.ui.components.AboxGlassTopBar
import com.yiqiu.gycore.abox.ui.components.AnimatedIconButton
import com.yiqiu.gycore.abox.ui.components.MCard
import com.yiqiu.gycore.abox.ui.components.fieldFeedback
import com.yiqiu.gycore.abox.ui.components.tapClick

private fun groupIcon(group: HelpGroup): ImageVector = when (group) {
    HelpGroup.INSTALL -> Icons.Filled.Download
    HelpGroup.RUNTIME -> Icons.Filled.Terminal
    HelpGroup.NETWORK -> Icons.Filled.Wifi
    HelpGroup.ISOLATION -> Icons.Filled.Lock
    HelpGroup.HARDWARE -> Icons.Filled.Devices
    HelpGroup.SETTINGS -> Icons.Filled.Settings
}

/**
 * 帮助页：按主题分组 + 实时搜索，点一条进详情页。
 *
 * 26 条一长串同类卡片既难扫读也难找：按 [HelpGroup] 归类，同组合进一张卡、
 * 条目间细分隔线，配搜索框按问题与正文关键词过滤。完整正文仍在 [HelpDetailActivity]。
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun HelpScreen(onBack: () -> Unit, modifier: Modifier = Modifier) {
    val ctx = LocalContext.current
    var query by remember { mutableStateOf("") }
    val q = query.trim()
    // 按问题 + 答案一起匹配，用户输命令行关键字（`abox ps`、`swap`、`EOF`）也能找到
    val matched = remember(q) {
        if (q.isEmpty()) HELP_TOPICS else HELP_TOPICS.filter { item ->
            val body = buildString {
                append(ctx.getString(item.q))
                append(' ').append(ctx.getString(item.a))
                item.cmd?.let { append(' ').append(ctx.getString(it)) }
            }
            body.contains(q, ignoreCase = true)
        }
    }
    val grouped = remember(matched) {
        HelpGroup.entries.mapNotNull { g ->
            val items = matched.filter { it.group == g }
            if (items.isEmpty()) null else g to items
        }
    }

    AboxGlassScaffold(
        topBar = {
            AboxGlassTopBar(
                title = { Text(stringResource(R.string.help_title)) },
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
                stringResource(R.string.help_intro),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )

            OutlinedTextField(
                value = query,
                onValueChange = { query = it },
                placeholder = { Text(stringResource(R.string.help_search_hint)) },
                singleLine = true,
                leadingIcon = { Icon(Icons.Filled.Search, null) },
                trailingIcon = {
                    if (query.isNotEmpty()) {
                        AnimatedIconButton(onClick = { query = "" }) {
                            Icon(Icons.Filled.Close, stringResource(R.string.help_search_clear))
                        }
                    }
                },
                modifier = Modifier.fillMaxWidth().fieldFeedback(),
            )

            if (q.isNotEmpty()) {
                Text(
                    stringResource(R.string.help_count, matched.size),
                    style = MaterialTheme.typography.labelMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.padding(horizontal = 4.dp),
                )
            }

            if (grouped.isEmpty()) {
                MCard {
                    Text(
                        stringResource(R.string.help_empty),
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.padding(vertical = 12.dp),
                    )
                }
            }

            grouped.forEach { (group, items) ->
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    GroupHeader(group, items.size)
                    MCard(titleBottomPadding = 0.dp) {
                        items.forEachIndexed { index, item ->
                            if (index > 0) {
                                HorizontalDivider(
                                    modifier = Modifier.padding(vertical = 2.dp),
                                    color = MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.5f),
                                )
                            }
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .tapClick { ctx.startActivity(HelpDetailActivity.intent(ctx, item.q)) }
                                    .padding(vertical = 12.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                Text(
                                    stringResource(item.q),
                                    style = MaterialTheme.typography.bodyLarge,
                                    modifier = Modifier.weight(1f),
                                )
                                Icon(
                                    Icons.Filled.KeyboardArrowRight,
                                    contentDescription = null,
                                    tint = MaterialTheme.colorScheme.onSurfaceVariant,
                                    modifier = Modifier.padding(start = 8.dp),
                                )
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun GroupHeader(group: HelpGroup, count: Int) {
    val scheme = MaterialTheme.colorScheme
    Row(
        Modifier.padding(horizontal = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Box(
            Modifier
                .size(24.dp)
                .clip(CircleShape)
                .background(scheme.primary.copy(alpha = 0.12f)),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                groupIcon(group),
                contentDescription = null,
                tint = scheme.primary,
                modifier = Modifier.size(14.dp),
            )
        }
        Text(
            stringResource(group.title),
            style = MaterialTheme.typography.titleSmall,
            color = scheme.primary,
        )
        Text(
            stringResource(R.string.help_count, count),
            style = MaterialTheme.typography.labelSmall,
            color = scheme.onSurfaceVariant,
        )
    }
}
