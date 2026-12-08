package com.yiqiu.gycore.abox.ui.theme

import android.app.Activity
import android.os.Build
import androidx.appcompat.app.AppCompatDelegate
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.dynamicDarkColorScheme
import androidx.compose.material3.dynamicLightColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.material3.LocalContentColor
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.core.view.WindowCompat

// 与 Wails 版 style.css 的 --m3-* 令牌逐一对齐（M3 baseline purple），
// 换原生后视觉不用重新调，用户看到的配色不变。
private val LightColors = lightColorScheme(
    primary = Color(0xFF6750A4),
    onPrimary = Color(0xFFFFFFFF),
    primaryContainer = Color(0xFFEADDFF),
    onPrimaryContainer = Color(0xFF21005D),
    secondary = Color(0xFF625B71),
    onSecondary = Color(0xFFFFFFFF),
    secondaryContainer = Color(0xFFE8DEF8),
    onSecondaryContainer = Color(0xFF1D192B),
    tertiary = Color(0xFF7D5260),
    onTertiary = Color(0xFFFFFFFF),
    tertiaryContainer = Color(0xFFFFD8E4),
    onTertiaryContainer = Color(0xFF31111D),
    error = Color(0xFFB3261E),
    onError = Color(0xFFFFFFFF),
    errorContainer = Color(0xFFF9DEDC),
    onErrorContainer = Color(0xFF410E0B),
    background = Color(0xFFFEF7FF),
    onBackground = Color(0xFF1D1B20),
    surface = Color(0xFFFEF7FF),
    onSurface = Color(0xFF1D1B20),
    surfaceVariant = Color(0xFFE7E0EC),
    onSurfaceVariant = Color(0xFF49454F),
    surfaceContainerLowest = Color(0xFFFFFFFF),
    surfaceContainerLow = Color(0xFFF7F2FA),
    surfaceContainer = Color(0xFFF3EDF7),
    surfaceContainerHigh = Color(0xFFECE6F0),
    surfaceContainerHighest = Color(0xFFE6E0E9),
    outline = Color(0xFF79747E),
    outlineVariant = Color(0xFFCAC4D0),
    inverseSurface = Color(0xFF322F35),
    inverseOnSurface = Color(0xFFF5EFF7),
    inversePrimary = Color(0xFFD0BCFF),
)

private val DarkColors = darkColorScheme(
    primary = Color(0xFFD0BCFF),
    onPrimary = Color(0xFF381E72),
    primaryContainer = Color(0xFF4F378B),
    onPrimaryContainer = Color(0xFFEADDFF),
    secondary = Color(0xFFCCC2DC),
    onSecondary = Color(0xFF332D41),
    secondaryContainer = Color(0xFF4A4458),
    onSecondaryContainer = Color(0xFFE8DEF8),
    tertiary = Color(0xFFEFB8C8),
    onTertiary = Color(0xFF633B48),
    tertiaryContainer = Color(0xFF633B48),
    onTertiaryContainer = Color(0xFFFFD8E4),
    error = Color(0xFFF2B8B5),
    onError = Color(0xFF601410),
    errorContainer = Color(0xFF8C1D18),
    onErrorContainer = Color(0xFFF9DEDC),
    background = Color(0xFF141218),
    onBackground = Color(0xFFE6E0E9),
    surface = Color(0xFF141218),
    onSurface = Color(0xFFE6E0E9),
    surfaceVariant = Color(0xFF49454F),
    onSurfaceVariant = Color(0xFFCAC4D0),
    surfaceContainerLowest = Color(0xFF0B090C),
    surfaceContainerLow = Color(0xFF1D1B20),
    surfaceContainer = Color(0xFF211F26),
    surfaceContainerHigh = Color(0xFF2B2930),
    surfaceContainerHighest = Color(0xFF36343B),
    outline = Color(0xFF938F99),
    outlineVariant = Color(0xFF49454F),
    inverseSurface = Color(0xFFE6E0E9),
    inverseOnSurface = Color(0xFF322F35),
    inversePrimary = Color(0xFF6750A4),
)

/** 界面里另外用的语义色（运行中/已登记的圆点与 chip），M3 方案里没有这两支。 */
val SuccessLight = Color(0xFF386A20)
val SuccessDark = Color(0xFF9ED889)
val WarningLight = Color(0xFF8A5D00)
val WarningDark = Color(0xFFFAC468)

/** settings.theme：system / light / dark。 */
fun darkModeFor(theme: String, systemDark: Boolean): Boolean = when (theme) {
    "light" -> false
    "dark" -> true
    else -> systemDark
}

/** themeMode → AppCompat 的夜间模式常量。 */
private fun nightModeFor(theme: String): Int = when (theme) {
    "light" -> AppCompatDelegate.MODE_NIGHT_NO
    "dark" -> AppCompatDelegate.MODE_NIGHT_YES
    else -> AppCompatDelegate.MODE_NIGHT_FOLLOW_SYSTEM
}

@Composable
fun AboxTheme(
    themeMode: String = "system",
    dynamicColor: Boolean = true,
    content: @Composable () -> Unit,
) {
    val dark = darkModeFor(themeMode, isSystemInDarkTheme())
    val context = LocalContext.current
    val colorScheme = when {
        dynamicColor && Build.VERSION.SDK_INT >= Build.VERSION_CODES.S ->
            if (dark) dynamicDarkColorScheme(context) else dynamicLightColorScheme(context)
        dark -> DarkColors
        else -> LightColors
    }

    // 主题由 app 自己管，但 XML 窗口背景走的是 DayNight（跟系统 uiMode）。
    // 不同步的话会出现「系统浅色 + app 强制深色」：Compose 画深底，窗口背景仍是浅色，
    // 未被 Compose 覆盖的区域（含状态栏后面）就露出错误的一套（bug #6 的根因）。
    // 只在进程级 nightMode 与目标不同时才设置：setDefaultNightMode 会重建 Activity，
    // 无条件调用会和本副作用互相打回来形成死循环。getDefaultNightMode() 是进程级、
    // 跨重建保留的，重建后回来这里比较必然相等，因此收敛有保证。
    // 系统本身切明暗由 OS 重建 Activity 处理（DayNight 已跟随系统），不需要介入。
    val nightMode = nightModeFor(themeMode)
    LaunchedEffect(themeMode) {
        if (AppCompatDelegate.getDefaultNightMode() != nightMode) {
            AppCompatDelegate.setDefaultNightMode(nightMode)
        }
    }

    // enableEdgeToEdge() 在各 Activity 里按默认参数调用，图标明暗跟的是系统；
    // 这里按生效的 dark 覆写一次，否则暗色下状态栏图标不可见（bug #4）。
    SideEffect {
        val window = (context as? Activity)?.window ?: return@SideEffect
        val controller = WindowCompat.getInsetsController(window, window.decorView)
        controller.isAppearanceLightStatusBars = !dark
        controller.isAppearanceLightNavigationBars = !dark
    }

    // Material3 的 MaterialTheme 自己不设 LocalContentColor——只有 Surface / Scaffold 会设。
    // 欢迎页与同意页的根容器是裸 Column，于是没写 color 的 Text（标题、那行同意文字）
    // 全部落到 Compose 默认值纯黑：卡片里的正文正常、卡片外的文字发黑，深浅色都一样黑。
    // 在这里兜一次，比让每个页面各自套 Surface 少一个漏网点。
    val contentColor = colorScheme.onBackground
    CompositionLocalProvider(LocalContentColor provides contentColor) {
        MaterialTheme(
            colorScheme = colorScheme,
            typography = Typography(),
            content = content,
        )
    }
}
