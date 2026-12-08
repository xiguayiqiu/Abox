package com.yiqiu.gycore.abox.core

import androidx.appcompat.app.AppCompatDelegate
import androidx.core.os.LocaleListCompat

/**
 * 界面语言：`settings.language` 是真相，AppCompat 的 per-app locale 只是它的落地效果。
 *
 * - system：空列表，跟随系统语言；zh / en：显式指定。
 * - 持久化交给系统（Android 13+）和 manifest 里的 autoStoreLocales（13 以下）。
 *
 * 为什么不直接拿 `AppCompatDelegate.getApplicationLocales()` 当真相：那是个**非可观察**的值，
 * 界面读它就没有人通知重组；而 `setApplicationLocales` 在部分 ROM 上会静默不生效
 * （实测点「简体中文」后设置里已经写进 `language:"zh"`，可系统侧压根没记下 per-app locale，
 * 选中态还停在「跟随系统」）。用户读到的就是「选了 A 之后 A 选不了 / 切不回来」。
 * 改成以 `settings.language`（StateFlow）为准显示选中态、由它去驱动 apply，
 * 界面就永远和用户的选择一致；locale 真没生效时，至少选择不会丢，下次启动还会再同步一次。
 */
object Language {
    const val SYSTEM = "system"
    const val ZH = "zh"
    const val EN = "en"

    /** 当前生效的语言（AppCompat 侧），用于和 settings.language 对账。 */
    fun current(): String {
        val locales = AppCompatDelegate.getApplicationLocales()
        if (locales.isEmpty) return SYSTEM
        return when (locales[0]?.language) {
            "zh" -> ZH
            "en" -> EN
            else -> SYSTEM
        }
    }

    /** 幂等地把语言落到 AppCompat：已经对了就不再调用，免得白刷一次 Activity 重建。 */
    fun apply(language: String) {
        if (normalize(language) == current()) return
        AppCompatDelegate.setApplicationLocales(
            when (normalize(language)) {
                ZH -> LocaleListCompat.forLanguageTags("zh-CN")
                EN -> LocaleListCompat.forLanguageTags("en-US")
                else -> LocaleListCompat.getEmptyLocaleList()
            }
        )
    }

    /** 空值（老设置里没有这一项）按跟随系统处理，别让它变成「谁都没选中」。 */
    fun normalize(language: String): String = if (language.isEmpty()) SYSTEM else language

    /** 启动时把设置里的语言再落一次：apply 幂等，已经是那个值就什么都不做。 */
    fun syncFromSettings(stored: String) {
        apply(stored)
    }
}
