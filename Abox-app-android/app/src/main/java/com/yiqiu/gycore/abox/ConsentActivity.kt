package com.yiqiu.gycore.abox

import android.os.Bundle
import androidx.activity.compose.BackHandler
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.appcompat.app.AppCompatActivity
import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.systemBarsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import com.yiqiu.gycore.abox.ui.components.AnimatedButton
import com.yiqiu.gycore.abox.ui.components.AnimatedTextButton
import com.yiqiu.gycore.abox.ui.AdaptiveScrollColumn
import com.yiqiu.gycore.abox.ui.components.ExpressiveCheckbox
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.yiqiu.gycore.abox.core.Paths
import com.yiqiu.gycore.abox.core.Settings
import com.yiqiu.gycore.abox.core.SettingsProblem
import com.yiqiu.gycore.abox.core.SettingsStore
import com.yiqiu.gycore.abox.core.shanghaiTime
import com.yiqiu.gycore.abox.ui.theme.AboxTheme
import com.yiqiu.gycore.abox.ui.SettingsProblemBanner
import com.yiqiu.gycore.abox.ui.components.dialogStayOpen
import com.yiqiu.gycore.abox.ui.components.MCard
import com.yiqiu.gycore.abox.ui.components.StatusChip
import com.yiqiu.gycore.abox.ui.components.Tone
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import java.util.TimeZone
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/**
 * 同意许可：单独一个 Activity，欢迎流程的第一关。
 *
 * 边界（从 Wails 版继承，不能因为重写就丢掉）：**同意之前不碰设备**。这个页面只允许两类副作用——
 * 读 APK 自带的 assets/LICENSE.txt、写 settings.json 的 agreedAt。
 * 所以它刻意不挂 AboxViewModel：VM 一路连到 shell / cli / installer，
 * 「手边没有探测入口」比「记得别调用」更可靠。
 */
class ConsentActivity : BaseActivity() {

    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge()
        super.onCreate(savedInstanceState)
        val store = (application as AboxApplication).container.settings
        setContent {
            val settings = rememberSettings(store)
            val problem by store.problem.collectAsState()
            AboxTheme(themeMode = settings.theme, themeColor = settings.themeColor) {
                ConsentScreen(
                    store = store,
                    settings = settings,
                    problem = problem,
                    onDismissProblem = { store.acknowledgeProblem() },
                    onAgreed = {
                        // 结果码代表「用户点了同意」。欢迎页要靠它推进，不能去读还没写完的 agreedAt。
                        setResult(RESULT_OK)
                        finish()
                    },
                    // 不同意就走人：没同意过就没有一次设备探测、没有一个 abox / su 调用。
                    onRefused = { finishAffinity() },
                )
            }
        }
    }
}

/** 同意页不用 ViewModel，就自己订阅设置；退订必须做，否则监听只增不减。 */
@Composable
private fun rememberSettings(store: SettingsStore): Settings {
    var value by remember(store) { mutableStateOf(store.load()) }
    DisposableEffect(store) {
        val listener: (Settings) -> Unit = { value = it }
        store.onChange(listener)
        onDispose { store.removeOnChange(listener) }
    }
    return value
}

@Composable
private fun ConsentScreen(
    store: SettingsStore,
    settings: Settings,
    problem: SettingsProblem?,
    onDismissProblem: () -> Unit,
    onAgreed: () -> Unit,
    onRefused: () -> Unit,
) {
    // 从欢迎流程按「上一步」回到这里时是已经同意过的状态：只做事后确认，不再重新问一遍。
    val alreadyAgreed = settings.agreedAt.isNotEmpty()
    var checked by remember(alreadyAgreed) { mutableStateOf(alreadyAgreed) }
    var showLicense by remember { mutableStateOf(false) }
    var license by remember { mutableStateOf<String?>(null) }
    var licenseError by remember { mutableStateOf<String?>(null) }
    var loadingLicense by remember { mutableStateOf(false) }
    val context = LocalContext.current

    // 页面底部那条说明写的就是「用系统返回手势退出本应用」，这里和它保持一致。
    // 已经同意过的人下次进来会直接落在环境那一步，不会重复问。
    BackHandler { onRefused() }

    // 条款正文按次读：GPL 全文几十 KB，不该在进页面时就占住一次磁盘读。
    LaunchedEffect(showLicense) {
        if (!showLicense || license != null || licenseError != null) return@LaunchedEffect
        loadingLicense = true
        runCatching {
            withContext(Dispatchers.IO) {
                context.assets.open(LICENSE_ASSET).bufferedReader().use { it.readText() }
            }
        }.fold(
            onSuccess = { license = it },
            // 读失败要看得见：条款正文没拿到，「同意」就成了盲签。
            onFailure = { licenseError = it.message ?: it.javaClass.simpleName },
        )
        loadingLicense = false
    }

    AdaptiveScrollColumn(
        modifier = Modifier.systemBarsPadding(),
        maxWidth = 680.dp,
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Column(Modifier.fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally) {
            Image(painterResource(R.drawable.abox_logo), null, Modifier.size(64.dp).padding(bottom = 8.dp))
            Text(stringResource(R.string.welcome_consent_headline), style = MaterialTheme.typography.headlineSmall)
            Text(
                stringResource(R.string.welcome_consent_intro),
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }

        // 同意状态丢了的时候，这条就是「为什么又在问我」的唯一线索，必须摆在同意页上。
        SettingsProblemBanner(problem, onDismiss = onDismissProblem)

        MCard(title = stringResource(R.string.welcome_consent_license_title), actions = {
            StatusChip("GPL-3.0", Tone.RUNNING)
        }) {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(
                    mixed(
                        stringResource(R.string.welcome_consent_license_p1) to Seg.PLAIN,
                        stringResource(R.string.welcome_consent_license_bold) to Seg.BOLD,
                        stringResource(R.string.welcome_consent_license_p2) to Seg.PLAIN,
                    ),
                    style = MaterialTheme.typography.bodyMedium,
                )
                AnimatedTextButton(onClick = { showLicense = true }) {
                    Text(
                        stringResource(
                            R.string.welcome_consent_view_license,
                            stringResource(
                                if (license != null) R.string.welcome_consent_license_loaded
                                else R.string.welcome_consent_license_bundled
                            )
                        )
                    )
                }
                licenseError?.let {
                    Text(
                        stringResource(R.string.welcome_license_load_failed) + it,
                        color = MaterialTheme.colorScheme.error,
                        style = MaterialTheme.typography.bodySmall,
                    )
                }
            }
        }

        MCard(title = stringResource(R.string.welcome_consent_actions_title)) {
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                Text(
                    mixed(
                        stringResource(R.string.welcome_consent_point1_a) to Seg.PLAIN,
                        "su" to Seg.MONO,
                        stringResource(R.string.welcome_consent_point1_b) to Seg.PLAIN,
                        "abox" to Seg.MONO,
                        stringResource(R.string.welcome_consent_point1_c) to Seg.PLAIN,
                    ),
                    style = MaterialTheme.typography.bodyMedium,
                )
                Text(
                    mixed(
                        stringResource(R.string.welcome_consent_point2_a) to Seg.PLAIN,
                        Paths.HOME to Seg.MONO,
                        stringResource(R.string.welcome_consent_point2_b) to Seg.PLAIN,
                    ),
                    style = MaterialTheme.typography.bodyMedium,
                )
                Text(stringResource(R.string.welcome_consent_point3), style = MaterialTheme.typography.bodyMedium)
            }
        }

        MCard(title = stringResource(R.string.welcome_consent_network_title)) {
            Text(stringResource(R.string.welcome_consent_network_body), style = MaterialTheme.typography.bodyMedium)
        }

        if (alreadyAgreed) {
            Text(
                stringResource(R.string.welcome_agreed_at, shanghaiTime(settings.agreedAt)),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }

        Row(verticalAlignment = Alignment.CenterVertically) {
            ExpressiveCheckbox(checked = checked, onCheckedChange = { checked = it })
            androidx.compose.foundation.layout.Spacer(Modifier.width(10.dp))
            Text(stringResource(R.string.welcome_consent_agree_check), style = MaterialTheme.typography.bodyMedium)
        }

        Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.fillMaxWidth()) {
            AnimatedButton(
                enabled = checked,
                onClick = {
                    // 同意当场落盘：中途杀掉 App 也不该再问一次。
                    // 已有时间戳就不覆盖——agreedAt 记的是第一次同意的时刻。
                    store.saveBlocking(settings.copy(agreedAt = settings.agreedAt.ifEmpty { rfc3339Utc() }))
                    onAgreed()
                },
            ) { Text(stringResource(R.string.welcome_consent_agree_btn)) }
            AnimatedTextButton(onClick = onRefused) { Text(stringResource(R.string.welcome_consent_disagree_btn)) }
        }

        Text(
            stringResource(R.string.welcome_consent_refused),
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.error,
        )

        if (showLicense) {
            AlertDialog(
                onDismissRequest = { showLicense = false },
                properties = dialogStayOpen(),
                // 标题是许可证自身的名字，不译。
                title = { Text(stringResource(R.string.consent_license_dialog_title)) },
                text = {
                    // by-delegate 的属性不能智能转换，先取成局部变量再用。
                    val failed = licenseError
                    Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        when {
                            loadingLicense -> Text(stringResource(R.string.welcome_consent_reading))
                            failed != null -> Text(
                                stringResource(R.string.welcome_license_load_failed) + failed,
                                color = MaterialTheme.colorScheme.error,
                            )
                            else -> Column(
                                Modifier.fillMaxWidth().heightIn(max = 420.dp).verticalScroll(rememberScrollState())
                            ) {
                                Text(license.orEmpty(), fontFamily = FontFamily.Monospace, fontSize = 11.sp)
                            }
                        }
                    }
                },
                confirmButton = {
                    AnimatedButton(onClick = { showLicense = false }) { Text(stringResource(R.string.welcome_consent_close)) }
                },
            )
        }
    }
}

/** 欢迎流程的环境/上手两步共用同一套行内样式，所以这里是 internal 而不是 private。 */
internal enum class Seg { PLAIN, MONO, BOLD }

/** 文案里的 su / abox / 状态目录这类设备原文用等宽，加粗位对应旧版的 <b>。 */
internal fun mixed(vararg pieces: Pair<String, Seg>): AnnotatedString = buildAnnotatedString {
    val mono = SpanStyle(fontFamily = FontFamily.Monospace)
    val bold = SpanStyle(fontWeight = FontWeight.Bold)
    pieces.forEach { (text, seg) ->
        when (seg) {
            Seg.PLAIN -> append(text)
            Seg.MONO -> withStyle(mono) { append(text) }
            Seg.BOLD -> withStyle(bold) { append(text) }
        }
    }
}

/**
 * agreedAt 与旧版同语义：RFC3339 的 UTC 时刻。
 * 旧版用默认时区格式化却又把字面量 'Z' 印在末尾，时间戳会偏一个时区差，这里补上时区。
 */
private fun rfc3339Utc(): String =
    SimpleDateFormat("yyyy-MM-dd'T'HH:mm:ss'Z'", Locale.US)
        .apply { timeZone = TimeZone.getTimeZone("UTC") }
        .format(Date())

private const val LICENSE_ASSET = "LICENSE.txt"
