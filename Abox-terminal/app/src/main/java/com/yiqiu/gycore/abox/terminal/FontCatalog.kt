package com.yiqiu.gycore.abox.terminal

/**
 * 内置的下载字体清单（终端要的是等宽字体，所以只收编程字体）。
 *
 * 每一项的链接都在本机实测过能拿到 200：Google Fonts 的 github 仓库经 jsDelivr 取，
 * GitHub release 资产（霞鹜文楷）经 gh 代理取。国内直连 `raw.githubusercontent.com`
 * 与 `github.com` 不稳，所以镜像排在前面、直连排最后兜底——和 [UpdateChecker] 同一套取舍。
 * 版本一钉死就用带 tag 的路径，否则上游改文件名后这里会静默 404。
 */
object FontCatalog {

    private const val GF = "google/fonts@main"
    private val JS = listOf(
        "https://cdn.jsdelivr.net/gh/$GF",
        "https://fastly.jsdelivr.net/gh/$GF",
        // 同一个 raw 源套两层代理：jsDelivr 被限流时还有路可走
        "https://gh-proxy.com/https://raw.githubusercontent.com/$GF",
        "https://ghfast.top/https://raw.githubusercontent.com/$GF",
    )

    private const val LXGW_TAG = "v1.530"
    private val LXGW = listOf(
        "https://gh-proxy.com/https://github.com/lxgw/LxgwWenKai/releases/download/$LXGW_TAG",
        "https://ghfast.top/https://github.com/lxgw/LxgwWenKai/releases/download/$LXGW_TAG",
        "https://github.com/lxgw/LxgwWenKai/releases/download/$LXGW_TAG",
    )

    data class Entry(
        val id: String,
        val label: String,
        /** 落到 Fonts 目录里的文件名。 */
        val fileName: String,
        val note: String,
        val approxBytes: Long,
        /** 只含中文的样张要靠它决定预览里放不放汉字。 */
        val cjk: Boolean = false,
        val mirrors: List<String>,
    )

    // 括号要转义：jsDelivr 对未编码的 [ ] 直接 404
    private const val V = "%5Bwght%5D"

    val ENTRIES = listOf(
        Entry(
            id = "jetbrains", label = "JetBrains Mono", fileName = "JetBrainsMono.ttf",
            note = "可变字重 · 不含 Nerd 图标", approxBytes = 183_000,
            mirrors = JS.map { "$it/ofl/jetbrainsmono/JetBrainsMono$V.ttf" },
        ),
        Entry(
            id = "firacode", label = "Fira Code", fileName = "FiraCode.ttf",
            note = "代码连字（=> != ..）", approxBytes = 254_000,
            mirrors = JS.map { "$it/ofl/firacode/FiraCode$V.ttf" },
        ),
        Entry(
            id = "sourcecodepro", label = "Source Code Pro", fileName = "SourceCodePro.ttf",
            note = "Adobe 出品 · 可变字重", approxBytes = 207_000,
            mirrors = JS.map { "$it/ofl/sourcecodepro/SourceCodePro$V.ttf" },
        ),
        Entry(
            id = "cascadia", label = "Cascadia Code", fileName = "CascadiaCode.ttf",
            note = "Windows Terminal 默认字体 · 带连字", approxBytes = 711_000,
            mirrors = JS.map { "$it/ofl/cascadiacode/CascadiaCode$V.ttf" },
        ),
        Entry(
            id = "ibmplex", label = "IBM Plex Mono", fileName = "IBMPlexMono-Regular.ttf",
            note = "静态字重 · 字形清晰", approxBytes = 132_000,
            mirrors = JS.map { "$it/ofl/ibmplexmono/IBMPlexMono-Regular.ttf" },
        ),
        Entry(
            id = "spacemono", label = "Space Mono", fileName = "SpaceMono-Regular.ttf",
            note = "复古打字机风格", approxBytes = 97_000,
            mirrors = JS.map { "$it/ofl/spacemono/SpaceMono-Regular.ttf" },
        ),
        Entry(
            id = "lxgwmono", label = "LXGW WenKai Mono", fileName = "LXGWWenKaiMono-Regular.ttf",
            note = "霞鹜文楷等宽 · 含中文，体积大", approxBytes = 25_957_300, cjk = true,
            mirrors = LXGW.map { "$it/LXGWWenKaiMono-Regular.ttf" },
        ),
    )

    fun find(id: String): Entry? = ENTRIES.firstOrNull { it.id == id }

    /** 清单里已经存在于用户字体目录的条目 id。 */
    fun installedIds(): Set<String> {
        if (!UserFonts.dir.isDirectory) return emptySet()
        val present = UserFonts.list().map { it.name.lowercase() }.toSet()
        return ENTRIES.filter { it.fileName.lowercase() in present }.map { it.id }.toSet()
    }

    fun fileFor(entry: Entry) = java.io.File(UserFonts.dir, entry.fileName)
}
