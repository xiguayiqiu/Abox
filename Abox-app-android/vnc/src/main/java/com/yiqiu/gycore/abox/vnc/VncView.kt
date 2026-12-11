package com.yiqiu.gycore.abox.vnc

import android.content.Context
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Paint
import android.graphics.RectF
import android.os.SystemClock
import android.util.AttributeSet
import android.view.InputDevice
import android.view.KeyEvent
import android.view.MotionEvent
import android.view.View
import android.view.ViewConfiguration
import android.view.inputmethod.BaseInputConnection
import android.view.inputmethod.EditorInfo
import android.view.inputmethod.InputConnection
import kotlin.math.hypot
import kotlin.math.roundToInt

/**
 * 把 VNC 画面画出来，并把触摸/鼠标/键盘翻译成 RFB 的 PointerEvent / KeyEvent。
 *
 * 输入有三种来源，互不冲突：
 *  - 触摸（触控模式）：点按左键、长按右键、拖动左键拖拽、双指上下滚轮、双指轻点右键；
 *  - 触摸（触摸板模式）：手指滑动移动光标、点按左键、长按/双指轻点右键、双指滚动；
 *  - 物理鼠标（USB/蓝牙）：悬停移动光标、左右中键、滚轮，都由 Android 的
 *    SOURCE_MOUSE 事件直接转成 RFB 指针事件。
 *
 * 画面按比例居中缩放；触摸坐标按同一变换反推回客户机像素。
 */
class VncView(context: Context, attrs: AttributeSet? = null) : View(context, attrs) {

    private var client: VncClient? = null
    private var frame: Bitmap? = null
    private val dst = RectF()
    private var fbWidth = 0
    private var fbHeight = 0

    private val density = resources.displayMetrics.density
    private val slop = ViewConfiguration.get(context).scaledTouchSlop

    // ---- 触摸板模式 ----
    private var touchpad = false
    private var cursorX = 0f
    private var cursorY = 0f
    private var cursorInited = false
    private val cursorHalo = Paint(Paint.ANTI_ALIAS_FLAG).apply {
        style = Paint.Style.FILL
        color = 0x99000000.toInt()
    }
    private val cursorRing = Paint(Paint.ANTI_ALIAS_FLAG).apply {
        style = Paint.Style.STROKE
        strokeWidth = 2f * density
        color = Color.WHITE
    }

    // ---- 单指手势 ----
    private var downAt = 0L
    private var downScreenX = 0f
    private var downScreenY = 0f
    private var downFbX = 0
    private var downFbY = 0
    private var moved = false
    private var dragDist = 0f
    private var leftPressed = false

    // ---- 双指手势 ----
    private var multi = false
    private var multiMoved = false
    private var multiStart = 0L
    private var lastMultiY = 0f
    private var multiDist = 0f
    private var scrollAcc = 0f
    private var ignoreUntilUp = false

    var onState: ((String) -> Unit)? = null

    private val paint = Paint(Paint.FILTER_BITMAP_FLAG)

    /**
     * 是否把本 View 声明成文本编辑器。默认 false：聚焦时不弹输入法（点画面只是鼠标点击）；
     * 工具条的「键盘」按钮打开后才置 true，IME 才会接管输入。
     */
    @Volatile
    var textInputWanted = false

    init {
        isFocusable = true
        isFocusableInTouchMode = true
        setBackgroundColor(Color.BLACK)
    }

    fun attach(client: VncClient) {
        this.client = client
    }

    fun updateFrame(bitmap: Bitmap) {
        frame = bitmap
        postInvalidateOnAnimation()
    }

    /** 屏幕按键条用：直接发一个 X11 keysym（按下+抬起）。 */
    fun sendKeysym(sym: Int) {
        tapKey(sym)
    }

    fun updateSize(w: Int, h: Int) {
        fbWidth = w
        fbHeight = h
        initCursor(false)
        postInvalidateOnAnimation()
    }

    /** 在「触控 / 触摸板」之间切换，返回切换后的状态。 */
    fun toggleTouchpad(): Boolean {
        touchpad = !touchpad
        if (touchpad) initCursor(true)
        postInvalidateOnAnimation()
        return touchpad
    }

    override fun onDraw(canvas: Canvas) {
        super.onDraw(canvas)
        val bmp = frame ?: return
        val bw = bmp.width.toFloat()
        val bh = bmp.height.toFloat()
        if (bw <= 0f || bh <= 0f) return
        val scale = minOf(width / bw, height / bh)
        val dw = bw * scale
        val dh = bh * scale
        val left = (width - dw) / 2f
        val top = (height - dh) / 2f
        dst.set(left, top, left + dw, top + dh)
        canvas.drawBitmap(bmp, null, dst, paint)
        // 触摸板模式没有「手指按在目标位置」的参照，画一个本地光标。
        if (touchpad && fbWidth > 0 && fbHeight > 0 && dst.width() > 0f) {
            val cx = dst.left + cursorX / fbWidth * dst.width()
            val cy = dst.top + cursorY / fbHeight * dst.height()
            val r = 7f * density
            canvas.drawCircle(cx, cy, r + 1.5f * density, cursorHalo)
            canvas.drawCircle(cx, cy, r, cursorRing)
        }
    }

    private fun toFramebuffer(x: Float, y: Float): Pair<Int, Int> {
        if (dst.width() <= 0f || fbWidth <= 0) return 0 to 0
        val fx = ((x - dst.left) / dst.width() * fbWidth).toInt().coerceIn(0, fbWidth - 1)
        val fy = ((y - dst.top) / dst.height() * fbHeight).toInt().coerceIn(0, fbHeight - 1)
        return fx to fy
    }

    private fun initCursor(force: Boolean) {
        if (fbWidth <= 0 || fbHeight <= 0) return
        if (force || !cursorInited || cursorX !in 0f..(fbWidth - 1f) || cursorY !in 0f..(fbHeight - 1f)) {
            cursorX = fbWidth / 2f
            cursorY = fbHeight / 2f
            cursorInited = true
        }
    }

    // ---- 物理鼠标（USB / 蓝牙） ----------------------------------------------
    //
    // 悬停移动走 ACTION_HOVER_MOVE：没有它，接上鼠标后光标只能在点击时瞬移。
    // 滚轮是 ACTION_SCROLL，映射成 RFB 的 4/5/6/7 号按钮（8/16/32/64 位掩码）。
    // 鼠标按键在部分设备上同时以 ACTION_DOWN/UP 与 ACTION_BUTTON_PRESS/RELEASE 到达；
    // RFB 指针事件是状态快照，重复发同样的掩码无害，所以两路都接。

    private fun isMouse(event: MotionEvent): Boolean =
        event.source and InputDevice.SOURCE_MOUSE == InputDevice.SOURCE_MOUSE

    private fun mouseMask(buttonState: Int): Int {
        var m = 0
        if (buttonState and MotionEvent.BUTTON_PRIMARY != 0) m = m or BTN_LEFT
        if (buttonState and MotionEvent.BUTTON_TERTIARY != 0) m = m or BTN_MIDDLE
        if (buttonState and MotionEvent.BUTTON_SECONDARY != 0) m = m or BTN_RIGHT
        if (buttonState and MotionEvent.BUTTON_BACK != 0) m = m or BTN_BACK
        return m
    }

    override fun onGenericMotionEvent(event: MotionEvent): Boolean {
        val c = client ?: return super.onGenericMotionEvent(event)
        if (!isMouse(event)) return super.onGenericMotionEvent(event)
        val (fx, fy) = toFramebuffer(event.x, event.y)
        noteMousePointer(fx, fy)
        when (event.actionMasked) {
            MotionEvent.ACTION_HOVER_MOVE,
            MotionEvent.ACTION_HOVER_ENTER -> {
                c.pointer(fx, fy, mouseMask(event.buttonState))
                return true
            }
            MotionEvent.ACTION_HOVER_EXIT -> return true
            MotionEvent.ACTION_BUTTON_PRESS,
            MotionEvent.ACTION_BUTTON_RELEASE -> {
                c.pointer(fx, fy, mouseMask(event.buttonState))
                return true
            }
            MotionEvent.ACTION_SCROLL -> {
                val mask = mouseMask(event.buttonState)
                val v = event.getAxisValue(MotionEvent.AXIS_VSCROLL)
                val h = event.getAxisValue(MotionEvent.AXIS_HSCROLL)
                val wheel = when {
                    v > 0f -> WHEEL_UP
                    v < 0f -> WHEEL_DOWN
                    h > 0f -> WHEEL_RIGHT
                    h < 0f -> WHEEL_LEFT
                    else -> 0
                }
                if (wheel != 0) {
                    c.pointer(fx, fy, mask or wheel)
                    c.pointer(fx, fy, mask)
                }
                return true
            }
        }
        return super.onGenericMotionEvent(event)
    }

    private fun noteMousePointer(fx: Int, fy: Int) {
        if (!touchpad) return
        cursorX = fx.toFloat()
        cursorY = fy.toFloat()
        postInvalidateOnAnimation()
    }

    private fun handleMouseTouch(c: VncClient, event: MotionEvent): Boolean {
        when (event.actionMasked) {
            MotionEvent.ACTION_DOWN,
            MotionEvent.ACTION_MOVE,
            MotionEvent.ACTION_UP -> {
                if (event.actionMasked == MotionEvent.ACTION_DOWN) requestFocus()
                val (fx, fy) = toFramebuffer(event.x, event.y)
                noteMousePointer(fx, fy)
                c.pointer(fx, fy, mouseMask(event.buttonState))
            }
            MotionEvent.ACTION_CANCEL -> {
                val (fx, fy) = toFramebuffer(event.x, event.y)
                c.pointer(fx, fy, 0)
            }
            else -> return false
        }
        return true
    }

    // ---- 触摸 ----------------------------------------------------------------

    override fun onTouchEvent(event: MotionEvent): Boolean {
        val c = client ?: return false
        if (isMouse(event)) return handleMouseTouch(c, event)
        return if (touchpad) handleTouchpad(c, event) else handleDirect(c, event)
    }

    /** 触控模式：手指按在哪就点哪；长按右键、双指右键/滚动。 */
    private fun handleDirect(c: VncClient, event: MotionEvent): Boolean {
        when (event.actionMasked) {
            MotionEvent.ACTION_DOWN -> {
                beginGesture(event)
                val (fx, fy) = toFramebuffer(event.x, event.y)
                downFbX = fx
                downFbY = fy
                requestFocus()
                return true
            }
            MotionEvent.ACTION_POINTER_DOWN -> {
                if (event.pointerCount >= 2) {
                    if (leftPressed) {
                        leftPressed = false
                        val (fx, fy) = toFramebuffer(event.getX(0), event.getY(0))
                        c.pointer(fx, fy, 0)
                    }
                    beginMulti(event)
                }
                return true
            }
            MotionEvent.ACTION_MOVE -> {
                if (ignoreUntilUp) return true
                if (multi && event.pointerCount >= 2) {
                    scrollBy(effectiveY(event))
                    val (fx, fy) = toFramebuffer(event.getX(0), event.getY(0))
                    flushWheel(c, fx, fy)
                    return true
                }
                val (fx, fy) = toFramebuffer(event.x, event.y)
                if (!moved) {
                    dragDist += hypot(event.x - downScreenX, event.y - downScreenY)
                    downScreenX = event.x
                    downScreenY = event.y
                    if (dragDist > slop) {
                        moved = true
                        leftPressed = true
                        c.pointer(downFbX, downFbY, BTN_LEFT)
                    }
                }
                if (leftPressed) c.pointer(fx, fy, BTN_LEFT)
                return true
            }
            MotionEvent.ACTION_POINTER_UP -> {
                if (multi && event.pointerCount == 2) {
                    ignoreUntilUp = true
                    if (!multiMoved && SystemClock.uptimeMillis() - multiStart < TWO_FINGER_MS) {
                        val (fx, fy) = toFramebuffer(event.getX(0), event.getY(0))
                        click(c, fx, fy, BTN_RIGHT)
                    }
                    multi = false
                }
                return true
            }
            MotionEvent.ACTION_UP -> {
                if (ignoreUntilUp) {
                    ignoreUntilUp = false
                    return true
                }
                val (fx, fy) = toFramebuffer(event.x, event.y)
                if (leftPressed) {
                    leftPressed = false
                    c.pointer(fx, fy, 0)
                } else if (!moved) {
                    if (SystemClock.uptimeMillis() - downAt >= LONG_PRESS_MS) {
                        click(c, fx, fy, BTN_RIGHT)
                    } else {
                        click(c, fx, fy, BTN_LEFT)
                    }
                }
                return true
            }
            MotionEvent.ACTION_CANCEL -> {
                if (leftPressed) {
                    leftPressed = false
                    val (fx, fy) = toFramebuffer(event.x, event.y)
                    c.pointer(fx, fy, 0)
                }
                resetGesture()
                return true
            }
        }
        return true
    }

    /** 触摸板模式：滑动移动光标，点按左键、长按/双指右键、双指滚动。 */
    private fun handleTouchpad(c: VncClient, event: MotionEvent): Boolean {
        when (event.actionMasked) {
            MotionEvent.ACTION_DOWN -> {
                beginGesture(event)
                requestFocus()
                return true
            }
            MotionEvent.ACTION_POINTER_DOWN -> {
                if (event.pointerCount >= 2) beginMulti(event)
                return true
            }
            MotionEvent.ACTION_MOVE -> {
                if (ignoreUntilUp) return true
                if (multi && event.pointerCount >= 2) {
                    scrollBy(effectiveY(event))
                    flushWheel(c, cursorX.roundToInt(), cursorY.roundToInt())
                    return true
                }
                val dx = event.x - downScreenX
                val dy = event.y - downScreenY
                downScreenX = event.x
                downScreenY = event.y
                dragDist += hypot(dx, dy)
                if (dragDist > slop) moved = true
                moveCursor(dx, dy)
                return true
            }
            MotionEvent.ACTION_POINTER_UP -> {
                if (multi && event.pointerCount == 2) {
                    ignoreUntilUp = true
                    if (!multiMoved && SystemClock.uptimeMillis() - multiStart < TWO_FINGER_MS) {
                        click(c, cursorX.roundToInt(), cursorY.roundToInt(), BTN_RIGHT)
                    }
                    multi = false
                }
                return true
            }
            MotionEvent.ACTION_UP -> {
                if (ignoreUntilUp) {
                    ignoreUntilUp = false
                    return true
                }
                if (!moved) {
                    if (SystemClock.uptimeMillis() - downAt >= LONG_PRESS_MS) {
                        click(c, cursorX.roundToInt(), cursorY.roundToInt(), BTN_RIGHT)
                    } else {
                        click(c, cursorX.roundToInt(), cursorY.roundToInt(), BTN_LEFT)
                    }
                }
                return true
            }
            MotionEvent.ACTION_CANCEL -> {
                resetGesture()
                return true
            }
        }
        return true
    }

    private fun beginGesture(event: MotionEvent) {
        downAt = SystemClock.uptimeMillis()
        downScreenX = event.x
        downScreenY = event.y
        moved = false
        dragDist = 0f
        leftPressed = false
        multi = false
        ignoreUntilUp = false
    }

    private fun beginMulti(event: MotionEvent) {
        multi = true
        multiMoved = false
        multiStart = SystemClock.uptimeMillis()
        lastMultiY = effectiveY(event)
        multiDist = 0f
        scrollAcc = 0f
    }

    private fun resetGesture() {
        moved = false
        dragDist = 0f
        leftPressed = false
        multi = false
        multiMoved = false
        multiDist = 0f
        ignoreUntilUp = false
        scrollAcc = 0f
    }

    private fun effectiveY(event: MotionEvent): Float {
        if (event.pointerCount <= 1) return event.y
        var sum = 0f
        for (i in 0 until event.pointerCount) sum += event.getY(i)
        return sum / event.pointerCount
    }

    /** 双指上下移动累计到一格滚轮（约 40dp 一格）。 */
    private fun scrollBy(y: Float) {
        val d = y - lastMultiY
        lastMultiY = y
        multiDist += kotlin.math.abs(d)
        if (multiDist > slop * 2) multiMoved = true
        scrollAcc += d
        val step = 40f * density
        // 超过一格就立即发，剩下的留到下一格；方向：手指下滑 → 滚轮向下。
        if (scrollAcc >= step) {
            pendingWheel = WHEEL_DOWN
            scrollAcc -= step
            multiMoved = true
        } else if (scrollAcc <= -step) {
            pendingWheel = WHEEL_UP
            scrollAcc += step
            multiMoved = true
        }
    }

    private var pendingWheel = 0

    private fun flushWheel(c: VncClient, x: Int, y: Int) {
        val wheel = pendingWheel
        if (wheel == 0) return
        pendingWheel = 0
        wheel(c, x, y, wheel)
    }

    private fun moveCursor(dx: Float, dy: Float) {
        if (fbWidth <= 0 || fbHeight <= 0) return
        val sx = if (dst.width() > 0f) fbWidth / dst.width() else 1f
        val sy = if (dst.height() > 0f) fbHeight / dst.height() else 1f
        cursorX = (cursorX + dx * sx * TOUCHPAD_SPEED).coerceIn(0f, fbWidth - 1f)
        cursorY = (cursorY + dy * sy * TOUCHPAD_SPEED).coerceIn(0f, fbHeight - 1f)
        client?.pointer(cursorX.roundToInt(), cursorY.roundToInt(), 0)
        postInvalidateOnAnimation()
    }

    private fun click(c: VncClient, x: Int, y: Int, mask: Int) {
        c.pointer(x, y, mask)
        c.pointer(x, y, 0)
    }

    private fun wheel(c: VncClient, x: Int, y: Int, mask: Int) {
        c.pointer(x, y, mask)
        c.pointer(x, y, 0)
    }

    // ---- 键盘 ----------------------------------------------------------------

    /** 声明自己是文本编辑器：IME 才会把字符通过 commitText 送进来。 */
    override fun onCheckIsTextEditor(): Boolean = textInputWanted

    override fun onCreateInputConnection(outAttrs: EditorInfo): InputConnection {
        outAttrs.inputType = android.text.InputType.TYPE_CLASS_TEXT or
            android.text.InputType.TYPE_TEXT_VARIATION_VISIBLE_PASSWORD or
            android.text.InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS
        outAttrs.imeOptions = EditorInfo.IME_FLAG_NO_FULLSCREEN or EditorInfo.IME_ACTION_NONE
        return object : BaseInputConnection(this, false) {
            override fun commitText(text: CharSequence?, newCursorPosition: Int): Boolean {
                text?.forEach { sendChar(it) }
                return true
            }

            override fun deleteSurroundingText(beforeLength: Int, afterLength: Int): Boolean {
                repeat(beforeLength) { tapKey(0xff08) } // BackSpace
                return true
            }

            override fun sendKeyEvent(event: KeyEvent): Boolean {
                if (event.action == KeyEvent.ACTION_DOWN) {
                    if (event.isPrintingKey) {
                        val ch = event.unicodeChar
                        if (ch != 0) {
                            sendChar(ch.toChar())
                            return true
                        }
                    }
                    return handleKeyEvent(event)
                }
                return handleKeyEvent(event)
            }
        }
    }

    override fun onKeyDown(keyCode: Int, event: KeyEvent): Boolean {
        if (event.isPrintingKey) {
            val ch = event.unicodeChar
            if (ch != 0) {
                sendChar(ch.toChar())
                return true
            }
        }
        return handleKeyEvent(event) || super.onKeyDown(keyCode, event)
    }

    /**
     * 物理键盘（USB/蓝牙）的抬起事件必须单独发给客户机，否则 Shift/Ctrl/方向键
     * 会一直处于按下状态。可打印字符在 onKeyDown 里已经按「按下+抬起」发过，
     * 这里不重复发字符，只收尾。
     */
    override fun onKeyUp(keyCode: Int, event: KeyEvent): Boolean {
        if (event.isPrintingKey) return true
        return handleKeyEvent(event) || super.onKeyUp(keyCode, event)
    }

    private fun handleKeyEvent(event: KeyEvent): Boolean {
        val sym = keysymOf(event.keyCode) ?: return false
        val c = client ?: return false
        if (event.action == KeyEvent.ACTION_DOWN) {
            c.key(sym, true)
        } else if (event.action == KeyEvent.ACTION_UP) {
            c.key(sym, false)
        }
        return true
    }

    private fun sendChar(ch: Char) {
        val c = client ?: return
        val sym = when (ch) {
            '\n' -> 0xff0d
            '\b' -> 0xff08
            '\t' -> 0xff09
            '\u001b' -> 0xff1b
            else -> {
                val code = ch.code
                when {
                    code in 32..126 -> code
                    code > 127 -> 0x01000000 or code // X11 Unicode keysym
                    else -> return
                }
            }
        }
        tapKey(sym)
    }

    private fun tapKey(sym: Int) {
        val c = client ?: return
        c.key(sym, true)
        c.key(sym, false)
    }

    private fun keysymOf(keyCode: Int): Int? = when (keyCode) {
        KeyEvent.KEYCODE_ENTER -> 0xff0d
        KeyEvent.KEYCODE_DEL -> 0xff08
        KeyEvent.KEYCODE_FORWARD_DEL -> 0xffff
        KeyEvent.KEYCODE_TAB -> 0xff09
        KeyEvent.KEYCODE_ESCAPE -> 0xff1b
        KeyEvent.KEYCODE_DPAD_LEFT -> 0xff51
        KeyEvent.KEYCODE_DPAD_UP -> 0xff52
        KeyEvent.KEYCODE_DPAD_RIGHT -> 0xff53
        KeyEvent.KEYCODE_DPAD_DOWN -> 0xff54
        KeyEvent.KEYCODE_MOVE_HOME -> 0xff50
        KeyEvent.KEYCODE_MOVE_END -> 0xff57
        KeyEvent.KEYCODE_PAGE_UP -> 0xff55
        KeyEvent.KEYCODE_PAGE_DOWN -> 0xff56
        KeyEvent.KEYCODE_F1 -> 0xffbe
        KeyEvent.KEYCODE_F2 -> 0xffbf
        KeyEvent.KEYCODE_F3 -> 0xffc0
        KeyEvent.KEYCODE_F4 -> 0xffc1
        KeyEvent.KEYCODE_F5 -> 0xffc2
        KeyEvent.KEYCODE_F6 -> 0xffc3
        KeyEvent.KEYCODE_F7 -> 0xffc4
        KeyEvent.KEYCODE_F8 -> 0xffc5
        KeyEvent.KEYCODE_F9 -> 0xffc6
        KeyEvent.KEYCODE_F10 -> 0xffc7
        KeyEvent.KEYCODE_F11 -> 0xffc8
        KeyEvent.KEYCODE_F12 -> 0xffc9
        KeyEvent.KEYCODE_INSERT -> 0xff63
        KeyEvent.KEYCODE_SHIFT_LEFT -> 0xffe1
        KeyEvent.KEYCODE_SHIFT_RIGHT -> 0xffe2
        KeyEvent.KEYCODE_CTRL_LEFT -> 0xffe3
        KeyEvent.KEYCODE_CTRL_RIGHT -> 0xffe4
        KeyEvent.KEYCODE_ALT_LEFT -> 0xffe9
        KeyEvent.KEYCODE_ALT_RIGHT -> 0xffea
        KeyEvent.KEYCODE_META_LEFT -> 0xffeb
        KeyEvent.KEYCODE_META_RIGHT -> 0xffec
        KeyEvent.KEYCODE_CAPS_LOCK -> 0xffe5
        KeyEvent.KEYCODE_NUM_LOCK -> 0xff7f
        KeyEvent.KEYCODE_SCROLL_LOCK -> 0xff14
        KeyEvent.KEYCODE_MENU -> 0xff67
        else -> null
    }

    private companion object {
        // RFB 按钮掩码（PointerEvent 的 button-mask 是位集合）
        const val BTN_LEFT = 1
        const val BTN_MIDDLE = 2
        const val BTN_RIGHT = 4
        const val WHEEL_UP = 8
        const val WHEEL_DOWN = 16
        const val WHEEL_LEFT = 32
        const val WHEEL_RIGHT = 64
        const val BTN_BACK = 128

        const val LONG_PRESS_MS = 500L
        const val TWO_FINGER_MS = 400L
        const val TOUCHPAD_SPEED = 1.5f
    }
}
