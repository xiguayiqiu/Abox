package com.yiqiu.gycore.abox.ui.screens

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import com.yiqiu.gycore.abox.ui.components.AnimatedButton
import androidx.compose.material3.Checkbox
import androidx.compose.material3.Icon
import com.yiqiu.gycore.abox.ui.components.AnimatedIconButton
import com.yiqiu.gycore.abox.ui.components.fieldFeedback
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import com.yiqiu.gycore.abox.ui.components.AnimatedTextButton
import com.yiqiu.gycore.abox.ui.components.AnimatedSwitch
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
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.yiqiu.gycore.abox.ui.components.AnimatedOutlinedButton
import com.yiqiu.gycore.abox.fonts.StoragePerm
import com.yiqiu.gycore.abox.ui.components.Chip
import com.yiqiu.gycore.abox.ui.theme.Motion
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.core.Paths
import com.yiqiu.gycore.abox.core.SharePath
import com.yiqiu.gycore.abox.abox.StartRequest
import com.yiqiu.gycore.abox.core.Outcome
import com.yiqiu.gycore.abox.ui.AboxViewModel
import com.yiqiu.gycore.abox.ui.components.Mono
import com.yiqiu.gycore.abox.ui.components.PathPickerDialog
import com.yiqiu.gycore.abox.ui.components.PortChip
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
    openNet: Boolean,
    dns: String,
    shell: String,
    user: String,
    shares: List<String>,
    ports: String,
    init: String,
    // 编辑时的旧别名：改名是搬家，ProfileStore 要靠它把旧键删掉
    replacing: String? = null,
    onLine: (String) -> Unit,
    onPercent: (Int) -> Unit = {},
): Outcome<StartRequest> {
    val c = vm.container
    val unpacked = c.cli.unpackRootfs(source, name, onProgress = onLine, onPercent = onPercent)
    if (!unpacked.ok) return Outcome.fail(unpacked.error ?: "")
    // 顺手把 arun 装进新容器：二进制 + /etc/arun.d + /etc/abox.init.d/00-arun。
    // 这一步失败**不拦创建**——arun 只是让容器自带服务管理，装不上照样能用 abox 的
    // -x 与 exec；把它变成硬失败只会让人因为一个附属功能建不出容器。
    val rootfs = unpacked.data ?: source
    val withArun = c.installer.installArun(rootfs, session = "install")
    if (!withArun.ok) onLine("arun: " + (withArun.error ?: ""))
    val req = StartRequest(
        name = name,
        source = unpacked.data ?: source,
        net = net,
        openNet = openNet,
        shares = shares,
        dns = dns,
        shell = shell,
        user = user.trim(),
        ports = ports.trim(),
        init = init.trim(),
    )
    val saved = withContext(Dispatchers.IO) { c.profiles.save(req, replacing) }
    return if (saved.ok) Outcome.ok(req) else Outcome.fail(saved.error ?: "")
}


/** 把「8080, 3000,,abc」这类原始串里能用的端口挑出来：去重升序，坏段忽略。 */
private fun parsePortList(raw: String): List<Int> =
    raw.split(",").mapNotNull { it.trim().toIntOrNull() }.filter { it in 1..65535 }.distinct().sorted()

/**
 * 暴露端口的录入区：输入框 + 已添加的端口 chips（点 × 删）。
 *
 * 原来只有一个文本框，用户第一眼以为只能填一个端口——多端口这件事得摆在脸上。
 * 输入框支持一次粘贴 `8080,3000`：回车或「添加」都按逗号拆开逐个校验，
 * 有一个坏就整串不收并说明原因（半收半弃会让人以为端口已经生效了）。
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun PortsField(ports: List<Int>, onChange: (List<Int>) -> Unit) {
    var text by remember { mutableStateOf("") }
    var error by remember { mutableStateOf<String?>(null) }
    val badText = stringResource(R.string.containers_ports_bad)

    fun commit(raw: String) {
        val tokens = raw.split(",").map { it.trim() }.filter { it.isNotEmpty() }
        if (tokens.isEmpty()) return
        val parsed = tokens.map { token -> token.toIntOrNull() }
        if (parsed.any { port -> port == null || port !in 1..65535 }) {
            error = badText
            return
        }
        error = null
        text = ""
        onChange((ports + parsed.filterNotNull()).distinct().sorted())
    }

    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        OutlinedTextField(
            value = text,
            onValueChange = { text = it; error = null },
            label = { Text(stringResource(R.string.containers_f_ports)) },
            placeholder = { Text(stringResource(R.string.containers_ports_ph)) },
            // 只在真的填错时才占一行：静态说明属于表单外的解释，帮助页才是要去的地方
            supportingText = {
                var lastError by remember { mutableStateOf<String?>(null) }
                if (error != null) lastError = error
                AnimatedVisibility(
                    visible = error != null,
                    enter = fadeIn(Motion.transition()) + slideInVertically(Motion.transitionInt()) { -it / 3 },
                    exit = fadeOut(Motion.transition()) + slideOutVertically(Motion.transitionInt()) { -it / 3 },
                ) {
                    lastError?.let { Text(it, color = MaterialTheme.colorScheme.error) }
                }
            },
            singleLine = true,
            modifier = Modifier.fieldFeedback(),
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number, imeAction = ImeAction.Done),
            keyboardActions = KeyboardActions(onDone = { commit(text) }),
            trailingIcon = {
                AnimatedTextButton(
                    onClick = { commit(text) },
                    enabled = text.isNotBlank(),
                    contentPadding = PaddingValues(horizontal = 10.dp),
                ) { Text(stringResource(R.string.containers_ports_add)) }
            },
        )
        if (ports.isNotEmpty()) {
            FlowRow(
                horizontalArrangement = Arrangement.spacedBy(6.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                ports.forEach { port ->
                    PortChip(port, onRemove = { onChange(ports.filter { it != port }) })
                }
            }
        }
    }
}

/** 解包进度区：只在忙或已经有输出时出现，行永远滚到最下面。 */
@Composable
private fun UnpackProgress(
    busy: Boolean,
    percent: Int?,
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
        val p = percent
        if (p == null) {
            // 目录复制没有总字节数，只能给不确定进度；归档解压会给百分比。
            LinearProgressIndicator(Modifier.fillMaxWidth())
            Text(
                stringResource(R.string.containers_unpack_hint),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        } else {
            LinearProgressIndicator(progress = { p / 100f }, modifier = Modifier.fillMaxWidth())
            Text(
                stringResource(R.string.containers_unpack_percent, p),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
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
    var openNet by remember { mutableStateOf(false) }
    var dns by remember { mutableStateOf(vm.settings.value.defaultDns) }
    var shell by remember { mutableStateOf("") }
    var user by remember { mutableStateOf("") }
    var ports by remember { mutableStateOf<List<Int>>(emptyList()) }
    // 默认填 arun init：App 建容器时装的就是它，浮窗里写出来才和实际跑的一致
    var init by remember { mutableStateOf(Paths.ARUN_INIT_CMD) }
    var shares by remember { mutableStateOf<List<String>>(emptyList()) }
    var busy by remember { mutableStateOf(false) }
    var unpackPercent by remember { mutableStateOf<Int?>(null) }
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
                    modifier = Modifier.fieldFeedback(),
                )
                SourceField(vm = vm, source = source, onPick = { browseOpen = true }, onChange = { source = it })
                OutlinedTextField(
                    value = dns,
                    onValueChange = { dns = it },
                    label = { Text(stringResource(R.string.containers_f_dns)) },
                    singleLine = true,
                    modifier = Modifier.fieldFeedback(),
                )
                OutlinedTextField(
                    value = shell,
                    onValueChange = { shell = it },
                    label = { Text("shell") },
                    singleLine = true,
                    modifier = Modifier.fieldFeedback(),
                )
                OutlinedTextField(
                    value = user,
                    onValueChange = { user = it },
                    label = { Text(stringResource(R.string.containers_f_user)) },
                    placeholder = { Text(stringResource(R.string.containers_f_user_ph)) },
                    singleLine = true,
                    modifier = Modifier.fieldFeedback(),
                )
                PortsField(ports = ports, onChange = { ports = it })
                InitField(init = init, onChange = { init = it })
                SharesField(vm = vm, shares = shares, onChange = { shares = it })
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Checkbox(checked = net, onCheckedChange = { net = it })
                    Text(stringResource(R.string.containers_f_net_title))
                }
                Row(verticalAlignment = Alignment.CenterVertically) {
                    AnimatedSwitch(checked = openNet, onCheckedChange = { openNet = it }, enabled = net)
                    Text(
                        stringResource(R.string.network_open_title),
                        style = MaterialTheme.typography.bodyMedium,
                    )
                }
                UnpackProgress(busy, unpackPercent, unpackLines, logScroll)
            }
        },
        confirmButton = {
            AnimatedButton(
                enabled = !busy && name.isNotBlank() && source.isNotBlank(),
                onClick = {
                    busy = true
                    unpackPercent = null
                    unpackLines.clear()
                    scope.launch {
                        val res = saveProfile(
                            vm = vm, name = name, source = source, net = net, openNet = openNet,
                            dns = dns, shell = shell, user = user,
                            ports = ports.joinToString(","), init = init, shares = shares,
                            onLine = { line ->
                                scope.launch {
                                    if (unpackLines.size >= UNPACK_LOG_KEEP) unpackLines.removeAt(0)
                                    unpackLines.add(line)
                                }
                            },
                            onPercent = { pct ->
                                scope.launch { unpackPercent = pct }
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
        dismissButton = { AnimatedTextButton(onClick = onDismiss) { Text(stringResource(R.string.containers_cancel)) } },
    )
}

/**
 * 编辑方案：改来源、网络、DNS、shell，别名不动。
 *
 * 别名是 profiles.json 里的键，所以改名是**搬家**而不是改字段：要靠 `replacing` 让
 * ProfileStore 把旧键删掉，留着就会同时出现新旧两条。shares 表单上没有输入框也要原样带过去，
 * 否则编辑一次就抹一次用户配的共享目录。
 */
@Composable
fun EditProfileDialog(
    vm: AboxViewModel,
    original: StartRequest,
    onDismiss: () -> Unit,
    onDone: () -> Unit,
) {
    var name by remember { mutableStateOf(original.name) }
    var source by remember { mutableStateOf(original.source) }
    var net by remember { mutableStateOf(original.net) }
    var openNet by remember { mutableStateOf(original.openNet) }
    var dns by remember { mutableStateOf(original.dns) }
    var user by remember { mutableStateOf(original.user) }
    var shell by remember { mutableStateOf(original.shell) }
    var ports by remember { mutableStateOf(parsePortList(original.ports)) }
    // 老方案里这一格是空的（当时靠容器目录 00-arun 兜底）：显示成默认值，
    // 别让人对着一个空框猜「留空到底会发生什么」
    var init by remember { mutableStateOf(original.init.ifBlank { Paths.ARUN_INIT_CMD }) }
    var shares by remember { mutableStateOf(original.shares) }
    var busy by remember { mutableStateOf(false) }
    var unpackPercent by remember { mutableStateOf<Int?>(null) }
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
        title = { Text(stringResource(R.string.containers_edit_profile_title, name)) },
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
                    modifier = Modifier.fieldFeedback(),
                )
                SourceField(vm = vm, source = source, onPick = { browseOpen = true }, onChange = { source = it })
                OutlinedTextField(
                    value = dns,
                    onValueChange = { dns = it },
                    label = { Text(stringResource(R.string.containers_f_dns)) },
                    singleLine = true,
                    modifier = Modifier.fieldFeedback(),
                )
                OutlinedTextField(
                    value = shell,
                    onValueChange = { shell = it },
                    label = { Text("shell") },
                    singleLine = true,
                    modifier = Modifier.fieldFeedback(),
                )
                OutlinedTextField(
                    value = user,
                    onValueChange = { user = it },
                    label = { Text(stringResource(R.string.containers_f_user)) },
                    placeholder = { Text(stringResource(R.string.containers_f_user_ph)) },
                    singleLine = true,
                    modifier = Modifier.fieldFeedback(),
                )
                PortsField(ports = ports, onChange = { ports = it })
                InitField(init = init, onChange = { init = it })
                SharesField(vm = vm, shares = shares, onChange = { shares = it })
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Checkbox(checked = net, onCheckedChange = { net = it })
                    Text(stringResource(R.string.containers_f_net_title))
                }
                Row(verticalAlignment = Alignment.CenterVertically) {
                    AnimatedSwitch(checked = openNet, onCheckedChange = { openNet = it }, enabled = net)
                    Text(
                        stringResource(R.string.network_open_title),
                        style = MaterialTheme.typography.bodyMedium,
                    )
                }
                UnpackProgress(busy, unpackPercent, unpackLines, logScroll)
            }
        },
        confirmButton = {
            AnimatedButton(
                enabled = !busy && name.isNotBlank() && source.isNotBlank(),
                onClick = {
                    busy = true
                    unpackPercent = null
                    unpackLines.clear()
                    scope.launch {
                        val res = saveProfile(
                            vm = vm, name = name.trim(), source = source, net = net, openNet = openNet,
                            dns = dns, shell = shell, user = user,
                            ports = ports.joinToString(","), init = init, shares = shares,
                            replacing = original.name,
                            onLine = { line ->
                                scope.launch {
                                    if (unpackLines.size >= UNPACK_LOG_KEEP) unpackLines.removeAt(0)
                                    unpackLines.add(line)
                                }
                            },
                            onPercent = { pct ->
                                scope.launch { unpackPercent = pct }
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
        dismissButton = { AnimatedTextButton(onClick = onDismiss) { Text(stringResource(R.string.containers_cancel)) } },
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
            AnimatedIconButton(onClick = onPick) {
                Icon(painterResource(R.drawable.ic_folder), stringResource(R.string.containers_pick_source))
            }
        },
        modifier = Modifier.fillMaxWidth().fieldFeedback(),
    )
}

/**
 * 自启命令的录入区：一个多行框，一行一条，顺序就是容器里的执行顺序。
 *
 * 浮窗里不放解释文字——规则（留空表示改用容器自带的 /etc/abox.init.d、起一次不管重启）
 * 统一收在帮助页的「如何管理容器里的程序」里，表单只负责填。
 */
@Composable
private fun InitField(init: String, onChange: (String) -> Unit) {
    OutlinedTextField(
        value = init,
        onValueChange = onChange,
        label = { Text(stringResource(R.string.containers_f_init)) },
        placeholder = { Text(stringResource(R.string.containers_f_init_ph)) },
        minLines = 2,
        maxLines = 6,
        modifier = Modifier.fillMaxWidth().fieldFeedback(),
    )
}

/**
 * Android 共享目录（abox `-s`）：把 /storage/emulated/0 下的某个目录 bind 进容器。
 *
 * 只收这个根下面的目录：共享 /data 等于把系统数据递给容器，而容器里是 root；
 * `/sdcard` 只是同一个位置的软链接，进来先归一化，免得同一个目录以两种写法加两遍。
 * 支持 `宿主路径` 或 `宿主路径:容器路径` 两种写法，与 `abox -s` 完全一致。
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun SharesField(
    vm: AboxViewModel,
    shares: List<String>,
    onChange: (List<String>) -> Unit,
) {
    val context = LocalContext.current
    var text by remember { mutableStateOf("") }
    var error by remember { mutableStateOf<String?>(null) }
    // 成功也要在同一个位置给话：chip 排在下面，浮窗一滚就看不见，
    // 用户只会认为「选了但没反应」（这条是被截图验出来的）
    var added by remember { mutableStateOf<String?>(null) }
    var pickOpen by remember { mutableStateOf(false) }
    val badPrefix = stringResource(R.string.containers_shares_bad_prefix)
    val badGuest = stringResource(R.string.containers_shares_bad_guest)
    val dupText = stringResource(R.string.containers_shares_dup)
    val noDirText = stringResource(R.string.containers_shares_no_dir)
    val rootText = stringResource(R.string.containers_shares_root_itself)
    val addedText = stringResource(R.string.containers_shares_added)
    val guestTakenText = stringResource(R.string.containers_shares_guest_taken)

    fun commit(raw: String) {
        val (v, reason) = SharePath.make(raw, shares, StoragePerm.hasAccess(context))
        error = when (reason) {
            SharePath.Reason.OK -> null
            SharePath.Reason.BAD_HOST -> badPrefix.format(Paths.SHARABLE_ROOT, v)
            SharePath.Reason.ROOT_ITSELF -> rootText
            SharePath.Reason.NO_DIR -> noDirText.format(v)
            SharePath.Reason.BAD_GUEST -> badGuest.format(v.substringAfter(':'))
            SharePath.Reason.DUPLICATE -> dupText.format(v)
            SharePath.Reason.GUEST_TAKEN -> guestTakenText.format(v.substringAfter(':'))
        }
        if (reason != SharePath.Reason.OK) return
        text = ""
        added = addedText.format(v)
        onChange(shares + v)
    }

    if (pickOpen) {
        PathPickerDialog(
            vm = vm,
            startPath = Paths.SHARABLE_ROOT,
            title = stringResource(R.string.containers_shares_pick),
            // 直接进 /storage/emulated/0，而不是停在它的父目录里让人看见一个「0」
            startInside = true,
            onDismiss = { pickOpen = false },
            onPick = { picked -> pickOpen = false; commit(picked) },
        )
    }

    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        OutlinedTextField(
            value = text,
            onValueChange = { text = it; error = null; added = null },
            label = { Text(stringResource(R.string.containers_f_shares)) },
            placeholder = { Text(stringResource(R.string.containers_shares_ph)) },
            supportingText = {
                // 错误红字优先；没有错误时把「已添加：完整路径」写在同一行位置
                var lastMsg by remember { mutableStateOf<String?>(null) }
                var lastErr by remember { mutableStateOf(false) }
                val msg = error ?: added
                if (msg != null) {
                    lastMsg = msg
                    lastErr = error != null
                }
                AnimatedVisibility(
                    visible = msg != null,
                    enter = fadeIn(Motion.transition()) + slideInVertically(Motion.transitionInt()) { -it / 3 },
                    exit = fadeOut(Motion.transition()) + slideOutVertically(Motion.transitionInt()) { -it / 3 },
                ) {
                    lastMsg?.let {
                        Text(
                            it,
                            color = if (lastErr) MaterialTheme.colorScheme.error
                            else MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                }
            },
            singleLine = true,
            modifier = Modifier.fillMaxWidth().fieldFeedback(),
            trailingIcon = {
                AnimatedTextButton(onClick = { pickOpen = true }) {
                    Text(stringResource(R.string.containers_shares_pick_btn))
                }
            },
        )
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            AnimatedOutlinedButton(
                onClick = { commit(text) },
                enabled = text.isNotBlank(),
            ) { Text(stringResource(R.string.containers_shares_add)) }
        }
        if (shares.isNotEmpty()) {
            FlowRow(
                horizontalArrangement = Arrangement.spacedBy(6.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                shares.forEach { spec ->
                    Chip(shareLabel(spec), onRemove = { onChange(shares.filter { it != spec }) })
                }
            }
        }
    }
}

/**
 * chip 上写完整宿主路径。
 *
 * 先前只写最后一段（`Abox`），选完目录的人看不到自己到底选了哪儿，只能再打开一次确认——
 * 共享错了目录是把整个目录递进容器，值得占一行写清楚。容器内路径与宿主不同才追加 `→ 容器路径`。
 */
private fun shareLabel(spec: String): String {
    val host = spec.substringBefore(':').trimEnd('/')
    val guest = spec.substringAfter(':', "")
    return if (guest.isEmpty() || guest == host) host else "$host → $guest"
}
