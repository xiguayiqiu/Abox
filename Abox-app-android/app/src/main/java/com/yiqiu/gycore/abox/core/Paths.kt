package com.yiqiu.gycore.abox.core

/** 设备上的固定路径，与 abox CLI 侧保持一致。 */
object Paths {
    /**
     * abox 二进制的**唯一落点**：`/data/local/abox/bin/abox`，由 App 从 APK 内置资产直接写。
     *
     * 项目不再发 Magisk/APatch/KernelSU 模块，所以落点得自己挑：必须在 /data 上（重启不丢）、
     * root 可建、路径固定，且不归任何 root 管理器管辖——`/data/local/abox` 就是这个位置。
     * 装完当场可执行，不需要重启，也不需要 magic mount。
     */
    const val BIN_DIR = "/data/local/abox/bin"
    const val BIN = "/data/local/abox/bin/abox"

    /** abox 自己的状态目录（实例、磁盘、日志），和二进制落点无关。 */
    const val HOME = "/data/adb/abox"

    /** 新建磁盘的默认落点（App 的磁盘工具用它做输出路径前缀）。 */
    const val IMAGES_ROOT = "/data/local/Abox/Images"

    /**
     * QEMU 运行时的**唯一落点**：`/data/local/abox/qemu`，由 App 从 APK 内置资产
     * （`assets/qemu-runtime.bin`，`make qemu` 的产物）解出来。
     *
     * 与 abox 二进制同在 /data 上（重启不丢），且与 Go 侧 `vm.runtimeRoots()` 的固定落点
     * 一字不差——`abox vm env` 找的就是这里，改了路径界面与命令行就各说各话。
     * 落点下面要有 `bin/qemu-system-<arch>` 与 `share/qemu`，缺一个 abox 就认不出运行时。
     */
    const val QEMU_ROOT = "/data/local/abox/qemu"
    /**
     * 内置 QEMU 运行时资产名：`make qemu` 把它拷进 app/src/main/assets/。
     *
     * 后缀刻意不用 .gz/.tgz：aapt2 会把这类资产**自动解压并改名**（APK 里变成
     * `qemu.tar`），与这里约定好的名字对不上。内容仍是 gzip，`tar -xzf` 照常能解。
     */
    const val QEMU_ASSET = "qemu-runtime.bin"
    /** 落地过程中的临时目录：与落点同在 /data 上，才能用 mv 原子换目录。 */
    const val QEMU_ROOT_NEW = "$QEMU_ROOT.new"
    const val QEMU_ROOT_OLD = "$QEMU_ROOT.old"
    /** root 域读不到应用私有目录时的兜底：把压缩包先流式写到这个临时文件再解。 */
    const val QEMU_TARBALL_TMP = "/data/local/abox/qemu.tar.gz.tmp"

    /**
     * 开机补 PATH 链接的脚本位置。`/data/adb/service.d` 里的脚本由 Magisk / APatch / KernelSU
     * 开机以 root 执行，是原来模块 `service.sh` 的替身；它不是模块，管理器的模块安装规则管不到它。
     * 真相文件在仓库 `scripts/abox-path.sh`，App 内置同一份内容。
     */
    const val SERVICE_D_DIR = "/data/adb/service.d"
    const val BOOT_SCRIPT = "/data/adb/service.d/abox-path.sh"

    // 以下全是**旧安装的只读候选**：只用来探测和清理，新代码一律不往里写。
    // 旧版是个模块，二进制在模块目录里；刷过那批版本的设备还得能被认出来。
    const val LEGACY_MODULE_DIR = "/data/adb/modules/abox"
    const val LEGACY_MODULE_BIN = "/data/adb/modules/abox/system/bin/abox"
    const val LEGACY_MODULE_BIN_ALT = "/data/adb/modules/abox/bin/abox"
    // 旧模块在 /system/bin 留下的那一份。APatch 11289 实测：不是「投影」，是逐个文件
    // bind mount 上来的，所以 rm 会报 Device or resource busy；umount + rm 能摘掉，
    // 只有模块目录还在挂着它的时候才动不了（那种情况交给管理器自己处理）。
    const val SYSTEM_BIN = "/system/bin/abox"
    const val LEGACY_PERSISTENT_BIN = "/data/adb/abox/bin/abox"
    const val LEGACY_TMP_BIN = "/data/local/tmp/abox"

    /** 旧模块可能落在的其他管理器目录（探测/清理用）。 */
    val LEGACY_MODULE_DIRS = listOf(
        LEGACY_MODULE_DIR,
        "/data/adb/ap/modules/abox",
        "/data/adb/ksu/modules/abox",
        "/data/adb/apatch/modules/abox",
    )

    /**
     * root shell 的 PATH 里可以放 abox 软链接的目录，**只有这两个**：APatch 与 KernelSU
     * 自己的 bin 目录本来就在 root shell 的 PATH 上，且都在 /data 上，链接活得过重启。
     *
     * `/sbin` 在很多 ROM（含 LOS）根本不存在，`/debug_ramdisk` 在 tmpfs 上、root 建链接
     * 还会被 SELinux 拒——两者都不持久，所以从写入列表里去掉了。只有 Magisk 的机器上
     * 这两个目录都不存在：接受这个结果，那种情况下靠内置终端和绝对路径用 abox。
     */
    val PATH_LINK_DIRS = listOf("/data/adb/ap/bin", "/data/adb/ksu/bin")

    /** 探测顺序：新落点优先，后面全是旧安装，只为「装着老版本的设备别突然找不到 abox」。 */
    val ABOX_CANDIDATES = listOf(
        BIN,
        LEGACY_MODULE_BIN,
        LEGACY_MODULE_BIN_ALT,
        SYSTEM_BIN,
        LEGACY_PERSISTENT_BIN,
        LEGACY_TMP_BIN,
        "$LEGACY_TMP_BIN/bin/abox",
        "/data/abox/abox",
    )

    // 不同 Root 方案给普通应用的 su 入口不一样，顺序即优先级。
    val SU_CANDIDATES = listOf(
        "su",
        "/system/bin/su",
        "/system/xbin/su",
        "/debug_ramdisk/su",
        "/sbin/su",
        "/data/adb/ap/bin/su",
        "/data/adb/ksu/bin/su",
    )

    /**
     * rootfs 解包区：新建容器时压缩包解到 `Rootfs/<别名>/`，方案与实例记的 source 就是这个目录。
     *
     * 0.2.1 及之前这里叫 `Roofs`（拼错的），旧方案与旧目录还指着它，
     * 所以删除与清理都认两个位置，见 [DELETABLE_ROOTFS_ROOTS]。
     */
    /**
     * 自启命令的默认值，也是 installArun 写进容器 00-arun 的那句。
     *
     * 只有一个来源：浮窗里填的、容器里写的、帮助里说的必须是同一条命令，
     * 否则改了名字就会出现「表单说 arun init，容器里跑的是别的」。
     */
    /**
     * 允许共享进容器的根：Android 上「用户点得开、装个 App 就能往里放文件」的位置只有这里。
     * `/sdcard` 是它的软链接，表单里会归一化掉——两个写法在部分机型上解析不一致。
     */
    const val SHARABLE_ROOT = "/storage/emulated/0"

    /**
     * 共享目录在容器里的默认落点：选的那个目录的**内容**直接出现在 /storage 下。
     * 与 Android 上「/storage 就是内部存储」的直觉一致，省掉 /storage/emulated/0/xxx 那种深路。
     */
    const val SHARABLE_GUEST = "/storage"

    const val ARUN_INIT_CMD = "arun init"

    const val ROOTFS_ROOT = "/data/local/Abox/Rootfs"
    const val LEGACY_ROOTFS_ROOT = "/data/local/Abox/Roofs"

    /**
     * 「彻底删除」允许碰的目录前缀：状态目录与两处解包区。
     *
     * 方案里的 source 也可能是用户自己准备的目录（比如 /sdcard 上或他自建的路径），
     * 那种一律拒删——毁掉别人的数据比留一个孤儿目录严重得多。
     */
    val DELETABLE_ROOTFS_ROOTS = listOf(HOME, ROOTFS_ROOT, LEGACY_ROOTFS_ROOT)

    /** 单引号安全包裹，供拼 su -c 里的 shell 片段。 */
    fun quote(s: String): String = "'" + s.replace("'", "'\\''") + "'"

    /** 前置 abox 的 PATH，让 root shell / 终端里直接敲 `abox` 就能用。 */
    fun withAboxPath(script: String): String =
        "export PATH=$BIN_DIR:${PATH_LINK_DIRS.joinToString(":")}:$HOME/bin:$LEGACY_TMP_BIN/bin:\$PATH; $script"
}
