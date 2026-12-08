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
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.ui.components.MCard
import com.yiqiu.gycore.abox.ui.components.Mono

private data class HelpItem(
    @StringRes val q: Int,
    @StringRes val a: Int,
    @StringRes val cmd: Int? = null,
)

/**
 * 帮助页：症状 → 原因 → 怎么办。
 *
 * 只收这台设备上真发生过的问题与已经写进 LOG.md 的「接受下来的限制」，
 * 不写通用 FAQ——讲不清原因的条目只会让人更不信这个界面。
 * 命令原文单独一行等宽并可长按选中，因为那些串是要照着敲的。
 */
private val ITEMS = listOf(
    HelpItem(R.string.help_item1_q, R.string.help_item1_a, R.string.help_item1_cmd),
    HelpItem(R.string.help_item2_q, R.string.help_item2_a),
    HelpItem(R.string.help_item3_q, R.string.help_item3_a),
    HelpItem(R.string.help_item4_q, R.string.help_item4_a),
    HelpItem(R.string.help_item5_q, R.string.help_item5_a),
    HelpItem(R.string.help_item6_q, R.string.help_item6_a),
    HelpItem(R.string.help_item7_q, R.string.help_item7_a),
    HelpItem(R.string.help_item8_q, R.string.help_item8_a),
    HelpItem(R.string.help_item9_q, R.string.help_item9_a),
    HelpItem(R.string.help_item10_q, R.string.help_item10_a, R.string.help_item10_cmd),
    HelpItem(R.string.help_item11_q, R.string.help_item11_a, R.string.help_item11_cmd),
)

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun HelpScreen(onBack: () -> Unit, modifier: Modifier = Modifier) {
    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text(stringResource(R.string.help_title)) },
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
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Text(
                stringResource(R.string.help_intro),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            ITEMS.forEach { item ->
                MCard(title = stringResource(item.q)) {
                    Text(stringResource(item.a), style = MaterialTheme.typography.bodySmall)
                    item.cmd?.let {
                        SelectionContainer {
                            Mono(stringResource(it), Modifier.padding(top = 6.dp))
                        }
                    }
                }
            }
        }
    }
}
