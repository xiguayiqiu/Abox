package com.yiqiu.gycore.abox.ui

import android.app.Application
import android.content.Context
import android.content.Intent
import androidx.core.content.pm.ShortcutInfoCompat
import androidx.core.content.pm.ShortcutManagerCompat
import androidx.core.graphics.drawable.IconCompat
import com.yiqiu.gycore.abox.TerminalShortcutActivity
import androidx.lifecycle.AndroidViewModel
import com.yiqiu.gycore.abox.AboxApplication
import com.yiqiu.gycore.abox.Container
import com.yiqiu.gycore.abox.abox.VmEnv
import com.yiqiu.gycore.abox.abox.VmRow
import com.yiqiu.gycore.abox.abox.VmStartRequest
import com.yiqiu.gycore.abox.abox.VmStatus
import com.yiqiu.gycore.abox.core.AboxCompat
import com.yiqiu.gycore.abox.core.LogLine
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.core.Outcome
import com.yiqiu.gycore.abox.core.Settings
import com.yiqiu.gycore.abox.terminal.AboxEnv
import com.yiqiu.gycore.abox.terminal.TerminalActivity
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

/**
 * 界面共享的状态根，对应 Wails 版的 store.ts：设置、一次性提示、实时日志订阅。
 * 服务层不放在这里持有以外的位置，避免界面里再长出第二套业务。
 */
class AboxViewModel(app: Application) : AndroidViewModel(app) {

    val container: Container = (app as AboxApplication).container

    private val _settings = MutableStateFlow(container.settings.load())
    val settings: StateFlow<Settings> = _settings.asStateFlow()

    private val _message = MutableStateFlow<String?>(null)
    val message: StateFlow<String?> = _message.asStateFlow()

    init {
        container.settings.onChange { _settings.value = it }
    }

    fun setMessage(text: String?) {
        _message.value = text
    }

    /** 保存设置并让 su / abox 的探测缓存失效——改了路径就得重新探。 */
    fun updateSettings(transform: (Settings) -> Settings) {
        val next = transform(_settings.value)
        container.settings.saveBlocking(next)
        container.onSettingsChanged()
    }

    val logs: kotlinx.coroutines.flow.SharedFlow<LogLine> get() = container.logs.lines

    private val _env = MutableStateFlow<com.yiqiu.gycore.abox.abox.EnvSummary?>(null)
    /** 状态页「环境」卡片的数据源。 */
    val env: StateFlow<com.yiqiu.gycore.abox.abox.EnvSummary?> = _env.asStateFlow()

    private val _envLoading = MutableStateFlow(false)
    val envLoading: StateFlow<Boolean> = _envLoading.asStateFlow()

    /**
     * 重新探一次设备上的 abox。
     *
     * 放在 ViewModel 而不是状态页卡片里，是因为安装卡片的「重新检查」也必须刷它：
     * 两张卡片各自探各自的，装完就会出现「安装卡片说已安装、环境卡片说未找到」，
     * 一屏上互相打脸（用户就是这么报上来的）。
     */
    suspend fun refreshEnv() {
        _envLoading.value = true
        val res = container.cli.info()
        _env.value = res.data
        _aboxOutdated.value = res.data?.let { AboxCompat.tooOld(it.version) } == true
        if (res.error != null) setMessage(res.error)
        _envLoading.value = false
    }

    private val _aboxOutdated = MutableStateFlow(false)
    /** 设备上的 abox 低于 [com.yiqiu.gycore.abox.core.AboxCompat.MIN_ABOX_VERSION]。 */
    val aboxOutdated: StateFlow<Boolean> = _aboxOutdated.asStateFlow()

    private val _installTick = MutableStateFlow(0)
    /** 安装卡片的「重新检查」信号：从版本过旧弹窗里重装成功后，卡片上的版本也要跟着变。 */
    val installTick: StateFlow<Int> = _installTick.asStateFlow()

    private val _aboxUpgrading = MutableStateFlow(false)
    val aboxUpgrading: StateFlow<Boolean> = _aboxUpgrading.asStateFlow()

    private val _rootAvailable = MutableStateFlow<Boolean?>(null)
    /** 设备有没有可用的 root（su 探测结果）；null = 还没探过。 */
    val rootAvailable: StateFlow<Boolean?> = _rootAvailable.asStateFlow()

    /** 探一次设备有没有 root。 */
    suspend fun refreshRoot() {
        val st = container.settings.load()
        _rootAvailable.value = container.shell.su(st).first.isNotEmpty()
    }

    /**
     * 用 APK 内置的那份二进制重装一次——「暂不升级」之后想升，设置页的安装卡片也有同一颗按钮。
     *
     * 只换文件，不动任何实例：正在跑的 holder 还是旧进程，得 stop 后重起才吃到新代码，
     * 这句必须说清楚，否则用户会以为装完立刻生效，然后回来报「升级了还是没变化」。
     */
    suspend fun upgradeAbox() {
        if (_aboxUpgrading.value) return
        _aboxUpgrading.value = true
        val res = runCatching { container.installer.install() }.getOrNull()
        _aboxUpgrading.value = false
        if (res == null || !res.ok) {
            setMessage(res?.error ?: "")
        } else {
            refreshEnv()
            _installTick.value += 1
            setMessage(container.tr[R.string.abox_upgraded_restart_hint])
        }
    }

    private val _otherTerminals = MutableStateFlow<com.yiqiu.gycore.abox.guide.OtherTerminalsReport?>(null)
    val otherTerminals: StateFlow<com.yiqiu.gycore.abox.guide.OtherTerminalsReport?> = _otherTerminals.asStateFlow()

    private val _otherTerminalsLoading = MutableStateFlow(false)
    val otherTerminalsLoading: StateFlow<Boolean> = _otherTerminalsLoading.asStateFlow()

    /** 「其它终端里用 abox」体检：一次 su 往返，读管理器的 PATH 与授权表。 */
    suspend fun refreshOtherTerminals() {
        _otherTerminalsLoading.value = true
        val res = container.otherTerminals.probe()
        _otherTerminals.value = res.data
        if (res.error != null) setMessage(res.error)
        _otherTerminalsLoading.value = false
    }

    /** 打开内置终端；instance 为空时由入口页先列实例让人挑。 */
    fun openTerminal(instance: String, session: Int = -1) {
        val ctx = getApplication<Application>()
        AboxEnv.resetCaches()
        val intent = Intent(ctx, TerminalShortcutActivity::class.java)
            .putExtra(TerminalShortcutActivity.EXTRA_NAME, instance)
            .putExtra(TerminalShortcutActivity.EXTRA_SESSION, session)
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        ctx.startActivity(intent)
    }

    // ==================== 虚拟机（abox vm） ====================
    // 状态放在这里而不是页面里：装完运行时、启停完虚拟机之后要一起刷，
    // 页面各自探各自的就会出现「运行时卡片说装好了、列表说没有」这种自相矛盾。

    private val _vmEnv = MutableStateFlow<VmEnv?>(null)
    /** `abox vm env -j` 的结论；null 表示还没探过。 */
    val vmEnv: StateFlow<VmEnv?> = _vmEnv.asStateFlow()

    private val _vmEnvError = MutableStateFlow("")
    /**
     * `abox vm env` 本身失败时的原因（设备上的 abox 太旧、不认识 vm 子命令，
     * 或根本找不到二进制）。界面据此给出「重装 abox 二进制」而不是一直显示「检查中」。
     */
    val vmEnvError: StateFlow<String> = _vmEnvError.asStateFlow()

    private val _vmEnvLoading = MutableStateFlow(false)
    val vmEnvLoading: StateFlow<Boolean> = _vmEnvLoading.asStateFlow()

    private val _vms = MutableStateFlow<List<VmRow>>(emptyList())
    val vms: StateFlow<List<VmRow>> = _vms.asStateFlow()

    private val _vmListError = MutableStateFlow("")
    /** 列表刷不出来时的原因（设备上的 abox 还不认识 vm 子命令之类），空串表示没有。 */
    val vmListError: StateFlow<String> = _vmListError.asStateFlow()

    private val _vmLoading = MutableStateFlow(false)
    val vmLoading: StateFlow<Boolean> = _vmLoading.asStateFlow()

    private val _vmBusy = MutableStateFlow("")
    /** 正在操作的那台虚拟机（空串 = 没有）；界面上用它禁用按钮。 */
    val vmBusy: StateFlow<String> = _vmBusy.asStateFlow()

    /** APK 里有没有内置 QEMU 运行时（没跑 `make qemu` 的构建是 false）。 */
    val qemuEmbedded: Boolean get() = container.installer.hasEmbeddedQemu()

    suspend fun refreshVmEnv() {
        _vmEnvLoading.value = true
        val res = container.cli.vmEnv()
        _vmEnv.value = res.data
        _vmEnvError.value = if (res.data == null) (res.error ?: "") else ""
        _vmEnvLoading.value = false
    }

    suspend fun refreshVms(all: Boolean) {
        _vmLoading.value = true
        val res = container.cli.vms(all)
        _vms.value = res.data ?: emptyList()
        _vmListError.value = res.error ?: ""
        _vmLoading.value = false
    }

    suspend fun startVm(req: VmStartRequest): Outcome<Unit> {
        _vmBusy.value = req.name
        val res = container.cli.vmStart(req)
        _vmBusy.value = ""
        return res
    }

    suspend fun stopVm(
        name: String,
        force: Boolean = false,
        forget: Boolean = false,
        deleteImage: Boolean = false,
    ): Outcome<Unit> {
        _vmBusy.value = name
        val res = container.cli.vmStop(name, force, forget, deleteImage)
        _vmBusy.value = ""
        return res
    }

    suspend fun vmStatus(name: String): Outcome<VmStatus> = container.cli.vmStatus(name)

    /** 把内置的 QEMU 运行时解到 /data/local/abox/qemu；装完连 env 一起刷。 */
    suspend fun installQemu(): Outcome<String> {
        _vmEnvLoading.value = true
        val res = container.installer.installQemu()
        _vmEnvLoading.value = false
        if (res.ok) refreshVmEnv() else setMessage(res.error ?: "")
        return res
    }

    /**
     * 卸载 QEMU 运行时：先确认没有虚拟机在跑，再删 /data/local/abox/qemu。
     *
     * 在跑的 QEMU 进程已把运行时加载进内存，删目录不影响它，但卸载期间新起的虚拟机
     * 只会失败——所以先挡掉在跑的，剩下交给 Installer 的删除脚本。
     */
    suspend fun uninstallQemu(): Outcome<String> {
        val list = container.cli.vms(true)
        val running = list.data?.filter { it.state == "running" } ?: emptyList()
        if (running.isNotEmpty()) {
            val names = running.joinToString(", ") { it.name }
            setMessage(container.tr[R.string.vm_uninstall_running, names])
            return Outcome.fail(container.tr[R.string.vm_uninstall_running, names])
        }
        _vmEnvLoading.value = true
        val res = container.installer.uninstallQemu()
        _vmEnvLoading.value = false
        if (res.ok) {
            refreshVmEnv()
            setMessage(res.message ?: "")
        } else {
            setMessage(res.error ?: "")
        }
        return res
    }

    /**
     * 打开虚拟机的控制台（virtio-console / hvc0）：`abox vm console -n <别名>`。
     *
     * 走的是内置终端**同一条**路径（TerminalActivity 起 `su -c …` 的裸管道会话），
     * 只是命令换成 vm console——终端模块按 EXTRA_VM_CONSOLE 切命令，
     * 不另起一套界面。终端网格尺寸由 TerminalActivity 实时经 `abox vm resize` 推给客户机。
     */
    fun openVmConsole(name: String) {
        val ctx = getApplication<Application>()
        AboxEnv.resetCaches()
        ctx.startActivity(
            Intent(ctx, TerminalActivity::class.java)
                .putExtra(TerminalActivity.EXTRA_VM_CONSOLE, name)
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
        )
    }

    /**
     * 把「Abox 终端」钉到桌面：装一个 APK、桌面上有两个入口，用起来像两个 App。
     *
     * 只能钉自己的图标——launcher 不允许应用替别的包创建快捷方式，
     * 所以真正的独立 APK 才需要伴生安装；内置之后不需要那套。
     */
    fun pinTerminalShortcut(context: Context): PinResult {
        if (!ShortcutManagerCompat.isRequestPinShortcutSupported(context)) {
            return PinResult.UNSUPPORTED
        }
        val intent = Intent(context, TerminalShortcutActivity::class.java)
            .setAction(Intent.ACTION_VIEW)
            .setPackage(context.packageName)
        // 快捷方式的 id 一旦发布就不能改：桌面按 id 认已钉的那颗，换名等于凭空多出一个、
        // 旧的还点不动。独立终端 App 删掉了，这个字符串照旧留着。
        val shortcut = ShortcutInfoCompat.Builder(context, "abox-terminal")
            .setShortLabel(context.getString(R.string.terminal_entry_label))
            .setIcon(IconCompat.createWithResource(context, R.drawable.abox_logo))
            .setIntent(intent)
            .build()
        return if (ShortcutManagerCompat.requestPinShortcut(context, shortcut, null)) PinResult.REQUESTED
        else PinResult.FAILED
    }

    enum class PinResult { REQUESTED, UNSUPPORTED, FAILED }
}
