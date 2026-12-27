package com.yiqiu.gycore.abox

import android.app.Activity
import android.content.Intent
import android.os.Bundle
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.appcompat.app.AppCompatActivity
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.systemBarsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import com.yiqiu.gycore.abox.ui.components.AnimatedButton
import com.yiqiu.gycore.abox.ui.components.AnimatedOutlinedButton
import com.yiqiu.gycore.abox.ui.components.AnimatedTextButton
import com.yiqiu.gycore.abox.ui.components.AboxCircularProgress
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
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
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.viewmodel.compose.viewModel
import com.yiqiu.gycore.abox.abox.CheckResult
import com.yiqiu.gycore.abox.abox.EnvSummary
import com.yiqiu.gycore.abox.core.Paths
import com.yiqiu.gycore.abox.terminal.TermPrefs
import com.yiqiu.gycore.abox.ui.theme.AboxTheme
import com.yiqiu.gycore.abox.ui.AboxViewModel
import com.yiqiu.gycore.abox.ui.AdaptivePage
import com.yiqiu.gycore.abox.ui.adaptivePagePadding
import com.yiqiu.gycore.abox.ui.SettingsProblemBanner
import com.yiqiu.gycore.abox.ui.components.InstallCard
import com.yiqiu.gycore.abox.ui.components.KvRow
import com.yiqiu.gycore.abox.ui.components.MCard
import com.yiqiu.gycore.abox.ui.components.Mono
import com.yiqiu.gycore.abox.ui.components.StatusChip
import com.yiqiu.gycore.abox.ui.components.StoragePermPrompt
import com.yiqiu.gycore.abox.ui.components.Tone
import kotlinx.coroutines.launch

/**
 * 欢迎流程：协议 → 环境确认 → 安装 → 上手，四个独立页面，一次只出现一个。
 *
 * 第一关（协议）不在本 Activity 里画，而是跳去 [ConsentActivity]：同意之前不许碰设备，
 * 把那条边界做成 Activity 边界比做成页面分支可靠。因此本 Activity 从「环境」这一步开始渲染，
 * 「上一步」退到协议页时也是重新拉起 ConsentActivity（它会以已同意态显示，不再问一遍）。
 */
class WelcomeActivity : BaseActivity() {

    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge()
        super.onCreate(savedInstanceState)
        setContent {
            val vm: AboxViewModel = viewModel()
            val settings by vm.settings.collectAsState()
            AboxTheme(themeMode = settings.theme, themeColor = settings.themeColor) {
                WelcomeFlow(vm)
            }
        }
    }
}

private enum class Step { CONSENT, ENV, INSTALL, STEPS }

@Composable
private fun WelcomeFlow(vm: AboxViewModel) {
    val context = LocalContext.current
    val settings by vm.settings.collectAsState()
    var step by remember {
        mutableStateOf(if (settings.agreedAt.isNotEmpty()) Step.ENV else Step.CONSENT)
    }
    var notice by remember { mutableStateOf<String?>(null) }
    val problem by vm.container.settings.problem.collectAsState()

    LaunchedEffect(Unit) { vm.refreshRoot() }

    val consentLauncher =
        rememberLauncherForActivityResult(ActivityResultContracts.StartActivityForResult()) { result ->
            // 拿不到 RESULT_OK 就是没同意成（点了不同意 / 用返回键离开）：
            // 流程里没有「未同意也能安全渲染」的页面，直接退出，别把主界面放出来。
            if (result.resultCode != Activity.RESULT_OK) (context as? Activity)?.finishAffinity()
            else step = Step.ENV
        }

    LaunchedEffect(step) {
        if (step == Step.CONSENT) {
            consentLauncher.launch(Intent(context, ConsentActivity::class.java))
        }
    }

    // 首次打开要存储权限：判定、文案与「只问一次」的记账都收在 StoragePermPrompt 里，
    // 与主界面共用同一份 TermPrefs.storageAsked，两边不会各弹一次。
    val termPrefs = remember { TermPrefs(context) }
    StoragePermPrompt(termPrefs, enabled = step == Step.ENV)

    BackHandler(enabled = step != Step.CONSENT) {
        step = when (step) {
            Step.INSTALL -> Step.ENV
            Step.STEPS -> Step.INSTALL
            else -> Step.CONSENT
        }
    }

    fun enter() {
        // 和旧版一样是乐观更新：先让流程消失进入主页，落盘失败就在主页那条提示里体现。
        vm.updateSettings { it.copy(welcomeDone = true) }
        (context as? Activity)?.finish()
    }

    AdaptivePage(Modifier.systemBarsPadding(), maxWidth = 640.dp) {
    Column(
        Modifier.fillMaxSize().padding(horizontal = adaptivePagePadding()),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Row(Modifier.fillMaxWidth().padding(top = 8.dp), verticalAlignment = Alignment.CenterVertically) {
            Image(
                painterResource(R.drawable.abox_logo),
                null,
                Modifier.size(40.dp).padding(end = 12.dp),
            )
            Column {
                Text(stringResource(R.string.welcome_title), style = MaterialTheme.typography.titleMedium)
                Text(
                    stringResource(R.string.welcome_subtitle),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }

        Stepper(step)

        Column(
            Modifier.fillMaxWidth().weight(1f).verticalScroll(rememberScrollState()),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            notice?.let {
                Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall)
            }
            SettingsProblemBanner(problem, onDismiss = { vm.container.settings.acknowledgeProblem() })
            when (step) {
                // 协议页在 ConsentActivity 里，这里只留一屏空白等它回来。
                Step.CONSENT -> Text(
                    stringResource(R.string.welcome_activity_need_consent),
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                Step.ENV -> EnvStep(vm, onError = { notice = it })
                Step.INSTALL -> InstallStep(vm, onContinue = { step = Step.STEPS })
                Step.STEPS -> StepsStep()
            }
        }

        if (step != Step.CONSENT) {
            Row(Modifier.fillMaxWidth().padding(bottom = 8.dp), verticalAlignment = Alignment.CenterVertically) {
                AnimatedTextButton(
                    // 环境这一步之后没有可退的站内页面（协议是另一个 Activity），和旧版一样禁退。
                    enabled = step != Step.ENV,
                    onClick = { step = if (step == Step.STEPS) Step.INSTALL else Step.ENV },
                ) { Text(stringResource(R.string.welcome_prev)) }
                Box(Modifier.weight(1f))
                if (step != Step.STEPS) {
                    AnimatedButton(onClick = { step = if (step == Step.ENV) Step.INSTALL else Step.STEPS }) {
                        Text(stringResource(R.string.welcome_next))
                    }
                } else {
                    AnimatedButton(onClick = { enter() }) { Text(stringResource(R.string.welcome_start)) }
                }
            }
        }
        }
    }
}

/** 步骤条：当前步实心、已过步打勾、协议步在另一个 Activity 里、只显示不可点。 */
@Composable
private fun Stepper(current: Step) {
    val steps = listOf(
        Step.CONSENT to stringResource(R.string.welcome_step_consent),
        Step.ENV to stringResource(R.string.welcome_step_env),
        Step.INSTALL to stringResource(R.string.welcome_step_install),
        Step.STEPS to stringResource(R.string.welcome_step_steps),
    )
    Row(Modifier.fillMaxWidth().padding(bottom = 4.dp), horizontalArrangement = Arrangement.spacedBy(4.dp)) {
        steps.forEach { (step, label) ->
            val done = step.ordinal < current.ordinal
            val on = step == current
            val scheme = MaterialTheme.colorScheme
            val dotBg = when {
                on -> scheme.primary
                done -> scheme.primaryContainer
                else -> scheme.surfaceContainerHigh
            }
            val dotFg = when {
                on -> scheme.onPrimary
                done -> scheme.onPrimaryContainer
                else -> scheme.onSurfaceVariant
            }
            Column(
                Modifier.weight(1f).padding(vertical = 4.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Box(
                    Modifier.size(26.dp).clip(CircleShape).background(dotBg),
                    contentAlignment = Alignment.Center,
                ) {
                    if (done) {
                        Text("✓", color = dotFg, fontSize = 12.sp, fontWeight = FontWeight.Medium)
                    } else {
                        Text("${step.ordinal + 1}", color = dotFg, fontSize = 12.sp)
                    }
                }
                Text(
                    label,
                    fontSize = 11.sp,
                    color = if (on) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant,
                    fontWeight = if (on) FontWeight.Medium else FontWeight.Normal,
                )
            }
        }
    }
}

/** 环境确认：探测设备上的 abox，语义照搬旧版 WelcomeEnv。 */
@Composable
private fun EnvStep(vm: AboxViewModel, onError: (String?) -> Unit) {
    var sum by remember { mutableStateOf<EnvSummary?>(null) }
    var check by remember { mutableStateOf<CheckResult?>(null) }
    var busy by remember { mutableStateOf(true) }
    var installing by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    val fetchFailed = stringResource(R.string.welcome_env_fetch_failed)
    val installFailedText = stringResource(R.string.install_install_failed)

    fun loadInfo() {
        scope.launch {
            busy = true
            val res = vm.container.cli.info()
            sum = res.data
            onError(res.error ?: if (!res.ok) fetchFailed else null)
            busy = false
        }
    }

    // 这一步是流程里第一个要碰设备的页面，走到这里说明协议已经同意了。
    LaunchedEffect(Unit) { loadInfo() }

    MCard(
        title = stringResource(R.string.welcome_env_title),
        actions = {
            AnimatedTextButton(onClick = { loadInfo() }, enabled = !busy) {
                if (busy) AboxCircularProgress(Modifier.size(14.dp))
                else Text(stringResource(R.string.install_recheck))
            }
        },
    ) {
        val s = sum
        Column(Modifier.fillMaxWidth().padding(top = 8.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            if (s == null) {
                Text(stringResource(R.string.welcome_env_probing), style = MaterialTheme.typography.bodyMedium)
            } else {
                KvRow(stringResource(R.string.welcome_env_abox_binary)) {
                    if (s.found) Mono(s.aboxPath) else Text(
                        stringResource(R.string.welcome_env_not_found),
                        color = MaterialTheme.colorScheme.error,
                    )
                }
                KvRow(stringResource(R.string.welcome_env_version)) { Mono(s.version.ifEmpty { "-" }) }
                KvRow(stringResource(R.string.welcome_env_runnable)) {
                    StatusChip(
                        stringResource(
                            when (s.runnable) {
                                true -> R.string.welcome_env_runnable_yes
                                false -> R.string.welcome_env_runnable_limited
                                null -> R.string.welcome_env_runnable_unknown
                            }
                        ),
                        when (s.runnable) {
                            true -> Tone.RUNNING
                            false -> Tone.STALE
                            null -> Tone.STOPPED
                        },
                    )
                }
                if (s.error.isNotEmpty()) {
                    Text(s.error, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall)
                }
                if (s.suggest.isNotEmpty()) {
                    Text(s.suggest, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                // 「未找到」却要按下一步走到安装页，等于让人先确认一遍已经看到的问题。
                // 这里就地装：动作与安装页那张卡片同一条（installer.install），装完重探本步。
                if (!s.found) {
                    AnimatedButton(
                        onClick = {
                            installing = true
                            scope.launch {
                                val res = vm.container.installer.install()
                                if (!res.ok) onError(res.error ?: installFailedText)
                                installing = false
                                loadInfo()
                            }
                        },
                        enabled = !installing && !busy,
                        modifier = Modifier.fillMaxWidth().padding(top = 10.dp),
                    ) {
                        if (installing) AboxCircularProgress(Modifier.size(16.dp))
                        else Text(stringResource(R.string.install_binary_install))
                    }
                }
            }
        }
    }

    MCard(title = stringResource(R.string.welcome_env_deep_title)) {
        Column(Modifier.fillMaxWidth().padding(top = 8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(
                mixed(
                    stringResource(R.string.welcome_env_deep_body_a) to Seg.PLAIN,
                    "abox check" to Seg.MONO,
                    stringResource(R.string.welcome_env_deep_body_b) to Seg.PLAIN,
                ),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            AnimatedOutlinedButton(onClick = {
                scope.launch {
                    busy = true
                    val res = vm.container.cli.check()
                    check = res.data
                    onError(res.error)
                    busy = false
                }
            }, enabled = !busy) { Text(stringResource(R.string.welcome_env_run_check)) }

            check?.let { c ->
                Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    KvRow(stringResource(R.string.welcome_env_conclusion)) {
                        StatusChip(
                            stringResource(if (c.runnable) R.string.welcome_env_check_ok else R.string.welcome_env_check_ng),
                            if (c.runnable) Tone.RUNNING else Tone.STALE,
                        )
                    }
                    if (c.sources.isNotEmpty()) {
                        KvRow(stringResource(R.string.welcome_env_sources)) { Mono(c.sources.joinToString(", ")) }
                    }
                    if (c.network.isNotEmpty()) {
                        KvRow(stringResource(R.string.welcome_env_network)) { Mono(c.network.joinToString(", ")) }
                    }
                    if (c.suggest.isNotEmpty()) {
                        KvRow(stringResource(R.string.welcome_env_suggestion)) {
                            Text(c.suggest, style = MaterialTheme.typography.bodySmall)
                        }
                    }
                }
            }
        }
    }
}

/** 安装：直接复用主界面的安装卡片，没装也能继续走（旧版同语义）。 */
@Composable
private fun InstallStep(vm: AboxViewModel, onContinue: () -> Unit) {
    // 卡片自己会查 root / 落点状态并就地报错，这里只把「继续」这一步接上导航。
    InstallCard(vm)
    AnimatedOutlinedButton(onClick = onContinue, modifier = Modifier.fillMaxWidth().padding(top = 4.dp)) {
        Text(stringResource(R.string.welcome_install_continue))
    }
}

/** 上手：三步说明，对应旧版 WelcomeSteps。 */
@Composable
private fun StepsStep() {
    MCard(title = stringResource(R.string.welcome_steps_title)) {
        Column(Modifier.fillMaxWidth().padding(top = 8.dp), verticalArrangement = Arrangement.spacedBy(14.dp)) {
            StepItem(1, stringResource(R.string.welcome_steps_item1_title)) {
                Text(
                    mixed(
                        stringResource(R.string.welcome_steps_item1_body_a) to Seg.PLAIN,
                        Paths.BIN to Seg.MONO,
                        stringResource(R.string.welcome_steps_item1_body_b) to Seg.PLAIN,
                    ),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            StepItem(2, stringResource(R.string.welcome_steps_item2_title)) {
                Text(
                    mixed(
                        stringResource(R.string.welcome_steps_item2_body_a) to Seg.PLAIN,
                        stringResource(R.string.welcome_steps_item2_cmd) to Seg.MONO,
                        stringResource(R.string.welcome_steps_item2_body_b) to Seg.PLAIN,
                    ),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            StepItem(3, stringResource(R.string.welcome_steps_item3_title)) {
                Text(
                    stringResource(R.string.welcome_steps_item3_body),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
    }
    // UML 模式说明与关于页共用 about_uml_* 文案：同一份客观技术说明，两处不必各维护一份措辞。
    MCard(title = stringResource(R.string.about_uml_title)) {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(
                stringResource(R.string.about_uml_intro),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            Text(
                stringResource(R.string.about_uml_features),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            Text(
                stringResource(R.string.about_uml_limits),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
    Text(
        stringResource(R.string.welcome_steps_note),
        style = MaterialTheme.typography.bodySmall,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
    )
}

@Composable
private fun StepItem(no: Int, title: String, body: @Composable () -> Unit) {
    Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        Box(
            Modifier.size(28.dp).clip(CircleShape).background(MaterialTheme.colorScheme.primaryContainer),
            contentAlignment = Alignment.Center,
        ) {
            Text(
                "$no",
                color = MaterialTheme.colorScheme.onPrimaryContainer,
                fontSize = 14.sp,
                fontWeight = FontWeight.Medium,
            )
        }
        Column(Modifier.weight(1f)) {
            Text(title, style = MaterialTheme.typography.titleSmall)
            body()
        }
    }
}
