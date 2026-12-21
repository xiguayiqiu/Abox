package com.yiqiu.gycore.abox

import android.content.Context
import android.content.Intent
import android.os.Bundle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.appcompat.app.AppCompatActivity
import com.yiqiu.gycore.abox.ui.screens.SpecialKeysHelpScreen
import com.yiqiu.gycore.abox.ui.theme.AboxTheme

/**
 * 全键盘映射参考页：从特殊按键编辑页右上角的帮助按钮进来。
 *
 * 外壳与 [SpecialKeysActivity] 同款——整页、走主界面主题、返回就是退出。
 * 内容不放成段的说明：表在 `Keymap` 里，两端共用一份。
 */
class SpecialKeysHelpActivity : AppCompatActivity() {

    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge()
        super.onCreate(savedInstanceState)
        val settings = (application as AboxApplication).container.settings.load()
        setContent {
            AboxTheme(themeMode = settings.theme, themeColor = settings.themeColor) {
                SpecialKeysHelpScreen(onBack = { finish() })
            }
        }
    }

    companion object {
        fun intent(context: Context): Intent = Intent(context, SpecialKeysHelpActivity::class.java)
    }
}
