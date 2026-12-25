package com.yiqiu.gycore.abox

import android.content.res.Configuration
import android.os.Bundle
import android.view.KeyEvent
import android.view.View
import android.view.ViewTreeObserver
import androidx.appcompat.app.AppCompatActivity
import androidx.core.view.ViewCompat
import androidx.core.view.WindowInsetsCompat
import com.yiqiu.gycore.abox.terminal.ExternalKeyboard

/**
 * 全 App 所有页面的基类：统一在「外接 / scrcpy / adb 键盘」下抑制软键盘。
 *
 * 上一版只在终端页（TerminalActivity）做了抑制，设置页等 Compose 界面的 OutlinedTextField
 * 聚焦时由 Compose 自己请求 IME，根本不走终端页的判断，所以接了物理键盘或用 scrcpy 时
 * 依旧弹软键盘。现在把抑制下沉到窗口级，三层配合：
 *  - 抑制态给窗口加 FLAG_ALT_FOCUSABLE_IM，阻止系统「自动」弹软键盘；
 *  - 焦点变化 / Compose 请求 IME 导致软键盘窗口出现时，onGlobalLayout 立即 hide 收起
 *    （Compose 的 OutlinedTextField 是显式 showSoftInput，单靠 flag 挡不住）；
 *  - dispatchKeyEvent 收到不带 FLAG_SOFT_KEYBOARD 的按键即记为外部键盘并收起软键盘。
 * 状态存在 [ExternalKeyboard] 单例里，终端页与所有 Compose 页面共享。
 *
 * 纯触屏时不加 flag、不装压制，输入框照常弹软键盘，不影响触屏输入。
 */
abstract class BaseActivity : AppCompatActivity() {

    private var guardInstalled = false

    private val focusListener = ViewTreeObserver.OnGlobalFocusChangeListener { _, _ ->
        if (ExternalKeyboard.shouldSuppress(this)) ExternalKeyboard.hide(this)
    }

    private val layoutListener = ViewTreeObserver.OnGlobalLayoutListener {
        if (ExternalKeyboard.shouldSuppress(this)) ExternalKeyboard.hide(this)
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        ExternalKeyboard.apply(this)
        // 等 content view 装好后再挂全局监听：Compose 的 OutlinedTextField 拿焦点时
        // 会显式调用 showSoftInput，FLAG_ALT_FOCUSABLE_IM 只能挡隐式，需要这里兜底收起。
        window.decorView.post { installImeGuard() }
    }

    private fun installImeGuard() {
        if (guardInstalled) return
        guardInstalled = true
        // insets 监听覆盖「输入法窗口出现」这个最可靠的信号：
        // ViewTreeObserver 的 focus/layout 回调在 Compose 下不一定逐帧触发，
        // 而软键盘一旦显示必然带来 ime() insets 变化。
        ViewCompat.setOnApplyWindowInsetsListener(window.decorView) { v, insets ->
            if (ExternalKeyboard.shouldSuppress(this) &&
                insets.isVisible(WindowInsetsCompat.Type.ime())
            ) {
                v.post { ExternalKeyboard.hide(this) }
            }
            insets
        }
        window.decorView.viewTreeObserver.addOnGlobalFocusChangeListener(focusListener)
        window.decorView.viewTreeObserver.addOnGlobalLayoutListener(layoutListener)
    }

    override fun onResume() {
        super.onResume()
        ExternalKeyboard.apply(this)
    }

    override fun onConfigurationChanged(newConfig: Configuration) {
        super.onConfigurationChanged(newConfig)
        // 热插拔 OTG / 蓝牙 / scrcpy UHID 键盘时 configChanges 走这里
        ExternalKeyboard.apply(this)
    }

    override fun dispatchKeyEvent(event: KeyEvent): Boolean {
        if (ExternalKeyboard.onKeyEvent(event)) {
            ExternalKeyboard.apply(this)
        }
        return super.dispatchKeyEvent(event)
    }
}
