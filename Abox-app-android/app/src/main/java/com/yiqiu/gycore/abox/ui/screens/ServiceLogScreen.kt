package com.yiqiu.gycore.abox.ui.screens

import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import com.yiqiu.gycore.abox.ui.components.AnimatedIconButton
import com.yiqiu.gycore.abox.ui.components.AboxGlassScaffold
import androidx.compose.material3.Text
import com.yiqiu.gycore.abox.ui.components.AboxGlassTopBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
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
import com.yiqiu.gycore.abox.ui.AdaptivePage
import com.yiqiu.gycore.abox.ui.adaptivePagePadding
import com.yiqiu.gycore.abox.ui.components.Mono
import kotlinx.coroutines.launch

/**
 * 单个服务的日志查看页。
 *
 * 独立 Activity 而不是服务页里的弹窗：日志往往几百行，弹窗里上下滚动既挤又费操作。
 * 整页显示、顶部刷新按钮重新读文件；服务日志还在写（服务崩溃后常需要回看），
 * 所以每次进页都现读，不缓存旧结果。
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ServiceLogScreen(
    vm: AboxViewModel,
    alias: String,
    service: String,
    nativeInit: Boolean = false,
    onBack: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val c = vm.container
    val scope = rememberCoroutineScope()
    var text by remember { mutableStateOf("") }
    var tick by remember { mutableStateOf(0) }

    LaunchedEffect(alias, service, tick, nativeInit) {
        scope.launch { text = c.cli.arunLogs(alias, service, nativeInit = nativeInit).orEmpty() }
    }

    AboxGlassScaffold(
        topBar = {
            AboxGlassTopBar(
                title = { Text(stringResource(R.string.services_log_title, service)) },
                navigationIcon = {
                    AnimatedIconButton(onClick = onBack) {
                        Icon(Icons.AutoMirrored.Filled.ArrowBack, stringResource(R.string.common_back))
                    }
                },
                actions = {
                    AnimatedIconButton(onClick = { tick++ }) {
                        Icon(Icons.Filled.Refresh, stringResource(R.string.services_refresh))
                    }
                },
            )
        },
        modifier = modifier,
    ) { insets ->
        AdaptivePage(Modifier.padding(insets), maxWidth = 1120.dp) {
            SelectionContainer {
                Mono(
                    text.ifEmpty { "—" },
                    Modifier
                        .fillMaxSize()
                        .verticalScroll(rememberScrollState())
                        .padding(adaptivePagePadding()),
                )
            }
        }
    }
}
