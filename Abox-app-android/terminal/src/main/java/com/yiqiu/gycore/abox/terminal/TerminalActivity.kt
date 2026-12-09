package com.yiqiu.gycore.abox.terminal

import android.content.ClipboardManager
import android.content.ClipData
import android.content.Context
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.view.KeyEvent
import android.view.MotionEvent
import android.view.View
import android.view.inputmethod.InputMethodManager
import android.widget.ImageButton
import android.widget.LinearLayout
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
    }

    private lateinit var prefs: TermPrefs
    private lateinit var terminalView: TerminalView
    private lateinit var titleText: TextView
    private lateinit var statusText: TextView
    private var session: PipeTerminalSession? = null
    private var instanceName = ""
    private var sessionNo = 0
    private lateinit var sessionStrip: LinearLayout
    private var liveSessions: List<AboxSession> = emptyList()
    private var sessionsLoading = false
    private lateinit var keyRows: LinearLayout
    private var specialKeys: List<SpecialKey> = SpecialKeys.DEFAULT
    private val stickyViews = HashMap<String, MutableList<TextView>>()

    // Termux 同款粘键：点亮后下一个按键带修饰，发完自动熄灭
    private var ctrlDown = false
    private var altDown = false
    private var shiftDown = false

    private val main = Handler(Looper.getMainLooper())
    private var pendingStty: Runnable? = null
    private var lastSttyCols = -1
    // 本页创建时用的主题；偏好被外部改掉后返回本页时整页重建换肤
    private var appliedTheme = ""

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
            changedSession.title?.let { titleText.text = "$instanceName · $it" }
        }

        override fun onSessionFinished(finishedSession: TerminalSession) {
            // 切会话时旧那条本地管道也会回调这里：它不代表当前会话断了，
            // 照旧写「已断开」会把刚连上的新会话标成掉的。
            if (finishedSession !== session) return
            statusText.text = getString(R.string.disconnected)
            val imm = getSystemService(Context.INPUT_METHOD_SERVICE) as InputMethodManager
            imm.hideSoftInputFromWindow(terminalView.windowToken, 0)
            // 会话自己走掉了（exit / Ctrl+D）：从会话条上摘掉，别留个接不回去的号
            refreshSessions()
        }

        override fun onCopyTextToClipboard(session: TerminalSession, text: String) {
            val cm = getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
            cm.setPrimaryClip(ClipData.newPlainText("Abox-Terminal", text))
        }

        override fun onPasteTextFromClipboard(session: TerminalSession) {
            pasteFromClipboard()
        }

        override fun onBell(session: TerminalSession) {
            when (prefs.bell) {
                // 响铃只是反馈，不能因为它把整个会话带走：缺 VIBRATE 或系统振动服务出问题时
                // vibrate() 会抛 SecurityException/其他异常，而这里是主线程上的消息回调。
                "vibrate" -> runCatching {
                    getSystemService(android.os.Vibrator::class.java)?.vibrate(60)
                }
                "sound" -> runCatching {
                    android.media.RingtoneManager.getDefaultUri(android.media.RingtoneManager.TYPE_NOTIFICATION)
                        ?.let { android.media.RingtoneManager.getRingtone(this@TerminalActivity, it)?.play() }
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
            val imm = getSystemService(Context.INPUT_METHOD_SERVICE) as InputMethodManager
            imm.showSoftInput(terminalView, InputMethodManager.SHOW_IMPLICIT)
        }

        override fun shouldBackButtonBeMappedToEscape() = false
        override fun shouldEnforceCharBasedInput() = false
        override fun shouldUseCtrlSpaceWorkaround() = false
        override fun isTerminalViewSelected() = terminalView.isFocused

        override fun copyModeChanged(copyMode: Boolean) {}

        override fun onKeyDown(keyCode: Int, e: KeyEvent, session: TerminalSession): Boolean = false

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
            if (!hasSticky() || ctrlDownFromEvent) return false
            // 粘键生效：对输入法来的下一个字符套用修饰后吞掉这次输入
            val sb = StringBuilder()
            if (altDown) sb.append('\u001b')
            var cp = codePoint
            if (shiftDown && cp in 'a'.code..'z'.code) cp -= 32
            if (ctrlDown) cp = cp and 0x1f
            sb.appendCodePoint(cp)
            writeString(sb.toString())
            clearSticky()
            return true
        }

        override fun onEmulatorSet() {
            terminalView.setTopRow(0)
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        prefs = TermPrefs(this)
        applyTheme()
        appliedTheme = prefs.theme
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_terminal)

        instanceName = intent.getStringExtra(EXTRA_NAME).orEmpty()
        // 没给明确会话号（-1）就回到这个实例上次用的那台；快捷方式与深链会给出明确的号
        sessionNo = intent.getIntExtra(EXTRA_SESSION, -1).let {
            if (it >= 0) it else prefs.lastSession(instanceName)
        }

        titleText = findViewById(R.id.term_title)
        statusText = findViewById(R.id.term_status)
        terminalView = findViewById(R.id.terminal_view)
        sessionStrip = findViewById(R.id.session_strip)
        // setTextSize 传 mRenderer==null 时默认用 MONOSPACE 字体；字体族随后由 applyAppearance 套用
        terminalView.setTerminalViewClient(bridge)
        applyAppearance()

        titleText.text = getString(R.string.session_title, instanceName, sessionNo)
        findViewById<View>(R.id.term_header).padTopForStatusBars()
        keyRows = findViewById(R.id.key_rows)
        keyRows.padBottomForBars()
        // 终端面恒为深色，状态栏图标不跟主题翻转
        window.setLightStatusBar(false)
        wireBack()
        action(R.id.btn_close, R.string.close) { finish() }
        action(R.id.btn_fit, R.string.fit) { sendStty(true) }
        action(R.id.btn_paste, R.string.paste) { pasteFromClipboard() }
        action(R.id.btn_reconnect, R.string.reconnect) { reconnect() }

        // 按键行按表生成（终端设置里可自定义），见 rebuildKeyRows
        rebuildKeyRows()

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

    /** 套用字号、字体族、背景图与光标闪烁。 */
    private fun applyAppearance() {
        terminalView.setTextSize(fontPx(prefs.fontSizeSp))
        terminalView.setTypeface(prefs.typeface)
        // 解码结果按「路径+修改时间」缓存，只有第一次（或换图）真的解，onResume 重复调不花钱
        terminalView.setTerminalBackground(prefs.backgroundBitmap, prefs.backgroundAlpha)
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
        if (prefs.theme != appliedTheme) {
            recreate()
            return
        }
        // 字号/字体/光标即时生效
        if (session?.emulator != null) applyAppearance()
        refreshSessions()
        // 设置页可能改了按键表，两边只共用偏好、没有回调
        rebuildKeyRows()
    }

    private enum class Sticky { CTRL, ALT, SHIFT }

    private fun hasSticky() = ctrlDown || altDown || shiftDown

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
     * 按键行按表重建：每行 [SpecialKeys.PER_ROW] 颗等宽，行数跟着键数走。
     *
     * 设置页改完没有回调通道（两边只共用 SharedPreferences），所以 onResume 也要重跑一次。
     */
    private fun rebuildKeyRows() {
        specialKeys = SpecialKeys.decode(prefs.specialKeys)
        keyRows.removeAllViews()
        stickyViews.clear()
        var row: LinearLayout? = null
        for ((idx, k) in specialKeys.withIndex()) {
            if (idx % SpecialKeys.PER_ROW == 0) {
                row = LinearLayout(this).apply {
                    orientation = LinearLayout.HORIZONTAL
                    layoutParams = LinearLayout.LayoutParams(
                        LinearLayout.LayoutParams.MATCH_PARENT,
                        LinearLayout.LayoutParams.WRAP_CONTENT,
                    )
                }
                keyRows.addView(row)
            }
            val key = TextView(this, null, 0, R.style.ExtraKey).apply {
                text = k.label
                contentDescription = k.label
                layoutParams = LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f)
                setOnClickListener { pressKey(k) }
                if (k.longPayload.isNotEmpty()) {
                    setOnLongClickListener { sendPayload(k.longPayload); true }
                }
            }
            if (k.payload in SpecialKeys.STICKY) {
                stickyViews.getOrPut(k.payload) { ArrayList() }.add(key)
            }
            row!!.addView(key)
        }
        refreshSticky()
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
        val text = SpecialKeys.expand(payload)
        if (text.isNotEmpty()) writeString(text)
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
        val su = AboxEnv.resolveSu()
        if (su == null) {
            statusText.text = getString(R.string.no_root)
            return
        }
        statusText.text = getString(R.string.connecting)
        val cmd = AboxEnv.shellCommandFor(instanceName, sessionNo)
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
            { cols, _ ->
                if (prefs.sttyOnResize && cols != lastSttyCols) sendStty(false)
            },
        )
        session = s
        lastSttyCols = -1
        terminalView.attachSession(s)
        terminalView.requestFocus()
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
        startSession()
        refreshSessions()
    }

    /** 下一个没被占用的会话号；拿不到列表时退化成当前号 +1。 */
    private fun nextFreeSession(): Int {
        val used = liveSessions.map { it.id }.toSet()
        var n = sessionNo + 1
        while (n in used) n++
        return n
    }

    /** 拉一次会话列表。su 调用是阻塞的，放线程里做，回来只重排会话条。 */
    private fun refreshSessions() {
        if (sessionsLoading) return
        sessionsLoading = true
        Thread {
            val list = runCatching { AboxEnv.sessions(instanceName) }.getOrNull()
            main.post {
                sessionsLoading = false
                // 拿不到（旧版 abox、su 被拒）就保留上一次的样子，别让会话条闪成空
                if (list != null) liveSessions = list
                rebuildSessionBar()
            }
        }.start()
    }

    /**
     * 会话条：[实例名 ▾] 紧挨着活着的会话号（点号＝切过去，点 ×＝直接结束），末尾一个「＋」。
     * 实例名放最左边：切容器和切会话是同一类动作，不该藏在两级菜单里。
     */
    private fun rebuildSessionBar() {
        sessionStrip.removeAllViews()
        val head = newChip("$instanceName ▾", getString(R.string.pick_instance))
        head.setOnClickListener { showInstances() }
        sessionStrip.addView(head)
        for (id in (liveSessions.map { it.id } + sessionNo).distinct().sorted()) {
            val chip = layoutInflater.inflate(R.layout.item_session_chip, sessionStrip, false) as LinearLayout
            chip.findViewById<TextView>(R.id.chip_no).text = id.toString()
            chip.contentDescription = getString(R.string.session_chip, id)
            chip.isSelected = id == sessionNo
            chip.setOnClickListener { switchTo(id) }
            val kill = chip.findViewById<TextView>(R.id.chip_kill)
            kill.contentDescription = getString(R.string.session_kill_desc, id)
            kill.setOnClickListener { killSession(id) }
            sessionStrip.addView(chip)
        }
        val add = newChip("+", getString(R.string.sessions_new))
        add.setOnClickListener { switchTo(nextFreeSession()) }
        sessionStrip.addView(add)
    }

    /** 连别的容器：只列运行中的，已停止的连不上就别占位置。 */
    private fun showInstances() {
        Thread {
            val names = runCatching { AboxEnv.runningInstances() }.getOrNull()
            main.post {
                val items = names?.toTypedArray()
                when {
                    items == null -> statusText.text = getString(R.string.sessions_unavailable)
                    items.size <= 1 -> statusText.text = getString(R.string.sessions_only_one)
                    else -> AlertDialog.Builder(this)
                        .setTitle(R.string.pick_instance)
                        .setSingleChoiceItems(items, items.indexOf(instanceName)) { d, which ->
                            d.dismiss()
                            connectTo(items[which])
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
        startSession()
        refreshSessions()
    }

    private fun newChip(label: String, desc: String): TextView =
        TextView(this, null, 0, R.style.SessionChip).apply {
            text = label
            contentDescription = desc
        }

    private fun killSession(id: Int) {
        val cmd = AboxEnv.killCommandFor(instanceName, id)
        if (cmd == null) {
            statusText.text = getString(R.string.no_abox)
            return
        }
        Thread {
            val r = runCatching { AboxEnv.runSuShell(cmd) }.getOrNull()
            main.post {
                val why = r?.first?.trim()?.lines()?.lastOrNull { it.isNotBlank() }
                if (r == null || r.second != 0) {
                    statusText.text = why ?: getString(R.string.kill_failed)
                    refreshSessions()
                    return@post
                }
                statusText.text = getString(R.string.kill_done, id)
                liveSessions = liveSessions.filter { it.id != id }
                if (id == sessionNo) {
                    // 杀掉的是眼前这台：落到还活着的会话上，一个不剩就开新号。
                    // 停在一个已经没了的号上，看着就像终端坏了。
                    switchTo(liveSessions.firstOrNull()?.id ?: nextFreeSession())
                } else {
                    rebuildSessionBar()
                }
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
     * 本地侧是裸管道，abox 进程没有控制终端、收不到 SIGWINCH，容器里的会话 PTY 一直是
     * 建会话时的 80x24；靠往会话里写一行 stty 纠正，随后 \f（Ctrl-L）重画屏幕。
     * 与旧 Abox-app 终端的「适配」同款。
     */
    private fun sendStty(force: Boolean) {
        val s = session ?: return
        if (!s.isRunning) return
        val emu = s.emulator ?: return
        lastSttyCols = emu.mColumns
        val seq = "stty rows ${emu.mRows} cols ${emu.mColumns} 2>/dev/null\r\u000c"
        if (!force && pendingStty != null) main.removeCallbacks(pendingStty!!)
        val r = Runnable {
            pendingStty = null
            writeString(seq)
        }
        pendingStty = r
        main.postDelayed(r, if (force) 0L else 700L)
    }

    private fun pasteFromClipboard() {
        val cm = getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
        val clip = cm.primaryClip
        if (clip == null || clip.itemCount == 0) return
        val text = clip.getItemAt(0).coerceToText(this).toString()
        if (text.isNotEmpty()) writeString(text)
    }

    /**
     * 返回手势：targetSdk 35 起系统默认走预测式返回（OnBackInvokedCallback），
     * `onBackPressed()` 已经不再被调用，挂在这里才会收键盘 / 弹断开确认。
     */
    private fun wireBack() {
        onBackPressedDispatcher.addCallback(this) {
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

    override fun onDestroy() {
        super.onDestroy()
        session?.finishIfRunning()
    }
}
