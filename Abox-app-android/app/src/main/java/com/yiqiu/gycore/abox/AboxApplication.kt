package com.yiqiu.gycore.abox

import android.app.Application
import com.yiqiu.gycore.abox.abox.AboxCli
import com.yiqiu.gycore.abox.cloud.CloudService
import com.yiqiu.gycore.abox.core.LogBus
import com.yiqiu.gycore.abox.core.SettingsStore
import com.yiqiu.gycore.abox.core.Language
import com.yiqiu.gycore.abox.core.Tr
import com.yiqiu.gycore.abox.guide.OtherTerminals
import com.yiqiu.gycore.abox.install.EmbeddedAssets
import com.yiqiu.gycore.abox.install.Installer
import com.yiqiu.gycore.abox.profile.ProfileStore
import com.yiqiu.gycore.abox.root.AboxBin
import com.yiqiu.gycore.abox.root.RootShell
import com.yiqiu.gycore.abox.update.AppUpdater
import com.yiqiu.gycore.abox.fonts.StoragePerm
import com.yiqiu.gycore.abox.terminal.AboxUserDirs
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch

/** 手工装配，全部单例：这个 App 没有数据库、没有网络层框架，DI 框架是多余的依赖。 */
class Container(app: Application) {
    val tr = Tr(app)
    val logs = LogBus()
    val settings = SettingsStore(app)
    val shell = RootShell(settings, tr)
    val bin = AboxBin(shell, settings)
    val assets = EmbeddedAssets(app)
    val cli = AboxCli(shell, bin, tr)
    val installer = Installer(shell, bin, settings, logs, assets, tr)
    val profiles = ProfileStore(app, tr)
    val updater = AppUpdater(app, shell, settings, tr, logs)
    val cloud = CloudService(app, shell, logs)
    val otherTerminals = OtherTerminals(app, shell, settings, tr)
    val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)

    /** 设置变更后要重跑的探测缓存，和 Wails 版 ResetSuCache 同一语义。 */
    fun onSettingsChanged() {
        shell.resetSuCache()
        bin.resetCache()
    }
}

class AboxApplication : Application() {

    lateinit var container: Container
        private set

    override fun onCreate() {
        super.onCreate()
        container = Container(this)
        // 从 Wails 版覆盖安装上来时，settings.json 里可能存过显式语言；系统那边还是空的话补设一次。
        // 语言以 settings.json 为准往 AppCompat 落一次（apply 内部幂等，已经是那个值就不动）
        Language.syncFromSettings(container.settings.load().language)
        // 已经有存储权限的（升级上来的设备）开 App 时补齐 Fonts/Background，不等用户去翻设置页
        if (StoragePerm.hasAccess(this)) {
            container.scope.launch(Dispatchers.IO) { AboxUserDirs.ensure() }
        }
    }
}
