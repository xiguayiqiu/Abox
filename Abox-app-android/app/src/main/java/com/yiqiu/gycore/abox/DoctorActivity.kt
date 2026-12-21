package com.yiqiu.gycore.abox

import android.os.Bundle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.appcompat.app.AppCompatActivity
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.abox.CheckResult
import com.yiqiu.gycore.abox.abox.DoctorResult
import com.yiqiu.gycore.abox.ui.screens.DoctorScreen
import com.yiqiu.gycore.abox.ui.theme.AboxTheme
import kotlinx.coroutines.launch

/**
 * 设备检测页：跑 `abox doctor`（逐项自检）与 `abox check`（启动能力），结果摊开在页面上。
 *
 * 这一页会发 su 调用，所以入口只放在主界面工具栏——主界面本身有同意门禁，
 * 没同意时它渲染不出来，这里不需要再造一道检查。
 * 两条命令各跑一次：doctor 给逐项细节，check 给「能不能跑」的结论，两者不互相替代。
 */
class DoctorActivity : AppCompatActivity() {

    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge()
        super.onCreate(savedInstanceState)
        val container = (application as AboxApplication).container
        val settings = container.settings.load()
        setContent {
            AboxTheme(themeMode = settings.theme, themeColor = settings.themeColor) {
                var doctor by remember { mutableStateOf<DoctorResult?>(null) }
                var check by remember { mutableStateOf<CheckResult?>(null) }
                var error by remember { mutableStateOf<String?>(null) }
                var loading by remember { mutableStateOf(false) }
                val scope = rememberCoroutineScope()
                val uiContext = LocalContext.current

                fun run() {
                    loading = true
                    error = null
                    scope.launch {
                        val d = container.cli.doctor()
                        val c = container.cli.check()
                        doctor = d.data
                        check = c.data
                        // 两边都空手而归才算页面级错误；只要有一份结果就照常显示，
                        // 另一份的失败在卡片里本来就是「没跑起来」那种行
                        if (doctor == null && check == null) {
                            error = uiContext.getString(R.string.doctor_error, d.error ?: c.error ?: "")
                        }
                        loading = false
                    }
                }

                LaunchedEffect(Unit) { run() }

                DoctorScreen(
                    doctor = doctor,
                    check = check,
                    error = error,
                    loading = loading,
                    onBack = { finish() },
                    onRerun = { run() },
                )
            }
        }
    }
}
