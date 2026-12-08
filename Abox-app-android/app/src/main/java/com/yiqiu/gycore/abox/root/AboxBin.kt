package com.yiqiu.gycore.abox.root

import com.yiqiu.gycore.abox.core.Paths
import com.yiqiu.gycore.abox.core.SettingsStore
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

/**
 * abox 二进制的解析：设置 > 30 秒缓存 > 候选探测 > 裸 abox（PATH）。
 *
 * 候选顺序按「谁更新鲜」排：落点 /data/local/abox/bin/abox 由 App 安装时维护，始终跟内置版本一致；
 * 后面那些（旧模块目录、/system/bin/abox 挂载视图）只是让装着老版本的设备还能找到 abox。
 */
class AboxBin(
    private val shell: RootShell,
    private val settings: SettingsStore,
) {
    private val mutex = Mutex()
    private var cache = ""
    private var cachedAt = 0L

    fun resetCache() {
        cache = ""
        cachedAt = 0L
    }

    /**
     * 一次 su 调用问完所有候选。
     *
     * 逐个起 su 探测的话，没装 abox 的设备上要连打好几次，每次都可能在 root 管理器里
     * 弹一次授权——界面就卡在「正在检查设备状态」。
     * 空串 = 这台设备上跑不起来任何 abox。
     */
    suspend fun resolve(): String {
        val st = settings.load()
        mutex.withLock {
            val now = System.currentTimeMillis()
            if (cache.isNotEmpty() && now - cachedAt < 30_000) return cache

            // 设置里的路径也要探一次：旧版把二进制装在 /data/local/tmp，重启后被系统清掉，
            // 抱着死路径不放会一直报「找不到 abox」。放在最前面，尊重用户的手动选择。
            val candidates = if (st.aboxPath.isNotEmpty()) {
                listOf(st.aboxPath) + Paths.ABOX_CANDIDATES
            } else {
                Paths.ABOX_CANDIDATES
            }
            val found = probe(candidates)
            if (found != null) {
                cache = found
                cachedAt = now
                // 持久化探测结果，后续启动直接命中，避免重复 su 探测又弹一次授权。
                if (found != st.aboxPath) settings.saveBlocking(st.copy(aboxPath = found))
                return found
            }
            // 裸 PATH 兜底：su 的 PATH 里可能已经有管理器补的软链接。
            val viaPath = probe(listOf("abox"))
            if (viaPath != null) {
                cache = viaPath
                cachedAt = now
                return viaPath
            }
            return ""
        }
    }

    /** 空串 = 没找到；其余为实际可用的路径。 */
    suspend fun detect(): String {
        val st = settings.load()
        if (st.aboxPath.isNotEmpty() && probe(listOf(st.aboxPath)) != null) return st.aboxPath
        return resolve()
    }

    private suspend fun probe(candidates: List<String>): String? {
        val list = candidates.joinToString(" ") { Paths.quote(it) }
        val script = """
for p in $list ; do
  # 解包丢了执行位的情况很常见（zip 里 0755、落地 0644）：补一次再判，
  # 否则「二进制装了、文件在、App 却说找不到 abox」。
  [ -f "${'$'}p" ] && [ ! -x "${'$'}p" ] && chmod 0755 "${'$'}p" 2>/dev/null
  [ -x "${'$'}p" ] || continue
  "${'$'}p" version >/dev/null 2>&1 && { echo "${'$'}p"; exit 0; }
done
exit 1
""".trimIndent()
        val r = shell.run(script, 30)
        if (r.failure != null || r.exitCode != 0) return null
        val line = r.stdout.lineSequence().map { it.trim() }.firstOrNull { it.isNotEmpty() } ?: return null
        // 只认路径形状的输出，别把 version 文本或告警当成路径返回。
        return if (line == "abox" || line.startsWith("/")) line else null
    }

    /** 旧版 abox 没有 rootfs 子命令，用 --help 探（unknown command 不会 0 退出）。 */
    suspend fun supportsUnpack(bin: String): Boolean =
        shell.run(Paths.quote(bin) + " rootfs --help", 15).ok
}
