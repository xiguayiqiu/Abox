package com.yiqiu.gycore.abox.profile

import android.content.Context
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.abox.StartRequest
import com.yiqiu.gycore.abox.core.Outcome
import com.yiqiu.gycore.abox.core.Tr
import com.yiqiu.gycore.abox.core.json
import java.io.File

/**
 * 可复用的容器启动方案（别名 + 来源 + 选项），实现「创建后一键启动」。
 * 文件名与键结构与 Wails 版 profiles.json 相同，覆盖安装后方案不丢。
 */
class ProfileStore(context: Context, private val tr: Tr) {

    private val file = File(context.filesDir, "profiles.json")
    private val lock = Any()
    private var list: MutableList<StartRequest>? = null

    private fun loadLocked(): MutableList<StartRequest> {
        var l = list
        if (l == null) {
            l = runCatching {
                if (file.isFile) {
                    json.decodeFromString(kotlinx.serialization.builtins.ListSerializer(StartRequest.serializer()), file.readText())
                        .toMutableList()
                } else {
                    mutableListOf()
                }
            }.getOrDefault(mutableListOf())
            list = l
        }
        return l
    }

    fun list(): List<StartRequest> = synchronized(lock) { loadLocked().toList() }

    fun save(req: StartRequest): Outcome<List<StartRequest>> {
        if (req.name.isBlank() || req.source.isBlank()) {
            return Outcome.fail(tr[R.string.profile_name_source_required])
        }
        synchronized(lock) {
            val l = loadLocked()
            val i = l.indexOfFirst { it.name == req.name }
            if (i >= 0) l[i] = req else l.add(req)
            val err = persistLocked() ?: return Outcome.ok(l.toList())
            return Outcome.fail(tr[R.string.common_save_failed, err])
        }
    }

    fun delete(name: String): Outcome<List<StartRequest>> {
        synchronized(lock) {
            val l = loadLocked()
            val removed = l.removeAll { it.name == name }
            if (!removed) return Outcome.fail(tr[R.string.profile_not_found])
            val err = persistLocked() ?: return Outcome.ok(l.toList())
            return Outcome.fail(tr[R.string.profile_delete_failed, err])
        }
    }

    fun find(name: String): StartRequest? = synchronized(lock) { loadLocked().firstOrNull { it.name == name } }

    /** 返回 null 表示写成功；否则是异常文本。 */
    private fun persistLocked(): String? = runCatching {
        file.parentFile?.mkdirs()
        file.writeText(json.encodeToString(kotlinx.serialization.builtins.ListSerializer(StartRequest.serializer()), loadLocked()))
    }.exceptionOrNull()?.message
}
