package com.yiqiu.gycore.abox.terminal

import org.json.JSONArray
import java.io.File
import java.io.FileOutputStream
import java.net.HttpURLConnection
import java.net.URL

/**
 * GitHub Releases 检查更新与下载 APK，口径对齐 Abox App 的 `updateservice.go`。
 *
 * 资产关键词：**Abox-Terminal-<版本号>.apk**（大小写不敏感，只认这个前缀的 .apk；
 * 同一 release 里的其它资产（历史模块 zip、其它平台产物）一律不当作本应用的新版）。
 * GitHub 直连不稳，API 与下载地址都按同一份代理前缀依次回退。
 */
object UpdateChecker {

    private const val REPO = "xiguayiqiu/Abox"
    private const val API = "https://api.github.com/repos/$REPO/releases?per_page=10"

    private val PROXIES = listOf(
        "https://gh-proxy.com/", "https://ghproxy.net/", "https://mirror.ghproxy.com/", "",
    )

    /** 本应用 APK 的资产名前缀 */
    const val ASSET_PREFIX = "abox-terminal"

    class Asset(val name: String, val url: String, val size: Long)
    class Release(val tag: String, val apk: Asset?)

    /** 拉 release 列表；返回 (列表, 失败原因)，成功时原因为 null。 */
    fun fetchReleases(): Pair<List<Release>, String?> {
        var lastErr: String? = null
        for (p in PROXIES) {
            try {
                val body = httpGet(p + API, 20_000)
                if (body == null) { lastErr = "HTTP fail (${if (p.isEmpty()) "direct" else p})"; continue }
                val arr = JSONArray(body)
                val out = ArrayList<Release>()
                for (i in 0 until arr.length()) {
                    val o = arr.optJSONObject(i) ?: continue
                    val tag = o.optString("tag_name")
                    val assets = o.optJSONArray("assets")
                    var apk: Asset? = null
                    if (assets != null) {
                        for (j in 0 until assets.length()) {
                            val a = assets.optJSONObject(j) ?: continue
                            val name = a.optString("name")
                            if (!isApk(name)) continue
                            apk = Asset(name, a.optString("browser_download_url"), a.optLong("size"))
                            break
                        }
                    }
                    if (tag.isNotEmpty()) out.add(Release(tag, apk))
                }
                if (out.isNotEmpty()) return out to null
                lastErr = "no Abox-Terminal-*.apk"
            } catch (e: Exception) {
                lastErr = e.message ?: e.javaClass.simpleName
            }
        }
        return emptyList<Release>() to lastErr
    }

    /**
     * 资产名里的版本号：`Abox-Terminal-0.1.20.apk` → `0.1.20`。
     * 必须拿它跟本机 versionName 比，而不是 release tag —— release 的 tag 跟的是 abox 本体
     * （v0.2-beta），终端自己的版本线是 0.1.x，用 tag 比会永远提示「有更新」。
     */
    fun versionFromAsset(name: String): String? =
        Regex("""^Abox-Terminal-(.+?)\.apk$""", RegexOption.IGNORE_CASE)
            .find(name.trim())?.groupValues?.get(1)

    /** 资产名是否是本应用的 APK：前缀 Abox-Terminal- 且以 .apk 结尾。 */
    fun isApk(name: String): Boolean =
        name.lowercase().startsWith(ASSET_PREFIX) && name.lowercase().endsWith(".apk")

    /** 下载资产到 dest；进度回调 (已下, 总数)。返回 null 表示成功，否则是错误信息。 */
    fun download(asset: Asset, dest: File, onProgress: (Long, Long) -> Unit): String? {
        var lastErr = ""
        for (p in PROXIES) {
            try {
                val conn = open(p + asset.url, 30_000)
                if (conn == null) {
                    lastErr = "HTTP fail (${p.ifEmpty { "direct" }})"
                    continue
                }
                val total = conn.contentLengthLong.takeIf { it > 0 } ?: asset.size
                conn.inputStream.use { input ->
                    FileOutputStream(dest).use { out ->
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
                conn.disconnect()
                return null
            } catch (e: Exception) {
                lastErr = e.message ?: e.javaClass.simpleName
            }
        }
        dest.delete()
        return lastErr.ifEmpty { "unknown" }
    }

    /**
     * 版本号比较，与 Go 侧 verParts/cmpVersion 一致：取前三段数字，
     * 数字相同时带 `-` 的预发布版本更小。
     */
    fun cmp(a: String, b: String): Int {
        val pa = parts(a)
        val pb = parts(b)
        for (i in 0..2) if (pa[i] != pb[i]) return pa[i] - pb[i]
        val preA = a.contains("-")
        val preB = b.contains("-")
        if (preA && !preB) return -1
        if (!preA && preB) return 1
        return 0
    }

    private fun parts(v: String): IntArray {
        val out = intArrayOf(0, 0, 0)
        val m = Regex("\\d+").findAll(v.trim().removePrefix("v")).take(3).toList()
        for (i in m.indices) out[i] = m[i].value.toIntOrNull() ?: 0
        return out
    }

    private fun httpGet(url: String, timeoutMs: Int): String? {
        val conn = open(url, timeoutMs) ?: return null
        return try {
            conn.inputStream.bufferedReader().readText()
        } finally {
            conn.disconnect()
        }
    }

    private fun open(url: String, timeoutMs: Int): HttpURLConnection? = try {
        (URL(url).openConnection() as HttpURLConnection).apply {
            connectTimeout = timeoutMs
            readTimeout = timeoutMs
            instanceFollowRedirects = true
            setRequestProperty("User-Agent", "Abox-Terminal")
            setRequestProperty("Accept", "application/json")
            if (responseCode !in 200..299) {
                disconnect()
                return null
            }
        }
    } catch (_: Exception) {
        null
    }
}
