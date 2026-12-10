package com.yiqiu.gycore.abox.terminal

/**
 * `/storage/emulated/0/Abox/` 下随 App 一起准备好的用户目录。
 *
 * 全新安装后 Fonts 与 Background 都应存在：下载字体时不能只长出一个 Fonts，
 * 让人再手动建背景目录。只在已经拿到存储权限时调用；失败由调用方提示。
 */
object AboxUserDirs {

    fun ensure(): Boolean = UserFonts.ensureDir() and UserImages.ensureDir()
}
