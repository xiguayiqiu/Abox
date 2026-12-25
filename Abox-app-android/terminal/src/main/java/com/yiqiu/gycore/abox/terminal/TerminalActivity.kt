package com.yiqiu.gycore.abox.terminal

import android.content.ClipboardManager
import android.content.ClipData
import android.content.Context
import android.content.res.Configuration
import android.graphics.SurfaceTexture
import android.media.MediaPlayer
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.view.KeyEvent
import android.view.MotionEvent
import android.view.Surface
import android.view.TextureView
import android.view.Gravity
import android.view.View
import android.view.ViewConfiguration
import android.view.ViewGroup
import android.view.inputmethod.InputMethodManager
import android.widget.Toast
import androidx.core.view.ViewCompat
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
import android.widget.ImageButton
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.FrameLayout
import android.widget.TextView
import androidx.activity.addCallback
import androidx.appcompat.app.AlertDialog
import androidx.appcompat.app.AppCompatActivity
import com.termux.terminal.KeyHandler
import com.termux.terminal.PipeTerminalSession
import com.termux.terminal.TerminalSession
import com.termux.terminal.TerminalSessionClient
import com.termux.view.TerminalView
import com.termux.view.TerminalViewClient

class TerminalActivity : AppCompatActivity() {

    companion object {
        const val EXTRA_NAME = "instance"
        const val EXTRA_SESSION = "session"

        /**
         * 本地 shell 模式：不接容器会话，直接在 Android 上跑一个 shell
         * （有 root 进 root shell，没有就普通 shell）。无实例时的兜底入口。
         */
        const val EXTRA_LOCAL = "local_shell"

        /** 尺寸变化后等多久再同步：够覆盖一次软键盘动画。 */
        const val RESIZE_DEBOUNCE_MS = 250L

        /** 特殊按键按住后的连发间隔：够快才像真实键盘。 */
        const val KEY_REPEAT_MS = 60L
    }

    private lateinit var prefs: TermPrefs
    private lateinit var terminalView: TerminalView
    private lateinit var titleText: TextView
    private lateinit var statusText: TextView
    private var session: TerminalSession? = null
    private var instanceName = ""
    private var sessionNo = 0
    /** 本地 shell 模式（无实例兜底）：不接容器会话，直接跑 Android shell。 */
    private var localShell = false
    /** 本地 shell 当前是否 root 模式（root 走 su，普通走 /system/bin/sh）。 */
    private var localRoot = false
    /** 本地 shell 是否首次决定过默认模式（有 su 默认 root，没有默认普通）。 */
    private var localRootDecided = false
    /** 本地 shell 模式下是否探测到可用的 su：没有就不显示切换入口。 */
    private var localSuAvailable = false
    private lateinit var sessionStrip: LinearLayout
    private lateinit var drawer: androidx.drawerlayout.widget.DrawerLayout
    private lateinit var drawerPanel: View
    private lateinit var drawerInstance: TextView
    private lateinit var drawerNew: TextView
    private var drawerOpen = false
    // 右侧软件源侧栏
    private lateinit var mirrorPanel: View
    private lateinit var mirrorSectionHeader: View
    private lateinit var mirrorSectionBody: View
    private lateinit var mirrorSectionArrow: ImageView
    private var mirrorSectionExpanded = true
    private lateinit var mirrorDistro: TextView
    private lateinit var mirrorCurrent: TextView
    private lateinit var mirrorOptions: LinearLayout
    private lateinit var mirrorRestore: TextView
    private lateinit var mirrorHint: TextView
    private var mirrorOpen = false
    private var mirrorState: MirrorState? = null
    private var mirrorLoading = false
    private var mirrorBusy = false
    private var mirrorNotice = ""
    /** 是否手势导航：只在第一次拿到窗口 inset 时判定，隐藏导航栏后 inset 变 0 也不会误判。 */
    private var gestureNavMode: Boolean? = null
    private var liveSessions: List<AboxSession> = emptyList()
    private var sessionsLoading = false
    /** 当前会话的本地管道是否还活着：exit 之后不能再用 sessionNo 把号码画回会话条。 */
    private var currentAlive = false
    /** 正在被杀的会话号：abox 列表要等进程回收才更新，先本地过滤，避免 × 之后又冒回来。 */
    private val pendingKill = HashSet<Int>()
    private lateinit var keyRows: LinearLayout
    private var specialKeys: List<SpecialKey> = SpecialKeys.DEFAULT
    private val stickyViews = HashMap<String, MutableList<TextView>>()

    // Termux 同款粘键：点亮后下一个按键带修饰，发完自动熄灭
    private var ctrlDown = false
    private var altDown = false
    private var shiftDown = false

    // 特殊按键的按住状态：方向/翻页键到点连发，带第二 payload 的长按只发一次
    private var heldKey: SpecialKey? = null
    private var heldLongFired = false
    private val keyLongPress = Runnable {
        val k = heldKey ?: return@Runnable
        when {
            k.longPayload.isNotEmpty() -> {
                heldLongFired = true
                sendPayload(k.longPayload)
            }
            SpecialKeys.isRepeatable(k.payload) -> {
                heldLongFired = true
                pressKey(k)
                main.postDelayed(keyRepeat, KEY_REPEAT_MS)
            }
            // 粘键/普通文本没有长按行为：不标记，松手仍按普通点击处理
        }
    }
    private val keyRepeat = object : Runnable {
        override fun run() {
            val k = heldKey ?: return
            pressKey(k)
            main.postDelayed(this, KEY_REPEAT_MS)
        }
    }

    private val main = Handler(Looper.getMainLooper())
    private var pendingResize: Runnable? = null
    /** 上一次告诉容器的尺寸，用来吃掉重复的 layout 回调（键盘动画会连着报好几次）。 */
    private var lastSentSize = 0 to 0
    // 本页创建时用的主题；偏好被外部改掉后返回本页时整页重建换肤
    private var appliedTheme = ""
    // 本页创建时用的终端预设配色；设置页切了预设，返回本页时同样整页重建（会话会重连）
    private var appliedColorScheme = ""

    // 视频背景：TextureView 出画面、MediaPlayer 出帧，透明度只是 View.setAlpha
    private var videoView: TextureView? = null
    private var videoPlayer: MediaPlayer? = null
    /** 正在放的路径。只有它变了才重建播放器——调透明度不该让画面闪一下。 */
    private var playingPath: String? = null
    /**
     * TextureView 的 surface 是否「确定新鲜」。true 表示最近一次
     * onSurfaceTextureAvailable 之后没再被销毁；只有这时才允许直接绑播放器，
     * 防止 onResume 拿到切后台时残留的旧 surface。
     */
    private var videoSurfaceReady = false
    private var videoWidth = 0
    private var videoHeight = 0

    /** 背景尺寸的基准：终端区没被键盘压矮时的宽高，见 applyVideoLayout 的注释。 */
    private var videoHolderWidth = 0
    private var videoHolderHeight = 0

    /** TerminalRenderer 收的是像素；偏好按 sp 存，调用前换算。 */
    private fun fontPx(sp: Int): Int =
        (sp * resources.displayMetrics.scaledDensity).toInt()

    private val bridge = Bridge()

    /** PipeTerminalSession + TerminalView 的回调集合（一个对象同时实现两套接口）。 */
    inner class Bridge : TerminalSessionClient, TerminalViewClient {

        // ---- TerminalSessionClient ----
        override fun onTextChanged(changedSession: TerminalSession) {
            if (statusText.text == getString(R.string.connecting)) statusText.text = getString(R.string.connected)
            terminalView.onScreenUpdated()
        }

        override fun onTitleChanged(changedSession: TerminalSession) {
            if (changedSession !== session) return
            val t = changedSession.title ?: return
            titleText.text = if (localShell) {
                "${getString(R.string.local_shell_title)} · ${localModeLabel()} · $t"
            } else {
                "$instanceName · $t"
            }
        }

        override fun onSessionFinished(finishedSession: TerminalSession) {
            // 切会话时旧那条本地管道也会回调这里：它不代表当前会话断了，
            // 照旧写「已断开」会把刚连上的新会话标成掉的。
            if (finishedSession !== session) return
            currentAlive = false
            statusText.text = getString(R.string.disconnected)
            val imm = getSystemService(Context.INPUT_METHOD_SERVICE) as InputMethodManager
            imm.hideSoftInputFromWindow(terminalView.windowToken, 0)
            // 会话自己走掉了（exit / Ctrl+D）：从会话条上摘掉，别留个接不回去的号
            rebuildSessionBar()
            refreshSessions()
        }

        override fun onCopyTextToClipboard(session: TerminalSession, text: String) {
            val cm = getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
            cm.setPrimaryClip(ClipData.newPlainText("Abox", text))
        }

        override fun onPasteTextFromClipboard(session: TerminalSession) {
            pasteFromClipboard()
        }

        override fun onBell(session: TerminalSession) {
            when (prefs.bell) {
                // 响铃只是反馈，不能因为它把整个会话带走：缺 VIBRATE 或系统振动服务出问题时
                // vibrate() 会抛 SecurityException/其他异常，而这里是主线程上的消息回调。
                "vibrate" -> runCatching {
                    val v = getSystemService(android.os.Vibrator::class.java) ?: return@runCatching
                    // 强度档位 0-100 换算成振幅 1-255：0 档就是彻底关掉（什么都不震）。
                    val strength = prefs.bellVibration
                    if (strength <= 0) return@runCatching
                    // API 26+ 用 VibrationEffect（vibrate(ms) 在 API 31+ 已废弃，部分 ROM 静默）；
                    // API <26 没有振幅概念，退回旧接口，两者都只在系统允许振动时生效。
                    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                        val amp = 1 + (strength * 254) / 100
                        v.vibrate(android.os.VibrationEffect.createOneShot(60, amp))
                    } else {
                        v.vibrate(60)
                    }
                }
                // 声音档位直接播 App 内置的终端铃声（res/raw/terminal_bell.wav），
                // 不依赖系统默认通知铃声（部分 ROM 没设置，getDefaultUri 返回 null 就静默）。
                // 音量按设置档位 0-100 换算成 MediaPlayer 的左右声道比例。
                "sound" -> runCatching {
                    val ctx = this@TerminalActivity
                    val mp = android.media.MediaPlayer()
                    // 用 Notification usage 明确声道：终端响铃是提示，别被媒体音量带跑
                    mp.setAudioAttributes(
                        android.media.AudioAttributes.Builder()
                            .setUsage(android.media.AudioAttributes.USAGE_NOTIFICATION)
                            .build()
                    )
                    val vol = (prefs.bellVolume.coerceIn(0, 100) / 100f)
                    mp.setDataSource(ctx, android.net.Uri.parse("android.resource://" + ctx.packageName + "/" + R.raw.terminal_bell))
                    mp.setOnPreparedListener {
                        it.setVolume(vol, vol)
                        it.start()
                    }
                    mp.setOnCompletionListener { it.release() }
                    mp.prepareAsync()
                }
                // silent：什么都不做
            }
        }
        override fun onColorsChanged(session: TerminalSession) {}
        override fun onTerminalCursorStateChange(state: Boolean) {}
        override fun getTerminalCursorStyle(): Int = prefs.cursorStyle

        override fun logError(tag: String, message: String) {}
        override fun logWarn(tag: String, message: String) {}
        override fun logInfo(tag: String, message: String) {}
        override fun logDebug(tag: String, message: String) {}
        override fun logVerbose(tag: String, message: String) {}
        override fun logStackTraceWithMessage(tag: String, message: String, e: Exception) {}
        override fun logStackTrace(tag: String, e: Exception) {}

        // ---- TerminalViewClient ----
        // 阈值缩放：识别器把逐帧增量累积成 mScaleFactor 传进来，越过阈值才变一档字号并把累积复位（返回 1f）。
        // 两个方向按对数对称（1 / 1.1），否则往回缩要比放大捏得更远，手感一边轻一边重。
        // 累积器归零在 TerminalView 的手势结束处做——留着上一次的残值，下一次就会一碰就跳档。
        override fun onScale(scale: Float): Float {
            val step = when {
                scale > 1.1f -> 1
                scale < 1f / 1.1f -> -1
                else -> 0
            }
            if (step == 0) return scale
            val next = (prefs.fontSizeSp + step).coerceIn(TermPrefs.MIN_FONT, TermPrefs.MAX_FONT)
            if (next != prefs.fontSizeSp) {
                prefs.fontSizeSp = next
                terminalView.setTextSize(fontPx(next))
            }
            return 1.0f
        }

        override fun onSingleTapUp(e: MotionEvent) {
            // 有物理键盘 / 正在用 scrcpy、adb 或外接键盘输入时不再弹软键盘：
            // 软键盘只会挡住终端画面，而且此时根本用不上它。
            // 用户手动打开软键盘开关后 shouldSuppress 恒为 false，触摸终端任意处都能弹。
            if (ExternalKeyboard.shouldSuppress(this@TerminalActivity)) {
                ExternalKeyboard.hide(this@TerminalActivity)
                return
            }
            val imm = getSystemService(Context.INPUT_METHOD_SERVICE) as InputMethodManager
            terminalView.requestFocus()
            // 开关打开时用 SHOW_FORCED：绕过部分 ROM 对隐式弹出的限制，触摸即弹。
            val flags = if (prefs.softKeyboardEnabled) InputMethodManager.SHOW_FORCED
            else InputMethodManager.SHOW_IMPLICIT
            imm.showSoftInput(terminalView, flags)
        }

        override fun shouldBackButtonBeMappedToEscape() = false
        override fun shouldEnforceCharBasedInput() = false
        override fun shouldUseCtrlSpaceWorkaround() = false
        override fun isTerminalViewSelected() = terminalView.isFocused

        override fun copyModeChanged(copyMode: Boolean) {}

        override fun onKeyDown(keyCode: Int, e: KeyEvent, session: TerminalSession): Boolean {
            if (!hasSticky() || isModifierKey(keyCode)) return false
            // 外接键盘：粘键点亮时按一次就把修饰带上并熄灭，和屏上特殊按键保持一致
            terminalView.handleKeyCode(keyCode, modMask())
            clearSticky()
            return true
        }

        override fun onKeyUp(keyCode: Int, e: KeyEvent) = false

        override fun onLongPress(event: MotionEvent): Boolean {
            // 长按交给 TerminalView 自带的选择手柄，但选择模式下先落一笔粘贴入口
            return false
        }

        override fun readControlKey() = ctrlDown
        override fun readAltKey() = altDown
        override fun readShiftKey() = shiftDown
        override fun readFnKey() = false

        override fun onCodePoint(codePoint: Int, ctrlDownFromEvent: Boolean, session: TerminalSession): Boolean {
            if (!hasSticky()) return false
            // 粘键是「一次性的」：输入法来一个字符就把点亮状态清掉。
            // 注意 ctrlDownFromEvent 是 TerminalView 合并 readControlKey() 之后的结果，
            // 粘键点亮时它恒为 true，不能拿它判断「事件自带的 Ctrl」——
            // 否则 Ctrl 粘键永远不复位（信号照发，键面却一直亮着）。
            // 转换交给 TerminalView 自己：它有完整的 Ctrl/Alt/Shift 映射（Ctrl-2=NUL、Ctrl-8=DEL 等），
            // 这里只负责清粘键，return false 让 TerminalView 继续发修饰后的字符。
            clearSticky()
            return false
        }

        override fun onEmulatorSet() {
            terminalView.setTopRow(0)
            // attachSession 之前 mEmulator 还是 null，闪烁启动会被 TerminalView 直接跳过；
            // emulator 建立后才真正套得上，这里补一次（applyAppearance 在 onCreate 时
            // 已经跑过，但那时 emulator 还没建，光标闪烁开关就永远不生效）。
            applyCursorBlink()
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        prefs = TermPrefs(this)
        applyTheme()
        appliedTheme = prefs.theme
        appliedColorScheme = prefs.colorScheme
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_terminal)

        instanceName = intent.getStringExtra(EXTRA_NAME).orEmpty()
        localShell = intent.getBooleanExtra(EXTRA_LOCAL, false)
        // 没给明确会话号（-1）就回到这个实例上次用的那台；快捷方式与深链会给出明确的号
        sessionNo = intent.getIntExtra(EXTRA_SESSION, -1).let {
            if (it >= 0) it else prefs.lastSession(instanceName)
        }

        titleText = findViewById(R.id.term_title)
        statusText = findViewById(R.id.term_status)
        terminalView = findViewById(R.id.terminal_view)
        videoView = findViewById(R.id.background_video)
        // adjustResize 下软键盘会改终端区高度：TextureView 的尺寸必须跟着重算，否则画面当场走形。
        // 挂在父容器而不是 TextureView 上——它自己的尺寸正是我们要改的。
        (videoView?.parent as? View)?.addOnLayoutChangeListener { _, _, _, _, _, _, _, _, _ ->
            applyVideoLayout()
        }
        sessionStrip = findViewById(R.id.session_strip)
        drawer = findViewById(R.id.session_drawer)
        drawerPanel = findViewById(R.id.drawer_panel)
        // 大屏上抽屉放宽到 320dp：284dp 是手机比例，平板/折叠屏展开后显得太窄
        resources.displayMetrics.let { dm ->
            if (dm.widthPixels / dm.density >= 600f) {
                drawerPanel.layoutParams = drawerPanel.layoutParams.apply {
                    width = (320 * dm.density).toInt()
                }
            }
        }
        drawerInstance = findViewById(R.id.drawer_instance)
        drawerNew = findViewById(R.id.drawer_new)
        drawerPanel.padForCutoutAndSystemBars()
        mirrorPanel = findViewById(R.id.mirror_panel)
        mirrorSectionHeader = findViewById(R.id.mirror_section_header)
        mirrorSectionBody = findViewById(R.id.mirror_section_body)
        mirrorSectionArrow = findViewById(R.id.mirror_section_arrow)
        mirrorSectionHeader.setOnClickListener { setMirrorSectionExpanded(!mirrorSectionExpanded) }
        setMirrorSectionExpanded(mirrorSectionExpanded)
        mirrorDistro = findViewById(R.id.mirror_distro)
        mirrorCurrent = findViewById(R.id.mirror_current)
        mirrorOptions = findViewById(R.id.mirror_options)
        mirrorRestore = findViewById(R.id.mirror_restore)
        mirrorHint = findViewById(R.id.mirror_hint)
        mirrorPanel.padForCutoutAndSystemBars()
        applySystemBackShieldEnvironment()
        drawer.addDrawerListener(object : androidx.drawerlayout.widget.DrawerLayout.SimpleDrawerListener() {
            override fun onDrawerOpened(drawerView: View) {
                if (drawerView === mirrorPanel) {
                    mirrorOpen = true
                    if (localShell) showMirrorUnavailable() else refreshMirrors()
                } else {
                    drawerOpen = true
                    refreshSessions()
                }
            }

            override fun onDrawerClosed(drawerView: View) {
                if (drawerView === mirrorPanel) {
                    mirrorOpen = false
                } else {
                    drawerOpen = false
                }
            }
        })
        // Activity 因换肤 recreate 时 DrawerLayout 会把开合状态一起恢复，这里跟上
        drawerOpen = drawer.isDrawerOpen(drawerPanel)
        mirrorOpen = drawer.isDrawerOpen(mirrorPanel)
        // 返回手势排除要在布局完成后算高度（见 applyBackGestureShield 的说明）
        drawer.addOnLayoutChangeListener { _, _, _, _, _, _, _, _, _ ->
            applySystemBackShieldEnvironment()
            applyBackGestureShield()
        }
        drawerInstance.setOnClickListener { showInstances() }
        drawerNew.setOnClickListener {
            if (localShell) toggleLocalShell() else switchTo(nextFreeSession())
            setSessionDrawer(false)
        }
        findViewById<View>(R.id.btn_sessions).setOnClickListener { toggleSessionDrawer() }
        findViewById<View>(R.id.btn_mirror).setOnClickListener { toggleMirrorDrawer() }
        mirrorRestore.setOnClickListener { restoreMirror() }
        // 本地 shell 没有 Linux 发行版，软件源入口没意义
        if (localShell) {
            findViewById<View>(R.id.btn_mirror).visibility = View.GONE
        }
        // setTextSize 传 mRenderer==null 时默认用 MONOSPACE 字体；字体族随后由 applyAppearance 套用
        terminalView.setTerminalViewClient(bridge)
        applyAppearance()

        titleText.text = when {
            localShell -> getString(R.string.local_shell_title)
            else -> getString(R.string.session_title, instanceName, sessionNo)
        }
        findViewById<View>(R.id.term_header).padTopForStatusBars()
        keyRows = findViewById(R.id.key_rows)
        keyRows.padKeyBarForSystemBars()
        // 终端面恒为深色，状态栏图标不跟主题翻转
        window.setLightStatusBar(false)
        wireBack()
        action(R.id.btn_close, R.string.close) { finish() }
        action(R.id.btn_fit, R.string.fit) { syncWinsize(force = true) }
        action(R.id.btn_paste, R.string.paste) { pasteFromClipboard() }
        action(R.id.btn_reconnect, R.string.reconnect) { reconnect() }
        // 软键盘开关：状态从偏好恢复，点击可开/关，开启后触摸终端任意处即弹软键盘
        ExternalKeyboard.softKeyboardEnabled = prefs.softKeyboardEnabled
        findViewById<ImageButton>(R.id.btn_keyboard).setOnClickListener { toggleSoftKeyboard() }
        refreshSoftKeyboardButton()

        // 按键行按表生成（终端设置里可自定义），见 rebuildKeyRows
        rebuildKeyRows()
        // onCreate 时 keyRows 尚未 measure、width=0，等系统栏 inset 落到 padding 上后
        // 用真实可用宽度再排一次，横屏/平板才会按实际宽度铺开。
        keyRows.post { rebuildKeyRows() }

        terminalView.post {
            startSession()
            refreshSessions()
        }
    }

    /** 顶部图标动作：点击与长按提示共用同一份文案，图标才不会靠猜。 */
    private fun action(id: Int, label: Int, onClick: () -> Unit) {
        val v = findViewById<ImageButton>(id)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) v.tooltipText = getString(label)
        v.setOnClickListener { onClick() }
    }

    /**
     * 软键盘开关：开→无视外接键盘抑制、立即弹软键盘，触摸终端任意处也能弹；
     * 关→恢复自动抑制（adb / 物理键盘时不弹）。状态写偏好，跨会话与重启保留。
     */
    private fun toggleSoftKeyboard() {
        val on = !prefs.softKeyboardEnabled
        prefs.softKeyboardEnabled = on
        ExternalKeyboard.softKeyboardEnabled = on
        refreshSoftKeyboardButton()
        ExternalKeyboard.apply(this)
        val imm = getSystemService(Context.INPUT_METHOD_SERVICE) as InputMethodManager
        if (on) {
            terminalView.requestFocus()
            // SHOW_FORCED：绕过 FLAG_ALT_FOCUSABLE_IM 与「隐式弹出」限制，点开关就能看到软键盘
            imm.showSoftInput(terminalView, InputMethodManager.SHOW_FORCED)
        } else {
            imm.hideSoftInputFromWindow(terminalView.windowToken, 0)
        }
    }

    /** 开关高亮与无障碍提示跟随当前软键盘开关状态。 */
    private fun refreshSoftKeyboardButton() {
        val btn = findViewById<ImageButton>(R.id.btn_keyboard)
        val on = prefs.softKeyboardEnabled
        btn.isSelected = on
        val label = getString(if (on) R.string.soft_keyboard_on else R.string.soft_keyboard_off)
        btn.contentDescription = label
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) btn.tooltipText = label
    }

    /** 套用字号、字体族、背景图与光标闪烁。 */
    private fun applyAppearance() {
        terminalView.setTextSize(fontPx(prefs.fontSizeSp))
        terminalView.setTypeface(prefs.typeface)
        // 预设背景色落到「视频 + TerminalView」的父容器（FrameLayout）上：
        // TerminalView 必须保持透明，视频壁纸才能从底下透上来；终端默认底色本来
        // 就在根布局上，预设颜色盖过它即可。不能设到 TerminalView 自己身上——
        // 不透明的背景会把垫在它下面的视频 TextureView 整块遮住（视频壁纸消失）。
        (videoView?.parent as? View)?.setBackgroundColor(TermPresets.backgroundArgb(prefs.colorScheme))
        // 解码结果按「路径+修改时间」缓存，只有第一次（或换图）真的解，onResume 重复调不花钱
        terminalView.setTerminalBackground(prefs.backgroundBitmap, prefs.backgroundAlpha)
        applyVideoBackground()
        terminalView.updateSize()
        applyCursorBlink()
    }

    private fun applyCursorBlink() {
        val rate = if (prefs.cursorBlink) TermPrefs.CURSOR_BLINK_RATE_MS else 0
        terminalView.setTerminalCursorBlinkerRate(rate)
        terminalView.setTerminalCursorBlinkerState(prefs.cursorBlink, true)
    }

    override fun onResume() {
        super.onResume()
        // 主题存在共享偏好里，宿主侧改过回到本页就整页重建换肤（会话会重连接回主会话）
        if (prefs.theme != appliedTheme || prefs.colorScheme != appliedColorScheme) {
            recreate()
            return
        }
        // 从后台回来时窗口可能被系统恢复了导航栏：再压一次，保证边缘滑动仍归抽屉
        applySystemBackShieldEnvironment()
        // 外观（字号/字体/光标/背景）是视图属性，跟会话状态无关，必须无条件重套：
        // 切后台期间会话可能被系统回收或仍在重连（emulator 为 null），
        // 若像旧代码那样等会话就绪才套，静态壁纸会一直被跳过，终端就剩纯黑底。
        // 视频的 surface 重建与重绑由 applyVideoBackground 内部的 listener 负责。
        applyAppearance()
        refreshSessions()
        // 设置页可能改了按键表，两边只共用偏好、没有回调
        rebuildKeyRows()
        // 接入物理键盘 / scrcpy 时系统可能已把软键盘弹起，回到终端就按窗口状态收掉
        ExternalKeyboard.softKeyboardEnabled = prefs.softKeyboardEnabled
        refreshSoftKeyboardButton()
        ExternalKeyboard.apply(this)
    }

    override fun onConfigurationChanged(newConfig: Configuration) {
        super.onConfigurationChanged(newConfig)
        // 热插拔 OTG / 蓝牙 / scrcpy UHID 键盘时 configChanges 走这里
        ExternalKeyboard.apply(this)
        // 竖屏↔横屏 / 折叠屏展开时按键栏要按新宽度重排；等布局量完再排一次
        rebuildKeyRows()
        keyRows.post { rebuildKeyRows() }
    }

    /**
     * 音量键：默认当功能键用——音量上键开关左侧会话侧边栏，音量下键开关右侧工具侧边栏，
     * 整段吞掉避免同时触发系统音量；终端设置里切到「还原音量调节」后放行给系统。
     */
    override fun dispatchKeyEvent(event: KeyEvent): Boolean {
        val code = event.keyCode
        // 真实键盘 / scrcpy / adb 注入的按键：记下时间并收掉已弹出的软键盘。
        // 判定细节见 ExternalKeyboard.onKeyEvent（软键盘打字走 InputConnection，不经过这里）。
        if (ExternalKeyboard.onKeyEvent(event)) {
            ExternalKeyboard.apply(this)
        }
        if (prefs.volumeKeys == TermPrefs.VOLUME_FUNCTION &&
            (code == KeyEvent.KEYCODE_VOLUME_UP || code == KeyEvent.KEYCODE_VOLUME_DOWN)
        ) {
            if (event.action == KeyEvent.ACTION_DOWN && event.repeatCount == 0) {
                if (code == KeyEvent.KEYCODE_VOLUME_UP) toggleSessionDrawer() else toggleMirrorDrawer()
            }
            return true
        }
        return super.dispatchKeyEvent(event)
    }

    private fun toggleSessionDrawer() = setSessionDrawer(!drawerOpen)

    /** 侧边栏展开/收起交给 DrawerLayout；展开时刷新一次列表。 */
    private fun setSessionDrawer(open: Boolean) {
        if (open == drawerOpen) return
        drawerOpen = open
        if (open) {
            rebuildSessionBar()
            refreshSessions()
            drawer.openDrawer(drawerPanel)
        } else {
            drawer.closeDrawer(drawerPanel)
        }
    }

    // ==================== 右侧软件源侧栏 ====================

    private fun toggleMirrorDrawer() {
        if (mirrorOpen) {
            drawer.closeDrawer(mirrorPanel)
            return
        }
        if (drawerOpen) drawer.closeDrawer(drawerPanel)
        mirrorNotice = ""
        drawer.openDrawer(mirrorPanel)
        if (localShell) {
            showMirrorUnavailable()
            return
        }
        refreshMirrors()
    }

    /** 本地 shell 里没有容器可换源：直接把「不可用」写在面板上。 */
    private fun showMirrorUnavailable() {
        mirrorDistro.text = ""
        mirrorCurrent.text = ""
        mirrorOptions.removeAllViews()
        mirrorHint.text = getString(R.string.mirrors_unavailable)
        mirrorRestore.isEnabled = false
        mirrorRestore.alpha = 0.4f
    }

    /** 右侧边栏的分组折叠：每个功能一块「组头 + 组体」，以后加新功能照同一结构往下排。 */
    private fun setMirrorSectionExpanded(expanded: Boolean) {
        mirrorSectionExpanded = expanded
        mirrorSectionBody.visibility = if (expanded) View.VISIBLE else View.GONE
        mirrorSectionArrow.animate()
            .rotation(if (expanded) 180f else 0f)
            .setDuration(160)
            .start()
    }

    private fun dp(v: Int): Int = (v * resources.displayMetrics.density).toInt()

    private fun selectableItemBackground(): android.graphics.drawable.Drawable? {
        val tv = android.util.TypedValue()
        theme.resolveAttribute(android.R.attr.selectableItemBackground, tv, true)
        return if (tv.resourceId != 0) getDrawable(tv.resourceId) else null
    }

    /** 检测容器里的发行版、包管理器与当前软件源；阻塞调用放后台线程。 */
    private fun refreshMirrors() {
        if (mirrorLoading || mirrorBusy || instanceName.isBlank() || localShell) return
        mirrorLoading = true
        mirrorNotice = ""
        mirrorDistro.text = getString(R.string.mirrors_detecting)
        mirrorCurrent.text = ""
        mirrorOptions.removeAllViews()
        mirrorRestore.alpha = 0.4f
        mirrorRestore.isEnabled = false
        mirrorHint.text = getString(R.string.mirrors_hint)
        val name = instanceName
        Thread {
            val st = runCatching { MirrorManager.detect(name) }.getOrNull()
            main.post {
                mirrorLoading = false
                if (name != instanceName) return@post
                mirrorState = st
                renderMirrors(st)
            }
        }.start()
    }

    private fun renderMirrors(st: MirrorState?) {
        mirrorOptions.removeAllViews()
        if (st == null) {
            mirrorDistro.text = ""
            mirrorCurrent.text = ""
            mirrorHint.text = getString(R.string.mirrors_unavailable)
            mirrorRestore.alpha = 0.4f
            mirrorRestore.isEnabled = false
            return
        }
        val mgr = st.family.label
        mirrorDistro.text = if (st.distro.isNotBlank() || mgr.isNotBlank()) {
            getString(R.string.mirrors_distro_line, st.distro.ifBlank { "Linux" }, mgr.ifBlank { "?" })
        } else ""
        val currentLabel = MirrorManager.optionsFor(st.family, st.id)
            .firstOrNull { it.id == st.currentId }?.label ?: getString(R.string.mirrors_default)
        mirrorCurrent.text = getString(R.string.mirrors_current, currentLabel)

        val options = MirrorManager.optionsFor(st.family, st.id)
        for (opt in options) {
            val selected = opt.id == st.currentId
            val row = TextView(this).apply {
                text = if (selected) getString(R.string.mirrors_selected, opt.label) else opt.label
                textSize = 15f
                setTextColor(getColor(if (selected) R.color.term_action_fg else R.color.key_fg))
                setPadding(dp(16), dp(14), dp(16), dp(14))
                background = selectableItemBackground()
                isClickable = true
                isFocusable = true
                setOnClickListener { applyMirror(opt) }
            }
            mirrorOptions.addView(row)
        }
        mirrorHint.text = when {
            mirrorNotice.isNotEmpty() -> mirrorNotice
            !st.supported -> getString(
                R.string.mirrors_unsupported,
                st.error.ifBlank { "unsupported" },
            )
            st.error.isNotEmpty() -> getString(R.string.mirrors_unsupported, st.error)
            options.isEmpty() -> getString(R.string.mirrors_none)
            else -> getString(R.string.mirrors_hint)
        }
        val restoreOn = st.restoreAvailable && !mirrorBusy
        mirrorRestore.isEnabled = restoreOn
        mirrorRestore.isClickable = restoreOn
        mirrorRestore.alpha = if (restoreOn) 1f else 0.4f
    }

    private fun applyMirror(opt: MirrorOption) {
        val st = mirrorState ?: return
        if (mirrorBusy || mirrorLoading || !st.supported) return
        mirrorBusy = true
        mirrorNotice = ""
        mirrorHint.text = getString(R.string.mirrors_switching, opt.label)
        mirrorRestore.isEnabled = false
        mirrorRestore.alpha = 0.4f
        val name = instanceName
        Thread {
            val (ok, msg) = runCatching { MirrorManager.apply(name, st, opt) }
                .getOrElse { false to (it.message ?: "") }
            val next = if (ok) runCatching { MirrorManager.detect(name) }.getOrNull() else null
            main.post {
                mirrorBusy = false
                if (name != instanceName) return@post
                if (!ok) {
                    mirrorNotice = msg
                    renderMirrors(st)
                    return@post
                }
                mirrorNotice = getString(R.string.mirrors_switched, opt.label)
                toast(mirrorNotice)
                if (next != null) {
                    mirrorState = next
                    renderMirrors(next)
                } else {
                    refreshMirrors()
                }
            }
        }.start()
    }

    private fun restoreMirror() {
        val st = mirrorState ?: return
        if (mirrorBusy || mirrorLoading || !st.restoreAvailable) return
        mirrorBusy = true
        mirrorNotice = ""
        mirrorHint.text = getString(R.string.mirrors_restoring)
        mirrorRestore.isEnabled = false
        mirrorRestore.alpha = 0.4f
        val name = instanceName
        Thread {
            val (ok, msg) = runCatching { MirrorManager.restore(name) }
                .getOrElse { false to (it.message ?: "") }
            val next = if (ok) runCatching { MirrorManager.detect(name) }.getOrNull() else null
            main.post {
                mirrorBusy = false
                if (name != instanceName) return@post
                if (!ok) {
                    mirrorNotice = msg
                    renderMirrors(st)
                    return@post
                }
                mirrorNotice = getString(R.string.mirrors_restored)
                toast(mirrorNotice)
                if (next != null) {
                    mirrorState = next
                    renderMirrors(next)
                } else {
                    refreshMirrors()
                }
            }
        }.start()
    }

    /**
     * 让整条左边缘都能用来拉抽屉，而不是被系统返回手势抢走。
     *
     * Android 对每侧手势排除区默认只认最下方 200dp；平台留的例外是：导航栏以
     * IMMERSIVE_STICKY 方式常驻隐藏时不受这个上限。所以只在「手势导航」模式下把
     * 导航栏藏起来（上滑仍可唤出转场条），三键导航没有边缘冲突，保持原样。
     */
    private fun applySystemBackShieldEnvironment() {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q) return
        val gestureNav = gestureNavMode ?: run {
            val insets = ViewCompat.getRootWindowInsets(window.decorView) ?: return
            val gestures = insets.getInsets(WindowInsetsCompat.Type.systemGestures())
            val detected = gestures.left > 0 || gestures.right > 0
            gestureNavMode = detected
            detected
        }
        if (!gestureNav) return
        val controller = WindowCompat.getInsetsController(window, window.decorView)
        controller.systemBarsBehavior =
            WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
        controller.hide(WindowInsetsCompat.Type.navigationBars())
    }

    /**
     * 从左边缘排除系统返回手势，让「边缘内滑」优先开抽屉。
     *
     * 配合 [applySystemBackShieldEnvironment]：手势导航下导航栏常驻隐藏，整条左边缘
     * 的排除才能生效（否则系统只认最下方 200dp）。三键导航不走这条路，返回键照常。
     */
    private fun applyBackGestureShield() {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q) return
        val h = drawer.height
        if (h <= 0) return
        val edge = (24 * resources.displayMetrics.density).toInt()
        drawer.systemGestureExclusionRects =
            listOf(android.graphics.Rect(0, 0, edge, h))
    }

    private enum class Sticky { CTRL, ALT, SHIFT }

    private fun hasSticky() = ctrlDown || altDown || shiftDown

    /** 粘键自身与锁定键不能吃粘键修饰，否则本来要点 Ctrl 反而发了个怪字符。 */
    private fun isModifierKey(code: Int): Boolean = when (code) {
        KeyEvent.KEYCODE_SHIFT_LEFT, KeyEvent.KEYCODE_SHIFT_RIGHT,
        KeyEvent.KEYCODE_CTRL_LEFT, KeyEvent.KEYCODE_CTRL_RIGHT,
        KeyEvent.KEYCODE_ALT_LEFT, KeyEvent.KEYCODE_ALT_RIGHT,
        KeyEvent.KEYCODE_META_LEFT, KeyEvent.KEYCODE_META_RIGHT,
        KeyEvent.KEYCODE_CAPS_LOCK, KeyEvent.KEYCODE_NUM_LOCK -> true
        else -> false
    }

    private fun clearSticky() {
        ctrlDown = false
        altDown = false
        shiftDown = false
        refreshSticky()
    }

    private fun toggleSticky(which: Sticky) {
        when (which) {
            Sticky.CTRL -> ctrlDown = !ctrlDown
            Sticky.ALT -> altDown = !altDown
            Sticky.SHIFT -> shiftDown = !shiftDown
        }
        refreshSticky()
    }

    /** 粘键点亮状态写回所有 @ctrl/@alt/@shift 键面（同一颗可能只有一份）。 */
    private fun refreshSticky() {
        for ((payload, views) in stickyViews) {
            val on = when (payload) {
                "@ctrl" -> ctrlDown
                "@alt" -> altDown
                else -> shiftDown
            }
            for (v in views) v.isSelected = on
        }
    }

    private fun modMask(): Int =
        (if (shiftDown) KeyHandler.KEYMOD_SHIFT else 0) or
            (if (ctrlDown) KeyHandler.KEYMOD_CTRL else 0) or
            (if (altDown) KeyHandler.KEYMOD_ALT else 0)

    /**
     * 按键行按表重建，随屏幕宽度自适应（竖屏手机 / 横屏手机 / 平板）：
     *
     * 先按「每颗键理想宽度 68dp」定行数，再把总键数均匀分到各行，避免 9+5 这种参差行：
     *  - 窄屏手机（~360dp）：14 颗分 2 行、每行 7 颗，保持经典两行七键；
     *  - 横屏手机 / 平板：横向空间够，14 颗排成一行，省下竖屏高度；
     *  - 超大屏平板：每行按 96dp 上限居中，不会把键拉到横跨整块屏。
     *
     * 屏幕旋转会走 [onConfigurationChanged] 重建；设置页改完没有回调通道，
     * 两边只共用 SharedPreferences，所以 onResume 也重跑一次。
     */
    private fun rebuildKeyRows() {
        cancelKeyHold()
        specialKeys = SpecialKeys.decode(prefs.specialKeys)
        keyRows.removeAllViews()
        stickyViews.clear()

        val total = specialKeys.size
        if (total == 0) return
        val dm = resources.displayMetrics
        // 按键栏的实际可用宽度（已含系统栏/挖孔的左右 padding）。
        // 首次 onCreate 时 measure 还没跑，width=0，退回屏幕宽减左右 padding。
        val usablePx = (keyRows.width.takeIf { it > 0 } ?: dm.widthPixels) -
            keyRows.paddingLeft - keyRows.paddingRight
        val usableDp = (usablePx / dm.density).coerceAtLeast(1f)
        val idealKeyDp = 68f
        val maxKeyDp = 96f
        // 每行目标颗数：让每颗键尽量接近 idealKeyDp，竖屏至少 7 颗（经典两行七键），
        // 至多放全部键（横屏/平板一行铺开）。
        val perRow = maxOf(
            minOf(SpecialKeys.PER_ROW, total),
            minOf(total, (usableDp / idealKeyDp).toInt().coerceAtLeast(1)),
        )
        val rows = (total + perRow - 1) / perRow
        // 均匀分配：前 remainder 行每行多一颗，其余行少一颗，避免 9+5 这种参差行。
        val base = total / rows
        val remainder = total % rows
        val maxCols = base + if (remainder > 0) 1 else 0
        // 行宽：填满可用宽度，但每颗键不超过 maxKeyDp（超大屏居中、不过度拉伸）。
        val rowWidth = usablePx.coerceAtMost((maxCols * maxKeyDp * dm.density).toInt()).coerceAtLeast(1)

        var idx = 0
        for (r in 0 until rows) {
            val count = base + if (r < remainder) 1 else 0
            val row = LinearLayout(this).apply {
                orientation = LinearLayout.HORIZONTAL
                layoutParams = LinearLayout.LayoutParams(
                    rowWidth,
                    LinearLayout.LayoutParams.WRAP_CONTENT,
                )
            }
            keyRows.addView(row)
            for (j in 0 until count) {
                val k = specialKeys[idx++]
                val key = TextView(this, null, 0, R.style.ExtraKey).apply {
                    text = k.label
                    contentDescription = k.label
                    layoutParams = LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f)
                    // 无障碍点击走这里；物理触控由下面的 OnTouchListener 接管（长按要连发）
                    setOnClickListener {
                        keyHaptic(it)
                        pressKey(k)
                    }
                    setOnTouchListener { v, e ->
                        when (e.actionMasked) {
                            MotionEvent.ACTION_DOWN -> {
                                keyHaptic(v)
                                beginKeyHold(k, v)
                                true
                            }
                            MotionEvent.ACTION_UP -> {
                                v.isPressed = false
                                finishKeyHold(k)
                                true
                            }
                            MotionEvent.ACTION_CANCEL -> {
                                v.isPressed = false
                                cancelKeyHold()
                                true
                            }
                            else -> false
                        }
                    }
                }
                if (k.payload in SpecialKeys.STICKY) {
                    stickyViews.getOrPut(k.payload) { ArrayList() }.add(key)
                }
                row.addView(key)
            }
        }
        refreshSticky()
    }

    /** 按键触感：档位来自终端设置，系统触感关了则整体无效。 */
    private fun keyHaptic(v: android.view.View) {
        prefs.keyHapticConstant()?.let { v.performHapticFeedback(it) }
    }

    /** 按下特殊按键：到长按阈值后连发，或发第二 payload；松手前不发普通点击。 */
    private fun beginKeyHold(k: SpecialKey, v: View) {
        cancelKeyHold()
        heldKey = k
        heldLongFired = false
        v.isPressed = true
        main.postDelayed(keyLongPress, ViewConfiguration.getLongPressTimeout().toLong())
    }

    /** 松手：没有触发长按行为才按普通点击发一次；粘键的开关也在这里。 */
    private fun finishKeyHold(k: SpecialKey) {
        // 多指同时按两颗键时后按的那颗接管了按住状态，前一颗的抬手不再单独触发
        if (heldKey !== k) return
        val longFired = heldLongFired
        cancelKeyHold()
        if (!longFired) pressKey(k)
    }

    private fun cancelKeyHold() {
        main.removeCallbacks(keyLongPress)
        main.removeCallbacks(keyRepeat)
        heldKey = null
        heldLongFired = false
    }

    /**
     * 三种 payload 分流：粘键开关、功能键（走 handleKeyCode，跟着 cursor-app 模式与粘键修饰走）、
     * 其余当文本写进管道。
     */
    private fun pressKey(k: SpecialKey) {
        when {
            k.payload == "@ctrl" -> toggleSticky(Sticky.CTRL)
            k.payload == "@alt" -> toggleSticky(Sticky.ALT)
            k.payload == "@shift" -> toggleSticky(Sticky.SHIFT)
            SpecialKeys.FUNCTIONS.containsKey(k.payload) ->
                dispatchKey(SpecialKeys.FUNCTIONS.getValue(k.payload))
            else -> sendPayload(k.payload)
        }
    }

    private fun sendPayload(payload: String) {
        val raw = SpecialKeys.expand(payload)
        if (raw.isEmpty()) return
        if (!hasSticky()) {
            writeString(raw)
            return
        }
        // 粘键是「一次性的」：带上修饰发完就熄灭，不用再点它一次
        writeString(applyStickyTo(raw))
        clearSticky()
    }

    /** 把点亮的粘键套到特殊按键的文本 payload 上（单字符才谈得上修饰）。 */
    private fun applyStickyTo(text: String): String {
        if (text.length != 1) return text
        var c = text[0]
        if (shiftDown && c in 'a'..'z') c = c.uppercaseChar()
        if (ctrlDown) {
            c = when {
                c in 'a'..'z' -> (c.code - 96).toChar()   // a -> 0x01
                c in '@'..'_' -> (c.code - 64).toChar()   // @ -> 0x00, [ -> ESC
                c == '?' -> 0x7f.toChar()
                else -> c
            }
        }
        val out = c.toString()
        return if (altDown) "\u001b" + out else out
    }

    /** 把功能键连同当前粘键修饰交给 TerminalView，发完熄灭粘键（Termux 行为）。 */
    private fun dispatchKey(keyCode: Int) {
        val s = session ?: return
        if (s.emulator == null) return
        terminalView.handleKeyCode(keyCode, modMask())
        if (hasSticky()) clearSticky()
    }

    private fun applyTheme() {
        when (prefs.theme) {
            "light" -> setTheme(R.style.Theme_AboxTerminal_Embedded_Light)
            "dark" -> setTheme(R.style.Theme_AboxTerminal_Embedded)
            else -> setTheme(R.style.Theme_AboxTerminal_Embedded_DayNight)
        }
    }

    private fun startSession() {
        if (localShell) {
            startLocalShell()
            return
        }
        val su = AboxEnv.resolveSu()
        if (su == null) {
            statusText.text = getString(R.string.no_root)
            return
        }
        statusText.text = getString(R.string.connecting)
        val size = terminalView.preferredWindowSize()
        val cmd = AboxEnv.shellCommandFor(instanceName, sessionNo, cols = size[0], rows = size[1])
        if (cmd == null) {
            statusText.text = getString(R.string.no_abox)
            return
        }
        val argv = arrayOf(su, "-c", cmd)
        val env = HashMap<String, String>()
        env["TERM"] = "xterm-256color"
        env["LANG"] = "C.UTF-8"
        val s = PipeTerminalSession(
            argv, env, prefs.scrollback, bridge,
            { main.post { /* 退出提示走 onSessionFinished，这里只留扩展位 */ } },
            { _, _ -> syncWinsize(force = false) },
        )
        // 预设配色（或内置默认色板）在会话初始化（写色板）之前喂进去，起的就是带色终端。
        // 预设生效时整套色板（含默认前景）都由预设决定；只有没选预设时才叠加自定义字体颜色，
        // 否则自定义前景色会把预设前景盖掉（预设主题就只剩背景色在变）。
        s.setCustomScheme(TermPresets.propsOf(prefs.colorScheme) ?: TermPresets.defaultProps())
        if (prefs.colorScheme.isEmpty()) {
            s.setCustomForeground(prefs.foregroundColor)
        }
        session = s
        currentAlive = true
        lastSentSize = size[0] to size[1]
        terminalView.attachSession(s)
        terminalView.requestFocus()
        if (ExternalKeyboard.shouldSuppress(this)) ExternalKeyboard.hide(this)
    }

    /**
     * 本地 shell（不接容器会话，纯 App 功能）：
     * - 没有 root → 普通 shell（/system/bin/sh，直接跑，不需要 su）
     * - 有 root → 默认 root shell（su），侧边栏里可切回普通 shell
     *
     * 用 TerminalSession（JNI 真 PTY）而不是 PipeTerminalSession 裸管道：
     * App 自己开一对 PTY，slave 给 shell、master 交给终端模拟器。这样无论 root 还是
     * 普通用户 shell 都判定为交互终端，提示符、输入回显、Ctrl-C、\r\n 全都有；
     * 也不依赖 abox 二进制或 /dev/ptmx 的 root 权限。
     */
    private fun startLocalShell() {
        val su = AboxEnv.resolveSu()
        localSuAvailable = su != null
        if (!localRootDecided) {
            localRoot = su != null // 有 root 默认进 root shell
            localRootDecided = true
        }
        // 选了 root 但探测不到 su（授权被收回之类）：退回普通 shell，别让终端空着
        if (localRoot && su == null) localRoot = false
        val shellPath = if (localRoot && su != null) su else "/system/bin/sh"
        val shellArgs = if (localRoot && su != null) emptyArray() else arrayOf("-l")
        updateLocalTitle()
        statusText.text = getString(R.string.connecting)
        // TerminalSession 把 env 原样交给子进程，不带默认环境；补全终端与 PATH。
        val env = arrayOf(
            "TERM=xterm-256color",
            "LANG=C.UTF-8",
            "PATH=/system/bin:/system/xbin:/data/adb/ap/bin:/data/adb/ksu/bin:/debug_ramdisk:/sbin:/data/local/abox/bin",
            "HOME=/data/local/tmp",
        )
        val s = TerminalSession(
            shellPath, null, shellArgs, env, prefs.scrollback, bridge,
        )
        s.setCustomScheme(TermPresets.propsOf(prefs.colorScheme) ?: TermPresets.defaultProps())
        if (prefs.colorScheme.isEmpty()) {
            s.setCustomForeground(prefs.foregroundColor)
        }
        session = s
        currentAlive = true
        terminalView.attachSession(s)
        terminalView.requestFocus()
        if (ExternalKeyboard.shouldSuppress(this)) ExternalKeyboard.hide(this)
        rebuildSessionBar()
    }

    private fun localModeLabel(): String =
        getString(if (localRoot) R.string.local_shell_root else R.string.local_shell_user)

    private fun updateLocalTitle() {
        titleText.text = "${getString(R.string.local_shell_title)} · ${localModeLabel()}"
    }

    /** 本地 shell：在 root 与普通 shell 之间来回切；没有 su 只能留在普通 shell。 */
    private fun toggleLocalShell() {
        if (!localShell) return
        if (!localRoot && !localSuAvailable) {
            toast(getString(R.string.local_shell_no_root))
            return
        }
        localRoot = !localRoot
        session?.finishIfRunning()
        session = null
        currentAlive = false
        startLocalShell()
        refreshSessions()
    }

    private fun reconnect() {
        session?.finishIfRunning()
        session = null
        // attachSession 对同一实例直接短路，重新起一个更省事：重建 Activity
        recreate()
    }

    /**
     * 切到某个会话号：本地这条管道换掉，容器里的会话继续跑。
     * 终端只是会话的投影——切走不该打断正在跑的东西。
     */
    private fun switchTo(no: Int) {
        if (no == sessionNo && session?.isRunning == true) return
        sessionNo = no
        prefs.setLastSession(instanceName, no)
        titleText.text = getString(R.string.session_title, instanceName, sessionNo)
        session?.finishIfRunning()
        session = null
        currentAlive = false
        startSession()
        refreshSessions()
    }

    /** 下一个没被占用的会话号；拿不到列表时退化成当前号 +1。 */
    private fun nextFreeSession(): Int {
        // 待杀的号也不能复用：abox 那边可能还没回收完，抢同一个号会撞上正在走的会话
        val used = liveSessions.map { it.id }.toSet() + pendingKill
        var n = sessionNo + 1
        while (n in used) n++
        return n
    }

    /** 拉一次会话列表。su 调用是阻塞的，放线程里做，回来只重排会话条。 */
    private fun refreshSessions() {
        // 本地 shell 不接容器，也没有会话列表可拉
        if (localShell) return
        if (sessionsLoading) return
        sessionsLoading = true
        Thread {
            val list = runCatching { AboxEnv.sessions(instanceName) }.getOrNull()
            main.post {
                sessionsLoading = false
                // 拿不到（旧版 abox、su 被拒）就保留上一次的样子，别让会话条闪成空
                if (list != null) {
                    liveSessions = list
                    // 列表里已经没有的待杀号可以忘掉了；还在的继续过滤，等 abox 回收完
                    pendingKill.removeAll { id -> list.none { it.id == id } }
                }
                rebuildSessionBar()
            }
        }.start()
    }

    /**
     * 会话侧边栏（原来顶部横向会话条）。实例名在最上面，点它切容器；
     * 下面是活着的会话：整行点＝切过去，×＝直接结束；底部固定一个「＋」新建。
     */
    private fun rebuildSessionBar() {
        sessionStrip.removeAllViews()
        if (localShell) {
            // 本地 shell 没有会话概念：抽屉里只留模式显示与 root/普通切换
            drawerInstance.text =
                "${getString(R.string.local_shell_title)} · ${localModeLabel()} ▾"
            drawerNew.visibility = if (localSuAvailable) View.VISIBLE else View.GONE
            drawerNew.text = getString(
                if (localRoot) R.string.local_shell_switch_user
                else R.string.local_shell_switch_root
            )
            return
        }
        drawerNew.visibility = View.VISIBLE
        drawerInstance.text = "$instanceName ▾"
        drawerNew.text = getString(R.string.sessions_new)
        for (id in (liveSessions.map { it.id }.filter { it !in pendingKill } +
            listOfNotNull(sessionNo.takeIf { currentAlive })).distinct().sorted()) {
            val row = layoutInflater.inflate(R.layout.item_session_row, sessionStrip, false) as LinearLayout
            row.findViewById<TextView>(R.id.row_no).text = getString(R.string.session_chip, id)
            row.contentDescription = getString(R.string.session_chip, id)
            row.isSelected = id == sessionNo
            row.setOnClickListener {
                switchTo(id)
                setSessionDrawer(false)
            }
            val kill = row.findViewById<TextView>(R.id.row_kill)
            kill.contentDescription = getString(R.string.session_kill_desc, id)
            kill.setOnClickListener { killSession(id) }
            sessionStrip.addView(row)
        }
    }

    /** 连别的容器：只列运行中的，已停止的连不上就别占位置。 */
    private fun showInstances() {
        if (localShell) {
            toggleLocalShell()
            return
        }
        Thread {
            val names = runCatching { AboxEnv.runningInstances() }.getOrNull()
            main.post {
                val items = names?.toTypedArray()
                when {
                    // 侧边栏开着会盖住底部状态行，这两条提示改用 Toast，否则点了像没反应
                    items == null -> toast(getString(R.string.sessions_unavailable))
                    items.size <= 1 -> toast(getString(R.string.sessions_only_one))
                    else -> AlertDialog.Builder(this)
                        .setTitle(R.string.pick_instance)
                        .setSingleChoiceItems(items, items.indexOf(instanceName)) { d, which ->
                            d.dismiss()
                            connectTo(items[which])
                            setSessionDrawer(false)
                        }
                        .setNegativeButton(R.string.cancel, null)
                        .show()
                }
            }
        }.start()
    }

    /** 换实例：本地管道重建，接到那个实例上次用的会话号上。 */
    private fun connectTo(name: String) {
        if (name == instanceName) return
        instanceName = name
        sessionNo = prefs.lastSession(name)
        liveSessions = emptyList()
        titleText.text = getString(R.string.session_title, instanceName, sessionNo)
        session?.finishIfRunning()
        session = null
        currentAlive = false
        pendingKill.clear()
        mirrorState = null
        mirrorNotice = ""
        if (mirrorOpen) refreshMirrors()
        startSession()
        refreshSessions()
    }

    private fun toast(msg: String) {
        Toast.makeText(this, msg, Toast.LENGTH_SHORT).show()
    }

    private fun killSession(id: Int) {
        // 已经退出（本地管道已结束）的当前会话没有可杀的远端进程：× 只负责把它
        // 从条上摘掉，绝不能「杀掉当前 → 自动开新号」——否则每点一次 × 就多一个会话。
        if (id == sessionNo && !currentAlive) {
            rebuildSessionBar()
            refreshSessions()
            return
        }
        if (id in pendingKill) return
        val cmd = AboxEnv.killCommandFor(instanceName, id)
        if (cmd == null) {
            statusText.text = getString(R.string.no_abox)
            return
        }
        pendingKill.add(id)
        // 立刻从条上摘掉：abox 要等进程回收后才从列表里消失，晚这一拍就会「点掉又冒回来」
        rebuildSessionBar()
        Thread {
            val r = runCatching { AboxEnv.runSuShell(cmd) }.getOrNull()
            main.post {
                if (r == null || r.second != 0) {
                    pendingKill.remove(id)
                    val why = r?.first?.trim()?.lines()?.lastOrNull { it.isNotBlank() }
                    val msg = why ?: getString(R.string.kill_failed)
                    statusText.text = msg
                    toast(msg)
                    refreshSessions()
                    return@post
                }
                statusText.text = getString(R.string.kill_done, id)
                liveSessions = liveSessions.filter { it.id != id }
                if (id == sessionNo) {
                    // 杀掉的是眼前这台：只切到还活着的邻居；一个不剩就停在这里，
                    // 让用户按「＋」再开——× 的语义是关掉，不是换个号接着开
                    currentAlive = false
                    session?.finishIfRunning()
                    session = null
                    val next = liveSessions.firstOrNull()?.id
                    if (next != null) {
                        switchTo(next)
                    } else {
                        statusText.text = getString(R.string.disconnected)
                    }
                }
                rebuildSessionBar()
                refreshSessions()
            }
        }.start()
    }

    private fun writeString(text: String) {
        val s = session ?: return
        val bytes = text.toByteArray()
        s.write(bytes, 0, bytes.size)
        terminalView.setTopRow(0)
    }

    /**
     * 把视图的行列数告诉容器里的会话 PTY。
     *
     * 本地是裸管道：abox 进程没有控制终端、收不到 SIGWINCH，尺寸只能显式传——建会话时走
     * `shell --rows/--cols`，之后走 `abox resize`（holder 对 PTY 发 TIOCSWINSZ，内核再给
     * 前台进程组发 SIGWINCH，程序自己重画）。
     *
     * 原来这里往会话里打字 `stty rows … cols …` + Ctrl-L。代价是那串字符会进到**程序的输入**：
     * vim 正在跑的时候转个屏或弹键盘，`s t t y` + Enter 就被当成命令执行，画面当场被改——
     * 这就是「vim 兼容性差」里最隐蔽的一条。
     *
     * 延时合并：软键盘弹出与转屏会连着报好几次尺寸，逐次起一个 su 进程没必要。
     */
    private fun syncWinsize(force: Boolean) {
        val s = session ?: return
        if (!s.isRunning) return
        if (localShell) return
        if (!force) pendingResize?.let { main.removeCallbacks(it) }
        val r = Runnable {
            pendingResize = null
            val emu = session?.emulator ?: return@Runnable
            val cols = emu.mColumns
            val rows = emu.mRows
            if (cols to rows == lastSentSize) return@Runnable
            lastSentSize = cols to rows
            Thread { AboxEnv.resizeSession(instanceName, sessionNo, cols, rows) }.start()
        }
        pendingResize = r
        main.postDelayed(r, if (force) 0L else RESIZE_DEBOUNCE_MS)
    }

    private fun pasteFromClipboard() {
        val cm = getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
        val clip = cm.primaryClip
        if (clip == null || clip.itemCount == 0) return
        val text = clip.getItemAt(0).coerceToText(this).toString()
        if (text.isEmpty()) return
        // 走仿真器的 paste()：它按 ?2004 决定要不要包 bracketed paste 标记，
        // 并把 \n 归一成 \r。裸写的话多行粘贴在 vim 里会被 autoindent 串成楼梯。
        val emu = session?.emulator
        if (emu != null) emu.paste(text) else writeString(text)
    }

    /**
     * 返回手势：targetSdk 35 起系统默认走预测式返回（OnBackInvokedCallback），
     * `onBackPressed()` 已经不再被调用，挂在这里才会收键盘 / 弹断开确认。
     */
    private fun wireBack() {
        onBackPressedDispatcher.addCallback(this) {
            // 侧边栏开着时，返回键先收侧边栏，别直接弹「要不要退出」
            if (mirrorOpen) {
                drawer.closeDrawer(mirrorPanel)
                return@addCallback
            }
            if (drawerOpen) {
                setSessionDrawer(false)
                return@addCallback
            }
            val imm = getSystemService(Context.INPUT_METHOD_SERVICE) as InputMethodManager
            if (imm.isAcceptingText()) {
                imm.hideSoftInputFromWindow(terminalView.windowToken, 0)
                return@addCallback
            }
            AlertDialog.Builder(this@TerminalActivity)
                .setMessage(R.string.confirm_exit)
                .setPositiveButton(R.string.exit) { _, _ ->
                    session?.finishIfRunning()
                    finish()
                }
                .setNegativeButton(R.string.cancel, null)
                .show()
        }
    }

    override fun onPause() {
        super.onPause()
        // 退到后台还按着方向键时别继续往会话里灌输入
        cancelKeyHold()
        // 看不见就停解码：终端挂着不动时不该继续吃电
        runCatching { if (videoPlayer?.isPlaying == true) videoPlayer?.pause() }
    }

    override fun onDestroy() {
        super.onDestroy()
        releaseVideo()
        session?.finishIfRunning()
    }

    /**
     * 套用视频背景：路径决定放哪个文件，透明度走 [View.setAlpha]（GPU 合成，零逐帧代价）。
     *
     * TextureView 的 surface 在首帧布局前是 null，所以挂 listener 等它就绪再绑播放器；
     * 这方法会被反复调（onCreate / onResume / 从设置页返回），靠 [playingPath] 比对
     * 保证同一个文件不会重复起播。
     */
    private fun applyVideoBackground() {
        val view = videoView ?: return
        val path = prefs.backgroundVideo.takeIf { UserImages.exists(it) }
        terminalView.setHasVideoBackground(path != null)
        if (path == null) {
            releaseVideo()
            view.surfaceTextureListener = null
            view.visibility = View.GONE
            return
        }
        val t = prefs.backgroundAlpha.coerceIn(TermPrefs.MIN_TRANSPARENCY, TermPrefs.MAX_TRANSPARENCY)
        view.alpha = 1f - t / 100f
        view.visibility = View.VISIBLE
        // listener 常驻：surface 何时就绪/重建都靠它驱动，这里只确保它挂着，
        // 不在 onVideoFailed 里摘——否则失败一次之后 surface 重建也没机会重绑。
        if (view.surfaceTextureListener !== videoSurfaceListener) view.surfaceTextureListener = videoSurfaceListener
        // 只在 surface「确定新鲜」时才直接绑：切后台回来时 getSurfaceTexture()
        // 可能还指着旧纹理，直接把新播放器绑上去就会解码失败、终端落回纯黑。
        val surface = view.surfaceTexture
        if (videoSurfaceReady && surface != null) bindVideo(path, surface)
    }

    private val videoSurfaceListener = object : TextureView.SurfaceTextureListener {
        override fun onSurfaceTextureAvailable(surface: SurfaceTexture, width: Int, height: Int) {
            videoSurfaceReady = true
            val path = prefs.backgroundVideo
            if (UserImages.exists(path)) bindVideo(path, surface)
        }

        override fun onSurfaceTextureSizeChanged(surface: SurfaceTexture, width: Int, height: Int) {
            applyVideoLayout()
        }

        /**
         * 返回 false：让框架自己释放这块纹理。返回 true 会把所有权交给应用，
         * 但这里从不保存引用再用 setSurfaceTexture 还回去——每次切后台泄漏一块
         * GL 纹理，且 onResume 可能拿到这块已分离的旧 surface 去绑新播放器，
         * 解码失败后被 onVideoFailed 收尾，终端就黑屏了。
         */
        override fun onSurfaceTextureDestroyed(surface: SurfaceTexture): Boolean {
            videoSurfaceReady = false
            releaseVideo()
            return false
        }

        override fun onSurfaceTextureUpdated(surface: SurfaceTexture) {}
    }

    private fun bindVideo(path: String, surface: SurfaceTexture) {
        if (playingPath == path && videoPlayer != null) {
            runCatching { if (videoPlayer?.isPlaying != true) videoPlayer?.start() }
            return
        }
        releaseVideo()
        val player = MediaPlayer()
        try {
            player.setDataSource(path)
            player.isLooping = true
            // 背景视频不该出声：音量归零比换音频流可靠，也不会去抢音频焦点
            player.setVolume(0f, 0f)
            player.setOnVideoSizeChangedListener { _, width, height ->
                videoWidth = width
                videoHeight = height
                main.post { applyVideoLayout() }
            }
            player.setOnPreparedListener {
                it.setSurface(Surface(surface))
                applyVideoLayout()
                runCatching { it.start() }
            }
            player.setOnErrorListener { _, _, _ -> onVideoFailed(); true }
            player.prepareAsync()
            videoPlayer = player
            playingPath = path
        } catch (_: Exception) {
            runCatching { player.release() }
            onVideoFailed()
        }
    }

    /**
     * 设备解码不了（编码不支持、文件坏了、权限被收回）就当没有背景，不能把终端拖死。
     * listener 保留不摘：同一块 surface 上失败不重复尝试，但 surface 因切后台重建后
     * 仍有机会重绑——避免失败一次就永远黑屏。
     */
    private fun onVideoFailed() {
        releaseVideo()
        videoSurfaceReady = false
        videoView?.let { it.visibility = View.GONE }
        terminalView.setHasVideoBackground(false)
    }

    /**
     * 让 TextureView 自己按视频比例取尺寸、居中盖住终端区——等价 ImageView 的 centerCrop。
     *
     * 不用 `setTransform` 那套矩阵：它的前提是「合成器把视频原样铺进 buffer」，各家行为并不一致，
     * 于是要么拽变形、要么再叠一层拉伸；更要命的是软键盘弹出（adjustResize 改终端区高度）时
     * 矩阵停在旧尺寸上，画面当场就走形了。这里尺寸由 layout 决定，改高度就重算，没有陈旧状态。
     */
    private fun applyVideoLayout() {
        val view = videoView ?: return
        val holder = view.parent as? View ?: return
        val width = holder.width
        val height = holder.height
        if (width <= 0 || height <= 0 || videoWidth <= 0 || videoHeight <= 0) return
        // 基准取「最矮也放得下的那块稳定尺寸」：软键盘只是把终端区压矮，不该让背景跟着重算。
        // 宽度变了按转屏处理（重新立基准），高度只认更大的值。
        if (width != videoHolderWidth) {
            videoHolderWidth = width
            videoHolderHeight = height
        } else if (height > videoHolderHeight) {
            videoHolderHeight = height
        }
        val scale = maxOf(
            videoHolderWidth.toFloat() / videoWidth.toFloat(),
            videoHolderHeight.toFloat() / videoHeight.toFloat(),
        )
        val params = view.layoutParams
        val layoutWidth = Math.round(videoWidth * scale)
        val layoutHeight = Math.round(videoHeight * scale)
        val gravity = Gravity.TOP or Gravity.CENTER_HORIZONTAL
        if (params.width == layoutWidth && params.height == layoutHeight &&
            (params as? FrameLayout.LayoutParams)?.gravity == gravity
        ) return
        params.width = layoutWidth
        params.height = layoutHeight
        (params as? FrameLayout.LayoutParams)?.gravity = gravity
        view.layoutParams = params
    }

    private fun releaseVideo() {
        videoPlayer?.let {
            runCatching { if (it.isPlaying) it.pause() }
            runCatching { it.release() }
        }
        videoPlayer = null
        playingPath = null
        videoWidth = 0
        videoHeight = 0
        videoHolderWidth = 0
        videoHolderHeight = 0
    }
}
