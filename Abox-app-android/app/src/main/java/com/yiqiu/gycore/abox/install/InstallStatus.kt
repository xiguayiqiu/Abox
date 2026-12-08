package com.yiqiu.gycore.abox.install

/** 安装卡片需要的设备状态：落点二进制、PATH 链接、旧模块残留。 */
data class InstallStatus(
    var suOk: Boolean = false,
    /** 落点（/data/local/abox/bin/abox）存在且可执行。 */
    var installed: Boolean = false,
    var binPath: String = "",
    /** 本 App 建的、指向落点的 PATH 软链接（`<链接路径> <目标>`）。 */
    val linkPaths: MutableList<String> = mutableListOf(),
    /** 检测到的旧模块目录（只读探测，不清理就一直在）。 */
    val legacyModulePaths: MutableList<String> = mutableListOf(),
    var legacyModulePresent: Boolean = false,
    /** 除模块外的旧落点残留（/data/adb/abox/bin、/data/local/tmp 等）。 */
    val legacyBinaries: MutableList<String> = mutableListOf(),
    val managers: MutableList<String> = mutableListOf(),
    var aboxVersion: String = "",
    var embeddedVersion: String = "",
    var hasEmbedded: Boolean = false,
    var suResolved: String = "",
    var suProbeLog: String = "",
    var error: String = "",
)
