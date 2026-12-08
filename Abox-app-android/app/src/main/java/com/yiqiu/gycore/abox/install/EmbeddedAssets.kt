package com.yiqiu.gycore.abox.install

import android.content.Context
import java.io.ByteArrayOutputStream
import java.io.File

/** APK 里内置的安装资产：只有 abox 二进制（由 make 阶段拷进 assets/）。 */
class EmbeddedAssets(private val context: Context) {

    /** 整包读进内存，只在实际写入时用（几十 MB，状态检查别调它）。 */
    fun binary(): ByteArray? = read(ABOX_ASSET)

    /** 二进制有没有真的打进包里（debug 构建漏跑 make 时是 false）。 */
    fun hasBinary(): Boolean = runCatching { context.assets.open(ABOX_ASSET).close() }.isSuccess

    /**
     * 内置二进制的版本线。
     *
     * 模块 zip 删了，module.prop 里的 version= 也就没了来源；APK 的 versionName 与
     * cmd/abox/main.go 的 VERSION 同源（见 app/build.gradle 的注释），拿它当内置版本。
     */
    fun version(): String = runCatching {
        context.packageManager.getPackageInfo(context.packageName, 0).versionName.orEmpty()
    }.getOrDefault("")

    /**
     * 把内置二进制原样导出到 App 自己的 cacheDir，返回该文件；资产缺失返回 null。
     *
     * 应用私有目录不需要 root 就能写，root 那边只要 mv 一次。落点换 abox 时不能 cp 覆盖：
     * daemon 通过 /proc/self/exe 认自己，原地覆盖会把它变成 (deleted)。
     */
    fun stageToCache(): File? = runCatching {
        val dst = File(context.cacheDir, STAGE_NAME)
        context.assets.open(ABOX_ASSET).use { input -> dst.outputStream().use { input.copyTo(it) } }
        if (dst.length() == 0L) {
            dst.delete()
            return null
        }
        dst
    }.getOrNull()

    private fun read(name: String): ByteArray? = runCatching {
        context.assets.open(name).use { input ->
            val buf = ByteArrayOutputStream()
            input.copyTo(buf)
            buf.toByteArray()
        }
    }.getOrNull()

    companion object {
        const val ABOX_ASSET = "abox"
        private const val STAGE_NAME = "abox-staged"
    }
}
