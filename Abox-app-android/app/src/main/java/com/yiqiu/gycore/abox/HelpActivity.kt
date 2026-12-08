package com.yiqiu.gycore.abox

import android.os.Bundle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.appcompat.app.AppCompatActivity
import com.yiqiu.gycore.abox.ui.screens.HelpScreen
import com.yiqiu.gycore.abox.ui.theme.AboxTheme

/**
 * 帮助页：独立 Activity，从首页工具栏的问号进入。
 *
 * 和终端设置页一样只读 app 的 theme 用于配色，不挂 AboxViewModel——
 * 这一页不探测设备，也不该因为「顺手拿个 VM」在没同意的状态下发出 su 调用。
 */
class HelpActivity : AppCompatActivity() {

    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge()
        super.onCreate(savedInstanceState)
        val theme = (application as AboxApplication).container.settings.load().theme
        setContent {
            AboxTheme(themeMode = theme) {
                HelpScreen(onBack = { finish() })
            }
        }
    }
}
