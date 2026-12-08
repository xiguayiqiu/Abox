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
