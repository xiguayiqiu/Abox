package com.yiqiu.gycore.abox

import android.content.Intent
import android.os.Bundle
import androidx.activity.compose.setContent
import androidx.appcompat.app.AppCompatActivity
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Text
import com.yiqiu.gycore.abox.ui.components.AnimatedTextButton
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import com.yiqiu.gycore.abox.abox.InstanceRow
import com.yiqiu.gycore.abox.terminal.AboxEnv
import com.yiqiu.gycore.abox.terminal.TerminalActivity
import com.yiqiu.gycore.abox.ui.components.dialogStayOpen
import com.yiqiu.gycore.abox.ui.theme.AboxTheme

/**
 * 内置终端的统一入口：桌面快捷方式、深链 `abox://terminal?name=&session=`、
 * 以及设置页「打开终端」都落在这里。
 *
 * 放在主应用模块而不是终端模块，是因为「没给实例名要先挑一个」需要主应用的容器状态；
 * 终端模块反过来依赖主应用会形成环。
 */
class TerminalShortcutActivity : BaseActivity() {

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        // 同意门禁：终端入口会起 su，绝不能从深链或桌面图标绕过去。
        // 这条边界是从旧版继承下来的：同意之前不探测设备、不执行任何 abox / su 调用。
        val st = (application as AboxApplication).container.settings.load()
        if (!st.welcomeDone || st.agreedAt.isEmpty()) {
            startActivity(
                Intent(this, MainActivity::class.java)
                    .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TASK)
            )
            finish()
            return
        }
        // 深链/桌面快捷方式直接进终端时不经过 ViewModel 的 openTerminal，
        // 这里同步一次终端模块的探测缓存，避免残留上一次会话的旧结果。
        AboxEnv.resetCaches()

        val name = intent?.data?.getQueryParameter("name")
            ?: intent.getStringExtra(EXTRA_NAME)
            ?: ""
        val session = intent?.data?.getQueryParameter("session")?.toIntOrNull()
            ?: intent.getIntExtra(EXTRA_SESSION, 0)
        if (name.isNotEmpty()) {
            open(name, session)
            return
        }

        setContent {
            AboxTheme(themeMode = st.theme, themeColor = st.themeColor) {
            val context = LocalContext.current
            var rows by remember { mutableStateOf<List<InstanceRow>?>(null) }

            LaunchedEffect(Unit) {
                val container = (context.applicationContext as AboxApplication).container
                val list = container.cli.instances(all = true).data ?: emptyList()
                if (list.isEmpty()) {
                    // 没有容器实例就直接进 Android 本地 shell，不再拦人
                    openLocal()
                } else {
                    rows = list
                }
            }

            rows?.let { list ->
                AlertDialog(
                    onDismissRequest = { finish() },
                    properties = dialogStayOpen(),
                    title = { Text(stringResource(R.string.terminal_entry_pick_title)) },
                    text = {
                        Column {
                            list.forEach { row ->
                                AnimatedTextButton(
                                    onClick = { open(row.name, 0) },
                                    modifier = Modifier.fillMaxWidth(),
                                ) { Text(row.name) }
                            }
                            AnimatedTextButton(
                                onClick = { openLocal() },
                                modifier = Modifier.fillMaxWidth(),
                            ) { Text(stringResource(R.string.terminal_entry_android_shell)) }
                        }
                    },
                    confirmButton = {},
                    dismissButton = {
                        AnimatedTextButton(onClick = { finish() }) { Text(stringResource(R.string.common_close)) }
                    },
                )
            }
            }
        }
    }

    private fun open(name: String, session: Int) {
        startActivity(
            Intent(this, TerminalActivity::class.java)
                .putExtra(TerminalActivity.EXTRA_NAME, name)
                .putExtra(TerminalActivity.EXTRA_SESSION, session)
        )
        finish()
    }

    private fun openLocal() {
        startActivity(
            Intent(this, TerminalActivity::class.java)
                .putExtra(TerminalActivity.EXTRA_LOCAL, true)
        )
        finish()
    }

    companion object {
        const val EXTRA_NAME = "instance"
        const val EXTRA_SESSION = "session"
    }
}
