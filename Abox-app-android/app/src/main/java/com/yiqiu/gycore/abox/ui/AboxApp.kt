package com.yiqiu.gycore.abox.ui

import android.content.Intent
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.scaleIn
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.systemBarsPadding
import androidx.compose.foundation.layout.consumeWindowInsets
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Build
import androidx.compose.material.icons.filled.Info
import com.yiqiu.gycore.abox.ui.components.AnimatedButton
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.Icon
import com.yiqiu.gycore.abox.ui.components.AnimatedIconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import com.yiqiu.gycore.abox.ui.components.AnimatedTextButton
import com.yiqiu.gycore.abox.ui.components.ExpressiveNavigationBar
import com.yiqiu.gycore.abox.ui.components.ExpressiveNavigationRail
import com.yiqiu.gycore.abox.ui.components.NavItemSpec
import com.yiqiu.gycore.abox.ui.theme.Motion
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.AlertDialog
import com.yiqiu.gycore.abox.core.AboxCompat
import com.yiqiu.gycore.abox.core.Versions
import kotlinx.coroutines.launch
import androidx.compose.runtime.Composable
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.yiqiu.gycore.abox.AboutActivity
import com.yiqiu.gycore.abox.DoctorActivity
import com.yiqiu.gycore.abox.HelpActivity
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.core.SettingsIssue
import com.yiqiu.gycore.abox.core.SettingsProblem
import com.yiqiu.gycore.abox.ui.components.Mono
import com.yiqiu.gycore.abox.ui.screens.SettingsScreen
import com.yiqiu.gycore.abox.ui.screens.ContainersScreen
import com.yiqiu.gycore.abox.ui.screens.StatusScreen
import kotlinx.coroutines.flow.filterNotNull

private enum class Tab { STATUS, CONTAINERS, SETTINGS }

private data class NavSpec(val tab: Tab, val icon: Int, val label: Int)

private val NAV_ITEMS = listOf(
    NavSpec(Tab.STATUS, R.drawable.ic_dashboard, R.string.nav_status),
    NavSpec(Tab.CONTAINERS, R.drawable.ic_box, R.string.nav_containers),
    NavSpec(Tab.SETTINGS, R.drawable.ic_settings, R.string.nav_settings),
)

private val NAV_VISUALS = NAV_ITEMS.map { NavItemSpec(it.icon, it.label) }

/**
 * 应用外壳：品牌条 + 三个页面 + 底部导航，与 Vue 版 App.vue 同构。
 *
 * 返回手势：不在「状态」页时先回状态页，弹窗打开时先关弹窗——
 * 用 BackHandler 分层，替代 WebView 版那套 history 栈。
 *
 * 欢迎流程不在这里渲染：它已经交给 WelcomeActivity / ConsentActivity。
 * 但「没同意就不渲染主界面」这条必须留着——三个主页面一挂上就会发 cli.info() / installer.status()，
 * 那是实打实的 su 调用，同意之前一次都不能发。
 */
@Composable
@OptIn(androidx.compose.material3.ExperimentalMaterial3Api::class)
fun AboxApp(vm: AboxViewModel, onWelcomePending: () -> Unit = {}) {
    val settings by vm.settings.collectAsState()
    val welcomePending = !settings.welcomeDone || settings.agreedAt.isEmpty()
    val problem by vm.container.settings.problem.collectAsState()

    if (welcomePending) {
        // 拉起走调用方给的闸：MainActivity.onResume 与这里都会命中，冷启动时两条一起开火
        // 就会叠出两个 WelcomeActivity，各自再拉一个 ConsentActivity——用户看到的是
        // 「开始之前」的同意页出现两次（关掉一个还剩一个）。
        // 只靠 onResume 又不行：从设置里点「重新查看欢迎页」时 App 已在前台，不会再走
        // 那条路径，这一屏空白就得等用户切走再切回来才动（实测至少 5 秒）。
        LaunchedEffect(welcomePending) { if (welcomePending) onWelcomePending() }
        // 欢迎流程正被拉起来，这里只占住一屏，别闪出主界面。
        Column(
            Modifier.fillMaxSize().systemBarsPadding().padding(24.dp),
            verticalArrangement = Arrangement.Center,
        ) {
            Text(
                stringResource(R.string.welcome_activity_pending),
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            SettingsProblemBanner(problem, onDismiss = { vm.container.settings.acknowledgeProblem() })
        }
        return
    }

    var tab by remember { mutableStateOf(Tab.STATUS) }

    // 设备上的 abox 太旧：新命令在它上面根本不存在，静默失败比弹一次窗难查得多。
    // 「暂不升级」只压住这一次运行——冷启动还会再问，因为版本没变，而功能缺失是一直在的。
    val scope = rememberCoroutineScope()
    val aboxOutdated by vm.aboxOutdated.collectAsState()
    val aboxUpgrading by vm.aboxUpgrading.collectAsState()
    var outdatedDeclined by remember { mutableStateOf(false) }
    if (aboxOutdated && !outdatedDeclined) {
        // 环境卡片存的是 `abox version` 那一整行（带构建时间戳），这里只留版本号
        val shown = vm.env.value?.version?.takeIf { it.isNotBlank() }
            ?.let { Versions.parse(it) } ?: stringResource(R.string.abox_old_unknown)
        AlertDialog(
            // 不给「点外面关掉」：这必须是一次明确的选择，不是可以被误触掉的提示
            onDismissRequest = { },
            title = { Text(stringResource(R.string.abox_old_title)) },
            text = {
                Text(
                    stringResource(
                        R.string.abox_old_body, shown, AboxCompat.MIN_ABOX_VERSION,
                    ),
                )
            },
            confirmButton = {
                AnimatedButton(
                    enabled = !aboxUpgrading,
                    onClick = { scope.launch { vm.upgradeAbox() } },
                ) {
                    Text(
                        stringResource(
                            if (aboxUpgrading) R.string.abox_old_upgrading else R.string.abox_old_upgrade,
                        ),
                    )
                }
            },
            dismissButton = {
                AnimatedTextButton(onClick = { outdatedDeclined = true }) {
                    Text(stringResource(R.string.abox_old_later))
                }
            },
        )
    }
    val snackbarHostState = remember { SnackbarHostState() }
    val message by vm.message.collectAsState()

    LaunchedEffect(Unit) {
        vm.message.filterNotNull().collect {
            snackbarHostState.showSnackbar(it)
            vm.setMessage(null)
        }
    }

    androidx.activity.compose.BackHandler(enabled = tab != Tab.STATUS) { tab = Tab.STATUS }

    val ctx = LocalContext.current
    // 宽屏（平板、展开的折叠屏）改用右侧导航栏；窄屏仍是底部导航栏。
    val wide = rememberWindowSizeInfo().isWide
    val selectedIndex = NAV_ITEMS.indexOfFirst { it.tab == tab }.coerceAtLeast(0)
    Scaffold(
        snackbarHost = { SnackbarHost(snackbarHostState) },
        topBar = {
            TopAppBar(
                title = { Text(stringResource(R.string.app_name), style = MaterialTheme.typography.titleMedium) },
                actions = {
                    // 三个入口都是独立 Activity：检测页会发 su 调用，关于页只联网查更新，帮助页纯静态
                    AnimatedIconButton(onClick = {
                        ctx.startActivity(Intent(ctx, DoctorActivity::class.java))
                    }) {
                        Icon(Icons.Filled.Build, stringResource(R.string.doctor_title))
                    }
                    AnimatedIconButton(onClick = {
                        ctx.startActivity(Intent(ctx, AboutActivity::class.java))
                    }) {
                        Icon(Icons.Filled.Info, stringResource(R.string.about_title))
                    }
                    AnimatedIconButton(onClick = {
                        ctx.startActivity(Intent(ctx, HelpActivity::class.java))
                    }) {
                        Icon(painterResource(R.drawable.ic_help), stringResource(R.string.help_title))
                    }
                },
            )
        },
        bottomBar = {
            if (!wide) {
                ExpressiveNavigationBar(
                    items = NAV_VISUALS,
                    selectedIndex = selectedIndex,
                    onSelect = { tab = NAV_ITEMS[it].tab },
                )
            }
        },
    ) { insets ->
        // consumeWindowInsets：底层已经用 padding(insets) 让出了顶栏/底栏，
        // 页面里的 imePadding() 只需要补「键盘高度 - 已让出的底部内边距」，
        // 否则键盘弹出时内容底部到键盘之间会多出一截底栏高度的空白。
        Row(
            Modifier
                .fillMaxSize()
                .padding(insets)
                .consumeWindowInsets(insets),
        ) {
            Column(Modifier.fillMaxHeight().weight(1f)) {
                // 设置读写异常在主界面也要看得见：丢了主题/语言的人未必会走到欢迎流程里去。
                SettingsProblemBanner(problem, onDismiss = { vm.container.settings.acknowledgeProblem() })
                val content = Modifier.fillMaxWidth().weight(1f)
                AnimatedContent(
                    targetState = tab,
                    transitionSpec = {
                        (fadeIn(animationSpec = tween(220, easing = Motion.Ease)) +
                            scaleIn(initialScale = 0.97f, animationSpec = tween(220, easing = Motion.Ease))) togetherWith
                            fadeOut(animationSpec = tween(110, easing = Motion.Ease))
                    },
                    label = "tab-content",
                    modifier = content,
                ) { current ->
                    when (current) {
                        Tab.STATUS -> StatusScreen(vm, Modifier.fillMaxSize())
                        Tab.CONTAINERS -> ContainersScreen(vm, Modifier.fillMaxSize())
                        Tab.SETTINGS -> SettingsScreen(vm, Modifier.fillMaxSize())
                    }
                }
            }
            if (wide) {
                // 宽屏右侧导航栏：放在内容后面（右侧），外层已经吃掉了系统栏 inset，这里不要再叠一层
                ExpressiveNavigationRail(
                    items = NAV_VISUALS,
                    selectedIndex = selectedIndex,
                    onSelect = { tab = NAV_ITEMS[it].tab },
                    modifier = Modifier.fillMaxHeight(),
                )
            }
        }
    }
}

/**
 * 设置读写异常的行内提示。文案按 issue 分条，技术串（异常信息、文件名）另起一行等宽，
 * 排查时能直接照抄路径，不用再猜是哪一种失败。
 */
@Composable
fun SettingsProblemBanner(
    problem: SettingsProblem?,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
) {
    if (problem == null) return
    val bodyId = when (problem.issue) {
        SettingsIssue.CORRUPT -> R.string.settings_issue_corrupt
        SettingsIssue.UNREADABLE -> R.string.settings_issue_unreadable
        SettingsIssue.MISSING_AFTER_SAVE -> R.string.settings_issue_missing
        SettingsIssue.RECOVERED_FROM_BACKUP -> R.string.settings_issue_recovered
        SettingsIssue.SAVE_FAILED -> R.string.settings_issue_save_failed
    }
    Card(
        modifier = modifier.fillMaxWidth(),
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.errorContainer),
    ) {
        Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Text(stringResource(R.string.settings_issue_title), style = MaterialTheme.typography.titleSmall)
            Text(stringResource(bodyId), style = MaterialTheme.typography.bodySmall)
            Mono(problem.detail)
            AnimatedTextButton(onClick = onDismiss, modifier = Modifier.fillMaxWidth()) {
                Text(stringResource(R.string.settings_issue_dismiss))
            }
        }
    }
}
