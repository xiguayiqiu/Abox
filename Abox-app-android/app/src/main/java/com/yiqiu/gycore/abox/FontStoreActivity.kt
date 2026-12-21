package com.yiqiu.gycore.abox

import android.content.Context
import android.content.Intent
import android.os.Bundle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.appcompat.app.AppCompatActivity
import com.yiqiu.gycore.abox.ui.screens.FontStoreScreen
import com.yiqiu.gycore.abox.ui.theme.AboxTheme

/**
 * 下载字体页：独立 Activity，从终端设置页的「下载字体」那行进（做法同 [SpecialKeysActivity]）。
 *
 * 清单要展示体积、进度、样张预览，还要一个「去授权」的动作，塞进终端设置那张卡片会把
 * 整页节奏挤乱；独立一页也才接得住从系统设置页授权回来后的重读。
 */
class FontStoreActivity : AppCompatActivity() {

    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge()
        super.onCreate(savedInstanceState)
        val settings = (application as AboxApplication).container.settings.load()
        setContent {
            AboxTheme(themeMode = settings.theme, themeColor = settings.themeColor) {
                FontStoreScreen(onBack = { finish() })
            }
        }
    }

    companion object {
        /** 跳转入口收在这儿：调用点只写 `startActivity(FontStoreActivity.intent(context))`。 */
        fun intent(context: Context): Intent = Intent(context, FontStoreActivity::class.java)
    }
}
