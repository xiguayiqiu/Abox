package com.yiqiu.gycore.abox

import com.yiqiu.gycore.abox.abox.AboxCli
import com.yiqiu.gycore.abox.core.Versions
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * 纯逻辑的回归测试：这几条都是踩过坑的地方，重写时最容易悄悄改掉。
 */
class CoreLogicTest {

    @Test
    fun `version 从整行输出里抠出版本号而不是时间戳`() {
        // 旧版把 `vabox version v0.2-beta (2026-12-07T08:42:54Z)` 整行当版本号，
        // 时间戳里的 2026 参与比较，界面永远显示「已最新」。
        assertEquals("v0.2-beta", Versions.parse("v0.2-beta (2026-12-07T08:42:54Z)"))
        assertEquals("0.2.1", Versions.parse("abox version 0.2.1"))
        assertEquals("识别不了就原样返回", Versions.parse("识别不了就原样返回"))
    }

    @Test
    fun `预发布版本排在同号正式版之前`() {
        assertTrue(Versions.cmp("v0.2.1", "v0.2-beta") > 0)
        assertTrue(Versions.newer("v0.2.1", "v0.2"))
        assertFalse(Versions.newer("v0.2", "v0.2.1"))
        assertEquals(0, Versions.cmp("v0.2.1", "0.2.1"))
    }

    @Test
    fun `加 p 后缀只属于 App 不参与 abox 版本比较`() {
        // 二进制永远是不带 +pN 的具体版本；App 修订号不能把 0.3+p1 变成 0.3.1。
        assertEquals("0.3", Versions.base("0.3+p1"))
        assertEquals(0, Versions.cmp("v0.3", "0.3+p1"))
        assertEquals(0, Versions.cmp("v0.3+p1", "0.3+p3"))
        // App 自更新则相反：同基础版本，p 号大的才是新版。
        assertTrue(Versions.newer("v0.3+p2", "0.3+p1"))
        assertFalse(Versions.newer("v0.3", "0.3+p1"))
        assertTrue(Versions.newer("v0.3.1+p1", "0.3+p9"))
    }

    @Test
    fun `批量 su 输出的三段切分`() {
        val out = "@@VER@@\nv0.2.1\n@@CHK@@\n{\"runnable\":true}\n@@PS@@\n[{\"name\":\"a\"}]"
        val (ver, chk, ps) = AboxCli.splitMarks(out)
        assertEquals("v0.2.1", ver)
        assertEquals("{\"runnable\":true}", chk)
        assertEquals("[{\"name\":\"a\"}]", ps)
    }

    @Test
    fun `别名规则挡住路径穿越`() {
        // 解包目标由别名拼出来：放过 ../ 就是往 Roofs 外面写。
        assertTrue(AboxCli.validAliasName("alpine"))
        assertTrue(AboxCli.validAliasName("a.b_c-1"))
        assertFalse(AboxCli.validAliasName("../evil"))
        assertFalse(AboxCli.validAliasName("a/b"))
        assertFalse(AboxCli.validAliasName(""))
        assertFalse(AboxCli.validAliasName("带中文"))
    }

    @Test
    fun `压缩包识别与 abox 的口径一致`() {
        assertTrue(AboxCli.isArchivePath("/x/alpine.tar.gz"))
        assertTrue(AboxCli.isArchivePath("/x/SLES-16.0-ARCHIVE.tar.xz"))
        assertFalse(AboxCli.isArchivePath("/x/rootfs"))
        assertFalse(AboxCli.isArchivePath("/x/disk.ext4"))
    }

    @Test
    fun `shell 单引号包裹不吞掉命令替换`() {
        val q = com.yiqiu.gycore.abox.core.Paths.quote("echo \$(id -u)")
        assertEquals("'echo \$(id -u)'", q)
        // 内嵌单引号必须闭合再转义，否则拼进 su -c 会截断
        assertEquals("'it'\\''s'", com.yiqiu.gycore.abox.core.Paths.quote("it's"))
    }
}

/**
 * LanAddress 只跑在真机上才有意义，这里能钉住的是它的输出形状：
 * 要么空（没连 Wi-Fi、或枚举被拒），要么一个点分四段 IPv4——绝不能是 IPv6、
 * 也不能是 127.x，否则卡片上「局域网 192.168.x.x:8000」就变成误导。
 */
class LanAddressTest {
    @Test
    fun shapeIsUsable() {
        val v = com.yiqiu.gycore.abox.core.LanAddress.get()
        if (v.isEmpty()) return
        val parts = v.split(".")
        assertEquals("点分四段: $v", 4, parts.size)
        parts.forEach { assertTrue("每段是数字: $v", it.toIntOrNull() != null) }
        assertFalse("不该是回环: $v", v.startsWith("127."))
        val first = parts[0].toInt()
        assertTrue(
            "该是站点内地址（10/8、172.16/12、192.168/16）: $v",
            first == 10 || (first == 172 && parts[1].toInt() in 16..31) || (first == 192 && parts[1].toInt() == 168),
        )
    }
}

/**
 * /proc/net 解析的样本是从真机容器里 cat 回来的原文（Alpine，共享 Android 的 netns）。
 *
 * 挑这些行是因为它们各自会咬人一口：
 * · tcp6 全零地址 = 绑在 :: 上，局域网可达；
 * · tcp6 里 FFFF0000 + 小端 IPv4 = v4-mapped，端口照样在冒号后面；
 * · uid 不是容器账号的行必须被丢掉——共享 netns 下这张表是整机的，
 *   不按 uid 过滤就会把 Android 自己的监听当成容器的服务。
 */
class ProcNetTest {
    private val sample = """
        # me 0
        # tcp
        # tcp6
           0: 00000000000000000000000000000000:4DEF 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000 10197        0 225554 1 0000000000000000 100 0 0 10 0
           1: 00000000000000000000000000000000:1F40 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000 0        0 2396282 1 0000000000000000 37 4 28 10 1400
           2: 0000000000000000FFFF00000100007F:0016 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000 0        0 1 1 0000000000000000 100 0 0 10 0
        # udp
          445: 00000000:AB61 00000000:0000 87 00000000:00000000 00:00000000 00000000  1001        0 34977 2 0000000000000000 0
          446: 00000000:1F40 00000000:0000 07 00000000:00000000 00:00000000 00000000  0        0 34978 2 0000000000000000 0
          447: 0100007F:0044 00000000:0000 01 00000000:00000000 00:00000000 00000000  0        0 34979 2 0000000000000000 0
    """.trimIndent()

    @Test
    fun `只留容器自己的监听并按端口排序`() {
        val got = com.yiqiu.gycore.abox.core.ProcNet.parse(sample)
        // 10197 / 1001 那两条属于 Android，必须被 uid 过滤掉；01 状态的 ESTABLISHED 也不算监听
        assertEquals(listOf("tcp:22", "tcp:8000", "udp:8000"), got.map { "${it.proto}:${it.port}" })
        // tcp:8000 那条来自 tcp6 的全零地址（双栈 socket 同时收 IPv4），所以是 :: 而不是 0.0.0.0
        assertEquals(listOf("::ffff:127.0.0.1", "::", "0.0.0.0"), got.map { it.bind })
        assertEquals(listOf(false, true, true), got.map { it.lanReachable })
    }

    /** ss 输出样例：sshd 与 apache2 属于容器（root），netmgrd/putmethod 是 Android 的。 */
    private val ssSample = """
        # ss me 0
        Netid  State      Recv-Q Send-Q Local Address:Port               Peer Address:Port             Process
        tcp    LISTEN     0      128    0.0.0.0:22                  0.0.0.0:*                   users:(("sshd",pid=6235,fd=6))
        tcp    LISTEN     0      511    *:80                       *:*                       users:(("apache2",pid=6239,fd=4),("apache2",pid=6233,fd=4))
        tcp    LISTEN     0      128    [::]:22                    [::]:*                    users:(("sshd",pid=6235,fd=7))
        udp    UNCONN     0      0      0.0.0.0:40983              0.0.0.0:*                 users:(("netmgrd",pid=1883,fd=156))
        udp    UNCONN     0      0      0.0.0.0:1275               0.0.0.0:*                 users:(("putmethod.sogou",pid=4999,fd=325))
        # uid
        1883 1001    1001    1001    1001
        4999 10178   10178   10178   10178
        6235 0  0  0  0
        6233 0  0  0  0
        6239 33 33   33      33
    """.trimIndent()

    @Test
    fun `ss 输出按 uid 只留容器监听并带回进程名`() {
        val got = com.yiqiu.gycore.abox.core.ProcNet.parseSs(ssSample)
        // netmgrd(1001) / putmethod(10178) 是 Android 的，被过滤；apache2 三个 pid 里 6233 是 root
        assertEquals(listOf("tcp:22", "tcp:22", "tcp:80"), got.map { "${it.proto}:${it.port}" })
        assertEquals(listOf("sshd", "sshd", "apache2"), got.map { it.process })
        assertEquals(listOf("0.0.0.0", "::", "0.0.0.0"), got.map { it.bind })
        assertEquals(listOf(true, true, true), got.map { it.lanReachable })
    }

    @Test
    fun `parseAny 按首行标记分派到 ss 或 procnet`() {
        val viaSs = com.yiqiu.gycore.abox.core.ProcNet.parseAny(ssSample)
        assertEquals(listOf("tcp:22", "tcp:22", "tcp:80"), viaSs.map { "${it.proto}:${it.port}" })
        val viaProc = com.yiqiu.gycore.abox.core.ProcNet.parseAny(sample)
        assertEquals(listOf("tcp:22", "tcp:8000", "udp:8000"), viaProc.map { "${it.proto}:${it.port}" })
    }

    @Test
    fun `uid 段用 tab 分隔也能识别容器监听`() {
        // 真机里 sed 输出的 Uid 行是 "0\t0\t0\t0"（制表符），不是空格
        val tabSample = """
            # ss me 0
            Netid  State  Recv-Q Send-Q Local Address:Port  Peer Address:Port  Process
            tcp    LISTEN 0  128  0.0.0.0:22  0.0.0.0:*  users:(("sshd",pid=777,fd=6))
            tcp    LISTEN 0  128  0.0.0.0:8080  0.0.0.0:*  users:(("netmgrd",pid=1883,fd=6))
            # uid
            777 0	0	0	0
            1883 1001	1001	1001	1001
        """.trimIndent()
        val got = com.yiqiu.gycore.abox.core.ProcNet.parseSs(tabSample)
        assertEquals(listOf("tcp:22"), got.map { "${it.proto}:${it.port}" })
        assertEquals(listOf("sshd"), got.map { it.process })
    }

    @Test
    fun `v6 全零地址算局域网可达`() {
        val one = com.yiqiu.gycore.abox.core.ProcNet.parse(
            "# me 0\n# tcp6\n   0: " + "0".repeat(32) + ":1F90 00000000000000000000000000000000:0000 0A 0 0 0 0 0 1 1 0\n"
        )
        assertEquals(1, one.size)
        assertEquals("::", one[0].bind)
        assertTrue(one[0].lanReachable)
        assertEquals(8080, one[0].port)   // 0x1F90
    }

    @Test
    fun `坏行与端口为零的行直接丢掉`() {
        val junk = "# me 0\n# tcp\n   x: not-an-address 0000 0A 0 0 0 0 0 0 0\n   1: 00000000:0000 00000000:0000 0A 0 0 0 0 0 0 0\n"
        assertTrue(com.yiqiu.gycore.abox.core.ProcNet.parse(junk).isEmpty())
    }
}

/**
 * 共享目录表单的规范化与校验。
 *
 * 这些规则错在界面上表现为「加了却没挂上」，是最难查的一类，所以抽成纯函数测掉。
 */
class SharePathTest {
    private val root = com.yiqiu.gycore.abox.core.Paths.SHARABLE_ROOT

    @Test
    fun `sdcard 软链接归一化成同一个根`() {
        val norm = com.yiqiu.gycore.abox.core.SharePath
        assertEquals("$root/Download", norm.normalize("/sdcard/Download"))
        assertEquals("$root/Download", norm.normalize("/sdcard/Download/"))
        assertEquals("$root/a/b", norm.normalize("  /sdcard/a/b  "))
        // 同一个目录的两种写法必须落成同一个串，否则能加两遍
        assertEquals(norm.normalize("/sdcard/Download"), norm.normalize("$root/Download"))
    }

    @Test
    fun `宿主与容器路径的写法`() {
        val norm = com.yiqiu.gycore.abox.core.SharePath
        assertEquals("$root/Download:/mnt/dl", norm.normalize("/sdcard/Download:/mnt/dl"))
        // 容器内路径和宿主一样时不必重复写出来
        assertEquals("$root/Download", norm.normalize("$root/Download:$root/Download"))
        assertEquals("", norm.normalize(""))
        assertEquals("", norm.normalize(":"))
    }

    @Test
    fun `只收可共享根下面的目录`() {
        val check = com.yiqiu.gycore.abox.core.SharePath::check
        val noAccess = false
        assertEquals(
            com.yiqiu.gycore.abox.core.SharePath.Reason.BAD_HOST,
            check("/data/local/tmp/x", emptyList(), noAccess),
        )
        // 整个根本身不共享：那是把全部内部存储递进容器，理由要单独说清楚
        assertEquals(
            com.yiqiu.gycore.abox.core.SharePath.Reason.ROOT_ITSELF,
            check(root, emptyList(), noAccess),
        )
        assertEquals(
            com.yiqiu.gycore.abox.core.SharePath.Reason.ROOT_ITSELF,
            check("$root/", emptyList(), noAccess),
        )
        assertEquals(
            com.yiqiu.gycore.abox.core.SharePath.Reason.BAD_GUEST,
            check("$root/Download:relative", emptyList(), noAccess),
        )
        assertEquals(
            com.yiqiu.gycore.abox.core.SharePath.Reason.DUPLICATE,
            check("$root/Download", listOf("$root/Download"), noAccess),
        )
        // 没给「所有文件访问」时 /storage 会被读成空的而不是报错，这时不判存在性
        assertEquals(
            com.yiqiu.gycore.abox.core.SharePath.Reason.OK,
            check("$root/Download", emptyList(), noAccess),
        )
        assertEquals(
            com.yiqiu.gycore.abox.core.SharePath.Reason.NO_DIR,
            check("$root/不存在-的目录", emptyList(), true),
        )
    }
}

/**
 * 容器内落点的默认值：选中的目录内容直接出现在 /storage 下。
 *
 * 第一条占 /storage，第二条自动挪到 /storage/<目录名>——同一个 guest 挂两个目录时
 * 后一条会盖掉前一条，那种「加了却没生效」最难查，所以宁可换个落点也不让它重。
 */
class ShareGuestTest {
    private val sp = com.yiqiu.gycore.abox.core.SharePath
    private val root = com.yiqiu.gycore.abox.core.Paths.SHARABLE_ROOT

    @Test
    fun `第一条落在 storage 上`() {
        val (spec, reason) = sp.make("/sdcard/Download", emptyList(), false)
        assertEquals(com.yiqiu.gycore.abox.core.SharePath.Reason.OK, reason)
        assertEquals("$root/Download:/storage", spec)
    }

    @Test
    fun `第二条自动换落点`() {
        val first = "$root/Abox:/storage"
        val (spec, reason) = sp.make("/sdcard/Download", listOf(first), false)
        assertEquals(com.yiqiu.gycore.abox.core.SharePath.Reason.OK, reason)
        assertEquals("$root/Download:/storage/Download", spec)
    }

    @Test
    fun `显式写出来的容器路径照用户的来`() {
        val (spec, reason) = sp.make("$root/Download:/mnt/dl", emptyList(), false)
        assertEquals(com.yiqiu.gycore.abox.core.SharePath.Reason.OK, reason)
        assertEquals("$root/Download:/mnt/dl", spec)
    }

    @Test
    fun `同一个落点被占了要明说`() {
        val taken = sp.make("$root/Abox:/storage", listOf("$root/Download:/storage"), false)
        assertEquals(com.yiqiu.gycore.abox.core.SharePath.Reason.GUEST_TAKEN, taken.second)
    }

    @Test
    fun `根目录本身仍然被拒`() {
        assertEquals(
            com.yiqiu.gycore.abox.core.SharePath.Reason.ROOT_ITSELF,
            sp.make(root, emptyList(), false).second,
        )
        assertEquals(
            com.yiqiu.gycore.abox.core.SharePath.Reason.BAD_HOST,
            sp.make("/data/local/tmp/x", emptyList(), false).second,
        )
    }
}
