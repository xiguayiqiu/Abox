package com.yiqiu.gycore.abox.ui.components

import androidx.activity.compose.BackHandler
import com.yiqiu.gycore.abox.ui.components.tapClick
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material3.AlertDialog
import com.yiqiu.gycore.abox.ui.components.AnimatedButton
import androidx.compose.material3.Icon
import com.yiqiu.gycore.abox.ui.components.AnimatedIconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import com.yiqiu.gycore.abox.ui.components.AnimatedTextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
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
import com.yiqiu.gycore.abox.abox.DirEntry
import com.yiqiu.gycore.abox.ui.AboxViewModel
import kotlinx.coroutines.launch

/**
 * 设备目录浏览器：给「新建容器」的来源字段挑 rootfs 目录或压缩包。
 *
 * 浏览走 `ls -p`（经 su），所以能看见 /data 下应用自己读不到的东西；
 * 返回手势先退一层目录，退到根才关对话框——半途关掉等于白挑。
 */
@Composable
fun PathPickerDialog(
    vm: AboxViewModel,
    startPath: String,
    title: String = stringResource(R.string.common_picker_title),
    // startInside = startPath 本身就是要看的那个目录（挑共享目录时是）；
    // 默认 false 是给「挑文件」用的：那时 startPath 是一个文件路径，得先退到它的父目录。
    // 少了这个开关，传 /storage/emulated/0 会打开 /storage/emulated，用户只看见一个 0。
    startInside: Boolean = false,
    onDismiss: () -> Unit,
    onPick: (String) -> Unit,
) {
    val scope = rememberCoroutineScope()
    // 起始位置：已填的来源往上退一级，空则从共享下载目录开始
    var path by remember {
        mutableStateOf(
            if (startInside) startPath.ifEmpty { "/sdcard/Download" }
            else startPath.substringBeforeLast('/').ifEmpty { "/sdcard/Download" }
        )
    }
    var entries by remember { mutableStateOf<List<DirEntry>>(emptyList()) }
    var loading by remember { mutableStateOf(true) }
    var error by remember { mutableStateOf("") }
    // 只在首次进入时做一次兜底：起始目录可能还没创建（例如还没做过备份，
    // Abox/Backups 不存在），此时退到最近一个存在的上级目录，而不是把 ls 报错直接甩给用户。
    var startResolved by remember { mutableStateOf(false) }

    LaunchedEffect(path) {
        loading = true
        var target = path
        var res = vm.container.cli.listDir(target)
        if (!startResolved && res.data == null) {
            var cur = target
            while (cur != "/") {
                cur = cur.substringBeforeLast('/').ifEmpty { "/" }
                val up = vm.container.cli.listDir(cur)
                if (up.data != null) {
                    res = up
                    target = cur
                    break
                }
            }
            startResolved = true
            if (target != path) {
                path = target
                return@LaunchedEffect
            }
        }
        startResolved = true
        entries = res.data?.entries ?: emptyList()
        error = if (res.data != null) "" else (res.error ?: "")
        loading = false
    }

    AlertDialog(
        onDismissRequest = onDismiss,
        // 点外面不关；返回先退一级目录，退到 / 才关（见下面挂在对话框内容里的 BackHandler）
        properties = dialogStayOpen(backHandledInside = true),
        title = {
            Row(verticalAlignment = Alignment.CenterVertically) {
                if (path != "/") {
                    AnimatedIconButton(
                        onClick = {
                            path = path.substringBeforeLast('/').ifEmpty { "/" }
                        }
                    ) {
                        Icon(
                            Icons.AutoMirrored.Filled.ArrowBack,
                            contentDescription = stringResource(R.string.common_back),
                        )
                    }
                }
                Text(title, style = MaterialTheme.typography.titleMedium)
            }
        },
        text = {
            // 返回先退一级，退到根目录才关。必须挂在对话框内容里：外面的 BackHandler
            // 注册的是 Activity 的分发器，而返回事件进的是对话框窗口自己那层。
            BackHandler {
                val parent = path.substringBeforeLast('/').ifEmpty { "/" }
                if (parent != path) path = parent else onDismiss()
            }
            Column(
                Modifier.fillMaxWidth().heightIn(max = 420.dp).verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                Mono(path, Modifier.padding(bottom = 4.dp))
                if (error.isNotEmpty()) {
                    Text(
                        error.ifEmpty { stringResource(R.string.common_picker_read_dir_failed) },
                        color = MaterialTheme.colorScheme.error,
                        style = MaterialTheme.typography.bodySmall,
                    )
                }
                if (!loading && entries.isEmpty()) {
                    Text(stringResource(R.string.common_picker_empty_dir), style = MaterialTheme.typography.bodySmall)
                }
                // 目录排在前面：挑来源基本都是先进目录再选文件
                entries.sortedWith(compareBy({ !it.isDir }, { it.name.lowercase() })).forEach { e ->
                    val full = (if (path.endsWith("/")) path else "$path/") + e.name
                    if (e.isDir) {
                        Row(
                            Modifier.fillMaxWidth().tapClick { path = full }.padding(vertical = 10.dp, horizontal = 4.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            Text("▸", color = MaterialTheme.colorScheme.primary)
                            Text(e.name, style = MaterialTheme.typography.bodyLarge)
                        }
                    } else {
                        Row(
                            Modifier.fillMaxWidth().tapClick { onPick(full) }.padding(vertical = 10.dp, horizontal = 4.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            Text("·", color = MaterialTheme.colorScheme.outline)
                            Text(e.name, style = MaterialTheme.typography.bodyLarge)
                        }
                    }
                }
            }
        },
        confirmButton = {
            // 目录模式是合法来源，所以「选当前目录」必须给出来，不能只能选文件
            AnimatedButton(onClick = { onPick(path) }) { Text(stringResource(R.string.common_picker_choose_dir)) }
        },
        dismissButton = { AnimatedTextButton(onClick = onDismiss) { Text(stringResource(R.string.common_close)) } },
    )
}
