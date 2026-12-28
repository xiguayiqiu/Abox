package com.yiqiu.gycore.abox.ui.screens

import android.app.Activity
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.Download
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.material3.Icon
import com.yiqiu.gycore.abox.ui.components.AboxLinearProgress
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.yiqiu.gycore.abox.ContainerDetailActivity
import com.yiqiu.gycore.abox.CreateContainerActivity
import com.yiqiu.gycore.abox.EditContainerActivity
import com.yiqiu.gycore.abox.NetworkActivity
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.ServicesActivity
import com.yiqiu.gycore.abox.abox.AboxCli
import com.yiqiu.gycore.abox.abox.InstanceRow
import com.yiqiu.gycore.abox.abox.PortMap
import com.yiqiu.gycore.abox.abox.StartRequest
import com.yiqiu.gycore.abox.core.LanAddress
import com.yiqiu.gycore.abox.core.Paths
import com.yiqiu.gycore.abox.ui.AboxViewModel
import com.yiqiu.gycore.abox.ui.AdaptivePage
import com.yiqiu.gycore.abox.ui.components.AnimatedButton
import com.yiqiu.gycore.abox.ui.components.AnimatedOutlinedButton
import com.yiqiu.gycore.abox.ui.components.AnimatedTextButton
import com.yiqiu.gycore.abox.ui.components.CloudRepoDialog
import com.yiqiu.gycore.abox.ui.components.DistroBadge
import com.yiqiu.gycore.abox.ui.components.DistroDetect
import com.yiqiu.gycore.abox.ui.components.ExpressiveOptionChip
import com.yiqiu.gycore.abox.ui.components.LanChip
import com.yiqiu.gycore.abox.ui.components.MCard
import com.yiqiu.gycore.abox.ui.components.Mono
import com.yiqiu.gycore.abox.ui.components.PathPickerDialog
import com.yiqiu.gycore.abox.ui.components.PortChip
import com.yiqiu.gycore.abox.ui.components.StatusChip
import com.yiqiu.gycore.abox.ui.components.Tone
import com.yiqiu.gycore.abox.ui.components.dialogStayOpen
import com.yiqiu.gycore.abox.ui.components.humanSize
import com.yiqiu.gycore.abox.transfer.TransferKind
import com.yiqiu.gycore.abox.transfer.TransferManager
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.text.SimpleDateFormat
import java.util.Locale
import java.util.TimeZone

/** UML 客户机 eth0 地址，与 internal/uml/nat.go 的 GuestIPStr 保持一致。 */
private const val UML_GUEST_IP = "10.0.2.15"

/** 开机/关机日志留最后这么多行：只留尾部看出跑到哪一步，又不会把对话框撑爆。 */
private const val POWER_LOG_KEEP = 200

/** 一次启动/停止操作的进度：null 表示没有正在展示的启停对话框。 */
private data class PowerOp(
    val name: String,
    val starting: Boolean,
    val running: Boolean = true,
    val ok: Boolean = false,
)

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

/** 一个别名在容器页上的一行：方案记录与运行中实例合并成同一张卡片。 */
private data class ContainerCardEntry(
    val name: String,
    val profile: StartRequest?,
    val row: InstanceRow?,
)

/**
 * 把实例的 created_at（每次 abox start 重置为启动时刻）解析成毫秒用于排序。
 * 兼容 `Z` 与 `+08:00` 偏移、可带小数秒；解析不了排到最后，不影响其它卡片。
 */
private fun startMillis(iso: String?): Long {
    if (iso == null || iso.length < 19) return Long.MAX_VALUE
    return runCatching {
        val wall = SimpleDateFormat("yyyy-MM-dd'T'HH:mm:ss", Locale.US)
            .apply { timeZone = TimeZone.getTimeZone("UTC") }
            .parse(iso.take(19))!!.time
        val offset = Regex("([+-]\\d{2}):(\\d{2})$").find(iso)
        val offsetMs = if (offset != null) {
            val sign = if (offset.groupValues[1].startsWith("-")) -1 else 1
            sign * (offset.groupValues[1].drop(1).toLong() * 3600 + offset.groupValues[2].toLong() * 60) * 1000
        } else 0L
        wall - offsetMs
    }.getOrDefault(Long.MAX_VALUE)
}

/** 容器页：实例列表 + 启停 + 新建（目录模式，压缩包先解包），对应 Vue 版 ContainersView。 */
@OptIn(ExperimentalLayoutApi::class, ExperimentalMaterial3Api::class)
@Composable
fun ContainersScreen(
    vm: AboxViewModel,
    modifier: Modifier = Modifier,
    active: Boolean = true,
) {
    val ctx = LocalContext.current
    var rows by remember { mutableStateOf<List<InstanceRow>>(emptyList()) }
    // 每次列表刷新时重新取一次：Wi-Fi 换了 IP，卡片上的地址也该跟着换
    val lan = remember(rows) { LanAddress.get() }
    var busy by remember { mutableStateOf("") }
    // 启动/停止容器的进度与开机/关机日志：点按钮即亮出对话框，逐行跟随 abox 输出
    var powerOp by remember { mutableStateOf<PowerOp?>(null) }
    val powerLines = remember { mutableStateListOf<String>() }
    val powerLogScroll = rememberScrollState()
    var cloudOpen by remember { mutableStateOf(false) }
    // 已存的启动方案：与同名实例合并成一张卡片，不再另起「已保存方案」分区
    var profiles by remember { mutableStateOf<List<StartRequest>>(emptyList()) }
    // rootfs 目录占用：后台 du 算，算完回填；没算完的卡片显示「占用计算中…」
    var sizes by remember { mutableStateOf<Map<String, Long>>(emptyMap()) }
    var sizesReady by remember { mutableStateOf(false) }
    // 删除方案要先问清楚：只删记录，还是连解出来的 rootfs 目录一起删
    var deleting by remember { mutableStateOf<StartRequest?>(null) }
    // 备份/导入：任务状态来自前台服务全局状态，对话框只是它的一层视图
    val transfer by TransferManager.task.collectAsState()
    var backupFor by remember { mutableStateOf<ContainerCardEntry?>(null) }
    var backupGz by remember { mutableStateOf(false) }
    var importBrowse by remember { mutableStateOf(false) }
    var importArchive by remember { mutableStateOf<String?>(null) }
    var importAlias by remember { mutableStateOf("") }
    var transferDialog by remember { mutableStateOf(false) }
    var refreshing by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    val c = vm.container
    // 协程里不能调 stringResource，先把 context 拿到手，错误时再拼出带别名的整句
    val uiContext = LocalContext.current

    suspend fun refresh() {
        vm.refreshRoot()
        val res = c.cli.instances()
        rows = res.data ?: emptyList()
        if (res.error != null) vm.setMessage(res.error)
        // 方案是本地 JSON，不碰设备；跟实例列表一起刷，删完才会立刻从界面消失
        profiles = withContext(Dispatchers.IO) { c.profiles.list() }
    }

    // 容器可能在终端或其它 App 里启停；回到前台或切回容器页都要重列一次，别拿旧列表。
    var lastTrigger by remember { mutableStateOf(0L) }
    fun triggerRefresh() {
        val now = System.currentTimeMillis()
        if (now - lastTrigger < 800L) return
        lastTrigger = now
        scope.launch { refresh() }
    }
    LaunchedEffect(active) { if (active) triggerRefresh() }
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { if (active) triggerRefresh() }
    // 进容器页探一次 root：无 root 设备上容器页要能提示 abox 不可用
    LaunchedEffect(Unit) { vm.refreshRoot() }
    // 开机/关机日志：进行中跟随最新行；结束后稍等最后几行到达，成功回到顶部
    // 让用户直接看到「正在初始化 / 正在挂载」这类阶段步骤，失败停在底部便于看错误。
    LaunchedEffect(powerLines.size) {
        if (powerOp?.running == true) powerLogScroll.scrollTo(powerLogScroll.maxValue)
    }
    LaunchedEffect(powerOp?.running) {
        val op = powerOp ?: return@LaunchedEffect
        if (op.running) return@LaunchedEffect
        delay(150)
        if (powerOp?.ok == true) powerLogScroll.scrollTo(0)
        else powerLogScroll.scrollTo(powerLogScroll.maxValue)
    }
    // 备份/导入结束：刷新列表并提示结果（后台完成时回到页面也能看到）
    val finishedTransferId = remember { mutableStateOf<Long?>(null) }
    LaunchedEffect(transfer?.id, transfer?.done) {
        val t = transfer ?: return@LaunchedEffect
        if (!t.done || finishedTransferId.value == t.id) return@LaunchedEffect
        finishedTransferId.value = t.id
        if (t.message.isNotEmpty()) vm.setMessage(t.message)
        if (t.ok) refresh()
    }
    LaunchedEffect(Unit) {
        val cur = TransferManager.current()
        if (cur != null && cur.running && !cur.background) transferDialog = true
    }

    // rootfs 占用单独跑：du 走一遍目录树可能要几秒，不能卡住卡片先出来
    LaunchedEffect(rows, profiles) {
        val paths = (profiles.map { it.source } + rows.map { it.image })
            .filter { it.isNotBlank() }
            .distinct()
        sizes = if (paths.isEmpty()) emptyMap() else c.cli.dirSizes(paths)
        sizesReady = true
    }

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
                val holder = rows.firstOrNull { it.image == pr.source || it.name == pr.name }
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

    // 方案与实例按别名合并：每个容器始终只有一张卡片，方案配置、启停与状态都在这张卡片里
    val cards = remember(rows, profiles) {
        val used = mutableSetOf<String>()
        val out = mutableListOf<ContainerCardEntry>()
        profiles.forEach { pr ->
            val r = rows.firstOrNull { it.name == pr.name }
            if (r != null) used.add(r.name)
            out.add(ContainerCardEntry(pr.name, pr, r))
        }
        rows.forEach { r -> if (r.name !in used) out.add(ContainerCardEntry(r.name, null, r)) }
        // 运行中的容器置顶，并按启动时间先后（早启动的在前）；未启动的按名称 A-Z。
        // 这样刚启动的容器一定在最前，不会埋在一堆已停止的卡片中间。
        out.map { entry ->
            val running = entry.row?.state == "running"
            Triple(entry, running, if (running) startMillis(entry.row?.createdAt) else 0L)
        }.sortedWith(
            compareBy(
                { !it.second },
                { it.third },
                { it.first.name.lowercase(Locale.ROOT) },
            ),
        ).map { it.first }
    }

    // 不套 Scaffold：父层已经减掉状态栏与底部导航，再算一遍 insets 会凭空多出空白；
    // 直接用传进来的 modifier（带父层 insets 内边距）。
    AdaptivePage(modifier, maxWidth = 1120.dp) {
        Column(
            Modifier.fillMaxSize().padding(com.yiqiu.gycore.abox.ui.adaptivePagePadding()),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(horizontalArrangement = Arrangement.spacedBy(4.dp), verticalAlignment = Alignment.CenterVertically) {
                Spacer(Modifier.weight(1f))
                // 新建容器是主操作：胶囊填充按钮与「导入」并排，替代原先右下角的圆形 FAB
                AnimatedButton(
                    onClick = { createLauncher.launch(CreateContainerActivity.intent(ctx)) },
                    contentPadding = PaddingValues(horizontal = 14.dp, vertical = 8.dp),
                ) {
                    Icon(Icons.Filled.Add, contentDescription = null, modifier = Modifier.size(18.dp))
                    Spacer(Modifier.width(6.dp))
                    Text(stringResource(R.string.containers_create_short))
                }
                AnimatedOutlinedButton(
                    onClick = { importBrowse = true },
                    enabled = transfer?.running != true,
                    contentPadding = PaddingValues(horizontal = 14.dp, vertical = 8.dp),
                ) {
                    Icon(Icons.Filled.Download, contentDescription = null, modifier = Modifier.size(18.dp))
                    Spacer(Modifier.width(6.dp))
                    Text(stringResource(R.string.containers_import))
                }
                AnimatedOutlinedButton(
                    onClick = { cloudOpen = true },
                    contentPadding = PaddingValues(horizontal = 14.dp, vertical = 8.dp),
                ) {
                    Text(stringResource(R.string.containers_cloud_repo))
                }
            }

            PullToRefreshBox(
                isRefreshing = refreshing,
                onRefresh = {
                    scope.launch {
                        refreshing = true
                        try {
                            refresh()
                        } finally {
                            refreshing = false
                        }
                    }
                },
                modifier = Modifier.weight(1f).fillMaxWidth(),
            ) {
            if (cards.isEmpty()) {
                // 只留标题与提示：新建入口在顶部操作行，卡片里再放一个同义按钮是重复
                Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState())) {
                    MCard(title = stringResource(R.string.containers_empty_title)) {
                        Text(stringResource(R.string.containers_empty_hint), style = MaterialTheme.typography.bodyMedium)
                    }
                }
            } else {
                // 列表自己滚动，外层 Column 不再套 verticalScroll（嵌套滚动会互相抢事件）
                LazyVerticalGrid(
                    columns = GridCells.Adaptive(minSize = 270.dp),
                    modifier = Modifier.fillMaxSize(),
                    contentPadding = PaddingValues(
                        bottom = 16.dp + ui.feice.mochi.navigation.LocalMochiBottomBarInset.current,
                    ),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    items(cards, key = { it.name }) { entry ->
                        val pr = entry.profile
                        val row = entry.row
                        val name = entry.name
                        val state = row?.state ?: "stopped"
                        val running = state == "running"
                        val source = pr?.source?.ifBlank { null } ?: row?.image.orEmpty()
                        val distro = DistroDetect.detect(name, source)
                        val umlMode = row?.mode?.let { it == "uml" } ?: pr?.uml ?: false
                        // 网络信息只在运行中显示：容器停了地址与端口映射都不存在，别再摆出来
                        val umlNetwork = running && umlMode && row?.net == "shared"
                        val nativeInit = umlMode && (pr?.nativeInit ?: (row?.nativeInit == true))

                        MCard {
                            // 头部：发行版 logo + 别名 + 状态，一眼认出是哪个容器
                            Row(
                                Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.spacedBy(12.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                DistroBadge(distro.ifEmpty { name }, 40.dp)
                                Text(
                                    name,
                                    style = MaterialTheme.typography.titleMedium,
                                    modifier = Modifier.weight(1f),
                                )
                                StatusChip(stateLabel(state), toneFor(state))
                            }
                            Mono(
                                source,
                                Modifier.padding(top = 6.dp),
                            )
                            // 占用 / 模式 / UML 网络胶囊：开启 UML 时额外显示客户机网络与 Android 本机（局域网）地址
                            FlowRow(
                                modifier = Modifier.padding(top = 6.dp),
                                horizontalArrangement = Arrangement.spacedBy(6.dp),
                                verticalArrangement = Arrangement.spacedBy(6.dp),
                            ) {
                                val used = sizes[source]
                                StatusChip(
                                    when {
                                        used != null -> stringResource(R.string.containers_size_used, humanSize(used))
                                        sizesReady -> stringResource(R.string.containers_size_unknown)
                                        else -> stringResource(R.string.containers_size_calculating)
                                    },
                                    Tone.NEUTRAL,
                                )
                                StatusChip(
                                    stringResource(if (umlMode) R.string.containers_mode_uml else R.string.containers_mode_chroot),
                                    if (umlMode) Tone.RUNNING else Tone.NEUTRAL,
                                )
                                if (umlNetwork) {
                                    SelectionContainer {
                                        LanChip(stringResource(R.string.containers_uml_net_label), UML_GUEST_IP)
                                    }
                                    if (lan.isNotEmpty()) {
                                        SelectionContainer {
                                            LanChip(stringResource(R.string.containers_host_net_label), lan)
                                        }
                                    }
                                    // 端口映射胶囊：2222→22 表示连 Android 的 2222 进容器 22，
                                    // 多个 UML 容器各占不同宿主端口，直观看出怎么连、不打架
                                    if (row != null) {
                                        val maps = row.portMap.ifEmpty { row.ports.map { PortMap(it, it) } }
                                        maps.forEach { m ->
                                            PortChip(
                                                if (m.host == m.guest) ":${m.host}" else "${m.host}→${m.guest}",
                                            )
                                        }
                                    }
                                }
                            }
                            // 方案配置里的自启与用户：只有改过/配过才占一行
                            if (pr != null && pr.init.isNotBlank()) {
                                Text(
                                    stringResource(
                                        R.string.containers_profile_init,
                                        pr.init.lines().count { it.isNotBlank() },
                                    ),
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    modifier = Modifier.padding(top = 4.dp),
                                )
                            }
                            if (pr != null && pr.uml && pr.user.isNotBlank()) {
                                Text(
                                    stringResource(R.string.containers_profile_user, pr.user),
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    modifier = Modifier.padding(top = 4.dp),
                                )
                            }
                            // 网络与隔离只在运行中显示：容器停了地址、端口映射与隔离都不再存在。
                            // UML 的地址胶囊已在上面（不重复显示），这里只补提示与隔离状态；
                            // 类 chroot 沿用共享网络 / 回环提示。
                            if (running) {
                                if (umlNetwork) {
                                    if (lan.isEmpty()) {
                                        Text(
                                            stringResource(R.string.containers_lan_none),
                                            style = MaterialTheme.typography.bodySmall,
                                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                                            modifier = Modifier.padding(top = 4.dp),
                                        )
                                    }
                                    row?.isolation?.let { iso ->
                                        StatusChip(
                                            stringResource(
                                                if (iso.guard) R.string.containers_iso_on
                                                else R.string.containers_iso_off
                                            ),
                                            if (iso.guard) Tone.RUNNING else Tone.STALE,
                                            modifier = Modifier.padding(top = 6.dp),
                                        )
                                    }
                                } else {
                                    if (row != null && row.net == "shared" && lan.isNotEmpty()) {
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
                                    if (row != null && row.net == "shared" && lan.isEmpty()) {
                                        Text(
                                            stringResource(R.string.containers_lan_none),
                                            style = MaterialTheme.typography.bodySmall,
                                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                                            modifier = Modifier.padding(top = 4.dp),
                                        )
                                    }
                                    if (row != null && row.net != "shared") {
                                        Text(
                                            stringResource(R.string.containers_lan_loopback),
                                            style = MaterialTheme.typography.bodySmall,
                                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                                            modifier = Modifier.padding(top = 4.dp),
                                        )
                                    }
                                    if (row != null && (row.net != "shared" || lan.isEmpty())) {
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
                                }
                            }
                            // 动作在窄屏放不进一行：用 FlowRow 换行，避免中文标签一字一行竖起来
                            FlowRow(
                                modifier = Modifier.padding(top = 8.dp),
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                                verticalArrangement = Arrangement.spacedBy(4.dp),
                            ) {
                                if (running && row != null) {
                                    AnimatedButton(
                                        onClick = {
                                            busy = name
                                            powerLines.clear()
                                            val op = PowerOp(row.name, starting = false)
                                            powerOp = op
                                            val begun = System.currentTimeMillis()
                                            scope.launch {
                                                val r = c.cli.stop(row.name, onLine = { line ->
                                                    scope.launch {
                                                        if (powerLines.size >= POWER_LOG_KEEP) powerLines.removeAt(0)
                                                        powerLines.add(line)
                                                    }
                                                })
                                                // 操作太快也要让「正在关闭容器」亮够一眼
                                                val minShow = 700 - (System.currentTimeMillis() - begun)
                                                if (minShow > 0) delay(minShow)
                                                if (!r.ok) {
                                                    vm.setMessage(r.error ?: uiContext.getString(R.string.containers_stop_failed, name))
                                                }
                                                val done = op.copy(running = false, ok = r.ok)
                                                powerOp = done
                                                busy = ""
                                                refresh()
                                                // 成功停留片刻让关机日志看得清，失败则保留对话框供排查
                                                if (r.ok) {
                                                    delay(2400)
                                                    if (powerOp === done) powerOp = null
                                                }
                                            }
                                        },
                                        enabled = busy.isEmpty(),
                                    ) { Text(stringResource(R.string.containers_stop)) }
                                    // 进容器敲命令：终端已经内置在同一个 APK 里，不再跳外部应用
                                    AnimatedTextButton(
                                        onClick = { vm.openTerminal(name, -1) },
                                        enabled = busy.isEmpty(),
                                    ) { Text(stringResource(R.string.containers_open_terminal)) }
                                    AnimatedTextButton(
                                        onClick = { ctx.startActivity(ServicesActivity.intent(ctx, name, nativeInit)) },
                                        enabled = busy.isEmpty(),
                                    ) { Text(stringResource(R.string.services_entry)) }
                                    AnimatedTextButton(
                                        onClick = { ctx.startActivity(NetworkActivity.intent(ctx, name)) },
                                        enabled = busy.isEmpty(),
                                    ) { Text(stringResource(R.string.network_entry)) }
                                    // 详情要 exec 进容器读信息，只对运行中的容器开放
                                    AnimatedTextButton(
                                        onClick = {
                                            ctx.startActivity(
                                                ContainerDetailActivity.intent(ctx, name, source, distro, umlMode),
                                            )
                                        },
                                        enabled = busy.isEmpty(),
                                    ) { Text(stringResource(R.string.containers_detail)) }
                                } else {
                                    AnimatedButton(
                                        onClick = {
                                            busy = name
                                            powerLines.clear()
                                            val op = PowerOp(name, starting = true)
                                            powerOp = op
                                            val begun = System.currentTimeMillis()
                                            scope.launch {
                                                // 有方案就用方案（保留 DNS、共享目录、用户、端口等全部设置）；
                                                // 只有实例没方案时从实例记录重建请求，否则一次重启就抹回默认值。
                                                val req = pr ?: StartRequest(
                                                    name = row?.name ?: name,
                                                    source = row?.image.orEmpty(),
                                                    net = row?.net == "shared",
                                                    dns = row?.dns.orEmpty().joinToString(","),
                                                    shell = row?.shell.orEmpty(),
                                                    user = row?.user.orEmpty(),
                                                    shares = row?.shares.orEmpty().map { share ->
                                                        if (share.host == share.guest) share.host
                                                        else "${share.host}:${share.guest}"
                                                    },
                                                    ports = row?.ports.orEmpty().joinToString(","),
                                                    openNet = row?.openNet == true,
                                                    openDev = row?.openDev == true,
                                                    uml = row?.mode == "uml",
                                                    nativeInit = row?.mode == "uml" && row?.nativeInit == true,
                                                    memMb = if (row?.mode == "uml") row.memMb else 0,
                                                    cpus = if (row?.mode == "uml") row.cpus else 0,
                                                    umlSwap = row?.umlSwap ?: true,
                                                    init = row?.init.orEmpty().joinToString("\n"),
                                                )
                                                val r = c.cli.start(req, onLine = { line ->
                                                    scope.launch {
                                                        if (powerLines.size >= POWER_LOG_KEEP) powerLines.removeAt(0)
                                                        powerLines.add(line)
                                                    }
                                                })
                                                // 操作太快也要让「正在启动容器」亮够一眼
                                                val minShow = 700 - (System.currentTimeMillis() - begun)
                                                if (minShow > 0) delay(minShow)
                                                if (!r.ok) {
                                                    vm.setMessage(r.error ?: uiContext.getString(R.string.containers_start_failed, name))
                                                }
                                                val done = op.copy(running = false, ok = r.ok)
                                                powerOp = done
                                                busy = ""
                                                refresh()
                                                // 成功停留片刻让开机日志看得清，失败则保留对话框供排查
                                                if (r.ok) {
                                                    delay(2400)
                                                    if (powerOp === done) powerOp = null
                                                }
                                            }
                                        },
                                        enabled = busy.isEmpty() && source.isNotBlank(),
                                    ) { Text(stringResource(R.string.containers_start)) }
                                    // 未启动的容器没有会话可接，终端入口只在运行中出现
                                    // 备份只对停止状态的容器开放：运行中文件系统在变，拷出来不可靠
                                    AnimatedTextButton(
                                        onClick = {
                                            backupGz = false
                                            backupFor = entry
                                        },
                                        enabled = busy.isEmpty() && source.isNotBlank() && transfer?.running != true,
                                    ) { Text(stringResource(R.string.containers_backup)) }
                                    if (pr != null) {
                                        // 方案正在被同名实例跑着或已停：编辑会改记录，运行中才禁用；
                                        // 能走到这里说明当前没在跑，可以改。
                                        AnimatedTextButton(
                                            onClick = {
                                                editLauncher.launch(EditContainerActivity.intent(ctx, pr.name))
                                            },
                                            enabled = busy.isEmpty(),
                                        ) { Text(stringResource(R.string.containers_edit)) }
                                        AnimatedTextButton(
                                            onClick = { deleting = pr },
                                            enabled = busy.isEmpty(),
                                        ) { Text(stringResource(R.string.containers_delete_profile)) }
                                        // 装入/重装 arun：原版服务管理器开启时 arun 休息，不提供入口
                                        if (!nativeInit) {
                                            AnimatedTextButton(
                                                onClick = {
                                                    busy = name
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
            }
            }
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
    deleting?.let { pr ->
        val holder = rows.firstOrNull { it.image == pr.source || it.name == pr.name }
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

    // ==================== 备份 / 导入 ====================

    backupFor?.let { entry ->
        val entryName = entry.name
        val entrySource = entry.profile?.source?.ifBlank { null } ?: entry.row?.image.orEmpty()
        val running = entry.row?.state == "running"
        AlertDialog(
            onDismissRequest = { backupFor = null },
            properties = dialogStayOpen(),
            title = { Text(stringResource(R.string.containers_backup_title, entryName)) },
            text = {
                Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Mono(entrySource)
                    Text(
                        stringResource(R.string.containers_backup_format),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        ExpressiveOptionChip(label = "tar.xz", selected = !backupGz, onClick = { backupGz = false })
                        ExpressiveOptionChip(label = "tar.gz", selected = backupGz, onClick = { backupGz = true })
                    }
                    Text(
                        stringResource(
                            R.string.containers_backup_to,
                            TransferManager.backupPath(entryName, backupGz),
                        ),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    if (running) {
                        Text(
                            stringResource(R.string.containers_backup_running_warn),
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.error,
                        )
                    }
                }
            },
            confirmButton = {
                AnimatedTextButton(
                    onClick = {
                        val started = TransferManager.startBackup(ctx, entryName, entrySource, backupGz)
                        backupFor = null
                        if (started) {
                            transferDialog = true
                        } else {
                            vm.setMessage(uiContext.getString(R.string.transfer_busy))
                        }
                    },
                    enabled = !running && entrySource.isNotBlank() && transfer?.running != true,
                ) { Text(stringResource(R.string.containers_backup_start)) }
            },
            dismissButton = {
                AnimatedTextButton(onClick = { backupFor = null }) {
                    Text(stringResource(R.string.containers_cancel))
                }
            },
        )
    }

    if (importBrowse) {
        PathPickerDialog(
            vm = vm,
            startPath = TransferManager.BACKUP_DIR,
            title = stringResource(R.string.containers_import_pick),
            startInside = true,
            onDismiss = { importBrowse = false },
            onPick = { picked ->
                importBrowse = false
                val low = picked.lowercase()
                val looksArchive = low.endsWith(".tar.xz") || low.endsWith(".tar.gz") ||
                    low.endsWith(".tgz") || low.endsWith(".xz") || low.endsWith(".gz")
                if (!looksArchive) {
                    vm.setMessage(uiContext.getString(R.string.containers_import_file_required))
                } else {
                    importArchive = picked
                    importAlias = aliasFromArchive(picked)
                }
            },
        )
    }

    importArchive?.let { archive ->
        val alias = importAlias.trim()
        val aliasOk = AboxCli.validAliasName(alias)
        val taken = profiles.any { it.name == alias } || rows.any { it.name == alias }
        AlertDialog(
            onDismissRequest = { importArchive = null },
            properties = dialogStayOpen(),
            title = { Text(stringResource(R.string.containers_import_title)) },
            text = {
                Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Mono(archive)
                    OutlinedTextField(
                        value = importAlias,
                        onValueChange = { importAlias = it.trim() },
                        label = { Text(stringResource(R.string.containers_import_alias)) },
                        singleLine = true,
                        isError = alias.isNotEmpty() && (!aliasOk || taken),
                        supportingText = {
                            when {
                                alias.isNotEmpty() && !aliasOk ->
                                    Text(stringResource(R.string.containers_import_alias_invalid))
                                alias.isNotEmpty() && taken ->
                                    Text(stringResource(R.string.containers_import_alias_taken, alias))
                                else ->
                                    Text(stringResource(R.string.containers_import_alias_hint, Paths.ROOTFS_ROOT + "/" + alias))
                            }
                        },
                        modifier = Modifier.fillMaxWidth(),
                    )
                }
            },
            confirmButton = {
                AnimatedTextButton(
                    onClick = {
                        val started = TransferManager.startImport(ctx, archive, alias)
                        importArchive = null
                        if (started) {
                            transferDialog = true
                        } else {
                            vm.setMessage(uiContext.getString(R.string.transfer_busy))
                        }
                    },
                    enabled = aliasOk && !taken && transfer?.running != true,
                ) { Text(stringResource(R.string.containers_import_start)) }
            },
            dismissButton = {
                AnimatedTextButton(onClick = { importArchive = null }) {
                    Text(stringResource(R.string.containers_cancel))
                }
            },
        )
    }

    // 进度对话框：点空白处不关闭；返回键转为通知栏后台进度
    val curTransfer = transfer
    if (transferDialog && curTransfer != null) {
        val pct = if (curTransfer.done && curTransfer.ok) 100 else curTransfer.percent
        val kindLabel = stringResource(
            if (curTransfer.kind == TransferKind.BACKUP) R.string.containers_backup else R.string.containers_import,
        )
        AlertDialog(
            onDismissRequest = { },
            properties = dialogStayOpen(backHandledInside = true),
            title = {
                Text(
                    when {
                        curTransfer.done && curTransfer.ok ->
                            stringResource(R.string.containers_transfer_done)
                        curTransfer.done ->
                            stringResource(R.string.containers_transfer_failed)
                        curTransfer.kind == TransferKind.BACKUP ->
                            stringResource(R.string.containers_backup_title, curTransfer.alias)
                        else ->
                            stringResource(R.string.containers_import_title) + " · " + curTransfer.alias
                    },
                )
            },
            text = {
                BackHandler {
                    if (curTransfer.running) {
                        TransferManager.moveToBackground()
                        transferDialog = false
                    } else {
                        TransferManager.dismissResult()
                        transferDialog = false
                    }
                }
                Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    if (curTransfer.running) {
                        Text(
                            stringResource(R.string.containers_transfer_progress, kindLabel),
                            style = MaterialTheme.typography.bodyMedium,
                        )
                    }
                    AboxLinearProgress(
                        progress = { pct / 100f },
                        modifier = Modifier.fillMaxWidth(),
                    )
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                        Text("$pct%", style = MaterialTheme.typography.bodySmall)
                        Text(
                            curTransfer.alias,
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                    Mono(stringResource(R.string.containers_transfer_archive, curTransfer.archive))
                    if (curTransfer.kind == TransferKind.IMPORT && curTransfer.rootfs.isNotEmpty()) {
                        Mono(stringResource(R.string.containers_transfer_rootfs, curTransfer.rootfs))
                    }
                    if (curTransfer.running) {
                        Text(
                            stringResource(R.string.containers_transfer_background_hint),
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    } else if (curTransfer.message.isNotEmpty()) {
                        Text(
                            curTransfer.message,
                            style = MaterialTheme.typography.bodyMedium,
                            color = if (curTransfer.ok) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.error,
                        )
                    }
                }
            },
            confirmButton = {
                if (curTransfer.running) {
                    AnimatedTextButton(
                        onClick = {
                            TransferManager.moveToBackground()
                            transferDialog = false
                        },
                    ) { Text(stringResource(R.string.containers_transfer_background)) }
                } else {
                    AnimatedTextButton(
                        onClick = {
                            TransferManager.dismissResult()
                            transferDialog = false
                        },
                    ) { Text(stringResource(R.string.containers_transfer_close)) }
                }
            },
        )
    }

    // 启动/停止容器的实时进度与开机/关机日志；点「启动」「停止」即刻亮出
    powerOp?.let { op ->
        AlertDialog(
            onDismissRequest = { powerOp = null },
            properties = dialogStayOpen(),
            title = {
                Text(
                    stringResource(
                        when {
                            op.running && op.starting -> R.string.containers_power_starting
                            op.running -> R.string.containers_power_stopping
                            op.ok -> if (op.starting) R.string.containers_power_started else R.string.containers_power_stopped
                            else -> if (op.starting) R.string.containers_start_failed else R.string.containers_stop_failed
                        },
                        op.name,
                    ),
                )
            },
            text = {
                Column {
                    Text(
                        stringResource(
                            if (op.starting) R.string.containers_power_boot_log
                            else R.string.containers_power_shutdown_log,
                        ),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    if (op.running) {
                        AboxLinearProgress(Modifier.fillMaxWidth().padding(top = 8.dp))
                    }
                    Column(
                        Modifier
                            .fillMaxWidth()
                            .padding(top = 8.dp)
                            .heightIn(max = 260.dp)
                            .verticalScroll(powerLogScroll),
                    ) {
                        if (powerLines.isEmpty()) Mono(stringResource(R.string.containers_power_waiting))
                        powerLines.forEach { Mono(it) }
                    }
                }
            },
            confirmButton = {
                AnimatedButton(onClick = { powerOp = null }) { Text(stringResource(R.string.common_close)) }
            },
        )
    }
}

/** 从备份文件名推一个合法的默认别名：去掉压缩后缀，非法字符换短横线。 */
private fun aliasFromArchive(path: String): String {
    var base = path.substringAfterLast('/')
    for (suf in listOf(".tar.xz", ".tar.gz", ".tgz", ".tar", ".xz", ".gz")) {
        if (base.lowercase().endsWith(suf)) {
            base = base.dropLast(suf.length)
            break
        }
    }
    val cleaned = base.map { ch ->
        if (ch.isLetterOrDigit() || ch == '.' || ch == '_' || ch == '-') ch else '-'
    }.joinToString("").trimStart('.', '-', '_').take(32)
    if (cleaned.isEmpty()) return "imported"
    return if (cleaned[0].isLetterOrDigit()) cleaned else ("c" + cleaned).take(32)
}
