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

    /** onLine 非空时按行流式吐出 abox 的开机日志，供界面实时显示。 */
    suspend fun start(req: StartRequest, onLine: ((String) -> Unit)? = null): Outcome<Unit> {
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
        // 只有 UML 模式能配置 shell 用户；老方案里可能残留 user，启动时就地按 root 处理
        if (req.uml && req.user.isNotBlank()) {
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
        // UML 用宿主 NAT + -fd 端口映射，不走宿主 iptables，--open-net 只对类 chroot 有意义
        if (req.openNet && !req.uml) args.add("--open-net")
        if (req.openDev) args.add("--open-dev")
        if (req.uml) {
            if (req.openDev) return Outcome.fail(tr[R.string.containers_uml_dev_conflict])
            args.add("--uml")
        }
        // 规则：只有 UML 模式才能使用发行版原版服务管理器，类 chroot 固定用 arun。
        // 老方案里可能残留 nativeInit=true 但 uml=false，启动时就地纠正而不是失败。
        if (req.uml && req.nativeInit) args.add("--native-init")
        // UML 客户机内存：0 表示沿用 abox 默认 512M，>0 时交 --mem 由 Go 侧按预算校验
        if (req.uml && req.memMb > 0) {
            args.add("--mem")
            args.add(req.memMb.toString())
        }
        // UML 客户机 CPU 核数：0 表示由 SMP 内核按可用核数自动决定，>0 时传 --cpus
        if (req.uml && req.cpus > 0) {
            args.add("--cpus")
            args.add(req.cpus.toString())
        }
        // 共享 Android swap 默认开启，只有显式关闭时才传 --uml-swap=false
        if (req.uml && !req.umlSwap) args.add("--uml-swap=false")
        return runText(120, args, onLine)
    }

    /** 读取设备 UML 内存预算（abox mem -j）；exclude 用于编辑已运行实例时排除自身。 */
    suspend fun memBudget(exclude: String = ""): Outcome<MemBudget> {
        val b = bin.detect()
        if (b.isEmpty()) return Outcome.fail(tr[R.string.abox_bin_unavailable])
        val args = mutableListOf(Paths.quote(b), "mem", "-j")
        if (exclude.isNotBlank()) {
            args.add("--exclude")
            args.add(Paths.quote(exclude))
        }
        val r = shell.run(args.joinToString(" "), 30)
        if (r.failure != null || r.exitCode != 0) return Outcome.fail(tr[R.string.abox_exec_failed])
        val obj = decode(MemBudget.serializer(), r.stdout)
            ?: return Outcome.fail(tr[R.string.abox_bad_output])
        return Outcome.ok(obj)
    }

    /** 读取设备 UML CPU 核数预算（abox cpu -j）；与 --cpus 校验同源。 */
    suspend fun cpuBudget(): Outcome<CpuBudget> {
        val b = bin.detect()
        if (b.isEmpty()) return Outcome.fail(tr[R.string.abox_bin_unavailable])
        val r = shell.run("${Paths.quote(b)} cpu -j", 30)
        if (r.failure != null || r.exitCode != 0) return Outcome.fail(tr[R.string.abox_exec_failed])
        val obj = decode(CpuBudget.serializer(), r.stdout)
            ?: return Outcome.fail(tr[R.string.abox_bad_output])
        return Outcome.ok(obj)
    }

    /**
     * 与 Go 侧 `inst.ParsePortForwards` 同一套规则：支持 `8080` 与 `2222:22`（宿主端口:容器端口），
     * 逗号分隔、按宿主端口去重升序；坏段一律返回 null（调用方只在非空时进来）。
     */
    private fun normalizePorts(raw: String): String? {
        val out = sortedMapOf<Int, Int>()
        raw.split(",").forEach { piece ->
            val token = piece.trim()
            if (token.isEmpty()) return null
            val parts = token.split(":")
            if (parts.size > 2) return null
            val host = parts[0].toIntOrNull() ?: return null
            val guest = if (parts.size == 2) (parts[1].toIntOrNull() ?: return null) else host
            if (host !in 1..65535 || guest !in 1..65535) return null
            if (out.containsKey(host) && out[host] != guest) return null
            out[host] = guest
        }
        return out.entries.joinToString(",") { (h, g) -> if (h == g) h.toString() else "$h:$g" }
            .ifEmpty { null }
    }

    /** onLine 非空时按行流式吐出 abox 的关机日志，供界面实时显示。 */
    suspend fun stop(
        name: String,
        force: Boolean = false,
        keep: Boolean = false,
        onLine: ((String) -> Unit)? = null,
    ): Outcome<Unit> {
        if (name.isEmpty()) return Outcome.fail(tr[R.string.abox_missing_alias])
        val args = mutableListOf("stop", "-n", name)
        if (force) args.add("--force")
        if (keep) args.add("--keep")
        return runText(120, args, onLine)
    }

    suspend fun stopAll(): Outcome<Unit> = runText(120, listOf("stop", "all"))


    /**
     * 一次 su 批量量多个目录的占用（KB 四舍五入成字节）。
     *
     * rootfs 可能有几 GB，du 要走一遍目录树，所以放在后台协程里做，不阻塞卡片先画出来。
     * 每个路径独立算，目录不存在或没权限时那一项缺席，卡片显示「占用计算中…」。
     */
    suspend fun dirSizes(paths: List<String>): Map<String, Long> {
        val uniq = paths.filter { it.isNotBlank() }.distinct()
        if (uniq.isEmpty()) return emptyMap()
        val script = buildString {
            uniq.forEachIndexed { i, p ->
                append("echo \"@@SZ").append(i).append(" \$(du -sk ")
                    .append(Paths.quote(p))
                    .append(" 2>/dev/null | awk '{print \$1}')\";\n")
            }
        }
        val r = shell.run(script, 180)
        if (r.failure != null || r.exitCode != 0) return emptyMap()
        val out = LinkedHashMap<String, Long>()
        val re = Regex("^@@SZ(\\d+)\\s+(\\d+)$")
        r.stdout.lineSequence().forEach { line ->
            val m = re.matchEntire(line.trim()) ?: return@forEach
            val idx = m.groupValues[1].toIntOrNull() ?: return@forEach
            val kb = m.groupValues[2].toLongOrNull() ?: return@forEach
            uniq.getOrNull(idx)?.let { out[it] = kb * 1024 }
        }
        return out
    }

    /**
     * 读容器里的发行版/运行时信息（详情页用）：一次 exec 调用采集一组 key=value 行。
     *
     * 脚本只用 POSIX sh + 常见工具，Alpine(busybox) 也能跑；某个字段的工具不存在时
     * 整行缺席，界面显示「—」而不是让整页失败。
     */
    suspend fun containerInfo(name: String): Outcome<ContainerInfo> {
        if (name.isEmpty()) return Outcome.fail(tr[R.string.abox_missing_alias])
        val script = listOf(
            "echo os=\$(grep '^PRETTY_NAME=' /etc/os-release 2>/dev/null | head -1 | cut -d= -f2- | tr -d '\"')",
            "echo kernel=\$(uname -sr 2>/dev/null)",
            "echo arch=\$(uname -m 2>/dev/null)",
            "echo host=\$(uname -n 2>/dev/null)",
            "echo user=\$(id -un 2>/dev/null || id -u 2>/dev/null)",
            "echo shell=\${SHELL:-/bin/sh}",
            "echo uptime=\$(cut -d. -f1 /proc/uptime 2>/dev/null)",
            "c=\$(sed -n 's/^model name[^:]*: *//p' /proc/cpuinfo 2>/dev/null | head -1); [ -z \"\$c\" ] && c=\$(sed -n 's/^Hardware[^:]*: *//p' /proc/cpuinfo 2>/dev/null | head -1); echo cpu=\$c",
            "echo cores=\$(grep -c ^processor /proc/cpuinfo 2>/dev/null)",
            "echo mem_total=\$(awk '/^MemTotal:/{print \$2}' /proc/meminfo 2>/dev/null)",
            "a=\$(awk '/^MemAvailable:/{print \$2}' /proc/meminfo 2>/dev/null); [ -z \"\$a\" ] && a=\$(awk '/^MemFree:/{print \$2}' /proc/meminfo 2>/dev/null); echo mem_avail=\$a",
            // 包管理器与已安装数量：按常见发行版的包管理器依次探测，只取第一个命中的。
            // 数量用 wc -l 统计列表行数，输出统一成纯数字（读失败时为空）。
            "mgr=; cnt=; " +
                "if command -v dpkg-query >/dev/null 2>&1; then mgr=dpkg; cnt=\$(dpkg-query -W 2>/dev/null | wc -l); " +
                "elif command -v apk >/dev/null 2>&1; then mgr=apk; cnt=\$(apk info 2>/dev/null | wc -l); " +
                "elif command -v pacman >/dev/null 2>&1; then mgr=pacman; cnt=\$(pacman -Q 2>/dev/null | wc -l); " +
                "elif command -v rpm >/dev/null 2>&1; then mgr=rpm; cnt=\$(rpm -qa 2>/dev/null | wc -l); " +
                "elif command -v xbps-query >/dev/null 2>&1; then mgr=xbps; cnt=\$(xbps-query -l 2>/dev/null | wc -l); " +
                "elif command -v opkg >/dev/null 2>&1; then mgr=opkg; cnt=\$(opkg list-installed 2>/dev/null | wc -l); " +
                "elif command -v eopkg >/dev/null 2>&1; then mgr=eopkg; cnt=\$(eopkg list-installed 2>/dev/null | wc -l); " +
                "fi; echo pkg_mgr=\$mgr; echo pkg_count=\$cnt",
        ).joinToString("; ")
        val r = exec(name, script)
        if (!r.ok) return Outcome.fail(r.error ?: tr[R.string.abox_exec_failed])
        val obj = r.data as? JsonObject ?: return Outcome.fail(tr[R.string.abox_bad_output])
        val payload = runCatching { json.decodeFromJsonElement(ExecPayload.serializer(), obj) }.getOrNull()
            ?: return Outcome.fail(tr[R.string.abox_bad_output])
        if (payload.code != 0 && payload.stdout.isBlank()) {
            return Outcome.fail(payload.stderr.ifBlank { tr[R.string.containers_detail_unavailable] })
        }
        val map = payload.stdout.lineSequence()
            .map { it.trim() }
            .filter { it.contains('=') }
            .associate { line ->
                val i = line.indexOf('=')
                line.substring(0, i).trim() to line.substring(i + 1).trim()
            }
        return Outcome.ok(
            ContainerInfo(
                os = map["os"].orEmpty(),
                kernel = map["kernel"].orEmpty(),
                arch = map["arch"].orEmpty(),
                host = map["host"].orEmpty(),
                user = map["user"].orEmpty(),
                shell = map["shell"].orEmpty(),
                uptimeSec = map["uptime"]?.toLongOrNull() ?: 0L,
                cpu = map["cpu"].orEmpty(),
                cores = map["cores"]?.toIntOrNull() ?: 0,
                memTotalKb = map["mem_total"]?.toLongOrNull() ?: 0L,
                memAvailKb = map["mem_avail"]?.toLongOrNull() ?: 0L,
                pkgManager = map["pkg_mgr"].orEmpty(),
                pkgCount = map["pkg_count"]?.toLongOrNull() ?: 0L,
            ),
        )
    }

    /**
     * 备份停止状态的容器：`abox backup -r <rootfs> -n <别名> -o <归档> [--gz]`。
     *
     * 输出文件由调用方决定（默认 /sdcard/Abox/Backups/<别名>.tar.xz）；父目录由 root 侧
     * 顺手 mkdir -p。备份可能跑很久，进度走 ABOX_PROGRESS 行。
     */
    suspend fun backupContainer(
        name: String,
        source: String,
        out: String,
        gzip: Boolean,
        onPercent: (Int) -> Unit,
    ): Outcome<String> {
        if (name.isEmpty() || source.isEmpty() || out.isEmpty()) {
            return Outcome.fail(tr[R.string.abox_name_source_required])
        }
        if (!validAliasName(name)) return Outcome.fail(tr[R.string.abox_alias_rule])
        val b = bin.detect()
        if (b.isEmpty()) return Outcome.fail(tr[R.string.abox_bin_unavailable])
        if (!supportsTransfer(b)) return Outcome.fail(tr[R.string.abox_transfer_cmd_missing])
        val parent = out.substringBeforeLast('/', "")
        val args = mutableListOf("backup", "-r", source, "-n", name, "-o", out)
        if (gzip) args.add("--gz")
        val call = (listOf(Paths.quote(b)) + args.map { Paths.quote(it) }).joinToString(" ")
        val script = if (parent.isNotEmpty()) "mkdir -p ${Paths.quote(parent)}; $call" else call
        val r = shell.runStreamingLines(script, 6 * 60 * 60) { line ->
            progressPercent(line)?.let(onPercent)
        }
        if (r.failure != null) {
            return Outcome.fail(tr[R.string.abox_abox_exec_failed, describe(r.failure)])
        }
        if (r.exitCode != 0) return Outcome.fail(errorLine(r.stderr, r.stdout), r.exitCode)
        return Outcome.ok(out, tr[R.string.transfer_backup_done, out])
    }

    /**
     * 校验并导入 Abox 备份：`abox import <归档> <目标目录> -n <别名>`。
     * 归档没有 backup.txt / 指纹不符 / SHA-256 不一致都会失败，且不会留下半个 rootfs。
     */
    suspend fun importContainer(
        archive: String,
        name: String,
        dst: String,
        onPercent: (Int) -> Unit,
    ): Outcome<String> {
        if (archive.isEmpty() || dst.isEmpty()) return Outcome.fail(tr[R.string.abox_pick_source])
        if (!validAliasName(name)) return Outcome.fail(tr[R.string.abox_alias_rule])
        val b = bin.detect()
        if (b.isEmpty()) return Outcome.fail(tr[R.string.abox_bin_unavailable])
        if (!supportsTransfer(b)) return Outcome.fail(tr[R.string.abox_transfer_cmd_missing])
        val args = listOf("import", archive, dst, "-n", name)
        val call = (listOf(Paths.quote(b)) + args.map { Paths.quote(it) }).joinToString(" ")
        val r = shell.runStreamingLines(call, 6 * 60 * 60) { line ->
            progressPercent(line)?.let(onPercent)
        }
        if (r.failure != null) {
            return Outcome.fail(tr[R.string.abox_abox_exec_failed, describe(r.failure)])
        }
        if (r.exitCode != 0) return Outcome.fail(errorLine(r.stderr, r.stdout), r.exitCode)
        return Outcome.ok(dst, tr[R.string.transfer_import_done, dst])
    }

    /**
     * 落点二进制是否带 `backup -r` / `import` 子命令。
     *
     * 旧版 abox 没有这两个命令，而 cobra 会把 `backup -r ...` 当成根命令的 flag 解析，
     * 报出一句莫名其妙的 unknown shorthand flag；这里先探一下，缺命令时直接提示升级二进制。
     * 不能只判 `backup --help` 的退出码：旧二进制的根命令认 --help，会照常打印根帮助并退 0。
     */
    private suspend fun supportsTransfer(b: String): Boolean {
        val r = shell.run(Paths.quote(b) + " backup --help", 15)
        val text = r.stdout + r.stderr
        return r.ok && text.contains("abox backup") && text.contains("--rootfs")
    }

    /** 从流式输出里取第一条像样的错误行：跳过进度行与空行，去掉 abox: 前缀。 */
    private fun errorLine(vararg texts: String): String =
        texts.asSequence()
            .flatMap { it.lineSequence() }
            .map { it.trim() }
            .firstOrNull { it.isNotEmpty() && !it.startsWith(PROGRESS_PREFIX) }
            ?.removePrefix("abox: ")
            .orEmpty()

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
        val roots = Paths.DELETABLE_ROOTFS_ROOTS
        if (roots.none { path.startsWith("$it/") }) {
            return Outcome.fail(
                tr[R.string.abox_remove_rootfs_outside_home, path, Paths.ROOTFS_ROOT],
            )
        }
        // shell 侧再挡一次：路径是拼进脚本的，不能只信 Kotlin 的判断
        val casePattern = roots.joinToString("|") { "${it}/*" }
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
                return Outcome.fail(
                    tr[R.string.abox_remove_rootfs_outside_home, path, Paths.ROOTFS_ROOT],
                )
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
     * 容器里的服务清单。
     *
     * nativeInit=true 时走发行版原版服务管理器（systemctl / rc-service / sv / service），
     * arun 休息、不参与；否则走 `arun ls -j`。
     *
     * 三种结局要分开：没有服务管理器、管理器没在监督、列表为空——
     * 界面对这三件事的动作完全不同，混成「空列表」就都没法用。
     */
    suspend fun arunList(name: String, nativeInit: Boolean = false): ArunList {
        if (nativeInit) {
            val mgr = nativeManager(name) ?: return ArunList(missing = true)
            return nativeServiceList(name, mgr)
        }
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

    /** 下发一个服务操作；nativeInit=true 时改用发行版原版服务管理器；返回 null 表示成功。 */
    suspend fun arunRun(name: String, op: String, svc: String, nativeInit: Boolean = false): String? {
        // 名字要拼进容器里的一条命令：空白会拆出第二个参数，引号会改掉整条命令的边界
        if (svc.isEmpty() || svc.any { c -> c.isWhitespace() || c == '\'' || c == '"' }) {
            return tr[R.string.abox_service_name_invalid, svc]
        }
        val out = if (nativeInit) {
            val mgr = nativeManager(name) ?: return tr[R.string.services_not_installed]
            nativeServiceOp(name, mgr, op, svc) ?: return tr[R.string.abox_bad_output]
        } else {
            runArun(name, "$op $svc") ?: return tr[R.string.abox_bad_output]
        }
        if (out.code == 0) return null
        return out.stderr.ifBlank { out.stdout }.ifBlank { tr[R.string.abox_exit_code, out.code] }
    }

    /** 取服务日志末尾若干行：读文件不要求监督进程活着，崩完之后更要看得着日志。 */
    suspend fun arunLogs(name: String, svc: String, lines: Int = 120, nativeInit: Boolean = false): String? {
        if (!nativeInit) {
            return runArun(name, "logs $svc -n $lines")?.let { out ->
                if (out.code == 0) out.stdout else (out.stderr.ifBlank { out.stdout })
            }
        }
        val mgr = nativeManager(name) ?: return null
        val cmd = if (mgr == "systemctl") {
            "journalctl -u ${Paths.quote(svc)} -n $lines --no-pager 2>&1"
        } else {
            "for f in /var/log/${Paths.quote(svc)}.log /var/log/${Paths.quote(svc)}/current; do " +
                "[ -f \"\$f\" ] && tail -n $lines \"\$f\" && exit 0; done; echo NO_LOG"
        }
        return execPayload(name, cmd)?.let { out ->
            val text = if (out.code == 0) out.stdout else (out.stderr.ifBlank { out.stdout })
            text.takeIf { it.isNotBlank() && it.trim() != "NO_LOG" }
        }
    }

    /**
     * 探测容器里**真正能用**的原版服务管理器，按 systemd → openrc → runit → SysV 的顺序。
     *
     * 不能只看 `command -v systemctl`：Debian 这类镜像装着 systemctl，但没开原版 init 时
     * 容器里 PID 1 不是 systemd（`/run/systemd/system` 不存在），`systemctl list-units`
     * 会报 "System has not been booted with systemd" 返回空，服务页就变成「没有服务」；
     * 而它自带的 `service` 命令配 `/etc/init.d` 完全可用。所以每个候选都要验证它当前
     * 确实接管得了服务，否则继续往下找，让服务页真正能图形化管理发行版自带的服务。
     */
    private suspend fun nativeManager(name: String): String? {
        val out = execPayload(
            name,
            "if [ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1; then echo systemctl; " +
                "elif command -v rc-service >/dev/null 2>&1; then echo rc-service; " +
                "elif command -v sv >/dev/null 2>&1 && { [ -d /etc/sv ] || [ -d /etc/service ]; }; then echo sv; " +
                "elif command -v service >/dev/null 2>&1 && [ -d /etc/init.d ]; then echo service; fi",
        ) ?: return null
        if (out.code != 0) return null
        return out.stdout.lineSequence().map { it.trim() }
            .firstOrNull { it in setOf("systemctl", "rc-service", "sv", "service") }
    }

    private suspend fun nativeServiceList(name: String, mgr: String): ArunList {
        val cmd = when (mgr) {
            "systemctl" ->
                // 统一输出「名字 状态 启用」三列，与 rc-service / sv / service 同一套解析：
                // list-units 的 ACTIVE 列（active/inactive/failed/...）作为状态，
                // list-unit-files 的 enabled 作为开机自启标记，避免逐个 is-enabled 拖慢列表。
                "{ systemctl list-units --type=service --all --no-pager --no-legend --plain 2>/dev/null | awk '{print \$1, \$3}'; " +
                    "echo \"@@ALL@@\"; " +
                    "systemctl list-unit-files --type=service --no-pager --no-legend 2>/dev/null | " +
                    "awk '\$2==\"enabled\" || \$2==\"enabled-runtime\" {print \$1, 1}'; } | awk '" +
                    "/^@@ALL@@\$/ { all=1; next } " +
                    "!all { s[\$1]=\$2; next } " +
                    "all { en[\$1]=\$2 } " +
                    "END { for (n in s) print n, (s[n]==\"active\"?\"running\":(s[n]==\"failed\"?\"failed\":" +
                    "(s[n]==\"activating\"||s[n]==\"reloading\"||s[n]==\"deactivating\"?\"backoff\":\"stopped\"))), " +
                    "(en[n]?1:0) }' | sort"
            "rc-service" -> OPENRC_LIST_CMD
            "sv" -> RUNIT_LIST_CMD
            else ->
                // `service --status-all` 每行形如 " [ - ]  nginx"：方括号两侧各有一个空格。
                "service --status-all 2>&1 | sed -n 's/^ \\[ \\([+-?]\\) \\]  *\\(.*\\)$/\\2 \\1/p' | " +
                    "while read -r s flag; do st=stopped; [ \"\$flag\" = \"+\" ] && st=running; " +
                    "en=0; for l in /etc/rc?.d/S*[0-9]\"\$s\"; do [ -e \"\$l\" ] && { en=1; break; }; done; " +
                    "echo \"\$s \$st \$en\"; done"
        }
        val out = execPayload(name, cmd) ?: return ArunList(error = tr[R.string.abox_bad_output])
        // 原版服务管理器没在运行时（例如 systemd 不是 PID 1）会返回非零且空输出，
        // 这属于「当前没有服务」，不当成命令失败。
        val rows = out.stdout.lineSequence().map { it.trim() }.filter { it.isNotEmpty() }
            .mapNotNull { line ->
                val parts = line.split(Regex("\\s+"), limit = 3)
                if (parts.size < 2) return@mapNotNull null
                val state = when (parts[1]) {
                    "active", "running", "run" -> "running"
                    "failed" -> "failed"
                    "activating", "reloading", "deactivating" -> "backoff"
                    else -> "stopped"
                }
                // 四种管理器的清单第一列都是服务名（sv 旧格式曾是「状态 名字」，
                // 统一成「名字 状态 启用」后不能再用 parts[1]）。
                val svcName = parts[0]
                // 第三列是开机自启标记（1=已启用 / 0=已停用），据此切换「启用 / 禁用」按钮。
                val down = parts.getOrNull(2)?.let { it == "0" || it == "disabled" } == true
                ServiceRow(name = svcName, state = state, restart = "native", down = down)
            }.toList()
        return ArunList(rows = rows)
    }

    private suspend fun nativeServiceOp(name: String, mgr: String, op: String, svc: String): ExecPayload? {
        val q = Paths.quote(svc)
        val cmd = when (mgr) {
            "systemctl" -> "systemctl $op $q"
            "rc-service" -> when (op) {
                "enable" -> "rc-update add $q default"
                "disable" -> "rc-update del $q default"
                else -> "rc-service $q $op"
            }
            // runit 的活动目录统一是 /etc/service（由 uml-init 指向发行版的 runlevel 目录）：
            // sv up/down/status 只有落到这个目录才能找到 supervise/ 状态。
            "sv" -> when (op) {
                "start", "restart" ->
                    // 未启用的服务要先软链进 /etc/service，并等 runsvdir 建好 supervise/ok 再下发，
                    // 否则紧接着的 sv start 会报 "unable to open supervise/ok"。
                    "if [ ! -e /etc/service/$q ]; then ln -sfn /etc/sv/$q /etc/service/$q; " +
                        "i=0; while ! sv status /etc/service/$q 2>/dev/null | grep -qE '^(run|down): ' " +
                        "&& [ ${'$'}i -lt 25 ]; do sleep 0.2; i=${'$'}((${'$'}i+1)); done; fi; " +
                        "sv $op /etc/service/$q"
                "stop" -> "sv down /etc/service/$q"
                "enable" -> "mkdir -p /etc/service && ln -sfn /etc/sv/$q /etc/service/$q"
                "disable" -> "sv down /etc/service/$q 2>/dev/null; rm -f /etc/service/$q"
                else -> null
            }
            else -> when (op) {
                "start", "stop", "restart" -> "service $q $op"
                "enable" -> "update-rc.d $q defaults 2>/dev/null || chmod +x /etc/init.d/$q"
                "disable" -> "update-rc.d -f $q remove 2>/dev/null || true"
                else -> null
            }
        } ?: return ExecPayload(code = 1, stderr = "unsupported operation: $op")
        return execPayload(name, cmd)
    }

    private suspend fun execPayload(name: String, command: String): ExecPayload? {
        val r = exec(name, command)
        if (!r.ok) return null
        val el = r.data ?: return null
        return runCatching { json.decodeFromJsonElement(ExecPayload.serializer(), el) }.getOrNull()
    }

    /**
     * 容器进程正在监听的端口（tcp LISTEN + udp 已绑定）。
     *
     * 优先用 `ss -lntup`：一条命令就带回进程名，且只要几十毫秒。共享 netns 下它是整机的
     * 监听表，所以还要按 uid 过滤——ss 的行里有 pid，容器里再逐个读 `/proc/<pid>/status`
     * 的 Uid 与 `id -u` 比对，由 [ProcNet.parseSs] 只留容器自己的（root 或实例的 -u 账号）。
     *
     * 回退路径是 `/proc/net/tcp{,6}`（Alpine/busybox 等没有 ss 的 rootfs），
     * 由 [ProcNet.parse] 解析；共享 netns 下表带 uid 列，天然按 uid 过滤，但没有进程名。
     */
    suspend fun networkPorts(name: String): Outcome<List<PortListen>> {
        // 标记行必须用双引号：单引号会让 $(id -u) 原样输出，uid 过滤就失效了
        val cmd = "if command -v ss >/dev/null 2>&1; then " +
            "echo \"# ss me ${'$'}(id -u)\"; " +
            "ss -lntup 2>/dev/null; " +
            "echo \"# uid\"; " +
            // 只保留容器自己的进程：容器里 chroot 后 /proc/<pid>/exe 指向容器内路径
            // （/usr/sbin/nginx 之类），Android 原生进程是 /system、/vendor、/apex 等宿主路径
            "for p in ${'$'}(ss -lntup 2>/dev/null | grep -o \"pid=[0-9]*\" | cut -d= -f2 | sort -un); do " +
            "e=${'$'}(readlink /proc/${'$'}p/exe 2>/dev/null) || continue; " +
            "case ${'$'}e in " +
            "/system/*|/apex/*|/vendor/*|/product/*|/odm/*|/init|/bin/adbd) continue;; esac; " +
            "u=${'$'}(sed -n \"s/^Uid:[[:space:]]*//p\" /proc/${'$'}p/status 2>/dev/null); " +
            "u=${'$'}(echo ${'$'}u | tr -s ' '); " +
            "[ -n \"${'$'}u\" ] && echo \"${'$'}p ${'$'}u\"; done; " +
            "else " +
            "echo \"# me ${'$'}(id -u)\"; " +
            "for f in /proc/net/tcp /proc/net/tcp6; do [ -r ${'$'}f ] && echo \"# tcp\" && sed 1d ${'$'}f; done; " +
            "for f in /proc/net/udp /proc/net/udp6; do [ -r ${'$'}f ] && echo \"# udp\" && sed 1d ${'$'}f; done; " +
            "fi"
        val r = exec(name, cmd)
        if (!r.ok) return Outcome.fail(r.error ?: tr[R.string.abox_exec_failed])
        val obj = r.data as? JsonObject ?: return Outcome.fail(tr[R.string.abox_bad_output])
        val out = (obj["stdout"] as? JsonPrimitive)?.content.orEmpty()
        if (out.isEmpty()) return Outcome.fail(tr[R.string.abox_procnet_missing])
        return Outcome.ok(ProcNet.parseAny(out))
    }

    /** 在容器里跑一条 `arun …` 并解开 abox exec 的那层 JSON。 */
    private suspend fun runArun(name: String, args: String): ExecPayload? =
        execPayload(name, "arun $args")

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

        // 解包区：新建容器时压缩包解到 /data/local/Abox/Rootfs/<别名>/，方案记的 source 就是这个目录。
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

    private suspend fun runText(
        timeoutSec: Int,
        args: List<String>,
        onLine: ((String) -> Unit)? = null,
    ): Outcome<Unit> {
        val line = aboxLine(args) ?: return Outcome.fail(tr[R.string.abox_bin_not_found])
        // 有行回调就流式读，启动/停止的每一阶段都能立刻上屏；没有就等整段结果。
        val r = if (onLine == null) shell.run(line, timeoutSec)
        else shell.runStreamingLines(line, timeoutSec, onLine)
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
        /**
         * OpenRC 服务清单：一次 exec 内用 `rc-status -a` 批量取所有 runlevel 的状态，
         * 再并上 `rc-service -l` 的全量服务名（未进 runlevel 的一律 stopped）。
         *
         * 不能像以前那样对每个服务跑一次 `rc-service "$s" status`：UML 下每起一个
         * 进程都要经宿主陷入，Alpine 六十来个服务要跑二十多秒，服务页的刷新图标
         * 会一直转；批量后不到一秒。第三列是是否在 default runlevel（0=已禁用）。
         */
        private val OPENRC_LIST_CMD = """
            { rc-status -a 2>/dev/null; echo "@@ALL@@"; rc-service -l 2>/dev/null; } | awk '
            /^@@ALL@@$/ { all=1; next }
            !all && /^Runlevel:/ { rl=${'$'}2; next }
            !all && /^Dynamic Runlevel:/ { rl=""; next }
            !all && NF>=2 && ${'$'}1 !~ /^\*/ {
              n=${'$'}1; st=""
              for (i=2;i<=NF;i++) {
                v=${'$'}i; gsub(/[^a-z]/,"",v)
                if (v=="started" || v=="stopped" || v=="crashed" || v=="inactive" || v=="unsupervised") st=v
              }
              if (n!="" && st!="") {
                if (rl=="default") en[n]=1; else if (!(n in en)) en[n]=0
                if (st=="started" || !(n in s)) s[n]=st
              }
              next
            }
            all && NF { if (!(${'$'}1 in s)) { s[${'$'}1]="stopped"; en[${'$'}1]=0 } }
            END { for (n in s) print n, (s[n]=="started"?"running":(s[n]=="crashed"?"failed":"stopped")), (en[n]?1:0) }
            ' | sort
        """.trimIndent()

        /**
         * runit 服务清单：一条 `sv status` 带上全部服务目录，再并上 /etc/sv 下的全量服务名。
         *
         * 以前逐目录 `sv status "$d"` 再拼 sed，其中 `sed "s$/ $n/"` 把 `$` 当成了
         * 分隔符却没闭合，每行都报 "unterminated s command"，stdout 恒为空——
         * 服务页永远显示「没有服务」。第三列是 `/etc/service/<名>` 软链是否存在
         * （1=已启用 / 0=未启用，与其它管理器一致）。
         */
        private val RUNIT_LIST_CMD = """
            { sv status /etc/service/* /etc/sv/* 2>/dev/null | sed -n 's/^\(run\|down\|fail\): \([^:]*\):.*/\2 \1/p'; echo "@@ALL@@"; for d in /etc/sv/* /etc/service/*; do [ -d "${'$'}d" ] || continue; n=${'$'}{d##*/}; en=0; [ -e /etc/service/"${'$'}n" ] && en=1; echo "${'$'}n ${'$'}en"; done; } | awk '
            /^@@ALL@@$/ { all=1; next }
            !all {
              n=${'$'}1; sub(/.*\//,"",n); st=${'$'}2;
              if (st=="run") s[n]="running"; else if (!(n in s)) s[n]="stopped";
              next
            }
            all { if (${'$'}1=="") next; if (!(${'$'}1 in s)) s[${'$'}1]="stopped"; en[${'$'}1]=${'$'}2 }
            END { for (n in s) print n, s[n], (en[n]?1:0) }
            ' | sort -u
        """.trimIndent()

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
