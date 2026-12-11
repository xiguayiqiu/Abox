package com.yiqiu.gycore.abox.vnc

import android.graphics.Bitmap
import android.util.Log
import java.io.BufferedInputStream
import java.io.DataInputStream
import java.io.DataOutputStream
import java.net.InetSocketAddress
import java.net.Socket
import java.nio.ByteBuffer
import java.nio.ByteOrder
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit

/**
 * 最小 VNC（RFB 3.8）客户端。
 *
 * 只实现自用场景需要的部分：安全类型 None（QEMU `-vnc` 默认无密码）、
 * Raw 编码与 DesktopSize 伪编码。连接对象只在 127.0.0.1 上用，宽带不是问题。
 *
 * 所有回调都发生在读线程（onFrame 是每帧一次），由界面自己 post 回主线程。
 */
class VncClient(
    private val host: String,
    private val port: Int,
    private val listener: Listener,
) {
    interface Listener {
        /** 握手完成或画面尺寸变化时回调（读线程）。 */
        fun onSize(width: Int, height: Int, name: String)

        /** 一帧解码完成；bitmap 会复用，界面只读。 */
        fun onFrame(bitmap: Bitmap)

        /** 连接断开/出错（读线程）；reason 为空表示正常关闭。 */
        fun onClosed(reason: String?)
    }

    @Volatile
    private var running = false
    @Volatile
    private var socket: Socket? = null
    @Volatile
    private var input: DataInputStream? = null
    // 读线程写、UI 线程读（key/pointer 在 UI 线程发）：必须 volatile，否则输入会被静默丢弃
    @Volatile
    private var output: DataOutputStream? = null
    private var thread: Thread? = null
    // 键鼠事件从 UI 线程产生，但 Android 禁止主线程写 socket：统一进队列，由写线程刷出去
    private val outbound = LinkedBlockingQueue<ByteArray>()
    private var writer: Thread? = null

    @Volatile
    private var width = 0
    @Volatile
    private var height = 0
    private var bitmap: Bitmap? = null
    private val outLock = Any()

    fun start() {
        if (thread != null) return
        running = true
        writer = Thread({ runWriter() }, "vnc-writer").apply { isDaemon = true; start() }
        thread = Thread({ runClient() }, "vnc-client").apply { isDaemon = true; start() }
    }

    fun stop() {
        running = false
        outbound.offer(ByteArray(0))
        runCatching { socket?.close() }
        thread?.join(500)
        writer?.join(500)
        thread = null
        writer = null
    }

    private fun runWriter() {
        while (running || outbound.isNotEmpty()) {
            val buf = outbound.poll(200, TimeUnit.MILLISECONDS) ?: continue
            if (buf.isEmpty()) continue
            val dout = output ?: continue
            runCatching {
                synchronized(outLock) {
                    dout.write(buf)
                    dout.flush()
                }
            }.onFailure { Log.w("abox-vnc", "write failed", it) }
        }
    }

    val isRunning: Boolean get() = running

    private fun runClient() {
        var reason: String? = null
        try {
            val s = Socket()
            s.connect(InetSocketAddress(host, port), 8000)
            s.tcpNoDelay = true
            s.keepAlive = true
            socket = s
            val din = DataInputStream(BufferedInputStream(s.getInputStream()))
            val dout = DataOutputStream(s.getOutputStream())
            input = din
            output = dout

            handshake(din, dout)
            while (running) {
                readMessage(din, dout)
            }
        } catch (e: Exception) {
            reason = e.message ?: e.javaClass.simpleName
        } finally {
            running = false
            runCatching { socket?.close() }
            Log.i("abox-vnc", "client loop ended: ${reason ?: "normal"}")
            listener.onClosed(reason)
        }
    }

    private fun handshake(din: DataInputStream, dout: DataOutputStream) {
        val version = ByteArray(12)
        din.readFully(version)
        val text = String(version).trim()
        if (!text.startsWith("RFB ")) throw IllegalStateException("不是 VNC 服务：$text")
        // 服务端最低版本可能是 3.3 / 3.7 / 3.8；统一按 3.8 回，QEMU 支持。
        dout.write("RFB 003.008\n".toByteArray())
        dout.flush()

        val count = din.readUnsignedByte()
        if (count == 0) {
            throw IllegalStateException("VNC 拒绝连接：" + readReason(din))
        }
        val types = ByteArray(count)
        din.readFully(types)
        if (types.none { it.toInt() == 1 }) {
            throw IllegalStateException("VNC 需要密码，abox 的 VNC 默认不开密码")
        }
        dout.writeByte(1) // None
        dout.flush()

        val result = din.readInt()
        if (result != 0) throw IllegalStateException("VNC 安全握手失败：" + readReason(din))

        dout.writeByte(1) // ClientInit: shared
        dout.flush()

        width = din.readUnsignedShort()
        height = din.readUnsignedShort()
        val pixfmt = ByteArray(16)
        din.readFully(pixfmt)
        val nameLen = din.readInt()
        val name = if (nameLen in 0..4096) {
            val buf = ByteArray(nameLen)
            din.readFully(buf)
            String(buf, Charsets.UTF_8)
        } else {
            ""
        }
        if (width <= 0 || height <= 0) throw IllegalStateException("VNC 画面尺寸异常：${width}x$height")
        // 首帧通常是直接一块 Raw 矩形，不会先发 DesktopSize：这里就要把画布建好
        bitmap = Bitmap.createBitmap(width, height, Bitmap.Config.ARGB_8888)

        setPixelFormat(dout)
        setEncodings(dout)
        listener.onSize(width, height, name)
        requestUpdate(dout, incremental = false)
    }

    private fun readReason(din: DataInputStream): String = runCatching {
        val len = din.readInt()
        if (len !in 0..4096) return@runCatching "未知原因"
        val buf = ByteArray(len)
        din.readFully(buf)
        String(buf, Charsets.UTF_8)
    }.getOrDefault("未知原因")

    /** 统一要求 32bpp RGB888：字节流是 B,G,R,X（小端存 R<<16|G<<8|B）。 */
    private fun setPixelFormat(dout: DataOutputStream) {
        synchronized(outLock) {
            dout.writeByte(0)
            dout.writeByte(0); dout.writeByte(0); dout.writeByte(0) // padding
            dout.writeByte(32) // bits-per-pixel
            dout.writeByte(24) // depth
            dout.writeByte(0)  // little-endian
            dout.writeByte(1)  // true-colour
            dout.writeShort(255); dout.writeShort(255); dout.writeShort(255)
            dout.writeByte(16); dout.writeByte(8); dout.writeByte(0) // shifts
            dout.writeByte(0); dout.writeByte(0); dout.writeByte(0) // padding
            dout.flush()
        }
    }

    private fun setEncodings(dout: DataOutputStream) {
        synchronized(outLock) {
            dout.writeByte(2)
            dout.writeByte(0)
            dout.writeShort(2)
            dout.writeInt(0)      // Raw
            dout.writeInt(-223)   // DesktopSize
            dout.flush()
        }
    }

    private fun requestUpdate(dout: DataOutputStream, incremental: Boolean) {
        synchronized(outLock) {
            dout.writeByte(3)
            dout.writeByte(if (incremental) 1 else 0)
            dout.writeShort(0); dout.writeShort(0)
            dout.writeShort(width); dout.writeShort(height)
            dout.flush()
        }
    }

    private fun readMessage(din: DataInputStream, dout: DataOutputStream) {
        when (val type = din.readUnsignedByte()) {
            0 -> {
                din.readUnsignedByte() // padding
                val rects = din.readUnsignedShort()
                var dirty = false
                repeat(rects) {
                    val x = din.readUnsignedShort()
                    val y = din.readUnsignedShort()
                    val w = din.readUnsignedShort()
                    val h = din.readUnsignedShort()
                    when (val enc = din.readInt()) {
                        0 -> { // Raw
                            if (w > 0 && h > 0) {
                                val pixels = IntArray(w * h)
                                val bytes = ByteArray(w * h * 4)
                                din.readFully(bytes)
                                // 服务器给的是 B,G,R,X 小端；按 32 位整块取再换 R/B，
                                // 比逐字节索引快，画面变化大时不容易把读线程拖住。
                                val src = ByteBuffer.wrap(bytes).order(ByteOrder.LITTLE_ENDIAN).asIntBuffer()
                                for (i in pixels.indices) {
                                    val v = src.get()
                                    pixels[i] = (v and 0x00ff00) or
                                        ((v and 0xff) shl 16) or
                                        ((v ushr 16) and 0xff) or
                                        -0x1000000
                                }
                                val bmp = bitmap
                                if (bmp != null && bmp.width == width && bmp.height == height) {
                                    bmp.setPixels(pixels, 0, w, x, y, w, h)
                                    dirty = true
                                }
                            }
                        }
                        -223 -> { // DesktopSize
                            if (w > 0 && h > 0 && (w != width || h != height)) {
                                width = w
                                height = h
                                bitmap = Bitmap.createBitmap(width, height, Bitmap.Config.ARGB_8888)
                                listener.onSize(width, height, "")
                                dirty = true
                            }
                        }
                        else -> throw IllegalStateException("不支持的 VNC 编码 $enc")
                    }
                }
                bitmap?.let { if (dirty) listener.onFrame(it) }
                requestUpdate(dout, incremental = true)
            }
            1 -> { // SetColourMapEntries
                din.readUnsignedByte()
                val count = din.readUnsignedShort()
                repeat(count) { din.readUnsignedShort(); din.readUnsignedShort(); din.readUnsignedShort(); din.readUnsignedShort() }
            }
            2 -> Unit // Bell
            3 -> { // ServerCutText
                din.readUnsignedByte(); din.readUnsignedByte(); din.readUnsignedByte()
                val len = din.readInt()
                if (len in 0..(1 shl 20)) din.skipBytes(len)
            }
            else -> throw IllegalStateException("未知的 VNC 消息类型 $type")
        }
    }

    // ---- 输入 ----------------------------------------------------------------

    fun pointer(x: Int, y: Int, buttonMask: Int) {
        val px = x.coerceIn(0, (width - 1).coerceAtLeast(0))
        val py = y.coerceIn(0, (height - 1).coerceAtLeast(0))
        outbound.offer(
            byteArrayOf(
                5, buttonMask.toByte(),
                (px shr 8).toByte(), px.toByte(),
                (py shr 8).toByte(), py.toByte(),
            ),
        )
    }

    fun key(keysym: Int, down: Boolean) {
        outbound.offer(
            byteArrayOf(
                4, if (down) 1 else 0, 0, 0,
                (keysym shr 24).toByte(), (keysym shr 16).toByte(),
                (keysym shr 8).toByte(), keysym.toByte(),
            ),
        )
    }
}
