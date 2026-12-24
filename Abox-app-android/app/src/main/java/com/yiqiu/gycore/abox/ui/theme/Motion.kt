package com.yiqiu.gycore.abox.ui.theme

import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.ui.unit.IntOffset

/**
 * 全应用统一的动效规范：时长、缓动、按压反馈参数只在这里定义。
 *
 * 所有按压反馈（按钮、图标、可点击卡片）共用同一套参数，保证整台机器上的
 * 交互语言一致：按下 120ms 收（缩放+压暗），松开 180ms 弹回（FastOutSlowIn）。
 * 时长刻意压在这个区间：太快没有存在感，太慢在列表页会显得粘手。
 */
object Motion {
    /** 按下：手指落下去的压缩时长。 */
    const val PressInMs = 120

    /** 松开：弹回原样的时长，比按下略长一点，缓出曲线收尾更自然。 */
    const val PressOutMs = 180

    /** 按压时整体缩放到的比例。 */
    const val PressScale = 0.96f

    /** 按压时内容透明度，配合缩放给出手感层次。 */
    const val PressAlpha = 0.9f

    /** 输入框聚焦时的轻微放大比例，配合透明度变化做出「抬起来」的手感。 */
    const val FieldFocusScale = 1.01f

    /** 输入框未聚焦时略微透明的程度（聚焦后回到 1.0）。 */
    const val FieldIdleAlpha = 0.95f

    /** 输入框聚焦 / 列表项出现等非按压过渡的时长。 */
    const val TransitionMs = 200

    /** 统一的缓动曲线：FastOutSlowIn 是最接近 Material 手感的默认值。 */
    val Ease = FastOutSlowInEasing

    /** 按压进场（按下）：Android 17 的柔性弹簧，快速收下去。 */
    fun pressIn() = spring<Float>(dampingRatio = 1f, stiffness = 1000f)

    /** 按压回弹（松开）：带一点过冲的空间弹簧（M3 Expressive spatial default，stiffness 380）。 */
    fun pressOut() = spring<Float>(dampingRatio = 0.55f, stiffness = 380f)

    /** M3 Expressive 控件形变/位置弹簧（如开关滑块、滑块把手宽度）。 */
    fun spatial(dampingRatio: Float = 0.7f) = spring<Float>(dampingRatio = dampingRatio, stiffness = 380f)

    /** 通用 200ms 过渡动画规格。 */
    fun transition() = tween<Float>(durationMillis = TransitionMs, easing = Ease)

    /** 通用 200ms 过渡动画规格（IntOffset 版本，给滑入滑出这类位移用）。 */
    fun transitionInt() = tween<IntOffset>(durationMillis = TransitionMs, easing = Ease)
}
