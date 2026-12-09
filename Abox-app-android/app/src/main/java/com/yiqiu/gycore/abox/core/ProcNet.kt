package com.yiqiu.gycore.abox.core

/**
 * `/proc/net/tcp{,6}` 与 `/proc/net/udp{,6}` 里的一条监听。
 *
 * 为什么要自己解析而不是 `ss`/`netstat`：Alpine 的 busybox 不一定带 `ss`，Debian 精简 rootfs
 * 里 `netstat` 也常常没有，而 `/proc/net/tcp` 一定有——共享 netns 下它反映的就是这台设备
 * 真实的监听表，正是「哪些端口对外可达」的答案。
 */
data class PortListen(
    val proto: String,
    val port: Int,
    val bind: String,
    /** 绑在全地址上（0.0.0.0 / :: / ::ffff:0.0.0.0）才算局域网可达；只绑 127.x 就不是。 */
    val lanReachable: Boolean,
)

object ProcNet {

    /**
     * 输入是容器里那条 shell 的原文输出，长这样：
     *
     * ```
     * # me 0
     * # tcp
     *    0: 0000...0000:4DEF 0000...:0000 0A ... 10197 0 225554 1 ...
     * # udp
     *   445: 00000000:AB61 00000000:0000 87 ... 1001 0 34977 2 ...
     * ```
     *
     * 为什么在 Kotlin 里解析而不是容器里 awk：容器里 `awk` 的实现随发行版变（busybox /
     * mawk / gawk 对 `-v` 与转义的处理不完全一致），而 `/proc/net/tcp` 的字段布局是内核
     * 定的。逻辑挪到自己这边才能被单测覆盖，也少一层引号地狱。
     *
     * 只报属于容器的监听：共享 netns 下这张表是**整机**的，Android 自己的 socket 也在里面，
     * 而容器里的进程跑在 root 或实例的 `-u` 账号下——所以按 `# me` 那一行的 uid 过滤。
     */
    fun parse(text: String): List<PortListen> {
        var proto = ""
        var me = -1
        val out = ArrayList<PortListen>()
        val seen = HashSet<String>()
        for (raw in text.lineSequence()) {
            val line = raw.trim()
            if (line.isEmpty()) continue
            if (line.startsWith("# ")) {
                val rest = line.substring(2).trim()
                when {
                    rest.startsWith("me ") -> me = rest.substring(3).trim().toIntOrNull() ?: -1
                    else -> proto = rest.lowercase()
                }
                continue
            }
            val f = line.split(' ').filter { it.isNotEmpty() }
            if (f.size < 8 || proto.isEmpty()) continue
            val uid = f[7].toIntOrNull() ?: continue
            if (uid != 0 && uid != me) continue
            val st = f[3]
            // tcp 的 LISTEN 是 0A；udp 没有 LISTEN 态，已绑定就是 07/08，而 01 是 ESTABLISHED
            val listening = if (proto.startsWith("tcp")) st == "0A" else st != "01"
            if (!listening) continue
            val addr = f[1]
            val idx = addr.lastIndexOf(':')
            if (idx <= 0 || idx == addr.length - 1) continue
            val hexAddr = addr.substring(0, idx).uppercase()
            val port = addr.substring(idx + 1).toLongOrNull(16)?.toInt() ?: continue
            if (port <= 0 || port > 65535) continue
            val base = proto.substringBefore("6")
            val bind = describeBind(hexAddr)
            if (!seen.add("$base/$port/$bind")) continue
            out.add(PortListen(base, port, bind, isWildcard(hexAddr)))
        }
        return out.sortedWith(compareBy({ it.proto }, { it.port }))
    }

    /** 全地址绑定：IPv4 的 00000000、IPv6 全零、以及 v4-mapped 的后 12 位全零。 */
    private fun isWildcard(hexAddr: String): Boolean = when (hexAddr.length) {
        8 -> hexAddr == "00000000"
        32 -> hexAddr == "0".repeat(32) ||
            (hexAddr.startsWith("0000000000000000FFFF0000") && hexAddr.endsWith("00000000"))
        else -> false
    }

    /** 十六进制地址写成能读的形式；只认全零/回环/任意 v6，其余按族标注而不硬解小端。 */
    private fun describeBind(hexAddr: String): String = when {
        hexAddr.length == 8 -> when (hexAddr) {
            "00000000" -> "0.0.0.0"
            "0100007F" -> "127.0.0.1"
            else -> "IPv4"
        }
        hexAddr.length == 32 -> when {
            hexAddr == "0".repeat(32) -> "::"
            hexAddr.startsWith("0000000000000000FFFF0000") -> {
                val tail = hexAddr.substring(24)
                if (tail == "00000000") "::ffff:0.0.0.0"
                else if (tail == "0100007F") "::ffff:127.0.0.1"
                else "IPv6"
            }
            else -> "IPv6"
        }
        else -> "?"
    }
}
