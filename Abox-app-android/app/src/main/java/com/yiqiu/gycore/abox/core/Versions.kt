package com.yiqiu.gycore.abox.core

/**
 * 版本号解析与比较，口径与 Go 侧一致。
 *
 * 必须从整行里抠出版本号：`abox version v0.2-beta (2026-12-07T08:42:54Z)` 直接拿去比，
 * 时间戳里的 2026 会被当成补丁号，界面就永远显示「已是最新」。
 */
object Versions {
    private val versionRe = Regex("""v?\d+(?:\.\d+)*(?:-[0-9A-Za-z.\-]+)?""")
    private val digits = Regex("""\d+""")

    /** 识别不了就原样返回，界面至少还有内容可显示。 */
    fun parse(line: String): String = versionRe.find(line)?.value ?: line.trim()

    private fun parts(v: String): IntArray {
        val nums = digits.findAll(v.trim().removePrefix("v")).map { it.value.toInt() }.toList()
        return IntArray(3) { if (it < nums.size) nums[it] else 0 }
    }

    fun cmp(a: String, b: String): Int {
        val pa = parts(a)
        val pb = parts(b)
        for (i in 0 until 3) {
            if (pa[i] != pb[i]) return pa[i] - pb[i]
        }
        // 预发布（带 -beta 之类）排在同号正式版之前。
        val preA = a.contains('-')
        val preB = b.contains('-')
        return when {
            preA && !preB -> -1
            !preA && preB -> 1
            else -> 0
        }
    }

    fun newer(candidate: String, current: String): Boolean = cmp(candidate, current) > 0
}
