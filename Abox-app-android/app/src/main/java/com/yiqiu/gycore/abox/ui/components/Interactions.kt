package com.yiqiu.gycore.abox.ui.components

import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.RowScope
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.IconButton
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Switch
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.composed
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.graphicsLayer
import com.yiqiu.gycore.abox.ui.theme.Motion

/**
 * 自带按压反馈的可点击 modifier：点击（保留 ripple）+ 按下缩放/压暗，统一动效参数。
 *
 * 替代裸 `.clickable`：裸 clickable 只有 ripple，按下没有尺寸/透明度变化，
 * 在列表行这类大目标上显得「僵硬」。动效参数统一走 [Motion]。
 */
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
 * 带按压缩放动画的图标按钮。
 *
 * 在 Material3 的 IconButton 之上叠加统一按压反馈（缩放+压暗），
 * ripple 由组件内部的 interactionSource 继续提供。
 */
@Composable
fun AnimatedIconButton(
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    content: @Composable () -> Unit,
) {
    val interactionSource = remember { MutableInteractionSource() }
    val pressed by interactionSource.collectIsPressedAsState()
    val scale by animateFloatAsState(
        targetValue = if (pressed) Motion.PressScale else 1f,
        animationSpec = if (pressed) Motion.pressIn() else Motion.pressOut(),
        label = "icon-scale",
    )
    val alpha by animateFloatAsState(
        targetValue = if (pressed) Motion.PressAlpha else 1f,
        animationSpec = if (pressed) Motion.pressIn() else Motion.pressOut(),
        label = "icon-alpha",
    )
    IconButton(
        onClick = onClick,
        modifier = modifier.graphicsLayer {
            scaleX = scale
            scaleY = scale
            this.alpha = alpha
        },
        enabled = enabled,
        interactionSource = interactionSource,
    ) { content() }
}

/** 带按压缩放动画的填充按钮。 */
@Composable
fun AnimatedButton(
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    contentPadding: PaddingValues = ButtonDefaults.ContentPadding,
    shape: Shape = ButtonDefaults.shape,
    content: @Composable RowScope.() -> Unit,
) {
    val interactionSource = remember { MutableInteractionSource() }
    val pressed by interactionSource.collectIsPressedAsState()
    val scale by animateFloatAsState(
        targetValue = if (pressed) Motion.PressScale else 1f,
        animationSpec = if (pressed) Motion.pressIn() else Motion.pressOut(),
        label = "button-scale",
    )
    val alpha by animateFloatAsState(
        targetValue = if (pressed) Motion.PressAlpha else 1f,
        animationSpec = if (pressed) Motion.pressIn() else Motion.pressOut(),
        label = "button-alpha",
    )
    Button(
        onClick = onClick,
        modifier = modifier.graphicsLayer {
            scaleX = scale
            scaleY = scale
            this.alpha = alpha
        },
        enabled = enabled,
        contentPadding = contentPadding,
        shape = shape,
        interactionSource = interactionSource,
        content = content,
    )
}

/** 带按压缩放动画的描边按钮。 */
@Composable
fun AnimatedOutlinedButton(
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    contentPadding: PaddingValues = ButtonDefaults.ContentPadding,
    shape: Shape = ButtonDefaults.shape,
    content: @Composable RowScope.() -> Unit,
) {
    val interactionSource = remember { MutableInteractionSource() }
    val pressed by interactionSource.collectIsPressedAsState()
    val scale by animateFloatAsState(
        targetValue = if (pressed) Motion.PressScale else 1f,
        animationSpec = if (pressed) Motion.pressIn() else Motion.pressOut(),
        label = "outlined-scale",
    )
    val alpha by animateFloatAsState(
        targetValue = if (pressed) Motion.PressAlpha else 1f,
        animationSpec = if (pressed) Motion.pressIn() else Motion.pressOut(),
        label = "outlined-alpha",
    )
    OutlinedButton(
        onClick = onClick,
        modifier = modifier.graphicsLayer {
            scaleX = scale
            scaleY = scale
            this.alpha = alpha
        },
        enabled = enabled,
        contentPadding = contentPadding,
        shape = shape,
        interactionSource = interactionSource,
        content = content,
    )
}

/** 带按压缩放动画的文本按钮。 */
@Composable
fun AnimatedTextButton(
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    contentPadding: PaddingValues = ButtonDefaults.ContentPadding,
    content: @Composable RowScope.() -> Unit,
) {
    val interactionSource = remember { MutableInteractionSource() }
    val pressed by interactionSource.collectIsPressedAsState()
    val scale by animateFloatAsState(
        targetValue = if (pressed) Motion.PressScale else 1f,
        animationSpec = if (pressed) Motion.pressIn() else Motion.pressOut(),
        label = "text-button-scale",
    )
    val alpha by animateFloatAsState(
        targetValue = if (pressed) Motion.PressAlpha else 1f,
        animationSpec = if (pressed) Motion.pressIn() else Motion.pressOut(),
        label = "text-button-alpha",
    )
    TextButton(
        onClick = onClick,
        modifier = modifier.graphicsLayer {
            scaleX = scale
            scaleY = scale
            this.alpha = alpha
        },
        enabled = enabled,
        contentPadding = contentPadding,
        interactionSource = interactionSource,
        content = content,
    )
}

/** 带按压缩放动画的开关。Material3 自带滑块滑动/轨迹变色过渡，这里叠加统一按压反馈。 */
@Composable
fun AnimatedSwitch(
    checked: Boolean,
    onCheckedChange: ((Boolean) -> Unit)?,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
) {
    val interactionSource = remember { MutableInteractionSource() }
    val pressed by interactionSource.collectIsPressedAsState()
    val scale by animateFloatAsState(
        targetValue = if (pressed) Motion.PressScale else 1f,
        animationSpec = if (pressed) Motion.pressIn() else Motion.pressOut(),
        label = "switch-scale",
    )
    val alpha by animateFloatAsState(
        targetValue = if (pressed) Motion.PressAlpha else 1f,
        animationSpec = if (pressed) Motion.pressIn() else Motion.pressOut(),
        label = "switch-alpha",
    )
    Switch(
        checked = checked,
        onCheckedChange = onCheckedChange,
        modifier = modifier.graphicsLayer {
            scaleX = scale
            scaleY = scale
            this.alpha = alpha
        },
        enabled = enabled,
        interactionSource = interactionSource,
    )
}

/**
 * 输入框的聚焦反馈：未聚焦时略微透明，聚焦后轻微放大并回到全不透明。
 *
 * Material3 自带边框变色、标签浮起这些过渡，这里再叠一层整体动效，
 * 让输入框的焦点切换和全应用的按钮语言保持一致。用法：
 * `OutlinedTextField(modifier = Modifier.fillMaxWidth().fieldFeedback(), ...)`
 */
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
