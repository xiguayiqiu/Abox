package com.yiqiu.gycore.abox.core

import android.content.Context

/**
 * 服务层取文案的入口。
 *
 * 原生版不再需要 Go 那套 messages.go + uiLang 回写：getString 走的本来就是
 * 当前 per-app locale，界面语言一切换，服务返回的消息自动跟着变。
 */
class Tr(private val context: Context) {
    operator fun get(id: Int): String = context.getString(id)

    operator fun get(id: Int, vararg args: Any?): String = context.getString(id, *args)
}
