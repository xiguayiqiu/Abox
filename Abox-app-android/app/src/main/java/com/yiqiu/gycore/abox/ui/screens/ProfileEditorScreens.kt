package com.yiqiu.gycore.abox.ui.screens

import androidx.activity.compose.BackHandler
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
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import com.yiqiu.gycore.abox.ui.components.AnimatedButton
import androidx.compose.material3.Icon
import com.yiqiu.gycore.abox.ui.components.AnimatedIconButton
import com.yiqiu.gycore.abox.ui.components.fieldFeedback
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.ExperimentalMaterial3Api
import com.yiqiu.gycore.abox.ui.components.AboxLinearProgress
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import com.yiqiu.gycore.abox.ui.components.AboxGlassScaffold
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import com.yiqiu.gycore.abox.ui.components.AboxGlassTopBar
import com.yiqiu.gycore.abox.ui.components.AnimatedTextButton
import com.yiqiu.gycore.abox.ui.components.ExpressiveDivider
import com.yiqiu.gycore.abox.ui.components.ExpressiveOptionChip
import com.yiqiu.gycore.abox.ui.components.ExpressiveSlider
import com.yiqiu.gycore.abox.ui.components.ExpressiveSwitchRow
import com.yiqiu.gycore.abox.ui.components.dialogStayOpen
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
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.yiqiu.gycore.abox.ui.components.AnimatedOutlinedButton
import com.yiqiu.gycore.abox.abox.CpuBudget
import com.yiqiu.gycore.abox.abox.MemBudget
import com.yiqiu.gycore.abox.fonts.StoragePerm
import com.yiqiu.gycore.abox.ui.components.Chip
import com.yiqiu.gycore.abox.ui.theme.Motion
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.AboxApplication
import com.yiqiu.gycore.abox.core.Paths
import com.yiqiu.gycore.abox.core.SharePath
import com.yiqiu.gycore.abox.abox.StartRequest
import com.yiqiu.gycore.abox.core.Outcome
import com.yiqiu.gycore.abox.ui.AboxViewModel
import com.yiqiu.gycore.abox.ui.AdaptiveScrollColumn
import com.yiqiu.gycore.abox.ui.components.Mono
import com.yiqiu.gycore.abox.ui.components.PathPickerDialog
import com.yiqiu.gycore.abox.ui.components.PortChip
import com.yiqiu.gycore.abox.ui.components.HardwareDevSwitch
import com.yiqiu.gycore.abox.ui.components.UmlSwitch
import com.yiqiu.gycore.abox.ui.components.UmlKernelCard
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.filterNotNull
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.util.Locale
import kotlin.math.roundToInt

/** 解包进度区最多留这么多行，再多只会被系统吃掉。 */
private const val UNPACK_LOG_KEEP = 200

/** 内存输入单位：Linux mem= 的 M/G 按 1024 进制，MB 等价于 MiB、GB 等于 1024 MiB。 */
private enum class MemInputUnit(val label: String, val mibPerUnit: Int) {
    MB("MB", 1),
    GB("GB", 1024),
}

/** 把 MiB 按所选单位格式化为输入框/显示文本；步进 128 MiB = 0.125 GB，三位小数可无损表示。 */
private fun formatMemForUnit(mib: Int, unit: MemInputUnit): String =
    if (unit == MemInputUnit.MB) mib.toString()
    else String.format(Locale.US, "%.3f", mib / 1024.0).trimEnd('0').trimEnd('.')

/** 解析输入框数值为 MiB；空、非数字或非正数返回 null。 */
private fun parseMemInput(text: String, unit: MemInputUnit): Int? {
    val v = text.trim().toDoubleOrNull() ?: return null
    if (!v.isFinite() || v <= 0) return null
    return (v * unit.mibPerUnit).roundToInt()
}

/**
 * 建与改共用的落盘动作：压缩包先解成目录，再把方案写进 profiles.json。
 *
 * 新建/编辑两个页面共用这一份落盘机制——「解出来的目录才是方案的 source」、
 * 「shares 表单上没有输入框要原样带过去」这类细节，正是分头写才会漂掉的。
 * 都不启动实例：启动是方案列表里那个「启动」按钮的事。
 */
private suspend fun saveProfile(
    vm: AboxViewModel,
    name: String,
    source: String,
    net: Boolean,
    openDev: Boolean,
    uml: Boolean,
    nativeInit: Boolean,
    umlSwap: Boolean,
    memMb: Int,
    cpus: Int,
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
    val effectiveNativeInit = uml && nativeInit
    val unpacked = c.cli.unpackRootfs(source, name, onProgress = onLine, onPercent = onPercent)
    if (!unpacked.ok) return Outcome.fail(unpacked.error ?: "")
    // 使用发行版原版服务管理器时 arun 休息：不装、并停用已有的 00-arun；
    // 否则顺手把 arun 装进新容器。这一步失败**不拦创建**——arun 只是附属功能。
    val rootfs = unpacked.data ?: source
    if (effectiveNativeInit) {
        val off = c.installer.disableArun(rootfs, session = "install")
        if (!off.ok) onLine("arun: " + (off.error ?: ""))
    } else {
        val withArun = c.installer.installArun(rootfs, session = "install")
        if (!withArun.ok) onLine("arun: " + (withArun.error ?: ""))
    }
    // UML 内核装进容器自己的 /boot/linux.uml；装完只认容器内的结果：容器里没有内核就不能落盘
    val withKernel = c.installer.installUmlKernelToRootfs(rootfs, session = "install")
    if (!withKernel.ok) onLine("uml kernel: " + (withKernel.error ?: ""))
    if (uml) {
        val inContainer = c.installer.umlKernelState(rootfs)
        if (inContainer != "container") {
            return Outcome.fail(c.tr[R.string.uml_kernel_required_to_create])
        }
    }
    val req = StartRequest(
        name = name,
        source = unpacked.data ?: source,
        net = net,
        openDev = openDev,
        uml = uml,
        nativeInit = effectiveNativeInit,
        umlSwap = umlSwap,
        memMb = if (uml) memMb else 0,
        cpus = if (uml) cpus else 0,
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


/** 解析一条 -fd 端口段：返回规范化后的「host」或「host:guest」，非法返回 null。 */
private fun parsePortToken(token: String): String? {
    val parts = token.split(":")
    if (parts.size > 2) return null
    val host = parts[0].toIntOrNull() ?: return null
    val guest = if (parts.size == 2) (parts[1].toIntOrNull() ?: return null) else host
    if (host !in 1..65535 || guest !in 1..65535) return null
    return if (host == guest) host.toString() else "$host:$guest"
}

/** 把「8080, 2222:22, abc」里能用的挑出来：按宿主端口去重升序，坏段忽略。 */
private fun parsePortList(raw: String): List<String> {
    val byHost = sortedMapOf<Int, String>()
    raw.split(",").forEach { piece ->
        val norm = parsePortToken(piece.trim()) ?: return@forEach
        byHost.putIfAbsent(norm.substringBefore(':').toInt(), norm)
    }
    return byHost.values.toList()
}

/**
 * 暴露端口的录入区：输入框 + 已添加的端口 chips（点 × 删）。
 *
 * 支持「8080」与「2222:22」（宿主端口:容器端口）两种写法，一次可粘贴多个逗号分隔项；
 * 回车或「添加」逐个校验，有一个坏就整串不收并说明原因。
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun PortsField(ports: List<String>, onChange: (List<String>) -> Unit) {
    var text by remember { mutableStateOf("") }
    var error by remember { mutableStateOf<String?>(null) }
    val badText = stringResource(R.string.containers_ports_bad)

    fun commit(raw: String) {
        val tokens = raw.split(",").map { it.trim() }.filter { it.isNotEmpty() }
        if (tokens.isEmpty()) return
        val parsed = tokens.map { parsePortToken(it) }
        if (parsed.any { it == null }) {
            error = badText
            return
        }
        val byHost = sortedMapOf<Int, String>()
        ports.forEach { byHost[it.substringBefore(':').toInt()] = it }
        parsed.filterNotNull().forEach { norm ->
            val host = norm.substringBefore(':').toInt()
            val prev = byHost[host]
            if (prev != null && prev != norm) {
                error = badText
                return
            }
            byHost[host] = norm
        }
        error = null
        text = ""
        onChange(byHost.values.toList())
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
            modifier = Modifier.fillMaxWidth().fieldFeedback(),
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Text, imeAction = ImeAction.Done),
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
                ports.forEach { spec ->
                    val label = if (spec.contains(':')) {
                        spec.substringBefore(':') + "→" + spec.substringAfter(':')
                    } else {
                        ":$spec"
                    }
                    PortChip(label, onRemove = { onChange(ports.filter { it != spec }) })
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
            AboxLinearProgress(Modifier.fillMaxWidth())
            Text(
                stringResource(R.string.containers_unpack_hint),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        } else {
            AboxLinearProgress(progress = { p / 100f }, modifier = Modifier.fillMaxWidth())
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

/** 新建/编辑共用的表单初值；各字段与 StartRequest 一一对应。 */
private data class ProfileFormDefaults(
    val title: String,
    val name: String,
    val source: String,
    val net: Boolean,
    val openDev: Boolean,
    val uml: Boolean,
    val nativeInit: Boolean,
    val umlSwap: Boolean = true,
    val memMb: Int,
    val cpus: Int,
    val dns: String,
    val shell: String,
    val user: String,
    val ports: List<String>,
    val init: String,
    val shares: List<String>,
    val submitLabel: String,
    val successText: String,
    // 编辑时的旧别名：改名是搬家，ProfileStore 要靠它把旧键删掉；新建时为 null
    val replacing: String?,
)

/**
 * 新建方案页：独立整页 Activity，空白表单，别名要填。
 *
 * 以前是容器页里的 AlertDialog，表单字段一多就被弹窗高度挤成一条缝；拆成整页后
 * 键盘与滚动都给表单，返回手势就是取消，保存成功回传消息并关闭页面刷新列表。
 */
@Composable
fun CreateProfileScreen(
    vm: AboxViewModel,
    initialSource: String,
    onBack: () -> Unit,
    onSaved: (String) -> Unit,
) {
    val settings = vm.settings.value
    ProfileEditorPage(
        vm = vm,
        defaults = ProfileFormDefaults(
            title = stringResource(R.string.containers_create_container),
            name = "",
            source = initialSource,
            net = settings.defaultNet,
            openDev = settings.defaultOpenDev,
            uml = false,
            nativeInit = false,
            umlSwap = true,
            memMb = 0,
            cpus = 0,
            dns = settings.defaultDns,
            shell = "",
            user = "",
            ports = emptyList(),
            // 默认填 arun init：App 建容器时装的就是它，页面里写出来才和实际跑的一致
            init = Paths.ARUN_INIT_CMD,
            shares = emptyList(),
            submitLabel = stringResource(R.string.containers_create_profile),
            successText = stringResource(R.string.containers_profile_saved),
            replacing = null,
        ),
        onBack = onBack,
        onSaved = onSaved,
    )
}

/**
 * 编辑方案页：独立整页 Activity，改来源、网络、DNS、shell，别名不动（改名走 replacing 搬家）。
 *
 * shares 表单上没有输入框也要原样带过去，否则编辑一次就抹一次用户配的共享目录。
 */
@Composable
fun EditProfileScreen(
    vm: AboxViewModel,
    original: StartRequest,
    onBack: () -> Unit,
    onSaved: (String) -> Unit,
) {
    ProfileEditorPage(
        vm = vm,
        defaults = ProfileFormDefaults(
            title = stringResource(R.string.containers_edit_profile_title, original.name),
            name = original.name,
            source = original.source,
            net = original.net,
            openDev = original.openDev,
            uml = original.uml,
            // 原版服务管理器只在 UML 下有效；老方案残留的 nativeInit 一并纠正
            nativeInit = original.uml && original.nativeInit,
            umlSwap = original.uml && original.umlSwap,
            // 只有 UML 用内存；老方案 memMb=0 由 abox 用默认 512M
            memMb = if (original.uml) original.memMb else 0,
            cpus = if (original.uml) original.cpus else 0,
            dns = original.dns,
            shell = original.shell,
            // 只有 UML 模式能配置 shell 用户；老方案残留的自定义用户不进表单
            user = if (original.uml) original.user else "",
            ports = parsePortList(original.ports),
            // 老方案里这一格是空的（当时靠容器目录 00-arun 兜底）：显示成默认值，
            // 别让人对着一个空框猜「留空到底会发生什么」；原版服务管理器模式下留空
            init = original.init.ifBlank {
                if (original.uml && original.nativeInit) "" else Paths.ARUN_INIT_CMD
            },
            shares = original.shares,
            submitLabel = stringResource(R.string.containers_save_changes),
            successText = stringResource(R.string.containers_profile_updated),
            replacing = original.name,
        ),
        onBack = onBack,
        onSaved = onSaved,
    )
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun ProfileEditorPage(
    vm: AboxViewModel,
    defaults: ProfileFormDefaults,
    onBack: () -> Unit,
    onSaved: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    var name by remember { mutableStateOf(defaults.name) }
    var source by remember { mutableStateOf(defaults.source) }
    var net by remember { mutableStateOf(defaults.net) }
    var openDev by remember { mutableStateOf(defaults.openDev) }
    var uml by remember { mutableStateOf(defaults.uml) }
    var nativeInit by remember { mutableStateOf(defaults.nativeInit) }
    var umlSwap by remember { mutableStateOf(defaults.umlSwap) }
    var memMb by remember { mutableStateOf(defaults.memMb) }
    var memUnit by remember { mutableStateOf(MemInputUnit.MB) }
    var memEditOpen by remember { mutableStateOf(false) }
    var memEditValue by remember { mutableStateOf("") }
    var memEditUnit by remember { mutableStateOf(MemInputUnit.MB) }
    var cpus by remember { mutableStateOf(defaults.cpus) }
    var budget by remember { mutableStateOf<MemBudget?>(null) }
    var cpuBudget by remember { mutableStateOf<CpuBudget?>(null) }
    var dns by remember { mutableStateOf(defaults.dns) }
    var shell by remember { mutableStateOf(defaults.shell) }
    var user by remember { mutableStateOf(if (defaults.uml) defaults.user else "") }
    var ports by remember { mutableStateOf(defaults.ports) }
    var init by remember { mutableStateOf(defaults.init) }
    var shares by remember { mutableStateOf(defaults.shares) }
    var busy by remember { mutableStateOf(false) }
    var unpackPercent by remember { mutableStateOf<Int?>(null) }
    var browseOpen by remember { mutableStateOf(false) }
    val unpackLines = remember { mutableStateListOf<String>() }
    val bodyScroll = rememberScrollState()
    val logScroll = rememberScrollState()
    val scope = rememberCoroutineScope()
    val snackbarHostState = remember { SnackbarHostState() }
    val unpackFailedText = stringResource(R.string.containers_unpack_failed)
    // UML 内存滑块参数：上下限由设备预留给 Android 后的预算决定，显示值与保存值同源
    val memMin = budget?.minMb ?: 256
    val memStep = budget?.stepMb ?: 128
    val memMax = budget?.availableMb?.coerceAtLeast(memMin) ?: (budget?.defaultMb ?: 512)
    val memUpper = memMin + ((memMax - memMin) / memStep) * memStep
    val memEffective = if (memMb > 0) memMb.coerceIn(memMin, memUpper)
    else (budget?.defaultMb ?: 512).coerceIn(memMin, memUpper)
    val memSteps = ((memUpper - memMin) / memStep - 1).coerceAtLeast(0)
    // UML CPU 核数滑块：上限直接取 abox cpu -j，与 --cpus 校验同源
    // （App 进程与 su/root 进程看到的 CPU 亲和性可能不同，不能各自推算）
    val cpuMax = cpuBudget?.maxCpus?.coerceAtLeast(1) ?: 1
    val cpuEffective = if (cpus > 0) cpus.coerceIn(1, cpuMax) else cpuMax
    val cpuSteps = (cpuMax - 2).coerceAtLeast(0)

    // 读取设备 UML 内存预算，用来给滑块定上限；编辑已运行实例时排除它自身
    LaunchedEffect(defaults.replacing) {
        val r = vm.container.cli.memBudget(defaults.replacing.orEmpty())
        if (r.ok) budget = r.data
    }
    // 读取设备 UML CPU 核数预算
    LaunchedEffect(Unit) {
        val r = vm.container.cli.cpuBudget()
        if (r.ok) cpuBudget = r.data
    }
    // 保存失败等一次性提示在本页用 snackbar 显示（主界面的那个收不到本页 ViewModel 的消息）。
    LaunchedEffect(Unit) {
        vm.message.filterNotNull().collect {
            snackbarHostState.showSnackbar(it)
            vm.setMessage(null)
        }
    }
    LaunchedEffect(unpackLines.size, busy) {
        logScroll.scrollTo(logScroll.maxValue)
        if (busy) bodyScroll.scrollTo(bodyScroll.maxValue)
    }
    // 解包/复制进行到一半按返回直接退出页面会把半截工作丢掉；忙时吃掉返回，等它结束。
    BackHandler(enabled = busy) {}

    if (browseOpen) {
        PathPickerDialog(
            vm = vm,
            startPath = source.ifEmpty { "/sdcard/Download" },
            title = stringResource(R.string.containers_pick_source),
            onDismiss = { browseOpen = false },
            onPick = { picked -> source = picked; browseOpen = false },
        )
    }

    if (memEditOpen) {
        val parsedMib = parseMemInput(memEditValue, memEditUnit)?.takeIf { it in memMin..memUpper }
        AlertDialog(
            onDismissRequest = { memEditOpen = false },
            properties = dialogStayOpen(),
            title = { Text(stringResource(R.string.containers_f_mem)) },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                    OutlinedTextField(
                        value = memEditValue,
                        onValueChange = { memEditValue = it },
                        singleLine = true,
                        isError = memEditValue.isNotEmpty() && parsedMib == null,
                        label = { Text(memEditUnit.label) },
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal),
                        modifier = Modifier.fillMaxWidth().fieldFeedback(),
                    )
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        MemInputUnit.entries.forEach { unit ->
                            ExpressiveOptionChip(
                                label = unit.label,
                                selected = memEditUnit == unit,
                                onClick = {
                                    if (unit != memEditUnit) {
                                        val mib = parseMemInput(memEditValue, memEditUnit)
                                        memEditUnit = unit
                                        if (mib != null) memEditValue = formatMemForUnit(mib, unit)
                                    }
                                },
                            )
                        }
                    }
                    Text(
                        stringResource(R.string.containers_f_mem_range, memMin, memUpper),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            },
            confirmButton = {
                AnimatedButton(onClick = {
                    if (parsedMib != null) {
                        memMb = parsedMib
                        memUnit = memEditUnit
                        memEditOpen = false
                    }
                }, enabled = parsedMib != null) {
                    Text(stringResource(R.string.common_ok))
                }
            },
            dismissButton = {
                AnimatedTextButton(onClick = { memEditOpen = false }) {
                    Text(stringResource(R.string.containers_cancel))
                }
            },
        )
    }

    AboxGlassScaffold(
        modifier = modifier,
        snackbarHost = { SnackbarHost(snackbarHostState) },
        topBar = {
            AboxGlassTopBar(
                title = { Text(defaults.title) },
                navigationIcon = {
                    AnimatedIconButton(onClick = { if (!busy) onBack() }, enabled = !busy) {
                        Icon(
                            Icons.AutoMirrored.Filled.ArrowBack,
                            stringResource(R.string.common_back),
                        )
                    }
                },
            )
        },
    ) { insets ->
        AdaptiveScrollColumn(
            modifier = Modifier.padding(insets),
            maxWidth = 760.dp,
            state = bodyScroll,
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            OutlinedTextField(
                value = name,
                onValueChange = { name = it },
                label = { Text(stringResource(R.string.containers_f_alias)) },
                singleLine = true,
                enabled = !busy,
                modifier = Modifier.fillMaxWidth().fieldFeedback(),
            )
            SourceField(vm = vm, source = source, enabled = !busy, onPick = { browseOpen = true }, onChange = { source = it })
            OutlinedTextField(
                value = dns,
                onValueChange = { dns = it },
                label = { Text(stringResource(R.string.containers_f_dns)) },
                singleLine = true,
                enabled = !busy,
                modifier = Modifier.fillMaxWidth().fieldFeedback(),
            )
            OutlinedTextField(
                value = shell,
                onValueChange = { shell = it },
                label = { Text("shell") },
                singleLine = true,
                enabled = !busy,
                modifier = Modifier.fillMaxWidth().fieldFeedback(),
            )
            OutlinedTextField(
                // 只有 UML 模式能配置 shell 用户；类 chroot 固定 root，不可编辑
                value = if (uml) user else "root",
                onValueChange = { user = it },
                label = { Text(stringResource(R.string.containers_f_user)) },
                placeholder = { Text(stringResource(R.string.containers_f_user_ph)) },
                singleLine = true,
                enabled = !busy && uml,
                modifier = Modifier.fillMaxWidth().fieldFeedback(),
            )
            // 内存只对 UML 有效：滑块上下限由设备总内存预留给 Android 后的预算决定
            AnimatedVisibility(visible = uml) {
                Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    Row(
                        Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text(
                            stringResource(R.string.containers_f_mem),
                            style = MaterialTheme.typography.labelLarge,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                        AnimatedTextButton(
                            onClick = {
                                memEditValue = formatMemForUnit(memEffective, memUnit)
                                memEditUnit = memUnit
                                memEditOpen = true
                            },
                            enabled = !busy,
                            contentPadding = PaddingValues(horizontal = 8.dp, vertical = 0.dp),
                        ) {
                            Text(
                                "${formatMemForUnit(memEffective, memUnit)} ${memUnit.label}",
                                style = MaterialTheme.typography.titleMedium,
                                fontWeight = FontWeight.SemiBold,
                            )
                        }
                    }
                    ExpressiveSlider(
                        value = memEffective.toFloat(),
                        onValueChange = { memMb = it.toInt() },
                        enabled = !busy && memUpper > memMin,
                        valueRange = memMin.toFloat()..memUpper.toFloat(),
                        steps = memSteps,
                    )
                    Text(
                        stringResource(R.string.containers_f_mem_range, memMin, memUpper),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
            AnimatedVisibility(visible = uml) {
                Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    Row(
                        Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text(
                            stringResource(R.string.containers_f_cpus),
                            style = MaterialTheme.typography.labelLarge,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                        Text(
                            stringResource(R.string.containers_f_cpus_value, cpuEffective),
                            style = MaterialTheme.typography.titleMedium,
                            fontWeight = FontWeight.SemiBold,
                        )
                    }
                    ExpressiveSlider(
                        value = cpuEffective.toFloat(),
                        onValueChange = { cpus = it.toInt() },
                        enabled = !busy && cpuMax > 1,
                        valueRange = 1f..cpuMax.toFloat(),
                        steps = cpuSteps,
                    )
                }
            }
            PortsField(ports = ports, onChange = { ports = it })
            InitField(init = init, onChange = { init = it })
            SharesField(vm = vm, shares = shares, onChange = { shares = it })
            // 三个开关统一「功能名在左、开关在右」，同组紧排、行间用细线分隔
            ExpressiveSwitchRow(
                title = stringResource(R.string.containers_f_net_title),
                checked = net,
                onCheckedChange = { net = it },
                enabled = !busy,
            )
            ExpressiveDivider()
            HardwareDevSwitch(
                checked = openDev,
                onCheckedChange = { openDev = it },
                enabled = !busy && !uml,
            )
            ExpressiveDivider()
            UmlSwitch(
                checked = uml,
                installer = vm.container.installer,
                updater = vm.container.updater,
                rootfs = source,
                vm = vm,
                onCheckedChange = { want ->
                    uml = want
                    if (want) {
                        openDev = false
                    } else {
                        // 关掉 UML 后只能用 arun 与 root：原版服务管理器、自定义用户、内存与核数一并复位
                        nativeInit = false
                        umlSwap = true
                        user = ""
                        memMb = 0
                        cpus = 0
                        if (init.isBlank()) init = Paths.ARUN_INIT_CMD
                    }
                },
                enabled = !busy,
            )
            // UML 关闭时保留分隔线；开启时内核区块与内存/CPU 区块同款裸区块，不套卡片
            if (!uml) {
                ExpressiveDivider()
            }
            // UML 开启时显示内核区块：左标签+右状态，下面是说明与操作按钮（走表单原生样式）
            AnimatedVisibility(visible = uml) {
                UmlKernelCard(
                    installer = vm.container.installer,
                    updater = vm.container.updater,
                    framed = false,
                    rootfs = source,
                    vm = vm,
                    modifier = Modifier.padding(top = 4.dp),
                )
            }
            ExpressiveSwitchRow(
                title = stringResource(R.string.containers_f_native_init_title),
                checked = nativeInit,
                onCheckedChange = { want ->
                    nativeInit = want
                    if (want && init == Paths.ARUN_INIT_CMD) init = ""
                    if (!want && init.isBlank()) init = Paths.ARUN_INIT_CMD
                },
                enabled = !busy && uml,
            )
            ExpressiveDivider()
            ExpressiveSwitchRow(
                title = stringResource(R.string.containers_f_uml_swap_title),
                checked = umlSwap,
                onCheckedChange = { umlSwap = it },
                enabled = !busy && uml,
            )
            UnpackProgress(busy, unpackPercent, unpackLines, logScroll)
            Row(
                Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(12.dp, Alignment.End),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                AnimatedTextButton(onClick = onBack, enabled = !busy) {
                    Text(stringResource(R.string.containers_cancel))
                }
                AnimatedButton(
                    enabled = !busy && name.isNotBlank() && source.isNotBlank(),
                    onClick = {
                        busy = true
                        unpackPercent = null
                        unpackLines.clear()
                        scope.launch {
                            val res = saveProfile(
                                vm = vm,
                                name = if (defaults.replacing != null) name.trim() else name,
                                source = source,
                                net = net,
                                openDev = openDev,
                                uml = uml,
                                nativeInit = nativeInit,
                                umlSwap = umlSwap,
                                memMb = if (uml) memEffective else 0,
                                cpus = if (uml) cpuEffective else 0,
                                dns = dns,
                                shell = shell,
                                user = if (uml) user else "",
                                ports = ports.joinToString(","),
                                init = init,
                                shares = shares,
                                replacing = defaults.replacing,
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
                            onSaved(defaults.successText)
                        }
                    },
                ) { Text(defaults.submitLabel) }
            }
        }
    }
}

/** 来源输入框：浏览按钮放尾部图标槽，单独占一列会把输入框挤成半宽。 */
@Composable
private fun SourceField(
    vm: AboxViewModel,
    source: String,
    enabled: Boolean = true,
    onChange: (String) -> Unit,
    onPick: () -> Unit,
) {
    OutlinedTextField(
        value = source,
        onValueChange = onChange,
        enabled = enabled,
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
