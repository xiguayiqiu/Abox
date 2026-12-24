package com.yiqiu.gycore.abox.core

/**
 * App 要求的最低 abox 二进制版本。
 *
 * 装 App 不会自动换掉设备上那个 `/data/local/abox/bin/abox`——它可能是几个月前装的，
 * 覆盖安装 App 只换 APK，二进制得靠「重装 abox 二进制」那一步才会更新。于是
 * 「装了新 App，行为却还是旧的」成了固定坑：新命令（`rootfs`、`resize`、`-fd`）在旧二进制上
 * 根本不存在，界面点了只是静默失败。
 *
 * 所以 App 依赖新命令时就抬这个号，界面据此提示重装。
 */
object AboxCompat {

    const val MIN_ABOX_VERSION = "v0.3.8.4"

    /**
     * 版本低于要求就算旧。认不出版本号时**不算旧**：
     * 二进制不存在是安装卡片管的事，这里再弹一次只会变成两个来源不明的窗口。
     */
    fun tooOld(versionText: String): Boolean {
        val v = Versions.parse(versionText)
        if (v.isBlank() || !v.any { it.isDigit() }) return false
        return Versions.cmp(v, MIN_ABOX_VERSION) < 0
    }
}
