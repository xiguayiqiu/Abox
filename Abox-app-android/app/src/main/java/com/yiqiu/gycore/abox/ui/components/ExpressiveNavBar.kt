package com.yiqiu.gycore.abox.ui.components

import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import com.yiqiu.gycore.abox.ui.theme.Motion
import kotlin.math.roundToInt

/** 底部导航栏的图标 + 标签资源对。 */
data class NavItemSpec(val icon: Int, val label: Int)

/** 选中胶囊在切换时滑动的弹簧：带一点过冲，落位有弹性而不飘。 */
private fun pillSpring() = spring<Float>(dampingRatio = 0.58f, stiffness = 380f)

/** 选中图标的弹性缩放：低阻尼，切入时先冲过目标再回落，做出「弹起」手感。 */
private fun iconSpring() = spring<Float>(dampingRatio = 0.42f, stiffness = 420f)

private fun colorSpec() = tween<Color>(durationMillis = Motion.TransitionMs, easing = Motion.Ease)

private const val SelectedIconScale = 1.14f
private const val PressIconScale = 0.86f
private const val SelectedLabelScale = 1.05f

private val BarIconRowHeight = 32.dp
private val BarLabelGap = 4.dp
private val BarContentHeight = 58.dp

/**
 * Material3 Expressive 风格的底部导航栏：选中胶囊在各项之间平滑滑动，
 * 图标弹性放大并带按压回弹，标签颜色/字重/大小渐变，消除默认 NavigationBar 的瞬间跳变。
 *
 * 胶囊作为背景层跨 item 滑动；视觉层与点击热区共享每个 item 的 [MutableInteractionSource]，
 * 既保证整列都能点、按压缩放作用在对应图标上，又让胶囊精确对齐图标行。
 */
@Composable
fun ExpressiveNavigationBar(
    items: List<NavItemSpec>,
    selectedIndex: Int,
    onSelect: (Int) -> Unit,
    modifier: Modifier = Modifier,
) {
    val density = LocalDensity.current
    var barWidthPx by remember { mutableIntStateOf(0) }
    val slotPx = if (barWidthPx > 0 && items.isNotEmpty()) barWidthPx / items.size.toFloat() else 0f
    val pillWidthPx = (slotPx * 0.46f).coerceAtMost(with(density) { 68.dp.toPx() })
    val pillWidthDp = with(density) { pillWidthPx.toDp() }
    val targetPillX = selectedIndex * slotPx + (slotPx - pillWidthPx) / 2f

    val pillX = remember { Animatable(0f) }
    var measured by remember { mutableStateOf(false) }
    LaunchedEffect(barWidthPx, selectedIndex, items.size) {
        if (barWidthPx <= 0 || slotPx <= 0f) return@LaunchedEffect
        // 首次测量直接定位，避免冷启动时胶囊从左侧滑入
        if (!measured) {
            pillX.snapTo(targetPillX)
            measured = true
        } else {
            pillX.animateTo(targetPillX, pillSpring())
        }
    }

    val sources = remember(items.size) { List(items.size) { MutableInteractionSource() } }

    Surface(
        modifier = modifier.fillMaxWidth(),
        color = MaterialTheme.colorScheme.surfaceContainer,
    ) {
        Box(
            Modifier
                .fillMaxWidth()
                .navigationBarsPadding()
                .padding(top = 8.dp, bottom = 6.dp)
                .onSizeChanged { barWidthPx = it.width },
        ) {
            // 背景层：跨 item 滑动的选中胶囊，vertical 与图标行重合
            if (slotPx > 0f) {
                Box(
                    Modifier
                        .offset { IntOffset(pillX.value.roundToInt(), 0) }
                        .size(width = pillWidthDp, height = BarIconRowHeight)
                        .clip(CircleShape)
                        .background(MaterialTheme.colorScheme.secondaryContainer),
                )
            }
            // 视觉层：胶囊内的图标行 + 下方标签行
            Column(Modifier.fillMaxWidth()) {
                Row(Modifier.fillMaxWidth().height(BarIconRowHeight)) {
                    items.forEachIndexed { index, item ->
                        NavIcon(
                            item = item,
                            selected = index == selectedIndex,
                            interactionSource = sources[index],
                            modifier = Modifier.weight(1f).fillMaxHeight(),
                        )
                    }
                }
                Spacer(Modifier.height(BarLabelGap))
                Row(Modifier.fillMaxWidth()) {
                    items.forEachIndexed { index, item ->
                        NavLabel(
                            item = item,
                            selected = index == selectedIndex,
                            modifier = Modifier.weight(1f),
                        )
                    }
                }
            }
            // 前景热区：整列可点击，共享 interactionSource 驱动图标按压缩放
            Row(Modifier.fillMaxWidth().height(BarContentHeight)) {
                items.forEachIndexed { index, _ ->
                    Box(
                        Modifier
                            .weight(1f)
                            .fillMaxHeight()
                            .clickable(
                                interactionSource = sources[index],
                                indication = null,
                                onClick = { onSelect(index) },
                            ),
                    )
                }
            }
        }
    }
}

/**
 * 宽屏右侧导航栏：同款胶囊改沿竖直方向滑动，动效语言与底部栏一致。
 */
@Composable
fun ExpressiveNavigationRail(
    items: List<NavItemSpec>,
    selectedIndex: Int,
    onSelect: (Int) -> Unit,
    modifier: Modifier = Modifier,
) {
    val density = LocalDensity.current
    var railHeightPx by remember { mutableIntStateOf(0) }
    val slotPx = if (railHeightPx > 0 && items.isNotEmpty()) railHeightPx / items.size.toFloat() else 0f
    val pillHeightPx = with(density) { 40.dp.toPx() }
    val pillHeightDp = 40.dp
    val iconRowHeight = 40.dp
    val railLabelGap = 4.dp
    // 胶囊围绕每个 item 的图标垂直居中：从 slot 中心扣除图标下方标签占的高度
    val contentHalfPx = with(density) { (iconRowHeight + railLabelGap + 16.dp).toPx() / 2f }
    val iconHalfPx = with(density) { (iconRowHeight / 2).toPx() }
    val iconCenterOffset = slotPx / 2f - contentHalfPx + iconHalfPx
    val targetPillY = selectedIndex * slotPx + iconCenterOffset - pillHeightPx / 2f

    val pillY = remember { Animatable(0f) }
    var measured by remember { mutableStateOf(false) }
    LaunchedEffect(railHeightPx, selectedIndex, items.size) {
        if (railHeightPx <= 0 || slotPx <= 0f) return@LaunchedEffect
        if (!measured) {
            pillY.snapTo(targetPillY)
            measured = true
        } else {
            pillY.animateTo(targetPillY, pillSpring())
        }
    }

    val sources = remember(items.size) { List(items.size) { MutableInteractionSource() } }

    // 宽度必须固定：这是 Row 里的非 weight 子项，若让内部 fillMaxWidth() 决定宽度，
    // 它会撑满整个剩余空间、把内容 Column(weight=1f) 挤成 0 宽（导航项跑到屏幕正中、
    // 内容区全空白）。80.dp 与 Material3 NavigationRail 默认宽度一致。
    Surface(
        modifier = modifier.width(80.dp),
        color = MaterialTheme.colorScheme.surfaceContainer,
    ) {
        Box(
            Modifier
                .fillMaxSize()
                .padding(vertical = 8.dp)
                .onSizeChanged { railHeightPx = it.height },
        ) {
            if (slotPx > 0f) {
                Box(
                    Modifier
                        .align(Alignment.TopCenter)
                        .offset { IntOffset(0, pillY.value.roundToInt()) }
                        .size(width = 64.dp, height = pillHeightDp)
                        .clip(CircleShape)
                        .background(MaterialTheme.colorScheme.secondaryContainer),
                )
            }
            // 视觉层：图标 + 标签，整体在每个 slot 内垂直居中
            Column(Modifier.fillMaxHeight()) {
                items.forEachIndexed { index, item ->
                    Column(
                        Modifier.weight(1f).fillMaxWidth(),
                        horizontalAlignment = Alignment.CenterHorizontally,
                        verticalArrangement = Arrangement.Center,
                    ) {
                        NavIcon(
                            item = item,
                            selected = index == selectedIndex,
                            interactionSource = sources[index],
                            modifier = Modifier.size(64.dp, iconRowHeight),
                        )
                        Spacer(Modifier.height(railLabelGap))
                        NavLabel(
                            item = item,
                            selected = index == selectedIndex,
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }
                }
            }
            // 前景热区
            Column(Modifier.fillMaxHeight()) {
                items.forEachIndexed { index, _ ->
                    Box(
                        Modifier
                            .weight(1f)
                            .fillMaxWidth()
                            .clickable(
                                interactionSource = sources[index],
                                indication = null,
                                onClick = { onSelect(index) },
                            ),
                    )
                }
            }
        }
    }
}

/**
 * 图标：选中时弹性放大并换色，未选中时柔和回落；
 * 按压态来自共享的 [interactionSource]，与选中缩放相乘做一次压缩回弹。
 */
@Composable
private fun NavIcon(
    item: NavItemSpec,
    selected: Boolean,
    interactionSource: MutableInteractionSource,
    modifier: Modifier = Modifier,
) {
    val pressed by interactionSource.collectIsPressedAsState()
    val scale by animateFloatAsState(
        targetValue = if (selected) SelectedIconScale else 1f,
        animationSpec = iconSpring(),
        label = "nav-icon-scale",
    )
    val pressScale by animateFloatAsState(
        targetValue = if (pressed) PressIconScale else 1f,
        animationSpec = if (pressed) Motion.pressIn() else Motion.pressOut(),
        label = "nav-icon-press",
    )
    val tint by animateColorAsState(
        targetValue = if (selected) {
            MaterialTheme.colorScheme.onSecondaryContainer
        } else {
            MaterialTheme.colorScheme.onSurfaceVariant
        },
        animationSpec = colorSpec(),
        label = "nav-icon-tint",
    )
    Box(modifier, contentAlignment = Alignment.Center) {
        Icon(
            painterResource(item.icon),
            contentDescription = null,
            tint = tint,
            modifier = Modifier.graphicsLayer {
                scaleX = scale * pressScale
                scaleY = scale * pressScale
            },
        )
    }
}

@Composable
private fun NavLabel(
    item: NavItemSpec,
    selected: Boolean,
    modifier: Modifier = Modifier,
) {
    val color by animateColorAsState(
        targetValue = if (selected) MaterialTheme.colorScheme.onSurface else MaterialTheme.colorScheme.onSurfaceVariant,
        animationSpec = colorSpec(),
        label = "nav-label-color",
    )
    val scale by animateFloatAsState(
        targetValue = if (selected) SelectedLabelScale else 1f,
        animationSpec = iconSpring(),
        label = "nav-label-scale",
    )
    Box(modifier, contentAlignment = Alignment.Center) {
        Text(
            stringResource(item.label),
            color = color,
            fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
            style = MaterialTheme.typography.labelMedium,
            modifier = Modifier.graphicsLayer {
                scaleX = scale
                scaleY = scale
            },
        )
    }
}
