package com.yiqiu.gycore.abox.transfer

import android.content.Context
import com.yiqiu.gycore.abox.core.Paths
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

enum class TransferKind { BACKUP, IMPORT }

/**
 * 一次容器备份/导入任务的快照。任务实际由 [TransferService] 以前台服务执行，
 * 界面与通知都只读这一份状态：对话框关掉（退到后台）之后进度仍然在通知栏继续。
 */
data class TransferTask(
    val id: Long,
    val kind: TransferKind,
    val alias: String,
    /** 备份输出文件，或导入输入压缩包 */
    val archive: String,
    /** 导入的目标 rootfs 目录 */
    val rootfs: String = "",
    val gzip: Boolean = false,
    val percent: Int = 0,
    val running: Boolean = true,
    val done: Boolean = false,
    val ok: Boolean = false,
    /** 完成/失败提示（跑动中为空）。 */
    val message: String = "",
    /** 用户已按返回键退到通知栏后台运行。 */
    val background: Boolean = false,
)

/** 备份/导入任务的全局状态与入口。进程内单任务，避免两个流同时改同一个 rootfs/归档。 */
object TransferManager {
    /** 备份产物默认落点（与根目录/共享存储同一可见位置，方便用户拷走）。 */
    const val BACKUP_DIR = "/storage/emulated/0/Abox/Backups"

    private var nextId = 1L
    private val _task = MutableStateFlow<TransferTask?>(null)
    val task: StateFlow<TransferTask?> = _task.asStateFlow()

    fun current(): TransferTask? = _task.value
    fun isRunning(): Boolean = _task.value?.running == true

    fun backupPath(alias: String, gzip: Boolean): String =
        "$BACKUP_DIR/$alias.tar." + if (gzip) "gz" else "xz"

    /** 启动备份；已有任务在跑时返回 false（界面应禁用入口）。 */
    fun startBackup(ctx: Context, alias: String, source: String, gzip: Boolean): Boolean {
        if (isRunning()) return false
        val out = backupPath(alias, gzip)
        val id = nextId++
        _task.value = TransferTask(
            id = id,
            kind = TransferKind.BACKUP,
            alias = alias,
            archive = out,
            gzip = gzip,
        )
        TransferService.startBackup(ctx, id, alias, source, out, gzip)
        return true
    }

    /** 启动导入；目标目录固定为解包区 Rootfs/<别名>，成功后自动写入方案。 */
    fun startImport(ctx: Context, archive: String, alias: String): Boolean {
        if (isRunning()) return false
        val dst = Paths.ROOTFS_ROOT + "/" + alias
        val id = nextId++
        _task.value = TransferTask(
            id = id,
            kind = TransferKind.IMPORT,
            alias = alias,
            archive = archive,
            rootfs = dst,
        )
        TransferService.startImport(ctx, id, archive, alias, dst)
        return true
    }

    /** 进度对话框按返回：任务继续跑，进度改在通知栏显示。 */
    fun moveToBackground() {
        val t = _task.value ?: return
        if (t.running) _task.value = t.copy(background = true)
    }

    /** 用户关掉已完成结果的对话框。 */
    fun dismissResult() {
        val t = _task.value ?: return
        if (!t.running) _task.value = null
    }

    internal fun setTask(t: TransferTask) {
        _task.value = t
    }

    internal fun updateProgress(id: Long, percent: Int) {
        val t = _task.value ?: return
        if (t.id != id || !t.running) return
        _task.value = t.copy(percent = percent.coerceIn(0, 100))
    }

    internal fun finish(id: Long, ok: Boolean, message: String) {
        val t = _task.value ?: return
        if (t.id != id) return
        _task.value = t.copy(
            running = false,
            done = true,
            ok = ok,
            percent = if (ok) 100 else t.percent,
            message = message,
        )
    }
}
