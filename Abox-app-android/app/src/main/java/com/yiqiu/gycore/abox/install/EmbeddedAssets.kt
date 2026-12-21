package com.yiqiu.gycore.abox.install

import android.content.Context
import com.yiqiu.gycore.abox.core.Paths
import java.io.ByteArrayOutputStream
import java.io.File

/** APK 里内置的安装资产：abox 二进制，以及要装进容器的 arun（都由 make 阶段拷进 assets/）。 */
class EmbeddedAssets(private val context: Context) {

    /** 整包读进内存，只在实际写入时用（几十 MB，状态检查别调它）。 */
    fun binary(): ByteArray? = read(ABOX_ASSET)

    /** 二进制有没有真的打进包里（debug 构建漏跑 make 时是 false）。 */
    fun hasBinary(): Boolean = runCatching { context.assets.open(ABOX_ASSET).close() }.isSuccess

    /**
     * 内置二进制的版本线。
     *
     * 读 make 阶段随 APK 打进来的 abox.version（内容就是 cmd/abox/main.go 的 VERSION）；
     * 模块 zip 删了，module.prop 里的 version= 也就没了来源。旧 APK 没有这份标记时
     * 回退到 APK 的 versionName——它带 App 修订号 +pN，但 abox 版本比较会忽略这一段，
     * 所以不会因此把「内置的 App 版本（带 +pN）」当成另一个 abox 版本。
     */
    fun version(): String {
        val embedded = read(ABOX_ASSET_VERSION)?.toString(Charsets.UTF_8).orEmpty().trim()
        if (embedded.isNotEmpty()) return embedded
        return runCatching {
            context.packageManager.getPackageInfo(context.packageName, 0).versionName.orEmpty()
        }.getOrDefault("")
    }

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

    /** 内置 arun（容器内的服务管理器）导出到 cacheDir；没打进来时返回 null。 */
    fun stageArunToCache(): File? = runCatching {
        val dst = File(context.cacheDir, ARUN_STAGE_NAME)
        context.assets.open(ARUN_ASSET).use { input -> dst.outputStream().use { input.copyTo(it) } }
        if (dst.length() == 0L) {
            dst.delete()
            return null
        }
        dst
    }.getOrNull()

    /**
     * 内置 arun 自己的版本线（它和 abox 同号但独立演进）。
     *
     * 单独记一个文件而不是问 `arun version`：装进容器后要判断「版本变了没」，
     * 一次 su 往返比在容器里跑二进制便宜，而且容器可能压根没在跑。
     */
    fun arunVersion(): String = runCatching {
        val text = read(ARUN_ASSET_VERSION)?.toString(Charsets.UTF_8).orEmpty()
        text.trim()
    }.getOrDefault("")

    /**
     * 把任意内置资产导出到 cacheDir，供 root 侧 mv 一次；资产不在就返回 null。
     *
     * 手册页走这里：旧 APK 或只跑了 `make android` 时 assets/ 里没有它们，
     * 装 arun 的动作不该因此整体失败——少一份手册页和少一个二进制是两个量级的问题。
     */
    fun stageAsset(asset: String, stageName: String): File? = runCatching {
        val dst = File(context.cacheDir, stageName)
        context.assets.open(asset).use { input -> dst.outputStream().use { input.copyTo(it) } }
        if (dst.length() == 0L) {
            dst.delete()
            return null
        }
        dst
    }.getOrNull()

    fun hasArunMan(): Boolean = runCatching { context.assets.open(ARUN_MAN_ASSET).close() }.isSuccess

    /** 资产有没有真的打进包里（没跑 `make qemu` 的构建是 false）。 */
    fun hasAsset(asset: String): Boolean = runCatching { context.assets.open(asset).close() }.isSuccess

    /** 内置的 QEMU 运行时压缩包在不在包里。 */
    fun hasQemu(): Boolean = hasAsset(Paths.QEMU_ASSET)

    /**
     * 把内置资产直接写到 App 私有目录里的目标文件并加执行位。
     *
     * 应用 uid 对自己的数据目录可写，不需要 su。
     * 写坏（资产缺失或写出 0 字节）返回 false，目标文件一并删掉。
     */
    fun writeTo(asset: String, dst: File): Boolean = runCatching {
        dst.parentFile?.mkdirs()
        context.assets.open(asset).use { input -> dst.outputStream().use { input.copyTo(it) } }
        if (dst.length() == 0L) {
            dst.delete()
            return false
        }
        dst.setExecutable(true, false)
        true
    }.getOrDefault(false)

    /** 直接开一个资产流，给 runStreaming 那种「不整包读进内存」的落地方式用。 */
    fun openAsset(asset: String): java.io.InputStream? = runCatching { context.assets.open(asset) }.getOrNull()

    companion object {
        const val ABOX_ASSET = "abox"
        const val ARUN_ASSET = "arun"
        const val ARUN_MAN_ASSET = "arun.8.gz"
        const val ARUN_DOC_ZH_ASSET = "arun.zh.txt"
        /** QEMU 运行时压缩包导出到 cacheDir 时的文件名（资产名走 Paths.QEMU_ASSET）。 */
        const val QEMU_STAGE_NAME = "qemu-staged.tar.gz"
        private const val ABOX_ASSET_VERSION = "abox.version"
        private const val ARUN_ASSET_VERSION = "arun.version"
        private const val STAGE_NAME = "abox-staged"
        private const val ARUN_STAGE_NAME = "arun-staged"
    }
}
