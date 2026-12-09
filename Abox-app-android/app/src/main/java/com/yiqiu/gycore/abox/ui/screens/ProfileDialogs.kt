package com.yiqiu.gycore.abox.ui.screens

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.Checkbox
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.abox.StartRequest
import com.yiqiu.gycore.abox.core.Outcome
import com.yiqiu.gycore.abox.ui.AboxViewModel
import com.yiqiu.gycore.abox.ui.components.Mono
import com.yiqiu.gycore.abox.ui.components.PathPickerDialog
import com.yiqiu.gycore.abox.ui.components.dialogStayOpen
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/** 解包进度区最多留这么多行，再多只会被系统吃掉。 */
private const val UNPACK_LOG_KEEP = 200

/**
 * 建与改共用的落盘动作：压缩包先解成目录，再把方案写进 profiles.json。
 *
 * 两个浮窗各管各的表单与文案，机制只留这一份——「解出来的目录才是方案的 source」、
 * 「shares 表单上没有输入框要原样带过去」这类细节，正是分头写才会漂掉的。
 * 都不启动实例：启动是方案列表里那个「启动」按钮的事。
 */
private suspend fun saveProfile(
    vm: AboxViewModel,
    name: String,
    source: String,
    net: Boolean,
    dns: String,
    shell: String,
    user: String,
    shares: List<String>,
    onLine: (String) -> Unit,
): Outcome<StartRequest> {
    val c = vm.container
    val unpacked = c.cli.unpackRootfs(source, name, onProgress = onLine)
    if (!unpacked.ok) return Outcome.fail(unpacked.error ?: "")
    val req = StartRequest(
        name = name,
        source = unpacked.data ?: source,
        net = net,
        shares = shares,
        dns = dns,
        shell = shell,
        user = user.trim(),
    )
    val saved = withContext(Dispatchers.IO) { c.profiles.save(req) }
    return if (saved.ok) Outcome.ok(req) else Outcome.fail(saved.error ?: "")
}

/** 解包进度区：只在忙或已经有输出时出现，行永远滚到最下面。 */
@Composable
private fun UnpackProgress(
    busy: Boolean,
    lines: List<String>,
    logScroll: androidx.compose.foundation.ScrollState,
    modifier: Modifier = Modifier,
) {
    if (!busy && lines.isEmpty()) return
    Text(
        // 失败后这些行里往往就有原因（归档不存在、目标目录非空…），别跟着一起消失
        stringResource(if (busy) R.string.containers_unpacking else R.string.containers_unpack_output),
        style = MaterialTheme.typography.bodySmall,
    )
    if (busy) {
        // abox 的 rootfs 只报「认出归档」和「解完」两类行，从不给百分比：
        // 这里就是不确定的条形进度，别摆一个算得出来的假数字。
        LinearProgressIndicator(Modifier.fillMaxWidth())
        Text(
            stringResource(R.string.containers_unpack_hint),
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
    Column(modifier.fillMaxWidth().heightIn(max = 132.dp).verticalScroll(logScroll)) {
        if (lines.isEmpty()) Mono(stringResource(R.string.containers_unpack_waiting))
        lines.forEach { Mono(it) }
        if (lines.isNotEmpty()) {
            Mono(stringResource(R.string.containers_unpack_lines, lines.size))
        }
    }
}

/**
 * 新建方案：空白表单，别名要填。
 *
 * 与「编辑方案」是两个浮窗而不是一个带开关的：新建要起别名、要能带云仓库下来的来源，
 * 编辑的别名是方案的键、根本不该改——合成一个的话，两边都得靠 if 假装对方不存在。
 */
@Composable
fun CreateProfileDialog(
    vm: AboxViewModel,
    initialSource: String,
    onDismiss: () -> Unit,
    onDone: () -> Unit,
) {
    var name by remember { mutableStateOf("") }
    var source by remember { mutableStateOf(initialSource) }
    var net by remember { mutableStateOf(vm.settings.value.defaultNet) }
    var dns by remember { mutableStateOf(vm.settings.value.defaultDns) }
    var shell by remember { mutableStateOf("") }
    var user by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var browseOpen by remember { mutableStateOf(false) }
    val unpackLines = remember { mutableStateListOf<String>() }
    val bodyScroll = rememberScrollState()
    val logScroll = rememberScrollState()
    val scope = rememberCoroutineScope()
    val unpackFailedText = stringResource(R.string.containers_unpack_failed)
    val savedText = stringResource(R.string.containers_profile_saved)
    val saveFailedText = stringResource(R.string.containers_profile_save_failed)

    LaunchedEffect(unpackLines.size, busy) {
        logScroll.scrollTo(logScroll.maxValue)
        if (busy) bodyScroll.scrollTo(bodyScroll.maxValue)
    }

    if (browseOpen) {
        PathPickerDialog(
            vm = vm,
            startPath = source.ifEmpty { "/sdcard/Download" },
            title = stringResource(R.string.containers_pick_source),
            onDismiss = { browseOpen = false },
            onPick = { picked -> source = picked; browseOpen = false },
        )
    }

    AlertDialog(
        onDismissRequest = onDismiss,
        properties = dialogStayOpen(),
        title = { Text(stringResource(R.string.containers_create_container)) },
        text = {
            Column(
                Modifier.verticalScroll(bodyScroll),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                OutlinedTextField(
                    value = name,
                    onValueChange = { name = it },
                    label = { Text(stringResource(R.string.containers_f_alias)) },
                    singleLine = true,
                )
                SourceField(vm = vm, source = source, onPick = { browseOpen = true }, onChange = { source = it })
                OutlinedTextField(
                    value = dns,
                    onValueChange = { dns = it },
                    label = { Text(stringResource(R.string.containers_f_dns)) },
                    singleLine = true,
                )
                OutlinedTextField(
                    value = shell,
                    onValueChange = { shell = it },
                    label = { Text("shell") },
                    singleLine = true,
                )
                OutlinedTextField(
                    value = user,
                    onValueChange = { user = it },
                    label = { Text(stringResource(R.string.containers_f_user)) },
                    placeholder = { Text(stringResource(R.string.containers_f_user_ph)) },
                    singleLine = true,
                )
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Checkbox(checked = net, onCheckedChange = { net = it })
                    Text(stringResource(R.string.containers_f_net_title))
                }
                UnpackProgress(busy, unpackLines, logScroll)
            }
        },
        confirmButton = {
            Button(
                enabled = !busy && name.isNotBlank() && source.isNotBlank(),
                onClick = {
                    busy = true
                    unpackLines.clear()
                    scope.launch {
                        val res = saveProfile(
                            vm = vm, name = name, source = source, net = net,
                            dns = dns, shell = shell, user = user, shares = emptyList(),
                            onLine = { line ->
                                scope.launch {
                                    if (unpackLines.size >= UNPACK_LOG_KEEP) unpackLines.removeAt(0)
                                    unpackLines.add(line)
                                }
                            },
                        )
                        busy = false
                        if (!res.ok) {
                            vm.setMessage(res.error ?: unpackFailedText)
                            return@launch
                        }
                        vm.setMessage(savedText)
                        onDismiss()
                        onDone()
                    }
                },
            ) { Text(stringResource(R.string.containers_create_profile)) }
        },
        dismissButton = { TextButton(onClick = onDismiss) { Text(stringResource(R.string.containers_cancel)) } },
    )
}

/**
 * 编辑方案：改来源、网络、DNS、shell，别名不动。
 *
 * 别名就是 profiles.json 里的键：改了它等于另建一条，旧的那条还留着，
 * 用户以为在改，实际在复制。所以这里只读显示，shares 也原样带着——
 * 表单上没有 shares 输入框，不带过去就是编辑一次抹一次用户配的共享目录。
 */
@Composable
fun EditProfileDialog(
    vm: AboxViewModel,
    original: StartRequest,
    onDismiss: () -> Unit,
    onDone: () -> Unit,
) {
    var source by remember { mutableStateOf(original.source) }
    var net by remember { mutableStateOf(original.net) }
    var dns by remember { mutableStateOf(original.dns) }
    var user by remember { mutableStateOf(original.user) }
    var shell by remember { mutableStateOf(original.shell) }
    var busy by remember { mutableStateOf(false) }
    var browseOpen by remember { mutableStateOf(false) }
    val unpackLines = remember { mutableStateListOf<String>() }
    val bodyScroll = rememberScrollState()
    val logScroll = rememberScrollState()
    val scope = rememberCoroutineScope()
    val unpackFailedText = stringResource(R.string.containers_unpack_failed)
    val updatedText = stringResource(R.string.containers_profile_updated)
    val saveFailedText = stringResource(R.string.containers_profile_save_failed)

    LaunchedEffect(unpackLines.size, busy) {
        logScroll.scrollTo(logScroll.maxValue)
        if (busy) bodyScroll.scrollTo(bodyScroll.maxValue)
    }

    if (browseOpen) {
        PathPickerDialog(
            vm = vm,
            startPath = source.ifEmpty { "/sdcard/Download" },
            title = stringResource(R.string.containers_pick_source),
            onDismiss = { browseOpen = false },
            onPick = { picked -> source = picked; browseOpen = false },
        )
    }

    AlertDialog(
        onDismissRequest = onDismiss,
        properties = dialogStayOpen(),
        title = { Text(stringResource(R.string.containers_edit_profile_title, original.name)) },
        text = {
            Column(
                Modifier.verticalScroll(bodyScroll),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Mono(original.name)
                Text(
                    stringResource(R.string.containers_alias_locked_note),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                SourceField(vm = vm, source = source, onPick = { browseOpen = true }, onChange = { source = it })
                OutlinedTextField(
                    value = dns,
                    onValueChange = { dns = it },
                    label = { Text(stringResource(R.string.containers_f_dns)) },
                    singleLine = true,
                )
                OutlinedTextField(
                    value = shell,
                    onValueChange = { shell = it },
                    label = { Text("shell") },
                    singleLine = true,
                )
                OutlinedTextField(
                    value = user,
                    onValueChange = { user = it },
                    label = { Text(stringResource(R.string.containers_f_user)) },
                    placeholder = { Text(stringResource(R.string.containers_f_user_ph)) },
                    singleLine = true,
                )
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Checkbox(checked = net, onCheckedChange = { net = it })
                    Text(stringResource(R.string.containers_f_net_title))
                }
                UnpackProgress(busy, unpackLines, logScroll)
            }
        },
        confirmButton = {
            Button(
                enabled = !busy && source.isNotBlank(),
                onClick = {
                    busy = true
                    unpackLines.clear()
                    scope.launch {
                        val res = saveProfile(
                            vm = vm, name = original.name, source = source, net = net,
                            dns = dns, shell = shell, user = user, shares = original.shares,
                            onLine = { line ->
                                scope.launch {
                                    if (unpackLines.size >= UNPACK_LOG_KEEP) unpackLines.removeAt(0)
                                    unpackLines.add(line)
                                }
                            },
                        )
                        busy = false
                        if (!res.ok) {
                            vm.setMessage(res.error ?: unpackFailedText)
                            return@launch
                        }
                        vm.setMessage(updatedText)
                        onDismiss()
                        onDone()
                    }
                },
            ) { Text(stringResource(R.string.containers_save_changes)) }
        },
        dismissButton = { TextButton(onClick = onDismiss) { Text(stringResource(R.string.containers_cancel)) } },
    )
}

/** 来源输入框：浏览按钮放尾部图标槽，单独占一列会把输入框挤成半宽。 */
@Composable
private fun SourceField(
    vm: AboxViewModel,
    source: String,
    onChange: (String) -> Unit,
    onPick: () -> Unit,
) {
    OutlinedTextField(
        value = source,
        onValueChange = onChange,
        label = { Text(stringResource(R.string.containers_f_source)) },
        singleLine = true,
        // 浏览走 su，能看到应用自己读不到的 /data
        trailingIcon = {
            IconButton(onClick = onPick) {
                Icon(painterResource(R.drawable.ic_folder), stringResource(R.string.containers_pick_source))
            }
        },
        modifier = Modifier.fillMaxWidth(),
    )
}
