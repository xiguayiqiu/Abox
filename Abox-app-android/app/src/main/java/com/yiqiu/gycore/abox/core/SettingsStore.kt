package com.yiqiu.gycore.abox.core

import android.content.Context
import java.io.File
import java.io.FileOutputStream
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.Executors
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.withContext

/** 设置读写出的问题——界面要能把它摆出来，不能让它表现为「应用自己退回默认值」。 */
enum class SettingsIssue {
    /** 文件在，但解不出来（半截、被改坏）。 */
    CORRUPT,

    /** 文件在，但读不出来（I/O 报错），内容未知。 */
    UNREADABLE,

    /** 明明存过设置，文件却不见了——实测踩过：settings.json 消失，同意状态被静默重置。 */
    MISSING_AFTER_SAVE,

    /** 主文件不可用，已经从备份里捞回来了。这是好消息，但同样要留痕：说明盘上出过一次事。 */
    RECOVERED_FROM_BACKUP,

    /** 写盘失败：内存里这份仍有效，但下次启动就退回去了。 */
    SAVE_FAILED,
}

/** issue 之外带一句技术串（异常信息、文件名），排障时照着查，不用猜是哪一种。 */
data class SettingsProblem(val issue: SettingsIssue, val detail: String)

/**
 * settings.json 落在应用 filesDir——和 Wails 版 Mobile.StoragePath() 同一个位置，
 * 覆盖安装后设置不用迁移。写入串行化：多个页面并发保存会互相覆盖。
 *
 * 读盘失败过去被 runCatching 吞掉、直接退默认值，结果是「主题 / 语言 / 协议同意状态全丢且不留痕迹」，
 * 而下一次保存又把默认值当成权威盖在盘上。现在改成三条：
 * 1. 失败必留痕：sticky 的 [problem]，由界面转写进 LogBus（session = settings）并就地显示；
 * 2. 坏文件不当现状用：先试 settings.json.bak 恢复，恢复不出来才退默认值；
 * 3. 覆盖盘上内容之前一定先把它拷进 settings.json.bak，且写盘改成 tmp + rename——
 *    半截 JSON 正是「设置丢了」的成因之一。
 */
class SettingsStore(context: Context) {
    private val app = context.applicationContext
    private val file = File(app.filesDir, FILE_NAME)
    private val backup = File(app.filesDir, BACKUP_NAME)

    /**
     * 「本机存过设置」记在 SharedPreferences 里：它和 filesDir 是两个落点。
     * 只有 files/settings.json 单独不见时，才能和「正常首次启动」区分开，
     * 而「存过却不见了」正是需要留痕的那一种。
     */
    private val flags = app.getSharedPreferences("settings_meta", Context.MODE_PRIVATE)

    private val io = Executors.newSingleThreadExecutor()

    @Volatile
    private var cached: Settings? = null

    // 主界面、欢迎流程、同意页各持一份订阅，增删会发生在主线程与串行写线程上。
    private val listeners = CopyOnWriteArrayList<(Settings) -> Unit>()

    private val _problem = MutableStateFlow<SettingsProblem?>(null)
    val problem: StateFlow<SettingsProblem?> = _problem.asStateFlow()

    // 三个 Activity 都可能先后来这一口，加锁避免同一份文件被读两遍、异常被报两遍。
    @Synchronized
    fun load(): Settings {
        cached?.let { return it }
        val loaded = readFromDisk()
        cached = loaded
        return loaded
    }

    private fun readFromDisk(): Settings {
        if (!file.isFile) {
            if (!flags.getBoolean(KEY_SAVED, false)) return Settings.defaults() // 干净首启，不算异常
            recoverFromBackup()?.let {
                report(SettingsIssue.RECOVERED_FROM_BACKUP, "$FILE_NAME absent, restored from $BACKUP_NAME")
                return it
            }
            report(SettingsIssue.MISSING_AFTER_SAVE, "$FILE_NAME absent, no usable $BACKUP_NAME")
            return Settings.defaults()
        }
        val text = runCatching { file.readText() }
        if (text.isFailure) {
            // 读不动就原样保留，绝不改动盘上内容：还有救的可能性，先把现象说清楚。
            report(SettingsIssue.UNREADABLE, "read $FILE_NAME: ${text.exceptionOrNull()?.message}")
            return Settings.defaults()
        }
        val parsed = runCatching { json.decodeFromString(Settings.serializer(), text.getOrThrow()) }.getOrNull()
        if (parsed != null) {
            _problem.value = null
            return parsed
        }
        recoverFromBackup()?.let {
            report(SettingsIssue.RECOVERED_FROM_BACKUP, "$FILE_NAME unparsable, restored from $BACKUP_NAME")
            return it
        }
        report(SettingsIssue.CORRUPT, "decode $FILE_NAME failed; original file kept")
        return Settings.defaults()
    }

    private fun recoverFromBackup(): Settings? = runCatching {
        if (backup.isFile) json.decodeFromString(Settings.serializer(), backup.readText()) else null
    }.getOrNull()

    /** 界面读完提示后调一下，免得一条历史问题常驻在页面上。 */
    fun acknowledgeProblem() {
        _problem.value = null
    }

    suspend fun save(next: Settings) = withContext(Dispatchers.IO) { saveBlocking(next) }

    fun saveBlocking(next: Settings) {
        // 内存里这份立刻生效并广播出去：下一个页面 resume 时读到的必须已经是新值，
        // 不能排在串行写队列后面——否则刚点完「同意」就被要求再同意一次。
        cached = next
        listeners.toList().forEach { it(next) }
        io.submit {
            try {
                val encoded = json.encodeToString(Settings.serializer(), next)
                // 坏文件也一样留档：覆盖前拷一份出去，事后能核对到底丢了什么。
                if (file.isFile) runCatching { file.copyTo(backup, overwrite = true) }
                writeAtomically(encoded)
                // 只消掉写失败本身；读盘那条异常（丢了 / 解不出来）得留在界面上，
                // 它描述的是已经发生过的事，一次成功写入不会让它没发生过。
                if (_problem.value?.issue == SettingsIssue.SAVE_FAILED) _problem.value = null
            } catch (e: Exception) {
                // 设置写不进去不该让操作整体失败：内存里的这份仍然有效。
                // 但必须说出来——否则用户以为存好了，重启才发现退回默认值。
                report(SettingsIssue.SAVE_FAILED, "write $FILE_NAME: ${e.message ?: e.javaClass.simpleName}")
            }
        }
    }

    /** 先写临时文件再 rename：写入途中被杀掉不会留下半截 JSON。 */
    private fun writeAtomically(content: String) {
        file.parentFile?.mkdirs()
        val tmp = File(file.parentFile, "$FILE_NAME.tmp")
        FileOutputStream(tmp).use {
            it.write(content.toByteArray())
            it.flush()
            // 某些文件系统不支持 fsync，同步失败不影响本次写入。
            runCatching { it.fd.sync() }
        }
        // rename 目标已存在时部分实现会失败，先删再挪；删不掉就报错，不静默退化成直接写主文件。
        if (!tmp.renameTo(file)) {
            if (file.exists() && !file.delete()) throw IllegalStateException("cannot replace $FILE_NAME")
            if (!tmp.renameTo(file)) throw IllegalStateException("cannot rename ${tmp.name}")
        }
        flags.edit().putBoolean(KEY_SAVED, true).apply()
    }

    fun onChange(listener: (Settings) -> Unit) {
        listeners.add(listener)
    }

    /** 页面自己不用 ViewModel 观察设置时（同意页就是），销毁时要能退订，否则监听只增不减。 */
    fun removeOnChange(listener: (Settings) -> Unit) {
        listeners.remove(listener)
    }

    fun clearCache() {
        cached = null
    }

    private fun report(issue: SettingsIssue, detail: String) {
        _problem.value = SettingsProblem(issue, detail)
    }

    private companion object {
        const val FILE_NAME = "settings.json"
        const val BACKUP_NAME = "settings.json.bak"
        const val KEY_SAVED = "settingsSaved"
    }
}
