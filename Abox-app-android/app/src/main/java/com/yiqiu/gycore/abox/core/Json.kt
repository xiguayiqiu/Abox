package com.yiqiu.gycore.abox.core

import kotlinx.serialization.json.Json

/** abox 的 -j 输出会随版本增删字段，解码一律忽略未知键、不要求键存在。 */
val json: Json = Json {
    ignoreUnknownKeys = true
    isLenient = true
    coerceInputValues = true
    explicitNulls = false
}
