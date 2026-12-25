package com.yiqiu.gycore.abox.ui.components

import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import com.yiqiu.gycore.abox.R

/** UML 模式开关 + 开启前的性能牺牲确认。 */
@Composable
fun UmlSwitch(
    checked: Boolean,
    onCheckedChange: (Boolean) -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
) {
    var asking by remember { mutableStateOf(false) }

    val onSwitch: (Boolean) -> Unit = { want ->
        if (want && !checked) {
            asking = true
        } else {
            onCheckedChange(want)
        }
    }

    ExpressiveSwitchRow(
        title = stringResource(R.string.containers_f_uml_title),
        checked = checked,
        onCheckedChange = onSwitch,
        modifier = modifier,
        enabled = enabled,
    )

    if (asking) {
        AlertDialog(
            onDismissRequest = { asking = false },
            properties = dialogStayOpen(),
            title = { Text(stringResource(R.string.containers_uml_warn_title)) },
            text = { Text(stringResource(R.string.containers_uml_warn_body)) },
            confirmButton = {
                AnimatedButton(onClick = {
                    asking = false
                    onCheckedChange(true)
                }) { Text(stringResource(R.string.containers_uml_warn_confirm)) }
            },
            dismissButton = {
                AnimatedTextButton(onClick = { asking = false }) {
                    Text(stringResource(R.string.containers_cancel))
                }
            },
        )
    }
}
