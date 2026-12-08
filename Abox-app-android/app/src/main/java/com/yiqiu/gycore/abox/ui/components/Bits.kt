package com.yiqiu.gycore.abox.ui.components

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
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

/** 卡片：对应 Vue 版 .card，surfaceContainerLow + 12dp 圆角。 */
@Composable
fun MCard(
    modifier: Modifier = Modifier,
    title: String? = null,
    actions: @Composable (() -> Unit)? = null,
    content: @Composable () -> Unit,
) {
    Card(
        modifier = modifier.fillMaxWidth(),
        shape = RoundedCornerShape(12.dp),
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainer),
        // 页面背景与 surfaceContainerLow 只差一档，浅蓝底下去掉后卡片几乎看不出边界；
        // 抬一级底色再描一条 outlineVariant，轮廓靠描边而不是靠阴影。
        border = androidx.compose.foundation.BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant),
        elevation = CardDefaults.cardElevation(defaultElevation = 0.dp),
    ) {
        Column(Modifier.padding(16.dp)) {
            if (title != null || actions != null) {
                Row(
                    Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    if (title != null) Text(title, style = MaterialTheme.typography.titleMedium)
                    if (actions != null) actions()
                }
            }
            content()
        }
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
        Tone.RUNNING -> Pair(Color(0xFF386A20), Color(0xFF386A20))
        Tone.STALE -> Pair(Color(0xFF8A5D00), Color(0xFF8A5D00))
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
            Modifier.padding(horizontal = 10.dp, vertical = 5.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Box(
                Modifier
                    .size(7.dp)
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
        modifier.fillMaxWidth().padding(vertical = 6.dp),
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
        modifier.fillMaxWidth().padding(vertical = 6.dp),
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
