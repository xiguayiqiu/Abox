package com.yiqiu.gycore.abox.abox

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

/** abox check -j 的一条能力检查。 */
@Serializable
data class CheckItem(
    val name: String = "",
    val ok: Boolean = false,
    val info: String = "",
    val fix: String = "",
    /** 只影响这一种能力时标注：dir / net / source。 */
    val scope: String = "",
)

@Serializable
data class CheckResult(
    @SerialName("abox_version") val aboxVersion: String = "",
    val home: String = "",
    val checks: List<CheckItem> = emptyList(),
    val runnable: Boolean = false,
    val sources: List<String> = emptyList(),
    val network: List<String> = emptyList(),
    val suggest: String = "",
    val blocked: List<CheckItem> = emptyList(),
    val notes: List<CheckItem> = emptyList(),
    val degraded: String = "",
)

@Serializable
data class DoctorItem(
    val level: String = "",
    val name: String = "",
    val info: String = "",
    val fix: String = "",
)

@Serializable
data class DoctorResult(
    val version: String = "",
    val checks: List<DoctorItem> = emptyList(),
    val fail: Int = 0,
    val warn: Int = 0,
)

@Serializable
data class Share(
    val host: String = "",
    val guest: String = "",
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
    /** 全局开放网络（--open-net）：跳过端口拦截，局域网可访问容器里全部端口。 */
    @SerialName("open_net") val openNet: Boolean = false,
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

// ==================== 虚拟机（abox vm） ====================
// 字段名与状态值恒英文：它们是 abox 的机器面输出，界面只负责翻译给人看。

/**
 * `abox vm env -j`：设备上的 QEMU 运行时。
 *
 * found=false 时只有 found / host_arch / kvm / default / qemu_error 五项，
 * [qemuError] 是给人看的原因——没有运行时也要能正常展示，界面据此提示安装。
 */
@Serializable
data class VmEnv(
    val found: Boolean = false,
    val root: String = "",
    @SerialName("data_dir") val dataDir: String = "",
    val version: String = "",
    val arches: List<String> = emptyList(),
    @SerialName("host_arch") val hostArch: String = "",
    val kvm: Boolean = false,
    val default: String = "",
    /** 运行时是否带 virtio-9p（目录共享）。 */
    val virtfs: Boolean = false,
    @SerialName("qemu_error") val qemuError: String = "",
)

/** 一条端口映射：宿主端口 → 客户机端口（QEMU 用户态网络的 hostfwd）。 */
@Serializable
data class VmPort(
    val host: Int = 0,
    val guest: Int = 0,
    val proto: String = "tcp",
) {
    /** 与 `abox vm start -p` 的取值同一个写法：宿主端口:客户机端口[:协议]。 */
    fun spec(): String = "$host:$guest:$proto"
}

/** `abox vm ps -j` 的一行（Go 侧 vm.Meta 里界面要用的字段）。 */
@Serializable
data class VmRow(
    val name: String = "",
    /** running / stopped / stale：stale 表示登记着 running 但进程已经不在了。 */
    val state: String = "",
    val arch: String = "",
    /** tcg / kvm。 */
    val accel: String = "",
    val image: String = "",
    val format: String = "",
    /** 安装 ISO；非空时启动先从光盘引导。 */
    val iso: String = "",
    @SerialName("mem_mb") val memMB: Int = 0,
    val cpus: Int = 0,
    val ports: List<VmPort> = emptyList(),
    /** 为真时映射端口绑 0.0.0.0（局域网可访问），否则只绑 127.0.0.1。 */
    val lan: Boolean = false,
    /** 是否开了 VNC 桌面（绑 0.0.0.0，局域网全局可访问）。 */
    val vnc: Boolean = false,
    /** VNC 端口（5900+display），没开时为 0；局域网用 IP:端口 连接。 */
    @SerialName("vnc_port") val vncPort: Int = 0,
    /** 芯片组：q35 / pc / virt（空 = 架构默认）。 */
    val machine: String = "",
    /** 网卡：virtio / e1000 / e1000e / rtl8139 / none。 */
    val nic: String = "",
    /** 声卡：none / hda / ac97 / virtio。 */
    val sound: String = "",
    /** 经 9p 共享给客户机的宿主目录；空表示不共享。 */
    val share: String = "",
    /** 是否挂 usb-tablet 绝对坐标指针。 */
    val tablet: Boolean = false,
    val pid: Int = 0,
    @SerialName("created_at") val createdAt: String = "",
    @SerialName("last_error") val lastError: String = "",
)

/** `abox vm status -n <别名> -j`：meta 原样 + 以进程为准的状态 + QMP 问到的客户机状态。 */
@Serializable
data class VmStatus(
    val meta: VmRow = VmRow(),
    val state: String = "",
    @SerialName("guest_status") val guestStatus: String = "",
)

/** 启动一台虚拟机的请求；提交前由 AboxCli 按 Go 侧同一套规则校验。 */
data class VmStartRequest(
    val name: String = "",
    val image: String = "",
    /** 安装 ISO：非空时挂光驱并从光盘引导；已有系统的磁盘留空。 */
    val iso: String = "",
    /** 仅创建时生效：image 指向的文件不存在时按这个容量新建空白磁盘。 */
    val diskSize: String = "",
    /** auto / x86_64 / aarch64；auto 交给 abox 按镜像名与设备能力判定。 */
    val arch: String = "auto",
    val memMB: Int = 1024,
    val cpus: Int = 2,
    val ports: List<VmPort> = emptyList(),
    /** true = 映射端口绑 0.0.0.0（局域网可访问）。默认 false，只绑 127.0.0.1。 */
    val lan: Boolean = false,
    /** true = 开 VNC 桌面（绑 0.0.0.0，局域网任意客户端可用 IP:端口 连接）。 */
    val vnc: Boolean = false,
    /** 设备模拟：空/auto 用默认；取值与 Go 侧 Normalize* 一致。 */
    val machine: String = "auto",
    val nic: String = "auto",
    val sound: String = "none",
    /** 9p 共享目录；空表示不共享。 */
    val share: String = "",
    /** usb-tablet 绝对坐标指针（新虚拟机默认开）。 */
    val tablet: Boolean = true,
    /**
     * 可选的 root 密码：给了就生成 cloud-init 种子盘（官方云镜像第一次开机生效）。
     * 为空表示不生成，适合镜像里已经准备好了账号的情况。
     */
    val rootPassword: String = "",
)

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


/** 修改已有虚拟机的请求；null 表示该项不改，ports 非空时整体替换。 */
data class VmEditRequest(
    val name: String,
    val memMB: Int? = null,
    val cpus: Int? = null,
    val arch: String? = null,
    val image: String? = null,
    /** 新的安装 ISO；null = 不改，空串由 clearIso 表达。 */
    val iso: String? = null,
    /** true = 收回安装 ISO（系统已装好，改从磁盘引导）。 */
    val clearIso: Boolean = false,
    val ports: List<VmPort>? = null,
    val clearPorts: Boolean = false,
    val lan: Boolean? = null,
    val vnc: Boolean? = null,
    val machine: String? = null,
    val nic: String? = null,
    val sound: String? = null,
    val share: String? = null,
    val clearShare: Boolean = false,
    val tablet: Boolean? = null,
)
