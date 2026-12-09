package com.yiqiu.gycore.abox.fonts

import com.yiqiu.gycore.abox.terminal.UserFonts
import android.graphics.Typeface
import java.io.File
import java.io.FileOutputStream
import java.net.HttpURLConnection
import java.net.URL
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/**
 * 拉取 [FontCatalog] 里的字体文件，按镜像顺序回退（取舍同 [com.yiqiu.gycore.abox.update.AppUpdater]）。
 *
 * 写盘走 Java 侧文件 IO（不绕 su）：字体是给 UI 渲染用的，无 root 的场景也该能用，
 * 而且 [android.graphics.Typeface.createFromFile] 本来就要求一个应用能直接读到的路径。
 * 往用户字体目录写的前提是 [StoragePerm.hasAccess] 已经拿到，否则会 EACCES 失败。
 */
object FontDownloader {

    /**
     * 下到 dest。进度回调 (已下字节, 总字节；总数未知时为 0)，在 IO 线程触发。
     * 返回 null 表示成功，否则是给界面直接显示的原因。
     */
    suspend fun download(
        entry: FontCatalog.Entry,
        dest: File,
        onProgress: (Long, Long) -> Unit,
    ): String? = withContext(Dispatchers.IO) {
        dest.parentFile?.let {
            if (!it.isDirectory && !it.mkdirs()) return@withContext "无法创建目录 ${it.path}"
        }
        var lastErr = ""
        for (url in entry.mirrors) {
            // conn=null 就是「这个镜像不行」，换下一个
            val conn = try {
                val c = (URL(url).openConnection() as HttpURLConnection).apply {
                    connectTimeout = 30_000
                    readTimeout = 30_000
                    instanceFollowRedirects = true
                    setRequestProperty("User-Agent", "aboxapp/1.0")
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
                // 下错东西（HTML 错误页、半截文件）不能留在目录里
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
                return@withContext "写入 ${dest.name} 失败"
            }
            return@withContext null
        }
        lastErr.ifEmpty { "下载失败" }
    }

    /** 能解析成 Typeface 且不是空文件才算可用；比只看扩展名可靠。 */
    private fun looksLikeFont(file: File): Boolean {
        if (!file.isFile || file.length() < 1024) return false
        return runCatching { Typeface.createFromFile(file) }.getOrNull() != null
    }

    private fun hostOf(url: String): String =
        url.substringAfter("://", url).substringBefore("/")
}
