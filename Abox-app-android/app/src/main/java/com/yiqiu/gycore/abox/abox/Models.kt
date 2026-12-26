package com.yiqiu.gycore.abox.abox

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

/** Linux 内核命名空间的一项探测结果（abox check/doctor -j 的 namespaces）。 */
@Serializable
data class NamespaceStatus(
    val key: String = "",
    val label: String = "",
    val meaning: String = "",
    /** required / ignorable / unused：需要 / 可忽略 / 不需要。 */
    val need: String = "",
    val ok: Boolean = false,
    val err: String = "",
)

/** 基于 cgroup 归属 + seccomp user_notif 的进程隔离探测结果。 */
@Serializable
data class CgroupIsolationStatus(
    /** 能否建实例 cgroup 并写入 cgroup.procs。 */
    val available: Boolean = false,
    val path: String = "",
    @SerialName("seccomp_user_notif") val seccompUserNotif: Boolean = false,
    @SerialName("seccomp_continue") val seccompContinue: Boolean = false,
    /** 设备能力：cgroup + seccomp 用户通知 + CONTINUE 都成立，这台机器做得到。 */
    val ready: Boolean = false,
    /**
     * 当前这条进程链继承了外来的 seccomp 过滤器链（App 经 su 启动就是这样）。
     * null 表示设备上的 abox 二进制是旧版、没有这个字段——那时别猜路径，只显示状态。
     * 设备可能支持这一层，但这条启动路径的实例装不了拦截层。
     */
    @SerialName("inherited_seccomp") val inheritedSeccomp: Boolean? = null,
    /**
     * CONTINUE 探针的结论：ok / unsupported / blocked。
     * blocked = 探针被 SIGSYS 打断，设备能力只是「未能确认」，不能说成不支持。
     */
    @SerialName("continue_probe") val continueProbe: String = "",
    val detail: String = "",
)

/** UML 内核与模式可用性的探测结果（abox check/doctor -j 的 uml）。 */
@Serializable
data class UMLStatus(
    /** 找到可执行、架构匹配的 UML 内核。 */
    val available: Boolean = false,
    /** 内核文件存在但不是合法 ELF 或架构不匹配。 */
    val broken: Boolean = false,
    /** 内核来自 -r 指定 rootfs 的 /boot/linux.uml。 */
    @SerialName("in_rootfs") val inRootfs: Boolean = false,
    val kernel: String = "",
    val arch: String = "",
    val size: Long = 0,
    val reason: String = "",
    val fix: String = "",
)

/** UML 内存预算（abox mem -j），单位 MiB。 */
@Serializable
data class MemBudget(
    @SerialName("total_mb") val totalMb: Int = 0,
    @SerialName("reserve_mb") val reserveMb: Int = 0,
    @SerialName("max_mb") val maxMb: Int = 0,
    @SerialName("used_mb") val usedMb: Int = 0,
    @SerialName("available_mb") val availableMb: Int = 0,
    @SerialName("min_mb") val minMb: Int = 256,
    @SerialName("step_mb") val stepMb: Int = 128,
    @SerialName("default_mb") val defaultMb: Int = 512,
)

/** UML CPU 核数预算（abox cpu -j），与 abox --cpus 校验同一口径。 */
@Serializable
data class CpuBudget(
    @SerialName("host_cpus") val hostCpus: Int = 0,
    @SerialName("max_cpus") val maxCpus: Int = 0,
    val limit: Int = 8,
)

/** abox check -j 的一条能力检查。 */
@Serializable
data class CheckItem(
    val name: String = "",
    val ok: Boolean = false,
    val info: String = "",
    val fix: String = "",
    /** 只影响这一种能力时标注：dir / net / source。 */
    val scope: String = "",
    /** 命名空间检查项的需求分类：required / ignorable / unused；其它项为空。 */
    val need: String = "",
)

@Serializable
data class CheckResult(
    @SerialName("abox_version") val aboxVersion: String = "",
    val home: String = "",
    val checks: List<CheckItem> = emptyList(),
    val runnable: Boolean = false,
    val sources: List<String> = emptyList(),
    /** 可用的启动模式：类 chroot / UML 独立内核。 */
    val modes: List<String> = emptyList(),
    val network: List<String> = emptyList(),
    val suggest: String = "",
    @SerialName("uml_suggest") val umlSuggest: String = "",
    val blocked: List<CheckItem> = emptyList(),
    val notes: List<CheckItem> = emptyList(),
    val degraded: String = "",
    /** 全部 Linux 内核命名空间的探测结果与需求分类（需要 / 可忽略 / 不需要）。 */
    val namespaces: List<NamespaceStatus> = emptyList(),
    @SerialName("cgroup_isolation") val cgroupIsolation: CgroupIsolationStatus? = null,
    val uml: UMLStatus? = null,
)

@Serializable
data class DoctorItem(
    val level: String = "",
    val name: String = "",
    val info: String = "",
    val fix: String = "",
    /** 命名空间检查项的需求分类：required / ignorable / unused；其它项为空。 */
    val need: String = "",
)

@Serializable
data class DoctorResult(
    val version: String = "",
    val checks: List<DoctorItem> = emptyList(),
    val fail: Int = 0,
    val warn: Int = 0,
    /** 全部 Linux 内核命名空间的探测结果与需求分类（需要 / 可忽略 / 不需要）。 */
    val namespaces: List<NamespaceStatus> = emptyList(),
    @SerialName("cgroup_isolation") val cgroupIsolation: CgroupIsolationStatus? = null,
    val uml: UMLStatus? = null,
)

@Serializable
data class Share(
    val host: String = "",
    val guest: String = "",
)

/**
 * 单个实例的隔离与限额状态（abox ps -j 每行、status -j 的 isolation 字段）。
 *
 * 字段名与 Go 侧 inst.Isolation 一致。
 */
@Serializable
data class InstanceIsolation(
    /** 实例 cgroup 的落点；空表示没建起来。 */
    val cgroup: String = "",
    /** 跨 cgroup 的进程操作拦截层有没有装上。 */
    val guard: Boolean = false,
    /** 没装上（或退让）时的原因。 */
    val reason: String = "",
    /** CFS 时间配额（微秒）；0 表示没生效。 */
    @SerialName("cpu_quota") val cpuQuota: Long = 0,
    /** cpuset 限核集合，如 "0-6"；空表示没限。 */
    @SerialName("cpu_cpuset") val cpuCpuset: String = "",
    /** uclamp 单任务封顶，如 "90%"；空表示没设。 */
    @SerialName("cpu_uclamp") val cpuUclamp: String = "",
    /** CPU 限额整体没生效时的原因。 */
    @SerialName("cpu_limit_note") val cpuLimitNote: String = "",
)

/** 一条 -fd 端口映射：Android 宿主监听 host 端口，转发到容器 guest 端口。 */
@Serializable
data class PortMap(
    val host: Int = 0,
    val guest: Int = 0,
)

/** abox ps -j 的一行（inst.Meta 里界面要用的字段）。 */
@Serializable
data class InstanceRow(
    val name: String = "",
    val image: String = "",
    val shell: String = "",
    val net: String = "",
    val shares: List<Share> = emptyList(),
    val dns: List<String> = emptyList(),
    /** -fd 声明的对外暴露端口：局域网放行名单，未声明的一律拒绝访问。 */
    val ports: List<Int> = emptyList(),
    /** -fd 完整端口映射（宿主端口 → 容器端口）；老二进制没有该字段时回退到 ports。 */
    @SerialName("port_map") val portMap: List<PortMap> = emptyList(),
    /** 全局开放网络（--open-net）：跳过端口拦截，局域网可访问容器里全部端口。 */
    @SerialName("open_net") val openNet: Boolean = false,
    /** 硬件连接（--open-dev）：把 Android 的 /dev 绑定进容器 /dev；默认关闭。 */
    @SerialName("open_dev") val openDev: Boolean = false,
    /** 运行模式：uml 或 chroot；老实例没有这个字段，按类 chroot 处理。 */
    val mode: String = "",
    /** 使用发行版原版服务管理器（arun 休息，不参与服务管理）。 */
    @SerialName("native_init") val nativeInit: Boolean = false,
    /** UML 客户机内存（MiB）与 CPU 核数；重启无方案时按实例记录兜底重建。 */
    @SerialName("mem_mb") val memMb: Int = 0,
    val cpus: Int = 0,
    /** 共享 Android swap（uml_swap）；老实例没有这个字段，按默认开启处理。 */
    @SerialName("uml_swap") val umlSwap: Boolean = true,
    // 实例记录的默认用户；重启时要带回去，否则一次重启就把 -u 抹成 root
    val user: String = "",
    val state: String = "",
    /** 自启命令（--exec 存进 meta 的那份）；空列表表示走容器里的 /etc/abox.init.d。 */
    val init: List<String> = emptyList(),
    @SerialName("no_init") val noInit: Boolean = false,
    @SerialName("last_error") val lastError: String = "",
    @SerialName("degrade_note") val degradeNote: String = "",
    @SerialName("created_at") val createdAt: String = "",
    @SerialName("updated_at") val updatedAt: String = "",
    val home: String = "",
    /**
     * 该实例的隔离与限额状态。
     * null 表示设备上的 abox 二进制是旧版、没有这个字段——那时别猜，只显示状态。
     */
    val isolation: InstanceIsolation? = null,
)

/** 容器内一条命令采集到的发行版/运行时信息（详情页的 fastfetch 风格数据）。 */
data class ContainerInfo(
    val os: String = "",
    val kernel: String = "",
    val arch: String = "",
    val host: String = "",
    val user: String = "",
    val shell: String = "",
    val uptimeSec: Long = 0,
    val cpu: String = "",
    val cores: Int = 0,
    val memTotalKb: Long = 0,
    val memAvailKb: Long = 0,
    /** 容器里的包管理器名称，如 dpkg / apk / pacman / rpm。 */
    val pkgManager: String = "",
    /** 已安装软件包数量；读不到时为 0。 */
    val pkgCount: Long = 0,
)

/** 环境总览：欢迎页与状态首页共用。 */
data class EnvSummary(
    var aboxPath: String = "",
    var found: Boolean = false,
    var version: String = "",
    var error: String = "",
    var runnable: Boolean? = null,
    var suggest: String = "",
    var running: Int = 0,
    var total: Int = 0,
)

/** 新建容器请求：只支持目录模式（-r），压缩包先经 unpackRootfs 变成目录。 */
@Serializable
data class StartRequest(
    val name: String = "",
    val source: String = "",
    val net: Boolean = false,
    val shares: List<String> = emptyList(),
    val dns: String = "",
    val shell: String = "",
    // 容器内默认用户（abox start -u）；空就是 root。
    val user: String = "",
    // 对外暴露的端口（abox start -fd），逗号分隔的原始输入；空就是不声明。
    val ports: String = "",
    // 全局开放网络（abox start --open-net）：跳过端口拦截，局域网可访问全部端口。
    val openNet: Boolean = false,
    // 硬件连接（abox start --open-dev）：把 Android 的 /dev 绑定进容器 /dev；默认关闭。
    val openDev: Boolean = false,
    // User-Mode Linux 模式（abox start --uml）；默认关闭。
    val uml: Boolean = false,
    // 使用发行版原版服务管理器（abox start --native-init）；arun 休息，默认关闭。
    val nativeInit: Boolean = false,
    // UML 客户机内存（abox start --mem，单位 MiB）；0 表示用默认 512M，仅 UML 有效。
    val memMb: Int = 0,
    // UML 客户机 CPU 核数（abox start --cpus → ncpus=）；0 表示由 SMP 内核自动决定，仅 UML 有效。
    val cpus: Int = 0,
    // 共享 Android swap（abox start --uml-swap）；默认开启，仅 UML 有效。
    val umlSwap: Boolean = true,
    /** 自启命令（abox start -x），一行一条，顺序就是执行顺序。
     *  留空 = 不声明，改由容器里的 /etc/abox.init.d 决定——所以「空」是有意义的状态。 */
    val init: String = "",
)

@Serializable
data class DirEntry(
    val name: String = "",
    val isDir: Boolean = false,
)

data class DirListing(val path: String, val entries: List<DirEntry>)

/** abox status -n <name> -j 之外，界面还想要会话列表；结构原样透传。 */
typealias InstanceDetail = kotlinx.serialization.json.JsonObject

/** arun 的一个服务（`arun ls -j` 的 services 数组元素）。 */
@Serializable
data class ServiceRow(
    val name: String = "",
    val state: String = "",
    val pid: Int = 0,
    val up: String = "",
    val exits: Int = 0,
    @SerialName("last_code") val lastCode: Int = 0,
    @SerialName("last_signal") val lastSignal: String = "",
    @SerialName("next_retry") val nextRetry: String = "",
    /** 服务自己的运行账号（定义里的 user）；空就是容器默认身份。 */
    val user: String = "",
    /** 按需拉起的监听地址；非空表示这个服务平时不跑，等第一个连接。 */
    val listen: List<String> = emptyList(),
    /** 定义里有 down 标记。为 true 且 state=running 就是「有人手动起的」，不是没停用。 */
    val down: Boolean = false,
    val restart: String = "",
    val log: String = "",
)

