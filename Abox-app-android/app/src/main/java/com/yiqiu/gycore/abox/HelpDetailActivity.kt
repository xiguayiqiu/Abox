package com.yiqiu.gycore.abox

import android.content.Context
import android.content.Intent
import android.os.Bundle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.annotation.StringRes
import androidx.appcompat.app.AppCompatActivity
import com.yiqiu.gycore.abox.ui.screens.HelpDetailScreen
import com.yiqiu.gycore.abox.ui.screens.helpTopicFor
import com.yiqiu.gycore.abox.ui.theme.AboxTheme

/**
 * 帮助详情页：从帮助列表点一条问题进来。
 *
 * 外壳与 [ProgramHelpActivity] 同款——整页、走主界面主题、返回即退出，
 * 不挂 AboxViewModel：这页只读文案，不探测设备，也不该顺手发出 su 调用。
 *
 * 条目靠问题的字符串资源 id 传进来（[EXTRA_TOPIC]），不靠列表下标：
 * 下标会随条目增删改序而错位，资源 id 至少在同一版 APK 里是自洽的。
 */
class HelpDetailActivity : AppCompatActivity() {

    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge()
        super.onCreate(savedInstanceState)
        val topic = helpTopicFor(intent.getIntExtra(EXTRA_TOPIC, 0))
        if (topic == null) {
            finish()
            return
        }
        val settings = (application as AboxApplication).container.settings.load()
        setContent {
            AboxTheme(themeMode = settings.theme, themeColor = settings.themeColor) {
                HelpDetailScreen(topic = topic, onBack = { finish() })
            }
        }
    }

    companion object {
        private const val EXTRA_TOPIC = "topic"

        fun intent(context: Context, @StringRes question: Int): Intent =
            Intent(context, HelpDetailActivity::class.java).putExtra(EXTRA_TOPIC, question)
    }
}
