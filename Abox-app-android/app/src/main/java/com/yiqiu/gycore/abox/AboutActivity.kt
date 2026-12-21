package com.yiqiu.gycore.abox

import android.os.Build
import android.os.Bundle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.appcompat.app.AppCompatActivity
import com.yiqiu.gycore.abox.core.shanghaiTime
import com.yiqiu.gycore.abox.ui.screens.AboutScreen
import com.yiqiu.gycore.abox.ui.theme.AboxTheme

/**
 * 关于页：独立 Activity，从应用栏的「关于 Abox」进入。
 *
 * 和终端设置、帮助页同一个形状：edge-to-edge + `AboxTheme(settings.theme)`，
 * 不挂 AboxViewModel——这一页只读 APK 自己的版本与 settings 里的同意时间，
 * 顺手拿 VM 就会把 su 探测的口子带进来。检查更新用的是 app 级的 `container.updater`：
 * 它只走 GitHub Releases，不发 su 调用。
 */
class AboutActivity : AppCompatActivity() {

    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge()
        super.onCreate(savedInstanceState)
        val container = (application as AboxApplication).container
        val settings = container.settings.load()
        val info = runCatching {
            packageManager.getPackageInfo(packageName, 0)
        }.getOrNull()
        // versionCode 在 28 以下只有 int 版本，两个都取一次而不是押一边
        val code = when {
            info == null -> "—"
            Build.VERSION.SDK_INT >= Build.VERSION_CODES.P -> info.longVersionCode.toString()
            else -> @Suppress("DEPRECATION") info.versionCode.toString()
        }
        setContent {
            AboxTheme(themeMode = settings.theme, themeColor = settings.themeColor) {
                AboutScreen(
                    versionName = info?.versionName.orEmpty(),
                    versionCode = code,
                    updater = container.updater,
                    agreedAt = shanghaiTime(settings.agreedAt),
                    onBack = { finish() },
                    // 只清 welcomeDone 并退出本页：拉起欢迎流程仍然只有 MainActivity
                    // 那个带闸的出口，这里再 start 一次就是第二条路径、又会叠出两个流程。
                    onReopenWelcome = {
                        container.settings.saveBlocking(settings.copy(welcomeDone = false))
                        finish()
                    },
                )
            }
        }
    }
}
