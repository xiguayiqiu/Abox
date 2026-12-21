package com.yiqiu.gycore.abox

import android.content.Context
import android.content.Intent
import android.os.Bundle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.viewModels
import androidx.appcompat.app.AppCompatActivity
import com.yiqiu.gycore.abox.ui.AboxViewModel
import com.yiqiu.gycore.abox.ui.screens.ServicesScreen
import com.yiqiu.gycore.abox.ui.theme.AboxTheme

/**
 * 容器内的服务管理页（arun）：从容器卡片的「服务」进入。
 *
 * 与其他独立页不同，这里**要**用 ViewModel：这一页的每个动作都要经 su 发命令进容器，
 * 复用 vm.container.cli 而不是自己再拼一套 su 逻辑。alias 由 Intent 传入——
 * 实例名是这个页的唯一输入。
 */
class ServicesActivity : AppCompatActivity() {

    private val vm: AboxViewModel by viewModels()

    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge()
        super.onCreate(savedInstanceState)
        val alias = intent.getStringExtra(EXTRA_ALIAS).orEmpty()
        setContent {
            AboxTheme(themeMode = vm.settings.value.theme, themeColor = vm.settings.value.themeColor) {
                ServicesScreen(vm = vm, alias = alias, onBack = { finish() })
            }
        }
    }

    companion object {
        private const val EXTRA_ALIAS = "alias"

        fun intent(context: Context, alias: String): Intent =
            Intent(context, ServicesActivity::class.java).putExtra(EXTRA_ALIAS, alias)
    }
}
