package com.yiqiu.gycore.abox

import android.content.Intent
import android.os.Bundle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.appcompat.app.AppCompatActivity
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.platform.LocalContext
import androidx.lifecycle.viewmodel.compose.viewModel
import com.yiqiu.gycore.abox.core.SettingsIssue
import com.yiqiu.gycore.abox.terminal.TermPrefs
import com.yiqiu.gycore.abox.ui.AboxApp
import com.yiqiu.gycore.abox.ui.AboxViewModel
import com.yiqiu.gycore.abox.ui.components.StoragePermPrompt
import com.yiqiu.gycore.abox.fonts.StoragePerm
import com.yiqiu.gycore.abox.terminal.AboxUserDirs
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import com.yiqiu.gycore.abox.ui.theme.AboxTheme

/**
 * 主界面：状态栏/导航栏一律 edge-to-edge，由 Compose 侧的 windowInsets 让内容避让，
 * 不再像 WebView 版那样靠 CSS 猜高度。
 *
 * 欢迎流程不再在这里画：它是两个独立 Activity（[WelcomeActivity] / [ConsentActivity]），
 * 条件没解除就进不去主界面——AboxApp 在 pending 期间只占一屏空白，
 * 因为三个主页面一挂上就会发 cli.info() 那次 su 调用。
 */
class MainActivity : AppCompatActivity() {

    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge()
        super.onCreate(savedInstanceState)
        val container = (application as AboxApplication).container
        setContent {
            val context = LocalContext.current
            val vm: AboxViewModel = viewModel()
            val settings by vm.settings.collectAsState()
            // SettingsStore 不持有 LogBus（构造点在 AboxApplication，本轮不动那个文件），
            // 读盘异常先进它自己的 sticky StateFlow，这里补一笔到日志总线，session = settings。
            LaunchedEffect(container) {
                container.settings.problem.collect { p ->
                    p ?: return@collect
                    val kind = if (p.issue == SettingsIssue.RECOVERED_FROM_BACKUP) "info" else "fail"
                    container.logs.emit(SETTINGS_LOG_SESSION, kind, "${p.issue}: ${p.detail}")
                }
            }
            AboxTheme(themeMode = settings.theme, themeColor = settings.themeColor) {
                // 升级上来的设备 welcomeDone 已经是 true，WelcomeActivity 根本不会再起，
                // 这第一次提示只能在主界面兜住（判定与记账见 StoragePermPrompt）。
                StoragePermPrompt(
                    prefs = remember(context) { TermPrefs(context) },
                    enabled = settings.welcomeDone && settings.agreedAt.isNotEmpty(),
                )
                AboxApp(vm, onWelcomePending = { launchWelcomeFlow() })
            }
        }
    }

    override fun onResume() {
        super.onResume()
        // 有权限就补齐 Fonts/Background：≤10 的运行时授权没有 launcher 回调，
        // 回到主界面时补建最可靠；已有目录时 mkdirs 只是一次空操作
        val app = application as AboxApplication
        if (StoragePerm.hasAccess(this)) {
            app.container.scope.launch(Dispatchers.IO) { AboxUserDirs.ensure() }
        }
        launchWelcomeFlow()
    }

    /**
     * 拉起欢迎流程，只留这一个出口。
     *
     * 两条路径都会命中：onResume（冷启动、从流程里按返回退回来）和 AboxApp 里
     * `welcomePending` 的变化（从设置点「重新查看欢迎页」时 App 在前台，不会再走 onResume）。
     * 两边各自 startActivity 就会叠出两个 WelcomeActivity，各自再拉一个 ConsentActivity，
     * 用户看到的就是「开始之前」的同意页出现两次——同意完关掉一个，下面还压着一个。
     * 放在 onResume 而不是 Compose 里：从欢迎流程按返回退回来时条件依然成立，
     * 必须再把它拉起来，否则主界面就会在没同意的情况下渲染出来。
     */
    private fun launchWelcomeFlow() {
        val s = (application as AboxApplication).container.settings.load()
        if (!s.welcomeDone || s.agreedAt.isEmpty()) {
            if (!welcomeInFlight) {
                welcomeInFlight = true
                startActivity(Intent(this, WelcomeActivity::class.java))
            }
        } else {
            welcomeInFlight = false
        }
    }

    // 让「条件成立且没在前台」成为唯一的触发条件，避免 onResume 反复叠加同一个流程。
    override fun onStop() {
        super.onStop()
        welcomeInFlight = false
    }

    private var welcomeInFlight = false

    private companion object {
        const val SETTINGS_LOG_SESSION = "settings"
    }
}
