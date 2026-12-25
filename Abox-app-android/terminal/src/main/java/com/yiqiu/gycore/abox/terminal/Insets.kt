package com.yiqiu.gycore.abox.terminal

import android.content.res.Configuration
import android.view.View
import android.view.Window
import androidx.core.view.ViewCompat
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.updatePadding

/**
 * targetSdk 35 起系统强制 edge-to-edge：内容会画到状态栏和手势条底下，标题被时钟压住、
 * 底部按键被小白条切掉，都是这一个原因。这里只把「系统栏」的高度补进各自该让位的视图；
 * 键盘不在此列——它由 windowSoftInputMode 处理，再吃一次就是双重留白。
 */

/** 顶栏：把状态栏（含刘海）高度补进自己的 paddingTop。 */
fun View.padTopForStatusBars() {
    val base = paddingTop
    ViewCompat.setOnApplyWindowInsetsListener(this) { v, insets ->
        val top = base + insets.getInsets(
            WindowInsetsCompat.Type.statusBars() or WindowInsetsCompat.Type.displayCutout()
        ).top
        if (v.paddingTop != top) v.updatePadding(top = top)
        insets
    }
}

/**
 * 侧边抽屉：四边都让开系统栏与摄像头挖孔。抽屉从左侧拉出，横屏时挖孔正好落在左边，
 * 只补顶部会让镜头压住第一行会话和容器名。
 */
fun View.padForCutoutAndSystemBars() {
    ViewCompat.setOnApplyWindowInsetsListener(this) { v, insets ->
        val bars = insets.getInsets(
            WindowInsetsCompat.Type.systemBars() or WindowInsetsCompat.Type.displayCutout()
        )
        if (v.paddingLeft != bars.left || v.paddingTop != bars.top ||
            v.paddingRight != bars.right || v.paddingBottom != bars.bottom
        ) {
            v.updatePadding(left = bars.left, top = bars.top, right = bars.right, bottom = bars.bottom)
        }
        insets
    }
}

/**
 * 页面底部：手势导航条与输入法取更高的那个补进 paddingBottom。
 * 走 adjustResize 的设备会把窗口自己压缩、ime 报 0，两者不会重复计入。
 */
fun View.padBottomForBars() {
    val base = paddingBottom
    ViewCompat.setOnApplyWindowInsetsListener(this) { v, insets ->
        val bottom = base + insets.getInsets(
            WindowInsetsCompat.Type.ime() or WindowInsetsCompat.Type.navigationBars()
        ).bottom
        if (v.paddingBottom != bottom) v.updatePadding(bottom = bottom)
        insets
    }
}

/**
 * 底部特殊按键栏：横屏时导航条和摄像头挖孔落在左右两侧，只补底部会让最左/最右的键
 * 被系统条或挖孔遮住。四边里只让开左右的 systemBars/cutout 与底部的 ime/navigationBars；
 * 顶边由顶栏自己补，这里不动。
 */
fun View.padKeyBarForSystemBars() {
    val baseLeft = paddingLeft
    val baseRight = paddingRight
    val baseBottom = paddingBottom
    ViewCompat.setOnApplyWindowInsetsListener(this) { v, insets ->
        val sides = insets.getInsets(
            WindowInsetsCompat.Type.systemBars() or WindowInsetsCompat.Type.displayCutout()
        )
        val bottom = insets.getInsets(
            WindowInsetsCompat.Type.ime() or WindowInsetsCompat.Type.navigationBars()
        ).bottom
        val l = baseLeft + sides.left
        val r = baseRight + sides.right
        val b = baseBottom + bottom
        if (v.paddingLeft != l || v.paddingRight != r || v.paddingBottom != b) {
            v.updatePadding(left = l, right = r, bottom = b)
        }
        insets
    }
}

/**
 * 状态栏图标配色：浅底页面用深色图标，深底页面用浅色图标。
 * 终端页是恒定深色面，永远传 false，不跟主题翻转。
 */
fun Window.setLightStatusBar(lightBackground: Boolean) {
    WindowCompat.getInsetsController(this, decorView).isAppearanceLightStatusBars = lightBackground
}

/** 主题偏好 + 系统夜间模式 → 这一页是不是浅底（决定状态栏图标颜色）。 */
fun lightStatusBarFor(theme: String, uiMode: Int): Boolean = when (theme) {
    "light" -> true
    "dark" -> false
    else -> (uiMode and Configuration.UI_MODE_NIGHT_MASK) != Configuration.UI_MODE_NIGHT_YES
}
