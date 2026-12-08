package com.yiqiu.gycore.abox.ui.components

import com.yiqiu.gycore.abox.R

/** 由 scripts/gen-distro-icons.sh 生成，勿手改：改品牌表后重跑脚本。 */
object DistroIcons {
    fun icon(name: String): Int? = when (name.lowercase()) {
        "almalinux" -> R.drawable.ic_distro_almalinux
        "alpine" -> R.drawable.ic_distro_alpine
        "archlinux" -> R.drawable.ic_distro_archlinux
        "centos" -> R.drawable.ic_distro_centos
        "debian" -> R.drawable.ic_distro_debian
        "fedora" -> R.drawable.ic_distro_fedora
        "freebsd" -> R.drawable.ic_distro_freebsd
        "gentoo" -> R.drawable.ic_distro_gentoo
        "kali" -> R.drawable.ic_distro_kali
        "mint" -> R.drawable.ic_distro_mint
        "netbsd" -> R.drawable.ic_distro_netbsd
        "nixos" -> R.drawable.ic_distro_nixos
        "opensuse" -> R.drawable.ic_distro_opensuse
        "openwrt" -> R.drawable.ic_distro_openwrt
        "rockylinux" -> R.drawable.ic_distro_rockylinux
        "slackware" -> R.drawable.ic_distro_slackware
        "ubuntu" -> R.drawable.ic_distro_ubuntu
        "voidlinux" -> R.drawable.ic_distro_voidlinux
        else -> null
    }

    /** 没有 logo 时的兜底徽标文字（品牌表里的缩写，空则取首字母）。 */
    fun short(name: String): String = when (name.lowercase()) {
        "almalinux" -> "AL"
        "alpine" -> "al"
        "alt" -> "ALT"
        "amazonlinux" -> "AM"
        "archlinux" -> "Ar"
        "busybox" -> "bb"
        "cachyos" -> "Ca"
        "centos" -> "ce"
        "debian" -> "De"
        "devuan" -> "Dv"
        "fedora" -> "Fe"
        "freebsd" -> "Fb"
        "gentoo" -> "Ge"
        "kali" -> "Ka"
        "mint" -> "Mi"
        "netbsd" -> "Nb"
        "nixos" -> "Nx"
        "openeuler" -> "oE"
        "opensuse" -> "os"
        "openwrt" -> "ow"
        "oracle" -> "Or"
        "plamo" -> "Pl"
        "rockylinux" -> "Ro"
        "slackware" -> "Sl"
        "ubuntu" -> "u"
        "voidlinux" -> "Vo"
        else -> name.take(1).uppercase()
    }

    fun colorRes(name: String): Int = when (name.lowercase()) {
        "almalinux" -> R.color.distro_color_almalinux
        "alpine" -> R.color.distro_color_alpine
        "alt" -> R.color.distro_color_alt
        "amazonlinux" -> R.color.distro_color_amazonlinux
        "archlinux" -> R.color.distro_color_archlinux
        "busybox" -> R.color.distro_color_busybox
        "cachyos" -> R.color.distro_color_cachyos
        "centos" -> R.color.distro_color_centos
        "debian" -> R.color.distro_color_debian
        "devuan" -> R.color.distro_color_devuan
        "fedora" -> R.color.distro_color_fedora
        "freebsd" -> R.color.distro_color_freebsd
        "gentoo" -> R.color.distro_color_gentoo
        "kali" -> R.color.distro_color_kali
        "mint" -> R.color.distro_color_mint
        "netbsd" -> R.color.distro_color_netbsd
        "nixos" -> R.color.distro_color_nixos
        "openeuler" -> R.color.distro_color_openeuler
        "opensuse" -> R.color.distro_color_opensuse
        "openwrt" -> R.color.distro_color_openwrt
        "oracle" -> R.color.distro_color_oracle
        "plamo" -> R.color.distro_color_plamo
        "rockylinux" -> R.color.distro_color_rockylinux
        "slackware" -> R.color.distro_color_slackware
        "ubuntu" -> R.color.distro_color_ubuntu
        "voidlinux" -> R.color.distro_color_voidlinux
        else -> R.color.distro_color_fallback
    }
}
