package com.yiqiu.gycore.abox.update

import android.content.Context
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.core.Outcome
import com.yiqiu.gycore.abox.core.Paths
import com.yiqiu.gycore.abox.core.SettingsStore
import com.yiqiu.gycore.abox.core.Tr
import com.yiqiu.gycore.abox.core.Versions
import com.yiqiu.gycore.abox.root.RootShell
import java.io.File
import java.net.HttpURLConnection
import java.net.URL
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.isActive
import kotlinx.coroutines.withContext
import org.json.JSONArray
import org.json.JSONObject

/** 本应用 APK 的资产名：前缀 Aboxapp- 且以 .apk 结尾（大小写不敏感）。 */
fun isAppApk(name: String): Boolean =
    name.lowercase().startsWith(APP_APK_PREFIX) && name.lowercase().endsWith(".apk")

private const val APP_APK_PREFIX = "aboxapp"

data class Asset(val name: String, val url: String, val size: Long)

data class Release(
    val tag: String,
    val name: String,
    val date: String,
    val body: String,
    val assets: List<Asset>,
) {
    val hasApk: Boolean get() = assets.any { isAppApk(it.name) }

}

data class UpdateInfo(
    val current: String,
    val latest: String,
    val hasUpdate: Boolean,
    val releases: List<Release>,
    val source: String,
)

data class Changelog(val version: String, val date: String, val content: String)

data class DownloadedFile(val path: String, val size: Long, val name: String, val isApk: Boolean)

/**
 * GitHub Releases 检查更新与下载 APK。
 *
 * 资产关键词：**Aboxapp-<版本号>.apk**（大小写不敏感）。同一 release 里的模块 zip、
 * abox 裸二进制、其它平台产物一律不当作本应用的新版——装上的是 APK，不是二进制。
 * 「当前版本」取 **APK 自己的 versionName**——检查的是「这个应用要不要升级」，
 * 不是设备上那个二进制的版本；拿不到时留空，绝不拿空串当 0.0.0：那样任何 release
 * 都会被判成「可更新」，用户点下去装到的却是旧版。
 * 「最新」取**第一条带 Aboxapp-*.apk 的 release**：v0.2-beta / v0.1-beta 那种只发
 * 二进制和模块 zip 的 release 不能当候选，否则界面说可更新、下载又说没有资产。
 * GitHub 直连不稳，API 与下载地址各按一份代理前缀依次回退（列表见 companion 注释）。
 *
 * 三个公开入口整段跑在 [Dispatchers.IO] 上：这里用的是 `HttpURLConnection`，
 * 而调用方是 `rememberCoroutineScope()`（主线程），不切线程就是
 * `NetworkOnMainThreadException`——每个源都抛同一个异常，界面上看着像「镜像全挂」。
 */
class AppUpdater(
    private val context: Context,
    private val shell: RootShell,
    private val settings: SettingsStore,
    private val tr: Tr,
    private val logs: com.yiqiu.gycore.abox.core.LogBus,
) {

    suspend fun check(): Outcome<UpdateInfo> = withContext(Dispatchers.IO) {
        val current = appVersion()
        val (releases, source, err) = fetchReleases()
        // err 本身已经是完整句子（超时那条是），别再套一层「检查更新失败：」
        if (err != null) return@withContext Outcome.fail(err)
        cacheReleases = releases
        cacheAt = System.currentTimeMillis()
        val newest = releases.firstOrNull { it.hasApk }
            ?: return@withContext Outcome.fail(tr[R.string.update_no_apk_online])
        val latest = newest.tag
        Outcome.ok(
            UpdateInfo(
                current = current,
                latest = latest,
                hasUpdate = Versions.newer(latest, current),
                releases = releases,
                source = source,
            )
        )
    }

    /** APK 自己的 versionName；读不到包信息就返回空串，让调用方按「不知道」处理而不是按 0 比。 */
    private fun appVersion(): String {
        return runCatching {
            context.packageManager.getPackageInfo(context.packageName, 0).versionName.orEmpty()
        }.getOrDefault("").trim()
    }

    suspend fun changelog(tag: String): Outcome<Changelog> = withContext(Dispatchers.IO) {
        val (releases, _, err) = releasesCached()
        if (err != null) return@withContext Outcome.fail(tr[R.string.update_changelog_failed, err])
        val rel = releases.firstOrNull { it.tag == tag }
            ?: return@withContext Outcome.fail(tr[R.string.update_changelog_not_found, tag])
        val body = rel.body.trim().ifEmpty { tr[R.string.update_empty_changelog] }
        Outcome.ok(Changelog(rel.tag, rel.date, body))
    }

    /**
     * 下载资产到共享 Download/Abox 目录（经 su 写入，与 Wails 版同一落点），
     * 进度按 300ms 节流发到 LogBus 的 update session，并回调给界面画进度条。
     *
     * 下载完成后**不**拉起系统安装器：这份 APK 经 root 写入共享目录，
     * 部分 ROM 的包管理器会把它报成「安装包损坏」，提示用户用 MT 管理器打开安装更稳。
     */
    suspend fun download(
        tag: String,
        assetName: String = "",
        onProgress: ((written: Long, total: Long) -> Unit)? = null,
    ): Outcome<DownloadedFile> =
        withContext(Dispatchers.IO) {
            val (releases, _, err) = releasesCached()
            if (err != null) return@withContext Outcome.fail(tr[R.string.update_release_fetch_failed, err])
            val rel = releases.firstOrNull { it.tag == tag }
                ?: return@withContext Outcome.fail(tr[R.string.update_tag_not_found, tag])
            val asset = pickAsset(rel, assetName)
                ?: return@withContext Outcome.fail(
                    if (rel.assets.isEmpty()) tr[R.string.update_no_assets] else tr[R.string.update_no_app_apk]
                )

            val dir = "/storage/emulated/0/Download/Abox"
            val dest = "$dir/${asset.name}"
            logs.emit("update", "info", tr[R.string.update_download_start, tag, asset.name, asset.size])
            val mk = shell.run("mkdir -p " + Paths.quote(dir), 15)
            if (!mk.ok) {
                logs.emit("update", "fail", tr[R.string.update_mkdir_dl_failed])
                return@withContext Outcome.fail(tr[R.string.common_mkdir_failed, dir, shell.suHint(settings.load())])
            }

            val conn = openAsset(asset)
            if (conn == null) {
                logs.emit("update", "fail", tr[R.string.update_all_sources_dl_failed, lastError])
                return@withContext Outcome.fail(tr[R.string.common_download_failed, lastError])
            }
            val total = conn.contentLengthLong.takeIf { it > 0 } ?: asset.size
            var done = 0L
            var lastEmit = 0L
            val r = shell.runStreaming("cat > " + Paths.quote(dest), conn.inputStream, 15 * 60) { written ->
                done = written
                val now = System.currentTimeMillis()
                if (now - lastEmit > 300) {
                    lastEmit = now
                    logs.emit("update", "progress", "$written/$total")
                    onProgress?.invoke(written, total)
                }
            }
            conn.disconnect()
            if (r.failure != null) {
                logs.emit("update", "fail", tr[R.string.update_read_failed, r.failure.message ?: ""])
                return@withContext Outcome.fail(tr[R.string.update_download_interrupted, r.failure.message ?: ""])
            }
            if (r.exitCode != 0) {
                logs.emit("update", "fail", tr[R.string.update_write_proc_abnormal, r.stderr.trim()])
                return@withContext Outcome.fail(tr[R.string.common_write_failed, r.stderr.trim()], r.exitCode)
            }
            logs.emit("update", "ok", tr[R.string.common_downloaded, dest])
            onProgress?.invoke(done, total)
            Outcome.ok(
                DownloadedFile(dest, done, asset.name, asset.name.lowercase().endsWith(".apk")),
                tr[R.string.update_downloaded_to, dest],
            )
        }

    /** 最新带 UML 内核资产（linux.uml）的 release tag；没有这样的 release 就失败。 */
    suspend fun latestKernelTag(): Outcome<String> = withContext(Dispatchers.IO) {
        val (releases, _, err) = releasesCached()
        if (err != null) return@withContext Outcome.fail(err)
        val rel = releases.firstOrNull { hasUmlKernel(it) }
            ?: return@withContext Outcome.fail(tr[R.string.uml_kernel_no_release])
        Outcome.ok(rel.tag)
    }

    /**
     * UML 内核资产名。带这个资产的 release 才能给 UML 模式供内核；
     * 「最新」取第一条带它的 release（历史 release 里 APK 资产更早出现，偶尔有
     * 只发内核的 release，排在前的没内核就不能当候选）。
     */
    fun hasUmlKernel(rel: Release): Boolean = rel.assets.any { it.name == UML_KERNEL_ASSET_NAME }

    /**
     * 下载 UML 内核到 [Paths.UML_KERNEL]（/sdcard/Abox/uml-kernel/linux.uml）。
     *
     * 与 APK 下载同一套逐源回退；/sdcard 经 su 写入，规避 scoped storage 对
     * 应用进程写共享目录的限制。进度按 300ms 节流发到 LogBus 的 update session，
     * 并回调给界面画进度条。落点就是 Go 侧 KernelPath 的默认候选，无需再「安装」一步。
     */
    suspend fun downloadKernel(tag: String, onProgress: ((written: Long, total: Long) -> Unit)? = null): Outcome<File> =
        withContext(Dispatchers.IO) {
            val (releases, _, err) = releasesCached()
            if (err != null) return@withContext Outcome.fail(tr[R.string.update_release_fetch_failed, err])
            val rel = releases.firstOrNull { it.tag == tag }
                ?: return@withContext Outcome.fail(tr[R.string.update_tag_not_found, tag])
            val asset = pickAsset(rel, UML_KERNEL_ASSET_NAME)
                ?: return@withContext Outcome.fail(tr[R.string.uml_kernel_no_asset_online])
            val dest = Paths.UML_KERNEL
            logs.emit("update", "info", tr[R.string.uml_kernel_download_start, tag, asset.name, asset.size])
            val mk = shell.run("mkdir -p " + Paths.quote(Paths.UML_ROOT), 15)
            if (!mk.ok) {
                logs.emit("update", "fail", tr[R.string.update_mkdir_dl_failed])
                return@withContext Outcome.fail(tr[R.string.common_mkdir_failed, Paths.UML_ROOT, shell.suHint(settings.load())])
            }
            val conn = openAsset(asset)
            if (conn == null) {
                logs.emit("update", "fail", tr[R.string.update_all_sources_dl_failed, lastError])
                return@withContext Outcome.fail(tr[R.string.common_download_failed, lastError])
            }
            val total = conn.contentLengthLong.takeIf { it > 0 } ?: asset.size
            var done = 0L
            var lastEmit = 0L
            // 落地时顺手写来源版本标记（linux.uml.release），卡片据此显示「内核版本 vX」，
            // 让用户知道这份内核是哪次 release 下的；标记写失败不影响内核本身
            val marker = Paths.quote("${Paths.UML_KERNEL}.release")
            val tmp = Paths.quote("$dest.new")
            val r = shell.runStreaming(
                // 写临时文件，下完再 mv：取消/中断时落点不会留下半截的 linux.uml
                "cat > $tmp && chmod 755 $tmp && mv -f $tmp " + Paths.quote(dest) +
                    " && printf '%s\\n' " + Paths.quote(tag) + " > " + marker,
                conn.inputStream, 15 * 60,
                // 协程被取消（用户点「取消下载」）时停循环并杀掉 cat
                isCancelled = { !isActive },
            ) { written ->
                done = written
                val now = System.currentTimeMillis()
                if (now - lastEmit > 300) {
                    lastEmit = now
                    logs.emit("update", "progress", "$written/$total")
                    onProgress?.invoke(written, total)
                }
            }
            conn.disconnect()
            if (r.failure != null) {
                val cancelled = r.failure is java.util.concurrent.CancellationException
                // 取消也要能清理：协程已取消，只有 NonCancellable 里的 su 调用还能跑
                withContext(NonCancellable) {
                    shell.run("rm -f " + Paths.quote("$dest.new"), 15)
                }
                if (cancelled) {
                    logs.emit("update", "info", tr[R.string.uml_kernel_download_cancelled])
                    return@withContext Outcome.fail(tr[R.string.uml_kernel_download_cancelled])
                }
                logs.emit("update", "fail", tr[R.string.update_read_failed, r.failure.message ?: ""])
                return@withContext Outcome.fail(tr[R.string.uml_kernel_download_interrupted, r.failure.message ?: ""])
            }
            if (r.exitCode != 0) {
                logs.emit("update", "fail", tr[R.string.update_write_proc_abnormal, r.stderr.trim()])
                return@withContext Outcome.fail(tr[R.string.common_write_failed, r.stderr.trim()], r.exitCode)
            }
            logs.emit("update", "ok", tr[R.string.common_downloaded, dest])
            onProgress?.invoke(done, total)
            Outcome.ok(File(dest), tr[R.string.uml_kernel_downloaded_to, dest])
        }

    private var lastError = ""

    /**
     * 刚点过「检查更新」就别再为下载重跑一遍 API：fetchReleases 只有 15 秒总预算，
     * 二次拉取既慢又可能因为某个源抖动而失败，把已经拿到的列表用掉。
     * 缓存超过 [CACHE_MS] 就重新拉（用户可能挂着界面等新版）。
     */
    private var cacheAt = 0L
    private var cacheReleases: List<Release> = emptyList()

    private suspend fun releasesCached(): Triple<List<Release>, String, String?> {
        val fresh = cacheReleases.isNotEmpty() && System.currentTimeMillis() - cacheAt < CACHE_MS
        if (fresh) return Triple(cacheReleases, tr[R.string.update_source_cache], null)
        val r = fetchReleases()
        if (r.third == null) {
            cacheReleases = r.first
            cacheAt = System.currentTimeMillis()
        }
        return r
    }

    /**
     * 资产下载逐源回退。总预算只限制「还开不开下一个源」——真正的传输时间不能塞进
     * connectTimeout，否则 27MB 的包会被自己的读取超时掐断。
     */
    private fun openAsset(asset: Asset): HttpURLConnection? {
        val attempts = ArrayList<Attempt>()
        val deadline = System.currentTimeMillis() + DOWNLOAD_BUDGET_MS
        for (p in DOWNLOAD_PROXIES) {
            val left = deadline - System.currentTimeMillis()
            if (left < MIN_ATTEMPT_MS) {
                attempts.add(Attempt("…", "no budget"))
                break
            }
            val url = p + asset.url
            val source = sourceName(p)
            val (conn, why) = open(url, CONNECT_MS, ASSET_READ_MS)
            if (conn == null) {
                recordAttempt(attempts, source, url, why)
                continue
            }
            lastError = ""
            return conn
        }
        lastError = summarize(attempts)
        return null
    }

    /** 选资产：显式名优先，否则只取 Aboxapp-<版本号>.apk；没有就返回 null 让调用方提示。 */
    private fun pickAsset(rel: Release, assetName: String): Asset? {
        if (assetName.isNotEmpty()) return rel.assets.firstOrNull { it.name == assetName }
        return rel.assets.firstOrNull { isAppApk(it.name) }
    }

    /**
     * 拉 release 列表。
     *
     * 整条链路只有 [BUDGET_MS] 这一份预算，各源分着用：GitHub 直连在国内经常是
     * 「连得上但慢」，每个源各给 20 秒的话，用户会盯着转圈看到一分多钟才知道失败。
     *
     * 失败时把**每个源**的结局（HTTP 状态码 / timeout / 异常类名）汇成
     * `源:原因 · 源:原因` 的短摘要进 UI 消息——旧版只显示最后一个源（截图里的
     * 「HTTP fail (直连)」），用户分不清「镜像全挂」还是「手机没网」。
     * 完整 URL + 异常明细走 LogBus 的 update session（同 install 的 suProbeLog 诊断路子）。
     * 「预算耗尽」与「源明确返回失败」分开措辞，能力失败要解释清楚，不藏进笼统报错。
     */
    private suspend fun fetchReleases(): Triple<List<Release>, String, String?> {
        val deadline = System.currentTimeMillis() + BUDGET_MS
        val attempts = ArrayList<Attempt>()
        var budgetCut = false
        for (p in API_PROXIES) {
            val left = deadline - System.currentTimeMillis()
            if (left < MIN_ATTEMPT_MS) {
                budgetCut = true
                break
            }
            val url = p + API
            val source = sourceName(p)
            // 连接阶段按剩余预算收窄；读响应体给足一个源的固定上限
            val (conn, why) = open(url, minOf(left, CONNECT_MS.toLong()).toInt(), API_READ_MS)
            if (conn == null) {
                recordAttempt(attempts, source, url, why)
                continue
            }
            try {
                val body = conn.inputStream.bufferedReader().use { it.readText() }
                conn.disconnect()
                val out = parseReleases(body)
                if (out.isNotEmpty()) return Triple(out, source, null)
                // 200 但列表是空的：假镜像常见这样回，也可能是仓库真没 release
                recordAttempt(attempts, source, url, "no releases")
            } catch (e: Exception) {
                runCatching { conn.disconnect() }
                recordAttempt(attempts, source, url, whyShort(e), whyFull(e))
            }
        }
        if (budgetCut) attempts.add(Attempt("…", "no budget"))
        logs.emit("update", "fail", tr[R.string.update_log_all_failed, API_PROXIES.size, attempts.count { it.why != "no budget" }])
        val summary = summarize(attempts)
        if (summary.isEmpty()) return Triple(emptyList(), "", tr[R.string.update_entry_timeout])
        // 预算耗尽（或每个源都是超时）报「超时」措辞；源明确返回失败才报「拉取失败」——两者不混
        val allTimeout = attempts.all { it.why == "timeout" || it.why == "no budget" }
        val err = if (budgetCut || System.currentTimeMillis() >= deadline || allTimeout)
            tr[R.string.update_check_timeout_sources, summary]
        else
            tr[R.string.update_all_sources_failed, summary]
        return Triple(emptyList(), "", err)
    }

    /** 单源失败记录：source 是短名，why 是进 UI 摘要的短 token（HTTP 403 / timeout / 异常类名）。 */
    private data class Attempt(val source: String, val why: String)

    private fun sourceName(p: String): String =
        p.substringAfter("://").trimEnd('/').ifEmpty { tr[R.string.update_proxy_direct] }

    private fun summarize(attempts: List<Attempt>): String =
        attempts.joinToString(" · ") { "${it.source}:${it.why}" }

    /** 记一条源失败：短因进摘要，完整 URL + 异常明细进 update 日志 session。 */
    private fun recordAttempt(
        attempts: MutableList<Attempt>,
        source: String,
        url: String,
        why: String,
        full: String = why,
    ) {
        attempts.add(Attempt(source, why))
        logs.emit("update", "fail", tr[R.string.update_log_source_failed, source, url, full])
    }

    private fun whyShort(e: Exception): String = when (e) {
        is java.net.SocketTimeoutException -> "timeout"
        else -> e.javaClass.simpleName
    }

    private fun whyFull(e: Exception): String =
        (e.javaClass.simpleName + ": " + (e.message ?: "")).trim().trimEnd(':').trim()

    private fun parseReleases(body: String): List<Release> {
        val arr = JSONArray(body)
        val out = ArrayList<Release>()
        for (i in 0 until arr.length()) {
            val o = arr.optJSONObject(i) ?: continue
            val assets = mutableListOf<Asset>()
            val list = o.optJSONArray("assets")
            if (list != null) {
                for (j in 0 until list.length()) {
                    val a = list.optJSONObject(j) ?: continue
                    assets.add(
                        Asset(
                            name = a.optString("name"),
                            url = a.optString("browser_download_url"),
                            size = a.optLong("size"),
                        )
                    )
                }
            }
            out.add(
                Release(
                    tag = o.optString("tag_name"),
                    name = o.optString("name"),
                    date = o.optString("published_at").take(10),
                    body = o.optString("body"),
                    assets = assets,
                )
            )
        }
        return out
    }

    /**
     * 打开连接。成功返回 (连接, "")，失败返回 (null, 原因短 token)。
     * 旧版把状态码包成 IOException 又整个吞掉，只剩「HTTP fail」——这里把原因带出来。
     */
    private fun open(url: String, connectMs: Int, readMs: Int = connectMs): Pair<HttpURLConnection?, String> = try {
        val conn = (URL(url).openConnection() as HttpURLConnection).apply {
            connectTimeout = connectMs
            readTimeout = readMs
            instanceFollowRedirects = true
            setRequestProperty("User-Agent", "aboxapp/1.0")
            setRequestProperty("Accept", "application/json")
        }
        val code = conn.responseCode
        if (code in 200..299) {
            conn to ""
        } else {
            conn.disconnect()
            null to "HTTP $code"
        }
    } catch (e: Exception) {
        null to whyShort(e)
    }

    companion object {
        private const val REPO = "xiguayiqiu/Abox"
        private const val API = "https://api.github.com/repos/$REPO/releases?per_page=10"

        /** UML 内核在 release 里的资产名（与 Makefile 的构建产物名一致）。 */
        const val UML_KERNEL_ASSET_NAME = "linux.uml"

        /**
         * 代理前缀，按 2026-12-09 真机（LineageOS 24，adb shell 里跑系统 curl）实测排序：
         * - API：gh-proxy.org 1.2s / gh-proxy.com 1.4–1.7s / 直连 1.1s，都回真 JSON ✅
         * - 资产 Range 下载：ghfast.top 1.4s、直连 2.2s、gh-proxy.org 3.0s 都是 206+2048 字节；
         *   gh-proxy.com **第一次 25 秒 0 字节超时**，重试才 2.2s（裸二进制那条 10.9s）。
         *   它仍然能用，所以留在下载列表里，但不再排第一——一个抖动就吃掉整段等待。
         * 历史实测（2026-12-08，有网 PC）：
         * - gh-proxy.com：api.github.com 透传 200 且返回真 JSON；资产 Range 下载 206 ✅
         * - gh-proxy.org：同上（实测最快，API ~0.4s）✅
         * - ghfast.top（owner 历史可用镜像）：资产下载 206 ✅；但 api.github.com 回
         *   403「Invalid input.」——只进下载列表，不进 API 列表，不浪费 15 秒预算。
         * 剔除：ghproxy.net（API 403 + 下载 8s 连接超时）、mirror.ghproxy.com（DNS 已死，
         * 连接超时）、mirror.ghproxy.cn（200 却回 HTML 壳的假镜像）。
         * 直连放最后：测试机（LineageOS）到 GitHub 不通，只在网络环境正常时兜底。
         */
        private val API_PROXIES = listOf("https://gh-proxy.org/", "https://gh-proxy.com/", "")
        private val DOWNLOAD_PROXIES = listOf("https://gh-proxy.org/", "https://ghfast.top/", "https://gh-proxy.com/", "")

        /** 建立连接的等待上限：连不上就尽快换下一个源，别把预算耗在握手 */
        private const val CONNECT_MS = 8_000
        /** API 响应体读取上限 */
        private const val API_READ_MS = 12_000
        /** 资产传输的读取上限：按单次 read 计时，不是整包限时 */
        private const val ASSET_READ_MS = 60_000
        /** 资产下载逐源回退的总预算（只限制开新源） */
        private const val DOWNLOAD_BUDGET_MS = 40_000L
        /** release 列表的复用窗口：检查完紧接着下载，不必再打一次 API */
        private const val CACHE_MS = 5 * 60_000L

        /** 检查更新的总预算：15 秒，各源分摊 */
        const val BUDGET_MS = 15_000L

        /** 剩余预算不足 1 秒就不再开新源：必然超时，只会把失败摘要搅浑 */
        private const val MIN_ATTEMPT_MS = 1_000L

    }
}
