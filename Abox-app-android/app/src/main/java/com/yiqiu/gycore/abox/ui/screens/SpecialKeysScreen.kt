package com.yiqiu.gycore.abox.ui.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.Delete
import androidx.compose.material.icons.filled.Edit
import androidx.compose.material.icons.filled.KeyboardArrowDown
import androidx.compose.material.icons.filled.KeyboardArrowUp
import androidx.compose.material3.AlertDialog
import com.yiqiu.gycore.abox.ui.AdaptiveScrollColumn
import com.yiqiu.gycore.abox.ui.components.AnimatedButton
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import com.yiqiu.gycore.abox.ui.components.AnimatedIconButton
import androidx.compose.material3.MaterialTheme
import com.yiqiu.gycore.abox.ui.components.AnimatedOutlinedButton
import com.yiqiu.gycore.abox.ui.components.fieldFeedback
import androidx.compose.material3.OutlinedTextField
import com.yiqiu.gycore.abox.ui.components.AboxGlassScaffold
import androidx.compose.material3.Text
import com.yiqiu.gycore.abox.ui.components.AnimatedTextButton
import com.yiqiu.gycore.abox.ui.components.AboxGlassTopBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.yiqiu.gycore.abox.R
import com.yiqiu.gycore.abox.SpecialKeysHelpActivity
import com.yiqiu.gycore.abox.terminal.SpecialKey
import com.yiqiu.gycore.abox.terminal.SpecialKeys
import com.yiqiu.gycore.abox.terminal.TermPrefs
import com.yiqiu.gycore.abox.ui.components.MCard
import com.yiqiu.gycore.abox.ui.components.Mono
import com.yiqiu.gycore.abox.ui.components.dialogStayOpen

/** 弹窗的目标：[index] 是那颗键在表里的下标，-1 表示新增（追加到表尾）。 */
private data class EditTarget(val index: Int, val key: SpecialKey?)

/**
 * 特殊按键编辑页：列当前键位，逐行上移/下移/编辑/删除，底部添加与恢复默认。
 *
 * 数据只有一份，就是 `TermPrefs.specialKeys` 里那个 JSON 串（见 [SpecialKeys]）。每次改动
 * 先落盘再更新界面状态——这页没有「保存」按钮，返回手势就是离开，攒着等返回键保存
 * 只会让人怀疑改没改上。`:terminal` 在 onResume 重读这张表，所以切回终端就生效。
 *
 * 行不画成「每 7 颗一行」：换行是终端那侧 [SpecialKeys.PER_ROW] 的事，这里列成一列
 * 才好放四个动作，也把顺序问题（就是列表顺序）说得最直接。
 */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)
@Composable
fun SpecialKeysScreen(onBack: () -> Unit, modifier: Modifier = Modifier) {
    val context = LocalContext.current
    val prefs = remember(context) { TermPrefs(context) }

    // TermPrefs 不可观察，进页面时把表抄进 Compose 状态当唯一显示源
    var keys by remember { mutableStateOf(SpecialKeys.decode(prefs.specialKeys)) }
    var editing by remember { mutableStateOf<EditTarget?>(null) }
    var resetOpen by remember { mutableStateOf(false) }

    /** 唯一的写盘出口：先写偏好再换状态，界面永远不会显示一个盘上没有的表。 */
    fun persist(next: List<SpecialKey>) {
        prefs.specialKeys = SpecialKeys.encode(next)
        keys = next
    }

    AboxGlassScaffold(
        topBar = {
            AboxGlassTopBar(
                title = { Text(stringResource(R.string.special_keys_title)) },
                navigationIcon = {
                    AnimatedIconButton(onClick = onBack) {
                        Icon(Icons.AutoMirrored.Filled.ArrowBack, stringResource(R.string.common_back))
                    }
                },
                actions = {
                    AnimatedIconButton(onClick = { context.startActivity(SpecialKeysHelpActivity.intent(context)) }) {
                        Icon(
                            painterResource(R.drawable.ic_help),
                            stringResource(R.string.keymap_title),
                        )
                    }
                },
            )
        },
        modifier = modifier,
    ) { insets ->
        AdaptiveScrollColumn(
            modifier = Modifier.padding(insets),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            MCard(title = stringResource(R.string.special_keys_group_keys, keys.size)) {
                Text(
                    stringResource(R.string.special_keys_intro),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.padding(bottom = 6.dp),
                )
                if (keys.isEmpty()) {
                    // 空表存下去也没用：decode 会把它退回 DEFAULT，界面上一条都不剩反而像坏了
                    Text(
                        stringResource(R.string.special_keys_empty),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.error,
                    )
                }
                keys.forEachIndexed { i, k ->
                    if (i > 0) KeyDivider()
                    KeyRow(
                        index = i,
                        total = keys.size,
                        key = k,
                        onMove = { delta -> persist(keys.moved(i, delta)) },
                        onEdit = { editing = EditTarget(i, k) },
                        onDelete = { persist(keys.filterIndexed { j, _ -> j != i }) },
                    )
                }
            }

            // 两个按钮并排在小屏上会挤，交给 FlowRow 换行
            FlowRow(
                Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                AnimatedButton(onClick = { editing = EditTarget(-1, null) }) {
                    Text(stringResource(R.string.special_keys_add))
                }
                AnimatedOutlinedButton(onClick = { resetOpen = true }) {
                    Text(stringResource(R.string.special_keys_reset))
                }
            }
        }
    }

    editing?.let { target ->
        KeyEditorDialog(
            initial = target.key,
            onDismiss = { editing = null },
            onSave = { k ->
                persist(
                    if (target.index >= 0) keys.toMutableList().also { it[target.index] = k }
                    else keys + k,
                )
                editing = null
            },
        )
    }

    if (resetOpen) {
        AlertDialog(
            onDismissRequest = { resetOpen = false },
            properties = dialogStayOpen(),
            title = { Text(stringResource(R.string.special_keys_reset_title)) },
            text = { Text(stringResource(R.string.special_keys_reset_body)) },
            confirmButton = {
                AnimatedButton(onClick = {
                    persist(SpecialKeys.DEFAULT)
                    resetOpen = false
                }) { Text(stringResource(R.string.special_keys_reset_confirm)) }
            },
            dismissButton = {
                AnimatedTextButton(onClick = { resetOpen = false }) {
                    Text(stringResource(R.string.special_keys_cancel))
                }
            },
        )
    }
}

/** 一颗键一行：键面文字 + 发送内容（原文，粘键/功能键就是 @xxx，文本就是转义写法），行尾四个动作。 */
@Composable
private fun KeyRow(
    index: Int,
    total: Int,
    key: SpecialKey,
    onMove: (Int) -> Unit,
    onEdit: () -> Unit,
    onDelete: () -> Unit,
) {
    Row(
        Modifier.fillMaxWidth().padding(vertical = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f)) {
            Text(
                key.label,
                style = MaterialTheme.typography.bodyLarge,
                fontWeight = FontWeight.Medium,
            )
            Mono(stringResource(R.string.special_keys_row_sends, key.payload))
            if (key.longPayload.isNotEmpty()) {
                Mono(stringResource(R.string.special_keys_row_long, key.longPayload))
            }
        }
        Row {
            AnimatedIconButton(onClick = { onMove(-1) }, enabled = index > 0) {
                Icon(Icons.Filled.KeyboardArrowUp, stringResource(R.string.special_keys_action_up))
            }
            AnimatedIconButton(onClick = { onMove(1) }, enabled = index < total - 1) {
                Icon(Icons.Filled.KeyboardArrowDown, stringResource(R.string.special_keys_action_down))
            }
            AnimatedIconButton(onClick = onEdit) {
                Icon(Icons.Filled.Edit, stringResource(R.string.special_keys_action_edit))
            }
            AnimatedIconButton(onClick = onDelete) {
                Icon(Icons.Filled.Delete, stringResource(R.string.special_keys_action_delete))
            }
        }
    }
}

/**
 * 添加/编辑弹窗：三个输入框 + 校验错误行，不放说明文字。
 *
 * 写法参考挪到 toolbar 上的帮助页（全键盘映射对照表），弹窗只留要填的东西。
 *
 * 校验只做会真出事的两条：标签与发送内容非空；`@` 开头的 payload 必须认得。
 * 认不得的 `@foo` 会被当字面文本发出 `@foo`，用户只会以为这颗键坏了，所以宁可直接拦住。
 */
@Composable
private fun KeyEditorDialog(
    initial: SpecialKey?,
    onDismiss: () -> Unit,
    onSave: (SpecialKey) -> Unit,
) {
    val uiContext = LocalContext.current
    var label by remember { mutableStateOf(initial?.label ?: "") }
    var payload by remember { mutableStateOf(initial?.payload ?: "") }
    var longPayload by remember { mutableStateOf(initial?.longPayload ?: "") }
    var error by remember { mutableStateOf<String?>(null) }
    val bodyScroll = rememberScrollState()

    /** 与 TerminalActivity.pressKey 同一套判定：粘键按值比、功能键按表里有没有这个键名比。 */
    fun unknownAt(v: String) =
        SpecialKeys.looksLikeName(v) && v !in SpecialKeys.STICKY && !SpecialKeys.FUNCTIONS.containsKey(v)

    AlertDialog(
        onDismissRequest = onDismiss,
        properties = dialogStayOpen(),
        title = {
            Text(
                if (initial == null) stringResource(R.string.special_keys_dialog_add_title)
                else stringResource(R.string.special_keys_dialog_edit_title, initial.label),
            )
        },
        text = {
            Column(
                Modifier.verticalScroll(bodyScroll),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                OutlinedTextField(
                    value = label,
                    onValueChange = { label = it; error = null },
                    label = { Text(stringResource(R.string.special_keys_field_label)) },
                    singleLine = true,
                    modifier = Modifier.fillMaxWidth().fieldFeedback(),
                )
                OutlinedTextField(
                    value = payload,
                    onValueChange = { payload = it; error = null },
                    label = { Text(stringResource(R.string.special_keys_field_payload)) },
                    singleLine = true,
                    modifier = Modifier.fillMaxWidth().fieldFeedback(),
                )
                OutlinedTextField(
                    value = longPayload,
                    onValueChange = { longPayload = it; error = null },
                    label = { Text(stringResource(R.string.special_keys_field_long_payload)) },
                    singleLine = true,
                    modifier = Modifier.fillMaxWidth().fieldFeedback(),
                )
                error?.let {
                    Text(
                        it,
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.error,
                    )
                }
            }
        },
        confirmButton = {
            AnimatedButton(
                onClick = {
                    // payload 不 trim：键上带一个尾空格（"ls "）是有意的
                    val trimmed = label.trim()
                    val problem = when {
                        trimmed.isEmpty() -> uiContext.getString(R.string.special_keys_err_label)
                        payload.isEmpty() -> uiContext.getString(R.string.special_keys_err_payload)
                        unknownAt(payload) -> uiContext.getString(R.string.special_keys_err_unknown_at, payload)
                        unknownAt(longPayload) -> uiContext.getString(R.string.special_keys_err_unknown_at, longPayload)
                        else -> null
                    }
                    error = problem
                    if (problem == null) onSave(SpecialKey(trimmed, payload, longPayload))
                },
            ) { Text(stringResource(R.string.common_save)) }
        },
        dismissButton = {
            AnimatedTextButton(onClick = onDismiss) { Text(stringResource(R.string.special_keys_cancel)) }
        },
    )
}

/** 把第 [from] 颗往前后挪 [delta] 位；挪出表外原样返回（首尾那两个按钮本来也是禁用的）。 */
private fun List<SpecialKey>.moved(from: Int, delta: Int): List<SpecialKey> {
    val to = from + delta
    if (to < 0 || to >= size) return this
    return toMutableList().apply { add(to, removeAt(from)) }
}

/** 条目之间的细线：与检测页同款，只用四成透明度的 outlineVariant，别把卡片切成一格一格。 */
@Composable
private fun KeyDivider() {
    Box(
        Modifier
            .fillMaxWidth()
            .height(1.dp)
            .background(MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.45f)),
    )
}
