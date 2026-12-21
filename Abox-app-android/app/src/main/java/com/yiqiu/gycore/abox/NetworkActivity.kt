package com.yiqiu.gycore.abox

import android.content.Context
import android.content.Intent
import android.os.Bundle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.viewModels
import androidx.appcompat.app.AppCompatActivity
import com.yiqiu.gycore.abox.ui.AboxViewModel
import com.yiqiu.gycore.abox.ui.screens.NetworkScreen
import com.yiqiu.gycore.abox.ui.theme.AboxTheme

/**
 * 一个容器的网络页：从容器卡片的「网络」进入。
 *
 * 与服务页同一个形状——要经 su 发命令进容器读 /proc/net，所以用 ViewModel 复用现成的
 * 调用面，而不是自己再起一套 su 逻辑。alias 由 Intent 传入。
 */
class NetworkActivity : AppCompatActivity() {

    private val vm: AboxViewModel by viewModels()

    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge()
        super.onCreate(savedInstanceState)
        val alias = intent.getStringExtra(EXTRA_ALIAS).orEmpty()
        setContent {
            AboxTheme(themeMode = vm.settings.value.theme, themeColor = vm.settings.value.themeColor) {
                NetworkScreen(vm = vm, alias = alias, onBack = { finish() })
            }
        }
    }

    companion object {
        private const val EXTRA_ALIAS = "alias"

        fun intent(context: Context, alias: String): Intent =
            Intent(context, NetworkActivity::class.java).putExtra(EXTRA_ALIAS, alias)
    }
}
