package com.yiqiu.gycore.abox.ui.screens

import android.content.Context
import android.graphics.Typeface
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material3.AlertDialog
import com.yiqiu.gycore.abox.ui.components.AnimatedButton
import com.yiqiu.gycore.abox.ui.components.AboxCircularProgress
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import com.yiqiu.gycore.abox.ui.components.AnimatedIconButton
import com.yiqiu.gycore.abox.ui.components.AboxLinearProgress
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedCard
import com.yiqiu.gycore.abox.ui.components.AboxGlassScaffold
import androidx.compose.material3.Text
import com.yiqiu.gycore.abox.ui.components.AnimatedTextButton
import com.yiqiu.gycore.abox.ui.AdaptivePage
import com.yiqiu.gycore.abox.ui.components.AboxGlassTopBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalLifecycleOwner
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.fonts.FontCatalog
import com.yiqiu.gycore.abox.fonts.FontDownloader
import com.yiqiu.gycore.abox.fonts.StoragePerm
import com.yiqiu.gycore.abox.terminal.TermPrefs
import com.yiqiu.gycore.abox.terminal.AboxUserDirs
import com.yiqiu.gycore.abox.terminal.UserFonts
import com.yiqiu.gycore.abox.ui.components.MCard
import com.yiqiu.gycore.abox.ui.components.StatusChip
import com.yiqiu.gycore.abox.ui.components.Tone
import java.io.File
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch

/** 一款字体在界面上的临时状态；清单不可变，状态只活在这一页。 */
private class StoreRow(val entry: FontCatalog.Entry) {
    var downloading by mutableStateOf(false)
    var done by mutableLongStateOf(0L)
    var total by mutableLongStateOf(0L)
    var error by mutableStateOf<String?>(null)
    var applyAfterDownload = false

    fun installed(): Boolean = FontCatalog.fileFor(entry).isFile
}

/**
 * 下载字体页：把 [FontCatalog] 清单放进 `/storage/emulated/0/Abox/Fonts/`，并给样张预览。
 *
 * 这一页只管文件，不改 `TermPrefs.fontFamily`——目录里多了什么，终端设置那侧每次现扫就会
 * 多出那一项（见 [TerminalSettingsScreen] 的 fontOptions）。预览是例外：没下过的字体先取到
 * 应用缓存再渲染，看一眼不该往用户的字体目录里塞半成品，没授权时也能预览。
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun FontStoreScreen(onBack: () -> Unit, modifier: Modifier = Modifier) {
    val context = LocalContext.current
    val prefs = remember(context) { TermPrefs(context) }
    val scope = rememberCoroutineScope()
    val rows = remember { FontCatalog.ENTRIES.map { StoreRow(it) } }

    // TermPrefs 与字体目录都不可观察：resume 时重读一遍，从系统设置页授权回来才不会一直显示「没权限」
    var granted by remember { mutableStateOf(StoragePerm.hasAccess(context)) }
    var fontCount by remember { mutableStateOf(if (granted) UserFonts.list().size else 0) }
    val lifecycleOwner = LocalLifecycleOwner.current
    DisposableEffect(lifecycleOwner) {
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_RESUME) {
                granted = StoragePerm.hasAccess(context)
                fontCount = if (granted) UserFonts.list().size else 0
                // 授权后把 Fonts 与 Background 一起补上，别只长出一个目录
                if (granted) scope.launch(Dispatchers.IO) { AboxUserDirs.ensure() }
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose { lifecycleOwner.lifecycle.removeObserver(observer) }
    }

    fun refresh() {
        granted = StoragePerm.hasAccess(context)
        fontCount = if (granted) UserFonts.list().size else 0
    }

    fun apply(row: StoreRow) {
        // 终端页在 onResume 里重跑 applyAppearance，回到终端就是新字体，不用重开会话
        prefs.fontFamily = UserFonts.keyOf(FontCatalog.fileFor(row.entry))
    }

    fun start(row: StoreRow, applyAfter: Boolean) {
        if (row.downloading) return
        row.applyAfterDownload = applyAfter
        if (!StoragePerm.hasAccess(context)) {
            row.error = context.getString(R.string.font_store_no_perm)
            return
        }
        if (!AboxUserDirs.ensure()) {
            row.error = context.getString(R.string.font_mkdir_fail, UserFonts.path)
            return
        }
        row.downloading = true
        row.error = null
        row.done = 0L
        row.total = row.entry.approxBytes
        scope.launch {
            val err = FontDownloader.download(row.entry, FontCatalog.fileFor(row.entry)) { d, t ->
                row.done = d
                row.total = t
            }
            row.downloading = false
            row.error = err
            if (err == null) {
                // 正式目录里已经有了，缓存那份预览件没用了
                File(context.cacheDir, "preview_" + row.entry.fileName).delete()
                if (row.applyAfterDownload) apply(row)
            }
            refresh()
        }
    }

    var preview by remember { mutableStateOf<StoreRow?>(null) }

    AboxGlassScaffold(
        topBar = {
            AboxGlassTopBar(
                title = { Text(stringResource(R.string.font_store_title)) },
                navigationIcon = {
                    AnimatedIconButton(onClick = onBack) {
                        Icon(Icons.AutoMirrored.Filled.ArrowBack, stringResource(R.string.common_back))
                    }
                },
            )
        },
        modifier = modifier,
    ) { insets ->
        // 大屏限宽居中：展开态不再让网格铺满超宽屏。
        AdaptivePage(Modifier.padding(insets), maxWidth = 1120.dp) {
        // 25 款排一列要滚很久：改成 Material 3 的卡片网格，按屏宽自适应列数，
        // 一屏能扫完大半。目录卡与分组标题占整行，只有字体条目进格子。
        LazyVerticalGrid(
            columns = GridCells.Adaptive(minSize = 168.dp),
            modifier = Modifier.fillMaxSize(),
            contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = 12.dp, bottom = 24.dp),
            horizontalArrangement = Arrangement.spacedBy(10.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            item(span = { GridItemSpan(maxLineSpan) }) {
                MCard(title = stringResource(R.string.font_store_group_dir)) {
                    Text(
                        UserFonts.path,
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    Row(
                        Modifier.fillMaxWidth().padding(top = 8.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        StatusChip(
                            text = when {
                                !granted -> stringResource(R.string.font_store_no_perm_short)
                                fontCount == 0 -> stringResource(R.string.font_store_empty)
                                else -> stringResource(R.string.font_store_count, fontCount)
                            },
                            tone = when {
                                !granted -> Tone.FAIL
                                fontCount == 0 -> Tone.STOPPED
                                else -> Tone.RUNNING
                            },
                        )
                        // 缺权限时目录会被系统读成空的，不点出来用户只会以为功能坏了
                        if (!granted) {
                            AnimatedButton(
                                onClick = { askStorage(context) },
                                modifier = Modifier.padding(start = 10.dp),
                            ) { Text(stringResource(R.string.font_perm_grant)) }
                        }
                    }
                }
            }

            item(span = { GridItemSpan(maxLineSpan) }) {
                Text(
                    stringResource(R.string.font_store_group_catalog_count, FontCatalog.ENTRIES.size),
                    style = MaterialTheme.typography.titleMedium,
                    color = MaterialTheme.colorScheme.onSurface,
                    modifier = Modifier.padding(top = 8.dp, start = 4.dp),
                )
            }

            items(rows) { row ->
                // M3 卡片的标准形状：描边卡 + 标题在上、文字动作在下，
                // 两颗按钮都用 TextButton——卡本身已有描边，再套 OutlinedButton 就是双层框。
                OutlinedCard(Modifier.fillMaxWidth()) {
                    Column(Modifier.padding(start = 14.dp, end = 10.dp, top = 12.dp, bottom = 4.dp)) {
                        Text(
                            row.entry.label,
                            style = MaterialTheme.typography.titleMedium,
                            color = MaterialTheme.colorScheme.onSurface,
                            maxLines = 2,
                            overflow = TextOverflow.Ellipsis,
                        )
                        // 状态行固定占高：不装文字也留一行，否则下过的那张卡比邻居高一档，
                        // 同一行两张卡的按钮就错开了。
                        Text(
                            if (row.installed()) stringResource(R.string.font_downloaded) else "",
                            style = MaterialTheme.typography.labelSmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.padding(top = 2.dp).height(16.dp),
                        )
                        if (row.downloading) {
                            val done = row.done
                            val total = row.total
                            AboxLinearProgress(
                                progress = {
                                    if (total > 0) (done.toFloat() / total.toFloat()).coerceIn(0f, 1f) else 0f
                                },
                                modifier = Modifier.fillMaxWidth().padding(top = 8.dp, end = 4.dp),
                            )
                        }
                        row.error?.let {
                            Text(
                                it,
                                style = MaterialTheme.typography.labelSmall,
                                color = MaterialTheme.colorScheme.error,
                                maxLines = 3,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.padding(top = 4.dp),
                            )
                        }
                        Row(
                            Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.End,
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            AnimatedTextButton(
                                enabled = !row.downloading,
                                onClick = { preview = row },
                                contentPadding = PaddingValues(horizontal = 10.dp),
                            ) { Text(stringResource(R.string.font_preview)) }
                            AnimatedTextButton(
                                enabled = !row.downloading,
                                onClick = { start(row, applyAfter = false) },
                                contentPadding = PaddingValues(horizontal = 10.dp),
                            ) { Text(stringResource(R.string.font_download)) }
                        }
                    }
                }
            }
        }
        }
    }

    preview?.let { row ->
        FontPreviewDialog(
            row = row,
            context = context,
            onDismiss = { preview = null },
            onDownloadAndUse = {
                preview = null
                start(row, applyAfter = true)
            },
            onUse = {
                preview = null
                apply(row)
            },
        )
    }
}

private enum class PreviewFrom { DIR, CACHE }

private sealed class PreviewState {
    /** 还没取到，正在往缓存拉。 */
    object Fetching : PreviewState()

    data class Ready(val from: PreviewFrom, val file: File) : PreviewState()
    data class Failed(val message: String) : PreviewState()
}

/**
 * 样张弹窗。字体来源两档：字体目录里已有（可以直接用），或缓存里那份（只能看，要用就得下载）。
 *
 * 偏好里存的是字体目录下的绝对路径，所以缓存那份不能直接当终端字体——指过去等于把设置
 * 挂在一个随时会被系统清掉的临时文件上。
 */
@Composable
private fun FontPreviewDialog(
    row: StoreRow,
    context: Context,
    onDismiss: () -> Unit,
    onDownloadAndUse: () -> Unit,
    onUse: () -> Unit,
) {
    val cache = remember(row) { File(context.cacheDir, "preview_" + row.entry.fileName) }
    var state by remember(row) {
        mutableStateOf<PreviewState>(
            when {
                row.installed() -> PreviewState.Ready(PreviewFrom.DIR, FontCatalog.fileFor(row.entry))
                cache.isFile && cache.length() > 1024 -> PreviewState.Ready(PreviewFrom.CACHE, cache)
                else -> PreviewState.Fetching
            },
        )
    }

    // 只在 Fetching 时拉一次；失败落到 Failed，不会再触发这轮
    LaunchedEffect(row, state) {
        if (state !is PreviewState.Fetching) return@LaunchedEffect
        val err = FontDownloader.download(row.entry, cache) { _, _ -> }
        state = if (err == null) PreviewState.Ready(PreviewFrom.CACHE, cache) else PreviewState.Failed(err)
    }

    val ready = state as? PreviewState.Ready
    val typeface = ready?.let { runCatching { Typeface.createFromFile(it.file) }.getOrNull() }

    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(row.entry.label) },
        text = {
            when (val s = state) {
                PreviewState.Fetching -> Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    AboxCircularProgress(Modifier.size(20.dp))
                    Text(
                        stringResource(R.string.font_preview_fetching),
                        style = MaterialTheme.typography.bodyMedium,
                    )
                }

                is PreviewState.Failed -> Text(
                    stringResource(R.string.font_preview_fail, s.message),
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.error,
                )

                is PreviewState.Ready -> {
                    val tf = typeface
                    if (tf == null) {
                        Text(
                            stringResource(R.string.font_preview_broken),
                            style = MaterialTheme.typography.bodyMedium,
                            color = MaterialTheme.colorScheme.error,
                        )
                    } else {
                        Column(Modifier.verticalScroll(rememberScrollState())) {
                            // 只说这份文件在哪：它决定下面那颗按钮是「使用」还是「下载并使用」
                            Text(
                                stringResource(
                                    if (s.from == PreviewFrom.DIR) R.string.font_preview_from_dir
                                    else R.string.font_preview_from_cache,
                                ),
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                            val style = TextStyle(fontFamily = FontFamily(tf), fontSize = 17.sp)
                            SampleBlock(
                                stringResource(R.string.font_preview_letters),
                                "ABCDEFGHIJKLM\nNOPQRSTUVWXYZ\nabcdefghijklm\nnopqrstuvwxyz",
                                style,
                            )
                            SampleBlock(
                                stringResource(R.string.font_preview_symbols),
                                "0123456789\n!@#\$%^&*()_+-=[]{}|;:,.<>?/~",
                                style,
                            )
                            SampleBlock(
                                stringResource(R.string.font_preview_code),
                                "for i := 0; i < n; i++ {\n  fmt.Printf(\"%d => %v\\n\", i, ok)\n}\nif a != b { x = c } // -> >= == |=",
                                style,
                            )
                            SampleBlock(
                                stringResource(R.string.font_preview_ambiguous),
                                "Il1O0o|~`'\"  {[(  )]}",
                                style,
                            )
                            // 拉丁字体画中文只会拿到系统后备字形，摆在那儿是误导
                            if (row.entry.cjk) {
                                SampleBlock(
                                    stringResource(R.string.font_preview_cjk),
                                    "中文等宽对齐测试\n容器 22:14:07 · 编译完成",
                                    style,
                                )
                            }
                        }
                    }
                }
            }
        },
        confirmButton = {
            val usable = ready != null && typeface != null
            when {
                // 缓存里那份不能直接当终端字体：偏好要指向字体目录，删文件才找得回来
                usable && ready?.from == PreviewFrom.DIR ->
                    AnimatedButton(onClick = onUse) { Text(stringResource(R.string.font_use)) }

                usable ->
                    AnimatedButton(onClick = onDownloadAndUse) { Text(stringResource(R.string.font_download_and_use)) }

                else -> AnimatedTextButton(onClick = onDismiss) { Text(stringResource(R.string.common_close)) }
            }
        },
        dismissButton = {
            if (ready != null && typeface != null) {
                AnimatedTextButton(onClick = onDismiss) { Text(stringResource(R.string.common_close)) }
            }
        },
    )
}

@Composable
private fun SampleBlock(label: String, sample: String, style: TextStyle) {
    Text(
        label,
        style = MaterialTheme.typography.labelSmall,
        color = MaterialTheme.colorScheme.primary,
        modifier = Modifier.padding(top = 10.dp),
    )
    Text(sample, style = style, modifier = Modifier.padding(top = 2.dp))
}

private fun askStorage(context: Context) {
    if (!StoragePerm.needsSettingsPage()) {
        (context as? android.app.Activity)?.let { StoragePerm.requestLegacy(it) }
        return
    }
    runCatching { context.startActivity(StoragePerm.settingsIntent(context)) }
}
