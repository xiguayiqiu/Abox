package com.yiqiu.gycore.abox.ui

import android.content.Intent
import android.content.res.Configuration
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.systemBarsPadding
import androidx.compose.foundation.layout.windowInsetsTopHeight
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Build
import androidx.compose.material.icons.filled.Info
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.yiqiu.gycore.abox.AboutActivity
import com.yiqiu.gycore.abox.DoctorActivity
import com.yiqiu.gycore.abox.HelpActivity
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.core.AboxCompat
import com.yiqiu.gycore.abox.core.SettingsIssue
import com.yiqiu.gycore.abox.core.SettingsProblem
import com.yiqiu.gycore.abox.core.Versions
import com.yiqiu.gycore.abox.ui.components.AboxGlassTopBar
import com.yiqiu.gycore.abox.ui.components.AnimatedButton
import com.yiqiu.gycore.abox.ui.components.AnimatedIconButton
import com.yiqiu.gycore.abox.ui.components.AnimatedTextButton
import com.yiqiu.gycore.abox.ui.components.MCard
import com.yiqiu.gycore.abox.ui.components.Mono
import com.yiqiu.gycore.abox.ui.theme.LocalAboxDark
import com.yiqiu.gycore.abox.ui.screens.ContainersScreen
import com.yiqiu.gycore.abox.ui.screens.SettingsScreen
import com.yiqiu.gycore.abox.ui.screens.StatusScreen
import kotlinx.collections.immutable.persistentListOf
import kotlinx.coroutines.flow.filterNotNull
import kotlinx.coroutines.launch
import ui.feice.mochi.basic.MochiTabBarDefaults
import ui.feice.mochi.basic.MochiTabItem
import ui.feice.mochi.icons.MochiLucideIcon
import ui.feice.mochi.navigation.MochiNavigationRail
import ui.feice.mochi.navigation.MochiNavigationRailDefaults
import ui.feice.mochi.navigation.MochiTabScaffold
import ui.feice.mochi.navigation.rememberMochiTabScaffoldState

@Composable
fun AboxApp(vm: AboxViewModel, onWelcomePending: () -> Unit = {}) {
    val settings by vm.settings.collectAsState()
    val welcomePending = !settings.welcomeDone || settings.agreedAt.isEmpty()
    val problem by vm.container.settings.problem.collectAsState()

    if (welcomePending) {
        LaunchedEffect(welcomePending) { if (welcomePending) onWelcomePending() }
        Column(
            Modifier.fillMaxSize().systemBarsPadding().padding(24.dp),
            verticalArrangement = Arrangement.Center,
        ) {
            MCard {
                Text(
                    stringResource(R.string.welcome_activity_pending),
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            SettingsProblemBanner(problem, onDismiss = { vm.container.settings.acknowledgeProblem() })
        }
        return
    }

    val scope = rememberCoroutineScope()
    val aboxOutdated by vm.aboxOutdated.collectAsState()
    val aboxUpgrading by vm.aboxUpgrading.collectAsState()
    var outdatedDeclined by remember { mutableStateOf(false) }
    if (aboxOutdated && !outdatedDeclined) {
        val shown = vm.env.value?.version?.takeIf { it.isNotBlank() }
            ?.let { Versions.parse(it) } ?: stringResource(R.string.abox_old_unknown)
        AlertDialog(
            onDismissRequest = { },
            title = { Text(stringResource(R.string.abox_old_title)) },
            text = {
                Text(stringResource(R.string.abox_old_body, shown, AboxCompat.MIN_ABOX_VERSION))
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

    val ctx = LocalContext.current
    val statusLabel = stringResource(R.string.nav_status)
    val containersLabel = stringResource(R.string.nav_containers)
    val settingsLabel = stringResource(R.string.nav_settings)
    val tabs = remember(statusLabel, containersLabel, settingsLabel) {
        persistentListOf(
            MochiTabItem(statusLabel) { tint -> MochiLucideIcon("activity", tint = tint) },
            MochiTabItem(containersLabel) { tint -> MochiLucideIcon("box", tint = tint) },
            MochiTabItem(settingsLabel) { tint -> MochiLucideIcon("settings", tint = tint) },
        )
    }
    val tabState = rememberMochiTabScaffoldState(initialIndex = 0)
    androidx.activity.compose.BackHandler(enabled = tabState.selectedIndex != 0) { tabState.select(0) }

    // 暗色下 Mochi 默认悬浮栏用 surfaceContainerHigh（比卡片亮一档），叠加 adaptive 玻璃
    // 高光后在全局暗黑里最跳眼；压到与分组卡片同色阶并把指示器一起压暗，只保留选中态的可辨度。
    val dark = LocalAboxDark.current
    val tabColors = MochiTabBarDefaults.colors().let { base ->
        if (dark) base.copy(
            container = Color(0xFF222225).copy(alpha = 0.96f),
            indicator = Color(0xFF2C2C30),
        ) else base
    }
    @Composable
    fun pageContent(page: Int) {
        Column(Modifier.fillMaxSize()) {
            // MochiTitleBar 自带状态栏避让；统一换成 AboxGlassTopBar 后由这里补上。
            Spacer(Modifier.windowInsetsTopHeight(WindowInsets.statusBars))
            AboxGlassTopBar(
                title = {
                    Text(
                        when (page) {
                            0 -> stringResource(R.string.app_name)
                            1 -> containersLabel
                            else -> settingsLabel
                        },
                        color = MaterialTheme.colorScheme.onSurface,
                    )
                },
                actions = {
                    if (page == 0) {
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
                    }
                },
            )
            SettingsProblemBanner(problem, onDismiss = { vm.container.settings.acknowledgeProblem() })
            when (page) {
                0 -> StatusScreen(vm, Modifier.fillMaxSize(), active = tabState.selectedIndex == 0)
                1 -> ContainersScreen(vm, Modifier.fillMaxSize(), active = tabState.selectedIndex == 1)
                else -> SettingsScreen(vm, Modifier.fillMaxSize())
            }
        }
    }

    // 竖屏悬浮底栏与宽屏 Floating 侧栏的玻璃底色都由 bar 玻璃材质渲染，暗色默认折射成
    // surfaceContainerHigh（比分组卡片亮一档，全局暗黑里最跳眼）。套一层不透明暗色玻璃，
    // 压到与卡片同色阶，竖屏底栏与横屏侧栏共用，不影响页面其它玻璃。
    val railMaterials = if (dark) {
        val opaqueDark = ui.feice.mochi.theme.MochiGlassDefaults.Regular.copy(
            tint = Color(0xFF222225),
            adaptive = false,
            fallback = Color(0xFF222225),
        )
        ui.feice.mochi.theme.LocalMochiMaterials.current.copy(bar = opaqueDark)
    } else ui.feice.mochi.theme.LocalMochiMaterials.current
    val config = LocalConfiguration.current
    // 横屏与平板宽屏统一走右侧悬浮栏；只按方向判断会让平板竖屏落回
    // MochiTabScaffold 自带的左侧栏（且其暗色配色不吃我们传入的 tabColors）。
    val wideScreen = config.orientation == Configuration.ORIENTATION_LANDSCAPE || config.screenWidthDp >= 600
    CompositionLocalProvider(ui.feice.mochi.theme.LocalMochiMaterials provides railMaterials) {
        Box(
            Modifier
                .fillMaxSize()
                .background(ui.feice.mochi.theme.MochiDefaults.groupedBackground()),
        ) {
            if (wideScreen) {
                // 宽屏：菜单栏放右侧，内容区在左；侧栏不占底部，因此底部 inset 归零。
                Row(Modifier.fillMaxSize()) {
                    CompositionLocalProvider(ui.feice.mochi.navigation.LocalMochiBottomBarInset provides 0.dp) {
                        Box(Modifier.weight(1f).fillMaxHeight()) {
                            pageContent(tabState.selectedIndex)
                        }
                    }
                    // 与竖屏底栏一致：悬浮圆角玻璃胶囊 + 选中胶囊指示器，而不是贴边直条。
                    MochiNavigationRail(
                        items = tabs,
                        selectedIndex = tabState.selectedIndex,
                        onSelect = { tabState.select(it) },
                        preset = MochiNavigationRailDefaults.FloatingPreset,
                        colors = tabColors,
                        modifier = Modifier.fillMaxHeight(),
                    )
                }
            } else {
                MochiTabScaffold(
                    items = tabs,
                    state = tabState,
                    onSelect = { tabState.select(it) },
                    colors = tabColors,
                    swipeBetweenTabs = true,
                    collapseOnScroll = false,
                ) { page -> pageContent(page) }
            }
            SnackbarHost(
                hostState = snackbarHostState,
                modifier = Modifier
                    .align(Alignment.BottomCenter)
                    .fillMaxWidth()
                    .padding(bottom = 88.dp),
            )
        }
    }
}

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
    MCard(modifier = modifier) {
        Column(Modifier.padding(vertical = 4.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Text(stringResource(R.string.settings_issue_title), style = MaterialTheme.typography.titleSmall)
            Text(stringResource(bodyId), style = MaterialTheme.typography.bodySmall)
            Mono(problem.detail)
            AnimatedTextButton(onClick = onDismiss, modifier = Modifier.fillMaxWidth()) {
                Text(stringResource(R.string.settings_issue_dismiss))
            }
        }
    }
}
