package com.yiqiu.gycore.abox.ui.screens

import android.content.Context
import android.graphics.Bitmap

import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import com.yiqiu.gycore.abox.ui.AdaptiveScrollColumn
import com.yiqiu.gycore.abox.ui.components.tapClick
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.Check
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import com.yiqiu.gycore.abox.ui.components.AnimatedIconButton
import com.yiqiu.gycore.abox.ui.components.ExpressiveRadioButton
import com.yiqiu.gycore.abox.ui.components.ExpressiveSlider
import com.yiqiu.gycore.abox.ui.components.ExpressiveSwitchRow
import com.yiqiu.gycore.abox.ui.components.fieldFeedback
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import com.yiqiu.gycore.abox.ui.components.AnimatedTextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.platform.LocalLifecycleOwner
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import com.yiqiu.gycore.abox.FontStoreActivity
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.SpecialKeysActivity
import com.yiqiu.gycore.abox.fonts.StoragePerm
import com.yiqiu.gycore.abox.terminal.AboxUserDirs
import com.yiqiu.gycore.abox.terminal.SpecialKeys
import com.yiqiu.gycore.abox.terminal.TermPrefs
import com.yiqiu.gycore.abox.terminal.TermPresets
import com.yiqiu.gycore.abox.terminal.UserImages
import com.yiqiu.gycore.abox.terminal.UserFonts
import com.yiqiu.gycore.abox.ui.components.MCard
import com.yiqiu.gycore.abox.ui.components.StatusChip
import com.yiqiu.gycore.abox.ui.components.Tone
import com.yiqiu.gycore.abox.ui.components.dialogStayOpen
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

// 回滚区间 500..10000、步长 500：滑杆每档都要有意义，上限再高只是把内存吃掉。
// 字号区间直接用 TermPrefs.MIN_FONT/MAX_FONT（2..40），与终端渲染层同一份数，不另立一套。
private const val SCROLLBACK_MIN = 500
private const val SCROLLBACK_MAX = 10000
private const val SCROLLBACK_STEP = 500

private val FONT_KEYS = listOf("monospace", "sans", "serif", "0xproto", "jetbrains")
private val BELL_KEYS = listOf("silent", "vibrate", "sound")
private val VOLUME_KEYS = TermPrefs.VOLUME_KEY_MODES
private val THEME_KEYS = listOf("auto", "dark", "light")

/**
 * 终端设置页：外观（主题/字体/字号/背景图与透明度）、光标（样式/闪烁）、
 * 反馈与缓冲（响铃/回滚）、行为（stty 开关 + 特殊按键的入口，后者是另一页）。
 *
 * `:terminal` 模块没有 Compose 依赖，界面只能放在主应用这边，通过 [TermPrefs] 那层
 * SharedPreferences 与终端通信——写完即落盘，但两边没有事件通道，生效时机见各条提示。
 * 这是终端外观的唯一入口：独立终端 App 已删除，别再往别处同步一份设置页。
 *
 * 做成整页而不是弹窗：正文比一屏长，塞进 AlertDialog 后底部按钮会把可视区压到更小，
 * 选项也放不下横向排布。
 */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)
@Composable
fun TerminalSettingsScreen(onBack: () -> Unit, modifier: Modifier = Modifier) {
    val context = LocalContext.current
    // 选振动档位时用它当场震一下做预览（回调里不能读 LocalView，所以先拿到手）
    val view = LocalView.current
    val prefs = remember(context) { TermPrefs(context) }
    val scope = rememberCoroutineScope()

    // TermPrefs 不可观察：SharedPreferences 变化不触发重组，所以进页面时把当前值抄进
    // Compose 状态作为唯一显示源，改值时「先落盘再更新状态」。setter 内部自带 apply()。
    var theme by remember { mutableStateOf(prefs.theme.normalizedTheme()) }
    // 终端预设配色 id：空串 = 内置默认色板。与 theme 独立（theme 管界面明暗），
    // 自定义字体颜色（foregroundColor）永远盖在预设前景之上，见下方 PresetThemeSection。
    var colorScheme by remember { mutableStateOf(prefs.colorScheme) }
    var fontFamily by remember { mutableStateOf(prefs.fontFamily.normalizedFont()) }
    var fontSize by remember {
        mutableIntStateOf(prefs.fontSizeSp.coerceIn(TermPrefs.MIN_FONT, TermPrefs.MAX_FONT))
    }
    // 背景存的是绝对路径，空串=不用。图片与视频互斥（各存一个键，选一个清另一个），
    // 所以当前值取「有视频先算视频」；透明度是「越滑越透」的语义，渲染层反向换算成 alpha。
    var backgroundImage by remember { mutableStateOf(prefs.backgroundImage) }
    var backgroundVideo by remember { mutableStateOf(prefs.backgroundVideo) }
    val backgroundValue = backgroundVideo.ifEmpty { backgroundImage }
    var backgroundAlpha by remember {
        mutableIntStateOf(prefs.backgroundAlpha.coerceIn(TermPrefs.MIN_TRANSPARENCY, TermPrefs.MAX_TRANSPARENCY))
    }
    var backgroundFiles by remember { mutableStateOf(UserImages.listAll()) }
    var cursorStyle by remember { mutableIntStateOf(prefs.cursorStyle.normalizedCursor()) }
    var cursorBlink by remember { mutableStateOf(prefs.cursorBlink) }
    var bell by remember { mutableStateOf(prefs.bell.normalizedBell()) }
    var bellVolume by remember { mutableIntStateOf(prefs.bellVolume) }
    var bellVibration by remember { mutableIntStateOf(prefs.bellVibration) }
    var keyHaptics by remember { mutableStateOf(prefs.keyHaptics) }
    // 音量键行为：功能键（上=左栏、下=右栏）还是还原系统音量
    var volumeKeys by remember { mutableStateOf(prefs.volumeKeys) }
    // 终端字体颜色：0 = 用主题默认；非 0 存的是 ARGB（与模拟器色板同一个形态）
    var foregroundColor by remember { mutableIntStateOf(prefs.foregroundColor) }
    var colorPickerOpen by remember { mutableStateOf(false) }
    // 存量值可能不在步长上（历史版本或手改过），先对齐再挂滑杆
    var scrollback by remember { mutableIntStateOf(prefs.scrollback.snapped()) }
    // 特殊按键表就在同一层 TermPrefs 里，字体目录也在同一层，但两边都没有回调通道：
    // 编辑页/下载页是另一个 Activity，返回时这页不会被重建，所以挂个 resume 观察器重读偏好。
    var specialKeys by remember { mutableStateOf(SpecialKeys.decode(prefs.specialKeys)) }
    var userFonts by remember { mutableStateOf(UserFonts.list()) }
    var storageGranted by remember { mutableStateOf(StoragePerm.hasAccess(context)) }
    val lifecycleOwner = LocalLifecycleOwner.current
    DisposableEffect(lifecycleOwner) {
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_RESUME) {
                specialKeys = SpecialKeys.decode(prefs.specialKeys)
                userFonts = UserFonts.list()
                backgroundFiles = UserImages.listAll()
                storageGranted = StoragePerm.hasAccess(context)
                // 有权限就把 Fonts/Background 一起补齐，背景目录不该等用户自己建
                if (storageGranted) scope.launch(Dispatchers.IO) { AboxUserDirs.ensure() }
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose { lifecycleOwner.lifecycle.removeObserver(observer) }
    }

    val themeOptions = THEME_KEYS.map {
        it to stringResource(
            when (it) {
                "light" -> R.string.terminal_settings_theme_light
                "auto" -> R.string.terminal_settings_theme_auto
                else -> R.string.terminal_settings_theme_dark
            }
        )
    }
    // Nerd 字体是品牌名，不译（独立版也是直接写字面量）
    val builtinFonts = FONT_KEYS.map {
        it to stringResource(
            when (it) {
                "sans" -> R.string.terminal_settings_font_sans
                "serif" -> R.string.terminal_settings_font_serif
                "0xproto" -> R.string.terminal_settings_font_0xproto
                "jetbrains" -> R.string.terminal_settings_font_jetbrains
                else -> R.string.terminal_settings_font_mono
            }
        )
    }
    // 用户字体跟在内置五项后面：目录里没有就只有五条，和加这功能之前一模一样
    val fontOptions = builtinFonts +
        userFonts.map { UserFonts.keyOf(it) to it.nameWithoutExtension } +
        // 选中的文件被删掉时右侧不能只剩一个「—」，得把「已不在」说出来
        if (UserFonts.isUserKey(fontFamily) && userFonts.none { UserFonts.keyOf(it) == fontFamily }) {
            listOf(fontFamily to stringResource(R.string.terminal_settings_font_missing, UserFonts.label(fontFamily)))
        } else {
            emptyList()
        }
    // 背景图选项：第一项永远是「不用背景」，后面跟目录里现扫到的图；
    // 选中的文件被删掉也留在列表里，否则 ChoiceRow 右侧会显示成空白，看不出是坏了还是没选。
    val backgroundOptions = buildList {
        add("" to stringResource(R.string.terminal_settings_background_none))
        backgroundFiles.forEach {
            val name = it.nameWithoutExtension
            // 视频在名字后面标一下：列表里光看文件名分不出 bizhi.jpg 和 bizhi.mp4
            add(it.absolutePath to if (UserImages.isVideo(it.absolutePath)) {
                name + stringResource(R.string.terminal_settings_background_video_tag)
            } else name)
        }
        if (backgroundValue.isNotEmpty() && backgroundFiles.none { f -> f.absolutePath == backgroundValue }) {
            add(backgroundValue to stringResource(R.string.terminal_settings_background_missing))
        }
    }
    val cursorOptions = listOf(
        0 to stringResource(R.string.terminal_settings_cursor_block),
        1 to stringResource(R.string.terminal_settings_cursor_underline),
        2 to stringResource(R.string.terminal_settings_cursor_bar),
    )
    val bellOptions = BELL_KEYS.map {
        it to stringResource(
            when (it) {
                "silent" -> R.string.terminal_settings_bell_silent
                "sound" -> R.string.terminal_settings_bell_sound
                else -> R.string.terminal_settings_bell_vibrate
            }
        )
    }
    val volumeKeyOptions = VOLUME_KEYS.map {
        it to stringResource(
            when (it) {
                TermPrefs.VOLUME_VOLUME -> R.string.terminal_settings_volume_restore
                else -> R.string.terminal_settings_volume_function
            }
        )
    }
    val keyHapticsOptions = TermPrefs.KEY_HAPTICS_LEVELS.map {
        it to stringResource(
            when (it) {
                TermPrefs.LEVEL_OFF -> R.string.terminal_settings_key_haptics_off
                TermPrefs.LEVEL_LIGHT -> R.string.terminal_settings_key_haptics_light
                TermPrefs.LEVEL_HEAVY -> R.string.terminal_settings_key_haptics_heavy
                else -> R.string.terminal_settings_key_haptics_normal
            }
        )
    }

    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text(stringResource(R.string.terminal_settings_title)) },
                navigationIcon = {
                    AnimatedIconButton(onClick = onBack) {
                        Icon(Icons.AutoMirrored.Filled.ArrowBack, stringResource(R.string.common_back))
                    }
                },
            )
        },
        modifier = modifier,
    ) { insets ->
        AdaptiveScrollColumn(
            modifier = Modifier.padding(insets),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            MCard(title = stringResource(R.string.terminal_settings_group_appearance)) {
                // 主题是 TerminalActivity.onCreate 里 setTheme 的，只能等 onResume 比出差异后整页重建
                ChoiceRow(stringResource(R.string.terminal_settings_theme), theme, themeOptions) { v ->
                    prefs.theme = v
                    theme = v
                }

                // 预设主题：发行版色板一键套用。色板在模拟器初始化时写入整组 16+3 槽位，
                // 点一下立刻落盘；回到终端时 TerminalActivity 检测到预设变化整页重建套用。
                Text(
                    stringResource(R.string.terminal_settings_preset_theme),
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurface,
                    modifier = Modifier.padding(top = 8.dp),
                )
                FlowRow(
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    PresetThemeCard(
                        label = stringResource(R.string.terminal_settings_preset_default),
                        background = TermPresets.DEFAULT_BACKGROUND,
                        selected = colorScheme == TermPresets.DEFAULT,
                        onClick = { prefs.colorScheme = TermPresets.DEFAULT; colorScheme = TermPresets.DEFAULT },
                    )
                    TermPresets.PRESET_IDS.forEach { id ->
                        val scheme = TermPresets.schemeOf(id) ?: return@forEach
                        PresetThemeCard(
                            label = presetLabel(id),
                            background = scheme.background,
                            ansi = scheme.ansi,
                            selected = colorScheme == id,
                            onClick = { prefs.colorScheme = id; colorScheme = id },
                        )
                    }
                }
                // 终端字体颜色：独立入口 → 色环选择器。右侧放一个小色块 + 标签，
                // 没设过就只写「默认」，一眼能分清「自定义过」和「还没动」。
                Row(
                    Modifier.fillMaxWidth().tapClick { colorPickerOpen = true }.padding(vertical = 12.dp),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(
                        stringResource(R.string.terminal_settings_foreground_color),
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.onSurface,
                    )
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        // 预设生效时字体颜色由预设前景决定（右侧色块/标签跟预设走）；
                        // 没选预设才看自定义值。自定义值本身仍然保留，切回「默认」后恢复生效。
                        val activePreset = TermPresets.schemeOf(colorScheme)
                        val shownColor = activePreset?.foreground ?: foregroundColor
                        val shownLabel = when {
                            activePreset != null -> argbHexLabel(activePreset.foreground)
                            foregroundColor == 0 ->
                                stringResource(R.string.terminal_settings_foreground_color_default)
                            else -> argbHexLabel(foregroundColor)
                        }
                        if (activePreset != null || foregroundColor != 0) {
                            Box(
                                Modifier
                                    .size(18.dp)
                                    .clip(CircleShape)
                                    .background(Color(shownColor)),
                            )
                        }
                        Text(
                            shownLabel,
                            style = MaterialTheme.typography.bodyMedium,
                            color = MaterialTheme.colorScheme.primary,
                            modifier = Modifier.padding(start = 8.dp),
                        )
                    }
                }
                if (colorScheme.isNotEmpty()) {
                    Text(
                        stringResource(R.string.terminal_settings_preset_foreground_hint),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }

                ChoiceRow(stringResource(R.string.terminal_settings_font), fontFamily, fontOptions) { v ->
                    prefs.fontFamily = v
                    fontFamily = v
                }

                FieldHead(
                    stringResource(R.string.terminal_settings_font_size),
                    stringResource(R.string.terminal_settings_font_size_value, fontSize),
                )
                ExpressiveSlider(
                    value = fontSize.toFloat(),
                    onValueChange = { v ->
                        val n = v.toInt().coerceIn(TermPrefs.MIN_FONT, TermPrefs.MAX_FONT)
                        if (n != fontSize) {
                            prefs.fontSizeSp = n
                            fontSize = n
                        }
                    },
                    valueRange = TermPrefs.MIN_FONT.toFloat()..TermPrefs.MAX_FONT.toFloat(),
                    // steps 是「中间档数」而不是档位总数：2..40 逐 1 共 39 档，中间 37 个
                    steps = (TermPrefs.MAX_FONT - TermPrefs.MIN_FONT) - 1,
                )

                // 背景图来自 /storage/emulated/0/Abox/Background/，只认 png/jpg/jpeg。
                // 没授权时这个目录会被系统读成空的，所以补一句原因，别让人以为图片没生效。
                ChoiceRow(
                    stringResource(R.string.terminal_settings_background),
                    backgroundValue,
                    backgroundOptions,
                ) { v ->
                    // 互斥：选一类就清掉另一类，否则终端里两层背景都想当值，透明度也不知道给谁
                    val isVideo = v.isNotEmpty() && UserImages.isVideo(v)
                    prefs.backgroundImage = if (v.isEmpty() || isVideo) "" else v
                    prefs.backgroundVideo = if (v.isNotEmpty() && isVideo) v else ""
                    backgroundImage = prefs.backgroundImage
                    backgroundVideo = prefs.backgroundVideo
                }
                if (!storageGranted) {
                    Text(
                        stringResource(R.string.terminal_settings_background_no_perm),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.error,
                    )
                }
                // 透明度只在选了背景之后有意义
                if (backgroundValue.isNotEmpty()) {
                    FieldHead(
                        stringResource(R.string.terminal_settings_background_alpha),
                        stringResource(R.string.terminal_settings_background_alpha_value, backgroundAlpha),
                    )
                    ExpressiveSlider(
                        value = backgroundAlpha.toFloat(),
                        onValueChange = { v ->
                            val n = v.toInt().coerceIn(
                                TermPrefs.MIN_TRANSPARENCY, TermPrefs.MAX_TRANSPARENCY,
                            )
                            if (n != backgroundAlpha) {
                                prefs.backgroundAlpha = n
                                backgroundAlpha = n
                            }
                        },
                        valueRange = TermPrefs.MIN_TRANSPARENCY.toFloat()..TermPrefs.MAX_TRANSPARENCY.toFloat(),
                        // 0..100 每 5 一档：21 个档位，steps 是中间档数
                        steps = 19,
                    )
                    // 页内实时预览：终端在另一个 Activity 里，不拖一下就看不见效果；
                    // 而 0..30 这段肉眼几乎分不出差别，没有预览就会被当成「设置没生效」。
                    BackgroundPreview(backgroundValue, backgroundAlpha)
                }

                // 用户字体来自 /storage/emulated/0/Abox/Fonts/，扫不到多半是没给存储权限，
                // 所以摘要直接把原因写在行上，入口那页里再给「去授权」的按钮。
                Row(
                    Modifier.fillMaxWidth().tapClick { openFontStore(context) }.padding(vertical = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(
                        stringResource(R.string.terminal_settings_font_store),
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.onSurface,
                        modifier = Modifier.weight(1f),
                    )
                    StatusChip(
                        text = when {
                            !storageGranted -> stringResource(R.string.terminal_settings_font_store_no_perm)
                            userFonts.isEmpty() -> stringResource(R.string.terminal_settings_font_store_empty)
                            else -> stringResource(R.string.terminal_settings_font_store_count, userFonts.size)
                        },
                        tone = when {
                            !storageGranted -> Tone.FAIL
                            userFonts.isEmpty() -> Tone.STOPPED
                            else -> Tone.RUNNING
                        },
                    )
                    AnimatedTextButton(
                        onClick = { openFontStore(context) },
                        modifier = Modifier.padding(start = 6.dp),
                        contentPadding = PaddingValues(start = 10.dp, end = 4.dp),
                    ) { Text(stringResource(R.string.terminal_settings_font_store_open)) }
                }
            }

            MCard(title = stringResource(R.string.terminal_settings_group_cursor)) {
                // 光标样式由模拟器在 reset 时重新取（TerminalEmulator.setCursorStyle），
                // 不像字号那样 onResume 就套上去
                ChoiceRow(stringResource(R.string.terminal_settings_cursor_style), cursorStyle, cursorOptions) { v ->
                    prefs.cursorStyle = v
                    cursorStyle = v
                }

                SwitchRow(
                    stringResource(R.string.terminal_settings_cursor_blink),
                    cursorBlink,
                ) { v ->
                    prefs.cursorBlink = v
                    cursorBlink = v
                }
            }

            MCard(title = stringResource(R.string.terminal_settings_group_feedback)) {
                // 响铃在 onBell 里现读现用，改完下一次响铃就是新行为；
                // 强度滑块只在对应的模式下出现（声音→音量，振动→强度），静音什么都不显示。
                ChoiceRow(stringResource(R.string.terminal_settings_bell), bell, bellOptions) { v ->
                    prefs.bell = v
                    bell = v
                }

                when (bell) {
                    "sound" -> BellStrengthSlider(
                        label = stringResource(R.string.terminal_settings_bell_volume),
                        value = bellVolume,
                        valueText = stringResource(R.string.terminal_settings_bell_volume_value, bellVolume),
                        onValue = { n ->
                            if (n != bellVolume) {
                                bellVolume = n
                                prefs.bellVolume = n
                            }
                        },
                        onPreview = {
                            // 实时预览：按当前音量档位播一次内置铃声，松手也能听到效果
                            previewBellSound(context, bellVolume)
                        },
                    )
                    "vibrate" -> BellStrengthSlider(
                        label = stringResource(R.string.terminal_settings_bell_vibration),
                        value = bellVibration,
                        valueText = stringResource(R.string.terminal_settings_bell_vibration_value, bellVibration),
                        onValue = { n ->
                            if (n != bellVibration) {
                                bellVibration = n
                                prefs.bellVibration = n
                            }
                        },
                        onPreview = {
                            // 实时预览：按当前强度档位震一下，让用户直接感受强弱差别
                            previewBellVibration(context, bellVibration)
                        },
                    )
                    else -> {}
                }

                ChoiceRow(
                    stringResource(R.string.terminal_settings_key_haptics),
                    keyHaptics,
                    keyHapticsOptions,
                ) { v ->
                    prefs.keyHaptics = v
                    keyHaptics = v
                    // 选完立刻按新档位震一下：档位差别只能靠手感判断，不动一下没法比较
                    prefs.keyHapticConstant(v)?.let { view.performHapticFeedback(it) }
                }

                FieldHead(
                    stringResource(R.string.terminal_settings_scrollback),
                    stringResource(R.string.terminal_settings_scrollback_value, scrollback),
                )
                ExpressiveSlider(
                    value = scrollback.toFloat(),
                    onValueChange = { v ->
                        val n = snapToStep(v.toInt(), SCROLLBACK_STEP, SCROLLBACK_MIN, SCROLLBACK_MAX)
                        if (n != scrollback) {
                            prefs.scrollback = n
                            scrollback = n
                        }
                    },
                    valueRange = SCROLLBACK_MIN.toFloat()..SCROLLBACK_MAX.toFloat(),
                    steps = (SCROLLBACK_MAX - SCROLLBACK_MIN) / SCROLLBACK_STEP - 1,
                )
            }

            MCard(title = stringResource(R.string.terminal_settings_group_behavior)) {
                // 特殊按键表就在同一层 TermPrefs 里，但增删排序加三输入框的弹窗塞不进这张卡片，
                // 所以是独立一页。右侧摘要只在这页 resume 时重读（见上面那个观察器）。
                Row(
                    Modifier.fillMaxWidth().tapClick { openSpecialKeys(context) }.padding(vertical = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(
                        stringResource(R.string.special_keys_title),
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.onSurface,
                        modifier = Modifier.weight(1f),
                    )
                    // 状态短值进气泡，动作交给按钮：一行全是文字就没人看出它点得动
                    StatusChip(
                        text = specialKeysSummary(specialKeys.size, specialKeys == SpecialKeys.DEFAULT),
                        tone = Tone.NEUTRAL,
                    )
                    AnimatedTextButton(
                        onClick = { openSpecialKeys(context) },
                        modifier = Modifier.padding(start = 6.dp),
                        contentPadding = PaddingValues(start = 10.dp, end = 4.dp),
                    ) { Text(stringResource(R.string.special_keys_edit)) }
                }
            }

            MCard(title = stringResource(R.string.terminal_settings_group_volume)) {
                // 终端 Activity 每次按键都现读 prefs.volumeKeys，回到终端即生效，不用重连
                ChoiceRow(
                    stringResource(R.string.terminal_settings_volume_keys),
                    volumeKeys,
                    volumeKeyOptions,
                ) { v ->
                    prefs.volumeKeys = v
                    volumeKeys = v
                }
            }
        }
    }

    if (colorPickerOpen) {
        TerminalColorPickerDialog(
            currentArgb = if (foregroundColor == 0) 0xFFFFFFFF.toInt() else foregroundColor,
            onDismiss = { colorPickerOpen = false },
            onConfirm = { argb ->
                // 确认才落盘：拖拽过程只在预览里走，不写偏好，取消不会留下半截设置
                prefs.foregroundColor = argb
                foregroundColor = argb
                colorPickerOpen = false
            },
            onResetDefault = {
                prefs.resetForegroundColor()
                foregroundColor = 0
            },
        )
    }
}

private fun openSpecialKeys(context: Context) =
    context.startActivity(SpecialKeysActivity.intent(context))

private fun openFontStore(context: Context) =
    context.startActivity(FontStoreActivity.intent(context))

/**
 * 响铃强度滑块：标题 + 右侧当前值 + 滑杆。
 *
 * onPreview 在滑块松手（onValueChangeFinished）时触发一次实时预览——
 * 拖动过程中只更新值与落盘，避免每过一个档位就震一下/响一声，反而听不出差别。
 */
@Composable
private fun BellStrengthSlider(
    label: String,
    value: Int,
    valueText: String,
    onValue: (Int) -> Unit,
    onPreview: () -> Unit,
) {
    FieldHead(label, valueText)
    ExpressiveSlider(
        value = value.toFloat(),
        onValueChange = { v -> onValue(v.toInt().coerceIn(0, 100)) },
        onValueChangeFinished = onPreview,
        valueRange = 0f..100f,
        // 20 个刻度 = 每 5% 一个点，与背景透明度滑块（19 个刻度）同一套视觉语言
        steps = 19,
        modifier = Modifier.fillMaxWidth(),
    )
}

/** 实时预览响铃声音：按当前音量档位播一次内置铃声。 */
private fun previewBellSound(context: Context, volume: Int) {
    runCatching {
        val mp = android.media.MediaPlayer()
        mp.setAudioAttributes(
            android.media.AudioAttributes.Builder()
                .setUsage(android.media.AudioAttributes.USAGE_NOTIFICATION)
                .build()
        )
        val vol = (volume.coerceIn(0, 100) / 100f)
        mp.setDataSource(context, android.net.Uri.parse("android.resource://" + context.packageName + "/" + R.raw.terminal_bell))
        mp.setOnPreparedListener {
            it.setVolume(vol, vol)
            it.start()
        }
        mp.setOnCompletionListener { it.release() }
        mp.prepareAsync()
    }
}

/** 实时预览响铃振动：按当前强度档位震一下（0 档不震）。 */
private fun previewBellVibration(context: Context, strength: Int) {
    if (strength <= 0) return
    runCatching {
        val v = context.getSystemService(android.os.Vibrator::class.java) ?: return
        if (android.os.Build.VERSION.SDK_INT >= android.os.Build.VERSION_CODES.O) {
            val amp = 1 + (strength.coerceIn(0, 100) * 254) / 100
            v.vibrate(android.os.VibrationEffect.createOneShot(120, amp))
        } else {
            v.vibrate(120)
        }
    }
}

/** 终端底色：与 `:terminal` 那条 `@color/term_bg` 同一个值，预览才不像是在骗人。 */
val TermPreviewBack = Color(0xFF0C0E12)

/**
 * 一小块终端外观预览：图片按当前透明度压在深色底上，再叠两行等宽文字。
 *
 * 只画底色和文字是为了回答真正要判断的问题——图压到这个透明度以后，正文还读不读得清。
 */
@Composable
private fun BackgroundPreview(path: String, transparency: Int) {
    val isVideo = UserImages.isVideo(path)
    val bmp = remember(path) { if (isVideo) null else UserImages.bitmap(path) }
    var frame by remember(path) { mutableStateOf<Bitmap?>(null) }
    if (isVideo) {
        // 取帧要几十毫秒，放 IO 线程；取不到就在预览位置说一句，别空一块让人以为坏了
        LaunchedEffect(path) { frame = withContext(Dispatchers.IO) { UserImages.firstFrame(path) } }
    }
    val source = if (isVideo) frame else bmp
    if (isVideo && source == null) {
        Text(
            stringResource(
                R.string.terminal_settings_background_frame_failed,
            ),
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.padding(top = 8.dp),
        )
        return
    }
    if (source == null) return
    Box(Modifier.fillMaxWidth().height(120.dp).padding(top = 8.dp).background(TermPreviewBack)) {
        if (isVideo) {
            Text(
                stringResource(R.string.terminal_settings_background_video_preview),
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.align(Alignment.BottomStart).padding(start = 10.dp, bottom = 6.dp),
            )
        }
        Image(
            bitmap = source.asImageBitmap(),
            contentDescription = null,
            contentScale = ContentScale.Crop,
            modifier = Modifier.matchParentSize().alpha(1f - transparency.coerceIn(0, 100) / 100f),
        )
        val style = TextStyle(fontFamily = FontFamily.Monospace, color = Color.White, fontSize = 14.sp)
        Column(Modifier.padding(10.dp)) {
            Text("abox -n alpine enter", style = style)
            Text("\$ ls -al · 中文对齐 0123456789", style = style)
        }
    }
}

/** 项标题行：右侧带当前值（字号、回滚行数这类数字项用）。 */

@Composable
private fun FieldHead(title: String, value: String? = null) {
    Row(
        Modifier.fillMaxWidth().padding(top = 8.dp),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(title, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurface)
        if (value != null) {
            Text(
                value,
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.primary,
            )
        }
    }
}

/**
 * 一行「标题 + 当前值」，点开是单选弹窗。
 *
 * 之前四组选项都是胶囊 chips：字体五个 chip 换四排、每组的行数还不一样高，
 * 整页节奏乱了。改成「行 + 单选」的形状——多一次点击，
 * 但每行都是同一个样子，眼睛扫一遍就知道哪里能改。
 */
@Composable
private fun <T> ChoiceRow(title: String, current: T, options: List<Pair<T, String>>, onSelect: (T) -> Unit) {
    var open by remember { mutableStateOf(false) }
    Row(
        Modifier.fillMaxWidth().tapClick { open = true }.padding(vertical = 12.dp),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(title, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurface)
        Text(
            options.firstOrNull { it.first == current }?.second ?: "—",
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.primary,
        )
    }
    if (open) {
        AlertDialog(
            onDismissRequest = { open = false },
            title = { Text(title) },
            text = {
                Column {
                    options.forEach { (value, label) ->
                        Row(
                            Modifier.fillMaxWidth()
                                .tapClick {
                                    onSelect(value)
                                    open = false
                                }
                                .padding(vertical = 10.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            ExpressiveRadioButton(selected = value == current, onClick = {
                                onSelect(value)
                                open = false
                            })
                            Text(
                                label,
                                style = MaterialTheme.typography.bodyMedium,
                                modifier = Modifier.padding(start = 10.dp),
                            )
                        }
                    }
                }
            },
            confirmButton = {},
            // 点外面不关：这是从列表里挑一项，误触关掉等于白点一次
            properties = dialogStayOpen(),
        )
    }
}

/** 「特殊按键」那行右侧的摘要：出厂表说「默认」，改过就说自定义了几颗。 */
@Composable
private fun specialKeysSummary(count: Int, isDefault: Boolean): String = stringResource(
    if (isDefault) R.string.special_keys_summary_default else R.string.special_keys_summary_custom,
    count,
)

/**
 * 预设主题卡片：上方是背景色块 + ANSI 16 色色条，下方是发行版名。
 * 选中时描边换主色、底色调亮；整张卡片走 tapClick 的统一按压反馈。
 * 默认卡片没有 ANSI 色条（空串 = 内置色板），只画一个背景色块示意。
 */
@Composable
private fun presetLabel(id: String): String = when (id) {
    // 黑客帝国不是发行版，按文案翻译；发行版名是品牌词，不翻译
    "matrix" -> stringResource(R.string.terminal_settings_preset_matrix)
    else -> id
}

@Composable
private fun PresetThemeCard(
    label: String,
    background: Int,
    ansi: IntArray? = null,
    selected: Boolean = false,
    onClick: () -> Unit,
) {
    val shape = RoundedCornerShape(12.dp)
    Column(
        Modifier
            .tapClick(onClick = onClick)
            .clip(shape)
            .background(
                if (selected) MaterialTheme.colorScheme.primaryContainer.copy(alpha = 0.45f)
                else MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.4f),
            )
            .border(
                width = if (selected) 2.dp else 1.dp,
                color = if (selected) MaterialTheme.colorScheme.primary
                else MaterialTheme.colorScheme.outlineVariant,
                shape = shape,
            )
            .padding(horizontal = 12.dp, vertical = 10.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Box(
            Modifier
                .size(width = 96.dp, height = 14.dp)
                .clip(RoundedCornerShape(3.dp))
                .background(Color(background)),
        )
        if (ansi != null) {
            Row(
                Modifier.padding(top = 6.dp),
                horizontalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                ansi.forEach { c ->
                    Box(Modifier.size(4.dp).clip(CircleShape).background(Color(c)))
                }
            }
        }
        Row(
            Modifier.padding(top = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            if (selected) {
                Icon(
                    Icons.Filled.Check,
                    contentDescription = null,
                    tint = MaterialTheme.colorScheme.primary,
                    modifier = Modifier.size(14.dp),
                )
            }
            Text(
                label,
                style = MaterialTheme.typography.labelMedium,
                color = MaterialTheme.colorScheme.onSurface,
            )
        }
    }
}

@Composable
private fun SwitchRow(title: String, checked: Boolean, onChange: (Boolean) -> Unit) {
    ExpressiveSwitchRow(
        title = title,
        checked = checked,
        onCheckedChange = onChange,
        modifier = Modifier.padding(vertical = 6.dp),
    )
}

/** 把值对齐到步长上，并夹在区间里（独立版 snap() 的 Compose 版）。 */
private fun snapToStep(v: Int, step: Int, min: Int, max: Int): Int =
    (v / step).coerceIn(min / step, max / step) * step

private fun Int.snapped(): Int = snapToStep(this, SCROLLBACK_STEP, SCROLLBACK_MIN, SCROLLBACK_MAX)

// 未知值按各自 getter/标签的 else 分支显示，别在 UI 里造第三套语义
// 用户字体键（file: 前缀）原样留着：回落成 monospace 会让刚选的字体下次进页面就凭空变掉
private fun String.normalizedFont(): String =
    if (this in FONT_KEYS || UserFonts.isUserKey(this)) this else "monospace"

private fun String.normalizedBell(): String = if (this in BELL_KEYS) this else "vibrate"

private fun String.normalizedTheme(): String = if (this == "light" || this == "auto") this else "dark"

private fun Int.normalizedCursor(): Int = if (this == 1 || this == 2) this else 0