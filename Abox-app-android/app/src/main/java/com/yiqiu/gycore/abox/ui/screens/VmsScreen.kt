package com.yiqiu.gycore.abox.ui.screens

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import com.yiqiu.gycore.abox.ui.components.AnimatedButton
import androidx.compose.material3.FloatingActionButton
import androidx.compose.material3.Icon
import com.yiqiu.gycore.abox.ui.components.AnimatedIconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import com.yiqiu.gycore.abox.ui.components.ExpressiveDivider
import com.yiqiu.gycore.abox.ui.components.ExpressiveOptionChip
import com.yiqiu.gycore.abox.ui.components.ExpressiveSwitchRow
import com.yiqiu.gycore.abox.ui.components.AnimatedTextButton
import com.yiqiu.gycore.abox.ui.components.fieldFeedback
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.abox.VmEditRequest
import com.yiqiu.gycore.abox.abox.VmPort
import com.yiqiu.gycore.abox.abox.VmRow
import com.yiqiu.gycore.abox.abox.VmStartRequest
import com.yiqiu.gycore.abox.abox.VmStatus
import com.yiqiu.gycore.abox.core.LanAddress
import com.yiqiu.gycore.abox.core.Paths
import com.yiqiu.gycore.abox.ui.AboxViewModel
import com.yiqiu.gycore.abox.ui.AdaptivePage
import com.yiqiu.gycore.abox.ui.components.MCard
import com.yiqiu.gycore.abox.ui.components.Mono
import com.yiqiu.gycore.abox.ui.components.PathPickerDialog
import com.yiqiu.gycore.abox.ui.components.StatusChip
import com.yiqiu.gycore.abox.ui.components.Tone
import com.yiqiu.gycore.abox.ui.components.dialogStayOpen
import kotlinx.coroutines.launch

/**
 * 虚拟机页：运行时状态 + 虚拟机列表 + 新建/启停/控制台。
 *
 * 能力全在 abox 二进制里（`abox vm …`），这里只负责拼命令、解 JSON、渲染；
 * 运行中/已停止的判定也以 abox 的 `state` 为准，不在 Kotlin 里另算一套。
 */
@OptIn(ExperimentalLayoutApi::class, ExperimentalMaterial3Api::class)
@Composable
fun VmsScreen(vm: AboxViewModel, modifier: Modifier = Modifier) {
    val rows by vm.vms.collectAsState()
    val listError by vm.vmListError.collectAsState()
    val loading by vm.vmLoading.collectAsState()
    val busy by vm.vmBusy.collectAsState()
    val scope = rememberCoroutineScope()

    var showAll by remember { mutableStateOf(true) }
    var refreshing by remember { mutableStateOf(false) }
    var createOpen by remember { mutableStateOf(false) }
    var details by remember { mutableStateOf<VmRow?>(null) }
    var editing by remember { mutableStateOf<VmRow?>(null) }
    var deleting by remember { mutableStateOf<VmRow?>(null) }
    var diskOpen by remember { mutableStateOf(false) }
    var importOpen by remember { mutableStateOf(false) }

    LaunchedEffect(Unit) {
        vm.refreshVms(showAll)
    }
    LaunchedEffect(showAll) { vm.refreshVms(showAll) }

    AdaptivePage(modifier, maxWidth = 1120.dp) {
        Box(Modifier.fillMaxSize()) {
        Column(
            Modifier.fillMaxSize().padding(com.yiqiu.gycore.abox.ui.adaptivePagePadding()),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(horizontalArrangement = Arrangement.spacedBy(4.dp), verticalAlignment = Alignment.CenterVertically) {
                TabLink(stringResource(R.string.vm_tab_all), selected = showAll) { showAll = true }
                TabLink(stringResource(R.string.vm_tab_running), selected = !showAll) { showAll = false }
                Spacer(Modifier.weight(1f))
                AnimatedIconButton(onClick = { diskOpen = true }) {
                    Icon(painterResource(R.drawable.ic_disk), contentDescription = stringResource(R.string.vm_disk))
                }
                AnimatedIconButton(onClick = { importOpen = true }) {
                    Icon(painterResource(R.drawable.ic_import), contentDescription = stringResource(R.string.vm_import))
                }
                AnimatedIconButton(onClick = {
                    scope.launch {
                        vm.refreshVms(showAll)
                    }
                }) {
                    Icon(Icons.Filled.Refresh, contentDescription = stringResource(R.string.vm_refresh))
                }
            }

            if (loading && rows.isEmpty()) {
                LinearProgressIndicator(Modifier.fillMaxWidth())
            }

            if (listError.isNotEmpty()) {
                Text(
                    listError,
                    color = MaterialTheme.colorScheme.error,
                    style = MaterialTheme.typography.bodySmall,
                )
            }

            PullToRefreshBox(
                isRefreshing = refreshing,
                onRefresh = {
                    scope.launch {
                        refreshing = true
                        try {
                            vm.refreshVms(showAll)
                        } finally {
                            refreshing = false
                        }
                    }
                },
                modifier = Modifier.weight(1f).fillMaxWidth(),
            ) {
            if (rows.isEmpty() && !loading) {
                Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState())) {
                    MCard(title = stringResource(R.string.vm_empty_title)) {}
                }
            } else {
                LazyVerticalGrid(
                    columns = GridCells.Adaptive(minSize = 270.dp),
                    modifier = Modifier.fillMaxSize(),
                    contentPadding = androidx.compose.foundation.layout.PaddingValues(bottom = 88.dp),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    items(rows, key = { it.name }) { row ->
                        VmCard(
                            vm = vm,
                            row = row,
                            busy = busy.isNotEmpty(),
                            onStop = {
                                scope.launch {
                                    val r = vm.stopVm(row.name, force = row.state != "running")
                                    if (!r.ok) vm.setMessage(r.error ?: "")
                                    vm.refreshVms(showAll)
                                }
                            },
                            onStart = {
                                scope.launch {
                                    val r = vm.startVm(
                                        VmStartRequest(
                                            name = row.name,
                                            image = row.image,
                                            iso = row.iso,
                                            arch = row.arch.ifEmpty { "auto" },
                                            memMB = row.memMB,
                                            cpus = row.cpus,
                                            ports = row.ports,
                                            lan = row.lan,
                                            vnc = row.vnc,
                                            machine = row.machine.ifEmpty { "auto" },
                                            nic = row.nic.ifEmpty { "auto" },
                                            sound = row.sound.ifEmpty { "none" },
                                            share = row.share,
                                            tablet = row.tablet,
                                        ),
                                    )
                                    if (!r.ok) vm.setMessage(r.error ?: "")
                                    vm.refreshVms(showAll)
                                }
                            },
                            onConsole = { vm.openVmConsole(row.name) },
                            onDetails = { details = row },
                            onEdit = { editing = row },
                            onDelete = { deleting = row },
                        )
                    }
                }
            }
            }
        }

        FloatingActionButton(
            onClick = { createOpen = true },
            modifier = Modifier.align(Alignment.BottomEnd).padding(16.dp),
        ) {
            Icon(Icons.Filled.Add, contentDescription = stringResource(R.string.vm_create))
        }
        }
    }

    if (createOpen) {
        CreateVmDialog(
            vm = vm,
            onDismiss = { createOpen = false },
            onDone = {
                createOpen = false
                // 只建方案不启动：切到「已停止」让新建的条目立刻可见
                showAll = true
                scope.launch { vm.refreshVms(true) }
            },
        )
    }

    details?.let { row ->
        DetailsDialog(vm = vm, row = row, onDismiss = { details = null })
    }

    editing?.let { row ->
        EditVmDialog(
            vm = vm,
            row = row,
            onDismiss = { editing = null },
            onDone = {
                editing = null
                scope.launch { vm.refreshVms(showAll) }
            },
        )
    }

    if (diskOpen) {
        DiskToolsDialog(vm = vm, onDismiss = { diskOpen = false })
    }

    if (importOpen) {
        ImportVmDialog(
            vm = vm,
            onDismiss = { importOpen = false },
            onDone = {
                importOpen = false
                // 导入即注册一个已停止的方案：切到「全部」让新条目立刻可见
                showAll = true
                scope.launch { vm.refreshVms(true) }
            },
        )
    }

    deleting?.let { row ->
        // 与容器删除同一套取舍：彻底删除（连镜像）还是只删登记；
        // 镜像删除只允许 abox 管理目录，且被别的虚拟机登记使用时禁用。
        val holder = rows.firstOrNull { it.name != row.name && it.image == row.image }
        val underManaged = row.image.startsWith(Paths.IMAGES_ROOT + "/") ||
            row.image.startsWith(Paths.HOME + "/images/")
        val canDeleteImage = holder == null && underManaged && busy.isEmpty()
        AlertDialog(
            onDismissRequest = { deleting = null },
            properties = dialogStayOpen(),
            title = { Text(stringResource(R.string.vm_delete_title, row.name)) },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    Mono(row.image)
                    if (holder != null) {
                        Text(
                            stringResource(R.string.vm_delete_in_use, holder.name),
                            color = MaterialTheme.colorScheme.error,
                            style = MaterialTheme.typography.bodySmall,
                        )
                    } else if (!underManaged) {
                        Text(
                            stringResource(R.string.vm_delete_outside),
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            style = MaterialTheme.typography.bodySmall,
                        )
                    }
                }
            },
            confirmButton = {
                Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    AnimatedTextButton(
                        onClick = {
                            deleting = null
                            scope.launch {
                                val r = vm.stopVm(row.name, force = true, forget = true, deleteImage = true)
                                if (!r.ok) vm.setMessage(r.error ?: "")
                                vm.refreshVms(showAll)
                            }
                        },
                        enabled = canDeleteImage,
                        modifier = Modifier.fillMaxWidth(),
                    ) { Text(stringResource(R.string.vm_delete_full)) }
                    AnimatedTextButton(
                        onClick = {
                            deleting = null
                            scope.launch {
                                val r = vm.stopVm(row.name, force = true, forget = true)
                                if (!r.ok) vm.setMessage(r.error ?: "")
                                vm.refreshVms(showAll)
                            }
                        },
                        enabled = busy.isEmpty(),
                        modifier = Modifier.fillMaxWidth(),
                    ) { Text(stringResource(R.string.vm_delete_record)) }
                    AnimatedTextButton(
                        onClick = { deleting = null },
                        modifier = Modifier.fillMaxWidth(),
                    ) { Text(stringResource(R.string.vm_cancel)) }
                }
            },
        )
    }
}

/** 一台虚拟机：状态、镜像、资源、端口映射与四个动作。 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun VmCard(
    vm: AboxViewModel,
    row: VmRow,
    busy: Boolean,
    onStart: () -> Unit,
    onStop: () -> Unit,
    onConsole: () -> Unit,
    onDetails: () -> Unit,
    onEdit: () -> Unit,
    onDelete: () -> Unit,
) {
    MCard {
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
            Text(row.name, style = MaterialTheme.typography.titleMedium)
            StatusChip(stateLabel(row.state), toneFor(row.state))
        }
        Mono(row.image)
        if (row.iso.isNotEmpty()) {
            Text(
                stringResource(R.string.vm_iso_label, row.iso),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        Text(
            stringResource(R.string.vm_res_label, row.memMB, row.cpus) + " · " +
                if (row.accel == "kvm") stringResource(R.string.vm_accel_kvm) else stringResource(R.string.vm_accel_tcg),
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        val machineLabel = row.machine.ifEmpty { if (row.arch == "aarch64") "virt" else "q35" }
        val nicLabel = row.nic.ifEmpty { "virtio" }
        val devParts = buildList {
            add(machineLabel)
            add(nicLabel)
            if (row.sound.isNotEmpty() && row.sound != "none") add(row.sound)
            if (row.tablet || row.vnc) add(stringResource(R.string.vm_field_tablet))
        }
        Text(
            devParts.joinToString(" · "),
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        if (row.share.isNotEmpty()) {
            Text(
                stringResource(R.string.vm_share_label, row.share, "hostshare"),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        if (row.ports.isNotEmpty()) {
            Text(
                stringResource(R.string.vm_ports_label, row.ports.joinToString(", ") { "${it.host}->${it.guest}/${it.proto}" }),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            val lanIp = remember(row.lan) { if (row.lan) LanAddress.get() else "" }
            if (row.lan && lanIp.isNotEmpty()) {
                Mono(row.ports.joinToString("  ") { "$lanIp:${it.host}" })
            }
        }
        if (row.vnc) {
            // VNC 直接绑 0.0.0.0（局域网全局可访问）：卡片上显示本机 IP:端口，
            // 外部任意 VNC 客户端都能连。功能还在测试阶段，标注测试徽章。
            val lanIp = remember { LanAddress.get() }
            if (lanIp.isNotEmpty() && row.vncPort > 0) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    Mono("$lanIp:${row.vncPort}")
                    StatusChip(stringResource(R.string.vm_beta_label), Tone.STALE)
                }
            }
        }
        if (row.lastError.isNotEmpty()) {
            Text(
                stringResource(R.string.vm_last_error, row.lastError),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.error,
            )
        }
        FlowRow(
            modifier = Modifier.padding(top = 8.dp),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            if (row.state == "running") {
                AnimatedButton(onClick = onStop, enabled = !busy) { Text(stringResource(R.string.vm_stop)) }
            } else {
                AnimatedTextButton(onClick = onStart, enabled = !busy) { Text(stringResource(R.string.vm_start)) }
            }
            AnimatedTextButton(onClick = onConsole, enabled = !busy && row.state == "running") {
                Text(stringResource(R.string.vm_console))
            }
            AnimatedTextButton(onClick = onDetails) { Text(stringResource(R.string.vm_details)) }
            AnimatedTextButton(onClick = onEdit, enabled = !busy) { Text(stringResource(R.string.vm_edit)) }
            AnimatedTextButton(onClick = onDelete, enabled = !busy) { Text(stringResource(R.string.vm_delete)) }
        }
    }
}

/** 虚拟机详情：meta + QMP 问到的客户机状态。 */
@Composable
private fun DetailsDialog(vm: AboxViewModel, row: VmRow, onDismiss: () -> Unit) {
    var status by remember(row.name) { mutableStateOf<VmStatus?>(null) }
    var error by remember(row.name) { mutableStateOf("") }
    LaunchedEffect(row.name) {
        val res = vm.vmStatus(row.name)
        status = res.data
        if (res.data == null) error = res.error ?: ""
    }
    AlertDialog(
        onDismissRequest = onDismiss,
        properties = dialogStayOpen(),
        title = { Text(stringResource(R.string.vm_details_title, row.name)) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(6.dp), modifier = Modifier.verticalScroll(rememberScrollState())) {
                val meta = status?.meta ?: row
                Text(meta.name + " · " + stateLabel(status?.state ?: meta.state), style = MaterialTheme.typography.titleSmall)
                Mono(meta.image)
                if (meta.iso.isNotEmpty()) {
                    Text(stringResource(R.string.vm_iso_label, meta.iso), style = MaterialTheme.typography.bodySmall)
                }
                Text("${meta.arch} / ${meta.accel} · ${meta.memMB} MB · ${meta.cpus} vCPU", style = MaterialTheme.typography.bodySmall)
                val md = meta.machine.ifEmpty { if (meta.arch == "aarch64") "virt" else "q35" }
                val nicModel = meta.nic.ifEmpty { "virtio" }
                val soundModel = meta.sound.ifEmpty { "none" }
                Text(
                    "${stringResource(R.string.vm_field_machine)} $md · " +
                        "${stringResource(R.string.vm_field_nic)} $nicModel · " +
                        "${stringResource(R.string.vm_field_sound)} $soundModel",
                    style = MaterialTheme.typography.bodySmall,
                )
                if (meta.share.isNotEmpty()) {
                    Text(stringResource(R.string.vm_share_label, meta.share, "hostshare"), style = MaterialTheme.typography.bodySmall)
                }
                if (meta.ports.isNotEmpty()) {
                    Mono(meta.ports.joinToString("\n") { "${it.host} -> ${it.guest}/${it.proto}" })
                }
                if (!status?.guestStatus.isNullOrEmpty()) {
                    Text(stringResource(R.string.vm_guest_status, status!!.guestStatus), style = MaterialTheme.typography.bodySmall)
                }
                if (error.isNotEmpty()) {
                    Text(error, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall)
                }
            }
        },
        confirmButton = {
            AnimatedTextButton(onClick = onDismiss) { Text(stringResource(R.string.vm_close)) }
        },
    )
}

/**
 * 新建虚拟机表单：别名、镜像、root 密码、资源、架构、端口映射与局域网开关。
 *
 * 用全宽 Dialog 而不是 AlertDialog：AlertDialog 的 text 槽在小屏上放不下这么多字段，
 * 内容会被截断（真机上「架构」下面直接看不到）。这里表单自己占满高度、中间滚动、
 * 底部按钮固定，键盘弹出时用 imePadding 让出一块。
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun CreateVmDialog(vm: AboxViewModel, onDismiss: () -> Unit, onDone: () -> Unit) {
    val scope = rememberCoroutineScope()
    var name by remember { mutableStateOf("") }
    var diskSize by remember { mutableStateOf("8G") }
    var iso by remember { mutableStateOf("") }
    var password by remember { mutableStateOf("") }
    var mem by remember { mutableStateOf("1024") }
    var cpus by remember { mutableStateOf("2") }
    var arch by remember { mutableStateOf("auto") }
    var machine by remember { mutableStateOf("auto") }
    var nic by remember { mutableStateOf("auto") }
    var sound by remember { mutableStateOf("none") }
    var share by remember { mutableStateOf("") }
    var tablet by remember { mutableStateOf(true) }
    var portsText by remember { mutableStateOf("") }
    var lan by remember { mutableStateOf(false) }
    var vnc by remember { mutableStateOf(false) }
    var isoPickerOpen by remember { mutableStateOf(false) }
    var sharePickerOpen by remember { mutableStateOf(false) }
    var starting by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf("") }
    val portRangeText = stringResource(R.string.vm_port_range)
    val portDuplicateText = stringResource(R.string.vm_port_duplicate)
    val portProtoText = stringResource(R.string.vm_port_proto)
    val resourceInvalidText = stringResource(R.string.vm_resource_invalid)

    // 安装 ISO 要看得见 boot menu 与安装器画面。
    LaunchedEffect(iso) {
        if (iso.isNotBlank()) vnc = true
    }
    LaunchedEffect(arch) {
        if (arch == "aarch64" && machine != "auto" && machine != "virt") machine = "auto"
        if (arch == "x86_64" && machine == "virt") machine = "auto"
    }

    Dialog(
        onDismissRequest = { if (!starting) onDismiss() },
        properties = DialogProperties(
            dismissOnClickOutside = false,
            dismissOnBackPress = true,
            usePlatformDefaultWidth = false,
        ),
    ) {
        Surface(
            modifier = Modifier
                .fillMaxWidth(0.94f)
                .fillMaxHeight(0.92f)
                .imePadding(),
            shape = MaterialTheme.shapes.extraLarge,
            tonalElevation = 6.dp,
        ) {
            Column(
                Modifier.fillMaxSize().padding(20.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Text(stringResource(R.string.vm_create), style = MaterialTheme.typography.titleLarge)
                Column(
                    Modifier.weight(1f).verticalScroll(rememberScrollState()),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    OutlinedTextField(
                        value = name,
                        onValueChange = { name = it },
                        label = { Text(stringResource(R.string.vm_field_name)) },
                        singleLine = true,
                        enabled = !starting,
                        modifier = Modifier.fillMaxWidth().fieldFeedback(),
                    )
                    OutlinedTextField(
                        value = diskSize,
                        onValueChange = { diskSize = it },
                        label = { Text(stringResource(R.string.vm_field_disk_size)) },
                        placeholder = { Text(stringResource(R.string.vm_disk_size_hint)) },
                        singleLine = true,
                        enabled = !starting,
                        modifier = Modifier.fillMaxWidth().fieldFeedback(),
                    )
                    OutlinedTextField(
                        value = iso,
                        onValueChange = { iso = it },
                        label = { Text(stringResource(R.string.vm_field_iso)) },
                        singleLine = true,
                        enabled = !starting,
                        modifier = Modifier.fillMaxWidth().fieldFeedback(),
                    )
                    AnimatedTextButton(onClick = { isoPickerOpen = true }, enabled = !starting) {
                        Text(stringResource(R.string.vm_pick_image))
                    }
                    OutlinedTextField(
                        value = password,
                        onValueChange = { password = it },
                        label = { Text(stringResource(R.string.vm_field_root_password)) },
                        singleLine = true,
                        enabled = !starting,
                        visualTransformation = PasswordVisualTransformation(),
                        modifier = Modifier.fillMaxWidth().fieldFeedback(),
                    )
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        OutlinedTextField(
                            value = mem,
                            onValueChange = { mem = it.filter { c -> c.isDigit() } },
                            label = { Text(stringResource(R.string.vm_field_mem)) },
                            singleLine = true,
                            enabled = !starting,
                            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                            modifier = Modifier.weight(1f).fieldFeedback(),
                        )
                        OutlinedTextField(
                            value = cpus,
                            onValueChange = { cpus = it.filter { c -> c.isDigit() } },
                            label = { Text(stringResource(R.string.vm_field_cpu)) },
                            singleLine = true,
                            enabled = !starting,
                            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                            modifier = Modifier.weight(1f).fieldFeedback(),
                        )
                    }
                    Text(stringResource(R.string.vm_field_arch), style = MaterialTheme.typography.labelLarge)
                    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        listOf("auto", "x86_64", "aarch64").forEach { a ->
                            TabLink(
                                if (a == "auto") stringResource(R.string.vm_arch_auto) else a,
                                selected = arch == a,
                            ) { arch = a }
                        }
                    }
                    Text(stringResource(R.string.vm_field_machine), style = MaterialTheme.typography.labelLarge)
                    FlowRow(
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                        verticalArrangement = Arrangement.spacedBy(4.dp),
                    ) {
                        val machineChoices = when (arch) {
                            "x86_64" -> listOf("auto", "q35", "pc")
                            "aarch64" -> listOf("auto", "virt")
                            else -> listOf("auto", "q35", "pc", "virt")
                        }
                        machineChoices.forEach { v ->
                            TabLink(
                                when (v) {
                                    "auto" -> stringResource(R.string.vm_arch_auto)
                                    "pc" -> "i440fx"
                                    else -> v
                                },
                                machine == v,
                            ) { machine = v }
                        }
                    }
                    Text(stringResource(R.string.vm_field_nic), style = MaterialTheme.typography.labelLarge)
                    FlowRow(
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                        verticalArrangement = Arrangement.spacedBy(4.dp),
                    ) {
                        TabLink(stringResource(R.string.vm_arch_auto), nic == "auto") { nic = "auto" }
                        TabLink("virtio", nic == "virtio") { nic = "virtio" }
                        TabLink("e1000", nic == "e1000") { nic = "e1000" }
                        TabLink("e1000e", nic == "e1000e") { nic = "e1000e" }
                        TabLink("rtl8139", nic == "rtl8139") { nic = "rtl8139" }
                        TabLink(stringResource(R.string.vm_none), nic == "none") { nic = "none" }
                    }
                    Text(stringResource(R.string.vm_field_sound), style = MaterialTheme.typography.labelLarge)
                    FlowRow(
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                        verticalArrangement = Arrangement.spacedBy(4.dp),
                    ) {
                        TabLink(stringResource(R.string.vm_none), sound == "none") { sound = "none" }
                        TabLink("HDA", sound == "hda") { sound = "hda" }
                        TabLink("AC97", sound == "ac97") { sound = "ac97" }
                        TabLink("virtio", sound == "virtio") { sound = "virtio" }
                    }
                    OutlinedTextField(
                        value = share,
                        onValueChange = { share = it },
                        label = { Text(stringResource(R.string.vm_field_share)) },
                        singleLine = true,
                        enabled = !starting,
                        modifier = Modifier.fillMaxWidth().fieldFeedback(),
                    )
                    AnimatedTextButton(onClick = { sharePickerOpen = true }, enabled = !starting) {
                        Text(stringResource(R.string.vm_pick_dir))
                    }
                    ExpressiveSwitchRow(
                        title = stringResource(R.string.vm_field_tablet),
                        checked = tablet,
                        onCheckedChange = { tablet = it },
                        enabled = !starting,
                    )
                    OutlinedTextField(
                        value = portsText,
                        onValueChange = { portsText = it },
                        label = { Text(stringResource(R.string.vm_field_ports)) },
                        minLines = 2,
                        maxLines = 4,
                        enabled = !starting,
                        modifier = Modifier.fillMaxWidth().fieldFeedback(),
                    )
                    ExpressiveSwitchRow(
                        title = stringResource(R.string.vm_lan_switch),
                        checked = lan,
                        onCheckedChange = { lan = it },
                        enabled = !starting,
                    )
                    ExpressiveDivider()
                    ExpressiveSwitchRow(
                        title = stringResource(R.string.vm_vnc_switch),
                        checked = vnc,
                        onCheckedChange = { vnc = it },
                        enabled = !starting,
                        trailing = { StatusChip(stringResource(R.string.vm_beta_label), Tone.STALE) },
                    )
                    if (error.isNotEmpty()) {
                        Text(error, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall)
                    }
                }
                Row(
                    Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.End,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    AnimatedTextButton(onClick = onDismiss, enabled = !starting) {
                        Text(stringResource(R.string.vm_cancel))
                    }
                    AnimatedButton(
                        enabled = !starting,
                        onClick = {
                            error = ""
                            val ports = parsePorts(portsText)
                            when (ports.error) {
                                PortError.FORMAT -> { error = "bad line: ${ports.badLine}"; return@AnimatedButton }
                                PortError.RANGE -> { error = portRangeText; return@AnimatedButton }
                                PortError.DUPLICATE -> { error = portDuplicateText; return@AnimatedButton }
                                PortError.PROTO -> { error = portProtoText; return@AnimatedButton }
                                null -> Unit
                            }
                            val memMB = mem.toIntOrNull() ?: 0
                            val cpuCount = cpus.toIntOrNull() ?: 0
                            if (memMB < 1 || cpuCount < 1) {
                                error = resourceInvalidText
                                return@AnimatedButton
                            }
                            starting = true
                            scope.launch {
                                val res = vm.container.cli.vmCreate(
                                    VmStartRequest(
                                        name = name.trim(),
                                        image = "",
                                        iso = iso.trim(),
                                        diskSize = diskSize.trim(),
                                        arch = arch,
                                        memMB = memMB,
                                        cpus = cpuCount,
                                        ports = ports.ports,
                                        lan = lan,
                                        vnc = vnc,
                                        machine = machine,
                                        nic = nic,
                                        sound = sound,
                                        share = share.trim(),
                                        tablet = tablet,
                                        rootPassword = password,
                                    ),
                                )
                                starting = false
                                if (res.ok) onDone() else error = res.error ?: ""
                            }
                        },
                    ) { Text(stringResource(if (starting) R.string.vm_creating else R.string.vm_create_btn)) }
                }
            }
        }
    }

    if (isoPickerOpen) {
        PathPickerDialog(
            vm = vm,
            startPath = iso,
            title = stringResource(R.string.vm_field_iso),
            onDismiss = { isoPickerOpen = false },
            onPick = {
                iso = it
                isoPickerOpen = false
            },
        )
    }

    if (sharePickerOpen) {
        PathPickerDialog(
            vm = vm,
            startPath = share,
            title = stringResource(R.string.vm_field_share),
            startInside = true,
            onDismiss = { sharePickerOpen = false },
            onPick = {
                share = it
                sharePickerOpen = false
            },
        )
    }
}

private enum class PortError { FORMAT, RANGE, DUPLICATE, PROTO }

private class ParsedPorts(
    val ports: List<VmPort>,
    val error: PortError? = null,
    val badLine: String = "",
)

/**
 * 与 `abox vm start -p` 的取值同一套写法：宿主:客户机[:tcp|udp]。
 * 坏行在提交前就指出来——报错停在表单上比停在半页 QEMU 日志里好查。
 */
private fun parsePorts(text: String): ParsedPorts {
    val out = mutableListOf<VmPort>()
    val seen = mutableSetOf<Int>()
    for (raw in text.lines()) {
        val line = raw.trim()
        if (line.isEmpty()) continue
        val parts = line.split(":")
        if (parts.size !in 2..3) return ParsedPorts(emptyList(), PortError.FORMAT, line)
        val host = parts[0].trim().toIntOrNull() ?: return ParsedPorts(emptyList(), PortError.FORMAT, line)
        val guest = parts[1].trim().toIntOrNull() ?: return ParsedPorts(emptyList(), PortError.FORMAT, line)
        if (host !in 1..65535 || guest !in 1..65535) return ParsedPorts(emptyList(), PortError.RANGE)
        if (!seen.add(host)) return ParsedPorts(emptyList(), PortError.DUPLICATE)
        val proto = if (parts.size == 3 && parts[2].isNotBlank()) parts[2].trim().lowercase() else "tcp"
        if (proto != "tcp" && proto != "udp") return ParsedPorts(emptyList(), PortError.PROTO)
        out.add(VmPort(host = host, guest = guest, proto = proto))
    }
    return ParsedPorts(out)
}

@Composable
private fun TabLink(label: String, selected: Boolean, enabled: Boolean = true, onClick: () -> Unit) {
    ExpressiveOptionChip(
        label = label,
        selected = selected,
        onClick = onClick,
        enabled = enabled,
    )
}

@Composable
private fun stateLabel(state: String): String = when (state) {
    "running" -> stringResource(R.string.vm_state_running)
    "stale" -> stringResource(R.string.vm_state_stale)
    else -> stringResource(R.string.vm_state_stopped)
}

private fun toneFor(state: String): Tone = when (state) {
    "running" -> Tone.RUNNING
    "stale" -> Tone.STALE
    else -> Tone.STOPPED
}

/** 编辑虚拟机：只提交改动的字段；运行中的改动由 abox 提示下次启动生效。 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun EditVmDialog(vm: AboxViewModel, row: VmRow, onDismiss: () -> Unit, onDone: () -> Unit) {
    val scope = rememberCoroutineScope()
    var mem by remember { mutableStateOf(row.memMB.toString()) }
    var cpus by remember { mutableStateOf(row.cpus.toString()) }
    var arch by remember { mutableStateOf(row.arch.ifEmpty { "auto" }) }
    var image by remember { mutableStateOf(row.image) }
    var iso by remember { mutableStateOf(row.iso) }
    var machine by remember { mutableStateOf(row.machine.ifEmpty { "auto" }) }
    var nic by remember { mutableStateOf(row.nic.ifEmpty { "auto" }) }
    var sound by remember { mutableStateOf(row.sound.ifEmpty { "none" }) }
    var share by remember { mutableStateOf(row.share) }
    var tablet by remember { mutableStateOf(row.tablet) }
    var portsText by remember {
        mutableStateOf(row.ports.joinToString("\n") { "${it.host}:${it.guest}:${it.proto}" })
    }
    var lan by remember { mutableStateOf(row.lan) }
    var vnc by remember { mutableStateOf(row.vnc) }
    var pickerOpen by remember { mutableStateOf(false) }
    var isoPickerOpen by remember { mutableStateOf(false) }
    var sharePickerOpen by remember { mutableStateOf(false) }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf("") }
    val portRangeText = stringResource(R.string.vm_port_range)
    val portDuplicateText = stringResource(R.string.vm_port_duplicate)
    val portProtoText = stringResource(R.string.vm_port_proto)
    val resourceInvalidText = stringResource(R.string.vm_resource_invalid)

    LaunchedEffect(iso) {
        if (iso.isNotBlank()) vnc = true
    }
    LaunchedEffect(arch) {
        if (arch == "aarch64" && machine != "auto" && machine != "virt") machine = "auto"
        if (arch == "x86_64" && machine == "virt") machine = "auto"
    }

    Dialog(
        onDismissRequest = { if (!busy) onDismiss() },
        properties = DialogProperties(usePlatformDefaultWidth = false),
    ) {
        Surface(
            modifier = Modifier.fillMaxWidth(0.94f).fillMaxHeight(0.92f).imePadding(),
            shape = MaterialTheme.shapes.extraLarge,
            tonalElevation = 6.dp,
        ) {
            Column(Modifier.fillMaxSize().padding(20.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(stringResource(R.string.vm_edit_title, row.name), style = MaterialTheme.typography.titleLarge)
                Column(
                    Modifier.weight(1f).verticalScroll(rememberScrollState()),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    OutlinedTextField(
                        value = image,
                        onValueChange = { image = it },
                        label = { Text(stringResource(R.string.vm_field_image)) },
                        singleLine = true,
                        enabled = !busy,
                        modifier = Modifier.fillMaxWidth().fieldFeedback(),
                    )
                    AnimatedTextButton(onClick = { pickerOpen = true }, enabled = !busy) {
                        Text(stringResource(R.string.vm_pick_image))
                    }
                    OutlinedTextField(
                        value = iso,
                        onValueChange = { iso = it },
                        label = { Text(stringResource(R.string.vm_field_iso)) },
                        singleLine = true,
                        enabled = !busy,
                        modifier = Modifier.fillMaxWidth().fieldFeedback(),
                    )
                    AnimatedTextButton(onClick = { isoPickerOpen = true }, enabled = !busy) {
                        Text(stringResource(R.string.vm_pick_image))
                    }
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        OutlinedTextField(
                            value = mem,
                            onValueChange = { mem = it.filter { c -> c.isDigit() } },
                            label = { Text(stringResource(R.string.vm_field_mem)) },
                            singleLine = true,
                            enabled = !busy,
                            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                            modifier = Modifier.weight(1f).fieldFeedback(),
                        )
                        OutlinedTextField(
                            value = cpus,
                            onValueChange = { cpus = it.filter { c -> c.isDigit() } },
                            label = { Text(stringResource(R.string.vm_field_cpu)) },
                            singleLine = true,
                            enabled = !busy,
                            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                            modifier = Modifier.weight(1f).fieldFeedback(),
                        )
                    }
                    Text(stringResource(R.string.vm_field_arch), style = MaterialTheme.typography.labelLarge)
                    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        listOf("auto", "x86_64", "aarch64").forEach { a ->
                            TabLink(if (a == "auto") stringResource(R.string.vm_arch_auto) else a, selected = arch == a) {
                                arch = a
                            }
                        }
                    }
                    Text(stringResource(R.string.vm_field_machine), style = MaterialTheme.typography.labelLarge)
                    FlowRow(
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                        verticalArrangement = Arrangement.spacedBy(4.dp),
                    ) {
                        val machineChoices = when (arch) {
                            "x86_64" -> listOf("auto", "q35", "pc")
                            "aarch64" -> listOf("auto", "virt")
                            else -> listOf("auto", "q35", "pc", "virt")
                        }
                        machineChoices.forEach { v ->
                            TabLink(
                                when (v) {
                                    "auto" -> stringResource(R.string.vm_arch_auto)
                                    "pc" -> "i440fx"
                                    else -> v
                                },
                                machine == v,
                            ) { machine = v }
                        }
                    }
                    Text(stringResource(R.string.vm_field_nic), style = MaterialTheme.typography.labelLarge)
                    FlowRow(
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                        verticalArrangement = Arrangement.spacedBy(4.dp),
                    ) {
                        TabLink(stringResource(R.string.vm_arch_auto), nic == "auto") { nic = "auto" }
                        TabLink("virtio", nic == "virtio") { nic = "virtio" }
                        TabLink("e1000", nic == "e1000") { nic = "e1000" }
                        TabLink("e1000e", nic == "e1000e") { nic = "e1000e" }
                        TabLink("rtl8139", nic == "rtl8139") { nic = "rtl8139" }
                        TabLink(stringResource(R.string.vm_none), nic == "none") { nic = "none" }
                    }
                    Text(stringResource(R.string.vm_field_sound), style = MaterialTheme.typography.labelLarge)
                    FlowRow(
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                        verticalArrangement = Arrangement.spacedBy(4.dp),
                    ) {
                        TabLink(stringResource(R.string.vm_none), sound == "none") { sound = "none" }
                        TabLink("HDA", sound == "hda") { sound = "hda" }
                        TabLink("AC97", sound == "ac97") { sound = "ac97" }
                        TabLink("virtio", sound == "virtio") { sound = "virtio" }
                    }
                    OutlinedTextField(
                        value = share,
                        onValueChange = { share = it },
                        label = { Text(stringResource(R.string.vm_field_share)) },
                        singleLine = true,
                        enabled = !busy,
                        modifier = Modifier.fillMaxWidth().fieldFeedback(),
                    )
                    AnimatedTextButton(onClick = { sharePickerOpen = true }, enabled = !busy) {
                        Text(stringResource(R.string.vm_pick_dir))
                    }
                    ExpressiveSwitchRow(
                        title = stringResource(R.string.vm_field_tablet),
                        checked = tablet,
                        onCheckedChange = { tablet = it },
                        enabled = !busy,
                    )
                    OutlinedTextField(
                        value = portsText,
                        onValueChange = { portsText = it },
                        label = { Text(stringResource(R.string.vm_field_ports)) },
                        minLines = 2,
                        maxLines = 4,
                        enabled = !busy,
                        modifier = Modifier.fillMaxWidth().fieldFeedback(),
                    )
                    ExpressiveSwitchRow(
                        title = stringResource(R.string.vm_lan_switch),
                        checked = lan,
                        onCheckedChange = { lan = it },
                        enabled = !busy,
                    )
                    ExpressiveDivider()
                    ExpressiveSwitchRow(
                        title = stringResource(R.string.vm_vnc_switch),
                        checked = vnc,
                        onCheckedChange = { vnc = it },
                        enabled = !busy,
                        trailing = { StatusChip(stringResource(R.string.vm_beta_label), Tone.STALE) },
                    )
                    if (error.isNotEmpty()) {
                        Text(error, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall)
                    }
                }
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End) {
                    AnimatedTextButton(onClick = onDismiss, enabled = !busy) { Text(stringResource(R.string.vm_cancel)) }
                    AnimatedButton(
                        enabled = !busy,
                        onClick = {
                            error = ""
                            val ports = parsePorts(portsText)
                            when (ports.error) {
                                PortError.FORMAT -> { error = "bad line: ${ports.badLine}"; return@AnimatedButton }
                                PortError.RANGE -> { error = portRangeText; return@AnimatedButton }
                                PortError.DUPLICATE -> { error = portDuplicateText; return@AnimatedButton }
                                PortError.PROTO -> { error = portProtoText; return@AnimatedButton }
                                null -> Unit
                            }
                            val memMB = mem.toIntOrNull() ?: 0
                            val cpuCount = cpus.toIntOrNull() ?: 0
                            if (memMB < 1 || cpuCount < 1) {
                                error = resourceInvalidText
                                return@AnimatedButton
                            }
                            busy = true
                            val isoTrim = iso.trim()
                            val isoChanged = isoTrim != row.iso
                            val shareTrim = share.trim()
                            val shareChanged = shareTrim != row.share
                            scope.launch {
                                val res = vm.container.cli.vmEdit(
                                    VmEditRequest(
                                        name = row.name,
                                        memMB = memMB,
                                        cpus = cpuCount,
                                        arch = if (arch == "auto") row.arch.ifEmpty { "x86_64" } else arch,
                                        image = image.trim(),
                                        iso = isoTrim.takeIf { isoChanged && it.isNotEmpty() },
                                        clearIso = isoChanged && isoTrim.isEmpty(),
                                        machine = machine,
                                        nic = nic,
                                        sound = sound,
                                        share = shareTrim.takeIf { shareChanged && it.isNotEmpty() },
                                        clearShare = shareChanged && shareTrim.isEmpty(),
                                        tablet = tablet,
                                        ports = ports.ports,
                                        lan = lan,
                                        vnc = vnc,
                                    ),
                                )
                                busy = false
                                if (res.ok) {
                                    onDone()
                                } else {
                                    error = res.error ?: ""
                                }
                            }
                        },
                    ) { Text(stringResource(R.string.vm_save)) }
                }
            }
        }
    }

    if (pickerOpen) {
        PathPickerDialog(
            vm = vm,
            startPath = image,
            title = stringResource(R.string.vm_field_image),
            onDismiss = { pickerOpen = false },
            onPick = { image = it; pickerOpen = false },
        )
    }

    if (isoPickerOpen) {
        PathPickerDialog(
            vm = vm,
            startPath = iso,
            title = stringResource(R.string.vm_field_iso),
            onDismiss = { isoPickerOpen = false },
            onPick = { iso = it; isoPickerOpen = false },
        )
    }

    if (sharePickerOpen) {
        PathPickerDialog(
            vm = vm,
            startPath = share,
            title = stringResource(R.string.vm_field_share),
            startInside = true,
            onDismiss = { sharePickerOpen = false },
            onPick = { share = it; sharePickerOpen = false },
        )
    }
}

/** 磁盘工具：扩容、格式化。 */
@Composable
private fun DiskToolsDialog(vm: AboxViewModel, onDismiss: () -> Unit) {
    val scope = rememberCoroutineScope()
    var mode by remember { mutableStateOf("resize") }
    var error by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var pickerTarget by remember { mutableStateOf("") } // resize-file / format-file

    // resize
    var resizeFile by remember { mutableStateOf("") }
    var resizeSize by remember { mutableStateOf("") }
    var growFS by remember { mutableStateOf(true) }
    // format
    var formatFile by remember { mutableStateOf("") }
    var formatLabel by remember { mutableStateOf("") }

    Dialog(
        onDismissRequest = { if (!busy) onDismiss() },
        properties = DialogProperties(usePlatformDefaultWidth = false),
    ) {
        Surface(
            modifier = Modifier.fillMaxWidth(0.94f).fillMaxHeight(0.92f).imePadding(),
            shape = MaterialTheme.shapes.extraLarge,
            tonalElevation = 6.dp,
        ) {
            Column(Modifier.fillMaxSize().padding(20.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(stringResource(R.string.vm_disk_title), style = MaterialTheme.typography.titleLarge)
                Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                    TabLink(stringResource(R.string.vm_disk_tab_resize), selected = mode == "resize") { mode = "resize" }
                    TabLink(stringResource(R.string.vm_disk_tab_format), selected = mode == "format") { mode = "format" }
                }
                Column(
                    Modifier.weight(1f).verticalScroll(rememberScrollState()),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    when (mode) {
                        "resize" -> {
                            OutlinedTextField(
                                value = resizeFile,
                                onValueChange = { resizeFile = it },
                                label = { Text(stringResource(R.string.vm_disk_file)) },
                                singleLine = true,
                                enabled = !busy,
                                modifier = Modifier.fillMaxWidth().fieldFeedback(),
                            )
                            AnimatedTextButton(onClick = { pickerTarget = "resize-file" }, enabled = !busy) {
                                Text(stringResource(R.string.vm_pick_image))
                            }
                            OutlinedTextField(
                                value = resizeSize,
                                onValueChange = { resizeSize = it },
                                label = { Text(stringResource(R.string.vm_disk_size)) },
                                placeholder = { Text(stringResource(R.string.vm_disk_size_hint)) },
                                singleLine = true,
                                enabled = !busy,
                                modifier = Modifier.fillMaxWidth().fieldFeedback(),
                            )
                            ExpressiveSwitchRow(
                                title = stringResource(R.string.vm_disk_grow_fs),
                                checked = growFS,
                                onCheckedChange = { growFS = it },
                                enabled = !busy,
                            )
                        }
                        else -> {
                            OutlinedTextField(
                                value = formatFile,
                                onValueChange = { formatFile = it },
                                label = { Text(stringResource(R.string.vm_disk_file)) },
                                singleLine = true,
                                enabled = !busy,
                                modifier = Modifier.fillMaxWidth().fieldFeedback(),
                            )
                            AnimatedTextButton(onClick = { pickerTarget = "format-file" }, enabled = !busy) {
                                Text(stringResource(R.string.vm_pick_image))
                            }
                            OutlinedTextField(
                                value = formatLabel,
                                onValueChange = { formatLabel = it },
                                label = { Text(stringResource(R.string.vm_disk_label)) },
                                singleLine = true,
                                enabled = !busy,
                                modifier = Modifier.fillMaxWidth().fieldFeedback(),
                            )
                        }
                    }
                    if (error.isNotEmpty()) {
                        Text(error, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall)
                    }
                }
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End) {
                    AnimatedTextButton(onClick = onDismiss, enabled = !busy) { Text(stringResource(R.string.vm_cancel)) }
                    AnimatedButton(
                        enabled = !busy,
                        onClick = {
                            error = ""
                            busy = true
                            scope.launch {
                                val res = when (mode) {
                                    "resize" -> vm.container.cli.vmDiskResize(
                                        resizeFile.trim(), resizeSize.trim(), growFS,
                                    )
                                    else -> vm.container.cli.vmDiskFormat(
                                        formatFile.trim(), formatLabel.trim(),
                                    )
                                }
                                busy = false
                                if (res.ok) {
                                    vm.setMessage(res.message ?: "")
                                    onDismiss()
                                } else {
                                    error = res.error ?: ""
                                }
                            }
                        },
                    ) {
                        Text(
                            stringResource(
                                if (mode == "resize") R.string.vm_disk_resize_btn else R.string.vm_disk_format_btn,
                            ),
                        )
                    }
                }
            }
        }
    }

    if (pickerTarget.isNotEmpty()) {
        PathPickerDialog(
            vm = vm,
            startPath = if (pickerTarget == "resize-file") resizeFile else formatFile,
            title = stringResource(R.string.vm_disk_file),
            onDismiss = { pickerTarget = "" },
            onPick = {
                if (pickerTarget == "resize-file") resizeFile = it else formatFile = it
                pickerTarget = ""
            },
        )
    }
}

/** 导入 qcow2 磁盘：把手机上的镜像复制进 Images 目录并注册为虚拟机方案。 */
@Composable
private fun ImportVmDialog(vm: AboxViewModel, onDismiss: () -> Unit, onDone: () -> Unit) {
    val scope = rememberCoroutineScope()
    var name by remember { mutableStateOf("") }
    var source by remember { mutableStateOf("") }
    var arch by remember { mutableStateOf("auto") }
    var pickerOpen by remember { mutableStateOf(false) }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf("") }

    Dialog(
        onDismissRequest = { if (!busy) onDismiss() },
        properties = DialogProperties(usePlatformDefaultWidth = false),
    ) {
        Surface(
            modifier = Modifier.fillMaxWidth(0.94f).fillMaxHeight(0.6f).imePadding(),
            shape = MaterialTheme.shapes.extraLarge,
            tonalElevation = 6.dp,
        ) {
            Column(Modifier.fillMaxSize().padding(20.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(stringResource(R.string.vm_import_title), style = MaterialTheme.typography.titleLarge)
                Column(
                    Modifier.weight(1f).verticalScroll(rememberScrollState()),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    OutlinedTextField(
                        value = source,
                        onValueChange = { source = it },
                        label = { Text(stringResource(R.string.vm_import_source)) },
                        singleLine = true,
                        enabled = !busy,
                        modifier = Modifier.fillMaxWidth().fieldFeedback(),
                    )
                    AnimatedTextButton(onClick = { pickerOpen = true }, enabled = !busy) {
                        Text(stringResource(R.string.vm_pick_image))
                    }
                    OutlinedTextField(
                        value = name,
                        onValueChange = { name = it },
                        label = { Text(stringResource(R.string.vm_import_name)) },
                        singleLine = true,
                        enabled = !busy,
                        modifier = Modifier.fillMaxWidth().fieldFeedback(),
                    )
                    Text(stringResource(R.string.vm_field_arch), style = MaterialTheme.typography.labelLarge)
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        listOf("auto", "x86_64", "aarch64").forEach { a ->
                            TabLink(
                                if (a == "auto") stringResource(R.string.vm_arch_auto) else a,
                                selected = arch == a,
                                enabled = !busy,
                            ) { arch = a }
                        }
                    }
                    if (error.isNotEmpty()) {
                        Text(error, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall)
                    }
                }
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End) {
                    AnimatedTextButton(onClick = onDismiss, enabled = !busy) { Text(stringResource(R.string.vm_cancel)) }
                    AnimatedButton(
                        enabled = !busy,
                        onClick = {
                            error = ""
                            busy = true
                            scope.launch {
                                val res = vm.container.cli.vmImport(source.trim(), name.trim(), arch)
                                busy = false
                                if (res.ok) onDone() else error = res.error ?: ""
                            }
                        },
                    ) { Text(stringResource(if (busy) R.string.vm_importing else R.string.vm_import_btn)) }
                }
            }
        }
    }

    if (pickerOpen) {
        PathPickerDialog(
            vm = vm,
            startPath = source,
            title = stringResource(R.string.vm_import_source),
            onDismiss = { pickerOpen = false },
            onPick = {
                source = it
                pickerOpen = false
            },
        )
    }
}
