package com.yiqiu.gycore.abox.core

import java.net.Inet4Address
import java.net.NetworkInterface
import java.util.Collections

/**
 * 局域网地址。
 *
 * 为什么界面要显示它：容器与 Android 是**同一个 network namespace**（`--net` 共享网络栈），
 * 所以容器里 `bind 0.0.0.0:8000` 的服务就挂在这个地址上被访问。卡片上只写 `:8000`
 * 等于只说了一半——端口有了，往哪儿连没说。
 *
 * 直接枚举网卡，不要任何权限：wlan0 在不在、拿到的是不是站点内地址，本来就是应用能看到的
 * 事实；为一个 IP 去要 ACCESS_NETWORK_STATE 或定位权限不合理。
 */
object LanAddress {

    /** 优先起来的 wlan0；没有它（USB 网卡、以太网机型、AP 模式）再退到任何站点内 IPv4。 */
    fun get(): String {
        val nets = runCatching {
            Collections.list(NetworkInterface.getNetworkInterfaces())
        }.getOrNull() ?: return ""

        data class Iface(val name: String, val addr: String, val up: Boolean)

        val withAddr = nets.mapNotNull { n ->
            val addr = Collections.list(n.inetAddresses)
                .filterIsInstance<Inet4Address>()
                .firstOrNull { !it.isLoopbackAddress && it.isSiteLocalAddress }
                ?.hostAddress.orEmpty()
            if (addr.isEmpty()) null else Iface(n.name, addr, n.isUp)
        }
        if (withAddr.isEmpty()) return ""
        // 起来的接口优先：双 Wi-Fi / AP 模式机型上会有好几个 wlan，挑真在用的那个
        val ranked = withAddr.sortedByDescending { it.up }
        return ranked.firstOrNull { it.name == "wlan0" }?.addr
            ?: ranked.firstOrNull { it.name.startsWith("wlan") }?.addr
            ?: ranked.first().addr
    }
}
