package com.yiqiu.gycore.abox.abox

import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.abox.AboxCli.Companion.isArchivePath
import com.yiqiu.gycore.abox.abox.AboxCli.Companion.splitMarks
import com.yiqiu.gycore.abox.abox.AboxCli.Companion.validAliasName
import com.yiqiu.gycore.abox.core.Outcome
import com.yiqiu.gycore.abox.core.Paths
import com.yiqiu.gycore.abox.core.PortListen
import com.yiqiu.gycore.abox.core.ProcNet
import com.yiqiu.gycore.abox.core.Tr
import com.yiqiu.gycore.abox.core.json
import com.yiqiu.gycore.abox.root.AboxBin
import com.yiqiu.gycore.abox.root.RootShell
import com.yiqiu.gycore.abox.root.describe
import kotlinx.serialization.KSerializer
import kotlinx.serialization.Serializable
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive

/**
 * abox CLI 的调用面。容器逻辑一律留在二进制里，App 只负责拼命令、解 JSON、给界面读数——
 * 这条边界是本次原生化的前提：不在 Kotlin 里重写第二套容器实现。
 */
class AboxCli(
    private val shell: RootShell,
    private val bin: AboxBin,
    private val tr: Tr,
) {

    private val instanceList = ListSerializer(InstanceRow.serializer())

    /** 一次 su 调用取 version + check + ps，减少 Root 管理器的授权弹窗次数。 */
    suspend fun info(): Outcome<EnvSummary> {
        val sum = EnvSummary()
        val b = bin.detect()
        if (b.isEmpty()) {
            sum.error = tr[R.string.abox_bin_not_found]
            return Outcome.ok(sum)
        }
        sum.found = true
        sum.aboxPath = b
        val line = Paths.quote(b)
        val script = "echo @@VER@@; $line version 2>/dev/null; " +
            "echo @@CHK@@; $line check -j 2>/dev/null; " +
            "echo @@PS@@; $line ps -j 2>/dev/null"
        val r = shell.run(script, 90)
        if (r.failure != null) return Outcome.fail(tr[R.string.abox_info_failed, describe(r.failure)])

        val (ver, chk, ps) = splitMarks(r.stdout)
        sum.version = ver.lineSequence().firstOrNull()?.trim() ?: ""
        decode(CheckResult.serializer(), chk)?.let {
            sum.runnable = it.runnable
            sum.suggest = it.suggest
        }
        decode(instanceList, ps)?.let { rows ->
            sum.total = rows.size
            sum.running = rows.count { it.state == "running" }
        }
        return Outcome.ok(sum)
    }

    /** check 的 JSON 结论在 runnable=false 时依然要交给界面，不能按退出码丢掉。 */
    suspend fun check(): Outcome<CheckResult> =
        runJson(CheckResult.serializer(), conclusive = true, timeoutSec = 60, args = listOf("check", "-j"))

    suspend fun doctor(): Outcome<DoctorResult> =
        runJson(DoctorResult.serializer(), conclusive = true, timeoutSec = 60, args = listOf("doctor", "-j"))

    suspend fun instances(all: Boolean = false): Outcome<List<InstanceRow>> {
        val args = mutableListOf("ps", "-j")
        if (all) args.add("-a")
        return runJson(instanceList, conclusive = true, timeoutSec = 30, args = args)
    }

    suspend fun detail(name: String): Outcome<JsonObject> {
        if (name.isEmpty()) return Outcome.fail(tr[R.string.abox_missing_alias])
        return runJson(
            JsonObject.serializer(),
            conclusive = true,
            timeoutSec = 30,
            args = listOf("status", "-n", name, "-j"),
        )
    }

    suspend fun start(req: StartRequest): Outcome<Unit> {
        if (req.name.isEmpty() || req.source.isEmpty()) return Outcome.fail(tr[R.string.abox_name_source_required])
        if (req.name.any { it.isWhitespace() || it == '/' || it == '"' || it == '\'' }) {
            return Outcome.fail(tr[R.string.abox_name_invalid_chars])
        }
        if (req.source.lowercase().endsWith(".ext4")) {
            return Outcome.fail(tr[R.string.abox_ext4_unsupported])
        }
        val args = mutableListOf("start", "-r", req.source, "-n", req.name)
        if (req.net) args.add("--net")
        req.shares.filter { it.isNotEmpty() }.forEach {
            args.add("-s")
            args.add(it)
        }
        if (req.dns.isNotEmpty()) {
            args.add("--dns")
            args.add(req.dns)
        }
        if (req.shell.isNotEmpty()) {
            args.add("--shell")
            args.add(req.shell)
        }
        if (req.user.isNotBlank()) {
            args.add("-u")
            args.add(req.user.trim())
        }
        // 自启：一行一条，按顺序传给 abox（可重复的 -x）。整段空白就是不声明，
        // 让容器里的 /etc/abox.init.d 自己说话。
        val cmds = req.init.lines().map { it.trim() }.filter { it.isNotEmpty() }
        if (cmds.size > MAX_INIT_CMDS) {
            return Outcome.fail(tr[R.string.abox_init_too_many, MAX_INIT_CMDS, cmds.size])
        }
        cmds.forEach {
            args.add("-x")
            args.add(it)
        }
        if (req.ports.isNotBlank()) {
            // 坏端口在提交前就拒：`-fd 8080,` 少一个端口比整个启动失败难查得多
            val normalized = normalizePorts(req.ports)
                ?: return Outcome.fail(tr[R.string.abox_ports_invalid])
            args.add("-fd")
            args.add(normalized)
        }
        return runText(120, args)
    }

    /**
     * 与 Go 侧 `inst.ParsePorts` 同一套规则：只收 1-65535，逗号分隔，去重升序。
     * 空项、非数字、越界一律返回 null；没有有效端口也返回 null（调用方只在非空时进来）。
     */
    private fun normalizePorts(raw: String): String? {
        val out = sortedSetOf<Int>()
        raw.split(",").forEach { piece ->
            val token = piece.trim()
            if (token.isEmpty()) return null
            val n = token.toIntOrNull() ?: return null
            if (n !in 1..65535) return null
            out.add(n)
        }
        return out.joinToString(",").ifEmpty { null }
    }

    suspend fun stop(name: String, force: Boolean = false, keep: Boolean = false): Outcome<Unit> {
        if (name.isEmpty()) return Outcome.fail(tr[R.string.abox_missing_alias])
        val args = mutableListOf("stop", "-n", name)
        if (force) args.add("--force")
        if (keep) args.add("--keep")
        return runText(120, args)
    }

    suspend fun stopAll(): Outcome<Unit> = runText(120, listOf("stop", "all"))

    /**
     * 删掉方案记录的 rootfs 落点（解包出来的目录）。
     *
     * 之前只认 `ABOX_HOME` 底下的路径，可解包区在 `/data/local/Abox/Roofs`——
     * 两个前缀不相交，于是「删方案顺带删 rootfs」这条路**从来没成功过**，一律 BADPATH。
     * 现在按 [Paths.DELETABLE_ROOTFS_ROOTS] 放行状态目录与新旧解包区；
     * 用户自己准备的目录（不在这几个前缀下）仍然一律拒删，毁掉别人的数据比留孤儿目录严重。
     */
    suspend fun removeRootfs(path: String): Outcome<String> {
        if (path.isEmpty()) return Outcome.fail(tr[R.string.abox_remove_rootfs_empty])
        if (Paths.DELETABLE_ROOTFS_ROOTS.none { path.startsWith("$it/") }) {
            return Outcome.fail(tr[R.string.abox_remove_rootfs_outside_home, path, Paths.ROOTFS_ROOT])
        }
        // shell 侧再挡一次：路径是拼进脚本的，不能只信 Kotlin 的判断
        val casePattern = Paths.DELETABLE_ROOTFS_ROOTS.joinToString("|") { "${it}/*" }
        val script = buildString {
            append("p=").append(Paths.quote(path)).append("\n")
            append("case \"\$p\" in $casePattern) ;; *) echo BADPATH; exit 0;; esac\n")
            append("rm -rf \"\$p\"\n")
            append("[ -e \"\$p\" ] && echo \"KEEP \$p\" || echo \"GONE \$p\"\n")
        }
        val r = shell.run(script, 120)
        if (r.failure != null) return Outcome.fail(tr[R.string.abox_remove_rootfs_failed, describe(r.failure)])
        val out = r.stdout
        when {
            out.contains("BADPATH") ->
                return Outcome.fail(tr[R.string.abox_remove_rootfs_outside_home, path, Paths.ROOTFS_ROOT])
            out.contains("KEEP ") -> return Outcome.fail(tr[R.string.abox_remove_rootfs_blocked, path])
        }
        return Outcome.ok(path)
    }

    /** 容器内执行一条命令：abox 的 exec=<cmd> 老语法。 */
    suspend fun exec(name: String, command: String): Outcome<JsonElement> {
        if (name.isEmpty() || command.isEmpty()) return Outcome.fail(tr[R.string.abox_name_command_required])
        return runJson(
            JsonElement.serializer(),
            conclusive = true,
            timeoutSec = 120,
            args = listOf("-n", name, "exec=$command", "-j"),
        )
    }

    /**
     * 容器里的服务清单（`arun ls -j`）。
     *
     * 三种结局要分开：容器里没装 arun、装了但监督进程没跑、跑着但列表为空——
     * 界面对这三件事的动作完全不同（装入 / 起实例 / 建定义），混成「空列表」就都没法用。
     */
    suspend fun arunList(name: String): ArunList {
        val out = runArun(name, "ls -j") ?: return ArunList(error = tr[R.string.abox_bad_output])
        if (out.code == 127 || (out.stdout.isBlank() && out.stderr.contains("not found"))) {
            return ArunList(missing = true)
        }
        if (out.code != 0 && out.stdout.isBlank()) {
            return ArunList(error = out.stderr.ifBlank { tr[R.string.abox_exec_failed] })
        }
        val payload = runCatching {
            json.decodeFromString(ArunListPayload.serializer(), out.stdout)
        }.getOrNull()
            ?: return ArunList(error = tr[R.string.abox_bad_output])
        return ArunList(rows = payload.services, supervisorDown = !payload.supervising)
    }

    /** 下发一个 arun 操作；返回 null 表示成功，否则是给人看的原因。 */
    suspend fun arunRun(name: String, op: String, svc: String): String? {
        // 名字要拼进容器里的一条命令：空白会拆出第二个参数，引号会改掉整条命令的边界
        if (svc.isEmpty() || svc.any { c -> c.isWhitespace() || c == '\'' || c == '"' }) {
            return tr[R.string.abox_service_name_invalid, svc]
        }
        val out = runArun(name, "$op $svc") ?: return tr[R.string.abox_bad_output]
        if (out.code == 0) return null
        return out.stderr.ifBlank { out.stdout }.ifBlank { tr[R.string.abox_exit_code, out.code] }
    }

    /** 取服务日志末尾若干行：读文件不要求监督进程活着，崩完之后更要看得着日志。 */
    suspend fun arunLogs(name: String, svc: String, lines: Int = 120): String? =
        runArun(name, "logs $svc -n $lines")?.let { out ->
            if (out.code == 0) out.stdout else (out.stderr.ifBlank { out.stdout })
        }

    /**
     * 容器进程正在监听的端口（tcp LISTEN + udp 已绑定）。
     *
     * 共享 netns 下 `/proc/net/tcp` 是整机的监听表，所以取数时带上 `id -u`，
     * 由 [ProcNet.parse] 按 uid 只留容器自己的（root 或实例的 -u 账号）。
     */
    suspend fun networkPorts(name: String): Outcome<List<PortListen>> {
        // 标记行必须用双引号：单引号会让 $(id -u) 原样输出，uid 过滤就失效了
        val cmd = "echo \"# me ${'$'}(id -u)\"; " +
            "for f in /proc/net/tcp /proc/net/tcp6; do [ -r ${'$'}f ] && echo \"# tcp\" && sed 1d ${'$'}f; done; " +
            "for f in /proc/net/udp /proc/net/udp6; do [ -r ${'$'}f ] && echo \"# udp\" && sed 1d ${'$'}f; done"
        val r = exec(name, cmd)
        if (!r.ok) return Outcome.fail(r.error ?: tr[R.string.abox_exec_failed])
        val obj = r.data as? JsonObject ?: return Outcome.fail(tr[R.string.abox_bad_output])
        val out = (obj["stdout"] as? JsonPrimitive)?.content.orEmpty()
        if (out.isEmpty()) return Outcome.fail(tr[R.string.abox_procnet_missing])
        return Outcome.ok(ProcNet.parse(out))
    }

    /** 在容器里跑一条 `arun …` 并解开 abox exec 的那层 JSON。 */
    private suspend fun runArun(name: String, args: String): ExecPayload? {
        val r = exec(name, "arun $args")
        if (!r.ok) return null
        val el = r.data ?: return null
        return runCatching { json.decodeFromJsonElement(ExecPayload.serializer(), el) }.getOrNull()
    }

    /** abox `exec -j` 回的对象（我们只关心这三项）。 */
    @Serializable
    private data class ExecPayload(
        val stdout: String = "",
        val stderr: String = "",
        val code: Int = 0,
    )

    /** arun ls -j 的载荷：{"supervising":bool,"services":[…]} */
    @Serializable
    private data class ArunListPayload(
        val supervising: Boolean = false,
        val services: List<ServiceRow> = emptyList(),
    )

    suspend fun listDir(path: String): Outcome<DirListing> {
        val target = path.ifEmpty { "/data/local/tmp" }
        val r = shell.run("ls -p " + Paths.quote(target), 15)
        if (r.failure != null) return Outcome.fail(tr[R.string.abox_listdir_failed, describe(r.failure)])
        if (r.exitCode != 0) {
            return Outcome.fail(tr[R.string.abox_listdir_failed, r.stderr.trim().ifEmpty { r.stdout.trim() }])
        }
        val entries = r.stdout.lineSequence()
            .map { it.trim() }
            .filter { it.isNotEmpty() && !it.startsWith("total") }
            .map { it.removeSuffix("/") to it.endsWith("/") }
            .filter { (name, _) -> name.isNotEmpty() && name != "." && name != ".." }
            .map { (name, isDir) -> DirEntry(name, isDir) }
            .toList()
        return Outcome.ok(DirListing(target.removeSuffix("/").ifEmpty { "/" }, entries))
    }

    /**
     * 把 rootfs 压缩包解到 `Rootfs/<别名>`；源不是压缩包时原样返回，调用方无需分支。
     * 别名必须校验：解包目标由别名拼出来，放过 `../` 就是路径穿越。
     * onProgress 逐行喂出 abox 的输出；onPercent 收 `ABOX_PROGRESS=<0..100>` 进度行
     * （这类行不再进日志）。两者都为 null 时保持原来的一次性等结果。
     */
    suspend fun unpackRootfs(
        src: String,
        name: String,
        onProgress: ((String) -> Unit)? = null,
        onPercent: ((Int) -> Unit)? = null,
    ): Outcome<String> {
        if (src.isEmpty()) return Outcome.fail(tr[R.string.abox_pick_source])
        if (!isArchivePath(src)) return Outcome.ok(src)
        if (!validAliasName(name)) return Outcome.fail(tr[R.string.abox_alias_rule])

        var b = bin.detect()
        if (b.isNotEmpty() && !bin.supportsUnpack(b)) {
            // 设置里持久化的路径可能指向已删掉的旧安装，逐个候选找一个真带 rootfs 子命令的。
            b = Paths.ABOX_CANDIDATES.firstOrNull { bin.supportsUnpack(it) } ?: ""
            if (b.isEmpty()) return Outcome.fail(tr[R.string.abox_rootfs_cmd_missing])
        }
        if (b.isEmpty()) return Outcome.fail(tr[R.string.abox_bin_unavailable])

        val dst = Paths.ROOTFS_ROOT + "/" + name
        val args = (listOf(Paths.quote(b)) + listOf("rootfs", src, dst, "--force").map { Paths.quote(it) })
            .joinToString(" ")
        // 解包能跑到几十分钟，界面要的是边跑边看；错误判定仍只看 exitCode 和 stderr，与进度无关。
        val r = if (onProgress == null && onPercent == null) {
            shell.run(args, 40 * 60)
        } else {
            shell.runStreamingLines(args, 40 * 60) { line ->
                val pct = progressPercent(line)
                if (pct != null) onPercent?.invoke(pct) else onProgress?.invoke(line)
            }
        }
        if (r.failure != null) return Outcome.fail(tr[R.string.abox_abox_exec_failed, describe(r.failure)])
        if (r.exitCode != 0) {
            // 进度行也在 stderr：跳过它们，别让 "ABOX_PROGRESS=93" 顶掉真正的报错
            val errLine = r.stderr.lineSequence().map { it.trim() }
                .firstOrNull { it.isNotEmpty() && !it.startsWith(PROGRESS_PREFIX) }.orEmpty()
            return Outcome.fail(errLine, r.exitCode)
        }
        return Outcome.ok(dst, tr[R.string.abox_unpacked, dst])
    }

    /** 解析 abox rootfs 的进度行；不是进度行返回 null。 */
    private fun progressPercent(line: String): Int? {
        val t = line.trim()
        if (!t.startsWith(PROGRESS_PREFIX)) return null
        return t.removePrefix(PROGRESS_PREFIX).trim().toIntOrNull()?.coerceIn(0, 100)
    }

    private suspend fun runText(timeoutSec: Int, args: List<String>): Outcome<Unit> {
        val line = aboxLine(args) ?: return Outcome.fail(tr[R.string.abox_bin_not_found])
        val r = shell.run(line, timeoutSec)
        if (r.failure != null) {
            return Outcome.fail(tr[R.string.runner_abox_exec_failed, describe(r.failure), shell.suHint(shell.settings.load())])
        }
        val text = r.stdout.trim().ifEmpty { r.stderr.trim() }
        return if (r.exitCode != 0) Outcome.fail(text, r.exitCode) else Outcome.message(text)
    }

    /**
     * conclusive=true 表示「退出码非 0 也当成功返回」：abox 的 check/doctor/ps 即使给出
     * 否定结论也是有效数据，按失败丢掉界面就没东西可显示了。
     */
    private suspend fun <T> runJson(
        serializer: KSerializer<T>,
        conclusive: Boolean,
        timeoutSec: Int,
        args: List<String>,
    ): Outcome<T> {
        val line = aboxLine(args) ?: return Outcome.fail(tr[R.string.abox_bin_not_found])
        val r = shell.run(line, timeoutSec)
        if (r.failure != null) {
            return Outcome.fail(tr[R.string.runner_abox_exec_failed, describe(r.failure), shell.suHint(shell.settings.load())])
        }

        val trimmed = r.stdout.trim()
        if (trimmed.isEmpty()) {
            return if (r.exitCode == 0) {
                Outcome.ok(null)
            } else {
                Outcome.fail(r.stderr.lineSequence().firstOrNull()?.trim() ?: "", r.exitCode)
            }
        }
        // 有些命令（check）前后带说明文字，解析失败时从第一个 { 或 [ 再试一次。
        val payload = decode(serializer, trimmed)
            ?: trimmed.indexOfFirst { it == '{' || it == '[' }
                .takeIf { it > 0 }
                ?.let { decode(serializer, trimmed.substring(it)) }

        if (payload == null) {
            return if (r.exitCode == 0) {
                Outcome.message(trimmed)
            } else {
                Outcome.fail("$trimmed\n${r.stderr}", r.exitCode)
            }
        }
        val ok = r.exitCode == 0 || conclusive
        return Outcome(ok, payload, exitCode = r.exitCode, error = if (ok) null else r.stderr.trim())
    }

    /** 空串 = 这台设备上跑不起来任何 abox；调用方要先报「未找到」，不能拼空命令。 */
    private suspend fun aboxLine(args: List<String>): String? {
        val b = bin.detect()
        if (b.isEmpty()) return null
        return (listOf(Paths.quote(b)) + args.map { Paths.quote(it) }).joinToString(" ")
    }

    private fun describe(t: Throwable): String = com.yiqiu.gycore.abox.root.describe(t)

    companion object {
        /** 与 Go 侧 `abox rootfs` 打印的进度前缀一致，改了要两边一起改。 */
        const val PROGRESS_PREFIX = "ABOX_PROGRESS="

        /** 与 Go 侧 `inst.MaxInitEntries` 同一个上限：提交前拦住比让 abox 报错好查。 */
        const val MAX_INIT_CMDS = 32

        fun isArchivePath(p: String): Boolean {
            val l = p.lowercase()
            return listOf(".tar", ".tar.gz", ".tgz", ".tar.xz", ".txz", ".tar.zst", ".tzst").any { l.endsWith(it) }
        }

        fun validAliasName(s: String): Boolean {
            // 上限 32：与 abox 侧 nameRe 的 `[A-Za-z0-9][A-Za-z0-9._-]{0,31}` 对齐，
            // 长的存进去也只会在使用时被 abox 拒掉，报错点离操作越远越难查。
            if (s.isEmpty() || s.length > 32 || s.startsWith(".")) return false
            return s.all { (it.isLetterOrDigit() && it.code < 128) || it == '.' || it == '_' || it == '-' }
        }

        /** 按 @@VER@@/@@CHK@@/@@PS@@ 切分批量输出。 */
        fun splitMarks(out: String): Triple<String, String, String> {
            val i1 = out.indexOf("@@CHK@@")
            val i2 = out.indexOf("@@PS@@")
            if (i1 < 0 || i2 < 0) return Triple(out, "", "")
            return Triple(
                out.substring(0, i1).removePrefix("@@VER@@").trim(),
                out.substring(i1 + "@@CHK@@".length, i2).trim(),
                out.substring(i2 + "@@PS@@".length).trim(),
            )
        }
    }
}

private fun <T> decode(serializer: KSerializer<T>, raw: String): T? =
    runCatching { json.decodeFromString(serializer, raw.trim()) }.getOrNull()

/** arunList 的结果：missing 与 supervisorDown 互斥地描述「为什么列表是空的」。 */
data class ArunList(
    val rows: List<ServiceRow> = emptyList(),
    val missing: Boolean = false,
    val supervisorDown: Boolean = false,
    val error: String? = null,
)
