package com.yiqiu.gycore.abox.ui.components

import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import android.app.Activity
import androidx.compose.material3.AlertDialog
import com.yiqiu.gycore.abox.ui.components.AnimatedButton
import androidx.compose.material3.Text
import com.yiqiu.gycore.abox.ui.components.AnimatedTextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.fonts.StoragePerm
import com.yiqiu.gycore.abox.terminal.AboxUserDirs
import com.yiqiu.gycore.abox.terminal.TermPrefs
import com.yiqiu.gycore.abox.terminal.UserFonts
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch

/**
 * 首次打开要存储权限：判定、文案、只问一次的记账都收在这一处，欢迎流程与主界面共用。
 *
 * 为什么两处都要挂：新用户走欢迎流程（`Step.ENV` 是第一个碰设备的步骤），老用户
 * `welcomeDone=true` 根本不会再起 WelcomeActivity——只挂在欢迎页的话，升级上来的设备
 * 永远等不到这一次提示。两边共用 [TermPrefs.storageAsked]，所以不会弹两次。
 *
 * Android 11+ 的「所有文件访问」没有应用内弹窗，只能跳系统设置页；这一步必须先把话说明白，
 * 否则用户只看到一个平白无故的系统页。
 */
@Composable
fun StoragePermPrompt(prefs: TermPrefs, enabled: Boolean) {
    val context = LocalContext.current
    var open by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    val launcher =
        rememberLauncherForActivityResult(ActivityResultContracts.StartActivityForResult()) {
            // 从「所有文件访问」页返回时权限可能刚拿到：顺手把两个用户目录建出来
            if (StoragePerm.hasAccess(context)) {
                scope.launch(Dispatchers.IO) { AboxUserDirs.ensure() }
            }
        }

    LaunchedEffect(enabled) {
        if (enabled && !prefs.storageAsked && !StoragePerm.hasAccess(context)) {
            prefs.storageAsked = true
            open = true
        }
    }

    if (open) {
        AlertDialog(
            onDismissRequest = { open = false },
            title = { Text(stringResource(R.string.storage_perm_title)) },
            text = { Text(stringResource(R.string.storage_perm_msg, UserFonts.path)) },
            confirmButton = {
                AnimatedButton(onClick = {
                    open = false
                    val legacy = (context as? Activity)?.let { StoragePerm.requestLegacy(it) } == true
                    if (!legacy) {
                        runCatching { launcher.launch(StoragePerm.settingsIntent(context)) }
                    }
                }) { Text(stringResource(R.string.storage_perm_go)) }
            },
            dismissButton = {
                AnimatedTextButton(onClick = { open = false }) { Text(stringResource(R.string.not_now)) }
            },
        )
    }
}
