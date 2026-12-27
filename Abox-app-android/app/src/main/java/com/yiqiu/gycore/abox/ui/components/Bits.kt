package com.yiqiu.gycore.abox.ui.components

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.Icon
import com.yiqiu.gycore.abox.ui.components.AnimatedIconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import com.yiqiu.gycore.abox.ui.components.AnimatedTextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.DialogProperties

/**
 * 浮窗的统一关闭策略：点对话框外的空白**不关**，Android 返回手势关。
 *
 * 填了一半的表单（新建容器）、挑到第三级的云仓库被一次误触整块丢掉，代价比「少一个
 * 点外面就撤的习惯」大得多；每个浮窗自己都有明确的关闭/取消按钮，出口没有变少。
 *
 * `backHandledInside = true` 时对话框自身的返回处理也关掉，让挂在**对话框内容里**的
 * BackHandler 接走（云仓库逐级退、路径选择器退上级）。返回事件进的是对话框自己那层窗口，
 * 挂在对话框外面的 BackHandler 拿到的是 Activity 的分发器，等于没接。
 */
fun dialogStayOpen(backHandledInside: Boolean = false): DialogProperties =
    DialogProperties(dismissOnClickOutside = false, dismissOnBackPress = !backHandledInside)

/** 卡片：iOS 分组列表的圆角容器，G2 连续曲率 + 细分隔边。 */
@Composable
fun MCard(
    modifier: Modifier = Modifier,
    title: String? = null,
    actions: @Composable (() -> Unit)? = null,
    titleBottomPadding: androidx.compose.ui.unit.Dp = 8.dp,
    content: @Composable () -> Unit,
) {
    Card(
        modifier = modifier.fillMaxWidth(),
        shape = ui.feice.mochi.shape.MochiRoundedRectangle(16.dp),
        colors = CardDefaults.cardColors(containerColor = ui.feice.mochi.theme.MochiDefaults.groupedContainer()),
        border = BorderStroke(0.5.dp, MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.5f)),
        elevation = CardDefaults.cardElevation(defaultElevation = 0.dp),
    ) {
        Column(Modifier.padding(horizontal = 16.dp, vertical = 12.dp)) {
            if (title != null || actions != null) {
                Row(
                    Modifier.fillMaxWidth().padding(bottom = titleBottomPadding),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    if (title != null) {
                        Text(
                            title,
                            style = MaterialTheme.typography.titleSmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                    if (actions != null) actions()
                }
            }
            content()
        }
    }
}

/**
 * 端口小胶囊：卡片只读展示，编辑页带 × 删除。
 *
 * 数字前面带冒号——那是唯一一句「这是个端口」的线索，不加文字标签（卡片只留事实）。
 */
@Composable
fun PortChip(port: Int, onRemove: (() -> Unit)? = null, modifier: Modifier = Modifier) =
    PortChip(":$port", onRemove, modifier)

/** 端口胶囊的文本版本：映射端口传「2222→22」，普通端口传「:8080」。 */
@Composable
fun PortChip(label: String, onRemove: (() -> Unit)? = null, modifier: Modifier = Modifier) {
    val scheme = MaterialTheme.colorScheme
    val tint = scheme.onSurfaceVariant
    Box(
        modifier
            .clip(RoundedCornerShape(999.dp))
            .background(tint.copy(alpha = 0.12f))
            .border(1.dp, tint.copy(alpha = 0.34f), RoundedCornerShape(999.dp)),
    ) {
        Row(
            Modifier.padding(
                start = 10.dp,
                top = 4.dp,
                end = if (onRemove == null) 10.dp else 2.dp,
                bottom = 4.dp,
            ),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(2.dp),
        ) {
            Text(label, color = scheme.onSurface, fontSize = 12.sp, fontWeight = FontWeight.Medium)
            if (onRemove != null) {
                AnimatedTextButton(
                    onClick = onRemove,
                    contentPadding = PaddingValues(0.dp),
                    modifier = Modifier.size(22.dp),
                ) { Text("×", color = scheme.onSurfaceVariant, fontSize = 15.sp) }
            }
        }
    }
}

/**
 * 顶栏的刷新按钮：刷新进行中（[spinning]）图标连续旋转，给出手还在转的反馈。
 *
 * 服务页、网络页共用这一形状——两页的刷新都是「发起一次探测」而不是即时的本地操作，
 * 没有旋转动画时点完看着像没反应。
 */
@Composable
fun RefreshIconButton(spinning: Boolean, onClick: () -> Unit, contentDescription: String) {
    val rotation = if (spinning) {
        val infinite = rememberInfiniteTransition(label = "refresh")
        val angle by infinite.animateFloat(
            initialValue = 0f,
            targetValue = 360f,
            animationSpec = infiniteRepeatable(
                animation = tween(durationMillis = 900, easing = LinearEasing),
            ),
            label = "refresh-rotation",
        )
        angle
    } else {
        0f
    }
    AnimatedIconButton(onClick = onClick, enabled = !spinning) {
        Icon(
            Icons.Filled.Refresh,
            contentDescription,
            modifier = Modifier.graphicsLayer { rotationZ = rotation },
        )
    }
}

enum class Tone { RUNNING, STALE, FAIL, STOPPED, NEUTRAL }

/** 状态小胶囊：对应 Vue 版 .chip 的三档语义（绿=可用、黄=过期、灰=中性）。 */
@Composable
fun StatusChip(text: String, tone: Tone, modifier: Modifier = Modifier) {
    val scheme = MaterialTheme.colorScheme
    // fg=文字色，dot=标记色，tint=胶囊底色（同一支色压透明度，深浅色都不用另配一套）
    val (fg, dot) = when (tone) {
        // 底色去掉后，文字自己就得把状态说出来，所以前景色直接用状态色而不是容器色上的深色
        Tone.RUNNING -> Pair(Color(0xFF248A3D), Color(0xFF34C759))
        Tone.STALE -> Pair(Color(0xFFB25000), Color(0xFFFF9500))
        // 失败用主题的错误色：深浅色两套都由 scheme 给，不用手调一支红
        Tone.FAIL -> Pair(scheme.error, scheme.error)
        Tone.STOPPED -> Pair(scheme.onSurfaceVariant, scheme.outline)
        Tone.NEUTRAL -> Pair(scheme.onSurfaceVariant, scheme.outline)
    }
    val tint = if (tone == Tone.RUNNING || tone == Tone.STALE || tone == Tone.FAIL) dot else scheme.onSurfaceVariant
    Box(
        modifier
            .clip(RoundedCornerShape(999.dp))
            .background(tint.copy(alpha = 0.12f))
            .border(1.dp, tint.copy(alpha = 0.34f), RoundedCornerShape(999.dp)),
    ) {
        Row(
            Modifier.padding(horizontal = 9.dp, vertical = 3.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(5.dp),
        ) {
            Box(
                Modifier
                    .size(6.dp)
                    .clip(CircleShape)
                    .background(dot)
            ) {}
            Text(text, color = fg, fontSize = 12.sp, fontWeight = FontWeight.Medium)
        }
    }
}

/** 键值行：左侧标签、右侧内容，对应 Vue 版 .kv。 */
@Composable
fun KvRow(key: String, modifier: Modifier = Modifier, value: @Composable () -> Unit) {
    Row(
        modifier.fillMaxWidth().padding(vertical = 4.dp),
        horizontalArrangement = Arrangement.spacedBy(12.dp),
        verticalAlignment = Alignment.Top,
    ) {
        Text(
            key,
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.weight(1f),
        )
        Column(Modifier.weight(1.6f)) { value() }
    }
}

/** 路径、版本号这类设备原文用等宽，长串要能断行。 */
@Composable
fun Mono(text: String, modifier: Modifier = Modifier) {
    Text(
        text,
        fontFamily = FontFamily.Monospace,
        fontSize = 12.sp,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
        modifier = modifier,
    )
}

/**
 * 一行「标签靠左 + 气泡靠右边缘」。
 *
 * 卡片里的值以前混用 `KvRow`（值放在右列里**左**对齐）和自己排的 Row（气泡贴右边缘），
 * 同一张卡片里气泡的右边缘对不齐，看着像没排好。值统一走这个组件。
 * 气泡那侧给到 1.2 权重：长路径在胶囊里自己折行，仍然贴右对齐。
 */
@Composable
fun ChipRow(label: String, modifier: Modifier = Modifier, chips: @Composable () -> Unit) {
    Row(
        modifier.fillMaxWidth().padding(vertical = 4.dp),
        horizontalArrangement = Arrangement.spacedBy(12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            label,
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.weight(1f),
        )
        Column(
            Modifier.weight(1.2f),
            horizontalAlignment = Alignment.End,
            verticalArrangement = Arrangement.spacedBy(4.dp),
        ) { chips() }
    }
}

/**
 * 局域网地址气泡。
 *
 * 和端口 chips 同一个形状，但用 secondaryContainer 的实底：「往哪儿连」比「哪个端口」
 * 更需要被看见，而纯文字行在卡片里会被划过去（截图验过）。标签由调用方传进来——
 * 这个组件不该自己藏一句中文进去。
 */
@Composable
fun LanChip(label: String, ip: String, modifier: Modifier = Modifier) {
    val scheme = MaterialTheme.colorScheme
    Box(
        modifier
            .clip(RoundedCornerShape(999.dp))
            .background(scheme.secondaryContainer)
            .border(1.dp, scheme.outlineVariant, RoundedCornerShape(999.dp)),
    ) {
        Row(
            Modifier.padding(start = 10.dp, top = 4.dp, end = 12.dp, bottom = 4.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Text(
                label,
                color = scheme.onSecondaryContainer.copy(alpha = 0.75f),
                fontSize = 11.sp,
            )
            Text(ip, color = scheme.onSecondaryContainer, fontSize = 12.sp, fontWeight = FontWeight.Medium)
        }
    }
}

/**
 * 一个带删除按钮的气泡：内容是一句短标签（共享目录就是 `Download → /sdcard/Download`）。
 *
 * 与 PortChip 分开是因为端口是数字、这里是一段路径，硬套一个组件会让两边的
 * padding 与字号互相将就。
 */
@Composable
fun Chip(text: String, onRemove: (() -> Unit)? = null, modifier: Modifier = Modifier) {
    val scheme = MaterialTheme.colorScheme
    Box(
        modifier
            .clip(RoundedCornerShape(999.dp))
            .background(scheme.onSurfaceVariant.copy(alpha = 0.12f))
            .border(1.dp, scheme.onSurfaceVariant.copy(alpha = 0.34f), RoundedCornerShape(999.dp)),
    ) {
        Row(
            Modifier.padding(
                start = 10.dp,
                top = 4.dp,
                end = if (onRemove == null) 10.dp else 2.dp,
                bottom = 4.dp,
            ),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(2.dp),
        ) {
            Text(text, color = scheme.onSurface, fontSize = 12.sp, fontWeight = FontWeight.Medium)
            if (onRemove != null) {
                AnimatedTextButton(
                    onClick = onRemove,
                    contentPadding = PaddingValues(0.dp),
                    modifier = Modifier.size(22.dp),
                ) { Text("×", color = scheme.onSurfaceVariant, fontSize = 15.sp) }
            }
        }
    }
}
