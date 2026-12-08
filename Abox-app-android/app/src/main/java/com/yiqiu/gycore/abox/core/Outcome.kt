package com.yiqiu.gycore.abox.core

/** 服务层统一返回：对应 Wails 版 Go 侧的 Result，前端按 ok / data / error / message 分支。 */
class Outcome<T>(
    val ok: Boolean,
    val data: T? = null,
    val message: String? = null,
    val error: String? = null,
    val exitCode: Int = 0,
) {
    companion object {
        fun <T> ok(data: T?, message: String? = null): Outcome<T> = Outcome(true, data, message)
        fun <T> message(text: String): Outcome<T> = Outcome(true, null, text)
        fun <T> fail(error: String, code: Int = -1, data: T? = null): Outcome<T> =
            Outcome(false, data, error = error, exitCode = code)
    }
}
