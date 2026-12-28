package com.yiqiu.gycore.abox.install

import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.core.LogBus
import com.yiqiu.gycore.abox.core.Outcome
import com.yiqiu.gycore.abox.core.Paths
import com.yiqiu.gycore.abox.core.SettingsStore
import com.yiqiu.gycore.abox.core.Tr
import com.yiqiu.gycore.abox.core.Versions
import com.yiqiu.gycore.abox.root.AboxBin
import com.yiqiu.gycore.abox.root.RootShell
import com.yiqiu.gycore.abox.root.describe
import java.io.File
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/**
 * 把 APK 内置的 abox 二进制装到设备落点 `/data/local/abox/bin/abox`，再链进 root shell 的 PATH。
 *
 * 没有模块了：不刷 zip、不碰 /data/adb/modules、也不依赖任何 root 管理器的挂载行为。
 * 每一步都往 LogBus 写（session 区分 install / cleanup / legacy / reboot），
 * 界面上的实时日志弹窗消费它——与 Wails 版的 install:log 事件同构。
 */
class Installer(
    private val shell: RootShell,
    private val bin: AboxBin,
    private val settings: SettingsStore,
    private val logs: LogBus,
    private val assets: EmbeddedAssets,
    private val tr: Tr,
) {

    private fun log(session: String, kind: String, line: String) = logs.emit(session, kind, line)

    /**
     * 把内置的 arun 装进一个 rootfs 目录，并放好自启入口。
     *
     * 写四样：`/usr/local/bin/arun`、中英文手册页（`/usr/share/man/man8/arun.8.gz` 与
     * `/usr/share/man/zh_CN/man8/arun.8.gz`，gzip 的 roff，`man arun` 直接能看；缺资产就跳过）、
     * 空的 `/etc/arun.d`、以及
     * `/etc/abox.init.d/00-arun`（内容就一句 `exec arun init`）。
     * 于是**方案的自启命令留空也自带服务管理**——定义在容器里，不在方案里，
     * 打包迁移时跟着 rootfs 一起走。00-arun 已存在时不动它：用户改过就有他的理由。
     *
     * 一次 su 往返做完，全程走脚本文件而不是内联引号（`su -c` 内联会被外层 shell 展开）。
     */
    suspend fun installArun(rootfs: String, force: Boolean = false, session: String = "install"): Outcome<String> {
        if (rootfs.isEmpty()) return Outcome.fail(tr[R.string.abox_rootfs_missing])
        val want = assets.arunVersion().ifEmpty { "unknown" }
        val staged = assets.stageArunToCache() ?: return Outcome.fail(tr[R.string.abox_arun_not_embedded])
        // 手册页是可选的：不在就只装二进制，别把一次安装整个拖失败
        val manEn = assets.stageAsset(EmbeddedAssets.ARUN_MAN_ASSET, "arun-man-staged")?.absolutePath.orEmpty()
        val docZh = assets.stageAsset(EmbeddedAssets.ARUN_DOC_ZH_ASSET, "arun-doc-zh-staged")?.absolutePath.orEmpty()
        val script = """
R=${Paths.quote(rootfs)}
V=${Paths.quote(want)}
S=${Paths.quote(staged.absolutePath)}
ME=${Paths.quote(manEn)}
DZ=${Paths.quote(docZh)}
ARUN_INIT=${Paths.quote(Paths.ARUN_INIT_CMD)}
BIN="${'$'}R/usr/local/bin/arun"
if [ "${'$'}{FORCE}" != "1" ] && [ -x "${'$'}BIN" ] && [ "${'$'}(cat "${'$'}BIN.version" 2>/dev/null)" = "${'$'}V" ]; then
  echo "SKIP already ${'$'}V"
  exit 0
fi
mkdir -p "${'$'}R/usr/local/bin" "${'$'}R/etc/abox.init.d" "${'$'}R/etc/arun.d" "${'$'}R/var/log/arun" || { echo "FAIL mkdir"; exit 1; }
mv -f "${'$'}S" "${'$'}BIN" || { echo "FAIL mv"; exit 1; }
chmod 0755 "${'$'}BIN"
printf '%s\n' "${'$'}V" > "${'$'}BIN.version"
if [ ! -f "${'$'}R/etc/abox.init.d/00-arun" ]; then
  printf '%s\n' '#!/bin/sh' "exec ${'$'}ARUN_INIT" > "${'$'}R/etc/abox.init.d/00-arun"
  chmod 0755 "${'$'}R/etc/abox.init.d/00-arun"
elif grep -q '^exec arun supervise${'$'}' "${'$'}R/etc/abox.init.d/00-arun"; then
  # 命令从 supervise 改名成 init：只改写还是旧默认内容的那份，
  # 用户自己动过的文件一律不碰
  printf '%s\n' '#!/bin/sh' "exec ${'$'}ARUN_INIT" > "${'$'}R/etc/abox.init.d/00-arun"
  chmod 0755 "${'$'}R/etc/abox.init.d/00-arun"
  echo "MIGRATE 00-arun"
fi
if [ -n "${'$'}ME" ] && [ -f "${'$'}ME" ]; then
  mkdir -p "${'$'}R/usr/share/man/man8"
  mv -f "${'$'}ME" "${'$'}R/usr/share/man/man8/arun.8.gz" && chmod 0644 "${'$'}R/usr/share/man/man8/arun.8.gz"
fi
if [ -n "${'$'}DZ" ] && [ -f "${'$'}DZ" ]; then
  mkdir -p "${'$'}R/usr/share/doc/arun"
  mv -f "${'$'}DZ" "${'$'}R/usr/share/doc/arun/arun.zh.txt" && chmod 0644 "${'$'}R/usr/share/doc/arun/arun.zh.txt"
fi
echo "OK ${'$'}V"
""".replace("${'$'}{FORCE}", if (force) "1" else "0")
        val r = shell.run(script, 90)
        val out = (r.stdout + r.stderr).trim()
        log(session, if (r.ok) "ok" else "fail", "装入 arun（${rootfs}）: $out")
        if (r.failure != null) return Outcome.fail(describe(r.failure))
        if (!r.ok) return Outcome.fail(tr[R.string.abox_arun_install_failed, out.take(120)])
        // 回给界面的是版本号本身而不是脚本原文（"OK 0.1.0" / "SKIP already 0.1.0"）：
        // 卡片上要显示的是「装好了，版本 0.1.0」，不是让我再猜一次脚本格式
        return Outcome.ok(want)
    }

    /**
     * 让 arun 休息：停用 `/etc/abox.init.d/00-arun`（改名成 `.disabled`，可恢复），
     * 由发行版原版服务管理器接管。不删 arun 二进制与用户服务定义。
     */
    suspend fun disableArun(rootfs: String, session: String = "install"): Outcome<String> {
        if (rootfs.isEmpty()) return Outcome.fail(tr[R.string.abox_rootfs_missing])
        val q = Paths.quote("$rootfs/etc/abox.init.d/00-arun")
        val script = """
if [ -f $q ]; then
  mv -f $q $q.disabled && echo "DISABLED 00-arun"
else
  echo "ALREADY"
fi
"""
        val r = shell.run(script, 30)
        val out = (r.stdout + r.stderr).trim()
        log(session, if (r.ok) "ok" else "fail", "停用 arun（$rootfs）: $out")
        if (r.failure != null) return Outcome.fail(describe(r.failure))
        if (!r.ok) return Outcome.fail(out.take(120))
        return Outcome.ok(out)
    }

    /** 检查 root、落点二进制、PATH 链接与旧模块残留。 */
    suspend fun status(): Outcome<InstallStatus> {
        val st = InstallStatus(
            embeddedVersion = assets.version(),
            hasEmbedded = assets.hasBinary(),
        )
        val s = settings.load()
        val (su, probeLog) = shell.su(s)
        st.suResolved = su
        st.suProbeLog = probeLog

        // 无 root：根本装不了 abox（/data/local 那些 root 专属位置访问不到），
        // 直接标记不可用，不继续探测落点。
        if (su.isEmpty()) {
            st.suOk = false
            return Outcome.ok(st)
        }
        st.suOk = true

        val linkDirs = Paths.PATH_LINK_DIRS.joinToString(" ")
        val legacyDirs = Paths.LEGACY_MODULE_DIRS.joinToString(" ")
        val legacyBins = listOf(
            Paths.LEGACY_PERSISTENT_BIN,
            Paths.LEGACY_TMP_BIN,
            "${Paths.LEGACY_TMP_BIN}/bin/abox",
            "/data/abox/abox",
        ).joinToString(" ") { Paths.quote(it) }
        val script = """
B=${Paths.quote(Paths.BIN)}
[ -f "${'$'}B" ] && [ ! -x "${'$'}B" ] && chmod 0755 "${'$'}B" 2>/dev/null
[ -x "${'$'}B" ] && echo "BIN ${'$'}B"
for d in $linkDirs; do
  [ -L "${'$'}d/abox" ] || continue
  echo "LINK ${'$'}d/abox ${'$'}(readlink "${'$'}d/abox")"
done
for p in $legacyDirs; do
  [ -d "${'$'}p" ] && echo "LEGACYMOD ${'$'}p"
done
for b in $legacyBins; do
  [ -e "${'$'}b" ] && echo "LEGACYBIN ${'$'}b"
done
command -v magisk >/dev/null 2>&1 && echo MGR magisk
command -v apd >/dev/null 2>&1 && echo MGR apatch
command -v ksud >/dev/null 2>&1 && echo MGR kernelsu
echo "UID ${'$'}(id -u)"
exit 0
""".trimIndent()

        val r = shell.run(script, 30)
        if (r.failure != null) {
            val why = describe(r.failure)
            st.error = tr[R.string.install_su_exec_failed, why]
            return Outcome(false, st, error = tr[R.string.install_su_exec_failed_detail, why, shell.suHint(s)], exitCode = -1)
        }
        if (r.exitCode != 0 && !r.stdout.contains("UID")) {
            st.error = tr[R.string.install_root_check_failed]
            return Outcome(
                false,
                st,
                error = tr[R.string.install_root_check_failed_detail, r.stderr.lineSequence().firstOrNull() ?: ""],
                exitCode = r.exitCode,
            )
        }

        r.stdout.lineSequence().map { it.trim() }.forEach { line ->
            when {
                line.startsWith("BIN ") -> {
                    st.installed = true
                    st.binPath = line.removePrefix("BIN ").trim()
                }
                line.startsWith("LINK ") -> {
                    // 只统计指向我们落点的链接：别人（别的模块 / ROM）建的那些不归我们报。
                    val rest = line.removePrefix("LINK ").trim()
                    if (rest.endsWith(Paths.BIN)) st.linkPaths.add(rest.substringBeforeLast(' '))
                }
                line.startsWith("LEGACYMOD ") -> st.legacyModulePaths.add(line.removePrefix("LEGACYMOD ").trim())
                line.startsWith("LEGACYBIN ") -> st.legacyBinaries.add(line.removePrefix("LEGACYBIN ").trim())
                line.startsWith("MGR ") -> st.managers.add(line.removePrefix("MGR ").trim())
                line.startsWith("UID ") -> st.suOk = line.removePrefix("UID ").trim() == "0"
            }
        }
        st.legacyModulePresent = st.legacyModulePaths.isNotEmpty()

        // 版本取真正能跑的那份（候选列表新落点优先），别只看挂载视图。
        val detected = bin.detect()
        if (detected.isNotEmpty()) {
            val v = shell.run(Paths.quote(detected) + " version", 15)
            if (v.failure == null && v.exitCode == 0) {
                st.aboxVersion = Versions.parse(v.stdout.lineSequence().firstOrNull()?.trim() ?: "")
            }
        }
        return Outcome.ok(st)
    }

    /**
     * 安装内置二进制到落点并跑一次 version 验证，然后补 PATH 软链接、清旧模块残留。
     *
     * 换文件必须 `mv`，不能 `cp` 覆盖：abox 的守护进程用 /proc/self/exe 认自己
     * （internal/daemon/holder.go:427-435），原地覆盖正在运行的二进制会把它变成 `(deleted)`。
     * 先在无 root 的情况下把资产写进应用自己的 cacheDir，root 那侧只剩一次 rename——
     * 同一次调用里完成「落地 + 换名字」，中间不留半个文件。
     */
    suspend fun install(session: String = "install"): Outcome<String> {
        val st = settings.load()
        // 无 root：abox 必须装到 root 域落点 /data/local/abox/bin/abox，装不了直接失败。
        if (shell.su(st).first.isEmpty()) {
            val msg = tr[R.string.install_root_check_failed]
            log(session, "fail", msg)
            return Outcome.fail(msg)
        }
        val dst = Paths.BIN
        val embedded = assets.version()
        val srcLabel = if (embedded.isNotEmpty()) embedded else tr[R.string.install_embedded_binary_missing]
        log(session, "info", tr[R.string.install_start, srcLabel, dst])

        if (!assets.hasBinary()) {
            log(session, "fail", tr[R.string.install_no_embedded_binary])
            return Outcome.fail(tr[R.string.install_no_embedded_binary_hint])
        }
        val staged = assets.stageToCache()
        if (staged == null) {
            log(session, "fail", tr[R.string.install_stage_failed])
            return Outcome.fail(tr[R.string.install_no_embedded_binary_hint])
        }
        log(session, "info", tr[R.string.install_embedded_binary_bytes, staged.length()])

        val move = "mkdir -p ${Paths.quote(Paths.BIN_DIR)} && " +
            "mv ${Paths.quote(staged.absolutePath)} ${Paths.quote(dst)} && " +
            "chmod 755 ${Paths.quote(dst)}"
        log(session, "cmd", "su -c '$move'")
        var w = shell.run(move, 60)
        if (w.failure != null || w.exitCode != 0) {
            // root 域读不到应用私有目录是实测过的失败（su 拿到的 SELinux 上下文没有这个权限）。
            // 退一步用 su 的 stdin 把字节写进落点同目录的临时文件再 mv：依然是 rename，
            // 不会把正在跑的 daemon 变成 (deleted)，也就没有多花一次 root 读的代价。
            val bytes = assets.binary() ?: return Outcome.fail(tr[R.string.install_no_embedded_binary_hint])
            log(session, "info", tr[R.string.install_mv_fallback, w.failure?.let { describe(it) } ?: w.firstErrLine()])
            val tmp = "$dst.new"
            val pipe = "mkdir -p ${Paths.quote(Paths.BIN_DIR)} && cat > ${Paths.quote(tmp)} && " +
                "chmod 755 ${Paths.quote(tmp)} && mv -f ${Paths.quote(tmp)} ${Paths.quote(dst)}"
            log(session, "cmd", "su -c 'cat > $tmp && chmod 755 $tmp && mv -f $tmp $dst'")
            w = shell.runWithInput(pipe, bytes, 120)
        }
        staged.delete()
        if (w.failure != null) {
            val msg = tr[R.string.install_run_failed, describe(w.failure), shell.suHint(st)]
            log(session, "fail", msg)
            return Outcome.fail(msg)
        }
        if (w.exitCode != 0) {
            shell.run("rm -f ${Paths.quote("$dst.new")}", 10)
            log(session, "fail", tr[R.string.install_write_failed_exit, w.exitCode, w.firstErrLine()])
            return Outcome.fail(tr[R.string.common_write_failed, w.firstErrLine()], w.exitCode)
        }

        log(session, "ok", tr[R.string.install_written_verify, dst])
        val v = shell.run("${Paths.quote(dst)} version", 15)
        if (v.failure != null || v.exitCode != 0) {
            log(
                session, "fail",
                tr[R.string.install_version_check_failed_detail, v.firstOutLine(), v.firstErrLine()],
            )
            return Outcome.fail(tr[R.string.install_written_but_exec_failed, dst], v.exitCode)
        }
        v.stdout.trim().lineSequence().filter { it.isNotBlank() }.forEach { log(session, "out", it) }
        // 刚写的就是新版，让 runner 重新解析一次，别抱着旧缓存。
        bin.resetCache()
        // 解析路径也钉回落点：settings 里可能还留着早先探测到的旧副本路径
        // （/data/local/tmp/abox 之类），不更新的话 detect() 仍先命它，界面一直报版本过旧。
        settings.saveBlocking(st.copy(aboxPath = dst))

        var msg = tr[R.string.install_installed_to, dst, v.firstOutLine()]
        val where = linkIntoPath(dst)
        if (where.isNotEmpty()) {
            log(session, "ok", tr[R.string.install_linked_to_path, where])
            msg += tr[R.string.install_linked_suffix, where]
        } else {
            log(session, "info", tr[R.string.install_no_path_dir_log])
            msg += tr[R.string.install_abs_path_suffix, dst]
        }
        // 装完顺手清旧模块残留：清不掉不是安装失败，只报进日志。
        val legacy = cleanupLegacyModule(session)
        if (!legacy.ok) log(session, "info", legacy.error ?: "")
        installBootScript(session)
        // UML 内核不再随 APK 内置：它由 UML 开关引导从云仓库下载（或用户手动填写路径），
        // 落点 /sdcard/Abox/uml-kernel/linux.uml；这里不再有内置资产可装。
        log(session, "ok", msg)
        return Outcome.ok(dst, msg)
    }

    /**
     * 检测 UML 内核的就绪状态。
     *
     * - 传了 [rootfs]（新建/编辑容器场景）：只看**容器内** `/boot/linux.uml` 是否已装，
     *   返回 `container` 或 `none`——sdcard/旧落点那是下载端的事，不算容器装好；
     * - 不传（云仓库等无容器场景）：`sdcard` = 已下载到默认落点，`legacy` = 旧版 App 装过，
     *   `none` = 都没有。
     */
    suspend fun umlKernelState(rootfs: String? = null): String {
        if (!rootfs.isNullOrBlank()) {
            return if (umlKernelInContainer(rootfs)) "container" else "none"
        }
        if (File(Paths.UML_KERNEL).isFile) return "sdcard"
        val probed = shell.run(
            "[ -x " + Paths.quote(Paths.UML_KERNEL_LEGACY) + " ] && echo YES || echo NO", 10,
        )
        return if (probed.ok && probed.stdout.trim() == "YES") "legacy" else "none"
    }

    /** 容器内 `/boot/linux.uml` 是否已装（只查容器自身，不看 sdcard / 旧落点）。 */
    suspend fun umlKernelInContainer(rootfs: String): Boolean {
        if (rootfs.isBlank()) return false
        val r = shell.run(
            "[ -x " + Paths.quote("$rootfs/boot/linux.uml") + " ] && echo YES || echo NO", 10,
        )
        return r.ok && r.stdout.trim() == "YES"
    }

    /**
     * 把用户填写的 UML 内核路径安装到默认落点 [Paths.UML_KERNEL]。
     *
     * 应用进程先验证这份文件存在（/sdcard 应用可读；root 域路径读不到时让 root 侧判），
     * 再经 su 复制过去：用户手动下载的内核往往没有执行位，落地时一并补上。
     * 「临时文件 + rename」复制，不原地覆盖正在被 UML 实例使用的内核文件。
     */
    suspend fun installUmlKernelFrom(path: String, session: String = "install"): Outcome<String> {
        val src = path.trim()
        if (src.isEmpty()) return Outcome.fail(tr[R.string.uml_kernel_path_empty])
        File(src).let { f ->
            if (!f.isFile) return Outcome.fail(tr[R.string.uml_kernel_path_missing, src])
            if (f.length() < 1_000_000) {
                // linux.uml 是 90MB 量级的 ELF；小于 1MB 的多半是下载中断的残片，别装进落点
                return Outcome.fail(tr[R.string.uml_kernel_path_too_small, src])
            }
        }
        val dir = Paths.quote(Paths.UML_ROOT)
        val dst = Paths.quote(Paths.UML_KERNEL)
        val tmp = Paths.quote("${Paths.UML_KERNEL}.new")
        val script = "mkdir -p $dir && cat > $tmp && chmod 755 $tmp && mv -f $tmp $dst"
        // 读 90MB 内核别占主线程：调用方的 scope 默认跑在 Main 上
        val bytes = withContext(Dispatchers.IO) { File(src).readBytes() }
        val r = shell.runWithInput(script, bytes, 600)
        if (r.failure != null || r.exitCode != 0) {
            val why = r.failure?.let { describe(it) } ?: r.firstErrLine()
            log(session, "fail", "uml kernel install: $why")
            return Outcome.fail(tr[R.string.uml_kernel_install_failed, why])
        }
        log(session, "ok", "uml kernel: ${Paths.UML_KERNEL}")
        return Outcome.ok(Paths.UML_KERNEL)
    }

    /**
     * 把默认落点（/sdcard/Abox/uml-kernel/linux.uml）的 ARM64 UML 内核装进容器 rootfs 的
     * `/boot/linux.uml`；旧落点（旧版 App 装过）作兜底。
     *
     * UML 模式启动时宿主直接执行容器里的这份内核（见 Go 侧
     * `uml.EnsureKernelInRootfs`），容器里也能看到自己的 `/boot/linux.uml`。
     * 版本标记与内核同目录：版本没变就跳过，避免每次建/改方案都重写 90MB。
     * 缺内核或落地失败只记日志，不拦容器创建；启动时 Go 侧还会兜底补一次。
     */
    suspend fun installUmlKernelToRootfs(rootfs: String, session: String = "install"): Outcome<String> {
        if (rootfs.isEmpty()) return Outcome.fail(tr[R.string.abox_rootfs_missing])
        // 只往已存在的 rootfs 目录里装：source 可能还是压缩包路径（新建时尚未解包），
        // 不能在那上面 mkdir 出一个 tar/boot 目录来
        val isDir = shell.run(
            "[ -d " + Paths.quote(rootfs) + " ] && echo YES || echo NO", 10,
        )
        if (!isDir.ok || isDir.stdout.trim() != "YES") {
            return Outcome.fail(tr[R.string.abox_rootfs_missing])
        }
        val dst = "$rootfs/boot/linux.uml"
        val check = shell.run(
            "B=${Paths.quote(dst)}; VF=${Paths.quote("$dst.version")}; " +
                "S1=${Paths.quote(Paths.UML_KERNEL)}; S2=${Paths.quote(Paths.UML_KERNEL_LEGACY)}; " +
                "SRC=\"\"; [ -f \"${'$'}S1\" ] && SRC=\"${'$'}S1\"; " +
                "[ -z \"${'$'}SRC\" ] && [ -f \"${'$'}S2\" ] && SRC=\"${'$'}S2\"; " +
                "[ -n \"${'$'}SRC\" ] && [ -x \"${'$'}B\" ] && [ -f \"${'$'}VF\" ] && " +
                "[ \"${'$'}(readlink -f \"${'$'}SRC\")\" = \"${'$'}(readlink -f \"${'$'}B\")\" ] && echo SKIP",
            20,
        )
        if (check.stdout.contains("SKIP")) return Outcome.ok(dst)
        val src = Paths.UML_KERNEL
        if (!File(src).isFile) {
            // 默认落点没有再看旧落点（root 域）
            val legacy = shell.run(
                "[ -f " + Paths.quote(Paths.UML_KERNEL_LEGACY) + " ] && echo YES || echo NO", 10,
            )
            if (!legacy.ok || legacy.stdout.trim() != "YES") {
                log(session, "info", tr[R.string.uml_kernel_not_downloaded_hint])
                return Outcome.ok(dst) // 缺内核不拦创建：启动时 Go 侧会按同一顺序兜底
            }
        }
        val actualSrc = if (File(src).isFile) src else Paths.UML_KERNEL_LEGACY
        val bytes = withContext(Dispatchers.IO) { File(actualSrc).readBytes() }
        if (bytes.size < 1_000_000) {
            log(session, "fail", "uml kernel ($actualSrc): too small")
            return Outcome.fail(tr[R.string.uml_kernel_source_too_small, actualSrc])
        }
        val dir = Paths.quote("$rootfs/boot")
        val target = Paths.quote(dst)
        val tmp = Paths.quote("$dst.new")
        val script = "mkdir -p $dir && cat > $tmp && chmod 755 $tmp && mv -f $tmp $target && " +
            "printf '%s\\n' ${Paths.quote("${actualSrc}.version")} > ${Paths.quote("$dst.version")}"
        val r = shell.runWithInput(script, bytes, 600)
        if (r.failure != null || r.exitCode != 0) {
            val why = r.failure?.let { describe(it) } ?: r.firstErrLine()
            log(session, "fail", "uml kernel ($dst): $why")
            return Outcome.fail(tr[R.string.uml_kernel_install_failed, why])
        }
        log(session, "ok", "uml kernel: $dst")
        return Outcome.ok(dst)
    }

    /**
     * 把开机补 PATH 链接的脚本写到 `/data/adb/service.d/abox-path.sh`。
     *
     * 没有模块就没有开机脚本，而只靠 App 启动时补一次不够：链接可能被清过，或者用户压根
     * 没开 App 就从终端 App 进了 root shell，照样敲不到 abox。`/data/adb/service.d` 里的
     * 脚本三家管理器都会开机以 root 跑，而且它不是模块，不受管理器的模块安装规则约束。
     * 内容以仓库 `scripts/abox-path.sh` 为准，这里只保证落点与链接目录跟着常量走。
     */
    private suspend fun installBootScript(session: String): Boolean {
        val dirs = Paths.PATH_LINK_DIRS.joinToString(" ")
        val script = """
#!/system/bin/sh
BIN=${Paths.quote(Paths.BIN)}
[ -x "${'$'}BIN" ] || exit 0
for d in $dirs; do
  [ -d "${'$'}d" ] || continue
  if [ -L "${'$'}d/abox" ] && [ "${'$'}(readlink "${'$'}d/abox")" = "${'$'}BIN" ]; then continue; fi
  ln -sf "${'$'}BIN" "${'$'}d/abox" 2>/dev/null
done
exit 0
""".trimIndent()
        val dst = Paths.BOOT_SCRIPT
        val write = "mkdir -p ${Paths.quote(Paths.SERVICE_D_DIR)} && cat > ${Paths.quote(dst)} && chmod 755 ${Paths.quote(dst)}"
        log(session, "cmd", "su -c '$write'")
        val r = shell.runWithInput(write, script.toByteArray(), 20)
        if (r.failure != null || r.exitCode != 0) {
            // 装不上不影响本次安装成功：链接这次已经补过了，只是重启后可能又敲不到。
            log(session, "info", tr[R.string.install_boot_script_failed, r.failure?.let { describe(it) } ?: r.firstErrLine()])
            return false
        }
        log(session, "ok", tr[R.string.install_boot_script_ok, dst])
        return true
    }

    /**
     * 把落点二进制软链接进 root shell 的 PATH 目录（只有 APatch / KernelSU 那两个持久目录，
     * 两个都在就都链，链接是幂等的）。
     *
     * 不能用 `command -v abox` 判断「PATH 里是不是已经有 abox」：RootShell 给每条命令都前置了
     * 含落点的 PATH，那样问永远命中自己、一个链接都不会建。改成逐目录看那个槽位：
     * 空着就建，已经指向落点就算成功，是别人的文件/软链接就别抢。
     */
    private suspend fun linkIntoPath(dst: String): String {
        val dirs = Paths.PATH_LINK_DIRS.joinToString(" ")
        val script = """
B=${Paths.quote(dst)}
for d in $dirs; do
  [ -d "${'$'}d" ] || continue
  l="${'$'}d/abox"
  if [ -L "${'$'}l" ]; then
    t=${'$'}(readlink "${'$'}l")
    if [ "${'$'}t" = "${'$'}B" ]; then echo "LINKED ${'$'}d"; else echo "BUSY ${'$'}l"; fi
    continue
  fi
  [ -e "${'$'}l" ] && { echo "BUSY ${'$'}l"; continue; }
  ln -s "${'$'}B" "${'$'}l" 2>/dev/null && echo "LINKED ${'$'}d"
done
exit 0
""".trimIndent()
        val r = shell.run(script, 15)
        if (r.failure != null) return ""
        return r.stdout.lineSequence()
            .map { it.trim() }
            .filter { it.startsWith("LINKED ") }
            .map { it.removePrefix("LINKED ").trim() }
            .joinToString(", ")
    }

    /**
     * 清理旧版模块留下的东西：模块目录整个删掉，PATH 里指向旧模块路径的 abox 软链接也删。
     *
     * `/system/bin/abox` 是 magic mount 的挂载视图，不是真文件：删不得（删了也是删挂载点
     * 背后的空目录），只报告，等一次完整重启自己消失。
     * 返回删掉的路径列表；su 不可用或有目录删不掉时返回 fail。
     */
    private suspend fun removeLegacyItems(session: String): Outcome<List<String>> {
        val st = settings.load()
        // 路径里没有空格，直接当单词列表用；套引号反而会让 for 循环只拿到一个词。
        val legacyDirs = Paths.LEGACY_MODULE_DIRS.joinToString(" ")
        val linkDirs = Paths.PATH_LINK_DIRS.joinToString(" ")
        val script = """
for p in $legacyDirs; do
  [ -d "${'$'}p" ] || continue
  rm -rf "${'$'}p"
  if [ -d "${'$'}p" ]; then echo "KEEP ${'$'}p"; else echo "REMOVED ${'$'}p"; fi
done
PERSIST=${Paths.quote(Paths.LEGACY_PERSISTENT_BIN)}
TMPBIN=${Paths.quote(Paths.LEGACY_TMP_BIN)}
for d in $linkDirs; do
  l="${'$'}d/abox"
  [ -L "${'$'}l" ] || continue
  t=${'$'}(readlink "${'$'}l")
  drop=0
  for pre in $legacyDirs; do
    case "${'$'}t" in "${'$'}pre"*) drop=1 ;; esac
  done
  [ "${'$'}t" = "${'$'}PERSIST" ] && drop=1
  [ "${'$'}t" = "${'$'}TMPBIN" ] && drop=1
  if [ "${'$'}drop" = 1 ]; then rm -f "${'$'}l" && echo "UNLINKED ${'$'}l ${'$'}t"; else echo "KEPT ${'$'}l ${'$'}t"; fi
done
# APatch 11289 实测：模块的 system/bin/abox 不是「投影」，是被**逐个 bind mount** 上去的
# （/proc/mounts 里一条 dm-45 → /system/bin/abox），所以 `rm` 会报 Device or resource busy；
# umount 之后露出 tmpfs 里的 0 字节占位文件，再 rm 才真的没有。
# 留着它就一直挡住新落点：/system/bin 在 root shell 的 PATH 里排在 /data/adb/ap/bin 前面，
# 用户敲到的永远是那份旧版本副本。只在模块目录已经全部不在的时候才动它——那才是孤儿。
SB=${Paths.quote(Paths.SYSTEM_BIN)}
if [ -e "${'$'}SB" ]; then
  orphan=1
  for p in $legacyDirs; do [ -d "${'$'}p" ] && orphan=0; done
  if [ "${'$'}orphan" = 0 ]; then
    echo "MOUNTVIEW ${'$'}SB"
  else
    umount "${'$'}SB" 2>/dev/null
    rm -f "${'$'}SB" 2>/dev/null
    if [ -e "${'$'}SB" ]; then echo "VIEWKEEP ${'$'}SB"; else echo "VIEWGONE ${'$'}SB"; fi
  fi
fi
exit 0
""".trimIndent()
        log(session, "cmd", "su -c 'remove legacy module dirs; unlink legacy PATH links'")
        val r = shell.run(script, 30)
        if (r.failure != null) {
            val msg = tr[R.string.install_legacy_cleanup_failed, describe(r.failure), shell.suHint(st)]
            log(session, "fail", msg)
            return Outcome.fail(msg)
        }
        val items = mutableListOf<String>()
        var blocked = ""
        var viewStuck = false
        r.stdout.lineSequence().map { it.trim() }.forEach { line ->
            when {
                line.startsWith("REMOVED ") -> items.add(line.removePrefix("REMOVED ").trim())
                line.startsWith("UNLINKED ") -> items.add(line.removePrefix("UNLINKED ").trim())
                line.startsWith("VIEWGONE ") -> items.add(line.removePrefix("VIEWGONE ").trim())
                line.startsWith("VIEWKEEP ") -> viewStuck = true
                line.startsWith("KEEP ") -> blocked = line.removePrefix("KEEP ").trim()
            }
        }
        items.forEach { log(session, "ok", tr[R.string.install_legacy_removed_item, it]) }
        if (items.isEmpty()) log(session, "info", tr[R.string.install_legacy_none])
        if (r.stdout.contains("MOUNTVIEW")) {
            // 模块还在：那份视图是它挂的，不该由我们拆。
            log(session, "info", tr[R.string.install_legacy_mount_view, Paths.SYSTEM_BIN])
        }
        if (viewStuck) {
            log(session, "info", tr[R.string.install_legacy_mount_stuck, Paths.SYSTEM_BIN])
        }
        if (blocked.isNotEmpty()) return Outcome.fail(tr[R.string.install_remove_blocked, blocked])
        return Outcome.ok(items)
    }

    /** 卡片上的「清理旧模块」：只把结果汇成一句话，过程在日志里。 */
    suspend fun cleanupLegacyModule(session: String = "legacy"): Outcome<String> {
        val res = removeLegacyItems(session)
        if (!res.ok) return Outcome.fail(res.error ?: "")
        val items = res.data ?: emptyList()
        val msg = if (items.isEmpty()) tr[R.string.install_legacy_none]
        else tr[R.string.install_legacy_summary, items.joinToString(", ")]
        return Outcome.ok(null, msg)
    }

    /**
     * 移除本 App 装的东西：落点二进制、我们建的、确实指向落点的那些 PATH 软链接，
     * 外加旧模块残留。
     *
     * **不碰** `/data/adb/abox`：那是用户实例与 rootfs 目录的家。
     * 结果按 REMOVED/UNLINKED/FAILED 标记判定，不看退出码——脚本里的测试语句会让
     * 「本来就没什么可删」这种情况以非零码收场，界面就把它报成「卸载失败」。
     */
    suspend fun cleanup(session: String = "uninstall"): Outcome<String> {
        val st = settings.load()
        // 无 root：应用沙箱里本就没有装 abox（二进制只装在 root 域落点），无 root 时无需清理。
        if (shell.su(st).first.isEmpty()) {
            settings.saveBlocking(st.copy(aboxPath = ""))
            bin.resetCache()
            return Outcome.fail(tr[R.string.install_bin_not_found])
        }
        val linkDirs = Paths.PATH_LINK_DIRS.joinToString(" ")
        val script = """
B=${Paths.quote(Paths.BIN)}
if [ -e "${'$'}B" ] || [ -L "${'$'}B" ]; then
  rm -f "${'$'}B"
  if [ -e "${'$'}B" ]; then echo "FAILED ${'$'}B"; else echo "REMOVED ${'$'}B"; fi
  rmdir ${Paths.quote(Paths.BIN_DIR)} 2>/dev/null
fi
for d in $linkDirs; do
  l="${'$'}d/abox"
  [ -L "${'$'}l" ] || continue
  [ "${'$'}(readlink "${'$'}l")" = "${'$'}B" ] && rm -f "${'$'}l" && echo "UNLINKED ${'$'}l"
done
# 开机补链接脚本是本 App 放的，移除时一起清掉，否则下次开机它还会去补一个没人要的链接。
if [ -f ${Paths.quote(Paths.BOOT_SCRIPT)} ]; then
  rm -f ${Paths.quote(Paths.BOOT_SCRIPT)} && echo "REMOVED ${Paths.BOOT_SCRIPT}"
fi
exit 0
""".trimIndent()
        log(session, "cmd", "su -c 'rm -f ${Paths.BIN}; unlink PATH links we created'")
        val r = shell.run(script, 30)
        if (r.failure != null) {
            return Outcome.fail(tr[R.string.install_uninstall_failed, describe(r.failure), shell.suHint(st)])
        }
        if (r.exitCode != 0) {
            return Outcome.fail(tr[R.string.install_uninstall_failed_detail, r.firstOutLine()], r.exitCode)
        }
        val out = r.stdout
        if (out.contains("FAILED")) {
            val blocked = out.lineSequence()
                .firstOrNull { it.startsWith("FAILED") }
                ?.removePrefix("FAILED")?.trim() ?: ""
            return Outcome.fail(tr[R.string.install_remove_blocked, blocked])
        }
        val removed = out.lineSequence().map { it.trim() }
            .filter { it.startsWith("REMOVED ") || it.startsWith("UNLINKED ") }
            .map { it.removePrefix("REMOVED ").removePrefix("UNLINKED ").trim() }
            .toList()
        removed.forEach { log(session, "ok", tr[R.string.install_legacy_removed_item, it]) }
        bin.resetCache()

        // 旧模块顺手一起清，否则候选列表下次又会把它认成「已装」。
        val legacy = removeLegacyItems(session)
        if (!legacy.ok) log(session, "info", legacy.error ?: "")
        val all = removed + (legacy.data ?: emptyList())
        if (all.isEmpty()) {
            return Outcome.fail(legacy.error ?: tr[R.string.install_bin_not_found])
        }
        return Outcome.ok(null, tr[R.string.install_cleanup_done, Paths.BIN] + tr[R.string.install_uninstall_residual_suffix])
    }

    /**
     * 按用户选的级别重启设备（清理旧模块后那个弹窗）。
     *
     * 装二进制本身不需要重启。要重启只有一种情况：旧模块在 /system/bin 投影出的挂载视图
     * 还挂着，只有完整重启才散掉。
     * soft = `stop; sleep 2; start`：只重启 Android runtime，kernel 不动，
     * **临时 root 保得住**（APatch/KernelSU 这类内存补丁式 root 只在本次内核存活期间有效）。
     * hard = `reboot`：完整冷启，挂载视图消失，代价是临时 root 掉掉。
     *
     * 两条命令都会把 App 自己带走，所以是发出即返回。
     */
    suspend fun reboot(kind: String): Outcome<String> = when (kind) {
        "hard" -> hardReboot()
        "soft" -> softReboot()
        else -> Outcome.fail(tr[R.string.install_reboot_bad_kind, kind])
    }

    /**
     * 硬件级重启也要**等命令真的给出结果**，不能发完就当成功。
     *
     * 之前这里用 startDetached：su 被拒、reboot 不存在、权限不够时进程照样「启动成功」，
     * 界面关掉弹窗却什么都没发生——用户看到的就是「点了硬件级重启没反应」。
     * 现在先确认 su 解析得出来，再按可用性逐条试，每条的失败原因写进安装日志。
     */
    private suspend fun hardReboot(): Outcome<String> {
        val st = settings.load()
        val (su, probeLog) = shell.su(st)
        if (su.isEmpty()) {
            log("reboot", "fail", probeLog)
            return Outcome.fail(tr[R.string.install_reboot_no_su, probeLog])
        }
        val steps = listOf(
            "reboot",
            "/system/bin/reboot",
            "setprop sys.powerctl reboot",
        )
        var last = ""
        for (step in steps) {
            log("reboot", "cmd", "su -c '$step'")
            val r = shell.run(step, 20)
            last = when {
                r.failure != null -> describe(r.failure)
                r.exitCode != 0 -> "exit ${r.exitCode}: ${r.firstErrLine()}"
                else -> ""
            }
            if (last.isEmpty()) {
                // 命令被 init 接受；设备真倒下的话这条就是日志里最后一条。
                log("reboot", "ok", tr[R.string.install_reboot_hard_step_ok, step])
                return Outcome.ok(step, tr[R.string.install_reboot_hard_sent])
            }
            log("reboot", "fail", tr[R.string.install_reboot_hard_step_failed, step, last])
        }
        return Outcome.fail(tr[R.string.install_reboot_hard_failed, last])
    }

    /**
     * 按可用性依次退让，不区分 Magisk / KernelSU / APatch：各 root 方案给的 SELinux 上下文
     * 不一样，`stop`/`start` 在有的机器上直接被拒（写不了 ctl.* 属性），不能只押一条命令。
     *
     * 判据很硬：真跑成功的话框架就倒了、App 跟着被带走，这里根本不会返回；
     * 能拿到返回就说明这一步没成，退下一条。
     */
    private suspend fun softReboot(): Outcome<String> {
        val steps = listOf(
            "stop; sleep 2; start",
            "apd soft-reboot",
            "setprop ctl.restart zygote",
            "kill -9 \$(pidof system_server)",
        )
        log("reboot", "info", tr[R.string.install_reboot_soft_sent])
        var last = ""
        for (step in steps) {
            log("reboot", "cmd", "su -c '$step'")
            val r = shell.run(step, 10)
            last = when {
                r.failure != null -> describe(r.failure)
                r.exitCode != 0 -> "exit ${r.exitCode}: ${r.firstErrLine()}"
                else -> ""
            }
            if (last.isEmpty()) {
                log("reboot", "ok", tr[R.string.install_reboot_soft_step_ok, step])
                return Outcome.ok(step, tr[R.string.install_reboot_soft_step_ok, step])
            }
            log("reboot", "fail", tr[R.string.install_reboot_soft_step_failed, step, last])
        }
        return Outcome.fail(tr[R.string.install_reboot_soft_failed, last])
    }
}

private fun com.yiqiu.gycore.abox.root.Exec.firstOutLine(): String =
    stdout.trim().lineSequence().firstOrNull()?.trim() ?: ""

private fun com.yiqiu.gycore.abox.root.Exec.firstErrLine(): String =
    stderr.trim().lineSequence().firstOrNull()?.trim() ?: ""
