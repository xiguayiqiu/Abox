package com.yiqiu.gycore.abox.ui

import androidx.compose.foundation.ScrollState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import ui.feice.mochi.navigation.LocalMochiBottomBarInset

// 平板 / 折叠屏 / 高分屏适配：只依赖 Compose 自带的 LocalConfiguration，
// 不引 material3-window-size-class / androidx.window（离线构建拿不到新依赖）。
// 断点沿用 Material 3 窗口尺寸分级：<600dp 紧凑、600dp 中等、>=840dp 展开。

enum class WindowWidthClass { COMPACT, MEDIUM, EXPANDED }

data class WindowSizeInfo(
    val widthDp: Int,
    val heightDp: Int,
    val widthClass: WindowWidthClass,
) {
    /** 宽于手机：用侧边导航栏、放宽页边距。 */
    val isWide: Boolean get() = widthClass != WindowWidthClass.COMPACT

    /** 展开态（平板横屏、大折叠屏展开）：列表给多列。 */
    val isExpanded: Boolean get() = widthClass == WindowWidthClass.EXPANDED
}

@Composable
fun rememberWindowSizeInfo(): WindowSizeInfo {
    val cfg = LocalConfiguration.current
    val w = cfg.screenWidthDp
    val h = cfg.screenHeightDp
    return remember(w, h) {
        WindowSizeInfo(
            widthDp = w,
            heightDp = h,
            widthClass = when {
                w >= 840 -> WindowWidthClass.EXPANDED
                w >= 600 -> WindowWidthClass.MEDIUM
                else -> WindowWidthClass.COMPACT
            },
        )
    }
}

/** 宽屏上的页边距放宽到 24dp，手机保持 16dp。 */
@Composable
fun adaptivePagePadding(): Dp = if (rememberWindowSizeInfo().isWide) 24.dp else 16.dp

/**
 * 页面内容容器：大屏上把内容限制在 [maxWidth] 以内并水平居中，
 * 避免表单、设置项和说明文字被拉成一整条超长行。手机宽度下等同 fillMaxSize。
 */
@Composable
fun AdaptivePage(
    modifier: Modifier = Modifier,
    maxWidth: Dp = 840.dp,
    content: @Composable () -> Unit,
) {
    Box(modifier.fillMaxSize(), contentAlignment = Alignment.TopCenter) {
        Box(
            Modifier
                .widthIn(max = maxWidth)
                .fillMaxSize(),
        ) { content() }
    }
}

/**
 * 纵向滚动页面的统一根容器，替换原先手写的
 * `Column(Modifier.fillMaxSize().padding(insets).verticalScroll(...).padding(16.dp))`，
 * 同时获得大屏限宽居中与放宽的页边距。
 */
@Composable
fun AdaptiveScrollColumn(
    modifier: Modifier = Modifier,
    maxWidth: Dp = 840.dp,
    state: ScrollState = rememberScrollState(),
    verticalArrangement: Arrangement.Vertical = Arrangement.spacedBy(12.dp),
    horizontalAlignment: Alignment.Horizontal = Alignment.Start,
    content: @Composable ColumnScope.() -> Unit,
) {
    val pad = adaptivePagePadding()
    val bottomInset = LocalMochiBottomBarInset.current
    Box(modifier.fillMaxSize(), contentAlignment = Alignment.TopCenter) {
        Column(
            Modifier
                .widthIn(max = maxWidth)
                .fillMaxSize()
                .verticalScroll(state)
                .padding(
                    PaddingValues(
                        start = pad,
                        top = pad,
                        end = pad,
                        bottom = maxOf(pad, bottomInset + pad),
                    ),
                ),
            verticalArrangement = verticalArrangement,
            horizontalAlignment = horizontalAlignment,
            content = content,
        )
    }
}
