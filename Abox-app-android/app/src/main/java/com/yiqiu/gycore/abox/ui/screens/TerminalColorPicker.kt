package com.yiqiu.gycore.abox.ui.screens

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.gestures.detectDragGestures
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Check
import androidx.compose.material3.Icon
import com.yiqiu.gycore.abox.ui.components.AnimatedButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import com.yiqiu.gycore.abox.ui.components.ExpressiveSlider
import com.yiqiu.gycore.abox.ui.components.AnimatedTextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.ui.components.dialogStayOpen

/**
 * 终端字体颜色选择器：色环（拖拽调色相/饱和度）+ 亮度滑块 + 预设 + 实时预览。
 *
 * 交互模型与 iOS UIColorPicker 一致（色相环 + 亮度条），整个组件只依赖 Compose
 * 与标准 Android API——没有第三方色板库，换到别的平台也能照搬这一套交互。
 * 颜色状态全程用 HSV 保存（h 角度、s 半径、v 亮度），拖拽时只改对应分量，
 * 预览与色板换算共用 [argbToHsv]/[hsvToArgb]，保证所见即所得。
 *
 * 数据流：进来时把当前 ARGB 拆成 HSV 当唯一显示源；任何改动都实时重算 ARGB
 * 用于预览；只有「确定」才把 ARGB 交给调用方持久化，「恢复默认」直接回调重置。
 */
@Composable
fun TerminalColorPickerDialog(
    currentArgb: Int,
    onDismiss: () -> Unit,
    onConfirm: (argb: Int) -> Unit,
    onResetDefault: () -> Unit,
) {
    val hsv = remember(currentArgb) { argbToHsv(currentArgb) }
    var hue by remember { mutableFloatStateOf(hsv[0]) }
    var saturation by remember { mutableFloatStateOf(hsv[1]) }
    var value by remember { mutableFloatStateOf(hsv[2]) }
    val liveArgb = remember(hue, saturation, value) { hsvToArgb(hue, saturation, value) }

    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(R.string.terminal_settings_color_picker_title)) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState())) {
                // 色环占满可用宽度、高度自适应：小屏不缩成一团，横屏不超出视口。
                // 上限 320dp 兜底：色环再大也只是更精确一点，没必要吃满整块屏幕。
                BoxWithConstraints(Modifier.fillMaxWidth().padding(horizontal = 8.dp)) {
                    val size = maxWidth.coerceAtMost(320.dp)
                    ColorWheel(
                        hue = hue,
                        saturation = saturation,
                        value = value,
                        onWheel = { h, s ->
                            hue = h
                            saturation = s
                        },
                        modifier = Modifier.size(size).align(Alignment.Center),
                    )
                }

                Text(
                    stringResource(R.string.terminal_settings_color_picker_brightness),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.padding(top = 12.dp),
                )
                ExpressiveSlider(
                    value = value,
                    onValueChange = { value = it },
                    valueRange = 0f..1f,
                )

                Text(
                    stringResource(R.string.terminal_settings_color_picker_presets),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.padding(top = 12.dp),
                )
                // 预设按行排，行数自适应屏幕宽度；每个都是完整圆点，点了立刻套用
                Row(Modifier.padding(top = 6.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    TERMINAL_PRESET_COLORS.forEach { preset ->
                        val selected = preset == liveArgb
                        Box(
                            Modifier
                                .size(30.dp)
                                .clip(CircleShape)
                                .background(Color(preset))
                                .pointerInput(preset) {
                                    detectTapGestures {
                                        val hsv = argbToHsv(preset)
                                        hue = hsv[0]
                                        saturation = hsv[1]
                                        value = hsv[2]
                                    }
                                }
                                .then(
                                    if (selected) Modifier.border(
                                        2.5.dp,
                                        MaterialTheme.colorScheme.primary,
                                        CircleShape,
                                    ) else Modifier,
                                ),
                            contentAlignment = Alignment.Center,
                        ) {
                            if (selected) {
                                Icon(
                                    Icons.Filled.Check,
                                    contentDescription = null,
                                    tint = if (Color(preset).luminance() > 0.5f) Color.Black else Color.White,
                                    modifier = Modifier.size(16.dp),
                                )
                            }
                        }
                    }
                }

                Text(
                    stringResource(R.string.terminal_settings_color_picker_preview),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.padding(top = 16.dp),
                )
                // 实时预览：深色终端底 + 等宽字体，颜色所见即所得
                Box(
                    Modifier
                        .fillMaxWidth()
                        .height(88.dp)
                        .padding(top = 6.dp)
                        .background(TermPreviewBack),
                ) {
                    Column(Modifier.padding(12.dp)) {
                        Text(
                            "\$ echo 字体颜色预览",
                            style = TextStyle(
                                fontFamily = FontFamily.Monospace,
                                color = Color(liveArgb),
                                fontSize = 14.sp,
                            ),
                        )
                        Text(
                            "abox -n alpine enter · 0123456789",
                            style = TextStyle(
                                fontFamily = FontFamily.Monospace,
                                color = Color(liveArgb),
                                fontSize = 14.sp,
                            ),
                        )
                        Text(
                            argbHexLabel(liveArgb),
                            style = TextStyle(
                                fontFamily = FontFamily.Monospace,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                                fontSize = 12.sp,
                            ),
                            modifier = Modifier.padding(top = 4.dp),
                        )
                    }
                }
            }
        },
        confirmButton = {
            AnimatedButton(onClick = { onConfirm(liveArgb) }) {
                Text(stringResource(R.string.terminal_settings_color_picker_confirm))
            }
        },
        dismissButton = {
            AnimatedTextButton(onClick = onDismiss) {
                Text(stringResource(R.string.terminal_settings_color_picker_cancel))
            }
            // 恢复默认放在最前：这是「一键回去」不是「放弃这次编辑」
            AnimatedTextButton(onClick = { onResetDefault(); onDismiss() }) {
                Text(stringResource(R.string.terminal_settings_color_picker_reset))
            }
        },
        // 点外面不关：色环拖到一半被误触关掉等于白拖
        properties = dialogStayOpen(),
    )
}

/**
 * HSV 色环：色相沿圆周走，饱和度沿半径走（圆心=灰，边缘=纯色）。
 * 亮度由外部滑块控制，这里用一个半透明黑罩子体现「当前亮度」，拖拽手感不脱离画面。
 */
@Composable
private fun ColorWheel(
    hue: Float,
    saturation: Float,
    value: Float,
    onWheel: (hue: Float, saturation: Float) -> Unit,
    modifier: Modifier = Modifier,
) {
    // 圆周画布要用到「半径」才知道选中点该画在哪，用 onSizeChanged 记尺寸——
    // 不能在 draw 阶段写状态（会在绘制期间触发重组，导致内容画不出来）
    var radiusPx by remember { mutableStateOf(0f) }

    Box(
        modifier
            .onSizeChanged { radiusPx = minOf(it.width, it.height) / 2f }
            .clip(CircleShape)
            .pointerInput(Unit) {
                detectTapGestures { offset ->
                    if (radiusPx > 0f) {
                        val center = radiusPx
                        val (h, s) = offsetToHueSat(
                            offset.x - center, offset.y - center, radiusPx,
                        )
                        onWheel(h, s)
                    }
                }
            }
            .pointerInput(Unit) {
                detectDragGestures { change, _ ->
                    change.consume()
                    if (radiusPx > 0f) {
                        val center = radiusPx
                        val (h, s) = offsetToHueSat(
                            change.position.x - center, change.position.y - center, radiusPx,
                        )
                        onWheel(h, s)
                    }
                }
            },
    ) {
        Canvas(Modifier.fillMaxSize()) {
            val r = size.minDimension / 2f
            val center = Offset(size.width / 2f, size.height / 2f)
            // 底：色相环（0..360 每 60° 一个主色），再叠径向渐变做饱和度
            drawCircle(
                brush = Brush.sweepGradient(
                    colors = listOf(
                        Color(0xFFFF0000.toInt()), Color(0xFFFFFF00.toInt()),
                        Color(0xFF00FF00.toInt()), Color(0xFF00FFFF.toInt()),
                        Color(0xFF0000FF.toInt()), Color(0xFFFF00FF.toInt()),
                        Color(0xFFFF0000.toInt()),
                    ),
                ),
                radius = r,
                center = center,
            )
            drawCircle(
                brush = Brush.radialGradient(
                    colors = listOf(Color.White, Color.White.copy(alpha = 0f)),
                    center = center,
                    radius = r,
                ),
                radius = r,
                center = center,
            )
            // 亮度罩子：亮度越低越黑，但别黑死到看不见环
            if (value < 1f) {
                drawCircle(
                    color = Color.Black.copy(alpha = (1f - value) * 0.55f),
                    radius = r,
                    center = center,
                )
            }
            // 选中点：白芯黑圈，任何背景色上都看得见
            val (ox, oy) = wheelOffset(hue, saturation, r)
            val dot = Offset(center.x + ox, center.y + oy)
            drawCircle(color = Color.White, radius = 9f, center = dot)
            drawCircle(color = Color.Black, radius = 9f, center = dot, style = Stroke(width = 2f))
        }
    }
}
