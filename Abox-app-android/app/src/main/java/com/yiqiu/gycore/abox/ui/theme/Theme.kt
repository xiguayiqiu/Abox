package com.yiqiu.gycore.abox.ui.theme

import android.app.Activity
import android.os.Build
import androidx.appcompat.app.AppCompatDelegate
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Shapes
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
import androidx.compose.ui.unit.dp
import androidx.core.view.WindowCompat
import androidx.compose.foundation.shape.RoundedCornerShape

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

// 亮色模式可选配色（墨绿/亮蓝/暖橙）。只重写主色调相关的槽位，
// 中性面/背景沿 M3 的对应基调走，保证按钮、卡片在任意配色下都可读。
private val GreenLightColors = lightColorScheme(
    primary = Color(0xFF386A20),
    onPrimary = Color(0xFFFFFFFF),
    primaryContainer = Color(0xFFA9F28C),
    onPrimaryContainer = Color(0xFF002200),
    secondary = Color(0xFF55624B),
    onSecondary = Color(0xFFFFFFFF),
    secondaryContainer = Color(0xFFD8E8CC),
    onSecondaryContainer = Color(0xFF141D10),
    tertiary = Color(0xFF386663),
    onTertiary = Color(0xFFFFFFFF),
    tertiaryContainer = Color(0xFFBCEBE7),
    onTertiaryContainer = Color(0xFF00201E),
    error = Color(0xFFB3261E),
    onError = Color(0xFFFFFFFF),
    errorContainer = Color(0xFFF9DEDC),
    onErrorContainer = Color(0xFF410E0B),
    background = Color(0xFFFDFDF6),
    onBackground = Color(0xFF1A1C18),
    surface = Color(0xFFFDFDF6),
    onSurface = Color(0xFF1A1C18),
    surfaceVariant = Color(0xFFE1E4D8),
    onSurfaceVariant = Color(0xFF44483F),
    surfaceContainerLowest = Color(0xFFFFFFFF),
    surfaceContainerLow = Color(0xFFF7F8F0),
    surfaceContainer = Color(0xFFF1F2EA),
    surfaceContainerHigh = Color(0xFFECEDE4),
    surfaceContainerHighest = Color(0xFFE6E7DE),
    outline = Color(0xFF75796D),
    outlineVariant = Color(0xFFC5C9BC),
    inverseSurface = Color(0xFF2F312D),
    inverseOnSurface = Color(0xFFF2F1EA),
    inversePrimary = Color(0xFF8ED574),
)

private val GreenDarkColors = darkColorScheme(
    primary = Color(0xFF8ED574),
    onPrimary = Color(0xFF00390A),
    primaryContainer = Color(0xFF225300),
    onPrimaryContainer = Color(0xFFA9F28C),
    secondary = Color(0xFFBCD5AF),
    onSecondary = Color(0xFF263523),
    secondaryContainer = Color(0xFF3C4B37),
    onSecondaryContainer = Color(0xFFD8E8CC),
    tertiary = Color(0xFFA1CFCA),
    onTertiary = Color(0xFF0B3634),
    tertiaryContainer = Color(0xFF234E4B),
    onTertiaryContainer = Color(0xFFBCEBE7),
    error = Color(0xFFF2B8B5),
    onError = Color(0xFF601410),
    errorContainer = Color(0xFF8C1D18),
    onErrorContainer = Color(0xFFF9DEDC),
    background = Color(0xFF1A1C18),
    onBackground = Color(0xFFE2E3DD),
    surface = Color(0xFF1A1C18),
    onSurface = Color(0xFFE2E3DD),
    surfaceVariant = Color(0xFF44483F),
    onSurfaceVariant = Color(0xFFC5C9BC),
    surfaceContainerLowest = Color(0xFF141612),
    surfaceContainerLow = Color(0xFF22241F),
    surfaceContainer = Color(0xFF262824),
    surfaceContainerHigh = Color(0xFF31322E),
    surfaceContainerHighest = Color(0xFF3B3D39),
    outline = Color(0xFF909488),
    outlineVariant = Color(0xFF44483F),
    inverseSurface = Color(0xFFE2E3DD),
    inverseOnSurface = Color(0xFF2F312D),
    inversePrimary = Color(0xFF386A20),
)

private val BlueLightColors = lightColorScheme(
    primary = Color(0xFF1565C0),
    onPrimary = Color(0xFFFFFFFF),
    primaryContainer = Color(0xFFD6E3FF),
    onPrimaryContainer = Color(0xFF001B3D),
    secondary = Color(0xFF565E71),
    onSecondary = Color(0xFFFFFFFF),
    secondaryContainer = Color(0xFFDAE2F9),
    onSecondaryContainer = Color(0xFF131C2B),
    tertiary = Color(0xFF705575),
    onTertiary = Color(0xFFFFFFFF),
    tertiaryContainer = Color(0xFFFAD8FE),
    onTertiaryContainer = Color(0xFF291232),
    error = Color(0xFFB3261E),
    onError = Color(0xFFFFFFFF),
    errorContainer = Color(0xFFF9DEDC),
    onErrorContainer = Color(0xFF410E0B),
    background = Color(0xFFFCFCFF),
    onBackground = Color(0xFF1A1B1F),
    surface = Color(0xFFFCFCFF),
    onSurface = Color(0xFF1A1B1F),
    surfaceVariant = Color(0xFFE2E2EA),
    onSurfaceVariant = Color(0xFF45464F),
    surfaceContainerLowest = Color(0xFFFFFFFF),
    surfaceContainerLow = Color(0xFFF6F6FB),
    surfaceContainer = Color(0xFFF0F1F5),
    surfaceContainerHigh = Color(0xFFEAEBF0),
    surfaceContainerHighest = Color(0xFFE4E5EA),
    outline = Color(0xFF75777F),
    outlineVariant = Color(0xFFC6C6CF),
    inverseSurface = Color(0xFF2F3036),
    inverseOnSurface = Color(0xFFF2F0F7),
    inversePrimary = Color(0xFFA9C7FF),
)

private val BlueDarkColors = darkColorScheme(
    primary = Color(0xFFA9C7FF),
    onPrimary = Color(0xFF0A305F),
    primaryContainer = Color(0xFF00408A),
    onPrimaryContainer = Color(0xFFD6E3FF),
    secondary = Color(0xFFBEC6DC),
    onSecondary = Color(0xFF283141),
    secondaryContainer = Color(0xFF3E4759),
    onSecondaryContainer = Color(0xFFDAE2F9),
    tertiary = Color(0xFFDDBDE1),
    onTertiary = Color(0xFF3F2747),
    tertiaryContainer = Color(0xFF573D5E),
    onTertiaryContainer = Color(0xFFFAD8FE),
    error = Color(0xFFF2B8B5),
    onError = Color(0xFF601410),
    errorContainer = Color(0xFF8C1D18),
    onErrorContainer = Color(0xFFF9DEDC),
    background = Color(0xFF1A1B1F),
    onBackground = Color(0xFFE4E2E9),
    surface = Color(0xFF1A1B1F),
    onSurface = Color(0xFFE4E2E9),
    surfaceVariant = Color(0xFF45464F),
    onSurfaceVariant = Color(0xFFC6C6CF),
    surfaceContainerLowest = Color(0xFF141519),
    surfaceContainerLow = Color(0xFF222327),
    surfaceContainer = Color(0xFF27282C),
    surfaceContainerHigh = Color(0xFF313237),
    surfaceContainerHighest = Color(0xFF3C3D42),
    outline = Color(0xFF90929B),
    outlineVariant = Color(0xFF45464F),
    inverseSurface = Color(0xFFE4E2E9),
    inverseOnSurface = Color(0xFF2F3036),
    inversePrimary = Color(0xFF1565C0),
)

private val OrangeLightColors = lightColorScheme(
    primary = Color(0xFFB84A00),
    onPrimary = Color(0xFFFFFFFF),
    primaryContainer = Color(0xFFFFDCC7),
    onPrimaryContainer = Color(0xFF361400),
    secondary = Color(0xFF73594A),
    onSecondary = Color(0xFFFFFFFF),
    secondaryContainer = Color(0xFFFFDCC8),
    onSecondaryContainer = Color(0xFF291806),
    tertiary = Color(0xFF5E6042),
    onTertiary = Color(0xFFFFFFFF),
    tertiaryContainer = Color(0xFFE4E5BD),
    onTertiaryContainer = Color(0xFF1A1C06),
    error = Color(0xFFB3261E),
    onError = Color(0xFFFFFFFF),
    errorContainer = Color(0xFFF9DEDC),
    onErrorContainer = Color(0xFF410E0B),
    background = Color(0xFFFFF8F5),
    onBackground = Color(0xFF221A15),
    surface = Color(0xFFFFF8F5),
    onSurface = Color(0xFF221A15),
    surfaceVariant = Color(0xFFF3DFD5),
    onSurfaceVariant = Color(0xFF52443C),
    surfaceContainerLowest = Color(0xFFFFFFFF),
    surfaceContainerLow = Color(0xFFFEF1EA),
    surfaceContainer = Color(0xFFF8EAE2),
    surfaceContainerHigh = Color(0xFFF2E4DC),
    surfaceContainerHighest = Color(0xFFECDED6),
    outline = Color(0xFF85736A),
    outlineVariant = Color(0xFFD7C2B8),
    inverseSurface = Color(0xFF382E29),
    inverseOnSurface = Color(0xFFFFEDE3),
    inversePrimary = Color(0xFFFFB68A),
)

private val OrangeDarkColors = darkColorScheme(
    primary = Color(0xFFFFB68A),
    onPrimary = Color(0xFF5B2300),
    primaryContainer = Color(0xFF8A3600),
    onPrimaryContainer = Color(0xFFFFDCC7),
    secondary = Color(0xFFE5BEAB),
    onSecondary = Color(0xFF422C1E),
    secondaryContainer = Color(0xFF5B4233),
    onSecondaryContainer = Color(0xFFFFDCC8),
    tertiary = Color(0xFFC8C9A3),
    onTertiary = Color(0xFF30311A),
    tertiaryContainer = Color(0xFF46472E),
    onTertiaryContainer = Color(0xFFE4E5BD),
    error = Color(0xFFF2B8B5),
    onError = Color(0xFF601410),
    errorContainer = Color(0xFF8C1D18),
    onErrorContainer = Color(0xFFF9DEDC),
    background = Color(0xFF221A15),
    onBackground = Color(0xFFEFE0D8),
    surface = Color(0xFF221A15),
    onSurface = Color(0xFFEFE0D8),
    surfaceVariant = Color(0xFF52443C),
    onSurfaceVariant = Color(0xFFD7C2B8),
    surfaceContainerLowest = Color(0xFF1C150F),
    surfaceContainerLow = Color(0xFF2A221D),
    surfaceContainer = Color(0xFF2F2621),
    surfaceContainerHigh = Color(0xFF3A302A),
    surfaceContainerHighest = Color(0xFF453A35),
    outline = Color(0xFFA08D84),
    outlineVariant = Color(0xFF52443C),
    inverseSurface = Color(0xFFEFE0D8),
    inverseOnSurface = Color(0xFF382E29),
    inversePrimary = Color(0xFFB84A00),
)

private val RedLightColors = lightColorScheme(
    primary = Color(0xFFB3261E),
    onPrimary = Color(0xFFFFFFFF),
    primaryContainer = Color(0xFFFFDAD7),
    onPrimaryContainer = Color(0xFF3E0502),
    secondary = Color(0xFF775652),
    onSecondary = Color(0xFFFFFFFF),
    secondaryContainer = Color(0xFFFFDAD6),
    onSecondaryContainer = Color(0xFF2C150F),
    tertiary = Color(0xFF705C2E),
    onTertiary = Color(0xFFFFFFFF),
    tertiaryContainer = Color(0xFFFBE08E),
    onTertiaryContainer = Color(0xFF231A00),
    error = Color(0xFFB3261E),
    onError = Color(0xFFFFFFFF),
    errorContainer = Color(0xFFF9DEDC),
    onErrorContainer = Color(0xFF410E0B),
    background = Color(0xFFFFF8F7),
    onBackground = Color(0xFF231918),
    surface = Color(0xFFFFF8F7),
    onSurface = Color(0xFF231918),
    surfaceVariant = Color(0xFFF5DDDA),
    onSurfaceVariant = Color(0xFF53433F),
    surfaceContainerLowest = Color(0xFFFFFFFF),
    surfaceContainerLow = Color(0xFFFFF0EF),
    surfaceContainer = Color(0xFFFAE9E7),
    surfaceContainerHigh = Color(0xFFF5E2E0),
    surfaceContainerHighest = Color(0xFFEFDDDB),
    outline = Color(0xFF85736F),
    outlineVariant = Color(0xFFD9C2BF),
    inverseSurface = Color(0xFF3A2D2C),
    inverseOnSurface = Color(0xFFFFEBE9),
    inversePrimary = Color(0xFFFFB4AB),
)

private val RedDarkColors = darkColorScheme(
    primary = Color(0xFFFFB4AB),
    onPrimary = Color(0xFF690005),
    primaryContainer = Color(0xFF93000A),
    onPrimaryContainer = Color(0xFFFFDAD7),
    secondary = Color(0xFFE7BDB9),
    onSecondary = Color(0xFF442925),
    secondaryContainer = Color(0xFF5D3F3B),
    onSecondaryContainer = Color(0xFFFFDAD6),
    tertiary = Color(0xFFDEC48C),
    onTertiary = Color(0xFF3B2E04),
    tertiaryContainer = Color(0xFF554419),
    onTertiaryContainer = Color(0xFFFBE08E),
    error = Color(0xFFF2B8B5),
    onError = Color(0xFF601410),
    errorContainer = Color(0xFF8C1D18),
    onErrorContainer = Color(0xFFF9DEDC),
    background = Color(0xFF231918),
    onBackground = Color(0xFFEFE0DE),
    surface = Color(0xFF231918),
    onSurface = Color(0xFFEFE0DE),
    surfaceVariant = Color(0xFF53433F),
    onSurfaceVariant = Color(0xFFD9C2BF),
    surfaceContainerLowest = Color(0xFF1D1413),
    surfaceContainerLow = Color(0xFF2B201F),
    surfaceContainer = Color(0xFF302423),
    surfaceContainerHigh = Color(0xFF3A2E2D),
    surfaceContainerHighest = Color(0xFF463837),
    outline = Color(0xFFA08C88),
    outlineVariant = Color(0xFF53433F),
    inverseSurface = Color(0xFFEFE0DE),
    inverseOnSurface = Color(0xFF3A2D2C),
    inversePrimary = Color(0xFFB3261E),
)

private val TealLightColors = lightColorScheme(
    primary = Color(0xFF00696D),
    onPrimary = Color(0xFFFFFFFF),
    primaryContainer = Color(0xFF9CF0F6),
    onPrimaryContainer = Color(0xFF002022),
    secondary = Color(0xFF4A6365),
    onSecondary = Color(0xFFFFFFFF),
    secondaryContainer = Color(0xFFCCE8EA),
    onSecondaryContainer = Color(0xFF051F21),
    tertiary = Color(0xFF555F7E),
    onTertiary = Color(0xFFFFFFFF),
    tertiaryContainer = Color(0xFFDCE4FF),
    onTertiaryContainer = Color(0xFF111C39),
    error = Color(0xFFBA1A1A),
    onError = Color(0xFFFFFFFF),
    errorContainer = Color(0xFFFFDAD6),
    onErrorContainer = Color(0xFF410002),
    background = Color(0xFFF5FBFB),
    onBackground = Color(0xFF171D1E),
    surface = Color(0xFFF5FBFB),
    onSurface = Color(0xFF171D1E),
    surfaceVariant = Color(0xFFDAE4E5),
    onSurfaceVariant = Color(0xFF3F494A),
    surfaceContainerLowest = Color(0xFFFFFFFF),
    surfaceContainerLow = Color(0xFFEFF5F6),
    surfaceContainer = Color(0xFFE9EFF0),
    surfaceContainerHigh = Color(0xFFE3E9EA),
    surfaceContainerHighest = Color(0xFFDEE4E5),
    outline = Color(0xFF6F797A),
    outlineVariant = Color(0xFFBEC8C9),
    inverseSurface = Color(0xFF2B3233),
    inverseOnSurface = Color(0xFFEFF7F8),
    inversePrimary = Color(0xFF80D4D9),
)

private val TealDarkColors = darkColorScheme(
    primary = Color(0xFF80D4D9),
    onPrimary = Color(0xFF003739),
    primaryContainer = Color(0xFF004F53),
    onPrimaryContainer = Color(0xFF9CF0F6),
    secondary = Color(0xFFB0CCCE),
    onSecondary = Color(0xFF1B3436),
    secondaryContainer = Color(0xFF324B4D),
    onSecondaryContainer = Color(0xFFCCE8EA),
    tertiary = Color(0xFFBAC8F0),
    onTertiary = Color(0xFF26314F),
    tertiaryContainer = Color(0xFF3D4765),
    onTertiaryContainer = Color(0xFFDCE4FF),
    error = Color(0xFFFFB4AB),
    onError = Color(0xFF690005),
    errorContainer = Color(0xFF93000A),
    onErrorContainer = Color(0xFFFFDAD6),
    background = Color(0xFF101414),
    onBackground = Color(0xFFDFE4E5),
    surface = Color(0xFF101414),
    onSurface = Color(0xFFDFE4E5),
    surfaceVariant = Color(0xFF3F494A),
    onSurfaceVariant = Color(0xFFBEC8C9),
    surfaceContainerLowest = Color(0xFF0B0F0F),
    surfaceContainerLow = Color(0xFF181C1D),
    surfaceContainer = Color(0xFF1C2021),
    surfaceContainerHigh = Color(0xFF272B2B),
    surfaceContainerHighest = Color(0xFF313536),
    outline = Color(0xFF889293),
    outlineVariant = Color(0xFF3F494A),
    inverseSurface = Color(0xFFDFE4E5),
    inverseOnSurface = Color(0xFF2B3233),
    inversePrimary = Color(0xFF00696D),
)

/** 界面里另外用的语义色（运行中/已登记的圆点与 chip），M3 方案里没有这两支。 */
val SuccessLight = Color(0xFF386A20)
val SuccessDark = Color(0xFF9ED889)
val WarningLight = Color(0xFF8A5D00)
val WarningDark = Color(0xFFFAC468)

// Android 17（M3 Expressive）形状层级：控件/卡片/弹窗比 M3 基线更圆润
private val AboxShapes = Shapes(
    extraSmall = RoundedCornerShape(6.dp),
    small = RoundedCornerShape(10.dp),
    medium = RoundedCornerShape(16.dp),
    large = RoundedCornerShape(20.dp),
    extraLarge = RoundedCornerShape(28.dp),
)

/** settings.theme：system / light / dark。 */fun darkModeFor(theme: String, systemDark: Boolean): Boolean = when (theme) {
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

/**
 * settings.themeColor 的合法取值；default = M3 基线紫（或 Android 12+ 动态取色）。
 * 自定义配色优先于动态取色：选了主题色，系统壁纸色就不再盖上来。
 */
private val CUSTOM_COLORS = setOf("green", "blue", "orange", "red", "teal")

@Composable
fun AboxTheme(
    themeMode: String = "system",
    themeColor: String = "default",
    dynamicColor: Boolean = true,
    content: @Composable () -> Unit,
) {
    val dark = darkModeFor(themeMode, isSystemInDarkTheme())
    val context = LocalContext.current
    val custom = themeColor in CUSTOM_COLORS
    val colorScheme = when {
        // 自定义主题色：无论明暗都套对应色板，dynamic 只在默认色板下生效
        custom && dark -> when (themeColor) {
            "green" -> GreenDarkColors
            "blue" -> BlueDarkColors
            "red" -> RedDarkColors
            else -> when (themeColor) {
                "teal" -> TealDarkColors
                else -> OrangeDarkColors
            }
        }
        custom -> when (themeColor) {
            "green" -> GreenLightColors
            "blue" -> BlueLightColors
            "red" -> RedLightColors
            else -> when (themeColor) {
                "teal" -> TealLightColors
                else -> OrangeLightColors
            }
        }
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
            shapes = AboxShapes,
            typography = Typography(),
            content = content,
        )
    }
}
