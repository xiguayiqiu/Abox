package com.yiqiu.gycore.abox.terminal

import org.json.JSONArray
import java.util.concurrent.TimeUnit

/** 设备上 su / abox 的探测与命令拼装，落点口径与主程序 core/Paths.kt 保持同一份顺序。 */
object AboxEnv {

    /**
     * abox 二进制的唯一落点：App 从 APK 内置资产直接写的 `/data/local/abox/bin/abox`。
     * 项目不再发 root 模块，模块目录只剩「旧安装探测器」的身份；换文件靠 mv、装完当场可执行。
     */
    const val BIN_DIR = "/data/local/abox/bin"
    const val BIN = "/data/local/abox/bin/abox"

    // 以下全是**旧安装的只读候选**：只用来探测，新代码一律不往里写。
    const val LEGACY_MODULE_DIR = "/data/adb/modules/abox"
    const val LEGACY_MODULE_BIN = "/data/adb/modules/abox/system/bin/abox"
    const val LEGACY_MODULE_BIN_ALT = "/data/adb/modules/abox/bin/abox"
    // 旧模块 bind mount 到这里的副本：清理流程会 umount + rm 摘掉，探测时仍要认它。
    const val SYSTEM_BIN = "/system/bin/abox"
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
        BIN,
        LEGACY_MODULE_BIN,
        LEGACY_MODULE_BIN_ALT,
        SYSTEM_BIN,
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
     * 落点排第一：它就是当前版本。后面依次是 App 建软链接用的持久目录（APatch / KernelSU
     * 自己的 bin）和旧安装位置，只为装着老版本的设备还能敲到 abox。这些目录大多要 root
     * 才读得到（`/data/adb`、`/data/adb/modules` 是 0700），所以这条 PATH 只在 su 下有意义。
     */
    fun withAboxPath(shellCmd: String): String =
        "export PATH=$BIN_DIR:/data/adb/ap/bin:/data/adb/ksu/bin:$LEGACY_PERSISTENT_BIN_DIR:" +
            "$LEGACY_MODULE_DIR/system/bin:$LEGACY_TMP_BIN/bin:/system/bin:/system/xbin:\$PATH; $shellCmd"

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
            val candidates = ABOX_CANDIDATES
            val list = candidates.joinToString(" ") { shellQuote(it) }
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
     * `abox sessions -n <name> -j` 的会话列表；null 表示拿不到
     * （没有 su、没有 abox，或设备上的 abox 还不认识 sessions 命令）。
     *
     * exec-1 这类非数字号是执行命令留下的临时会话，不是用户意义上的"会话"，直接丢掉。
     */
    fun sessions(name: String): List<AboxSession>? {
        val bin = resolveAbox() ?: return null
        val (out, _) = runSuShell("${shellQuote(bin)} sessions -n ${shellQuote(name)} -j") ?: return null
        val start = out.indexOf('[')
        if (start < 0) return null
        val arr = runCatching { JSONArray(out.substring(start)) }.getOrNull() ?: return null
        val items = ArrayList<AboxSession>(arr.length())
        for (i in 0 until arr.length()) {
            val o = arr.optJSONObject(i) ?: continue
            // finished 的会话接不回去（abox shell 会把它换成一个新进程），
            // 列出来只会多一个点了就“复活”的幽灵号
            if (o.optBoolean("finished")) continue
            val id = o.optString("id").toIntOrNull() ?: continue
            items.add(AboxSession(id, o.optInt("pid"), o.optInt("clients")))
        }
        items.sortBy { it.id }
        return items
    }

    /** 运行中的实例别名：只有这些连得上，已停止的列出来点了也没用。 */
    fun runningInstances(): List<String>? {
        val json = instancesJson() ?: return null
        val arr = runCatching { JSONArray(json) }.getOrNull() ?: return null
        val out = ArrayList<String>(arr.length())
        for (i in 0 until arr.length()) {
            val o = arr.optJSONObject(i) ?: continue
            if (o.optString("state") == "running") out.add(o.optString("name"))
        }
        return out
    }

    /** 结束会话的命令文本，语义是「把那台终端关掉」：先 HUP，撑不住再 SIGKILL。 */
    fun killCommandFor(name: String, session: Int): String? {
        val bin = resolveAbox() ?: return null
        return withAboxPath("${shellQuote(bin)} sessions -n ${shellQuote(name)} --kill $session")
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
    fun shellCommandFor(name: String, session: Int, cols: Int = 0, rows: Int = 0): String? {
        val bin = resolveAbox() ?: return null
        // 尺寸在建会话时就带上：容器里的 PTY 要是按 80x24 建起来，vim 的第一帧就按错误尺寸
        // 排版，等后面 resize 追上已经闪过一次了。
        val size = if (cols > 0 && rows > 0) " --cols $cols --rows $rows" else ""
        return withAboxPath("${shellQuote(bin)} -n ${shellQuote(name)} shell $session" + size)
    }

    /**
     * 接虚拟机串口控制台的命令：`abox vm console -n <别名>`。
     *
     * 与 [shellCommandFor] 同一条通道（su -c + 裸管道）：abox 那边只在 stdin 是终端时
     * 才切原始模式，管道下照样把字节转给控制台，Ctrl-] 脱离也照旧生效。
     * 探测不到 abox 时返回 null，让界面直接说明原因。
     */
    fun vmConsoleCommandFor(name: String): String? {
        val bin = resolveAbox() ?: return null
        return withAboxPath("${shellQuote(bin)} vm console -n ${shellQuote(name)}")
    }

    /**
     * 把 App 终端网格尺寸实时推给虚拟机控制台：`abox vm resize` →
     * QMP qom-set → QEMU 发 VIRTIO_CONSOLE_F_SIZE config 通知 →
     * 客户机 virtio_console 驱动对 tty 发 TIOCSWINSZ → 前台进程组收到 SIGWINCH。
     *
     * 旧版 abox / 旧 QEMU 没有这条链路，会拿到非零退出——调用方不必特殊处理。
     */
    fun resizeVmConsole(name: String, cols: Int, rows: Int): Boolean {
        if (cols <= 0 || rows <= 0) return false
        val bin = resolveAbox() ?: return false
        val cmd = "${shellQuote(bin)} vm resize -n ${shellQuote(name)}" +
            " --cols $cols --rows $rows"
        val (_, code) = runSuShell(cmd, timeoutSec = 10) ?: return false
        return code == 0
    }

    /**
     * 把窗口尺寸同步给正在跑的会话：`abox resize` → holder 对 PTY 发 TIOCSWINSZ →
     * 内核给前台进程组发 SIGWINCH，程序自己重画。
     *
     * 旧版 abox 没有这条命令，会拿到非零退出——调用方不必特殊处理，后果只是尺寸没跟上。
     */
    fun resizeSession(name: String, session: Int, cols: Int, rows: Int): Boolean {
        if (cols <= 0 || rows <= 0) return false
        val bin = resolveAbox() ?: return false
        val cmd = "${shellQuote(bin)} -n ${shellQuote(name)} resize" +
            " --session $session --rows $rows --cols $cols"
        val (_, code) = runSuShell(cmd, timeoutSec = 10) ?: return false
        return code == 0
    }
}

/** 实例里一个活着的会话：号、进程、已接入的客户端数。 */
data class AboxSession(val id: Int, val pid: Int, val clients: Int)
