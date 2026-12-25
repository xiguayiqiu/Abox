package com.yiqiu.gycore.abox.terminal

/** 容器里的包管理器家族；决定检测与改写哪些配置文件。 */
enum class PkgFamily(val key: String, val label: String) {
    APT("apt", "apt"),
    APK("apk", "apk"),
    PACMAN("pacman", "pacman"),
    DNF("dnf", "dnf/yum"),
    ZYPPER("zypper", "zypper"),
    XBPS("xbps", "xbps"),
    PORTAGE("portage", "portage"),
    OPKG("opkg", "opkg"),
    SLACKPKG("slackpkg", "slackpkg"),
    NIX("nix", "nix"),
    UNKNOWN("", ""),
}

/** 一个可切换的软件源。 */
data class MirrorOption(val id: String, val label: String, val host: String)

/** 容器当前发行版与软件源状态。 */
data class MirrorState(
    val distro: String = "",
    val id: String = "",
    val family: PkgFamily = PkgFamily.UNKNOWN,
    val currentId: String = "default",
    val restoreAvailable: Boolean = false,
    val error: String = "",
    val urls: List<String> = emptyList(),
) {
    val supported: Boolean get() = family != PkgFamily.UNKNOWN
}

/**
 * 软件源检测与切换：全部在容器里用 POSIX sh 完成（经 `abox exec -- sh -c`）。
 *
 * 内置五家国内镜像站（清华 TUNA、中科大 USTC、上海交大 SJTUG、阿里云、腾讯云），
 * 并按「发行版 × 镜像站」核对各站真实可用的仓库路径（各站目录名并不统一：Rocky 在
 * USTC/SJTUG/腾讯云是 /rocky、阿里云是 /rockylinux；SJTUG 的 Fedora 在 /fedora/linux；
 * 阿里云的 Mint 包在 /linuxmint-packages；openSUSE Tumbleweed 阿里云没有同步等）。
 * 只列出该发行版真正存在的镜像，换源时按目标站的前缀整体改写，避免生成 404 地址。
 *
 * 切换前把被改的配置文件备份到容器内 `/etc/abox/mirror-backup/`，
 * 之后再次切换都从镜像源改到镜像源；「恢复默认软件源」把备份拷回并清掉备份目录。
 */
object MirrorManager {

    private const val USTC = "mirrors.ustc.edu.cn"

    /** 识别/清理所有镜像站主机用（含旧版遗留下来的华为云，以及 SJTUG 重定向后的新域名）。 */
    private const val MIRROR_HOSTS =
        "mirrors\\.tuna\\.tsinghua\\.edu\\.cn|mirrors\\.ustc\\.edu\\.cn|" +
            "mirrors\\.sjtug\\.sjtu\\.edu\\.cn|mirror\\.sjtug\\.sjtu\\.edu\\.cn|" +
            "mirror\\.sjtu\\.edu\\.cn|mirrors\\.aliyun\\.com|" +
            "mirrors\\.cloud\\.tencent\\.com|repo\\.huaweicloud\\.com"

    private enum class Site(val id: String, val label: String, val host: String) {
        TUNA("tuna", "清华大学 TUNA", "mirrors.tuna.tsinghua.edu.cn"),
        USTC("ustc", "中科大 USTC", "mirrors.ustc.edu.cn"),
        SJTUG("sjtug", "上海交大 SJTUG", "mirrors.sjtug.sjtu.edu.cn"),
        ALIYUN("aliyun", "阿里云", "mirrors.aliyun.com"),
        TENCENT("tencent", "腾讯云", "mirrors.cloud.tencent.com");

        val option: MirrorOption get() = MirrorOption(id, label, host)
    }

    /**
     * 云仓库里各发行版在五家镜像站上的可用情况（均已按实际仓库路径逐个探测）：
     * - TUNA：没有 AlmaLinux / Rocky / CachyOS；
     * - USTC：没有 AlmaLinux / Void；
     * - SJTUG：没有 ubuntu-ports（ARM Ubuntu）与 Void arm64，没有 Gentoo；
     * - 阿里云：Mint 包在 /linuxmint-packages，Rocky 叫 /rockylinux，openSUSE 只有 Leap；
     * - 腾讯云：没有 Void / Slackware / Nix / Devuan / Mint 包，其余常见发行版齐全。
     */
    private fun sitesFor(family: PkgFamily, distroId: String): List<Site> {
        val d = distroId.lowercase()
        return when (family) {
            PkgFamily.APT -> when {
                d.contains("ubuntu") -> listOf(Site.TUNA, Site.USTC, Site.ALIYUN, Site.TENCENT)
                d.contains("devuan") -> listOf(Site.TUNA)
                d.contains("mint") -> listOf(Site.TUNA, Site.USTC, Site.SJTUG, Site.ALIYUN, Site.TENCENT)
                d.contains("kali") -> Site.values().toList()
                d.contains("debian") -> Site.values().toList()
                else -> emptyList()
            }
            PkgFamily.APK -> when {
                // Alpine 与（新版）OpenWrt 都用 apk，但仓库路径不同，由 scriptFor 按发行版区分
                d.contains("openwrt") || d.contains("alpine") || d.isEmpty() -> Site.values().toList()
                else -> emptyList()
            }
            PkgFamily.PACMAN -> when {
                d.contains("cachyos") -> listOf(Site.USTC)
                else -> Site.values().toList()
            }
            PkgFamily.DNF -> when {
                d.contains("alma") -> listOf(Site.SJTUG, Site.ALIYUN, Site.TENCENT)
                d.contains("rocky") -> listOf(Site.USTC, Site.SJTUG, Site.ALIYUN, Site.TENCENT)
                d.contains("fedora") -> Site.values().toList()
                d.contains("centos") -> Site.values().toList()
                d.contains("euler") -> Site.values().toList()
                else -> emptyList()
            }
            PkgFamily.ZYPPER -> {
                val rolling = d.contains("tumbleweed") || d.contains("microos") ||
                    d.contains("kalpa") || d.contains("slowroll")
                if (rolling) listOf(Site.TUNA, Site.USTC, Site.SJTUG, Site.TENCENT)
                else Site.values().toList()
            }
            PkgFamily.XBPS -> listOf(Site.TUNA, Site.SJTUG)
            PkgFamily.PORTAGE -> if (d.contains("gentoo") || d.isEmpty()) {
                listOf(Site.TUNA, Site.USTC, Site.ALIYUN)
            } else emptyList()
            PkgFamily.OPKG -> Site.values().toList()
            PkgFamily.SLACKPKG -> if (d.contains("slack") || d.isEmpty()) {
                listOf(Site.TUNA, Site.USTC, Site.ALIYUN)
            } else emptyList()
            PkgFamily.NIX -> listOf(Site.TUNA, Site.USTC, Site.SJTUG)
            PkgFamily.UNKNOWN -> emptyList()
        }
    }

    fun optionsFor(family: PkgFamily, distroId: String = ""): List<MirrorOption> =
        sitesFor(family, distroId).map { it.option }

    /** 阿里云的 Linux Mint 包仓库叫 linuxmint-packages，其余站叫 linuxmint。 */
    private fun mintPath(site: Site): String =
        if (site == Site.ALIYUN) "/linuxmint-packages" else "/linuxmint"

    /** Rocky 系各镜像站的仓库前缀不同：USTC/SJTUG/腾讯云用 /rocky，阿里云用 /rockylinux，TUNA 没有同步。 */
    private fun rockyBase(site: Site): String? = when (site) {
        Site.USTC, Site.SJTUG, Site.TENCENT -> "https://${site.host}/rocky"
        Site.ALIYUN -> "https://${site.host}/rockylinux"
        Site.TUNA -> null
    }

    /** Fedora 在 SJTUG 上的目录是 /fedora/linux，其余站是 /fedora。 */
    private fun fedoraBase(site: Site): String =
        if (site == Site.SJTUG) "https://${site.host}/fedora/linux" else "https://${site.host}/fedora"

    /** Gentoo 的 portage 同步方式：TUNA/USTC 提供 git 镜像，阿里云用 rsync 模块。 */
    private fun gentooSync(site: Site): Pair<String, String> = when (site) {
        Site.TUNA -> "git" to "https://mirrors.tuna.tsinghua.edu.cn/git/gentoo-portage.git"
        Site.USTC -> "git" to "https://mirrors.ustc.edu.cn/gentoo.git"
        Site.ALIYUN -> "rsync" to "rsync://mirrors.aliyun.com/gentoo-portage"
        else -> "rsync" to "rsync://${site.host}/gentoo-portage"
    }

    /** @ 在脚本模板里代表 shell 的 $，避免 Kotlin 字符串模板把 shell 变量吃掉。 */
    private fun sh(tpl: String): String = tpl.replace("@", "\$")

    /**
     * 备份/创建工具：已存在的文件先拷进备份目录（同一文件只备份第一次），
     * 原本不存在的文件记录到 .created，恢复时删掉。
     */
    private const val BACKUP_HELPER = """
BK=/etc/abox/mirror-backup
bk() { f="@1"; [ -f "@f" ] || return 0; b="@BK@f"; mkdir -p "@(dirname "@b")"; [ -f "@b" ] || cp -a "@f" "@b"; }
mkt() { f="@1"; mkdir -p "@BK"; mkdir -p "@(dirname "@f")"; : > "@f"; echo "@f" >> "@BK/.created"; }
"""

    private val DETECT_SCRIPT = sh("""
ID=; PRETTY=; NAME=
if [ -r /etc/os-release ]; then . /etc/os-release; PRETTY="${'$'}{PRETTY_NAME:-${'$'}NAME}"; fi
if [ -z "@ID" ] && [ -f /etc/openwrt_release ]; then ID=openwrt; [ -n "@PRETTY" ] || PRETTY=OpenWrt; fi
echo "distro=@PRETTY"
echo "id=@ID"
FAM=; MGR=
if [ -e /etc/NIXOS ] || command -v nix >/dev/null 2>&1; then FAM=nix; MGR=nix;
elif [ -f /etc/openwrt_release ]; then
  if command -v apk >/dev/null 2>&1; then FAM=apk; MGR=apk;
  elif command -v opkg >/dev/null 2>&1; then FAM=opkg; MGR=opkg; fi
elif command -v apt-get >/dev/null 2>&1 || command -v apt >/dev/null 2>&1 || command -v dpkg-query >/dev/null 2>&1; then FAM=apt; MGR=apt;
elif command -v apk >/dev/null 2>&1; then FAM=apk; MGR=apk;
elif command -v pacman >/dev/null 2>&1; then FAM=pacman; MGR=pacman;
elif command -v dnf >/dev/null 2>&1 || command -v yum >/dev/null 2>&1; then FAM=dnf; MGR=dnf/yum;
elif command -v zypper >/dev/null 2>&1; then FAM=zypper; MGR=zypper;
elif command -v xbps-install >/dev/null 2>&1 || command -v xbps-query >/dev/null 2>&1; then FAM=xbps; MGR=xbps;
elif command -v emerge >/dev/null 2>&1; then FAM=portage; MGR=portage;
elif command -v opkg >/dev/null 2>&1; then FAM=opkg; MGR=opkg;
elif command -v slackpkg >/dev/null 2>&1; then FAM=slackpkg; MGR=slackpkg;
fi
echo "family=@FAM"
echo "manager=@MGR"
if [ -d /etc/abox/mirror-backup ] && [ -n "@(ls -A /etc/abox/mirror-backup 2>/dev/null)" ]; then
  echo "restore=1"
else
  echo "restore=0"
fi
case "@FAM" in
  apt) for f in /etc/apt/sources.list /etc/apt/sources.list.d/*; do [ -f "@f" ] || continue; grep -vE '^[[:space:]]*#' "@f" 2>/dev/null; done | grep -oE 'https?://[^/[:space:]]+' ;;
  apk) [ -f /etc/apk/repositories ] && grep -vE '^[[:space:]]*#' /etc/apk/repositories | grep -oE 'https?://[^/[:space:]]+' ;;
  pacman) grep -hE '^[[:space:]]*Server[[:space:]]*=' /etc/pacman.d/mirrorlist /etc/pacman.d/*mirrorlist* 2>/dev/null | grep -oE 'https?://[^/[:space:]]+' ;;
  dnf) for f in /etc/yum.repos.d/*.repo; do [ -f "@f" ] || continue; grep -vE '^[[:space:]]*#' "@f" 2>/dev/null; done | grep -oE 'https?://[^/[:space:]]+' ;;
  zypper) for f in /etc/zypp/repos.d/*.repo; do [ -f "@f" ] || continue; grep -vE '^[[:space:]]*#' "@f" 2>/dev/null; done | grep -oE 'https?://[^/[:space:]]+' ;;
  xbps) for f in /etc/xbps.d/*.conf /usr/share/xbps.d/*.conf; do [ -f "@f" ] || continue; grep -vE '^[[:space:]]*#' "@f" 2>/dev/null; done | grep -oE 'https?://[^/[:space:]]+' ;;
  portage) { grep -hE '^[[:space:]]*GENTOO_MIRRORS' /etc/portage/make.conf 2>/dev/null; grep -hE '^[[:space:]]*sync-(uri|type)' /etc/portage/repos.conf/*.conf /etc/portage/repos.conf 2>/dev/null; } | grep -oE '(https?|rsync)://[^/[:space:]]+' ;;
  opkg) for f in /etc/opkg/distfeeds.conf /etc/opkg/customfeeds.conf /etc/opkg.conf; do [ -f "@f" ] || continue; grep -vE '^[[:space:]]*#' "@f" 2>/dev/null; done | grep -oE 'https?://[^/[:space:]]+' ;;
  slackpkg) [ -f /etc/slackpkg/mirrors ] && grep -E '^[[:space:]]*https?://' /etc/slackpkg/mirrors | grep -oE 'https?://[^/[:space:]]+' ;;
  nix) grep -hE '^[[:space:]]*(extra-)?substituters[[:space:]]*=' /etc/nix/nix.conf 2>/dev/null | grep -oE 'https?://[^/[:space:]]+' ;;
esac | head -40 | sed 's#^#url=#'
""")

    /** 在容器里执行一段 sh；返回（合并输出, 退出码），null 表示没有可用的 abox/su。 */
    private fun run(instance: String, script: String, timeoutSec: Long): Pair<String, Int>? {
        if (instance.isBlank()) return null
        val bin = AboxEnv.resolveAbox() ?: return null
        val cmd = "${AboxEnv.shellQuote(bin)} exec -n ${AboxEnv.shellQuote(instance)}" +
            " -- sh -c ${AboxEnv.shellQuote(script)}"
        return AboxEnv.runSuShell(cmd, timeoutSec)
    }

    private fun hostOf(url: String): String? {
        val s = url.trim()
        val i = s.indexOf("://")
        if (i < 0) return null
        val rest = s.substring(i + 3)
        val host = rest.substringBefore('/').substringAfterLast('@').substringBefore(':')
        return host.ifEmpty { null }
    }

    /** 检测发行版、包管理器、当前正在用的源，以及有没有可恢复的备份。 */
    fun detect(instance: String): MirrorState {
        val r = run(instance, DETECT_SCRIPT, 30)
            ?: return MirrorState(error = "无法读取容器信息（没有 root 或找不到 abox）")
        val (out, code) = r
        val map = LinkedHashMap<String, String>()
        val urls = ArrayList<String>()
        out.lineSequence().forEach { line ->
            val t = line.trim()
            if (t.startsWith("url=")) {
                urls.add(t.removePrefix("url=").trim())
            } else if (t.contains('=')) {
                val i = t.indexOf('=')
                map[t.substring(0, i).trim()] = t.substring(i + 1).trim()
            }
        }
        val family = when (map["family"]) {
            "apt" -> PkgFamily.APT
            "apk" -> PkgFamily.APK
            "pacman" -> PkgFamily.PACMAN
            "dnf" -> PkgFamily.DNF
            "zypper" -> PkgFamily.ZYPPER
            "xbps" -> PkgFamily.XBPS
            "portage" -> PkgFamily.PORTAGE
            "opkg" -> PkgFamily.OPKG
            "slackpkg" -> PkgFamily.SLACKPKG
            "nix" -> PkgFamily.NIX
            else -> PkgFamily.UNKNOWN
        }
        val distro = map["distro"].orEmpty().ifEmpty { map["id"].orEmpty() }
        val id = map["id"].orEmpty()
        if (code != 0 && distro.isEmpty()) {
            return MirrorState(
                error = out.trim().lines().lastOrNull { it.isNotBlank() }.orEmpty()
                    .ifEmpty { "检测失败（退出码 $code）" },
            )
        }
        val hosts = urls.mapNotNull { hostOf(it)?.lowercase() }.toSet()
        val matched = optionsFor(family, id).firstOrNull { opt ->
            // SJTUG 旧域名 mirrors.sjtug.sjtu.edu.cn 会 302 到 mirror.sjtu.edu.cn，两者都算同一站
            val aliases = if (opt.id == "sjtug") {
                listOf(opt.host.lowercase(), "mirror.sjtu.edu.cn")
            } else listOf(opt.host.lowercase())
            hosts.any { h -> aliases.any { a -> h == a || h.endsWith(".$a") } }
        }
        return MirrorState(
            distro = distro,
            id = id,
            family = family,
            currentId = matched?.id ?: "default",
            restoreAvailable = map["restore"] == "1",
            error = if (family == PkgFamily.UNKNOWN) "没有识别到受支持的软件包管理器" else "",
            urls = urls,
        )
    }

    /** 切换软件源；成功返回 (true, "")，失败返回 (false, 原因)。 */
    fun apply(instance: String, state: MirrorState, option: MirrorOption): Pair<Boolean, String> {
        val script = scriptFor(state, option)
            ?: return false to "该发行版暂不支持切换软件源"
        val r = run(instance, script, 120)
            ?: return false to "无法执行 abox（没有 root 或找不到 abox）"
        if (r.second == 0) return true to ""
        return false to explain(r.first, r.second)
    }

    /** 兼容旧调用：只给 family 时按不区分发行版的脚本处理。 */
    @Suppress("unused")
    fun apply(instance: String, family: PkgFamily, option: MirrorOption): Pair<Boolean, String> =
        apply(instance, MirrorState(family = family), option)

    /** 把备份的原始配置拷回并清掉备份目录；成功返回 (true, "")。 */
    fun restore(instance: String): Pair<Boolean, String> {
        val r = run(instance, sh(RESTORE_SCRIPT), 120)
            ?: return false to "无法执行 abox（没有 root 或找不到 abox）"
        if (r.second == 0) return true to ""
        return false to explain(r.first, r.second)
    }

    private fun explain(out: String, code: Int): String {
        if (out.contains("NO_SOURCE")) return "没有找到可改写的软件源配置文件"
        return out.trim().lines().lastOrNull { it.isNotBlank() }.orEmpty()
            .ifEmpty { "操作失败（退出码 $code）" }
    }

    private fun sanitizeLabel(label: String): String = label.replace("'", "").replace("\"", "")

    /** 把一组 sed 表达式拼成多行 `-e '...'` 列表。 */
    private fun sedRules(rules: List<String>): String =
        rules.joinToString(" \\\n    ") { "-e '${it.replace("'", "'\\''")}'" }

    private fun scriptFor(st: MirrorState, opt: MirrorOption): String? {
        val site = Site.values().firstOrNull { it.id == opt.id || it.host == opt.host }
            ?: return null
        val host = site.host
        val id = st.id.lowercase()
        val mh = MIRROR_HOSTS
        return when (st.family) {
            PkgFamily.APT -> aptScript(site, id)
            PkgFamily.APK -> if (id.contains("openwrt")) {
                val rules = listOf(
                    "s#https?://(downloads\\.openwrt\\.org|downloads\\.openwrt\\.cn)#https://${host}/openwrt#g",
                    "s#https?://($mh)/openwrt#https://${host}/openwrt#g",
                )
                sh(
                    """
set -e
$BACKUP_HELPER
found=0
for f in /etc/apk/repositories; do
  [ -f "@f" ] || continue
  bk "@f"
  sed -i -E \
    ${sedRules(rules)} \
    "@f"
  grep -q "https://${host}/openwrt" "@f" && found=1
done
[ "@found" = "1" ] || { echo NO_SOURCE; exit 3; }
echo OK
"""
                )
            } else {
                val rules = listOf(
                    "s#https?://(dl-cdn\\.alpinelinux\\.org|dl-2\\.alpinelinux\\.org|dl-3\\.alpinelinux\\.org|dl-4\\.alpinelinux\\.org|dl-5\\.alpinelinux\\.org|mirrors\\.alpinelinux\\.org|$mh)#https://${host}#g",
                )
                sh(
                    """
set -e
$BACKUP_HELPER
found=0
for f in /etc/apk/repositories; do
  [ -f "@f" ] || continue
  bk "@f"
  sed -i -E \
    ${sedRules(rules)} \
    "@f"
  grep -q "https://${host}/alpine" "@f" && found=1
done
[ "@found" = "1" ] || { echo NO_SOURCE; exit 3; }
echo OK
"""
                )
            }
            PkgFamily.PACMAN -> if (id.contains("cachyos")) {
                // CachyOS 只有 USTC 同步了 /cachyos/repo/$arch/$repo
                sh(
                    """
set -e
$BACKUP_HELPER
found=0
for f in /etc/pacman.d/*mirrorlist* /etc/pacman.conf; do
  [ -f "@f" ] || continue
  grep -qE '(cachyos|repo/)' "@f" || continue
  bk "@f"
  sed -i -E \
    -e 's#https?://[^[:space:]]*/cachyos/repo/#https://${USTC}/cachyos/repo/#g' \
    -e 's#https?://[^[:space:]]*/repo/#https://${USTC}/cachyos/repo/#g' \
    "@f"
  found=1
done
[ "@found" = "1" ] || { echo NO_SOURCE; exit 3; }
echo OK
"""
                )
            } else {
                // Arch 官方（x86_64）与 Arch Linux ARM 的仓库布局不同：
                // ARM 镜像站是 /archlinuxarm/$arch/$repo，而设备上跑的就是 ARM 根文件系统。
                sh(
                    """
set -e
$BACKUP_HELPER
f=/etc/pacman.d/mirrorlist
if [ -f "@f" ]; then bk "@f"; else mkt "@f"; fi
A=@(uname -m)
case "@A" in
  x86_64) printf '%s\n' '## Abox 软件源：${sanitizeLabel(opt.label)}' 'Server = https://${host}/archlinux/@repo/os/@arch' > "@f" ;;
  *) printf '%s\n' '## Abox 软件源：${sanitizeLabel(opt.label)}' 'Server = https://${host}/archlinuxarm/@arch/@repo' > "@f" ;;
esac
echo OK
"""
                )
            }
            PkgFamily.DNF -> dnfScript(site, id)
            PkgFamily.ZYPPER -> {
                val rules = listOf(
                    "s#https?://(download\\.opensuse\\.org|downloadcontent\\.opensuse\\.org|ftp\\.gwdg\\.de/pub/opensuse|mirror\\.opensuse\\.org)#https://${host}/opensuse#g",
                    "s#https?://($mh)/opensuse#https://${host}/opensuse#g",
                )
                sh(
                    """
set -e
$BACKUP_HELPER
found=0
for f in /etc/zypp/repos.d/*.repo; do
  [ -f "@f" ] || continue
  bk "@f"
  sed -i -E \
    -e 's/^([[:space:]]*)(mirrorlist|metalink)=/#\1\2=/' \
    -e 's/^#[[:space:]]*(baseurl=)/\1/' \
    ${sedRules(rules)} \
    "@f"
  grep -qE '^[[:space:]]*baseurl=' "@f" && found=1
done
[ "@found" = "1" ] || { echo NO_SOURCE; exit 3; }
echo OK
"""
                )
            }
            PkgFamily.XBPS -> {
                val rules = listOf(
                    "s#https?://([a-z0-9.-]+\\.)?voidlinux\\.org#https://${host}/voidlinux#g",
                    "s#https?://($mh)/voidlinux#https://${host}/voidlinux#g",
                )
                sh(
                    """
set -e
$BACKUP_HELPER
found=0
for f in /etc/xbps.d/*.conf /usr/share/xbps.d/*.conf; do
  [ -f "@f" ] || continue
  bk "@f"
  sed -i -E \
    ${sedRules(rules)} \
    "@f"
  grep -q "https://${host}/voidlinux" "@f" && found=1
done
[ "@found" = "1" ] || { echo NO_SOURCE; exit 3; }
echo OK
"""
                )
            }
            PkgFamily.PORTAGE -> {
                val (syncType, syncUri) = gentooSync(site)
                sh(
                    """
set -e
$BACKUP_HELPER
found=0
if [ -f /etc/portage/make.conf ]; then
  bk /etc/portage/make.conf
  if grep -qE '^[[:space:]]*GENTOO_MIRRORS=' /etc/portage/make.conf; then
    sed -i -E 's#^[[:space:]]*GENTOO_MIRRORS=.*#GENTOO_MIRRORS="https://${host}/gentoo"#' /etc/portage/make.conf
  else
    printf '%s\n' 'GENTOO_MIRRORS="https://${host}/gentoo"' >> /etc/portage/make.conf
  fi
  found=1
fi
for f in /etc/portage/repos.conf/*.conf /etc/portage/repos.conf; do
  [ -f "@f" ] || continue
  grep -qE '^[[:space:]]*sync-uri[[:space:]]*=' "@f" || continue
  bk "@f"
  sed -i -E \
    -e 's#^([[:space:]]*sync-type[[:space:]]*=).*#\1${syncType}#' \
    -e 's#^([[:space:]]*sync-uri[[:space:]]*=).*#\1${syncUri}#' \
    "@f"
  grep -qE '^[[:space:]]*sync-type' "@f" || printf '%s\n' 'sync-type = ${syncType}' >> "@f"
  found=1
done
[ "@found" = "1" ] || { echo NO_SOURCE; exit 3; }
echo OK
"""
                )
            }
            PkgFamily.OPKG -> {
                val rules = listOf(
                    "s#https?://(downloads\\.openwrt\\.org|downloads\\.openwrt\\.cn)#https://${host}/openwrt#g",
                    "s#https?://($mh)/openwrt#https://${host}/openwrt#g",
                )
                sh(
                    """
set -e
$BACKUP_HELPER
found=0
for f in /etc/opkg/distfeeds.conf /etc/opkg/customfeeds.conf /etc/opkg.conf; do
  [ -f "@f" ] || continue
  bk "@f"
  sed -i -E \
    ${sedRules(rules)} \
    "@f"
  grep -q "https://${host}/openwrt" "@f" && found=1
done
[ "@found" = "1" ] || { echo NO_SOURCE; exit 3; }
echo OK
"""
                )
            }
            PkgFamily.SLACKPKG -> sh(
                """
set -e
$BACKUP_HELPER
f=/etc/slackpkg/mirrors
[ -f "@f" ] || { echo NO_SOURCE; exit 3; }
bk "@f"
t=@(grep -E '^[[:space:]]*https?://' "@f" | head -n 1 | sed -E 's#^[[:space:]]*https?://[^/]+/slackware(arm)?/##' | tr -d '\r')
t=@{t%/}
if [ -z "@t" ]; then
  V=@(sed -n 's/^Slackware //p' /etc/slackware-version 2>/dev/null | tr -d ' \r')
  [ -n "@V" ] || V=current
  case "@(uname -m)" in
    x86_64) t=slackware64-@V ;;
    *) t=slackware-@V ;;
  esac
fi
sed -i -E 's#^[[:space:]]*https?://[^[:space:]]+/slackware(arm)?/#https://${host}/slackware/#' "@f"
grep -qE '^[[:space:]]*https://${host}/slackware/' "@f" || printf '%s\n' "https://${host}/slackware/@t/" >> "@f"
echo OK
"""
            )
            PkgFamily.NIX -> sh(
                """
set -e
$BACKUP_HELPER
f=/etc/nix/nix.conf
if [ -f "@f" ]; then bk "@f"; else mkt "@f"; fi
if grep -qE '^[[:space:]]*(extra-)?substituters[[:space:]]*=' "@f"; then
  sed -i -E \
    -e 's#^([[:space:]]*substituters[[:space:]]*=).*#\1 https://${host}/nix-channels/store https://cache.nixos.org#' \
    -e 's#^([[:space:]]*extra-substituters[[:space:]]*=).*#\1 https://${host}/nix-channels/store#' \
    "@f"
else
  printf '%s\n' 'substituters = https://${host}/nix-channels/store https://cache.nixos.org' >> "@f"
fi
echo OK
"""
            )
            PkgFamily.UNKNOWN -> null
        }
    }

    private fun aptScript(site: Site, id: String): String {
        val host = site.host
        val mh = MIRROR_HOSTS
        val rules: List<String> = when {
            id.contains("ubuntu") -> listOf(
                "s#https?://(archive\\.ubuntu\\.com|security\\.ubuntu\\.com|ports\\.ubuntu\\.com|old-releases\\.ubuntu\\.com|$mh)#https://${host}#g",
            )
            id.contains("devuan") -> listOf(
                "s#https?://(deb\\.devuan\\.org|auto\\.mirror\\.devuan\\.org|pkgmaster\\.devuan\\.org|mirror\\.devuan\\.org)#https://${host}/devuan#g",
                "s#https?://($mh)/devuan#https://${host}/devuan#g",
            )
            id.contains("mint") -> {
                val mp = mintPath(site)
                listOf(
                    "s#https?://($mh)/(linuxmint-packages|linuxmint)#https://${host}${mp}#g",
                    "s#https?://packages\\.linuxmint\\.com#https://${host}${mp}#g",
                    "s#https?://(archive\\.ubuntu\\.com|security\\.ubuntu\\.com|$mh)#https://${host}#g",
                )
            }
            id.contains("kali") -> listOf(
                "s#https?://(http\\.kali\\.org|archive\\.kali\\.org|mirror\\.kali\\.org|security\\.kali\\.org|$mh)#https://${host}#g",
            )
            else -> listOf(
                "s#https?://(deb\\.debian\\.org|ftp\\.debian\\.org|security\\.debian\\.org|ftp\\.cn\\.debian\\.org|$mh)#https://${host}#g",
            )
        }
        return sh(
            """
set -e
$BACKUP_HELPER
found=0
for f in /etc/apt/sources.list /etc/apt/sources.list.d/*.list /etc/apt/sources.list.d/*.sources; do
  [ -f "@f" ] || continue
  bk "@f"
  sed -i -E \
    ${sedRules(rules)} \
    "@f"
  grep -q "https://${host}" "@f" && found=1
done
[ "@found" = "1" ] || { echo NO_SOURCE; exit 3; }
echo OK
"""
        )
    }

    private fun dnfScript(site: Site, id: String): String? {
        val host = site.host
        val mh = MIRROR_HOSTS
        val rules: List<String> = when {
            id.contains("alma") -> listOf(
                "s#https?://repo\\.almalinux\\.org/almalinux#https://${host}/almalinux#g",
                "s#https?://($mh)/(almalinux)#https://${host}/almalinux#g",
            )
            id.contains("rocky") -> {
                val prefix = rockyBase(site) ?: return null
                // Rocky 官方 baseurl 用 $contentdir（值为 pub/rocky），而国内镜像站的 Rocky
                // 仓库直接是 /rocky/<releasever>/...，不带 pub/rocky。旧规则只替换主机与
                // 官方前缀，把 $contentdir 留在了镜像站 URL 里，展开后变成 /rocky/pub/rocky/10/...
                // 导致 404；这里把主机后的所有路径片段整段归一到 <prefix>/，既能清掉变量与
                // /pub/rocky、/yum/rocky、重复 /rocky 等历史残留，也保证反复换源幂等。
                listOf(
                    "s#https?://($mh|dl\\.rockylinux\\.org)(/(rockylinux|rocky|pub/rocky|yum/rocky|\\@contentdir))*/#${prefix}/#g",
                )
            }
            id.contains("fedora") -> {
                val base = fedoraBase(site)
                listOf(
                    "s#https?://(download\\.example|dl\\.fedoraproject\\.org|mirrors\\.fedoraproject\\.org)/pub/fedora/linux#${base}#g",
                    "s#https?://($mh)/fedora(/linux)?#${base}#g",
                    "s#https?://(download\\.example|dl\\.fedoraproject\\.org)/pub/epel#https://${host}/epel#g",
                    "s#https?://($mh)/epel#https://${host}/epel#g",
                )
            }
            id.contains("centos") -> listOf(
                "s#https?://mirror\\.stream\\.centos\\.org#https://${host}/centos-stream#g",
                "s#https?://($mh)/centos-stream#https://${host}/centos-stream#g",
            )
            id.contains("euler") -> listOf(
                "s#https?://repo\\.openeuler\\.org#https://${host}/openeuler#g",
                "s#https?://($mh)/openeuler#https://${host}/openeuler#g",
            )
            else -> return null
        }
        return sh(
            """
set -e
$BACKUP_HELPER
found=0
for f in /etc/yum.repos.d/*.repo; do
  [ -f "@f" ] || continue
  bk "@f"
  sed -i -E \
    -e 's/^([[:space:]]*)(mirrorlist|metalink)=/#\1\2=/' \
    -e 's/^#[[:space:]]*(baseurl=)/\1/' \
    ${sedRules(rules)} \
    "@f"
  grep -qE '^[[:space:]]*baseurl=' "@f" && found=1
done
[ "@found" = "1" ] || { echo NO_SOURCE; exit 3; }
echo OK
"""
        )
    }

    private val RESTORE_SCRIPT = """
set -e
BK=/etc/abox/mirror-backup
if [ -d "@BK" ]; then
  if [ -f "@BK/.created" ]; then
    while IFS= read -r f; do [ -n "@f" ] && rm -f "@f"; done < "@BK/.created"
  fi
  cd "@BK"
  find . -type f ! -name .created | while IFS= read -r f; do
    t="/@{f#./}"
    mkdir -p "@(dirname "@t")"
    cp -a "@f" "@t"
  done
  cd /
  rm -rf "@BK"
fi
echo OK
"""
}
