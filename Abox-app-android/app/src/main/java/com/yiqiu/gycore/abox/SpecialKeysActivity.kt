package com.yiqiu.gycore.abox

import android.content.Context
import android.content.Intent
import android.os.Bundle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.appcompat.app.AppCompatActivity
import com.yiqiu.gycore.abox.ui.screens.SpecialKeysScreen
import com.yiqiu.gycore.abox.ui.theme.AboxTheme

/**
 * 特殊按键编辑页：独立 Activity，从终端设置页的「特殊按键」那行进。
 *
 * 键位表行数不固定，一颗键要增、删、上下移，还要一个三输入框的弹窗——这套东西塞不进
 * [TerminalSettingsActivity] 那张卡片，也塞不进 AlertDialog（表单叠表单，返回手势到底关哪层
 * 说不清）。跟终端设置同一套做法：整页、走主界面主题、返回手势就是退出这一页。
 *
 * 数据只在 `TermPrefs.specialKeys` 那层 SharedPreferences 里（JSON 字符串），
 * 写盘由 [SpecialKeysScreen] 每次改动即时做；`:terminal` 那侧在 onResume 重读，
 * 所以没有回调通道也照样生效。
 */
class SpecialKeysActivity : AppCompatActivity() {

    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge()
        super.onCreate(savedInstanceState)
        val settings = (application as AboxApplication).container.settings.load()
        setContent {
            AboxTheme(themeMode = settings.theme, themeColor = settings.themeColor) {
                SpecialKeysScreen(onBack = { finish() })
            }
        }
    }

    companion object {
        /** 跳转入口收在这儿：调用点只写 `startActivity(SpecialKeysActivity.intent(context))`。 */
        fun intent(context: Context): Intent = Intent(context, SpecialKeysActivity::class.java)
    }
}
