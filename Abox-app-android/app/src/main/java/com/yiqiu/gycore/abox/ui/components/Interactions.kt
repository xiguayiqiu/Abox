package com.yiqiu.gycore.abox.ui.components

import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.RowScope
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.composed
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.unit.dp
import com.yiqiu.gycore.abox.ui.theme.LocalAboxDark
import com.yiqiu.gycore.abox.ui.theme.Motion
import ui.feice.mochi.basic.MochiButton
import ui.feice.mochi.basic.MochiButtonColors
import ui.feice.mochi.basic.MochiButtonDefaults
import ui.feice.mochi.basic.MochiButtonStyle
import ui.feice.mochi.basic.MochiIconButton
import androidx.compose.material3.LocalContentColor as M3LocalContentColor
import ui.feice.mochi.theme.LocalContentColor as MochiLocalContentColor

@Composable
fun Modifier.tapClick(
    enabled: Boolean = true,
    onClickLabel: String? = null,
    onClick: () -> Unit,
): Modifier {
    val interactionSource = remember { MutableInteractionSource() }
    val pressed by interactionSource.collectIsPressedAsState()
    val scale by animateFloatAsState(
        targetValue = if (pressed) Motion.PressScale else 1f,
        animationSpec = if (pressed) Motion.pressIn() else Motion.pressOut(),
        label = "tap-scale",
    )
    val alpha by animateFloatAsState(
        targetValue = if (pressed) Motion.PressAlpha else 1f,
        animationSpec = if (pressed) Motion.pressIn() else Motion.pressOut(),
        label = "tap-alpha",
    )
    return this
        .graphicsLayer {
            scaleX = scale
            scaleY = scale
            this.alpha = alpha
        }
        .clickable(
            interactionSource = interactionSource,
            indication = null,
            enabled = enabled,
            onClickLabel = onClickLabel,
            onClick = onClick,
        )
}

/**
 * Mochi 按钮只把前景色写进自己的 LocalContentColor，而页面里的 Text/Icon 用的仍是
 * Material 3 的 LocalContentColor；两者不互通，填充按钮上的文字就会和底色同色而看不见。
 * 这里按按钮样式把前景色同时提供给两套 CompositionLocal，并让 ButtonCore 直接用同一份颜色。
 */
@Composable
private fun buttonColorsFor(style: MochiButtonStyle, enabled: Boolean): MochiButtonColors {
    val colors = MochiButtonDefaults.colors(style)
    // Text 样式默认拿 primary（暗色下是蓝色 tint），在深色背景上对比不足；
    // 仅暗色模式把文本按钮改成背景前景色（白色），浅色模式保留原本的蓝色。
    val adjusted = if (style == MochiButtonStyle.Text && LocalAboxDark.current) {
        colors.copy(content = androidx.compose.material3.MaterialTheme.colorScheme.onBackground)
    } else colors
    return if (enabled) adjusted else adjusted.copy(content = adjusted.disabledContent)
}

@Composable
private fun ButtonContentColorProvider(
    contentColor: Color,
    content: @Composable () -> Unit,
) {
    CompositionLocalProvider(
        M3LocalContentColor provides contentColor,
        MochiLocalContentColor provides contentColor,
        content = content,
    )
}

@Composable
fun AnimatedIconButton(
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    content: @Composable () -> Unit,
) {
    val colors = buttonColorsFor(MochiButtonStyle.Glass, enabled)
    MochiIconButton(
        onClick = onClick,
        modifier = modifier,
        enabled = enabled,
        style = MochiButtonStyle.Glass,
        colors = colors,
        size = 40.dp,
    ) {
        ButtonContentColorProvider(colors.content, content)
    }
}

@Composable
fun AnimatedButton(
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    contentPadding: PaddingValues = MochiButtonDefaults.ContentPadding,
    shape: Shape = androidx.compose.foundation.shape.RoundedCornerShape(999.dp),
    content: @Composable RowScope.() -> Unit,
) {
    val colors = buttonColorsFor(MochiButtonStyle.Filled, enabled)
    MochiButton(
        onClick = onClick,
        modifier = modifier,
        enabled = enabled,
        style = MochiButtonStyle.Filled,
        colors = colors,
        contentPadding = contentPadding,
        minHeight = 44.dp,
    ) {
        ButtonContentColorProvider(colors.content) { content() }
    }
}

@Composable
fun AnimatedOutlinedButton(
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    contentPadding: PaddingValues = MochiButtonDefaults.ContentPadding,
    shape: Shape = androidx.compose.foundation.shape.RoundedCornerShape(999.dp),
    content: @Composable RowScope.() -> Unit,
) {
    val colors = buttonColorsFor(MochiButtonStyle.Outlined, enabled)
    MochiButton(
        onClick = onClick,
        modifier = modifier,
        enabled = enabled,
        style = MochiButtonStyle.Outlined,
        colors = colors,
        contentPadding = contentPadding,
        minHeight = 44.dp,
    ) {
        ButtonContentColorProvider(colors.content) { content() }
    }
}

@Composable
fun AnimatedTextButton(
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    contentPadding: PaddingValues = MochiButtonDefaults.ContentPadding,
    content: @Composable RowScope.() -> Unit,
) {
    val colors = buttonColorsFor(MochiButtonStyle.Text, enabled)
    MochiButton(
        onClick = onClick,
        modifier = modifier,
        enabled = enabled,
        style = MochiButtonStyle.Text,
        colors = colors,
        contentPadding = contentPadding,
        minHeight = 0.dp,
    ) {
        ButtonContentColorProvider(colors.content) { content() }
    }
}

@Composable
fun AnimatedSwitch(
    checked: Boolean,
    onCheckedChange: ((Boolean) -> Unit)?,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
) {
    ExpressiveSwitch(
        checked = checked,
        onCheckedChange = onCheckedChange,
        modifier = modifier,
        enabled = enabled,
    )
}

@Composable
fun Modifier.fieldFeedback(): Modifier = composed {
    var focused by remember { mutableStateOf(false) }
    val scale by animateFloatAsState(
        targetValue = if (focused) Motion.FieldFocusScale else 1f,
        animationSpec = Motion.transition(),
        label = "field-scale",
    )
    val alpha by animateFloatAsState(
        targetValue = if (focused) 1f else Motion.FieldIdleAlpha,
        animationSpec = Motion.transition(),
        label = "field-alpha",
    )
    this
        .graphicsLayer {
            scaleX = scale
            scaleY = scale
            this.alpha = alpha
        }
        .onFocusChanged { focused = it.isFocused }
}
