package com.yiqiu.gycore.abox

import android.content.Context
import android.content.Intent
import android.os.Bundle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.appcompat.app.AppCompatActivity
import com.yiqiu.gycore.abox.ui.screens.ProgramHelpScreen
import com.yiqiu.gycore.abox.ui.theme.AboxTheme

/**
 * 「如何管理容器里的程序」参考页：从帮助页的那条目进来。
 *
 * 外壳与 [SpecialKeysHelpActivity] 同款——整页、走主界面主题、返回即退出，
 * 不挂 AboxViewModel：这页只讲怎么配，不替用户改容器，也不该顺手发出 su 调用。
 */
class ProgramHelpActivity : AppCompatActivity() {

    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge()
        super.onCreate(savedInstanceState)
        val settings = (application as AboxApplication).container.settings.load()
        setContent {
            AboxTheme(themeMode = settings.theme, themeColor = settings.themeColor) {
                ProgramHelpScreen(onBack = { finish() })
            }
        }
    }

    companion object {
        fun intent(context: Context): Intent = Intent(context, ProgramHelpActivity::class.java)
    }
}
