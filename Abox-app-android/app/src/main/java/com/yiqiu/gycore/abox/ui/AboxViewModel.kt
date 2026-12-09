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
import com.yiqiu.gycore.abox.core.LogLine
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.core.Settings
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
        if (res.error != null) setMessage(res.error)
        _envLoading.value = false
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
        val intent = Intent(ctx, TerminalShortcutActivity::class.java)
            .putExtra(TerminalShortcutActivity.EXTRA_NAME, instance)
            .putExtra(TerminalShortcutActivity.EXTRA_SESSION, session)
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        ctx.startActivity(intent)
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
