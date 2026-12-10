package com.yiqiu.gycore.abox.core

/**
 * 版本号解析与比较，口径与 Go 侧一致。
 *
 * 版本分两层：**具体版本号**（abox 二进制永远只带这个，如 `v0.3.1`）与
 * **App 修订号 `+pN`**（只有 App 自己的改动才 +1，如 `0.3+p1`）。
 * 检查 abox 是否过旧、安装的与内置的是否同版本，都只比数字部分，`+pN` 不参与；
 * 只有 App 自更新（release tag 对 APK 的 versionName）才需要比 `+pN`。
 *
 * 必须从整行里抠出版本号：`abox version v0.2-beta (2026-12-07T08:42:54Z)` 直接拿去比，
 * 时间戳里的 2026 会被当成补丁号，界面就永远显示「已是最新」。
 */
object Versions {
    private val versionRe = Regex("""v?\d+(?:\.\d+)*(?:-[0-9A-Za-z.\-]+)?""")
    private val appRevRe = Regex("""\+p(\d+)""", RegexOption.IGNORE_CASE)
    private val digits = Regex("""\d+""")

    /** 识别不了就原样返回，界面至少还有内容可显示。 */
    fun parse(line: String): String = versionRe.find(line)?.value ?: line.trim()

    /** 具体版本号：去掉 `+pN` 这类 App 修订后缀，再抠出版本号。 */
    fun base(v: String): String = parse(v.substringBefore('+'))

    private fun parts(v: String): IntArray {
        val nums = digits.findAll(v.trim().removePrefix("v")).map { it.value.toInt() }.toList()
        return IntArray(3) { if (it < nums.size) nums[it] else 0 }
    }

    /** 比具体版本号；`+pN` 不参与，`0.3` 与 `0.3+p1` 在 abox 检查里是同一版。 */
    fun cmp(a: String, b: String): Int {
        val pa = parts(base(a))
        val pb = parts(base(b))
        for (i in 0 until 3) {
            if (pa[i] != pb[i]) return pa[i] - pb[i]
        }
        // 预发布（带 -beta 之类）排在同号正式版之前。
        val ba = base(a)
        val bb = base(b)
        val preA = ba.contains('-')
        val preB = bb.contains('-')
        return when {
            preA && !preB -> -1
            !preA && preB -> 1
            else -> 0
        }
    }

    private fun appRev(v: String): Int =
        appRevRe.find(v)?.groupValues?.getOrNull(1)?.toIntOrNull() ?: 0

    /**
     * App 自更新比较：先比具体版本号，相同再比 `+pN`。
     *
     * 同一个 abox 版本只改 App 时，只有 `+pN` 在涨（`0.3+p1` → `0.3+p2`），
     * 这里必须认出它是新版本。
     */
    fun newer(candidate: String, current: String): Boolean {
        val c = cmp(candidate, current)
        if (c != 0) return c > 0
        return appRev(candidate) > appRev(current)
    }
}
