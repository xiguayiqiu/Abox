package com.yiqiu.gycore.abox.cloud

import android.content.Context
import android.net.Uri
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.core.LogBus
import com.yiqiu.gycore.abox.core.Outcome
import com.yiqiu.gycore.abox.core.Paths
import com.yiqiu.gycore.abox.root.RootShell
import java.io.IOException
import java.net.HttpURLConnection
import java.net.URL
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/**
 * 浏览 images.linuxcontainers.org 并把 arm64 rootfs 下载到设备。
 *
 * 逐条镜像 cloudservice.go：同一镜像源地址、同一 Apache 目录页 href 解析、
 * 同一 arm 架构回退顺序（arm64 → aarch64 → armhf → armv7 → arm）、
 * 同一「mkdir -p + su -c cat > 目标」的落盘管道。
 * 原生版没有 Wails 事件总线：进度走 LogBus（session="cloud"）+ 可选 onProgress 回调。
 */
class CloudService(
    private val context: Context,
    private val shell: RootShell,
    private val logs: LogBus,
) {

    /**
     * 抓一个目录页并解析子目录名。语义与 Go 侧 listDirs 一致：
     * 只认非 200 抛错（"HTTP n"）、正文截断到 2MiB、按 href 正则去重且保持页面顺序。
     */
    private fun listDirs(url: String): List<String> {
        val conn = open(url, "GET")
        try {
            if (conn.responseCode != 200) throw IOException("HTTP ${conn.responseCode}")
            val body = conn.inputStream.use { readLimited(it) }
            val seen = HashSet<String>()
            val out = mutableListOf<String>()
            for (m in HREF_DIR.findAll(body)) {
                val name = m.groupValues[1].removeSuffix("/")
                if (name.isEmpty() || name == ".." || name.contains("?")) continue
                if (seen.add(name)) out.add(name)
            }
            return out
        } finally {
            runCatching { conn.disconnect() }
        }
    }

    /** 顶层发行版列表。 */
    suspend fun distros(): Outcome<List<String>> = withContext(Dispatchers.IO) {
        try {
            Outcome.ok(listDirs(CLOUD_BASE).sorted())
        } catch (t: Throwable) {
            Outcome.fail(context.getString(R.string.cloud_distro_list_failed, reason(t)))
        }
    }

    /** 某发行版的版本列表。 */
    suspend fun series(distro: String): Outcome<List<String>> = withContext(Dispatchers.IO) {
        if (distro.isEmpty()) {
            return@withContext Outcome.fail(context.getString(R.string.cloud_missing_distro))
        }
        try {
            Outcome.ok(listDirs(CLOUD_BASE + distro + "/").sorted())
        } catch (t: Throwable) {
            Outcome.fail(context.getString(R.string.cloud_series_list_failed, distro, reason(t)))
        }
    }

    /** 某发行版/版本的最新 arm rootfs.tar.xz（先 arm64，逐档回退）。 */
    suspend fun latest(distro: String, series: String): Outcome<RemoteImage> =
        withContext(Dispatchers.IO) {
            if (distro.isEmpty() || series.isEmpty()) {
                return@withContext Outcome.fail(context.getString(R.string.cloud_missing_distro_series))
            }
            var arch = ""
            var variants: List<String> = emptyList()
            for (a in ARM_ARCHES) {
                val v = runCatching { listDirs("$CLOUD_BASE$distro/$series/$a/") }
                    .getOrDefault(emptyList())
                if (v.isNotEmpty()) {
                    arch = a
                    variants = v
                    break
                }
            }
            if (arch.isEmpty()) {
                return@withContext Outcome.fail(context.getString(R.string.cloud_no_arm_image))
            }
            // 优先 default 变体，否则取字典序第一个
            val variant = if (variants.contains("default")) "default" else variants.sorted().first()
            val builds = runCatching { listDirs("$CLOUD_BASE$distro/$series/$arch/$variant/") }
                .getOrNull()
            if (builds.isNullOrEmpty()) {
                return@withContext Outcome.fail(context.getString(R.string.cloud_no_builds))
            }
            val build = builds.sorted().last()
            val dlURL = "$CLOUD_BASE$distro/$series/$arch/$variant/$build/rootfs.tar.xz"
            // Go 用 url.PathUnescape（不还原 +）；Uri.decode 语义一致，失败退回原串
            val displayBuild = runCatching { Uri.decode(build) }.getOrDefault(build)

            // HEAD 取大小：与 Go 一致，不看状态码，取不到保持 0（Go 拿 ContentLength，含 -1）
            var size = 0L
            runCatching {
                val head = open(dlURL, "HEAD")
                try {
                    head.responseCode
                    size = head.contentLengthLong
                } finally {
                    runCatching { head.disconnect() }
                }
            }
            Outcome.ok(
                RemoteImage(url = dlURL, build = displayBuild, arch = arch, variant = variant, size = size)
            )
        }

    /**
     * 下载 rootfs.tar.xz 到 /storage/emulated/0/Download/Abox/rootfs/，
     * HTTP 流经 su 的 cat stdin 写入，成功时 data = 设备上落盘的绝对路径。
     */
    suspend fun download(
        distro: String,
        series: String,
        name: String,
        onProgress: ((CloudProgress) -> Unit)? = null,
    ): Outcome<String> = withContext(Dispatchers.IO) {
        val task = sanitizeName(if (name.isEmpty()) "$distro-$series" else name)
        val dest = "$DL_DIR/$task.rootfs.tar.xz"

        val res = latest(distro, series)
        if (!res.ok) {
            emit(task, "error", 0, 0, "", dest, res.error ?: "", onProgress)
            return@withContext Outcome.fail(res.error ?: "")
        }
        val img = res.data
        if (img == null || img.url.isEmpty()) {
            val msg = context.getString(R.string.cloud_parse_dl_url_failed)
            emit(task, "error", 0, 0, "", dest, msg, onProgress)
            return@withContext Outcome.fail(msg)
        }
        val dlURL = img.url
        var totalBytes = img.size

        var conn: HttpURLConnection? = null
        try {
            conn = open(dlURL, "GET")
            emit(task, "fetching", 0, totalBytes, dlURL, dest, "", onProgress)
            val code = try {
                conn.responseCode
            } catch (t: Throwable) {
                emit(task, "error", 0, totalBytes, dlURL, dest, reason(t), onProgress)
                return@withContext Outcome.fail(context.getString(R.string.common_download_failed, reason(t)))
            }
            if (code != 200) {
                val msg = "HTTP $code"
                emit(task, "error", 0, totalBytes, dlURL, dest, msg, onProgress)
                return@withContext Outcome.fail(msg)
            }
            if (conn.contentLengthLong > 0) totalBytes = conn.contentLengthLong

            val st = shell.settings.load()
            // 先建目录（root 写 /data/media/0/Download/Abox/rootfs）
            val mk = shell.run("mkdir -p " + Paths.quote(DL_DIR), 15)
            if (mk.failure != null || mk.exitCode != 0) {
                emit(task, "error", 0, totalBytes, dlURL, dest, context.getString(R.string.cloud_mkdir_failed), onProgress)
                return@withContext Outcome.fail(
                    context.getString(R.string.common_mkdir_failed, DL_DIR, shell.suHint(st))
                )
            }

            val proc = try {
                ProcessBuilder(shell.commandFor(st, "cat > " + Paths.quote(dest)))
                    .apply {
                        if (st.aboxHome.isNotEmpty()) environment()["ABOX_HOME"] = st.aboxHome
                        // Redirect.DISCARD 要 API 26，本工程 minSdk 24：写 /dev/null 等价且更早可用。
                        redirectOutput(ProcessBuilder.Redirect.to(java.io.File("/dev/null")))
                        redirectError(ProcessBuilder.Redirect.to(java.io.File("/dev/null")))
                    }
                    .start()
            } catch (t: Throwable) {
                return@withContext Outcome.fail(
                    context.getString(R.string.common_su_start_failed, reason(t), shell.suHint(st))
                )
            }

            val sink = try {
                proc.outputStream
            } catch (t: Throwable) {
                runCatching { proc.destroy() }
                return@withContext Outcome.fail(context.getString(R.string.common_stdin_failed, reason(t)))
            }

            // 拉流写 stdin，300ms 节流报进度；任何一次读写失败都终止本次下载
            var done = 0L
            var abort: String? = null
            try {
                conn.inputStream.use { src ->
                    sink.use { out ->
                        val buf = ByteArray(64 * 1024)
                        var last = System.currentTimeMillis()
                        while (true) {
                            val n = src.read(buf)
                            if (n < 0) break
                            try {
                                out.write(buf, 0, n)
                            } catch (werr: Throwable) {
                                abort = context.getString(R.string.common_write_failed, reason(werr))
                                emit(task, "error", done, totalBytes, dlURL, dest, abort ?: "", onProgress)
                                throw werr
                            }
                            done += n
                            if (System.currentTimeMillis() - last > 300) {
                                emit(task, "downloading", done, totalBytes, dlURL, dest, "", onProgress)
                                last = System.currentTimeMillis()
                            }
                        }
                        emit(task, "downloading", done, totalBytes, dlURL, dest, "", onProgress)
                    }
                }
            } catch (t: Throwable) {
                if (abort == null) {
                    emit(task, "error", done, totalBytes, dlURL, dest, reason(t), onProgress)
                    abort = context.getString(R.string.common_download_failed, reason(t))
                }
            }
            if (abort != null) {
                runCatching { proc.destroy() }
                return@withContext Outcome.fail(abort ?: "")
            }

            val exit = proc.waitFor()
            if (exit != 0) {
                val detail = "exit status $exit"
                emit(
                    task, "error", 0, totalBytes, dlURL, dest,
                    context.getString(R.string.cloud_su_write_abnormal, detail), onProgress
                )
                return@withContext Outcome.fail(context.getString(R.string.common_write_failed, detail))
            }

            emit(task, "done", totalBytes, totalBytes, dlURL, dest, "", onProgress)
            Outcome.ok(dest, context.getString(R.string.common_downloaded, dest))
        } catch (t: Throwable) {
            // 建连本身失败（DNS/超时/非法 URL）：指明是哪条源
            val msg = "$dlURL → ${reason(t)}"
            emit(task, "error", 0, totalBytes, dlURL, dest, msg, onProgress)
            Outcome.fail(context.getString(R.string.common_download_failed, msg))
        } finally {
            runCatching { conn?.disconnect() }
        }
    }

    /**
     * 进度事件的双出口：LogBus（session=cloud，kind=phase，界面日志区可见）
     * 和结构化回调（给下载进度条直接消费），替代 Go 侧的 cloud:progress 事件。
     */
    private fun emit(
        name: String,
        phase: String,
        done: Long,
        total: Long,
        url: String,
        path: String,
        error: String,
        onProgress: ((CloudProgress) -> Unit)?,
    ) {
        val p = CloudProgress(name, phase, done, total, url, path, error)
        val line = buildString {
            append(name).append(' ').append(phase)
            if (total > 0) append(' ').append(done).append('/').append(total)
            if (error.isNotEmpty()) append(" — ").append(error)
        }
        logs.emit(SESSION, phase, line)
        onProgress?.invoke(p)
    }

    /** Go 把 err 直接塞进 %s；这里取 message，空则退化成异常类名。 */
    private fun reason(t: Throwable): String = t.message ?: t.javaClass.simpleName

    private fun open(url: String, method: String): HttpURLConnection {
        val conn = URL(url).openConnection() as HttpURLConnection
        conn.requestMethod = method
        // Go 侧 http.Client 整体 60s 超时，这里同量级拆成连接/读两段
        conn.connectTimeout = 60_000
        conn.readTimeout = 60_000
        conn.instanceFollowRedirects = true
        conn.setRequestProperty("User-Agent", USER_AGENT)
        return conn
    }

    /** 正文最多读 2MiB，与 Go 的 io.LimitReader(resp.Body, 2<<20) 对齐。 */
    private fun readLimited(input: java.io.InputStream): String {
        val out = java.io.ByteArrayOutputStream()
        val buf = ByteArray(64 * 1024)
        var remaining = 2L shl 20
        while (remaining > 0) {
            val n = input.read(buf, 0, minOf(buf.size.toLong(), remaining).toInt())
            if (n < 0) break
            out.write(buf, 0, n)
            remaining -= n
        }
        return String(out.toByteArray(), Charsets.UTF_8)
    }

    companion object {
        private const val CLOUD_BASE = "https://images.linuxcontainers.org/images/"
        private const val USER_AGENT = "aboxapp/1.0"
        private const val SESSION = "cloud"
        private const val DL_DIR = "/storage/emulated/0/Download/Abox/rootfs"

        // Apache 目录页里的子目录链接（跳过 ../ 与带查询串的排序链接）
        private val HREF_DIR = Regex("href=\"([^\"/][^\"]*?)/\"")
        private val ARM_ARCHES = listOf("arm64", "aarch64", "armhf", "armv7", "arm")

        /** 与 Go sanitizeName 一致：仅保留字母数字与 - _ .，空格/斜杠变 -，全空退化为 rootfs。 */
        fun sanitizeName(s: String): String {
            val b = StringBuilder()
            for (r in s) {
                when {
                    r in 'a'..'z' || r in 'A'..'Z' || r in '0'..'9' ||
                        r == '-' || r == '_' || r == '.' -> b.append(r)
                    r == ' ' || r == '/' -> b.append('-')
                }
            }
            return b.toString().ifEmpty { "rootfs" }
        }
    }
}
