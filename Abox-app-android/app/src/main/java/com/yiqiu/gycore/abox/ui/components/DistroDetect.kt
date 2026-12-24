package com.yiqiu.gycore.abox.ui.components

// 手写文件，不参与 scripts/gen-distro-icons.sh 的生成：该脚本每次 `make app` 都会整体重写
// DistroIcons.kt，detect 写在那里会被覆盖，导致 release 编译报 Unresolved reference。

/** 从别名、镜像地址等线索猜发行版（icon/short/colorRes 用的 key）；认不出返回空串。 */
object DistroDetect {
    /**
     * 长品牌名优先（almalinux 先于 alma、rockylinux 先于 rocky）；
     * 短 key（alt）要求独立词，避免误命中。
     */
    fun detect(vararg hints: String): String {
        val text = hints.joinToString(" ").lowercase()
        if (text.isBlank()) return ""
        for ((key, words) in keys) {
            for (w in words) {
                if (key.length <= 3) {
                    if (Regex("(^|[^a-z0-9])${Regex.escape(w)}([^a-z0-9]|$)").containsMatchIn(text)) return key
                } else if (text.contains(w)) {
                    return key
                }
            }
        }
        return ""
    }

    private val keys: List<Pair<String, List<String>>> = listOf(
        "almalinux" to listOf("almalinux", "alma"),
        "rockylinux" to listOf("rockylinux", "rocky"),
        "amazonlinux" to listOf("amazonlinux", "amzn"),
        "opensuse" to listOf("opensuse", "suse", "tumbleweed", "leap"),
        "archlinux" to listOf("archlinux", "arch", "manjaro", "endeavouros"),
        "mint" to listOf("linuxmint", "mint"),
        "kali" to listOf("kali"),
        "ubuntu" to listOf("ubuntu"),
        "debian" to listOf("debian"),
        "devuan" to listOf("devuan"),
        "alpine" to listOf("alpine"),
        "fedora" to listOf("fedora"),
        "centos" to listOf("centos"),
        "gentoo" to listOf("gentoo"),
        "nixos" to listOf("nixos", "nix"),
        "voidlinux" to listOf("voidlinux", "void"),
        "slackware" to listOf("slackware", "slack"),
        "openwrt" to listOf("openwrt", "lede"),
        "freebsd" to listOf("freebsd"),
        "netbsd" to listOf("netbsd"),
        "cachyos" to listOf("cachyos"),
        "openeuler" to listOf("openeuler"),
        "oracle" to listOf("oraclelinux", "oracle"),
        "alt" to listOf("altlinux", "alt"),
        "busybox" to listOf("busybox"),
        "plamo" to listOf("plamo"),
    )
}
