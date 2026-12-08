package com.yiqiu.gycore.abox.terminal

import androidx.appcompat.app.AppCompatDelegate
import androidx.core.os.LocaleListCompat

/**
 * 界面语言走 Android 的 per-app locales，不在 SharedPreferences 里另存一份，避免两处标准不一致：
 * 唯一真相就是 AppCompatDelegate 当前的 locale，设置页显示的也是它。
 *
 * - system：空列表，跟随系统语言；
 * - zh / en：显式指定；
 * - 持久化交给系统（Android 13+）和 manifest 里的 autoStoreLocales（13 以下），
 *   所以进程重启后不需要任何 Activity 再「补设一次」；
 * - 切换后系统会带着新配置重建 Activity，界面不用自己 recreate。
 */
object Language {
    const val SYSTEM = "system"
    const val ZH = "zh"
    const val EN = "en"

    fun current(): String {
        val locales = AppCompatDelegate.getApplicationLocales()
        if (locales.isEmpty) return SYSTEM
        return when (locales[0]?.language) {
            "zh" -> ZH
            "en" -> EN
            else -> SYSTEM
        }
    }

    fun apply(language: String) {
        AppCompatDelegate.setApplicationLocales(
            when (language) {
                ZH -> LocaleListCompat.forLanguageTags("zh-CN")
                EN -> LocaleListCompat.forLanguageTags("en-US")
                else -> LocaleListCompat.getEmptyLocaleList()
            }
        )
    }
}
