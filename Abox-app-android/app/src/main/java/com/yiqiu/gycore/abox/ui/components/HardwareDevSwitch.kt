package com.yiqiu.gycore.abox.ui.components

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.yiqiu.gycore.abox.R

/**
 * 硬件连接开关（容器 `--open-dev`）+ 打开前的风险确认。
 *
 * 打开硬件连接会把 Android 的 `/dev` 绑进容器，容器里的 root 能直接看到块设备与
 * 硬件节点，误操作有黑砖风险——所以开关从关到开必须先过一道确认浮窗，取消就保持关闭；
 * 从开到关不拦。新建/编辑容器页与设置页的默认值共用这个组件，避免两处口径漂移。
 */
@Composable
fun HardwareDevSwitch(
    checked: Boolean,
    onCheckedChange: (Boolean) -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    label: String = stringResource(R.string.containers_f_dev_title),
    titleFirst: Boolean = false,
) {
    var asking by remember { mutableStateOf(false) }

    val onSwitch: (Boolean) -> Unit = { want ->
        if (want && !checked) {
            asking = true
        } else {
            onCheckedChange(want)
        }
    }

    if (titleFirst) {
        Row(
            modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(label, style = MaterialTheme.typography.bodyMedium, modifier = Modifier.weight(1f))
            AnimatedSwitch(checked = checked, onCheckedChange = onSwitch, enabled = enabled)
        }
    } else {
        Row(
            modifier,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            AnimatedSwitch(checked = checked, onCheckedChange = onSwitch, enabled = enabled)
            Text(label, style = MaterialTheme.typography.bodyMedium)
        }
    }

    if (asking) {
        AlertDialog(
            onDismissRequest = { asking = false },
            properties = dialogStayOpen(),
            title = { Text(stringResource(R.string.containers_dev_warn_title)) },
            text = { Text(stringResource(R.string.containers_dev_warn_body)) },
            confirmButton = {
                AnimatedButton(onClick = {
                    asking = false
                    onCheckedChange(true)
                }) { Text(stringResource(R.string.containers_dev_warn_confirm)) }
            },
            dismissButton = {
                AnimatedTextButton(onClick = { asking = false }) {
                    Text(stringResource(R.string.containers_cancel))
                }
            },
        )
    }
}
