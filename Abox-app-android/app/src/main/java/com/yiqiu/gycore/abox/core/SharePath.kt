package com.yiqiu.gycore.abox.core

import java.io.File

/**
 * 表单里一条 `-s` 共享目录的规范化与校验。
 *
 * 单独拿出来是因为规则有几条容易写歪（`/sdcard` 软链接归一化、`宿主:容器` 拆分、
 * 只在有存储权限时才判存在性），留在 Composable 里就测不到，而这几条错了
 * 表现为「加了却没挂上」，是最难查的一类。
 */
object SharePath {

    enum class Reason {
        OK,

        /** 不在 /storage/emulated/0 下面 */
        BAD_HOST,

        /** 选中的就是根本身：那是把全部内部存储递进容器，而容器里是 root */
        ROOT_ITSELF,

        /** 前缀对，但那个目录不存在（有存储权限时才判得了） */
        NO_DIR,

        /** 容器内路径不是绝对路径 */
        BAD_GUEST,

        /** 已经加过同一条 */
        DUPLICATE,

        /** 容器里那个落点已经被别的共享占了：同一个 guest 挂两次，后一条会盖掉前一条 */
        GUEST_TAKEN,
    }

    /**
     * 归一化成 `宿主` 或 `宿主:容器`。
     *
     * `/sdcard` 是 `/storage/emulated/0` 的软链接：不统一的话同一个目录能以两种写法
     * 加两遍，而 abox 那边是两个不同的宿主路径、bind 出来的却是同一个目录。
     */
    fun normalize(raw: String): String {
        val host = raw.substringBefore(':').trim()
        val guest = raw.substringAfter(':', "").trim()
        if (host.isEmpty()) return ""
        val fixed = when {
            host == "/sdcard" -> Paths.SHARABLE_ROOT
            host.startsWith("/sdcard/") -> Paths.SHARABLE_ROOT + host.removePrefix("/sdcard")
            else -> host
        }.trimEnd('/')
        if (fixed.isEmpty()) return ""
        return if (guest.isEmpty() || guest == fixed) fixed else "$fixed:$guest"
    }

    /**
     * @param hasStorageAccess 有没有「所有文件访问」。没有时 /storage 会被系统读成空的
     *   而不是报错，这时不判存在性——否则权限问题会被误报成「目录不存在」。
     */
    fun check(normalized: String, existing: List<String>, hasStorageAccess: Boolean): Reason {
        if (normalized.isEmpty()) return Reason.BAD_HOST
        // 尾部斜杠在这里也吃掉：check 拿到的是 normalize 的结果，但 normalize 之外
        // 还有粘贴进来的路径，`/storage/emulated/0/` 判成合法会把整个根共享出去
        val host = normalized.substringBefore(':').trimEnd('/')
        if (host == Paths.SHARABLE_ROOT) return Reason.ROOT_ITSELF
        if (!host.startsWith(Paths.SHARABLE_ROOT + "/")) return Reason.BAD_HOST
        if (hasStorageAccess && !File(host).isDirectory) return Reason.NO_DIR
        val guest = normalized.substringAfter(':', "")
        if (guest.isNotEmpty() && !guest.startsWith("/")) return Reason.BAD_GUEST
        if (existing.contains(normalized)) return Reason.DUPLICATE
        return Reason.OK
    }


    /**
     * 组装一条完整的 `-s` 参数：`宿主` 或 `宿主:容器`。
     *
     * 容器内落点默认是 /storage —— 选的那个目录的内容直接出现在那里，
     * 符合 Android 上「/storage 就是内部存储」的直觉，也省得在容器里敲
     * /storage/emulated/0/xxx 这种深路。第一条占 /storage，再加第二条时自动挪到
     * /storage/<目录名>；用户显式写了 `:容器路径` 就照他的来。
     */
    fun make(raw: String, existing: List<String>, hasStorageAccess: Boolean): Pair<String, Reason> {
        val hostOnly = normalize(raw).substringBefore(':')
        if (hostOnly.isEmpty()) return "" to Reason.BAD_HOST
        val explicit = normalize(raw).substringAfter(':', "")
        val guest = when {
            explicit.isNotEmpty() -> explicit
            else -> suggestGuest(hostOnly, existing)
        }
        val spec = if (guest == hostOnly) hostOnly else "$hostOnly:$guest"
        val reason = check(spec, existing, hasStorageAccess)
        if (reason != Reason.OK) return spec to reason
        if (guest != hostOnly && existing.any { it.substringAfter(':', "") == guest }) {
            return spec to Reason.GUEST_TAKEN
        }
        return spec to Reason.OK
    }

    /** 建议的容器内落点：/storage 没被占就用它，否则退到 /storage/<目录名>。 */
    fun suggestGuest(host: String, existing: List<String>): String {
        val used = existing.map { it.substringAfter(':', "") }.toSet()
        if (Paths.SHARABLE_GUEST !in used) return Paths.SHARABLE_GUEST
        val alt = Paths.SHARABLE_GUEST + "/" + host.trimEnd('/').substringAfterLast('/')
        return alt
    }
}
