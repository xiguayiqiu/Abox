package com.yiqiu.gycore.abox.ui.screens

import androidx.annotation.StringRes
import com.yiqiu.gycore.abox.ProgramHelpActivity
import com.yiqiu.gycore.abox.R

/** 帮助主题分组：列表按组归类，减少一长串同类卡片的视觉疲劳。 */
enum class HelpGroup(@StringRes val title: Int) {
    INSTALL(R.string.help_group_install),
    RUNTIME(R.string.help_group_runtime),
    NETWORK(R.string.help_group_network),
    ISOLATION(R.string.help_group_isolation),
    HARDWARE(R.string.help_group_hardware),
    SETTINGS(R.string.help_group_settings),
}

/**
 * 帮助条目：列表页只显示问题，正文在 HelpDetailActivity 里。
 *
 * 列表与详情共用这一张表，避免两边各写一份、改一处漏一处。
 */
data class HelpTopic(
    @StringRes val q: Int,
    @StringRes val a: Int,
    @StringRes val cmd: Int? = null,
    // 正文/命令之后的补充段落（目前只有「为什么会有 arun」用到）。
    @StringRes val extra: Int? = null,
    // 讲不完的题目跳独立参考页：more 是按钮文案，target 是那个 Activity。
    @StringRes val more: Int? = null,
    val target: Class<*>? = null,
    val group: HelpGroup = HelpGroup.SETTINGS,
)

/**
 * 只收这台设备上真发生过的问题与已经写进 LOG.md 的「接受下来的限制」，
 * 不写通用 FAQ——讲不清原因的条目只会让人更不信这个界面。
 */
val HELP_TOPICS = listOf(
    HelpTopic(R.string.help_item1_q, R.string.help_item1_a, R.string.help_item1_cmd, group = HelpGroup.INSTALL),
    HelpTopic(R.string.help_item2_q, R.string.help_item2_a, group = HelpGroup.INSTALL),
    HelpTopic(R.string.help_item3_q, R.string.help_item3_a, group = HelpGroup.INSTALL),
    HelpTopic(R.string.help_item4_q, R.string.help_item4_a, group = HelpGroup.NETWORK),
    HelpTopic(R.string.help_item5_q, R.string.help_item5_a, group = HelpGroup.ISOLATION),
    HelpTopic(R.string.help_item6_q, R.string.help_item6_a, group = HelpGroup.INSTALL),
    HelpTopic(R.string.help_item7_q, R.string.help_item7_a, group = HelpGroup.SETTINGS),
    HelpTopic(R.string.help_item8_q, R.string.help_item8_a, group = HelpGroup.SETTINGS),
    HelpTopic(R.string.help_item9_q, R.string.help_item9_a, group = HelpGroup.SETTINGS),
    HelpTopic(R.string.help_item10_q, R.string.help_item10_a, group = HelpGroup.SETTINGS),
    HelpTopic(R.string.help_item11_q, R.string.help_item11_a, R.string.help_item11_cmd, group = HelpGroup.RUNTIME),
    HelpTopic(R.string.help_item12_q, R.string.help_item12_a, group = HelpGroup.INSTALL),
    HelpTopic(R.string.help_item13_q, R.string.help_item13_a, group = HelpGroup.SETTINGS),
    HelpTopic(R.string.help_item14_q, R.string.help_item14_a,
        extra = R.string.help_item14_why, more = R.string.help_item14_more,
        target = ProgramHelpActivity::class.java, group = HelpGroup.RUNTIME),
    HelpTopic(R.string.help_item15_q, R.string.help_item15_a, group = HelpGroup.HARDWARE),
    HelpTopic(R.string.help_item16_q, R.string.help_item16_a, group = HelpGroup.ISOLATION),
    HelpTopic(R.string.help_item17_q, R.string.help_item17_a, group = HelpGroup.ISOLATION),
    HelpTopic(R.string.help_item18_q, R.string.help_item18_a, group = HelpGroup.RUNTIME),
    HelpTopic(R.string.help_item19_q, R.string.help_item19_a, group = HelpGroup.HARDWARE),
    HelpTopic(R.string.help_item20_q, R.string.help_item20_a, group = HelpGroup.HARDWARE),
    HelpTopic(R.string.help_item21_q, R.string.help_item21_a, R.string.help_item21_cmd, group = HelpGroup.NETWORK),
    HelpTopic(R.string.help_item22_q, R.string.help_item22_a, group = HelpGroup.RUNTIME),
    HelpTopic(R.string.help_item23_q, R.string.help_item23_a, group = HelpGroup.NETWORK),
    HelpTopic(R.string.help_item24_q, R.string.help_item24_a, group = HelpGroup.ISOLATION),
    HelpTopic(R.string.help_item25_q, R.string.help_item25_a, R.string.help_item25_cmd, group = HelpGroup.RUNTIME),
    HelpTopic(R.string.help_item26_q, R.string.help_item26_a, R.string.help_item26_cmd, group = HelpGroup.RUNTIME),
    HelpTopic(R.string.help_item27_q, R.string.help_item27_a, R.string.help_item27_cmd, group = HelpGroup.HARDWARE),
)

/** 按问题资源 id 找回条目；详情页的 Intent 带的就是它。 */
fun helpTopicFor(@StringRes q: Int): HelpTopic? = HELP_TOPICS.firstOrNull { it.q == q }
