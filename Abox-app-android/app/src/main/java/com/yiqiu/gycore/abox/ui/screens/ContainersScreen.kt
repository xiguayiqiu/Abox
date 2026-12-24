package com.yiqiu.gycore.abox.ui.screens

import android.app.Activity
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.layout.Spacer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.FloatingActionButton
import androidx.compose.material3.Icon
import com.yiqiu.gycore.abox.ui.components.AnimatedIconButton
import com.yiqiu.gycore.abox.ui.components.AnimatedButton
import com.yiqiu.gycore.abox.ui.components.fieldFeedback
import androidx.compose.material3.Checkbox
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import com.yiqiu.gycore.abox.ui.components.AnimatedTextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.CreateContainerActivity
import com.yiqiu.gycore.abox.EditContainerActivity
import com.yiqiu.gycore.abox.NetworkActivity
import com.yiqiu.gycore.abox.ServicesActivity
import com.yiqiu.gycore.abox.abox.InstanceRow
import com.yiqiu.gycore.abox.core.LanAddress
import com.yiqiu.gycore.abox.abox.StartRequest
import com.yiqiu.gycore.abox.ui.AboxViewModel
import com.yiqiu.gycore.abox.ui.components.CloudRepoDialog
import com.yiqiu.gycore.abox.ui.components.dialogStayOpen
import com.yiqiu.gycore.abox.ui.components.MCard
import com.yiqiu.gycore.abox.ui.components.PathPickerDialog
import com.yiqiu.gycore.abox.ui.components.Mono
import com.yiqiu.gycore.abox.ui.components.LanChip
import com.yiqiu.gycore.abox.ui.components.StatusChip
import com.yiqiu.gycore.abox.ui.components.Tone
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/** 解包输出留最后这么多行：只留尾部足够看出跑到哪一步，又不会把对话框撑爆。 */

@Composable
private fun stateLabel(state: String): String = when (state) {
    "running" -> stringResource(R.string.labels_state_running)
    "stale" -> stringResource(R.string.labels_state_stale)
    "error" -> stringResource(R.string.labels_state_error)
    else -> stringResource(R.string.labels_state_stopped)
}

private fun toneFor(state: String): Tone = when (state) {
    "running" -> Tone.RUNNING
    "stale" -> Tone.STALE
    "stopped", "" -> Tone.STOPPED
    else -> Tone.STALE
}

/** 容器页：实例列表 + 启停 + 新建（目录模式，压缩包先解包），对应 Vue 版 ContainersView。 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun ContainersScreen(vm: AboxViewModel, modifier: Modifier = Modifier) {
    val ctx = LocalContext.current
    var rows by remember { mutableStateOf<List<InstanceRow>>(emptyList()) }
    // 每次列表刷新时重新取一次：Wi-Fi 换了 IP，卡片上的地址也该跟着换
    val lan = remember(rows) { LanAddress.get() }
    var busy by remember { mutableStateOf("") }
    var cloudOpen by remember { mutableStateOf(false) }
    // 已存的启动方案：建容器时勾了「存为方案」就一直写盘，但这一版原生界面从没把列表画出来过，
    // 于是「保存成功」之后用户在哪儿都看不到它（guide 里甚至写着「容器 → 已存方案 → 启动」）。
    var profiles by remember { mutableStateOf<List<StartRequest>>(emptyList()) }
    // 删除方案要先问清楚：只删记录，还是连解出来的 rootfs 目录一起删
    var deleting by remember { mutableStateOf<StartRequest?>(null) }
    val scope = rememberCoroutineScope()
    val c = vm.container
    val stopFailedText = stringResource(R.string.containers_stop_failed)
    val startFailedText = stringResource(R.string.containers_start_failed)
    // 协程里不能调 stringResource，先把 context 拿到手，删除失败时再拼出带别名的整句
    val uiContext = LocalContext.current

    suspend fun refresh() {
        val res = c.cli.instances()
        rows = res.data ?: emptyList()
        if (res.error != null) vm.setMessage(res.error)
        // 方案是本地 JSON，不碰设备；跟实例列表一起刷，删完才会立刻从界面消失
        profiles = withContext(Dispatchers.IO) { c.profiles.list() }
    }

    LaunchedEffect(Unit) { refresh() }
    // 进容器页探一次 root：无 root 设备上容器页要能提示 abox 不可用
    LaunchedEffect(Unit) { vm.refreshRoot() }

    // 新建/编辑现在是独立 Activity：回来时把结果消息交给主界面 snackbar，并刷新列表。
    val createLauncher = rememberLauncherForActivityResult(
        ActivityResultContracts.StartActivityForResult(),
    ) { result ->
        result.data?.getStringExtra(CreateContainerActivity.EXTRA_MESSAGE)
            ?.takeIf { it.isNotEmpty() }
            ?.let { vm.setMessage(it) }
        if (result.resultCode == Activity.RESULT_OK) scope.launch { refresh() }
    }
    val editLauncher = rememberLauncherForActivityResult(
        ActivityResultContracts.StartActivityForResult(),
    ) { result ->
        result.data?.getStringExtra(EditContainerActivity.EXTRA_MESSAGE)
            ?.takeIf { it.isNotEmpty() }
            ?.let { vm.setMessage(it) }
        if (result.resultCode == Activity.RESULT_OK) scope.launch { refresh() }
    }

    /**
     * 按选择删方案：记录一定要删，rootfs 目录只在「彻底删除」时删。
     * 还在被实例用的时候不碰目录——那等于把跑着的容器根目录抽掉。
     */
    fun deleteProfile(pr: StartRequest, deleteRootfs: Boolean) {
        scope.launch {
            val d = withContext(Dispatchers.IO) { c.profiles.delete(pr.name) }
            if (!d.ok) {
                vm.setMessage(d.error ?: uiContext.getString(R.string.containers_delete_profile_failed, pr.name))
                refresh()
                return@launch
            }
            if (deleteRootfs && pr.source.isNotEmpty()) {
                val holder = rows.firstOrNull { it.image == pr.source }
                if (holder != null) {
                    vm.setMessage(
                        uiContext.getString(R.string.containers_delete_profile_rootfs_in_use, pr.source, holder.name),
                    )
                } else {
                    val rm = c.cli.removeRootfs(pr.source)
                    if (!rm.ok) vm.setMessage(rm.error ?: "")
                }
            }
            refresh()
        }
    }

    // 用 Box 而不是再套一层 Scaffold：Scaffold 默认会把系统栏 insets 再算一遍，
    // 父层已经减掉状态栏与底部导航，这里就会凭空多出一大段空白。
    // 必须用传进来的 modifier（带父层的 insets 内边距）：直接 fillMaxSize 会铺到导航栏底下，
    // 右下角的 FAB 就被底部栏挡住，看起来像「按钮没了」。
    androidx.compose.foundation.layout.Box(modifier.fillMaxSize()) {
        Column(
            Modifier.fillMaxSize().padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(horizontalArrangement = Arrangement.spacedBy(4.dp), verticalAlignment = Alignment.CenterVertically) {
                Spacer(Modifier.weight(1f))
                AnimatedIconButton(onClick = { cloudOpen = true }) {
                    Icon(painterResource(R.drawable.ic_cloud), contentDescription = stringResource(R.string.containers_cloud_repo))
                }
                AnimatedIconButton(onClick = { scope.launch { refresh() } }) {
                    Icon(Icons.Filled.Refresh, contentDescription = stringResource(R.string.containers_refresh))
                }
            }

            if (rows.isEmpty() && profiles.isEmpty()) {
                // 只留标题与提示：新建的入口就是右下角那个 FAB，卡片里再放一个同义按钮是重复
                MCard(title = stringResource(R.string.containers_empty_title)) {
                    Text(stringResource(R.string.containers_empty_hint), style = MaterialTheme.typography.bodyMedium)
                }
            } else {
                // 列表自己滚动，外层 Column 不再套 verticalScroll（嵌套滚动会互相抢事件）
                LazyColumn(
                    Modifier.weight(1f),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    items(rows, key = { it.name }) { row ->
                        MCard {
                            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                                Text(row.name, style = MaterialTheme.typography.titleMedium)
                                StatusChip(stateLabel(row.state), toneFor(row.state))
                            }
                            Mono(row.image)
                            // 卡片只留「往哪儿连」这一件事：端口与自启的明细都在
                            // 「网络」「服务」两页里，重复在卡片上只会把根目录那行挤走
                            if (row.net == "shared" && lan.isNotEmpty()) {
                                // IP 和模式胶囊（隔离 / 传统）放同一行，别让两行小东西各自占一行
                                Row(
                                    Modifier.padding(top = 4.dp),
                                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                ) {
                                    SelectionContainer {
                                        LanChip(
                                            stringResource(R.string.containers_lan_label),
                                            lan,
                                        )
                                    }
                                    row.isolation?.let { iso ->
                                        StatusChip(
                                            stringResource(
                                                if (iso.guard) R.string.containers_iso_on
                                                else R.string.containers_iso_off
                                            ),
                                            if (iso.guard) Tone.RUNNING else Tone.STALE,
                                        )
                                    }
                                }
                            }
                            if (row.net == "shared" && lan.isEmpty()) {
                                Text(
                                    stringResource(R.string.containers_lan_none),
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    modifier = Modifier.padding(top = 4.dp),
                                )
                            }
                            if (row.net != "shared") {
                                Text(
                                    stringResource(R.string.containers_lan_loopback),
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    modifier = Modifier.padding(top = 4.dp),
                                )
                            }
                            // 无局域网（未共享网络）时模式胶囊仍单独显示
                            if (row.net != "shared" || lan.isEmpty()) {
                                row.isolation?.let { iso ->
                                    StatusChip(
                                        stringResource(
                                            if (iso.guard) R.string.containers_iso_on
                                            else R.string.containers_iso_off
                                        ),
                                        if (iso.guard) Tone.RUNNING else Tone.STALE,
                                        modifier = Modifier.padding(top = 6.dp),
                                    )
                                }
                            }
                            // running 时四个动作（停止/启动、终端、服务、网络）在窄屏
                            // 放不进一行：Row 会把每个压到最小宽度，中文标签一字一行竖起来，
                            // 最后一个「网络」甚至被挤出可视区域。与方案卡片同一个坑，用 FlowRow 换行。
                            FlowRow(
                                modifier = Modifier.padding(top = 8.dp),
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                                verticalArrangement = Arrangement.spacedBy(4.dp),
                            ) {
                                if (row.state == "running") {
                                    AnimatedButton(
                                        onClick = {
                                            busy = row.name
                                            scope.launch {
                                                val r = c.cli.stop(row.name)
                                                if (!r.ok) vm.setMessage(r.error ?: stopFailedText)
                                                busy = ""
                                                refresh()
                                            }
                                        },
                                        enabled = busy.isEmpty(),
                                    ) { Text(stringResource(R.string.containers_stop)) }
                                }
                                // 运行中的行只留「停止」：摆一个灰的「启动」只会让人以为点不动是按钮坏了
                                if (row.state != "running") {
                                    AnimatedTextButton(
                                        onClick = {
                                            busy = row.name
                                            scope.launch {
                                                // 重启必须带上实例记录里的设置：只传名字+来源+网络
                                                // 等于一次重启就把 DNS、共享目录、默认用户、暴露端口抹回默认值。
                                                val r = c.cli.start(
                                                    StartRequest(
                                                        name = row.name,
                                                        source = row.image,
                                                        net = row.net == "shared",
                                                        dns = row.dns.joinToString(","),
                                                        shell = row.shell,
                                                        user = row.user,
                                                        shares = row.shares.map { share ->
                                                            if (share.host == share.guest) share.host
                                                            else "${share.host}:${share.guest}"
                                                        },
                                                        ports = row.ports.joinToString(","),
                                                        openNet = row.openNet,
                                                        openDev = row.openDev,
                                                        init = row.init.joinToString("\n"),
                                                    ),
                                                )
                                                if (!r.ok) vm.setMessage(r.error ?: startFailedText)
                                                busy = ""
                                                refresh()
                                            }
                                        },
                                        enabled = busy.isEmpty(),
                                    ) { Text(stringResource(R.string.containers_start)) }
                                }
                                // 进容器敲命令：终端已经内置在同一个 APK 里，不再跳外部应用
                                AnimatedTextButton(
                                    onClick = {
                                        vm.openTerminal(row.name, -1)
                                    },
                                    enabled = busy.isEmpty(),
                                ) { Text(stringResource(R.string.containers_open_terminal)) }
                                // 「服务」只在运行中给：这一页的每次读取都要 exec 进容器，
                                // 实例停了问不到东西，摆个灰按钮只会让人以为是坏了
                                AnimatedTextButton(
                                    onClick = {
                                        ctx.startActivity(ServicesActivity.intent(ctx, row.name))
                                    },
                                    enabled = busy.isEmpty() && row.state == "running",
                                ) { Text(stringResource(R.string.services_entry)) }
                                AnimatedTextButton(
                                    onClick = {
                                        ctx.startActivity(NetworkActivity.intent(ctx, row.name))
                                    },
                                    enabled = busy.isEmpty() && row.state == "running",
                                ) { Text(stringResource(R.string.network_entry)) }
                            }
                        }
                    }

                    if (profiles.isNotEmpty()) {
                        item {
                            Text(
                                stringResource(R.string.containers_profiles_title),
                                style = MaterialTheme.typography.titleSmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                                modifier = Modifier.padding(top = 8.dp),
                            )
                        }
                        items(profiles, key = { "profile-" + it.name }) { pr ->
                            // 方案自己不带状态，靠同名实例那一行查；没有同名实例就是没启动过
                            val st = rows.firstOrNull { r -> r.name == pr.name }?.state ?: ""
                            MCard {
                                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                                    Text(pr.name, style = MaterialTheme.typography.titleMedium)
                                    if (st.isNotEmpty()) StatusChip(stateLabel(st), toneFor(st))
                                }
                                Mono(pr.source)
                                if (pr.init.isNotBlank()) {
                                    Text(
                                        stringResource(
                                            R.string.containers_profile_init,
                                            pr.init.lines().count { it.isNotBlank() },
                                        ),
                                        style = MaterialTheme.typography.bodySmall,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    )
                                }
                                // 只有改过默认用户才占一行：root 是常态，写出来只是噪音
                                if (pr.user.isNotBlank()) {
                                    Text(
                                        stringResource(R.string.containers_profile_user, pr.user),
                                        style = MaterialTheme.typography.bodySmall,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    )
                                }
                                // 四个动作在窄屏放不进一行：Row 会把每个压到最小宽度，
                                // 中文标签就一字一行竖起来。与内置终端那张卡同一个坑，用 FlowRow 换行。
                                FlowRow(
                                    modifier = Modifier.padding(top = 8.dp),
                                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                                    verticalArrangement = Arrangement.spacedBy(4.dp),
                                ) {
                                    AnimatedButton(
                                        onClick = {
                                            busy = pr.name
                                            scope.launch {
                                                val r = c.cli.start(pr)
                                                if (!r.ok) vm.setMessage(r.error ?: startFailedText)
                                                busy = ""
                                                refresh()
                                            }
                                        },
                                        enabled = busy.isEmpty() && st != "running",
                                    ) { Text(stringResource(R.string.containers_start)) }
                                    // 方案正在被同名实例跑着：改记录和删记录都会把跑着的容器连根抽掉，
                                    // 所以这两项在运行中直接禁用，先停实例再动方案。
                                    AnimatedTextButton(
                                        onClick = {
                                            editLauncher.launch(
                                                EditContainerActivity.intent(ctx, pr.name),
                                            )
                                        },
                                        enabled = busy.isEmpty() && st != "running",
                                    ) { Text(stringResource(R.string.containers_edit)) }
                                    AnimatedTextButton(
                                        onClick = { deleting = pr },
                                        enabled = busy.isEmpty() && st != "running",
                                    ) { Text(stringResource(R.string.containers_delete_profile)) }
                                    // 装入/重装 arun：创建容器时会自动装，但命令行建的容器、
                                    // 装失败的容器、以及换了新版 arun 的容器都要能手动补一次。
                                    // force = true：这是人明确按下的「重装」，不该被版本相同悄悄跳过。
                                    AnimatedTextButton(
                                        onClick = {
                                            busy = pr.name
                                            scope.launch {
                                                val r = c.installer.installArun(pr.source, force = true)
                                                busy = ""
                                                vm.setMessage(
                                                    if (r.ok) uiContext.getString(R.string.services_installed, r.data.orEmpty())
                                                    else r.error ?: uiContext.getString(R.string.containers_arun_failed)
                                                )
                                            }
                                        },
                                        enabled = busy.isEmpty() && pr.source.isNotBlank(),
                                    ) { Text(stringResource(R.string.containers_install_arun)) }
                                }
                            }
                        }
                    }
                }
            }
        }

        FloatingActionButton(
            onClick = { createLauncher.launch(CreateContainerActivity.intent(ctx)) },
            modifier = Modifier.align(Alignment.BottomEnd).padding(16.dp),
        ) {
            Icon(Icons.Filled.Add, contentDescription = stringResource(R.string.containers_create_container))
        }
    }

    if (cloudOpen) {
        CloudRepoDialog(
            vm = vm,
            onDismiss = { cloudOpen = false },
            onDownloaded = { path ->
                // 下完直接进新建容器页：压缩包会在创建时交给 abox rootfs 解包
                cloudOpen = false
                createLauncher.launch(CreateContainerActivity.intent(ctx, path))
            },
        )
    }

    // 删除方案先问一句：只删记录，还是连解出来的 rootfs 目录一起删。
    // 以前没有这一步，代码里写着「顺带删 rootfs」，但那条路被路径白名单挡死（BADPATH），
    // 于是既没问也没删干净——几 GB 的孤儿目录就这么留下。
    deleting?.let { pr ->
        val holder = rows.firstOrNull { it.image == pr.source }
        val canDeleteRootfs = pr.source.isNotEmpty() && holder == null && busy.isEmpty()
        AlertDialog(
            onDismissRequest = { deleting = null },
            properties = dialogStayOpen(),
            title = { Text(stringResource(R.string.containers_delete_profile_title, pr.name)) },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    if (pr.source.isNotEmpty()) {
                        Text(
                            stringResource(R.string.containers_delete_profile_source),
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                        Mono(pr.source)
                    }
                    if (pr.source.isNotEmpty() && holder != null) {
                        Text(
                            stringResource(R.string.containers_delete_profile_in_use, holder.name),
                            color = MaterialTheme.colorScheme.error,
                            style = MaterialTheme.typography.bodySmall,
                        )
                    }
                }
            },
            // 三个动作整宽竖排：横排会被挤出对话框（和「需要重启」那个弹窗同一个理由）
            confirmButton = {
                Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    AnimatedTextButton(
                        onClick = {
                            deleting = null
                            deleteProfile(pr, deleteRootfs = true)
                        },
                        enabled = canDeleteRootfs,
                        modifier = Modifier.fillMaxWidth(),
                    ) { Text(stringResource(R.string.containers_delete_profile_full)) }
                    AnimatedTextButton(
                        onClick = {
                            deleting = null
                            deleteProfile(pr, deleteRootfs = false)
                        },
                        enabled = busy.isEmpty(),
                        modifier = Modifier.fillMaxWidth(),
                    ) { Text(stringResource(R.string.containers_delete_profile_only)) }
                    AnimatedTextButton(
                        onClick = { deleting = null },
                        modifier = Modifier.fillMaxWidth(),
                    ) { Text(stringResource(R.string.containers_cancel)) }
                }
            },
        )
    }
}
