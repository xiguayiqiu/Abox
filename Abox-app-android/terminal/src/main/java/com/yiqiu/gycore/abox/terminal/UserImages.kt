package com.yiqiu.gycore.abox.terminal

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.media.MediaMetadataRetriever
import android.os.Environment
import java.io.File

/**
 * 用户自放背景：`/storage/emulated/0/Abox/Background/` 里的图片与视频。
 *
 * 偏好里直接存绝对路径，空串就是「不用背景」——背景只有一个，不像字体那样需要
 * 和内置项区分前缀。图片按最长边降采样到 [MAX_SIDE] 再缓存：手机屏幕用不了 4000px 原图，
 * 原样解出来一张就是几十 MB 常驻内存。
 *
 * 视频这里只管「有哪些文件」和「第一帧」，播放走 `TextureView + MediaPlayer`
 * 在终端页做——逐帧解码成 Bitmap 再画是另一回事，那条路一帧几十毫秒，光标闪烁都跟着卡。
 */
object UserImages {

    private val IMAGE_SUFFIXES = setOf("png", "jpg", "jpeg")

    /** 能放的一律列出来，能不能播是设备解码器的事（播不了会在终端页回落到无背景）。 */
    private val VIDEO_SUFFIXES = setOf("mp4", "mkv", "webm", "mov", "3gp")

    /** 解码上限（像素）。再大的图先降采样，绘制时按视图尺寸缩放。 */
    private const val MAX_SIDE = 1920

    val dir: File by lazy { File(Environment.getExternalStorageDirectory(), "Abox/Background") }

    val path: String get() = dir.absolutePath

    /** 目录不存在就建。失败多半是没给存储权限，由调用方提示。 */
    fun ensureDir(): Boolean = dir.isDirectory || dir.mkdirs()

    private fun filesWith(suffixes: Set<String>): List<File> = runCatching {
        dir.listFiles { f -> f.isFile && f.extension.lowercase() in suffixes }
            ?.sortedBy { it.name.lowercase() } ?: emptyList()
    }.getOrDefault(emptyList())

    /** 背景图片列表（保持原语义：只给图片）。 */
    fun list(): List<File> = filesWith(IMAGE_SUFFIXES)

    fun listVideos(): List<File> = filesWith(VIDEO_SUFFIXES)

    /** 设置页那个「背景」选择器用：图片 + 视频混在一起按名字排。 */
    fun listAll(): List<File> = filesWith(IMAGE_SUFFIXES + VIDEO_SUFFIXES)

    fun isVideo(path: String): Boolean =
        path.substringAfterLast('.', "").lowercase() in VIDEO_SUFFIXES

    fun exists(path: String): Boolean = path.isNotEmpty() && File(path).isFile

    fun label(path: String): String =
        File(path).nameWithoutExtension.replace('_', ' ').trim().ifEmpty { path }

    private val cache = HashMap<String, Bitmap>()

    /** 解码并缓存；路径或文件时间变了会自动重解。失败返回 null（调用方按「无背景」处理）。 */
    fun bitmap(path: String): Bitmap? {
        if (path.isEmpty()) return null
        val file = File(path)
        if (!file.isFile) return null
        val id = "${file.absolutePath}|${file.lastModified()}"
        cache[id]?.let { return it }
        val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        runCatching { BitmapFactory.decodeFile(file.absolutePath, bounds) }
        if (bounds.outWidth <= 0 || bounds.outHeight <= 0) return null
        val opts = BitmapFactory.Options().apply {
            inSampleSize = sampleSizeFor(bounds.outWidth, bounds.outHeight)
            inPreferredConfig = Bitmap.Config.ARGB_8888
        }
        val bmp = runCatching { BitmapFactory.decodeFile(file.absolutePath, opts) }.getOrNull() ?: return null
        cache[id] = bmp
        return bmp
    }

    /**
     * 预览用的第一帧。只给设置页那块小预览画，终端里的动图不走这里。
     * 解一帧要几十毫秒，别在组合线程调，放 IO 协程里。
     */
    fun firstFrame(path: String): Bitmap? {
        if (path.isEmpty()) return null
        val file = File(path)
        if (!file.isFile) return null
        val retriever = MediaMetadataRetriever()
        return try {
            retriever.setDataSource(file.absolutePath)
            // 取 0 帧最稳：有些编码首帧时间戳不为 0，getFrameAtTime(0) 会返回 null
            retriever.frameAtTime ?: retriever.getFrameAtTime(1_000_000)
        } catch (_: Exception) {
            null
        } finally {
            runCatching { retriever.release() }
        }
    }

    /** 2 的幂次降采样，落点尽量贴近但不小于「最长边 / MAX_SIDE」。 */
    private fun sampleSizeFor(width: Int, height: Int): Int {
        var sample = 1
        while (maxOf(width, height) / (sample * 2) >= MAX_SIDE) sample *= 2
        return sample
    }
}
