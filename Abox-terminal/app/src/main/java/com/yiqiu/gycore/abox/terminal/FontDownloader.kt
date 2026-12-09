package com.yiqiu.gycore.abox.terminal

import android.graphics.Typeface
import java.io.File
import java.io.FileOutputStream
import java.net.HttpURLConnection
import java.net.URL

/**
 * 拉取 [FontCatalog] 里的字体文件，按镜像顺序回退（口径同 [UpdateChecker]）。
 *
 * 写盘走 Java 侧文件 IO（不绕 su）：字体是给 UI 渲染用的，无 root 的场景也该能用，
 * 而且 [android.graphics.Typeface.createFromFile] 本来就要求一个应用能直接读到的路径。
 * 往用户字体目录写的前提是 [StoragePerm.hasAccess] 已经拿到，否则会 EACCES 失败。
 */
object FontDownloader {

    /**
     * 下到 dest。进度回调 (已下字节, 总字节；总数未知时为 0)。返回 null 表示成功。
     *
     * 目标目录由调用方给：装进字体目录用 `/storage/emulated/0/Abox/Fonts/`（要存储权限），
     * 「先看一眼」的预览下到应用缓存——没授权也能预览，而且不会往用户的字体目录里塞半成品。
     */
    fun download(entry: FontCatalog.Entry, dest: File, onProgress: (Long, Long) -> Unit): String? {
        dest.parentFile?.let { if (!it.isDirectory && !it.mkdirs()) return "无法创建目录 ${it.path}" }
        var lastErr = ""
        for (url in entry.mirrors) {
            // 非 2xx 与异常都当成「这个镜像不行」，换下一个；conn=null 就是这个含义
            val conn = try {
                val c = (URL(url).openConnection() as HttpURLConnection).apply {
                    connectTimeout = 30_000
                    readTimeout = 30_000
                    instanceFollowRedirects = true
                    setRequestProperty("User-Agent", "Abox-Terminal")
                }
                if (c.responseCode !in 200..299) {
                    lastErr = "HTTP ${c.responseCode}"
                    c.disconnect()
                    null
                } else c
            } catch (e: Exception) {
                lastErr = e.message ?: e.javaClass.simpleName
                null
            } ?: continue
            val total = conn.contentLengthLong.takeIf { it > 0 } ?: entry.approxBytes
            val tmp = File(dest.parentFile, dest.name + ".part")
            val err = try {
                conn.inputStream.use { input ->
                    FileOutputStream(tmp).use { out ->
                        val buf = ByteArray(64 * 1024)
                        var done = 0L
                        while (true) {
                            val n = input.read(buf)
                            if (n < 0) break
                            out.write(buf, 0, n)
                            done += n
                            onProgress(done, total)
                        }
                        out.flush()
                    }
                }
                // 下错东西（HTML 错误页、半截文件）时不能把它留在目录里
                if (!looksLikeFont(tmp)) "文件格式不可用" else null
            } catch (e: Exception) {
                e.message ?: e.javaClass.simpleName
            } finally {
                conn.disconnect()
            }
            if (err != null) {
                tmp.delete()
                lastErr = "$err（${hostOf(url)}）"
                continue
            }
            if (dest.exists()) dest.delete()
            if (!tmp.renameTo(dest)) {
                tmp.delete()
                return "写入 ${dest.name} 失败"
            }
            return null
        }
        return lastErr.ifEmpty { "下载失败" }
    }

    /** 删除用户字体；正被终端使用时也能删——渲染层已缓存的 Typeface 不受影响。 */
    fun delete(font: File): Boolean = font.delete()

    /** 能解析成 Typeface 且不是空文件才算可用；比只看扩展名可靠。 */
    private fun looksLikeFont(file: File): Boolean {
        if (!file.isFile || file.length() < 1024) return false
        return runCatching { Typeface.createFromFile(file) }.getOrNull() != null
    }

    private fun hostOf(url: String): String =
        url.substringAfter("://", url).substringBefore("/")
}
