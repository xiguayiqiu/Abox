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
    /** image / dir；空按 image 处理（兼容旧 meta）。 */
    val source: String = "",
    val shell: String = "",
    val net: String = "",
    val shares: List<Share> = emptyList(),
    val dns: List<String> = emptyList(),
    val state: String = "",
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
)

@Serializable
data class DirEntry(
    val name: String = "",
    val isDir: Boolean = false,
)

data class DirListing(val path: String, val entries: List<DirEntry>)

/** abox status -n <name> -j 之外，界面还想要会话列表；结构原样透传。 */
typealias InstanceDetail = kotlinx.serialization.json.JsonObject
