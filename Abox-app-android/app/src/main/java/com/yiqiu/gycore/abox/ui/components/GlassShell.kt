package com.yiqiu.gycore.abox.ui.components

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.windowInsetsTopHeight
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.material3.LocalTextStyle
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import ui.feice.mochi.effect.glass.LocalMochiBackdrop
import ui.feice.mochi.effect.glass.mochiBackdropSource
import ui.feice.mochi.effect.glass.rememberMochiBackdrop
import ui.feice.mochi.effect.mask.mochiScrollEdgeBlur
import ui.feice.mochi.theme.MochiDefaults
import ui.feice.mochi.theme.MochiTheme

val AboxGlassBarHeight = 56.dp

@Composable
fun AboxGlassScaffold(
    modifier: Modifier = Modifier,
    topBar: @Composable () -> Unit = {},
    bottomBar: @Composable () -> Unit = {},
    snackbarHost: @Composable () -> Unit = {},
    content: @Composable (PaddingValues) -> Unit,
) {
    val backdrop = rememberMochiBackdrop()
    val density = LocalDensity.current
    val topInset = with(density) { WindowInsets.statusBars.getTop(this).toDp() }
    val bottomInset = with(density) { WindowInsets.navigationBars.getBottom(this).toDp() }
    val contentPadding = PaddingValues(
        top = topInset + AboxGlassBarHeight,
        bottom = bottomInset,
    )
    Box(
        modifier
            .fillMaxSize()
            .background(MochiDefaults.groupedBackground()),
    ) {
        Box(
            Modifier
                .fillMaxSize()
                .mochiBackdropSource(backdrop)
                .mochiScrollEdgeBlur(top = topInset + AboxGlassBarHeight),
        ) {
            content(contentPadding)
        }
        CompositionLocalProvider(LocalMochiBackdrop provides backdrop) {
            Column(
                Modifier
                    .fillMaxWidth()
                    .align(Alignment.TopCenter),
            ) {
                Spacer(Modifier.windowInsetsTopHeight(WindowInsets.statusBars))
                topBar()
            }
            Column(
                Modifier
                    .fillMaxWidth()
                    .navigationBarsPadding()
                    .align(Alignment.BottomCenter),
            ) {
                bottomBar()
                snackbarHost()
            }
        }
    }
}

@Composable
fun AboxGlassTopBar(
    title: @Composable () -> Unit,
    modifier: Modifier = Modifier,
    navigationIcon: @Composable () -> Unit = {},
    actions: @Composable () -> Unit = {},
) {
    Row(
        modifier
            .fillMaxWidth()
            .height(AboxGlassBarHeight)
            .background(MochiDefaults.groupedBackground()),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        // 两侧各占等宽，标题才能始终落在整条顶栏的正中；
        // 不随左侧有无返回键、右侧图标数量变化而在横竖屏/平板上偏移。
        Box(
            Modifier.weight(1f)
                // 与 MochiTitleBar 的 BarHorizontalPadding 对齐，返回按钮不贴屏幕左缘。
                .padding(start = 16.dp),
            contentAlignment = Alignment.CenterStart,
        ) { navigationIcon() }
        CompositionLocalProvider(
            LocalTextStyle provides TextStyle(
                fontSize = 17.sp,
                fontWeight = FontWeight.SemiBold,
                color = MochiTheme.colorScheme.onSurface,
            ),
            content = title,
        )
        Box(
            Modifier.weight(1f)
                .padding(end = 16.dp),
            contentAlignment = Alignment.CenterEnd,
        ) {
            Row(
                horizontalArrangement = Arrangement.spacedBy(4.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) { actions() }
        }
    }
}
