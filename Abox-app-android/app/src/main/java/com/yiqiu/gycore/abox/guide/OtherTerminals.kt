package com.yiqiu.gycore.abox.guide

import android.content.Context
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.core.Outcome
import com.yiqiu.gycore.abox.core.SettingsStore
import com.yiqiu.gycore.abox.core.Tr
import com.yiqiu.gycore.abox.root.RootShell
import com.yiqiu.gycore.abox.root.describe

/** 第三方终端在 root 管理器里的放行状态。UNKNOWN 表示这台设备的管理器读不出授权表。 */
enum class SuGrant { ALLOWED, DENIED, UNKNOWN }

data class OtherTerminal(
    /** 卡片上显示的名字（品牌名，不进 strings）。包名与 uid 只在探测过程中用，
     *  卡片不显示它们——那是排障原文，留在日志里核对。 */
    val label: String,
    val installed: Boolean,
    val grant: SuGrant,
)

data class OtherTerminalsReport(
    /** apatch / magisk / kernelsu，空串表示没认出来。 */
    val manager: String = "",
    /** 原生 root shell 里 `command -v abox` 的结果，空串表示解析不到。 */
    val rootAbox: String = "",
    val terminals: List<OtherTerminal> = emptyList(),
    /** 授权表是否真读到了：读不到时 DENIED 不能当成「没放行」讲。 */
    val grantTableReadable: Boolean = false,
)

/**
 * 「其它终端里能不能用 abox」的体检。
 *
 * 结论的前提是设备事实：二进制落在 `/data/local/abox/bin/abox`，标签 `system_data_file`，
 * 非 root 的终端进程（untrusted_app 域）连执行都被 SELinux 拒——实测 `adb shell` 都报
 * `can't execute: Permission denied`，所以第三方终端要用 abox 的前提是它拿到 root。
 * 拿到 root 之后能不能敲到 `abox`，取决于管理器有没有把 PATH 目录挂上、以及**那个终端包**
 * 有没有被放行：APatch 是按包逐条授权的，MT 管理器放行不代表 MT 终端（两个独立包）也能 su。
 *
 * 这里只读授权表，绝不代写——用 root 去改管理器的 grant 记录等于伪造授权。
 */
class OtherTerminals(
    private val context: Context,
    private val shell: RootShell,
    private val settings: SettingsStore,
    private val tr: Tr,
) {

    suspend fun probe(): Outcome<OtherTerminalsReport> {
        val st = settings.load()
        val (su, _) = shell.su(st)
        if (st.useSu && su.isEmpty()) {
            return Outcome.fail(tr[R.string.other_term_no_root, shell.suHint(st)])
        }
        val r = shell.runRaw(PROBE, 20)
        // 探测失败是能力失败，得说清原因：这里把 su 不可用的提示一起带上，
        // 只剩异常类名的话用户只会看到一句 permission denied 不知道为什么
        val hint = shell.suHint(st)
        if (r.failure != null) {
            val why = describe(r.failure) + if (hint.isEmpty()) "" else " · $hint"
            return Outcome.fail(tr[R.string.other_term_probe_failed, why])
        }
        if (r.exitCode != 0) {
            val why = (r.stderr.lineSequence().firstOrNull()?.trim() ?: "") +
                if (hint.isEmpty()) "" else " · $hint"
            return Outcome.fail(tr[R.string.other_term_probe_failed, why.ifEmpty { "exit ${r.exitCode}" }])
        }

        var manager = ""
        var rootAbox = ""
        val cfgLines = mutableListOf<String>()
        var tableReadable = false
        var ksuBlob = ""
        var nextLineIsKsuBlob = false
        r.stdout.lineSequence().map { it.trim() }.forEach { line ->
            // KSU 的表是二进制，取回时已经 base64 压成一行；它没有前缀，只能靠 KSUOK 标记下一行
            if (nextLineIsKsuBlob) {
                ksuBlob = line
                nextLineIsKsuBlob = false
                return@forEach
            }
            when {
                line.startsWith("MGR ") -> manager = line.removePrefix("MGR ").trim()
                line.startsWith("ROOTABOX ") -> rootAbox = line.removePrefix("ROOTABOX ").trim()
                line.startsWith("CFGOK") -> tableReadable = true
                line.startsWith("CFG ") -> cfgLines.add(line.removePrefix("CFG ").trim())
                line.startsWith("KSUOK") -> nextLineIsKsuBlob = true
            }
        }

        // APatch 是文本表 `pkg,exclude,allow,uid,to_uid,sctx`；KernelSU 是定长记录的二进制；
        // Magisk 的策略在 magisk.db（这台设备上读不到内容），这里不猜格式，走 UNKNOWN。
        val apatch = if (manager == "apatch" && tableReadable) parseApatchTable(cfgLines) else emptyMap()
        val ksu = if (manager == "kernelsu" && ksuBlob.isNotEmpty()) parseKsuAllowlist(ksuBlob) else null
        val rowsByPkg: Map<String, GrantRow> = ksu ?: apatch
        val readable = tableReadable || ksu != null

        val terminals = CANDIDATES.map { cand ->
            val pkg = cand.pkg
            val info = runCatching { context.packageManager.getPackageInfo(pkg, 0) }.getOrNull()
            val uid = info?.applicationInfo?.uid ?: -1
            val row = rowsByPkg[pkg]
            val grant = when {
                info == null -> SuGrant.UNKNOWN
                !readable -> SuGrant.UNKNOWN
                row == null -> SuGrant.DENIED
                // KSU 的记录里带 uid，内核按 uid 判定：卸载重装后包名还在但 uid 变了，
                // 那条记录就是陈旧的，实际 su 不到，不能报成「已放行」
                row.uid >= 0 && row.uid != uid -> SuGrant.DENIED
                row.allowed -> SuGrant.ALLOWED
                else -> SuGrant.DENIED
            }
            OtherTerminal(cand.label, installed = info != null, grant = grant)
        }

        return Outcome.ok(
            OtherTerminalsReport(
                manager = manager,
                rootAbox = rootAbox,
                terminals = terminals,
                grantTableReadable = readable,
            )
        )
    }

    private data class GrantRow(val allowed: Boolean, val uid: Int = -1)

    /**
     * 解析 APatch 的 package_config。
     *
     * `exclude=1` 那行是把包从 root 检测里**排除**（不参与判定），不等于放行；
     * 只有 `allow=1` 才算它 su 得到。表头与空行跳过，字段不足的行直接忽略——
     * 管理器版本换了列数时宁可报「读不出」也不要猜出一个假的「未放行」。
     */
    private fun parseApatchTable(lines: List<String>): Map<String, GrantRow> {
        val out = HashMap<String, GrantRow>()
        for (line in lines) {
            val f = line.split(',')
            if (f.size < 3) continue
            val pkg = f[0].trim()
            if (pkg.isEmpty() || pkg == "pkg") continue
            out[pkg] = GrantRow(allowed = f[1].trim() != "1" && f[2].trim() == "1")
        }
        return out
    }

    /**
     * 解析 KernelSU 的 `/data/adb/ksu/.allowlist`（定长记录的二进制，取回时已经 base64）。
     *
     * 布局是在真机（KernelSU allowlist v3）上逐字节核对的：头 12 字节 = `USK\x7f` + u32 版本 + u32，
     * 记录长 776 字节，每条以 `pkg[256]` 起头，`uid` 是 +256 处的小端 u32，`allow` 是 +260 处一个字节。
     *
     * 魔数、版本、长度三者任一不吻合就整体返回 null，而不是硬猜：
     * 猜错的代价是把「没放行」报成「已放行」，那比读不出更糟。
     */
    private fun parseKsuAllowlist(blob: String): Map<String, GrantRow>? {
        val bytes = try {
            android.util.Base64.decode(blob, android.util.Base64.NO_WRAP)
        } catch (e: Exception) {
            return null
        }
        if (bytes.size < KSU_HEADER + KSU_STRIDE) return null
        if (bytes[0] != 'U'.code.toByte() || bytes[1] != 'S'.code.toByte() ||
            bytes[2] != 'K'.code.toByte() || bytes[3] != 0x7F.toByte()
        ) return null
        if (ksuLe32(bytes, 4) != KSU_LAYOUT_VERSION) return null

        // 按「还能读下一条」推进，而不是用 (size-header)/stride 取整：
        // 真机上 8544 字节装 11 条记录（最后一条比整条短 4 字节），取整会把最后那条——
        // 往往就是刚授权的那个包——直接丢掉，报成「未放行」。
        val out = HashMap<String, GrantRow>()
        var i = 0
        while (true) {
            val base = KSU_HEADER + i * KSU_STRIDE
            if (base + KSU_ALLOW_OFF + 1 > bytes.size) break
            var len = 0
            while (len < KSU_PKG_LEN && bytes[base + len] != 0.toByte()) len++
            // 空槽（删过条目留下的全零记录）跳过
            if (len == 0) {
                i++
                continue
            }
            if (len == KSU_PKG_LEN) return null // 名字没终止符 = 布局对不上
            val pkg = String(bytes, base, len, Charsets.US_ASCII)
            // 名字里出现不可打印字符说明布局对不上，整份作废
            if (pkg.any { it.code < 0x20 || it.code > 0x7E }) return null
            out[pkg] = GrantRow(
                allowed = bytes[base + KSU_ALLOW_OFF] == 1.toByte(),
                uid = ksuLe32(bytes, base + KSU_UID_OFF),
            )
            i++
        }
        // 读到但一条授权都没有，是「未放行」而不是「读不出」：空表也算读成功
        return out
    }

    private fun ksuLe32(b: ByteArray, at: Int): Int =
        (b[at].toInt() and 0xFF) or ((b[at + 1].toInt() and 0xFF) shl 8) or
            ((b[at + 2].toInt() and 0xFF) shl 16) or ((b[at + 3].toInt() and 0xFF) shl 24)

    /** 第三方终端的显示名；品牌名不译，管理器与终端是两个独立包这件事靠这两行本身说清。 */
    private data class Candidate(val pkg: String, val label: String)

    companion object {
        /** 常见第三方终端。MT 管理器与 MT 终端是两个独立包，授权各走各的。 */
        private val CANDIDATES = listOf(
            Candidate("com.termux", "Termux"),
            Candidate("bin.mt.termex", "MT 终端"),
            Candidate("bin.mt.plus", "MT 管理器"),
            Candidate("jackpal.androidterm", "Terminal Emulator"),
        )

        private const val APATCH_TABLE = "/data/adb/ap/package_config"

        /**
         * 一次 su 往返拿齐全部事实：管理器、它的原生 PATH、`command -v abox`、授权表原文。
         * CFGOK 单独一行，用来区分「表读不到」与「表里没有这个包」。
         */
        private val PROBE = """
            command -v apd >/dev/null 2>&1 && echo MGR apatch
            command -v magisk >/dev/null 2>&1 && echo MGR magisk
            command -v ksud >/dev/null 2>&1 && echo MGR kernelsu
            A=${'$'}(command -v abox)
            [ -n "${'$'}A" ] && echo "ROOTABOX ${'$'}A"
            [ -r $APATCH_TABLE ] && echo CFGOK && while IFS= read -r L; do echo "CFG ${'$'}L"; done < $APATCH_TABLE
            # KernelSU 的表是二进制，base64 压成一行取回，解析在 Kotlin 侧做
            [ -r $KSU_TABLE ] && echo KSUOK && base64 $KSU_TABLE | tr -d '\n' && echo
            exit 0
        """.trimIndent()

        // KernelSU allowlist v3 的布局，实测核对见 parseKsuAllowlist 的注释
        private const val KSU_TABLE = "/data/adb/ksu/.allowlist"
        private const val KSU_HEADER = 12
        private const val KSU_STRIDE = 776
        private const val KSU_LAYOUT_VERSION = 3
        private const val KSU_PKG_LEN = 256
        private const val KSU_UID_OFF = 256
        private const val KSU_ALLOW_OFF = 260
    }
}
