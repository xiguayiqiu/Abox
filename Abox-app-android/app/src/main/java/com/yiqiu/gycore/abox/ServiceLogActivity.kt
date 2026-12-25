package com.yiqiu.gycore.abox

import android.content.Context
import android.content.Intent
import android.os.Bundle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.viewModels
import androidx.appcompat.app.AppCompatActivity
import com.yiqiu.gycore.abox.ui.AboxViewModel
import com.yiqiu.gycore.abox.ui.screens.ServiceLogScreen
import com.yiqiu.gycore.abox.ui.theme.AboxTheme

/**
 * 单个服务的日志查看页：从服务管理页的「日志」进来。
 *
 * 与服务管理页同款：要经 su 发命令进容器读日志文件，所以复用 vm.container.cli。
 * alias 与服务名由 Intent 传入——这一页不列表，只显示一条服务的日志，
 * 标题直接是「日志 · <服务名>」，不需要再点一层弹窗。
 */
class ServiceLogActivity : BaseActivity() {

    private val vm: AboxViewModel by viewModels()

    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge()
        super.onCreate(savedInstanceState)
        val alias = intent.getStringExtra(EXTRA_ALIAS).orEmpty()
        val service = intent.getStringExtra(EXTRA_SERVICE).orEmpty()
        val nativeInit = intent.getBooleanExtra(EXTRA_NATIVE_INIT, false)
        setContent {
            AboxTheme(themeMode = vm.settings.value.theme, themeColor = vm.settings.value.themeColor) {
                ServiceLogScreen(vm = vm, alias = alias, service = service, nativeInit = nativeInit, onBack = { finish() })
            }
        }
    }

    companion object {
        private const val EXTRA_ALIAS = "alias"
        private const val EXTRA_SERVICE = "service"
        private const val EXTRA_NATIVE_INIT = "native_init"

        fun intent(context: Context, alias: String, service: String, nativeInit: Boolean = false): Intent =
            Intent(context, ServiceLogActivity::class.java)
                .putExtra(EXTRA_ALIAS, alias)
                .putExtra(EXTRA_SERVICE, service)
                .putExtra(EXTRA_NATIVE_INIT, nativeInit)
    }
}
