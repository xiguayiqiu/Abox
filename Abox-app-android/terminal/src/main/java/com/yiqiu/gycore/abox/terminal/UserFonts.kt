package com.yiqiu.gycore.abox.terminal

import android.graphics.Typeface
import android.os.Environment
import java.io.File

/**
 * 用户自放字体：`/storage/emulated/0/Abox/Fonts/` 里的 ttf/otf/ttc。
 *
 * 放在 `:terminal` 模块里是因为 [TermPrefs] 要在这里把 `file:` 键换成 Typeface，而模块
 * 不依赖主应用；主应用那边只负责扫描展示。偏好存 `file:` + 绝对路径而不是文件名：
 * 同目录可能有同名不同后缀的文件，用户改名后旧偏好也应自然失效（回落默认字体）。
 */
object UserFonts {

    const val PREFIX = "file:"
    private val SUFFIXES = setOf("ttf", "otf", "ttc")

    /** 用户字体目录。getExternalStorageDirectory() 就是 /storage/emulated/0。 */
    val dir: File by lazy { File(Environment.getExternalStorageDirectory(), "Abox/Fonts") }

    val path: String get() = dir.absolutePath

    fun keyOf(file: File): String = PREFIX + file.absolutePath

    fun isUserKey(key: String): Boolean = key.startsWith(PREFIX)

    /** 目录不存在就建。失败多半是没给存储权限，由调用方提示。 */
    fun ensureDir(): Boolean = dir.isDirectory || dir.mkdirs()

    /** 按名字排序，方便和内置那几项对照着选。 */
    fun list(): List<File> = runCatching {
        dir.listFiles { f -> f.isFile && f.extension.lowercase() in SUFFIXES }
            ?.sortedBy { it.name.lowercase() } ?: emptyList()
    }.getOrDefault(emptyList())

    /** 偏好指向的文件还在不在（被删掉时 UI 要能看出来）。 */
    fun exists(key: String): Boolean = isUserKey(key) && File(key.removePrefix(PREFIX)).isFile

    fun delete(key: String): Boolean = exists(key) && File(key.removePrefix(PREFIX)).delete()

    /** 列表/标题用的展示名：去后缀、去 `[wght]` 这类可变字体标记、下划线转空格。 */
    fun label(key: String): String {
        val name = File(key.removePrefix(PREFIX)).nameWithoutExtension
        return name
            .replace(Regex("""\[[^\]]*]"""), "")
            .replace('_', ' ')
            .trim()
            .ifEmpty { key }
    }

    private val cache = HashMap<String, Typeface>()

    /**
     * 从文件构造 Typeface。按「路径 + 修改时间」缓存：覆盖下载同一个文件后修改时间会变，
     * 缓存才不会一直返回旧字形。系统对解析不了的文件返回 null 而不抛异常，这里一起挡掉。
     */
    fun typeface(key: String): Typeface? {
        if (!isUserKey(key)) return null
        val file = File(key.removePrefix(PREFIX))
        if (!file.isFile) return null
        val id = "${file.absolutePath}|${file.lastModified()}"
        cache[id]?.let { return it }
        val tf = runCatching { Typeface.createFromFile(file) }.getOrNull() ?: return null
        cache[id] = tf
        return tf
    }
}
