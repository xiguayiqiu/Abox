package com.yiqiu.gycore.abox

import android.Manifest
import android.app.NotificationChannel
import android.app.NotificationManager
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import android.os.Bundle
import android.widget.Toast
import androidx.activity.compose.setContent
import androidx.activity.result.contract.ActivityResultContracts
import androidx.appcompat.app.AppCompatActivity
import androidx.core.app.NotificationCompat
import androidx.core.content.ContextCompat
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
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

/**
 * 内置终端的统一入口：桌面快捷方式、深链 `abox://terminal?name=&session=`、
 * 以及设置页「打开终端」都落在这里。
 *
 * 放在主应用模块而不是终端模块，是因为「没给实例名要先挑一个」需要主应用的容器状态；
 * 终端模块反过来依赖主应用会形成环。
 */
class TerminalShortcutActivity : AppCompatActivity() {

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
            val context = LocalContext.current
            val noInstances = stringResource(R.string.terminal_entry_no_instances)
            val noInstancesTitle = stringResource(R.string.terminal_entry_no_instances_title)
            var rows by remember { mutableStateOf<List<InstanceRow>?>(null) }

            LaunchedEffect(Unit) {
                val container = (context.applicationContext as AboxApplication).container
                val list = container.cli.instances(all = true).data ?: emptyList()
                if (list.isEmpty()) {
                    // 没有实例时直接进终端只会拿到空别名、连不上会话，不如说清楚并退出。
                    // Toast 一闪就没了（从桌面快捷方式进来的人根本不会再看第二眼），
                    // 所以再补一条系统通知当强提示。
                    Toast.makeText(context, noInstances, Toast.LENGTH_LONG).show()
                    this@TerminalShortcutActivity.handleNoInstances(noInstancesTitle, noInstances)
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
                                TextButton(
                                    onClick = { open(row.name, 0) },
                                    modifier = Modifier.fillMaxWidth(),
                                ) { Text(row.name) }
                            }
                        }
                    },
                    confirmButton = {},
                    dismissButton = {
                        TextButton(onClick = { finish() }) { Text(stringResource(R.string.common_close)) }
                    },
                )
            }
        }
    }

    /**
     * 「没有实例」这条强提示的收尾：Toast 已经说完了，通知只是补一份能回看的。
     *
     * Android 13+ 没拿到 `POST_NOTIFICATIONS` 时通知会被系统**静默丢掉**，所以缺权限就先把
     * 系统授权框弹出来，等结果回来再决定发不发、什么时候 finish——
     * 提前 finish 会让授权框失去宿主，用户既看不到也点不了。
     */
    fun handleNoInstances(title: String, text: String) {
        if (notificationPermissionMissing()) {
            askNotifications.launch(Manifest.permission.POST_NOTIFICATIONS)
            pendingNotify = title to text
            return
        }
        notifyNoInstances(title, text)
        finish()
    }

    private fun notificationPermissionMissing(): Boolean =
        Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU &&
            ContextCompat.checkSelfPermission(this, Manifest.permission.POST_NOTIFICATIONS) !=
            PackageManager.PERMISSION_GRANTED

    /** 授权结果回来才收尾：允许就补发通知，拒绝就只留 Toast，不纠缠。 */
    private val askNotifications = registerForActivityResult(
        ActivityResultContracts.RequestPermission()
    ) { granted ->
        val pending = pendingNotify
        pendingNotify = null
        if (granted && pending != null) notifyNoInstances(pending.first, pending.second)
        finish()
    }

    private var pendingNotify: Pair<String, String>? = null

    /** 发系统通知；调用方保证权限已经到位，这里不再查权限。 */
    private fun notifyNoInstances(title: String, text: String) {
        val nm = getSystemService(NotificationManager::class.java)
        nm.createNotificationChannel(
            NotificationChannel(
                NOTIFY_CHANNEL,
                getString(R.string.terminal_entry_channel_name),
                NotificationManager.IMPORTANCE_DEFAULT,
            ),
        )
        val n = NotificationCompat.Builder(this, NOTIFY_CHANNEL)
            .setSmallIcon(R.drawable.ic_box)
            .setContentTitle(title)
            .setContentText(text)
            .setStyle(NotificationCompat.BigTextStyle().bigText(text))
            .setAutoCancel(true)
            .build()
        nm.notify(NOTIFY_ID, n)
    }

    private fun open(name: String, session: Int) {
        startActivity(
            Intent(this, TerminalActivity::class.java)
                .putExtra(TerminalActivity.EXTRA_NAME, name)
                .putExtra(TerminalActivity.EXTRA_SESSION, session)
        )
        finish()
    }

    companion object {
        const val EXTRA_NAME = "instance"
        const val EXTRA_SESSION = "session"
        private const val NOTIFY_CHANNEL = "abox_terminal"
        private const val NOTIFY_ID = 42
    }
}
