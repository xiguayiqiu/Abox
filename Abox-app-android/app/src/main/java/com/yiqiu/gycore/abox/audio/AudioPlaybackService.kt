package com.yiqiu.gycore.abox.audio

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.os.Build
import android.os.IBinder
import androidx.core.app.NotificationCompat
import androidx.core.content.ContextCompat
import com.yiqiu.gycore.abox.MainActivity
import com.yiqiu.gycore.abox.R

/**
 * 容器媒体播放的前台服务（mediaPlayback）。
 *
 * Android 17（API 37）的「后台音频强化」会在应用没有具备「仅在使用时」能力的前台服务时，
 * 把 USAGE_MEDIA 的 AudioTrack 静默调成 -inf dB：不抛异常、不报权限错误，
 * 表现就是容器里 mpv/ffmpeg 显示正常播放、PCM 也确实送到 App，却一点声音都没有。
 *
 * 因此 AudioBridge 收到第一条容器音频连接时拉起本服务（此时 App 一般处于前台，
 * 服务获得 WIU 能力），最后一条连接结束后再停掉；通知栏常驻一条低优先级提示，
 * 用户随时能点回去，也符合系统对媒体前台服务的可见性要求。
 */
class AudioPlaybackService : Service() {

    companion object {
        private const val CHANNEL_ID = "abox_audio_playback"
        private const val NOTIF_ID = 0xAB1D

        fun start(ctx: Context) {
            ContextCompat.startForegroundService(ctx, Intent(ctx, AudioPlaybackService::class.java))
        }

        fun stop(ctx: Context) {
            runCatching { ctx.stopService(Intent(ctx, AudioPlaybackService::class.java)) }
        }
    }

    private lateinit var nm: NotificationManager

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onCreate() {
        super.onCreate()
        nm = getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        ensureChannel()
        startForeground(NOTIF_ID, buildNotification())
        return START_NOT_STICKY
    }

    private fun ensureChannel() {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O) return
        if (nm.getNotificationChannel(CHANNEL_ID) != null) return
        val ch = NotificationChannel(
            CHANNEL_ID,
            getString(R.string.audio_channel_name),
            NotificationManager.IMPORTANCE_LOW,
        ).apply {
            description = getString(R.string.audio_channel_desc)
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

    private fun buildNotification(): Notification {
        return NotificationCompat.Builder(this, CHANNEL_ID)
            .setSmallIcon(R.drawable.ic_box)
            .setContentTitle(getString(R.string.audio_notif_title))
            .setContentText(getString(R.string.audio_notif_text))
            .setOnlyAlertOnce(true)
            .setOngoing(true)
            .setSilent(true)
            .setCategory(NotificationCompat.CATEGORY_SERVICE)
            .setPriority(NotificationCompat.PRIORITY_LOW)
            .setContentIntent(contentIntent())
            .build()
    }
}
