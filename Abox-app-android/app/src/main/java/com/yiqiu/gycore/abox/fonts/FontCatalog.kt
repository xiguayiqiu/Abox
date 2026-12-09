package com.yiqiu.gycore.abox.fonts

import com.yiqiu.gycore.abox.terminal.UserFonts
import java.io.File

/**
 * 内置的下载字体清单（终端要的是等宽字体，所以只收编程字体）。
 *
 * 每一项的链接与体积都在本机实测过：Google Fonts 的 github 仓库经 jsDelivr 取，
 * GitHub release 资产（霞鹜文楷）经 gh 代理取。国内直连 `raw.githubusercontent.com`
 * 与 `github.com` 不稳，所以镜像排在前面、直连最后兜底——和
 * [com.yiqiu.gycore.abox.update.AppUpdater] 抓 release 资产时那份代理清单是同一个取舍。
 * 文件名一律按 `api.github.com/repos/google/fonts/contents/<目录>` 核对过真实名，
 * 双轴可变字体是 `[wdth,wght]` 而不是 `[wght]`，猜错就是 404。
 *
 * 界面上只列名字与体积，不放风格描述：字体长什么样看一眼样张就知道，文字评价既占行
 * 又主观（「复古」「清晰」这类词谁都写过）。
 *
 * **为什么没有更纱黑体 / Iosevka / Hack / Maple Mono**：这四个只发 zip 或 7z 压缩包
 * （be5invis/Sarasa-Gothic、be5invis/Iosevka、source-foundry/Hack、subframe7536/maple-font
 * 的 release 资产实测全是归档，Maple 的 CN 版压缩包 130MB+），手机侧解不了包，
 * 单文件直链不存在。要收它们只能整一个解包器，不在这页的范围里。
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

    private const val LXGW_BASE = "https://github.com/lxgw/LxgwWenKai/releases/download/v1.530"
    private val LXGW = listOf(
        "https://gh-proxy.com/$LXGW_BASE",
        "https://ghfast.top/$LXGW_BASE",
        LXGW_BASE,
    )

    data class Entry(
        val id: String,
        val label: String,
        /** 落到 Fonts 目录里的文件名。 */
        val fileName: String,
        /** 实测 Content-Length，用来在总长拿不到时兜进度分母。 */
        val approxBytes: Long,
        /** 样张里要不要放中文：只含拉丁的字体画中文只会拿到系统后备字形，摆着是误导。 */
        val cjk: Boolean = false,
        val mirrors: List<String>,
    )

    // 括号要转义：jsDelivr 对未编码的 [ ] 直接 404
    private const val W = "%5Bwght%5D"
    private const val WD = "%5Bwdth,wght%5D"

    private fun g(path: String): List<String> = JS.map { "$it/$path" }

    /** 常用与带连字的排在前面，中文那款体积大放最后。 */
    val ENTRIES = listOf(
        Entry(
            id = "jetbrains", label = "JetBrains Mono", fileName = "JetBrainsMono.ttf",
            approxBytes = 187_208, mirrors = g("ofl/jetbrainsmono/JetBrainsMono$W.ttf"),
        ),
        Entry(
            id = "firacode", label = "Fira Code", fileName = "FiraCode.ttf",
            approxBytes = 260_364, mirrors = g("ofl/firacode/FiraCode$W.ttf"),
        ),
        Entry(
            id = "cascadia", label = "Cascadia Code", fileName = "CascadiaCode.ttf",
            approxBytes = 727_940, mirrors = g("ofl/cascadiacode/CascadiaCode$W.ttf"),
        ),
        Entry(
            id = "cascadiamono", label = "Cascadia Mono", fileName = "CascadiaMono.ttf",
            approxBytes = 704_344, mirrors = g("ofl/cascadiamono/CascadiaMono$W.ttf"),
        ),
        Entry(
            id = "sourcecodepro", label = "Source Code Pro", fileName = "SourceCodePro.ttf",
            approxBytes = 212_340, mirrors = g("ofl/sourcecodepro/SourceCodePro$W.ttf"),
        ),
        Entry(
            id = "ibmplex", label = "IBM Plex Mono", fileName = "IBMPlexMono-Regular.ttf",
            approxBytes = 135_580, mirrors = g("ofl/ibmplexmono/IBMPlexMono-Regular.ttf"),
        ),
        Entry(
            id = "firamono", label = "Fira Mono", fileName = "FiraMono.ttf",
            approxBytes = 174_596, mirrors = g("ofl/firamono/FiraMono-Regular.ttf"),
        ),
        Entry(
            id = "robotomono", label = "Roboto Mono", fileName = "RobotoMono.ttf",
            approxBytes = 183_700, mirrors = g("ofl/robotomono/RobotoMono$W.ttf"),
        ),
        Entry(
            id = "geist", label = "Geist Mono", fileName = "GeistMono.ttf",
            approxBytes = 171_948, mirrors = g("ofl/geistmono/GeistMono$W.ttf"),
        ),
        Entry(
            id = "victormono", label = "Victor Mono", fileName = "VictorMono.ttf",
            approxBytes = 194_312, mirrors = g("ofl/victormono/VictorMono$W.ttf"),
        ),
        Entry(
            id = "redhatmono", label = "Red Hat Mono", fileName = "RedHatMono.ttf",
            approxBytes = 68_356, mirrors = g("ofl/redhatmono/RedHatMono$W.ttf"),
        ),
        Entry(
            id = "splinesansmono", label = "Spline Sans Mono", fileName = "SplineSansMono.ttf",
            approxBytes = 118_744, mirrors = g("ofl/splinesansmono/SplineSansMono$W.ttf"),
        ),
        Entry(
            id = "chivomono", label = "Chivo Mono", fileName = "ChivoMono.ttf",
            approxBytes = 123_880, mirrors = g("ofl/chivomono/ChivoMono$W.ttf"),
        ),
        Entry(
            id = "fragmentmono", label = "Fragment Mono", fileName = "FragmentMono.ttf",
            approxBytes = 125_368, mirrors = g("ofl/fragmentmono/FragmentMono-Regular.ttf"),
        ),
        Entry(
            id = "inconsolata", label = "Inconsolata", fileName = "Inconsolata.ttf",
            approxBytes = 347_180, mirrors = g("ofl/inconsolata/Inconsolata$WD.ttf"),
        ),
        Entry(
            id = "martianmono", label = "Martian Mono", fileName = "MartianMono.ttf",
            approxBytes = 148_460, mirrors = g("ofl/martianmono/MartianMono$WD.ttf"),
        ),
        Entry(
            id = "notosansmono", label = "Noto Sans Mono", fileName = "NotoSansMono.ttf",
            approxBytes = 1_708_408, mirrors = g("ofl/notosansmono/NotoSansMono$WD.ttf"),
        ),
        Entry(
            id = "anonymouspro", label = "Anonymous Pro", fileName = "AnonymousPro.ttf",
            approxBytes = 158_100, mirrors = g("ofl/anonymouspro/AnonymousPro-Regular.ttf"),
        ),
        Entry(
            id = "cousine", label = "Cousine", fileName = "Cousine.ttf",
            approxBytes = 184_567, mirrors = g("ofl/cousine/Cousine-Regular.ttf"),
        ),
        Entry(
            id = "courierprime", label = "Courier Prime", fileName = "CourierPrime.ttf",
            approxBytes = 71_188, mirrors = g("ofl/courierprime/CourierPrime-Regular.ttf"),
        ),
        Entry(
            id = "ptmono", label = "PT Mono", fileName = "PTMono.ttf",
            approxBytes = 185_912, mirrors = g("ofl/ptmono/PTM55FT.ttf"),
        ),
        Entry(
            id = "novamono", label = "Nova Mono", fileName = "NovaMono.ttf",
            approxBytes = 302_380, mirrors = g("ofl/novamono/NovaMono.ttf"),
        ),
        Entry(
            id = "spacemono", label = "Space Mono", fileName = "SpaceMono-Regular.ttf",
            approxBytes = 99_356, mirrors = g("ofl/spacemono/SpaceMono-Regular.ttf"),
        ),
        Entry(
            id = "sharetechmono", label = "Share Tech Mono", fileName = "ShareTechMono-Regular.ttf",
            approxBytes = 43_272, mirrors = g("ofl/sharetechmono/ShareTechMono-Regular.ttf"),
        ),
        Entry(
            id = "lxgwmono", label = "LXGW WenKai Mono", fileName = "LXGWWenKaiMono-Regular.ttf",
            approxBytes = 25_957_300, cjk = true,
            mirrors = LXGW.map { "$it/LXGWWenKaiMono-Regular.ttf" },
        ),
    )

    fun fileFor(entry: Entry): File = File(UserFonts.dir, entry.fileName)

    /** 清单里已经存在于用户字体目录的条目 id。 */
    fun installedIds(): Set<String> {
        if (!UserFonts.dir.isDirectory) return emptySet()
        val present = UserFonts.list().map { it.name.lowercase() }.toSet()
        return ENTRIES.filter { it.fileName.lowercase() in present }.map { it.id }.toSet()
    }
}
