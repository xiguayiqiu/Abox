package com.yiqiu.gycore.abox.terminal

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.os.Environment
import java.io.File

/**
 * 用户自放背景图：`/storage/emulated/0/Abox/Background/` 里的 png/jpg。
 *
 * 偏好里直接存绝对路径，空串就是「不用背景图」——背景只有一个，不像字体那样需要
 * 和内置项区分前缀。解码按最长边降采样到 [MAX_SIDE]：手机屏幕用不了 4000px 原图，
 * 原样解出来一张就是几十 MB 常驻内存。
 */
object UserImages {

    private val SUFFIXES = setOf("png", "jpg", "jpeg")

    /** 解码上限（像素）。再大的图先降采样，绘制时按视图尺寸缩放。 */
    private const val MAX_SIDE = 1920

    val dir: File by lazy { File(Environment.getExternalStorageDirectory(), "Abox/Background") }

    val path: String get() = dir.absolutePath

    fun list(): List<File> = runCatching {
        dir.listFiles { f -> f.isFile && f.extension.lowercase() in SUFFIXES }
            ?.sortedBy { it.name.lowercase() } ?: emptyList()
    }.getOrDefault(emptyList())

    fun exists(key: String): Boolean = key.isNotEmpty() && File(key).isFile

    fun label(key: String): String =
        File(key).nameWithoutExtension.replace('_', ' ').trim().ifEmpty { key }

    private val cache = HashMap<String, Bitmap>()

    /** 解码并缓存；路径或文件时间变了会自动重解。失败返回 null（调用方按「无背景」处理）。 */
    fun bitmap(key: String): Bitmap? {
        if (key.isEmpty()) return null
        val file = File(key)
        if (!file.isFile) return null
        val id = "${file.absolutePath}|${file.lastModified()}"
        cache[id]?.let { return it }
        val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        runCatching { BitmapFactory.decodeFile(file.absolutePath, bounds) }
        if (bounds.outWidth <= 0 || bounds.outHeight <= 0) return null
        val sample = sampleSizeFor(bounds.outWidth, bounds.outHeight)
        val opts = BitmapFactory.Options().apply {
            inSampleSize = sample
            inPreferredConfig = Bitmap.Config.ARGB_8888
        }
        val bmp = runCatching { BitmapFactory.decodeFile(file.absolutePath, opts) }.getOrNull() ?: return null
        cache[id] = bmp
        return bmp
    }

    /** 2 的幂次降采样，落点尽量贴近但不小于「最长边 / MAX_SIDE」。 */
    private fun sampleSizeFor(width: Int, height: Int): Int {
        var sample = 1
        while (maxOf(width, height) / (sample * 2) >= MAX_SIDE) sample *= 2
        return sample
    }
}
