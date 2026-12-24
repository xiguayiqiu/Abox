package com.yiqiu.gycore.abox.transfer

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.os.IBinder
import androidx.core.app.NotificationCompat
import androidx.core.content.ContextCompat
import com.yiqiu.gycore.abox.AboxApplication
import com.yiqiu.gycore.abox.MainActivity
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.abox.StartRequest
import com.yiqiu.gycore.abox.core.AboxCompat
import com.yiqiu.gycore.abox.core.Paths
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch

/**
 * 容器备份/导入的前台服务：拉起后立刻发一条常驻进度通知，任务在后台协程里跑，
 * 用户按返回键关掉对话框也能在通知栏继续看到百分比；完成后通知变成可点击的结果。
 */
class TransferService : Service() {

    companion object {
        private const val CHANNEL_ID = "abox_container_transfer"
        private const val NOTIF_ID = 0xAB0F
        private const val ACTION_BACKUP = "com.yiqiu.gycore.abox.transfer.BACKUP"
        private const val ACTION_IMPORT = "com.yiqiu.gycore.abox.transfer.IMPORT"
        private const val EX_ID = "id"
        private const val EX_ALIAS = "alias"
        private const val EX_SOURCE = "source"
        private const val EX_ARCHIVE = "archive"
        private const val EX_ROOTFS = "rootfs"
        private const val EX_GZIP = "gzip"

        fun startBackup(
            ctx: Context,
            id: Long,
            alias: String,
            source: String,
            archive: String,
            gzip: Boolean,
        ) {
            val i = Intent(ctx, TransferService::class.java)
                .setAction(ACTION_BACKUP)
                .putExtra(EX_ID, id)
                .putExtra(EX_ALIAS, alias)
                .putExtra(EX_SOURCE, source)
                .putExtra(EX_ARCHIVE, archive)
                .putExtra(EX_GZIP, gzip)
            ContextCompat.startForegroundService(ctx, i)
        }

        fun startImport(ctx: Context, id: Long, archive: String, alias: String, rootfs: String) {
            val i = Intent(ctx, TransferService::class.java)
                .setAction(ACTION_IMPORT)
                .putExtra(EX_ID, id)
                .putExtra(EX_ALIAS, alias)
                .putExtra(EX_ARCHIVE, archive)
                .putExtra(EX_ROOTFS, rootfs)
            ContextCompat.startForegroundService(ctx, i)
        }
    }

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private lateinit var nm: NotificationManager

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onCreate() {
        super.onCreate()
        nm = getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        val action = intent?.action
        if (action != ACTION_BACKUP && action != ACTION_IMPORT) {
            stopSelf()
            return START_NOT_STICKY
        }
        val task = TransferManager.current()
        if (task == null || !task.running) {
            stopSelf()
            return START_NOT_STICKY
        }
        ensureChannel()
        startForeground(NOTIF_ID, buildProgressNotification(task))
        val id = intent?.getLongExtra(EX_ID, task.id) ?: task.id
        scope.launch {
            try {
                runTask(action, id, intent!!, task)
            } catch (t: Throwable) {
                finishTask(id, false, t.message ?: getString(R.string.transfer_failed))
            }
        }
        return START_NOT_STICKY
    }

    private suspend fun runTask(action: String, id: Long, intent: Intent, task: TransferTask) {
        val c = (application as AboxApplication).container
        ensureFreshBinary()
        val alias = intent.getStringExtra(EX_ALIAS).orEmpty()
        val res = if (action == ACTION_BACKUP) {
            val source = intent.getStringExtra(EX_SOURCE).orEmpty()
            val archive = intent.getStringExtra(EX_ARCHIVE).orEmpty()
            val gzip = intent.getBooleanExtra(EX_GZIP, false)
            c.cli.backupContainer(alias, source, archive, gzip) { pct -> onProgress(id, pct, task) }
        } else {
            val archive = intent.getStringExtra(EX_ARCHIVE).orEmpty()
            val rootfs = intent.getStringExtra(EX_ROOTFS).orEmpty()
            // 进度回调在 IO 线程：更新状态 + 通知
            c.cli.importContainer(archive, alias, rootfs) { pct -> onProgress(id, pct, task) }
        }
        if (!res.ok) {
            finishTask(id, false, res.error ?: getString(R.string.transfer_failed))
            return
        }
        if (action == ACTION_IMPORT) {
            // 导入成功后自动落一条方案，回到容器页就能看到并启动/编辑
            val st = c.settings.load()
            val dst = intent.getStringExtra(EX_ROOTFS).orEmpty()
            c.profiles.save(
                StartRequest(
                    name = alias,
                    source = dst,
                    net = st.defaultNet,
                    openDev = st.defaultOpenDev,
                ),
            )
        }
        finishTask(id, true, res.message ?: getString(R.string.transfer_finished))
    }

    /**
     * 覆盖安装 App 不会替换设备上已有的 abox 二进制：旧版可能缺少新校验逻辑或还带着旧报错文案，
     * 用户又可能点了「暂不升级」。备份/导入前发现低于最低要求就先用 APK 内置版本重装一次。
     */
    private suspend fun ensureFreshBinary() {
        val c = (application as AboxApplication).container
        val b = c.bin.detect()
        if (b.isEmpty()) return
        val r = c.shell.run(Paths.quote(b) + " version", 15)
        val ver = (r.stdout + r.stderr).lineSequence().firstOrNull { it.isNotBlank() }.orEmpty()
        if (!AboxCompat.tooOld(ver)) return
        val res = runCatching { c.installer.install() }.getOrNull()
        if (res != null && res.ok) c.onSettingsChanged()
    }

    private fun onProgress(id: Long, pct: Int, task: TransferTask) {
        val cur = TransferManager.current() ?: return
        if (cur.id != id || !cur.running) return
        val p = pct.coerceIn(0, 100)
        if (p == cur.percent) return
        TransferManager.updateProgress(id, p)
        runCatching { nm.notify(NOTIF_ID, buildProgressNotification(cur.copy(percent = p))) }
    }

    private fun finishTask(id: Long, ok: Boolean, message: String) {
        TransferManager.finish(id, ok, message)
        val cur = TransferManager.current()
        val notif = buildResultNotification(cur, ok, message)
        runCatching { nm.notify(NOTIF_ID, notif) }
        // 保留已完成的通知：用户点通知能回到主界面看结果
        stopForeground(STOP_FOREGROUND_DETACH)
        stopSelf()
    }

    private fun ensureChannel() {
        if (android.os.Build.VERSION.SDK_INT < android.os.Build.VERSION_CODES.O) return
        if (nm.getNotificationChannel(CHANNEL_ID) != null) return
        val ch = NotificationChannel(
            CHANNEL_ID,
            getString(R.string.transfer_channel_name),
            NotificationManager.IMPORTANCE_LOW,
        ).apply {
            description = getString(R.string.transfer_channel_desc)
            setShowBadge(false)
        }
        nm.createNotificationChannel(ch)
    }

    private fun contentIntent(): PendingIntent {
        val i = Intent(this, MainActivity::class.java).apply {
            addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP)
        }
        return PendingIntent.getActivity(
            this,
            0,
            i,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )
    }

    private fun buildProgressNotification(task: TransferTask): Notification {
        val title = if (task.kind == TransferKind.BACKUP) {
            getString(R.string.transfer_notif_backup_title, task.alias)
        } else {
            getString(R.string.transfer_notif_import_title, task.alias)
        }
        val text = getString(R.string.transfer_notif_progress, task.percent)
        return NotificationCompat.Builder(this, CHANNEL_ID)
            .setSmallIcon(R.drawable.ic_box)
            .setContentTitle(title)
            .setContentText(text)
            .setOnlyAlertOnce(true)
            .setOngoing(true)
            .setSilent(true)
            .setCategory(NotificationCompat.CATEGORY_PROGRESS)
            .setPriority(NotificationCompat.PRIORITY_LOW)
            .setProgress(100, task.percent.coerceIn(0, 100), false)
            .setContentIntent(contentIntent())
            .build()
    }

    private fun buildResultNotification(task: TransferTask?, ok: Boolean, message: String): Notification {
        val alias = task?.alias.orEmpty()
        val title = when {
            task?.kind == TransferKind.BACKUP && ok -> getString(R.string.transfer_notif_backup_done, alias)
            task?.kind == TransferKind.IMPORT && ok -> getString(R.string.transfer_notif_import_done, alias)
            task?.kind == TransferKind.BACKUP -> getString(R.string.transfer_notif_backup_failed, alias)
            else -> getString(R.string.transfer_notif_import_failed, alias)
        }
        return NotificationCompat.Builder(this, CHANNEL_ID)
            .setSmallIcon(R.drawable.ic_box)
            .setContentTitle(title)
            .setContentText(message)
            .setStyle(NotificationCompat.BigTextStyle().bigText(message))
            .setOnlyAlertOnce(false)
            .setOngoing(false)
            .setAutoCancel(true)
            .setCategory(NotificationCompat.CATEGORY_STATUS)
            .setContentIntent(contentIntent())
            .build()
    }
}
