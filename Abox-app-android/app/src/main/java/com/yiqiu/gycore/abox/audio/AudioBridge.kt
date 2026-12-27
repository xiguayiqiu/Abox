package com.yiqiu.gycore.abox.audio

import android.content.Context
import android.media.AudioAttributes
import android.media.AudioFocusRequest
import android.media.AudioFormat
import android.media.AudioManager
import android.media.AudioTrack
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.util.Log
import java.io.IOException
import java.io.InputStream
import java.net.InetAddress
import java.net.ServerSocket
import java.net.Socket
import java.nio.ByteBuffer
import java.nio.ByteOrder
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import kotlin.math.max

/**
 * 容器音频桥：在 Android 宿主 127.0.0.1:47130 上监听，接收 abox 容器内
 * `libabox-audio.so` 转发出来的 S16_LE PCM，用系统 [AudioTrack] 播放。
 *
 * 为什么需要它：容器里 ffmpeg / mpv / vlc 走 ALSA 直接写 /dev/snd 不会真正出声，
 * Android 的声音必须经 audioserver(AudioTrack) 才能由 HAL 路由到扬声器、
 * 受媒体音量与耳机/蓝牙切换控制。shim 把播放重定向到 alsa-lib 的 null 插件，
 * 经这条 TCP 桥把 PCM 交给 App 播放，于是媒体工具无需额外配置就有声音。
 *
 * Android 17 的「后台音频强化」会把没有 mediaPlayback WIU 前台服务的
 * USAGE_MEDIA 播放静默调成 -inf dB（无异常、无提示，就是不出声），
 * 所以有活跃连接时要拉起 [AudioPlaybackService]，播完再收掉。
 *
 * 协议：12 字节头 "ABXA" + rate(u32 LE) + channels(u16 LE) + bits(u16 LE)，
 * 随后持续发送裸 S16_LE 交错 PCM；连接结束即释放对应的 AudioTrack。
 * 多个连接各自一条 AudioTrack，由 AudioFlinger 自动混音。
 */
object AudioBridge {
    private const val TAG = "AboxAudioBridge"
    private const val PORT = 47130
    private val started = AtomicBoolean(false)
    private val activeClients = AtomicInteger(0)

    private var appCtx: Context? = null
    private var audioManager: AudioManager? = null
    private var focusRequest: AudioFocusRequest? = null
    private val mainHandler = Handler(Looper.getMainLooper())
    private val stopForegroundTask = Runnable {
        if (activeClients.get() == 0) {
            appCtx?.let { AudioPlaybackService.stop(it) }
            abandonFocus()
        }
    }

    /** 幂等启动；端口被占用或系统拒绝时只记日志，绝不影响 App 主流程。 */
    fun start(ctx: Context) {
        appCtx = ctx.applicationContext
        audioManager = ctx.applicationContext.getSystemService(Context.AUDIO_SERVICE) as? AudioManager
        if (!started.compareAndSet(false, true)) return
        Thread({ acceptLoop() }, "abox-audio-bridge").apply {
            isDaemon = true
            start()
        }
    }

    private fun acceptLoop() {
        val server = try {
            ServerSocket(PORT, 16, InetAddress.getByName("127.0.0.1")).apply {
                reuseAddress = true
            }
        } catch (e: IOException) {
            Log.w(TAG, "无法监听 $PORT，容器媒体将无声: ${e.message}")
            return
        }
        Log.i(TAG, "音频桥已就绪 127.0.0.1:$PORT")
        server.use { srv ->
            while (true) {
                val client = try {
                    srv.accept()
                } catch (e: IOException) {
                    Log.w(TAG, "accept 结束: ${e.message}")
                    return
                }
                Thread({ handle(client) }, "abox-audio-client").apply {
                    isDaemon = true
                    start()
                }
            }
        }
    }

    private fun handle(socket: Socket) {
        socket.use { sock ->
            val input = sock.getInputStream()
            val header = ByteArray(12)
            if (!readFully(input, header)) return
            if (header[0] != 'A'.code.toByte() || header[1] != 'B'.code.toByte() ||
                header[2] != 'X'.code.toByte() || header[3] != 'A'.code.toByte()
            ) {
                Log.w(TAG, "收到未知音频协议头，忽略")
                return
            }
            val bb = ByteBuffer.wrap(header).order(ByteOrder.LITTLE_ENDIAN)
            bb.position(4)
            var rate = bb.int
            val channels = bb.short.toInt().coerceIn(1, 2)
            val bits = bb.short.toInt()
            if (bits != 16) {
                Log.w(TAG, "暂只支持 S16_LE，收到 bits=$bits")
                return
            }
            if (rate <= 0 || rate > 192000) rate = 48000
            val mask = if (channels == 1) AudioFormat.CHANNEL_OUT_MONO else AudioFormat.CHANNEL_OUT_STEREO
            val track = buildTrack(rate, mask) ?: return
            onPlaybackStarted(rate, channels)
            var total = 0L
            try {
                // 显式 0 dB：避免某些 ROM / 系统策略把新轨默认成静音
                track.setVolume(1.0f)
                track.play()
                val buf = ByteArray(8192 * channels)
                while (true) {
                    val n = input.read(buf)
                    if (n < 0) break
                    if (n == 0) continue
                    val written = writeAll(track, buf, n)
                    total += written
                }
            } catch (e: IOException) {
                // 容器侧播放结束或实例停止，正常收尾
            } catch (e: Exception) {
                Log.w(TAG, "音频播放异常: ${e.message}")
            } finally {
                Log.d(TAG, "连接结束 rate=$rate ch=$channels 写入 $total 字节，剩余活跃 ${activeClients.get()}")
                try { track.stop() } catch (_: Exception) { }
                try { track.release() } catch (_: Exception) { }
                onPlaybackEnded()
            }
        }
    }

    private fun onPlaybackStarted(rate: Int, channels: Int) {
        mainHandler.removeCallbacks(stopForegroundTask)
        val first = activeClients.incrementAndGet() == 1
        Log.i(TAG, "开始播放 rate=$rate ch=$channels 活跃=${activeClients.get()} 首个=$first")
        if (first) {
            appCtx?.let { ctx ->
                try {
                    AudioPlaybackService.start(ctx)
                } catch (e: Exception) {
                    Log.w(TAG, "启动音频前台服务失败（系统可能仍会静音播放）: ${e.message}")
                }
            }
            requestFocus()
        }
    }

    private fun onPlaybackEnded() {
        if (activeClients.decrementAndGet() <= 0) {
            activeClients.set(0)
            // 稍等片刻：播放器切歌/重开连接时避免前台服务与通知反复闪烁
            mainHandler.postDelayed(stopForegroundTask, 2500)
        }
    }

    private fun audioAttrs(): AudioAttributes = AudioAttributes.Builder()
        .setUsage(AudioAttributes.USAGE_MEDIA)
        .setContentType(AudioAttributes.CONTENT_TYPE_MUSIC)
        .build()

    private fun requestFocus() {
        val am = audioManager ?: return
        try {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                val req = AudioFocusRequest.Builder(AudioManager.AUDIOFOCUS_GAIN)
                    .setAudioAttributes(audioAttrs())
                    .setOnAudioFocusChangeListener { }
                    .build()
                focusRequest = req
                val res = am.requestAudioFocus(req)
                if (res != AudioManager.AUDIOFOCUS_REQUEST_GRANTED) {
                    Log.w(TAG, "音频焦点请求未获准: $res")
                }
            } else {
                @Suppress("DEPRECATION")
                am.requestAudioFocus(
                    { },
                    AudioManager.STREAM_MUSIC,
                    AudioManager.AUDIOFOCUS_GAIN,
                )
            }
        } catch (e: Exception) {
            Log.w(TAG, "音频焦点请求异常: ${e.message}")
        }
    }

    private fun abandonFocus() {
        val am = audioManager ?: return
        try {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                focusRequest?.let { am.abandonAudioFocusRequest(it) }
                focusRequest = null
            } else {
                @Suppress("DEPRECATION")
                am.abandonAudioFocus { }
            }
        } catch (_: Exception) { }
    }

    private fun buildTrack(rate: Int, mask: Int): AudioTrack? {
        val attrs = audioAttrs()
        val format = AudioFormat.Builder()
            .setEncoding(AudioFormat.ENCODING_PCM_16BIT)
            .setSampleRate(rate)
            .setChannelMask(mask)
            .build()
        return try {
            val min = AudioTrack.getMinBufferSize(rate, mask, AudioFormat.ENCODING_PCM_16BIT)
            val size = max(max(min, 4096), 8192)
            AudioTrack.Builder()
                .setAudioAttributes(attrs)
                .setAudioFormat(format)
                .setTransferMode(AudioTrack.MODE_STREAM)
                .setBufferSizeInBytes(size)
                .build()
        } catch (e: Exception) {
            Log.w(TAG, "创建 AudioTrack 失败 rate=$rate mask=$mask: ${e.message}")
            // 某些设备不支持非常规采样率（如 96000/192000），回退 48000 再试一次
            if (rate != 48000) {
                try {
                    val fbMask = AudioFormat.CHANNEL_OUT_STEREO
                    val size = max(AudioTrack.getMinBufferSize(48000, fbMask, AudioFormat.ENCODING_PCM_16BIT), 8192)
                    return AudioTrack.Builder()
                        .setAudioAttributes(attrs)
                        .setAudioFormat(AudioFormat.Builder()
                            .setEncoding(AudioFormat.ENCODING_PCM_16BIT)
                            .setSampleRate(48000)
                            .setChannelMask(fbMask)
                            .build())
                        .setTransferMode(AudioTrack.MODE_STREAM)
                        .setBufferSizeInBytes(size)
                        .build()
                } catch (e2: Exception) {
                    Log.w(TAG, "回退 48000 仍失败: ${e2.message}")
                }
            }
            null
        }
    }

    private fun readFully(input: InputStream, buf: ByteArray): Boolean {
        var off = 0
        while (off < buf.size) {
            val n = try {
                input.read(buf, off, buf.size - off)
            } catch (e: IOException) {
                return false
            }
            if (n < 0) return false
            off += n
        }
        return true
    }

    private fun writeAll(track: AudioTrack, buf: ByteArray, len: Int): Int {
        var off = 0
        while (off < len) {
            val n = track.write(buf, off, len - off)
            if (n <= 0) return off
            off += n
        }
        return off
    }
}
