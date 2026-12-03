package dev.chaindesk.android.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.unit.dp
import dev.chaindesk.android.AppState
import dev.chaindesk.android.profile.ProfileData
import dev.chaindesk.android.profile.QuickExitParser
import dev.chaindesk.android.session.SessionPhase
import dev.chaindesk.android.session.SessionState

@Composable
internal fun ProfileScreen(
    app: AppState,
    session: SessionState,
    editor: ProfileEditor,
    onImportFile: () -> Unit,
    onImportUrl: (String) -> Unit,
    onSaveProfile: (ProfileData) -> Unit,
    onSelectFront: (String) -> Unit,
    onExcludeFront: (String, Boolean) -> Unit,
    onForgetCredentials: () -> Unit,
    onResetProfile: () -> Unit,
    onDismissError: () -> Unit,
) {
    val profile = editor.draft
    val isSingleHop = profile.topologyMode == "single"
    val editable = app.loaded && !app.busy && !session.active
    val canSwitch = app.loaded && !app.busy && (!session.active || session.tunCaptured && session.phase in setOf(SessionPhase.Connected, SessionPhase.Degraded, SessionPhase.RecoveryRequired))
    val selectedId = if (session.active) session.frontId else app.profile.selectedFrontId
    var showPassword by remember { mutableStateOf(false) }
    var showUrl by remember { mutableStateOf(false) }
    var confirmReset by remember { mutableStateOf(false) }
    var quickExitInput by remember { mutableStateOf("") }
    var quickExitError by remember { mutableStateOf<String?>(null) }

    LazyColumn(
        modifier = Modifier.fillMaxSize().imePadding(),
        contentPadding = PaddingValues(horizontal = 20.dp, vertical = 16.dp),
        verticalArrangement = Arrangement.spacedBy(16.dp),
    ) {
        item {
            ScreenHeading(
                "订阅与配置",
                if (session.active) "连接期间配置为只读保护状态，可先断开再修改订阅或落地参数。"
                else "导入机场订阅或配置链式落地，修改完成后点击「保存配置」即可。",
            )
        }
        app.errorCode?.let { code -> item { ErrorNotice(code, onDismissError) } }
        editor.errorCode?.let { code -> item { ErrorNotice(code) } }

        item {
            Section("远程订阅与本地配置文件") {
                SupportingText(
                    if (app.nodes.isEmpty()) "尚未导入订阅。支持 Clash / Mihomo YAML、Base64 与多协议 URI，最多 10 MiB。"
                    else "已导入 ${app.nodes.size} 个去重节点，其中 ${app.nodes.count { it.rejection.isEmpty() && it.id !in app.profile.excludedFrontIds }} 个可用。",
                )
                OutlinedTextField(
                    value = editor.subscriptionUrl,
                    onValueChange = { editor.subscriptionUrl = it },
                    label = { Text("HTTPS 远程订阅链接") },
                    singleLine = true,
                    enabled = editable,
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri),
                    visualTransformation = if (showUrl) VisualTransformation.None else PasswordVisualTransformation(),
                    trailingIcon = {
                        TextButton(onClick = { showUrl = !showUrl }, enabled = editable) {
                            Text(if (showUrl) "隐藏" else "显示")
                        }
                    },
                    modifier = Modifier.fillMaxWidth(),
                )
                Button(
                    onClick = { onImportUrl(editor.subscriptionUrl.trim()) },
                    enabled = editable && editor.subscriptionUrl.trim().startsWith("https://", ignoreCase = true),
                    modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp),
                ) {
                    Text(if (app.profile.sourceUrl.isEmpty()) "拉取远程订阅" else "更新远程订阅")
                }
                OutlinedButton(
                    onClick = onImportFile,
                    enabled = editable,
                    modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp),
                ) {
                    Text("从本地导入 YAML / 订阅文件")
                }
            }
        }

        item {
            Section("拓扑运行模式") {
                ChoiceRow(
                    title = "普通单跳全能直连 (Single-Hop)",
                    description = "无需填写静态 SOCKS5 出口，直接通过所选节点（Mihomo / Xray 双核自动调度）出站。",
                    selected = isSingleHop,
                    enabled = editable,
                ) {
                    editor.update(profile.copy(topologyMode = "single"))
                }
                ChoiceRow(
                    title = "固定出口链式两跳 (Chain-Hop)",
                    description = "流量先经前置代理节点加密中转，再由下方指定的静态 SOCKS5 出口统一落地。",
                    selected = !isSingleHop,
                    enabled = editable,
                ) {
                    editor.update(profile.copy(topologyMode = "chain"))
                }
            }
        }

        item {
            val exitEditorContent: @Composable androidx.compose.foundation.layout.ColumnScope.() -> Unit = {
                Row(
                    Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    OutlinedTextField(
                        value = quickExitInput,
                        onValueChange = {
                            quickExitInput = it
                            quickExitError = null
                        },
                        label = { Text("一键粘贴（ip:端口:账号:密码）") },
                        singleLine = true,
                        enabled = editable,
                        modifier = Modifier.weight(1f),
                    )
                    OutlinedButton(
                        onClick = {
                            val parsed = QuickExitParser.parse(quickExitInput)
                            if (parsed == null) {
                                quickExitError = "格式无法识别，支持 ip:端口:账号:密码 或 socks5://账号:密码@ip:端口"
                            } else {
                                val hasAuth = parsed.username.isNotEmpty() || parsed.password.isNotEmpty()
                                editor.portInput = parsed.port.toString()
                                editor.update(
                                    profile.copy(
                                        topologyMode = "chain",
                                        exitHost = parsed.host,
                                        exitAuthenticationRequired = hasAuth,
                                        exitUsername = parsed.username,
                                        exitPassword = parsed.password,
                                        rememberCredentials = hasAuth,
                                    ),
                                )
                                quickExitInput = ""
                                quickExitError = null
                            }
                        },
                        enabled = editable && quickExitInput.isNotBlank(),
                    ) {
                        Text("识别填入")
                    }
                }
                quickExitError?.let { SupportingText(it) }
                OutlinedTextField(
                    value = profile.exitHost,
                    onValueChange = { editor.update(profile.copy(exitHost = it)) },
                    label = { Text("出口 IPv4 或域名") },
                    supportingText = { Text(if (isSingleHop) "普通模式无需填写" else "填写主机名或 IP，不含协议与端口") },
                    singleLine = true,
                    enabled = editable,
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri),
                    modifier = Modifier.fillMaxWidth(),
                )
                OutlinedTextField(
                    value = editor.portInput,
                    onValueChange = { editor.portInput = it },
                    label = { Text("出口端口") },
                    supportingText = { Text("1–65535") },
                    singleLine = true,
                    enabled = editable,
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                    modifier = Modifier.fillMaxWidth(),
                )
                ToggleRow("用户名与密码认证", "无认证出口请关闭", profile.exitAuthenticationRequired, editable) { enabledAuth ->
                    editor.update(
                        profile.copy(
                            exitAuthenticationRequired = enabledAuth,
                            rememberCredentials = if (enabledAuth) true else false,
                        ),
                    )
                }
                if (profile.exitAuthenticationRequired) {
                    OutlinedTextField(
                        value = profile.exitUsername,
                        onValueChange = { editor.update(profile.copy(exitUsername = it)) },
                        label = { Text("出口用户名") },
                        singleLine = true,
                        enabled = editable,
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Text, autoCorrectEnabled = false),
                        modifier = Modifier.fillMaxWidth(),
                    )
                    OutlinedTextField(
                        value = profile.exitPassword,
                        onValueChange = { editor.update(profile.copy(exitPassword = it)) },
                        label = { Text("出口密码") },
                        singleLine = true,
                        enabled = editable,
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password, autoCorrectEnabled = false),
                        visualTransformation = if (showPassword) VisualTransformation.None else PasswordVisualTransformation(),
                        trailingIcon = {
                            TextButton(onClick = { showPassword = !showPassword }, enabled = editable) {
                                Text(if (showPassword) "隐藏" else "显示")
                            }
                        },
                        modifier = Modifier.fillMaxWidth(),
                    )
                    ToggleRow("记住出口凭证", "使用系统硬件密钥加密长效保存", profile.rememberCredentials, editable) {
                        editor.update(profile.copy(rememberCredentials = it))
                    }
                }
                OutlinedTextField(
                    value = profile.expectedIpv4,
                    onValueChange = { editor.update(profile.copy(expectedIpv4 = it)) },
                    label = { Text("预期出口 IPv4 锁定校验（可选）") },
                    supportingText = { Text("留空则仅展示出口 IP；填写后若出口不符将阻止连接") },
                    singleLine = true,
                    enabled = editable,
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal),
                    modifier = Modifier.fillMaxWidth(),
                )
            }
            if (isSingleHop) {
                ExpandableSection(
                    title = "固定 SOCKS5 出口（普通模式无需填写）",
                    subtitle = "仅「链式落地」模式需要填写",
                    initiallyExpanded = false,
                    content = exitEditorContent,
                )
            } else {
                Section("固定 SOCKS5 出口（链式模式）", content = exitEditorContent)
            }
        }

        item {
            Section("路由分流与健康监测") {
                ChoiceRow("国内直连 + 海外代理", "按随包 GeoIP / GeoSite 规则直连中国大陆地址，其余海外流量走加密隧道。", profile.preset == "chinaDirect", editable && !app.ruleError) {
                    editor.update(profile.copy(preset = "chinaDirect"))
                }
                ChoiceRow("全局代理", "除局域网与本地回环地址外，受管流量全部经加密隧道转发。", profile.preset == "allProxy", editable) {
                    editor.update(profile.copy(preset = "allProxy"))
                }
                if (app.ruleError) SupportingText("随包规则暂不可用，国内直连暂不可选。")
                ToggleRow("连接失败自动轮询备选节点", "从当前所选节点起最多自动尝试 3 个未排除候选节点。", profile.automaticFront, editable) {
                    editor.update(profile.copy(automaticFront = it))
                }
                ToggleRow("后台会话健康自检", "连接期间定期无感检测链路可达性，连续 3 次异常后触发保护降级。", profile.healthMonitoring, editable) {
                    editor.update(profile.copy(healthMonitoring = it))
                }
                Button(
                    onClick = { editor.validatedProfile()?.let(onSaveProfile) },
                    enabled = editable && app.nodes.isNotEmpty(),
                    modifier = Modifier.fillMaxWidth().heightIn(min = 52.dp),
                ) {
                    Text("保存链路配置")
                }
            }
        }

        item {
            ScreenHeading(
                "节点列表 (${app.nodes.size})",
                if (app.nodes.isEmpty()) "导入订阅后节点将在此展示。" else "点击卡片即可切换所选节点；被排除节点不参与自动轮询。",
            )
        }
        items(app.nodes, key = { it.id }) { node ->
            FrontNodeRow(
                node = node,
                selected = node.id == selectedId,
                excluded = node.id in app.profile.excludedFrontIds,
                selectionEnabled = canSwitch,
                onSelect = { onSelectFront(node.id) },
                onExclude = { onExcludeFront(node.id, node.id !in app.profile.excludedFrontIds) },
                exclusionEnabled = editable,
                delayMs = app.nodeDelays[node.id],
            )
        }

        item {
            ExpandableSection("清理与重置", subtitle = "清除保存密码或重置全部本地数据", initiallyExpanded = false) {
                OutlinedButton(
                    onClick = {
                        editor.update(
                            profile.copy(
                                exitUsername = "",
                                exitPassword = "",
                                rememberCredentials = false,
                                exitAuthenticationRequired = profile.exitAuthenticationRequired || app.profile.exitAuthenticationRequired,
                            ),
                        )
                        onForgetCredentials()
                    },
                    enabled = editable,
                    modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp),
                ) {
                    Text("清除已保存的出口认证密码")
                }
                TextButton(
                    onClick = { confirmReset = true },
                    enabled = editable,
                    modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp),
                ) {
                    Text("重置全部本地配置与密钥", color = MaterialTheme.colorScheme.error)
                }
            }
        }
    }

    if (confirmReset) {
        AlertDialog(
            onDismissRequest = { confirmReset = false },
            title = { Text("确认重置本地配置？") },
            text = { Text("将安全擦除本机订阅、节点选择、出口凭证与加密密钥，此操作不可撤销。") },
            dismissButton = { TextButton(onClick = { confirmReset = false }) { Text("取消") } },
            confirmButton = {
                TextButton(
                    onClick = {
                        confirmReset = false
                        if (editable) onResetProfile()
                    },
                    enabled = editable,
                ) {
                    Text("确认重置", color = MaterialTheme.colorScheme.error)
                }
            },
        )
    }
}
