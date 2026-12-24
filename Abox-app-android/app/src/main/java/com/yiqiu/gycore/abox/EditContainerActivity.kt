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
import com.yiqiu.gycore.abox.ui.screens.EditProfileScreen
import com.yiqiu.gycore.abox.ui.theme.AboxTheme

/**
 * 编辑容器方案页：独立 Activity，从已保存方案的「编辑」进入，别名由 Intent 传入。
 *
 * 方案记录从 profiles.json 按别名读出；读不到（已在别处被删）就直接关闭，不画空表。
 */
class EditContainerActivity : AppCompatActivity() {

    private val vm: AboxViewModel by viewModels()

    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge()
        super.onCreate(savedInstanceState)
        val alias = intent.getStringExtra(EXTRA_ALIAS).orEmpty()
        val original = vm.container.profiles.find(alias)
        if (original == null) {
            finish()
            return
        }
        setContent {
            AboxTheme(themeMode = vm.settings.value.theme, themeColor = vm.settings.value.themeColor) {
                EditProfileScreen(
                    vm = vm,
                    original = original,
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
        const val EXTRA_ALIAS = "alias"
        const val EXTRA_MESSAGE = "message"

        fun intent(context: Context, alias: String): Intent =
            Intent(context, EditContainerActivity::class.java).putExtra(EXTRA_ALIAS, alias)
    }
}
