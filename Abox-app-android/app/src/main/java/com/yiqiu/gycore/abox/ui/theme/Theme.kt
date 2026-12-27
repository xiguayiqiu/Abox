package com.yiqiu.gycore.abox.ui.theme

import android.app.Activity
import android.graphics.drawable.ColorDrawable
import androidx.appcompat.app.AppCompatDelegate
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialExpressiveTheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.MotionScheme
import androidx.compose.material3.Shapes
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.core.view.WindowCompat
import ui.feice.mochi.effect.glass.LocalMochiGlassDark
import ui.feice.mochi.icons.MochiLucide
import ui.feice.mochi.ios.IosPalette
import ui.feice.mochi.ios.LocalIosPalette
import ui.feice.mochi.ios.iosColorScheme
import ui.feice.mochi.ios.iosControlPalette
import ui.feice.mochi.ios.iosMaterials
import ui.feice.mochi.theme.LocalContentColor
import ui.feice.mochi.theme.LocalMochiControlPalette
import ui.feice.mochi.theme.MochiDefaults
import ui.feice.mochi.theme.MochiTheme
import ui.feice.mochi.theme.animateMochiColorScheme

/** 当前是否处于暗色模式：供组件按明暗选择前景色（如文本按钮）。 */
val LocalAboxDark = androidx.compose.runtime.staticCompositionLocalOf { false }

val SuccessLight = Color(0xFF34C759)
val SuccessDark = Color(0xFF30D158)
val WarningLight = Color(0xFFFF9500)
val WarningDark = Color(0xFFFF9F0A)

private val CUSTOM_TINTS = mapOf(
    "green" to Color(0xFF34C759),
    "blue" to Color(0xFF007AFF),
    "orange" to Color(0xFFFF9500),
    "red" to Color(0xFFFF3B30),
    "teal" to Color(0xFF00C7BE),
)

private val IosShapes = Shapes(
    extraSmall = RoundedCornerShape(10.dp),
    small = RoundedCornerShape(12.dp),
    medium = RoundedCornerShape(16.dp),
    large = RoundedCornerShape(22.dp),
    extraLarge = RoundedCornerShape(28.dp),
)

fun darkModeFor(theme: String, systemDark: Boolean): Boolean = when (theme) {
    "light" -> false
    "dark" -> true
    else -> systemDark
}

private fun nightModeFor(theme: String): Int = when (theme) {
    "light" -> AppCompatDelegate.MODE_NIGHT_NO
    "dark" -> AppCompatDelegate.MODE_NIGHT_YES
    else -> AppCompatDelegate.MODE_NIGHT_FOLLOW_SYSTEM
}

private fun tintFor(themeColor: String, dark: Boolean): Color =
    CUSTOM_TINTS[themeColor] ?: if (dark) Color(0xFF0A84FF) else Color(0xFF0088FF)

@Composable
fun AboxTheme(
    themeMode: String = "system",
    themeColor: String = "default",
    dynamicColor: Boolean = true,
    content: @Composable () -> Unit,
) {
    val dark = darkModeFor(themeMode, isSystemInDarkTheme())
    val context = LocalContext.current
    val ios = iosColorScheme(isDark = dark, pureBlackDark = false)
    val tint = tintFor(themeColor, dark)
    val scheme = ios.copy(
        primary = tint,
        onPrimary = Color.White,
        primaryContainer = tint.copy(alpha = if (dark) 0.24f else 0.14f),
        onPrimaryContainer = if (dark) Color.White else Color(0xFF1C1C1E),
        inversePrimary = tint,
    )
    val palette = IosPalette.of(isDark = dark, pureBlackDark = false).copy(tint = tint)

    val nightMode = nightModeFor(themeMode)
    LaunchedEffect(themeMode) {
        if (AppCompatDelegate.getDefaultNightMode() != nightMode) {
            AppCompatDelegate.setDefaultNightMode(nightMode)
        }
    }

    // 窗口底色跟分组背景一致：edge-to-edge 下状态栏、横屏宽屏内容区等未被
    // Compose 覆盖的区域会露出窗口底色，否则暗色横屏会漏出白底、白状态栏图标看不清。
    val groupedBg = MochiDefaults.groupedBackground()
    SideEffect {
        val window = (context as? Activity)?.window ?: return@SideEffect
        window.setBackgroundDrawable(ColorDrawable(groupedBg.toArgb()))
        val controller = WindowCompat.getInsetsController(window, window.decorView)
        controller.isAppearanceLightStatusBars = !dark
        controller.isAppearanceLightNavigationBars = !dark
    }

    CompositionLocalProvider(
        LocalIosPalette provides palette,
        LocalMochiControlPalette provides iosControlPalette(dark),
        LocalMochiGlassDark provides dark,
        LocalAboxDark provides dark,
    ) {
        MochiTheme(
            colors = animateMochiColorScheme(scheme),
            materials = iosMaterials(),
            content = {
                ProvideMochiIcons {
                    // Material 3 Expressive 官方主题：启用空间弹簧动效方案与形变形状令牌，
                    // 让 AlertDialog / Snackbar / 进度指示等标准组件与自绘控件动效一致；
                    // 配色与圆角仍沿用 iOS 玻璃色板，视觉不跳变。
                    androidx.compose.material3.MaterialExpressiveTheme(
                        colorScheme = m3FromIos(scheme),
                        motionScheme = MotionScheme.expressive(),
                        shapes = IosShapes,
                        typography = Typography(),
                        content = {
                            // M3 的 LocalContentColor 默认是 Color.Black，只有 Surface 等容器才会
                            // 按 colorScheme.onSurface 重设；AboxGlassScaffold 只是普通 Box，
                            // 暗色下表单里的 Text 就会读成黑字。两套 CompositionLocal 一起给到
                            // 前景色，任何页面、任何容器里都先有一致的可读默认色。
                            CompositionLocalProvider(
                                androidx.compose.material3.LocalContentColor provides scheme.onSurface,
                                LocalContentColor provides scheme.onSurface,
                                content = content,
                            )
                        },
                    )
                }
            },
        )
    }
}

@Composable
private fun ProvideMochiIcons(content: @Composable () -> Unit) {
    CompositionLocalProvider(ui.feice.mochi.theme.LocalMochiIconProvider provides MochiLucide.Provider, content = content)
}

private fun m3FromIos(c: ui.feice.mochi.theme.MochiColorScheme) = if (c.isDark) {
    darkColorScheme(
        primary = c.primary,
        onPrimary = c.onPrimary,
        primaryContainer = c.primaryContainer,
        onPrimaryContainer = c.onPrimaryContainer,
        secondary = c.secondary,
        onSecondary = c.onSecondary,
        secondaryContainer = c.secondaryContainer,
        onSecondaryContainer = c.onSecondaryContainer,
        tertiary = c.tertiary,
        onTertiary = c.onTertiary,
        tertiaryContainer = c.tertiaryContainer,
        onTertiaryContainer = c.onTertiaryContainer,
        error = c.error,
        onError = c.onError,
        errorContainer = c.errorContainer,
        onErrorContainer = c.onErrorContainer,
        background = c.background,
        onBackground = c.onBackground,
        surface = c.surface,
        onSurface = c.onSurface,
        surfaceVariant = c.surfaceVariant,
        onSurfaceVariant = c.onSurfaceVariant,
        surfaceContainerLowest = c.surfaceContainerLowest,
        surfaceContainerLow = c.surfaceContainerLow,
        surfaceContainer = c.surfaceContainer,
        surfaceContainerHigh = c.surfaceContainerHigh,
        surfaceContainerHighest = c.surfaceContainerHighest,
        outline = c.outline,
        outlineVariant = c.outlineVariant,
        inverseSurface = c.inverseSurface,
        inverseOnSurface = c.inverseOnSurface,
        inversePrimary = c.inversePrimary,
        scrim = c.scrim,
    )
} else {
    lightColorScheme(
        primary = c.primary,
        onPrimary = c.onPrimary,
        primaryContainer = c.primaryContainer,
        onPrimaryContainer = c.onPrimaryContainer,
        secondary = c.secondary,
        onSecondary = c.onSecondary,
        secondaryContainer = c.secondaryContainer,
        onSecondaryContainer = c.onSecondaryContainer,
        tertiary = c.tertiary,
        onTertiary = c.onTertiary,
        tertiaryContainer = c.tertiaryContainer,
        onTertiaryContainer = c.onTertiaryContainer,
        error = c.error,
        onError = c.onError,
        errorContainer = c.errorContainer,
        onErrorContainer = c.onErrorContainer,
        background = c.background,
        onBackground = c.onBackground,
        surface = c.surface,
        onSurface = c.onSurface,
        surfaceVariant = c.surfaceVariant,
        onSurfaceVariant = c.onSurfaceVariant,
        surfaceContainerLowest = c.surfaceContainerLowest,
        surfaceContainerLow = c.surfaceContainerLow,
        surfaceContainer = c.surfaceContainer,
        surfaceContainerHigh = c.surfaceContainerHigh,
        surfaceContainerHighest = c.surfaceContainerHighest,
        outline = c.outline,
        outlineVariant = c.outlineVariant,
        inverseSurface = c.inverseSurface,
        inverseOnSurface = c.inverseOnSurface,
        inversePrimary = c.inversePrimary,
        scrim = c.scrim,
    )
}
