package com.yiqiu.gycore.abox.ui.components

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.spring
import androidx.compose.animation.expandHorizontally
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkHorizontally
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.drag
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.Close
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.disabled
import androidx.compose.ui.semantics.progressBarRangeInfo
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.setProgress
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import kotlin.math.roundToInt

// Android 17（Material 3 Expressive）控件样式：
// 开关轨道 52×32、滑块在 16/24/28dp 之间弹性形变、轨道用 ✓/✕ 图标表达状态；
// 复选框/单选框 20dp、选中用 ✓ 取代实心圆点；滑块是 16dp 粗轨道 + 竖向胶囊把手；
// 可选项芯片圆角 8→10dp 形变、选中带 ✓。全部用 M3 Expressive 空间弹簧（stiffness 380）驱动。

private fun lerpDp(start: Dp, end: Dp, t: Float): Dp =
    (start.value + (end.value - start.value) * t).dp

/**
 * Android 17 风格开关：52×32 的胶囊轨道，滑块按压时从 16/24dp 弹到 28dp，
 * 关闭态滑块内显示 ✕、开启态显示 ✓（随滑块变大淡入）。
 */
@Composable
fun ExpressiveSwitch(
    checked: Boolean,
    onCheckedChange: ((Boolean) -> Unit)?,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
) {
    val scheme = MaterialTheme.colorScheme
    val interactive = enabled && onCheckedChange != null
    val interactionSource = remember { MutableInteractionSource() }
    val pressed by interactionSource.collectIsPressedAsState()

    // 位置与尺寸各用一根弹簧：位置带回弹（0.55），尺寸收敛更快（0.7），与 M3 Expressive 开关一致
    val pos by animateFloatAsState(
        targetValue = if (checked) 1f else 0f,
        animationSpec = spring(dampingRatio = 0.55f, stiffness = 380f),
        label = "exp-switch-pos",
    )
    val thumbDp by animateFloatAsState(
        targetValue = when {
            pressed && interactive -> 28f
            checked -> 24f
            else -> 16f
        },
        animationSpec = spring(dampingRatio = 0.7f, stiffness = 380f),
        label = "exp-switch-thumb",
    )
    val thumb = thumbDp.dp
    val trackColor by animateColorAsState(
        targetValue = if (checked) scheme.primary else scheme.surfaceContainerHighest,
        label = "exp-switch-track",
    )
    val borderColor by animateColorAsState(
        targetValue = if (checked) scheme.primary else scheme.outline,
        label = "exp-switch-border",
    )
    val thumbColor by animateColorAsState(
        targetValue = if (checked) scheme.onPrimary else scheme.outline,
        label = "exp-switch-thumb-color",
    )
    val iconT = ((thumbDp - 16f) / 8f).coerceIn(0f, 1f)
    val borderShape = RoundedCornerShape(50)

    Box(
        modifier
            .size(width = 52.dp, height = 32.dp)
            .alpha(if (enabled) 1f else 0.38f)
            .toggleable(
                value = checked,
                enabled = interactive,
                role = Role.Switch,
                interactionSource = interactionSource,
                indication = null,
                onValueChange = { onCheckedChange?.invoke(it) },
            ),
    ) {
        Box(
            Modifier
                .fillMaxSize()
                .clip(borderShape)
                .background(trackColor)
                .border(2.dp, borderColor, borderShape),
        )
        val left = lerpDp(4.dp, 52.dp - 4.dp - thumb, pos)
        Box(
            Modifier
                // CenterStart 已经做了垂直居中，offset 只负责水平位置；
                // 再叠一个 y 偏移会把圆点整体压到轨道下沿。
                .align(Alignment.CenterStart)
                .offset(x = left)
                .size(thumb)
                .clip(CircleShape)
                .background(thumbColor),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                imageVector = if (checked) Icons.Filled.Check else Icons.Filled.Close,
                contentDescription = null,
                tint = if (checked) scheme.primary else scheme.surface,
                modifier = Modifier
                    .size(16.dp)
                    .graphicsLayer {
                        alpha = iconT
                        scaleX = 0.5f + 0.5f * iconT
                        scaleY = 0.5f + 0.5f * iconT
                    },
            )
        }
    }
}

/**
 * 选项之间的分隔线：Android 17 设置列表那种分组样式——同组选项紧挨着排，
 * 每行自带上下留白，行与行之间用一条细分隔线断开（而不是各自套一张带间距的卡片）。
 */
@Composable
fun ExpressiveDivider(modifier: Modifier = Modifier) {
    HorizontalDivider(
        modifier = modifier.fillMaxWidth(),
        thickness = 1.dp,
        color = MaterialTheme.colorScheme.outlineVariant,
    )
}

/** 开关行：功能名在左、开关在右；可选的 [trailing] 放在开关前面（如「Beta」气泡）。 */
@Composable
fun ExpressiveSwitchRow(
    title: String,
    checked: Boolean,
    onCheckedChange: (Boolean) -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    trailing: (@Composable () -> Unit)? = null,
) {
    Row(
        modifier
            .fillMaxWidth()
            .heightIn(min = 48.dp)
            .padding(vertical = 8.dp),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            title,
            style = MaterialTheme.typography.bodyLarge,
            modifier = Modifier.weight(1f),
        )
        if (trailing != null) {
            Box(Modifier.padding(start = 8.dp)) { trailing() }
        }
        // 参考 Android 17 设置页：开关和左侧内容之间用一条短竖线隔开
        Box(
            Modifier
                .padding(start = 12.dp, end = 12.dp)
                .width(1.dp)
                .height(20.dp)
                .background(MaterialTheme.colorScheme.outlineVariant),
        )
        ExpressiveSwitch(checked = checked, onCheckedChange = onCheckedChange, enabled = enabled)
    }
}

/** Android 17 风格复选框：20dp 圆角方块，按下回弹，选中变主色并弹出 ✓。 */
@Composable
fun ExpressiveCheckbox(
    checked: Boolean,
    onCheckedChange: ((Boolean) -> Unit)?,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
) {
    val scheme = MaterialTheme.colorScheme
    val interactive = enabled && onCheckedChange != null
    val interactionSource = remember { MutableInteractionSource() }
    val pressed by interactionSource.collectIsPressedAsState()

    val check by animateFloatAsState(
        targetValue = if (checked) 1f else 0f,
        animationSpec = spring(dampingRatio = 0.55f, stiffness = 380f),
        label = "exp-check",
    )
    val scale by animateFloatAsState(
        targetValue = if (pressed && interactive) 0.86f else 1f,
        animationSpec = spring(dampingRatio = 0.6f, stiffness = 900f),
        label = "exp-check-scale",
    )
    val fill by animateColorAsState(
        targetValue = if (checked) scheme.primary else Color.Transparent,
        label = "exp-check-fill",
    )
    val stroke by animateColorAsState(
        targetValue = if (checked) scheme.primary else scheme.outline,
        label = "exp-check-stroke",
    )
    val shape = RoundedCornerShape((4f + 2f * check).dp)

    Box(
        modifier
            .size(20.dp)
            .alpha(if (enabled) 1f else 0.38f)
            .graphicsLayer {
                scaleX = scale
                scaleY = scale
            }
            .clip(shape)
            .background(fill)
            .border(2.dp, stroke, shape)
            .toggleable(
                value = checked,
                enabled = interactive,
                role = Role.Checkbox,
                interactionSource = interactionSource,
                indication = null,
                onValueChange = { onCheckedChange?.invoke(it) },
            ),
        contentAlignment = Alignment.Center,
    ) {
        Icon(
            imageVector = Icons.Filled.Check,
            contentDescription = null,
            tint = scheme.onPrimary,
            modifier = Modifier
                .size(16.dp)
                .graphicsLayer {
                    alpha = check.coerceIn(0f, 1f)
                    scaleX = 0.4f + 0.6f * check
                    scaleY = 0.4f + 0.6f * check
                },
        )
    }
}

/** Android 17 风格单选框：20dp 圆环，选中填充主色并弹出 ✓（带一点回弹）。 */
@Composable
fun ExpressiveRadioButton(
    selected: Boolean,
    onClick: (() -> Unit)?,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
) {
    val scheme = MaterialTheme.colorScheme
    val interactive = enabled && onClick != null
    val interactionSource = remember { MutableInteractionSource() }
    val pressed by interactionSource.collectIsPressedAsState()

    val check by animateFloatAsState(
        targetValue = if (selected) 1f else 0f,
        animationSpec = spring(dampingRatio = 0.45f, stiffness = 420f),
        label = "exp-radio",
    )
    val scale by animateFloatAsState(
        targetValue = if (pressed && interactive) 0.86f else 1f,
        animationSpec = spring(dampingRatio = 0.6f, stiffness = 900f),
        label = "exp-radio-scale",
    )
    val fill by animateColorAsState(
        targetValue = if (selected) scheme.primary else Color.Transparent,
        label = "exp-radio-fill",
    )
    val stroke by animateColorAsState(
        targetValue = if (selected) scheme.primary else scheme.outline,
        label = "exp-radio-stroke",
    )

    Box(
        modifier
            .size(20.dp)
            .alpha(if (enabled) 1f else 0.38f)
            .graphicsLayer {
                scaleX = scale
                scaleY = scale
            }
            .clip(CircleShape)
            .background(fill)
            .border(2.dp, stroke, CircleShape)
            .selectable(
                selected = selected,
                enabled = interactive,
                role = Role.RadioButton,
                interactionSource = interactionSource,
                indication = null,
                onClick = { onClick?.invoke() },
            ),
        contentAlignment = Alignment.Center,
    ) {
        Icon(
            imageVector = Icons.Filled.Check,
            contentDescription = null,
            tint = scheme.onPrimary,
            modifier = Modifier
                .size(14.dp)
                .graphicsLayer {
                    alpha = check.coerceIn(0f, 1f)
                    scaleX = 0.30f + 0.70f * check
                    scaleY = 0.30f + 0.70f * check
                },
        )
    }
}

/**
 * Android 17 风格的选项芯片：高度 32dp、8→10dp 圆角形变，选中填充 secondaryContainer
 * 并展开 ✓；未选中只有 1dp 描边。用于语言/主题/配色与虚拟机参数这类互斥选项。
 */
@Composable
fun ExpressiveOptionChip(
    label: String,
    selected: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    leading: (@Composable () -> Unit)? = null,
) {
    val scheme = MaterialTheme.colorScheme
    val interactionSource = remember { MutableInteractionSource() }
    val pressed by interactionSource.collectIsPressedAsState()
    val scale by animateFloatAsState(
        targetValue = if (pressed && enabled) 0.93f else 1f,
        animationSpec = spring(dampingRatio = 0.55f, stiffness = 700f),
        label = "exp-chip-scale",
    )
    val sel by animateFloatAsState(
        targetValue = if (selected) 1f else 0f,
        animationSpec = spring(dampingRatio = 0.6f, stiffness = 500f),
        label = "exp-chip-sel",
    )
    val bg by animateColorAsState(
        targetValue = if (selected) scheme.secondaryContainer else Color.Transparent,
        label = "exp-chip-bg",
    )
    val fg by animateColorAsState(
        targetValue = if (selected) scheme.onSecondaryContainer else scheme.onSurfaceVariant,
        label = "exp-chip-fg",
    )
    val borderColor by animateColorAsState(
        targetValue = if (selected) scheme.secondaryContainer else scheme.outlineVariant,
        label = "exp-chip-border",
    )
    val shape = RoundedCornerShape((8f + 2f * sel).dp)

    Row(
        modifier
            .graphicsLayer {
                scaleX = scale
                scaleY = scale
            }
            .heightIn(min = 32.dp)
            .alpha(if (enabled) 1f else 0.38f)
            .clip(shape)
            .background(bg)
            .border(1.dp, borderColor, shape)
            .selectable(
                selected = selected,
                enabled = enabled,
                role = Role.RadioButton,
                interactionSource = interactionSource,
                indication = null,
                onClick = onClick,
            )
            .padding(horizontal = 12.dp, vertical = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (leading != null) {
            leading()
            Spacer(Modifier.width(6.dp))
        }
        AnimatedVisibility(
            visible = selected,
            enter = fadeIn() + expandHorizontally(),
            exit = fadeOut() + shrinkHorizontally(),
        ) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Icon(
                    imageVector = Icons.Filled.Check,
                    contentDescription = null,
                    tint = fg,
                    modifier = Modifier.size(16.dp),
                )
                Spacer(Modifier.width(4.dp))
            }
        }
        Text(
            text = label,
            style = MaterialTheme.typography.labelLarge,
            fontWeight = if (selected) FontWeight.Medium else FontWeight.Normal,
            color = fg,
        )
    }
}

/**
 * Android 17 风格滑块：16dp 粗轨道（左主色/右容器色，把手两侧留 4dp 空隙），
 * 把手是 44×4dp 的竖向胶囊，按压时弹性变宽到 8dp。
 *
 * 交互（点按/水平拖动）与无障碍 progressBarRangeInfo 自行实现，外观与系统设置一致；
 * steps 语义沿用 Material3：是端点之间的中间档数。
 */
@Composable
fun ExpressiveSlider(
    value: Float,
    onValueChange: (Float) -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    valueRange: ClosedFloatingPointRange<Float> = 0f..1f,
    steps: Int = 0,
    onValueChangeFinished: (() -> Unit)? = null,
) {
    val scheme = MaterialTheme.colorScheme
    var widthPx by remember { mutableIntStateOf(0) }
    var pressed by remember { mutableStateOf(false) }
    val currentValue by rememberUpdatedState(value)
    val currentOnValueChange by rememberUpdatedState(onValueChange)
    val currentOnFinished by rememberUpdatedState(onValueChangeFinished)

    val handleW by animateFloatAsState(
        targetValue = if (pressed) 8f else 4f,
        animationSpec = spring(dampingRatio = 0.55f, stiffness = 700f),
        label = "exp-slider-handle",
    )

    val start = valueRange.start
    val end = valueRange.endInclusive
    val span = (end - start).takeIf { it > 0f } ?: 1f
    val fraction = ((value - start) / span).coerceIn(0f, 1f)

    fun snap(raw: Float): Float {
        val clamped = raw.coerceIn(start, end)
        if (steps <= 0) return clamped
        val intervals = steps + 1
        val idx = ((clamped - start) / span * intervals).roundToInt().coerceIn(0, intervals)
        return start + idx * span / intervals
    }

    Canvas(
        modifier
            .fillMaxWidth()
            .height(48.dp)
            .onSizeChanged { widthPx = it.width }
            .alpha(if (enabled) 1f else 0.38f)
            .semantics {
                progressBarRangeInfo = ProgressBarRangeInfo(value.coerceIn(start, end), valueRange, steps)
                if (!enabled) {
                    disabled()
                } else {
                    setProgress { target ->
                        currentOnValueChange(snap(target))
                        currentOnFinished?.invoke()
                        true
                    }
                }
            }
            .pointerInput(enabled, valueRange, steps, widthPx) {
                if (!enabled || widthPx == 0) return@pointerInput
                val pad = 8.dp.toPx()
                val usable = (widthPx - pad * 2f).coerceAtLeast(1f)
                fun valueAt(x: Float): Float =
                    snap(start + ((x - pad) / usable).coerceIn(0f, 1f) * span)
                awaitEachGesture {
                    val down = awaitFirstDown(requireUnconsumed = false)
                    pressed = true
                    val first = valueAt(down.position.x)
                    if (first != currentValue) currentOnValueChange(first)
                    drag(down.id) { change ->
                        val v = valueAt(change.position.x)
                        if (v != currentValue) currentOnValueChange(v)
                        change.consume()
                    }
                    pressed = false
                    currentOnFinished?.invoke()
                }
            },
    ) {
        val pad = 8.dp.toPx()
        val trackH = 16.dp.toPx()
        val cy = size.height / 2f
        val usable = (size.width - pad * 2f).coerceAtLeast(1f)
        val hx = pad + fraction * usable
        val hw = handleW.dp.toPx()
        val gap = 4.dp.toPx()
        val radius = trackH / 2f
        val active = scheme.primary
        val inactive = scheme.surfaceContainerHighest

        val activeEnd = hx - hw / 2f - gap
        if (activeEnd > pad) {
            drawRoundRect(
                color = active,
                topLeft = Offset(pad, cy - trackH / 2f),
                size = Size(activeEnd - pad, trackH),
                cornerRadius = CornerRadius(radius, radius),
            )
        }
        val inactiveStart = hx + hw / 2f + gap
        val trackEnd = size.width - pad
        if (inactiveStart < trackEnd) {
            drawRoundRect(
                color = inactive,
                topLeft = Offset(inactiveStart, cy - trackH / 2f),
                size = Size(trackEnd - inactiveStart, trackH),
                cornerRadius = CornerRadius(radius, radius),
            )
        }
        val handleH = 44.dp.toPx()
        drawRoundRect(
            color = active,
            topLeft = Offset(hx - hw / 2f, cy - handleH / 2f),
            size = Size(hw, handleH),
            cornerRadius = CornerRadius(hw / 2f, hw / 2f),
        )
    }
}
