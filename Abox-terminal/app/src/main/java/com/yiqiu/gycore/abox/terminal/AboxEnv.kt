package com.yiqiu.gycore.abox.terminal

import java.util.concurrent.TimeUnit

/** 设备上 su / abox 的探测与命令拼装，口径与 Abox-app 的 runner.go 一致。 */
object AboxEnv {

    /**
     * abox 二进制在设备上的唯一落点：/data/local/abox/bin/abox（在 /data 上，重启保留）。
     * 本项目已不再提供 root 模块，root shell 里能直接敲 abox 靠把它软链接进
     * 管理器的持久 bin 目录；下面的历史位置只做只读探测，不再写入。
     * 与 Abox App 侧（runner.go）保持同一份顺序。
     */
    const val ABOX_BIN_DIR = "/data/local/abox/bin"
    const val ABOX_BIN = "/data/local/abox/bin/abox"

    // 历史落点：旧版模块（含它的 magic mount 视图）与旧版 App 留下的位置。
    // 装着旧版的设备升级后仍要能找到 abox，所以只认不写。
    const val LEGACY_MODULE_BIN = "/data/adb/modules/abox/system/bin/abox"
    const val LEGACY_MODULE_BIN_ALT = "/data/adb/modules/abox/bin/abox"
    const val LEGACY_SYSTEM_BIN = "/system/bin/abox" // 旧模块 bind mount 的副本，清理时 umount + rm 摘掉
    const val LEGACY_PERSISTENT_BIN_DIR = "/data/adb/abox/bin"
    const val LEGACY_PERSISTENT_BIN = "/data/adb/abox/bin/abox"
    const val LEGACY_TMP_BIN = "/data/local/tmp/abox"

    // 不同 Root 方案给普通应用的 su 入口不一样（Magisk/KernelSU 走 PATH，APatch 常见 /data/adb/ap/bin）。
    private val SU_CANDIDATES = listOf(
        "su",
        "/system/bin/su",
        "/system/xbin/su",
        "/debug_ramdisk/su",
        "/sbin/su",
        "/data/adb/ap/bin/su",
        "/data/adb/ksu/bin/su",
    )

    private val ABOX_CANDIDATES = listOf(
        ABOX_BIN,
        LEGACY_MODULE_BIN,
        LEGACY_MODULE_BIN_ALT,
        LEGACY_SYSTEM_BIN,
        LEGACY_PERSISTENT_BIN,
        LEGACY_TMP_BIN,
        "$LEGACY_TMP_BIN/bin/abox",
        "/data/abox/abox",
    )

    @Volatile private var suCache: String? = null
    @Volatile private var aboxCache: String? = null

    fun shellQuote(s: String): String = "'" + s.replace("'", "'\\''") + "'"

    /**
     * 给一段 shell 命令前置 abox 的 PATH。
     *
     * 唯一落点排在最前，历史位置只排在后面兜底；`/data/adb` 本身是 0700 root，
     * 所以这条 PATH 只在 su 下有意义。
     * `/sbin`、`/debug_ramdisk` 仍然读（旧版模块的 service.sh 可能把链接建在那儿），
     * 但本应用不再往它们写任何东西——不在 /data 上的东西重启就没了。
     */
    fun withAboxPath(shellCmd: String): String =
        "export PATH=$ABOX_BIN_DIR:$LEGACY_PERSISTENT_BIN_DIR:$LEGACY_TMP_BIN/bin:/system/bin:/system/xbin:/sbin:/debug_ramdisk:/data/adb/ap/bin:/data/adb/ksu/bin:\$PATH; $shellCmd"

    /** 运行一段 shell（经由 su），返回 (stdout+stderr 合并, exitCode)。null 表示没有可用的 su。 */
    fun runSuShell(cmd: String, timeoutSec: Long = 20): Pair<String, Int>? {
        val su = resolveSu() ?: return null
        return try {
            val pb = ProcessBuilder(su, "-c", withAboxPath(cmd))
            pb.redirectErrorStream(true)
            pb.environment()["TERM"] = "xterm-256color"
            val p = pb.start()
            val out = p.inputStream.bufferedReader().readText()
            if (!p.waitFor(timeoutSec, TimeUnit.SECONDS)) {
                p.destroy()
                return out to -1
            }
            out to p.exitValue()
        } catch (e: Exception) {
            ("${e.message}") to -1
        }
    }

    fun resolveSu(): String? {
        suCache?.let { return it }
        synchronized(this) {
            suCache?.let { return it }
            for (c in SU_CANDIDATES) {
                try {
                    val pb = ProcessBuilder(c, "-c", "id -u")
                    pb.redirectErrorStream(true)
                    val p = pb.start()
                    val out = p.inputStream.bufferedReader().readText().trim()
                    if (!p.waitFor(8, TimeUnit.SECONDS)) {
                        p.destroy()
                        continue
                    }
                    if (p.exitValue() == 0 && out == "0") {
                        suCache = c
                        return c
                    }
                } catch (_: Exception) {
                }
            }
        }
        return null
    }

    /**
     * 找出这台设备上真能跑的 abox。
     *
     * 一次 su 调用问完所有候选：逐个起 su 的话，没装 abox 的设备上要连打 6 次，
     * 每次都可能让 root 管理器弹一次授权，终端启动就卡在那儿。
     */
    fun resolveAbox(): String? {
        aboxCache?.let { return it }
        synchronized(this) {
            aboxCache?.let { return it }
            val su = resolveSu() ?: return null
            val list = ABOX_CANDIDATES.joinToString(" ") { shellQuote(it) }
            val script = """
for p in $list ; do
  # 解包丢了执行位的情况很常见（zip 里 0755、落地 0644）：补一次再判
  [ -f "${'$'}p" ] && [ ! -x "${'$'}p" ] && chmod 0755 "${'$'}p" 2>/dev/null
  [ -x "${'$'}p" ] || continue
  "${'$'}p" version >/dev/null 2>&1 && { echo "${'$'}p"; exit 0; }
done
command -v abox 2>/dev/null && exit 0
exit 1
""".trimIndent()
            val out = try {
                val pb = ProcessBuilder(su, "-c", withAboxPath(script))
                pb.redirectErrorStream(true)
                val p = pb.start()
                val text = p.inputStream.bufferedReader().readText().trim()
                if (!p.waitFor(30, TimeUnit.SECONDS)) {
                    p.destroy()
                    return null
                }
                if (p.exitValue() != 0) return null
                text
            } catch (_: Exception) {
                return null
            }
            val found = out.lineSequence().map { it.trim() }.firstOrNull { it.isNotEmpty() && !it.contains(' ') }
                ?: return null
            aboxCache = found
            return found
        }
    }

    fun resetCaches() {
        suCache = null
        aboxCache = null
    }

    /** `abox ps -a -j` 的 JSON 文本；无 su/无 abox 时返回 null。 */
    fun instancesJson(): String? {
        val bin = resolveAbox() ?: return null
        val (out, code) = runSuShell("${shellQuote(bin)} ps -a -j") ?: return null
        if (code != 0 && out.isBlank()) return null
        val start = out.indexOf('[')
        if (start < 0) return null
        return out.substring(start)
    }

    /**
     * 进入实例的终端命令：`abox -n <name> shell <session>`，不经任何中转工具。
     *
     * 会话的 PTY 由 abox 在容器里自己分配（shell 请求固定 Tty=true），App 这侧只要
     * 裸字节管道，所以旧版借的 script(1) 是多余的；Android 17 的 toybox 里已经没有
     * script，包一层只会让根 shell 回一句 `inaccessible or not found` 然后 127 退出。
     *
     * 探测不到 abox 时返回 null，让界面直接说明原因，而不是把 "abox" 当命令丢给 sh。
     */
    fun shellCommandFor(name: String, session: Int): String? {
        val bin = resolveAbox() ?: return null
        return withAboxPath("${shellQuote(bin)} -n ${shellQuote(name)} shell $session")
    }
}
