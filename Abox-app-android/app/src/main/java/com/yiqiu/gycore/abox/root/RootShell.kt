package com.yiqiu.gycore.abox.root

import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.core.APP_TIME_ZONE_ID
import com.yiqiu.gycore.abox.core.Paths
import com.yiqiu.gycore.abox.core.Settings
import com.yiqiu.gycore.abox.core.SettingsStore
import com.yiqiu.gycore.abox.core.Tr
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/**
 * 一次子进程调用的结果。failure 非空表示进程根本没起来（或被我们杀掉），
 * 此时 exitCode 无意义。
 */
data class Exec(
    val stdout: String,
    val stderr: String,
    val exitCode: Int,
    val failure: Throwable?,
) {
    val ok: Boolean get() = failure == null && exitCode == 0
    fun outTrimmed(): String = stdout.trim()
    fun firstLine(): String {
        val s = stdout.trim()
        val i = s.indexOf('\n')
        return if (i > 0) s.substring(0, i) else s
    }

    companion object {
        fun failed(t: Throwable): Exec = Exec("", describe(t), -1, t)
    }
}

/**
 * 把 Java 的 exec 异常压成人能看懂的一行。
 *
 * 这里刻意区分两类失败：error=2（路径不存在）和 error=13（被 SELinux / Root 管理器拒了）。
 * 混成一句「找不到 su」会让人去改二进制路径，而实际要改的是授权。
 * 返回的是排障用的技术串，给用户看的完整指引在 settings.su_all_unavailable /
 * install.su_exec_failed_detail 这些资源里。
 */
fun describe(t: Throwable): String {
    val raw = t.message ?: t.javaClass.simpleName
    val code = Regex("error=(\\d+)").find(raw)?.groupValues?.get(1)
    return when (code) {
        "2" -> "not found in \$PATH"
        "13" -> "permission denied (SELinux / no root grant for this app)"
        else -> raw
    }
}

/** su 探测与命令执行引擎：所有对设备的写操作都从这里过。 */
class RootShell(val settings: SettingsStore, private val tr: Tr) {

    private val suLock = Any()
    private var suCache = ""
    private var suProbeLog = ""

    /** 返回（可用的 su 路径，探测日志）。显式设置过 suPath 时不探测。 */
    fun su(st: Settings): Pair<String, String> {
        if (st.suPath.isNotEmpty()) return st.suPath to ""
        synchronized(suLock) {
            if (suCache.isNotEmpty()) return suCache to suProbeLog
            val logs = mutableListOf<String>()
            for (c in Paths.SU_CANDIDATES) {
                val r = execute(listOf(c, "-c", "id -u"), timeoutSec = 8)
                if (r.failure == null && r.stdout.trim() == "0") {
                    suCache = c
                    suProbeLog = logs.joinToString("; ")
                    return suCache to suProbeLog
                }
                logs.add(
                    if (r.failure != null) {
                        "$c → ${describe(r.failure)}"
                    } else {
                        tr[R.string.runner_su_probe_not_root, c, r.stdout.trim().take(40)]
                    }
                )
            }
            suProbeLog = logs.joinToString("; ")
            return "" to suProbeLog
        }
    }

    fun resetSuCache() = synchronized(suLock) {
        suCache = ""
        suProbeLog = ""
    }

    /** 未解析出 su 时的排障提示（带探测日志）。 */
    fun suHint(st: Settings): String {
        if (!st.useSu) return ""
        val (_, log) = su(st)
        return when {
            st.suPath.isNotEmpty() -> tr[R.string.runner_su_hint_config_path, st.suPath]
            log.isEmpty() -> ""
            else -> tr[R.string.runner_su_hint_probe_log, log]
        }
    }

    /** 构造执行一段 shell 的完整 argv（su -c 或 sh -c），统一前置 abox 的 PATH。 */
    fun commandFor(st: Settings, script: String): List<String> {
        val body = Paths.withAboxPath(script)
        return when {
            st.useSu -> {
                val (su, _) = su(st)
                listOf(su.ifEmpty { "su" }, "-c", body)
            }
            else -> listOf("sh", "-c", body)
        }
    }

    private fun envFor(st: Settings): Map<String, String> = buildMap {
        put("TZ", APP_TIME_ZONE_ID)
        if (st.aboxHome.isNotEmpty()) put("ABOX_HOME", st.aboxHome)
    }

    /**
     * 不带 abox PATH 前置地跑一段脚本。
     *
     * 体检要看的是「别的终端拿到 root 时自己那条 PATH 上有什么」，
     * 用 [run] 会把我们自己注入的那段算进去，等于自己给自己打分。
     */
    suspend fun runRaw(script: String, timeoutSec: Int): Exec = withContext(Dispatchers.IO) {
        val st = settings.load()
        val (su, _) = su(st)
        val argv = if (st.useSu && su.isNotEmpty()) listOf(su, "-c", script) else listOf("sh", "-c", script)
        execute(argv, envFor(st), timeoutSec)
    }

    suspend fun run(script: String, timeoutSec: Int): Exec = withContext(Dispatchers.IO) {
        val st = settings.load()
        execute(commandFor(st, script), envFor(st), timeoutSec)
    }

    /**
     * 把内置字节直接喂给 `cat > 目标`：不依赖应用可写暂存目录，
     * 也不要求 root 域去读应用私有目录（/data/adb 侧写不进去就是这么来的）。
     */
    suspend fun runWithInput(script: String, input: ByteArray, timeoutSec: Int): Exec =
        withContext(Dispatchers.IO) {
            val st = settings.load()
            execute(commandFor(st, script), envFor(st), timeoutSec, input)
        }

    /**
     * 流式写入：把 HTTP 响应体直接管道给 `su -c 'cat > 目标'`，边下边写并报进度。
     * APK 有几十兆，不能先整包读进内存。
     *
     * [isCancelled] 每轮读之前问一次：取消（协程被 cancel）时停循环、destroy 子进程，
     * 返回 failure = CancellationException；调用方据此清掉写了一半的临时文件。
     */
    suspend fun runStreaming(
        script: String,
        source: java.io.InputStream,
        timeoutSec: Int,
        isCancelled: () -> Boolean = { false },
        onProgress: (Long) -> Unit,
    ): Exec = withContext(Dispatchers.IO) {
        val st = settings.load()
        val proc = try {
            ProcessBuilder(commandFor(st, script)).apply {
                envFor(st).forEach { (k, v) -> environment()[k] = v }
            }.start()
        } catch (t: Throwable) {
            return@withContext Exec.failed(t)
        }
        var stdout = ByteArray(0)
        var stderr = ByteArray(0)
        val outReader = Thread { stdout = runCatching { proc.inputStream.readBytes() }.getOrDefault(ByteArray(0)) }
        val errReader = Thread { stderr = runCatching { proc.errorStream.readBytes() }.getOrDefault(ByteArray(0)) }
        outReader.start()
        errReader.start()

        var written = 0L
        var streamError: Throwable? = null
        var cancelled = false
        try {
            proc.outputStream.use { out ->
                val buf = ByteArray(64 * 1024)
                while (true) {
                    if (isCancelled()) {
                        cancelled = true
                        break
                    }
                    val n = source.read(buf)
                    if (n < 0) break
                    out.write(buf, 0, n)
                    written += n
                    onProgress(written)
                }
                if (!cancelled) out.flush()
            }
        } catch (t: Throwable) {
            streamError = t
            proc.destroy()
        }
        if (cancelled) {
            runCatching { proc.destroy() }
        }

        val finished = proc.waitFor(timeoutSec.toLong(), TimeUnit.SECONDS)
        if (!finished) proc.destroyForcibly()
        outReader.join(2000)
        errReader.join(2000)
        val failure = streamError
            ?: if (cancelled) java.util.concurrent.CancellationException("cancelled")
            else if (!finished) java.util.concurrent.TimeoutException("超时 ${timeoutSec}s") else null
        Exec(
            String(stdout), String(stderr),
            if (finished && streamError == null && !cancelled) proc.exitValue() else -1,
            failure,
        )
    }

    /**
     * 流式读：子进程每吐出一行就回调一次，跑完照样返回 Exec（exitCode / stderr / failure 齐全）。
     * runStreaming 是反方向（往里写字节），而 rootfs 解包这种几十分钟的调用要的是往外读——
     * 用 run() 等结果，界面在此期间只能挂一句「解压中」，看不出是在跑还是卡死了。
     *
     * stdout 与 stderr 都要有人读，且只读不写 stdin：管道缓冲区写满后子进程会被阻塞，
     * 只等 stdout 的话 abox 的进度行（它把日志打在 stderr，见 internal/cli/rootfs.go）
     * 一行都拿不到。两个流各自一个线程，所以 onLine 会被并发调用，回调方自己切主线程。
     */
    suspend fun runStreamingLines(
        script: String,
        timeoutSec: Int,
        onLine: (String) -> Unit,
    ): Exec = withContext(Dispatchers.IO) {
        val st = settings.load()
        val proc = try {
            ProcessBuilder(commandFor(st, script)).apply {
                envFor(st).forEach { (k, v) -> environment()[k] = v }
            }.start()
        } catch (t: Throwable) {
            return@withContext Exec.failed(t)
        }
        runCatching { proc.outputStream.close() }

        val outBuf = java.io.ByteArrayOutputStream()
        val errBuf = java.io.ByteArrayOutputStream()
        val outReader = Thread { pumpLines(proc.inputStream, outBuf, onLine) }
        val errReader = Thread { pumpLines(proc.errorStream, errBuf, onLine) }
        outReader.start()
        errReader.start()

        val finished = proc.waitFor(timeoutSec.toLong(), TimeUnit.SECONDS)
        if (!finished) {
            proc.destroy()
            if (!proc.waitFor(2, TimeUnit.SECONDS)) proc.destroyForcibly()
        }
        outReader.join(2000)
        errReader.join(2000)

        // 超时的返回形态和 execute 保持一致：exitCode=-1 + TimeoutException，已读到的部分保留。
        if (finished) {
            Exec(outBuf.text(), errBuf.text(), proc.exitValue(), null)
        } else {
            Exec(outBuf.text(), errBuf.text(), -1, java.util.concurrent.TimeoutException("超时 ${timeoutSec}s"))
        }
    }

    /** 按换行切着读，同时把原始字节留给 sink——Exec 里的 stdout/stderr 得和 run() 拿到的等价。 */
    private fun pumpLines(
        stream: java.io.InputStream,
        sink: java.io.ByteArrayOutputStream,
        onLine: (String) -> Unit,
    ) {
        val chunk = ByteArray(4096)
        val pending = java.io.ByteArrayOutputStream()
        val nl = '\n'.code.toByte()
        while (true) {
            val n = runCatching { stream.read(chunk) }.getOrDefault(-1)
            if (n < 0) break
            sink.write(chunk, 0, n)
            var start = 0
            for (i in 0 until n) {
                if (chunk[i] != nl) continue
                pending.write(chunk, start, i - start)
                start = i + 1
                emitLine(pending, onLine)
            }
            if (start < n) pending.write(chunk, start, n - start)
        }
        // 末尾没有换行的一行也要交出去（异常退出时常见）
        if (pending.size() > 0) emitLine(pending, onLine)
    }

    private fun emitLine(pending: java.io.ByteArrayOutputStream, onLine: (String) -> Unit) {
        val text = pending.text().trimEnd('\r')
        pending.reset()
        if (text.isBlank()) return
        // 界面状态列表被改坏不该把解包带停
        runCatching { onLine(text) }
    }

    private fun java.io.ByteArrayOutputStream.text(): String = String(toByteArray(), Charsets.UTF_8)

    private fun execute(
        argv: List<String>,
        env: Map<String, String> = emptyMap(),
        timeoutSec: Int,
        input: ByteArray? = null,
    ): Exec {
        val proc = try {
            ProcessBuilder(argv).apply {
                env.forEach { (k, v) -> environment()[k] = v }
            }.start()
        } catch (t: Throwable) {
            return Exec.failed(t)
        }

        var stdout = ByteArray(0)
        var stderr = ByteArray(0)
        val outReader = Thread { stdout = runCatching { proc.inputStream.readBytes() }.getOrDefault(ByteArray(0)) }
        val errReader = Thread { stderr = runCatching { proc.errorStream.readBytes() }.getOrDefault(ByteArray(0)) }
        outReader.start()
        errReader.start()

        if (input != null) {
            Thread {
                runCatching { proc.outputStream.use { it.write(input) } }
            }.start()
        } else {
            runCatching { proc.outputStream.close() }
        }

        val finished = proc.waitFor(timeoutSec.toLong(), TimeUnit.SECONDS)
        if (!finished) {
            proc.destroy()
            if (!proc.waitFor(2, TimeUnit.SECONDS)) proc.destroyForcibly()
        }
        outReader.join(2000)
        errReader.join(2000)

        return if (finished) {
            Exec(String(stdout), String(stderr), proc.exitValue(), null)
        } else {
            Exec(String(stdout), String(stderr), -1, java.util.concurrent.TimeoutException("超时 ${timeoutSec}s"))
        }
    }

    /** 直接跑 abox 的一条命令（bin + args 拼成 shell 片段），供 AboxCli 复用。 */
    suspend fun runAbox(bin: String, args: List<String>, timeoutSec: Int): Exec {
        val st = settings.load()
        val line = Paths.quote(bin) + args.joinToString("") { " " + Paths.quote(it) }
        return run(line, timeoutSec)
    }
}
