package com.yiqiu.gycore.abox.terminal

import android.app.Activity
import android.content.Context
import android.content.res.Configuration
import android.view.KeyEvent
import android.view.WindowManager
import android.view.inputmethod.InputMethodManager

/**
 * 全局「外接 / scrcpy / adb 键盘」状态与软键盘抑制。
 *
 * 放在 terminal 模块（app 依赖 terminal），终端页与所有 Compose 页面共用同一份状态：
 * 在终端里敲过一次键盘后切到设置页，也不会因为跨 Activity / 模块而漏判、又弹出软键盘。
 *
 * 识别外部输入的两个信号：
 *  - [hasPhysicalKeyboard]：`Configuration.keyboard != NOKEYS`，覆盖 OTG / 蓝牙 /
 *    scrcpy `--keyboard=uhid` 注册的虚拟 HID 键盘；
 *  - [onKeyEvent]：收到不带 `FLAG_SOFT_KEYBOARD` 的按键，覆盖 scrcpy 默认 ADB 注入
 *    （`source=0` / `deviceId=-1`）与 `adb input keyevent`——它们都不改变 Configuration.keyboard。
 *    音量键排除：触屏设备上被本 App 复用成终端侧边栏开关，不代表接了键盘。
 *
 * 抑制手段：给窗口加 `FLAG_ALT_FOCUSABLE_IM`（窗口声明自己配合硬件键盘，Compose /
 * EditText 聚焦时系统不再自动弹软键盘），并主动收起已经弹出的软键盘。纯触屏时清除
 * 该 flag，输入框照常弹软键盘。
 */
object ExternalKeyboard {
    /** 最近一次外部按键后多久内仍抑制软键盘：覆盖「点一下输入框再继续敲键盘」的间隙。 */
    const val GRACE_MS = 5 * 60_000L

    private var lastKeyAt = 0L

    /**
     * 用户在终端顶栏手动打开的「软键盘开关」：开启后无视外接 / scrcpy / adb 键盘抑制，
     * 允许触摸终端弹软键盘。单例状态由终端页与 Compose 页面共享，随偏好持久化。
     */
    @Volatile
    var softKeyboardEnabled: Boolean = false

    /**
     * 在 Activity 的 `dispatchKeyEvent` 中调用。记录外部按键时间，返回是否判定为外部按键。
     * 软键盘打字走 `InputConnection.commitText`，不经过这里；个别 IME 回发的按键带
     * `FLAG_SOFT_KEYBOARD`，据此排除，避免触屏用户在输入框打字被误判成外接键盘。
     */
    fun onKeyEvent(event: KeyEvent): Boolean {
        if (event.action != KeyEvent.ACTION_DOWN) return false
        if (event.flags and KeyEvent.FLAG_SOFT_KEYBOARD != 0) return false
        val code = event.keyCode
        if (code == KeyEvent.KEYCODE_VOLUME_UP || code == KeyEvent.KEYCODE_VOLUME_DOWN) return false
        lastKeyAt = System.currentTimeMillis()
        return true
    }

    /** 是否连接了物理 / HID 键盘。`Configuration.keyboard` 是系统综合所有输入设备的权威判定。 */
    fun hasPhysicalKeyboard(context: Context): Boolean =
        context.resources.configuration.keyboard != Configuration.KEYBOARD_NOKEYS

    /** 是否抑制软键盘：用户手动开了软键盘开关就不抑制；否则接了物理键盘或最近用过 scrcpy / adb。 */
    fun shouldSuppress(context: Context): Boolean =
        !softKeyboardEnabled &&
            (hasPhysicalKeyboard(context) || System.currentTimeMillis() - lastKeyAt < GRACE_MS)

    /** 按当前状态刷新窗口 flag；抑制时收起已弹出的软键盘。 */
    fun apply(activity: Activity) {
        val flag = WindowManager.LayoutParams.FLAG_ALT_FOCUSABLE_IM
        if (shouldSuppress(activity)) {
            activity.window.addFlags(flag)
            hide(activity)
        } else {
            activity.window.clearFlags(flag)
        }
    }

    /** 收起当前窗口的软键盘（不需要焦点在输入框上）。 */
    fun hide(activity: Activity) {
        val imm = activity.getSystemService(Context.INPUT_METHOD_SERVICE) as? InputMethodManager ?: return
        val token = activity.currentFocus?.windowToken ?: activity.window.decorView.windowToken
        imm.hideSoftInputFromWindow(token, 0)
    }
}
