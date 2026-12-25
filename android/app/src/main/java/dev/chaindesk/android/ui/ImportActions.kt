package dev.chaindesk.android.ui

import android.content.ClipboardManager
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.unit.dp
import dev.chaindesk.android.AppState
import dev.chaindesk.android.profile.QuickExitParser

@Composable
internal fun ImportActions(
    app: AppState,
    enabled: Boolean,
    onImportText: (String) -> Unit,
    onImportQrImage: () -> Unit,
    onImportFile: () -> Unit,
    onDismissError: () -> Unit,
) {
    val context = LocalContext.current
    var showInput by remember { mutableStateOf(false) }
    var emptyClipboard by remember { mutableStateOf(false) }
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Button(
            onClick = {
                val clip = context.getSystemService(ClipboardManager::class.java)?.primaryClip
                val text = clip?.takeIf { it.itemCount > 0 }?.getItemAt(0)?.text?.toString().orEmpty()
                emptyClipboard = text.isBlank()
                if (!emptyClipboard) onImportText(text)
            },
            enabled = enabled,
            modifier = Modifier.fillMaxWidth().heightIn(min = 52.dp),
        ) { Text("从剪贴板导入") }
        if (emptyClipboard) SupportingText(SessionLabels.error("CLIPBOARD_EMPTY"))
        OutlinedButton(
            onClick = { onDismissError(); emptyClipboard = false; showInput = true },
            enabled = enabled,
            modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp),
        ) { Text(if (app.profile.sourceUrl.isBlank()) "输入链接或配置" else "查看或更换链接") }
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            OutlinedButton(
                onClick = { emptyClipboard = false; onImportQrImage() },
                enabled = enabled,
                modifier = Modifier.weight(1f).heightIn(min = 48.dp),
            ) { Text("二维码图片") }
            OutlinedButton(
                onClick = { emptyClipboard = false; onImportFile() },
                enabled = enabled,
                modifier = Modifier.weight(1f).heightIn(min = 48.dp),
            ) { Text("本地文件") }
        }
    }
    if (showInput) {
        ConnectionInputDialog(
            app = app, enabled = enabled, forExit = false, onDismiss = { showInput = false },
            onSubmit = onImportText, onClearError = onDismissError,
        )
    }
}

@Composable
internal fun ConnectionInputDialog(
    app: AppState,
    enabled: Boolean,
    forExit: Boolean,
    onDismiss: () -> Unit,
    onSubmit: (String) -> Unit,
    onClearError: () -> Unit,
) {
    // 链接和出口文本可能含令牌或密码，不写入系统保存的页面状态。
    var input by remember { mutableStateOf(if (forExit) "" else app.profile.sourceUrl) }
    var visible by remember { mutableStateOf(false) }
    var pendingRevision by remember { mutableStateOf<Long?>(null) }
    val invalidExit = forExit && input.isNotBlank() && QuickExitParser.parse(input) == null
    LaunchedEffect(app.busy, app.revision, pendingRevision) {
        val submitted = pendingRevision ?: return@LaunchedEffect
        if (!app.busy && app.revision > submitted && app.errorCode == null) onDismiss()
    }
    AlertDialog(
        onDismissRequest = { if (!app.busy) onDismiss() },
        title = { Text(if (forExit) "设置固定出口" else "导入订阅或节点") },
        text = {
            Column(
                Modifier.verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                SupportingText(
                    if (forExit) "输入地址:端口，或粘贴 SOCKS5 链接、地址:端口:账号:密码。保存后使用链式模式，所填凭证将加密保存在本机。"
                    else "可输入 HTTPS 订阅、节点分享链接、Base64 或 YAML。导入成功后会替换当前订阅。",
                )
                OutlinedTextField(
                    value = input,
                    onValueChange = { input = it; if (app.errorCode != null) onClearError() },
                    label = { Text(if (forExit) "SOCKS5 出口" else "链接或配置") },
                    singleLine = forExit,
                    maxLines = if (forExit) 1 else 4,
                    enabled = enabled,
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password, autoCorrectEnabled = false),
                    visualTransformation = if (visible) VisualTransformation.None else PasswordVisualTransformation(),
                    trailingIcon = {
                        TextButton(onClick = { visible = !visible }) { Text(if (visible) "隐藏" else "显示") }
                    },
                    modifier = Modifier.fillMaxWidth(),
                )
                if (invalidExit) Text("请检查地址和端口格式。", color = MaterialTheme.colorScheme.error)
                app.errorCode?.let { Text(SessionLabels.error(it), color = MaterialTheme.colorScheme.error) }
            }
        },
        dismissButton = { TextButton(onClick = onDismiss, enabled = !app.busy) { Text("取消") } },
        confirmButton = {
            Button(
                enabled = enabled && input.isNotBlank() && !invalidExit,
                onClick = { pendingRevision = app.revision; onSubmit(input.trim()) },
            ) { Text(if (app.busy) "处理中…" else if (forExit) "保存出口" else "导入") }
        },
    )
}
