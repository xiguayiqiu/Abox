package com.yiqiu.gycore.abox.ui.screens

import android.content.Context
import android.content.Intent
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import com.yiqiu.gycore.abox.ui.AdaptiveScrollColumn
import com.yiqiu.gycore.abox.ui.components.AnimatedIconButton
import com.yiqiu.gycore.abox.ui.components.AboxLinearProgress
import androidx.compose.material3.MaterialTheme
import com.yiqiu.gycore.abox.ui.components.AnimatedButton
import com.yiqiu.gycore.abox.ui.components.AnimatedOutlinedButton
import com.yiqiu.gycore.abox.ui.components.AboxGlassScaffold
import androidx.compose.material3.Text
import com.yiqiu.gycore.abox.ui.components.AnimatedTextButton
import com.yiqiu.gycore.abox.ui.components.AboxGlassTopBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.ui.components.MCard
import com.yiqiu.gycore.abox.ui.components.Mono
import com.yiqiu.gycore.abox.ui.components.StatusChip
import com.yiqiu.gycore.abox.ui.components.Tone
import com.yiqiu.gycore.abox.update.AppUpdater
import com.yiqiu.gycore.abox.update.DownloadedFile
import com.yiqiu.gycore.abox.update.UpdateInfo
import kotlinx.coroutines.launch

/**
 * 关于页：身份、版本、检查更新、许可与协议状态。
 *
 * 参数由 Activity 一次性读好传进来（PackageManager 的版本号、settings 里的同意时间、
 * app 级的 [AppUpdater]）：这一页可以联网查发布版，但仍然不碰设备——
 * 顺手挂个 ViewModel 就会把 su 探测的口子一起带进来。
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun AboutScreen(
    versionName: String,
    versionCode: String,
    updater: AppUpdater,
    agreedAt: String,
    onBack: () -> Unit,
    onReopenWelcome: () -> Unit,
    modifier: Modifier = Modifier,
) {
    AboxGlassScaffold(
        topBar = {
            AboxGlassTopBar(
                title = { Text(stringResource(R.string.about_title)) },
                navigationIcon = {
                    AnimatedIconButton(onClick = onBack) {
                        Icon(Icons.AutoMirrored.Filled.ArrowBack, stringResource(R.string.common_back))
                    }
                },
            )
        },
        modifier = modifier,
    ) { insets ->
        AdaptiveScrollColumn(
            modifier = Modifier.padding(insets),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            // 身份区：图标、名称、一句话定位，署名并成一行小字，不再各占一整行
            Column(
                Modifier.fillMaxWidth().padding(vertical = 6.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Image(painterResource(R.drawable.abox_logo), null, Modifier.size(56.dp))
                Text(stringResource(R.string.app_name), style = MaterialTheme.typography.titleLarge)
                Text(
                    stringResource(R.string.about_subtitle),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                Text(
                    stringResource(R.string.about_author_by, stringResource(R.string.about_author_value)),
                    style = MaterialTheme.typography.labelMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }

            // 版本与检查更新合并成一张卡：右上角是操作，卡内是事实与结果
            VersionUpdateCard(versionName, versionCode, updater)

            MCard(title = stringResource(R.string.about_uml_title), actions = {
                StatusChip(stringResource(R.string.about_uml_chip), Tone.RUNNING)
            }) {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(
                        stringResource(R.string.about_uml_intro),
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.onSurface,
                    )
                    HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.5f))
                    AboutBullet(stringResource(R.string.about_uml_point_services))
                    AboutBullet(stringResource(R.string.about_uml_point_caps))
                    AboutBullet(stringResource(R.string.about_uml_point_limits))
                }
            }

            MCard(title = stringResource(R.string.about_license_title), actions = {
                StatusChip("GPL-3.0", Tone.RUNNING)
            }) {
                Text(
                    stringResource(R.string.about_license_body),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                Row(
                    Modifier.fillMaxWidth().padding(top = 10.dp),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(
                        stringResource(R.string.about_repo),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    SelectionContainer {
                        Mono(stringResource(R.string.about_repo_value))
                    }
                }
            }

            MCard(title = stringResource(R.string.about_consent_title)) {
                Text(
                    if (agreedAt.isEmpty()) stringResource(R.string.about_agreed_none)
                    else stringResource(R.string.about_agreed_at, agreedAt),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                AnimatedOutlinedButton(
                    onClick = onReopenWelcome,
                    modifier = Modifier.fillMaxWidth().padding(top = 10.dp),
                ) { Text(stringResource(R.string.settings_reopen_welcome)) }
            }
        }
    }
}

/** 关于页的一行：标签靠左、值贴右边缘。 */
@Composable
private fun AboutRow(label: String, value: String) {
    Row(
        Modifier.fillMaxWidth().padding(vertical = 4.dp),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            label,
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        Mono(value)
    }
}

/** 要点行：小圆点 + 一句说明，把长段文字拆成可快速扫读的条目。 */
@Composable
private fun AboutBullet(text: String) {
    Row(
        Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Box(
            Modifier.padding(top = 7.dp).size(5.dp)
                .clip(CircleShape)
                .background(MaterialTheme.colorScheme.primary),
        )
        Text(
            text,
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.weight(1f),
        )
    }
}

/**
 * 版本与检查更新：版本事实在左，检查动作在右上角；点开后当前/最新版本、
 * 下载按钮与进度都落在同一张卡里，不额外占一整张卡。
 *
 * GitHub Releases 直连经常连得上但很慢，四个源共用 15 秒预算，
 * 超时就明确提示「超时请使用科学上网继续~」，不要让人对着转圈看到一分钟。
 * 失败提示落在卡片自己的 [notice] 里：关于页没有 ViewModel，为了一句话去挂 VM
 * 等于把 su 探测重新引进这页。
 */
@Composable
private fun VersionUpdateCard(versionName: String, versionCode: String, updater: AppUpdater) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var info by remember { mutableStateOf<UpdateInfo?>(null) }
    var checking by remember { mutableStateOf(false) }
    var downloading by remember { mutableStateOf(false) }
    var progress by remember { mutableStateOf<Float?>(null) }
    var downloaded by remember { mutableStateOf<DownloadedFile?>(null) }
    var notice by remember { mutableStateOf("") }
    val mtIntent = remember(context) { mtManagerIntent(context) }

    MCard(title = stringResource(R.string.about_version_title), actions = {
        AnimatedOutlinedButton(
            onClick = {
                checking = true
                scope.launch {
                    val res = updater.check()
                    checking = false
                    if (res.ok) info = res.data else notice = res.error.orEmpty()
                }
            },
            enabled = !checking && !downloading,
        ) { Text(if (checking) stringResource(R.string.update_entry_checking) else stringResource(R.string.update_check_btn)) }
    }) {
        AboutRow(stringResource(R.string.about_version_name), versionName.ifEmpty { "—" })
        AboutRow(stringResource(R.string.about_version_code), versionCode)
        val i = info
        if (i != null || notice.isNotEmpty()) {
            HorizontalDivider(
                Modifier.padding(vertical = 8.dp),
                color = MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.5f),
            )
        }
        if (i != null) {
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                Text(stringResource(R.string.update_current_version), style = MaterialTheme.typography.bodyMedium)
                Mono(i.current.ifEmpty { "—" })
            }
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                Text(stringResource(R.string.update_latest_version), style = MaterialTheme.typography.bodyMedium)
                Mono(i.latest.ifEmpty { "—" })
                StatusChip(
                    stringResource(if (i.hasUpdate) R.string.update_update_available else R.string.update_up_to_date),
                    if (i.hasUpdate) Tone.STALE else Tone.RUNNING,
                )
            }
            if (i.hasUpdate) {
                AnimatedButton(
                    enabled = !downloading,
                    onClick = {
                        downloading = true
                        progress = 0f
                        scope.launch {
                            val res = updater.download(i.latest, onProgress = { written, total ->
                                scope.launch {
                                    progress = if (total > 0) {
                                        (written.toFloat() / total).coerceIn(0f, 1f)
                                    } else {
                                        null
                                    }
                                }
                            })
                            downloading = false
                            progress = null
                            val file = res.data
                            if (file != null) {
                                // 不拉起系统安装器：经 root 写进共享目录的 APK，
                                // 部分 ROM 的包管理器会报「安装包损坏」
                                downloaded = file
                            } else {
                                notice = res.error ?: context.getString(R.string.update_download_failed)
                            }
                        }
                    },
                    modifier = Modifier.padding(top = 8.dp),
                ) { Text(stringResource(R.string.update_download_btn)) }
                if (downloading) {
                    Column(
                        Modifier.fillMaxWidth().padding(top = 10.dp),
                        verticalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        val p = progress
                        if (p == null) {
                            AboxLinearProgress(Modifier.fillMaxWidth())
                        } else {
                            AboxLinearProgress(progress = { p }, modifier = Modifier.fillMaxWidth())
                        }
                        Text(
                            if (p == null) stringResource(R.string.update_phase_downloading)
                            else stringResource(R.string.update_progress, (p * 100).toInt()),
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                }
            }
        }
        if (notice.isNotEmpty()) {
            Text(
                notice,
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.padding(top = 6.dp),
            )
        }
    }

    downloaded?.let { file ->
        AlertDialog(
            onDismissRequest = { downloaded = null },
            title = { Text(stringResource(R.string.update_mt_title)) },
            text = { Text(stringResource(R.string.update_mt_body, file.name)) },
            confirmButton = {
                AnimatedButton(onClick = { downloaded = null }) {
                    Text(stringResource(R.string.update_mt_ok))
                }
            },
            dismissButton = {
                if (mtIntent != null) {
                    AnimatedTextButton(onClick = {
                        downloaded = null
                        runCatching { context.startActivity(mtIntent) }
                    }) { Text(stringResource(R.string.update_mt_open)) }
                }
            },
        )
    }
}

/** MT 管理器的启动 Intent；没装就返回 null，弹窗上不显示那个按钮。 */
private fun mtManagerIntent(context: Context): Intent? {
    for (pkg in listOf("bin.mt.plus", "bin.mt.plus.canary")) {
        context.packageManager.getLaunchIntentForPackage(pkg)?.let {
            return it.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        }
    }
    return null
}
