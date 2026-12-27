package com.yiqiu.gycore.abox.core

import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import kotlinx.coroutines.channels.BufferOverflow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.asSharedFlow

/** 一行安装/更新日志，替代 Wails 的 install:log 事件。 */
data class LogLine(
    val session: String,
    val kind: String,
    val text: String,
    val ts: String,
)

/**
 * 进程内日志总线：session 区分 install / uninstall / legacy / reboot / update / cloud，
 * 界面按当前 session 过滤，行为与 Vue 侧 install:log 一致。
 */
class LogBus {
    private val fmt = SimpleDateFormat("HH:mm:ss", Locale.US)
        .apply { timeZone = appTimeZone }
    private val _lines = MutableSharedFlow<LogLine>(
        replay = 0,
        extraBufferCapacity = 512,
        onBufferOverflow = BufferOverflow.DROP_OLDEST,
    )
    val lines = _lines.asSharedFlow()

    fun emit(session: String, kind: String, text: String) {
        _lines.tryEmit(LogLine(session, kind, text, fmt.format(Date())))
    }
}
