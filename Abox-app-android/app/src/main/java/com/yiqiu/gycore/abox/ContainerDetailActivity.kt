package com.yiqiu.gycore.abox

import android.content.Context
import android.content.Intent
import android.os.Bundle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.viewModels
import androidx.appcompat.app.AppCompatActivity
import com.yiqiu.gycore.abox.ui.AboxViewModel
import com.yiqiu.gycore.abox.ui.screens.ContainerDetailScreen
import com.yiqiu.gycore.abox.ui.theme.AboxTheme

/**
 * 容器详情页（fastfetch 风格）：从容器卡片运行中时的「详情」进入。
 *
 * 数据靠 `abox exec` 进容器读 /etc/os-release、uname、/proc 等，不新增传输通道；
 * 容器已经停了读不到时页内给提示由用户返回。别名、来源、发行版键通过 Intent 传入。
 */
class ContainerDetailActivity : BaseActivity() {

    private val vm: AboxViewModel by viewModels()

    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge()
        super.onCreate(savedInstanceState)
        val alias = intent.getStringExtra(EXTRA_ALIAS).orEmpty()
        val source = intent.getStringExtra(EXTRA_SOURCE).orEmpty()
        val distro = intent.getStringExtra(EXTRA_DISTRO).orEmpty()
        val uml = intent.getBooleanExtra(EXTRA_UML, false)
        setContent {
            AboxTheme(themeMode = vm.settings.value.theme, themeColor = vm.settings.value.themeColor) {
                ContainerDetailScreen(
                    vm = vm,
                    alias = alias,
                    source = source,
                    distro = distro,
                    uml = uml,
                    onBack = { finish() },
                )
            }
        }
    }

    companion object {
        private const val EXTRA_ALIAS = "alias"
        private const val EXTRA_SOURCE = "source"
        private const val EXTRA_DISTRO = "distro"
        private const val EXTRA_UML = "uml"

        fun intent(context: Context, alias: String, source: String, distro: String, uml: Boolean = false): Intent =
            Intent(context, ContainerDetailActivity::class.java)
                .putExtra(EXTRA_ALIAS, alias)
                .putExtra(EXTRA_SOURCE, source)
                .putExtra(EXTRA_DISTRO, distro)
                .putExtra(EXTRA_UML, uml)
    }
}
