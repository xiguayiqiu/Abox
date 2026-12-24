package com.yiqiu.gycore.abox.core

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

/**
 * 与 Wails 版 settings.json 同文件名、同键名：覆盖安装后老设置直接可用，
 * 不需要迁移代码。uiLang 那个字段是给 Go 侧出文案用的补丁，原生版由系统
 * per-app locales 决定，已经删掉。
 */
@Serializable
data class Settings(
    @SerialName("aboxPath") val aboxPath: String = "",
    @SerialName("useSu") val useSu: Boolean = true,
    @SerialName("suPath") val suPath: String = "",
    @SerialName("aboxHome") val aboxHome: String = "",
    @SerialName("theme") val theme: String = "system",
    /** 亮色模式的主题色：default / green / blue / orange。与 theme 独立（theme 管明暗，themeColor 管色板）。 */
    @SerialName("themeColor") val themeColor: String = "default",
    @SerialName("language") val language: String = "system",
    @SerialName("defaultNet") val defaultNet: Boolean = true,
    /** 新建容器默认开启硬件连接（abox start --open-dev）。 */
    @SerialName("defaultOpenDev") val defaultOpenDev: Boolean = false,
    @SerialName("defaultDns") val defaultDns: String = "",
    @SerialName("welcomeDone") val welcomeDone: Boolean = false,
    @SerialName("agreedAt") val agreedAt: String = "",
) {
    companion object {
        fun defaults() = Settings()
    }
}
