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
    /** 持有这个监听 socket 的进程名（comm），来自 `/proc/<pid>/comm`；查不到就为空。 */
    val process: String = "",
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
     * # proc
     *   225554 1234 sshd
     *   2396282 1234 nginx
     * ```
     *
     * `# proc` 段是 `inode pid comm` 三列，由 shell 遍历每个进程的 fd 目录里的
     * `socket:[inode]` 链接得到，用来把监听 socket 反查回持有它的进程（即服务名）。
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
        val inodeProc = HashMap<String, String>()
        val out = ArrayList<PortListen>()
        val seen = HashSet<String>()

        // 第一遍只收 # proc 段：监听行比它先到，单循环里 inode→comm 映射还没填好，
        // 等全部 proc 行读完再回头给监听行配对。
        var inProc = false
        for (raw in text.lineSequence()) {
            val line = raw.trim()
            if (line.startsWith("# ")) {
                inProc = line.substring(2).trim() == "proc"
                continue
            }
            if (!inProc) continue
            // inode 十进制 ／ pid ／ comm（comm 里可能有空格，取前两列剩下的拼回）
            val f = line.split(' ').filter { it.isNotEmpty() }
            if (f.size >= 3) {
                inodeProc[f[0]] = f.subList(2, f.size).joinToString(" ")
            }
        }

        // 第二遍处理监听行
        proto = ""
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
            if (f.size < 10 || proto.isEmpty() || proto == "proc") continue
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
            out.add(PortListen(base, port, bind, isWildcard(hexAddr), inodeProc[f[9]] ?: ""))
        }
        return out.sortedWith(compareBy({ it.proto }, { it.port }))
    }

    /**
     * `ss -lntup` 输出的解析入口：命令输出以 `# ss me <uid>` 开头走这里，否则走 [parse]。
     *
     * 输入格式：
     * ```
     * # ss me 0
     * Netid  State  Recv-Q Send-Q  Local Address:Port  Peer Address:Port  Process
     * tcp    LISTEN 0      128     0.0.0.0:22          0.0.0.0:*  users:(("sshd",pid=6235,fd=6))
     * tcp    LISTEN 0      511     *:80                *:*        users:(("apache2",pid=6233,fd=4))
     * # uid
     * 6235 0  0  0  0
     * 6233 0  0  0  0
     * ```
     *
     * ss 是整机的监听表（共享 netns），行里的 pid 在 `# uid` 段映射回 uid，
     * 只留 uid 为 0 或 `# ss me` 那行（容器自己的）的行。
     */
    fun parseSs(text: String): List<PortListen> {
        var me = -1
        var inUid = false
        val uidOf = HashMap<String, Int>()
        val rows = ArrayList<SsRow>()
        for (raw in text.lineSequence()) {
            val line = raw.trim()
            if (line.isEmpty()) continue
            if (line.startsWith("# ")) {
                val rest = line.substring(2).trim()
                when {
                    rest.startsWith("ss me ") -> me = rest.substring(6).trim().toIntOrNull() ?: -1
                    rest == "uid" -> inUid = true
                    else -> inUid = false
                }
                continue
            }
            if (inUid) {
                val f = line.split(Regex("\\s+")).filter { it.isNotEmpty() }
                if (f.size >= 2) uidOf[f[0]] = f[1].toIntOrNull() ?: -1
                continue
            }
            if (line.startsWith("Netid")) continue // 表头
            val f = line.split(Regex("\\s+")).filter { it.isNotEmpty() }
            if (f.size < 6) continue
            val ssRow = parseSsRow(f)
            if (ssRow != null) rows += ssRow
        }
        val seen = HashSet<String>()
        val out = ArrayList<PortListen>()
        for (row in rows) {
            // 行的任意一个 pid 命中容器 uid（root 或 me）才算容器的监听
            val mine = row.pids.any { uidOf[it] == 0 || uidOf[it] == me }
            if (!mine) continue
            if (!seen.add("${row.proto}/${row.port}/${row.bind}")) continue
            out.add(PortListen(row.proto, row.port, row.bind, row.lanReachable, row.process))
        }
        return out.sortedWith(compareBy({ it.proto }, { it.port }))
    }

    private data class SsRow(
        val proto: String,
        val port: Int,
        val bind: String,
        val lanReachable: Boolean,
        val process: String,
        val pids: List<String>,
    )

    /** 解析一行 ss 输出：Netid State RecvQ SendQ Local Peer [Process...] */
    private fun parseSsRow(f: List<String>): SsRow? {
        if (f.size < 5) return null
        val netid = f[0].lowercase()
        val state = f[1]
        val proto = netid.substringBefore("6")
        val local = f[4]
        // 只留 tcp 的 LISTEN 与 udp 的 UNCONN（已绑定）
        val listening = if (proto == "tcp") state == "LISTEN" else state == "UNCONN"
        if (!listening) return null
        val idx = local.lastIndexOf(':')
        if (idx <= 0 || idx == local.length - 1) return null
        val port = local.substring(idx + 1).toIntOrNull() ?: return null
        if (port <= 0 || port > 65535) return null
        var bind = local.substring(0, idx)
        bind = bind.removePrefix("[").removeSuffix("]").substringBefore("%")
        // ss 的 `*` 是 v6 双栈通配，归一成 0.0.0.0 与 /proc/net 路径显示一致
        if (bind == "*") bind = "0.0.0.0"
        val lan = isSsWildcard(bind)
        // Process 列（f[6..]）形如 users:(("sshd",pid=6235,fd=6),...)
        val procCol = if (f.size > 6) f.subList(6, f.size).joinToString(" ") else ""
        val name = Regex("\\(\\(\"([^\"]+)\"").find(procCol)?.groupValues?.get(1) ?: ""
        val pids = Regex("pid=(\\d+)").findAll(procCol).map { it.groupValues[1] }.toList()
        return SsRow(proto, port, bind, lan, name, pids)
    }

    /** ss 的 Local 列：`0.0.0.0`、`::`、`*`（v4/v6 双栈通配）与 v4-mapped 全零算局域网可达。 */
    private fun isSsWildcard(bind: String): Boolean = when (bind) {
        "0.0.0.0", "::", "*" -> true
        else -> bind.startsWith("::ffff:") && bind.endsWith("0.0.0.0")
    }

    /** 命令输出可能是 ss（`# ss me`）也可能是 /proc/net（`# me`），按首行标记分派。 */
    fun parseAny(text: String): List<PortListen> {
        for (raw in text.lineSequence()) {
            val line = raw.trim()
            if (line.startsWith("# ")) {
                return if (line.substring(2).trim().startsWith("ss me ")) parseSs(text) else parse(text)
            }
        }
        return parse(text)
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
