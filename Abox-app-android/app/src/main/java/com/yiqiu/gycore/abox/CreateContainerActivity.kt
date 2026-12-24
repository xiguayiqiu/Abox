package com.yiqiu.gycore.abox

import android.app.Activity
import android.content.Context
import android.content.Intent
import android.os.Bundle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.viewModels
import androidx.appcompat.app.AppCompatActivity
import com.yiqiu.gycore.abox.ui.AboxViewModel
import com.yiqiu.gycore.abox.ui.screens.CreateProfileScreen
import com.yiqiu.gycore.abox.ui.theme.AboxTheme

/**
 * 新建容器页：独立 Activity，从容器页右下角 + 或云仓库下载完成后进入。
 *
 * 以前是容器页里的 AlertDialog，字段一多弹窗高度就不够用；整页后表单可以正常滚动，
 * 返回手势即取消。保存成功后把结果消息回传给容器页由它刷新列表并弹提示。
 */
class CreateContainerActivity : AppCompatActivity() {

    private val vm: AboxViewModel by viewModels()

    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge()
        super.onCreate(savedInstanceState)
        val initialSource = intent.getStringExtra(EXTRA_SOURCE).orEmpty()
        setContent {
            AboxTheme(themeMode = vm.settings.value.theme, themeColor = vm.settings.value.themeColor) {
                CreateProfileScreen(
                    vm = vm,
                    initialSource = initialSource,
                    onBack = { finish() },
                    onSaved = { message ->
                        setResult(
                            Activity.RESULT_OK,
                            Intent().putExtra(EXTRA_MESSAGE, message),
                        )
                        finish()
                    },
                )
            }
        }
    }

    companion object {
        const val EXTRA_SOURCE = "source"
        const val EXTRA_MESSAGE = "message"

        fun intent(context: Context, source: String = ""): Intent =
            Intent(context, CreateContainerActivity::class.java).putExtra(EXTRA_SOURCE, source)
    }
}
