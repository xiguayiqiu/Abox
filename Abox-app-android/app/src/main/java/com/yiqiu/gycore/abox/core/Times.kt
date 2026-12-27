package com.yiqiu.gycore.abox.core

import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import java.util.TimeZone

/**
 * 全 App 统一使用上海时区（东八区，1991 年后无夏令时，恒定 UTC+8），
 * 不受设备系统时区影响。存储仍用 RFC3339 UTC，展示一律换算到此时区。
 */
const val APP_TIME_ZONE_ID = "Asia/Shanghai"
val appTimeZone: TimeZone = TimeZone.getTimeZone(APP_TIME_ZONE_ID)

/** 在 Application.onCreate 最前面调用，锁死 JVM 默认时区，覆盖所有隐式取默认时区的地方。 */
fun lockAppTimeZone() {
    TimeZone.setDefault(appTimeZone)
}

/**
 * 把存下来的 UTC 时间戳（`2026-12-08T04:09:30Z`）换成上海时间给人看。
 *
 * 直接甩一个带 `Z` 的 UTC 串，读的人得自己心算时差；这台机器上的用户全在东八区。
 * 解析不了就原样返回——一个显示用的时间戳不该把整页搞坏，也不该在这里悄悄换成「未知」，
 * 那样会把「同意过」这件事实显示成没同意过。
 */
fun shanghaiTime(isoUtc: String): String {
    if (isoUtc.isEmpty()) return isoUtc
    val parsed: Date? = runCatching {
        SimpleDateFormat("yyyy-MM-dd'T'HH:mm:ss'Z'", Locale.US)
            .apply { timeZone = TimeZone.getTimeZone("UTC") }
            .parse(isoUtc)
    }.getOrNull() ?: return isoUtc
    val shown = SimpleDateFormat("yyyy-MM-dd HH:mm", Locale.US)
        .apply { timeZone = appTimeZone }
        .format(parsed)
    // 标出偏移：Asia/Shanghai 不分夏令时，恒定 +8，写死比再查一遍时区表清楚
    return "$shown UTC+8"
}
