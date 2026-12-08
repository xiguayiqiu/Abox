package com.yiqiu.gycore.abox.cloud

import kotlinx.serialization.Serializable

/**
 * 解析出的可下载镜像。字段对齐 cloudservice.go 的 CloudImage JSON tag
 * （url / build / arch / variant / size）——CloudRepo.vue 详情页展示的就是这五项，
 * 没有 name / series / distro（那两个由调用方自己持有）。
 */
@Serializable
data class RemoteImage(
    val url: String = "",
    val build: String = "",
    val arch: String = "",
    val variant: String = "",
    val size: Long = 0,
)

/**
 * 云仓库下载进度事件。字段对齐 cloudservice.go 的 CloudProgress JSON tag：
 * 第一个字段是 name（任务名，sanitize 后的落盘名），不是 dist；
 * phase 取值 fetching / downloading / done / error。
 */
@Serializable
data class CloudProgress(
    val name: String = "",
    val phase: String = "",
    val done: Long = 0,
    val total: Long = 0,
    val url: String = "",
    val path: String = "",
    val error: String = "",
)
