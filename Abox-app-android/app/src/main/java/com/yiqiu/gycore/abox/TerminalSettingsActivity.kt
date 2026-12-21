package com.yiqiu.gycore.abox

import android.os.Bundle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.appcompat.app.AppCompatActivity
import com.yiqiu.gycore.abox.ui.screens.TerminalSettingsScreen
import com.yiqiu.gycore.abox.ui.theme.AboxTheme

/**
 * 终端设置：独立 Activity，从设置页的「终端设置」进入。
 *
 * 以前它是设置页里的一个 AlertDialog，正文比一屏长、四组选项全塞在弹窗内；
 * 拆成整页后走主界面同一套主题与卡片布局，返回手势就是退出这一页。
 *
 * 只读 app 的 theme 用于配色，不挂 AboxViewModel：这页唯一的副作用是写 TermPrefs
 * 那层 SharedPreferences，跟 cli / shell 没有任何关系。
 */
class TerminalSettingsActivity : AppCompatActivity() {

    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge()
        super.onCreate(savedInstanceState)
        val settings = (application as AboxApplication).container.settings.load()
        setContent {
            AboxTheme(themeMode = settings.theme, themeColor = settings.themeColor) {
                TerminalSettingsScreen(onBack = { finish() })
            }
        }
    }
}
