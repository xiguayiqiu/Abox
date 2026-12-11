package com.yiqiu.gycore.abox.vnc

import android.content.Context
import android.content.Intent
import android.graphics.Bitmap
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.util.Log
import android.view.View
import android.view.inputmethod.InputMethodManager
import android.widget.TextView
import androidx.appcompat.app.AppCompatActivity

/**
 * VNC 桌面页：全屏画面 + 一条窄工具条（标题、键盘、关闭）。
 *
 * 与终端一样是独立模块里的独立 Activity；App 只负责拼 host/port 跳进来。
 * 连接在 onStart 建立、onStop 断开——切走就释放 socket，回来重连。
 */
class VncActivity : AppCompatActivity() {

    private var client: VncClient? = null
    private lateinit var view: VncView
    private lateinit var status: TextView
    private lateinit var title: TextView
    private var shownFirstFrame = false

    // 连接代际：旧连接的迟到回调（尤其是 onClosed）不能影响新连接的状态。
    private var generation = 0
    private var wantConnection = false
    private var reconnectAttempts = 0
    private val handler = Handler(Looper.getMainLooper())

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_vnc)
        view = findViewById(R.id.vnc_view)
        status = findViewById(R.id.vnc_status)
        title = findViewById(R.id.vnc_title)
        title.text = intent.getStringExtra(EXTRA_TITLE).orEmpty()

        findViewById<View>(R.id.vnc_close).setOnClickListener { finish() }
        findViewById<View>(R.id.vnc_keyboard).setOnClickListener { toggleKeyboard() }
        // 触控（点哪点哪）与触摸板（滑动移光标）切换；物理鼠标不受影响。
        val mouse = findViewById<TextView>(R.id.vnc_mouse)
        mouse.setOnClickListener {
            val on = view.toggleTouchpad()
            mouse.text = getString(if (on) R.string.vnc_mouse_direct else R.string.vnc_mouse_touchpad)
        }
        // 屏幕按键条：不依赖输入法，中文输入法下也能敲控制键
        val keys = mapOf(
            R.id.key_esc to 0xff1b, R.id.key_tab to 0xff09,
            R.id.key_left to 0xff51, R.id.key_up to 0xff52,
            R.id.key_down to 0xff54, R.id.key_right to 0xff53,
            R.id.key_enter to 0xff0d,
        )
        keys.forEach { (id, sym) ->
            findViewById<View>(id).setOnClickListener { view.sendKeysym(sym) }
        }
        // 工具条按钮不可获焦，画面是唯一的焦点目标（硬件按键靠它）。
        // 画面默认不是「文本编辑器」，聚焦不会自动弹输入法；键盘由工具条显式打开。
        view.isFocusableInTouchMode = true
        view.post { view.requestFocus() }
    }

    override fun onStart() {
        super.onStart()
        wantConnection = true
        reconnectAttempts = 0
        connect()
    }

    override fun onStop() {
        wantConnection = false
        handler.removeCallbacksAndMessages(null)
        disconnect()
        super.onStop()
    }

    /** 物理键盘事件只发给有焦点的 View：窗口重新获得焦点时把焦点还给画面。 */
    override fun onWindowFocusChanged(hasFocus: Boolean) {
        super.onWindowFocusChanged(hasFocus)
        if (hasFocus) view.post { view.requestFocus() }
    }

    private fun connect() {
        if (!wantConnection || client != null) return
        val host = intent.getStringExtra(EXTRA_HOST).orEmpty()
        val port = intent.getIntExtra(EXTRA_PORT, 0)
        if (host.isEmpty() || port <= 0) {
            status.visibility = View.VISIBLE
            status.text = getString(R.string.vnc_disconnected_reason, "no endpoint")
            return
        }
        val gen = ++generation
        shownFirstFrame = false
        status.visibility = View.VISIBLE
        status.text = getString(
            if (reconnectAttempts == 0) R.string.vnc_connecting else R.string.vnc_reconnecting,
        )
        // 每个连接一个带代际的监听器：断开旧连接时它迟到的 onClosed 会被丢弃。
        val listener = object : VncClient.Listener {
            override fun onSize(width: Int, height: Int, name: String) {
                if (gen != generation) return
                runOnUiThread { if (gen == generation) view.updateSize(width, height) }
            }

            override fun onFrame(bitmap: Bitmap) {
                if (gen != generation) return
                runOnUiThread {
                    if (gen != generation) return@runOnUiThread
                    reconnectAttempts = 0
                    view.updateFrame(bitmap)
                    if (!shownFirstFrame) {
                        shownFirstFrame = true
                        status.visibility = View.GONE
                    }
                }
            }

            override fun onClosed(reason: String?) {
                if (gen != generation) return
                runOnUiThread {
                    if (gen != generation) return@runOnUiThread
                    Log.i(TAG, "vnc closed: ${reason ?: "normal"}")
                    client = null
                    if (!wantConnection || isFinishing || isDestroyed) return@runOnUiThread
                    status.visibility = View.VISIBLE
                    if (reconnectAttempts >= MAX_RECONNECT) {
                        status.text = if (reason.isNullOrBlank()) {
                            getString(R.string.vnc_disconnected)
                        } else {
                            getString(R.string.vnc_disconnected_reason, reason)
                        }
                    } else {
                        status.text = getString(R.string.vnc_reconnecting)
                        scheduleReconnect()
                    }
                }
            }
        }
        Log.i(TAG, "connecting $host:$port (attempt ${reconnectAttempts + 1})")
        val c = VncClient(host, port, listener)
        view.attach(c)
        client = c
        c.start()
    }

    private fun scheduleReconnect() {
        val delay = minOf(3000L, 300L shl minOf(reconnectAttempts, 4))
        reconnectAttempts++
        Log.i(TAG, "reconnect #$reconnectAttempts in ${delay}ms")
        handler.postDelayed({
            if (wantConnection) connect()
        }, delay)
    }

    private fun disconnect() {
        // 先作废代际，旧连接随后的 onClosed 不会再触发重连。
        generation++
        val c = client
        client = null
        c?.stop()
    }

    private fun toggleKeyboard() {
        val imm = getSystemService(Context.INPUT_METHOD_SERVICE) as InputMethodManager
        if (!view.hasFocus()) view.requestFocus()
        if (imeVisible()) {
            view.textInputWanted = false
            hideKeyboard()
        } else {
            view.textInputWanted = true
            view.post { imm.showSoftInput(view, InputMethodManager.SHOW_IMPLICIT) }
        }
    }

    /** 按窗口可见区域判断输入法是否真的占着屏幕（比自己记账可靠）。 */
    private fun imeVisible(): Boolean {
        val visible = android.graphics.Rect()
        view.getWindowVisibleDisplayFrame(visible)
        val screen = view.rootView.height
        return screen > 0 && visible.bottom < screen * 0.75
    }

    private fun hideKeyboard() {
        val imm = getSystemService(Context.INPUT_METHOD_SERVICE) as InputMethodManager
        imm.hideSoftInputFromWindow(view.windowToken, 0)
    }


    companion object {
        private const val TAG = "abox-vnc"
        private const val MAX_RECONNECT = 5

        const val EXTRA_HOST = "vnc_host"
        const val EXTRA_PORT = "vnc_port"
        const val EXTRA_TITLE = "vnc_title"

        fun intent(ctx: Context, host: String, port: Int, title: String): Intent =
            Intent(ctx, VncActivity::class.java)
                .putExtra(EXTRA_HOST, host)
                .putExtra(EXTRA_PORT, port)
                .putExtra(EXTRA_TITLE, title)
    }
}
