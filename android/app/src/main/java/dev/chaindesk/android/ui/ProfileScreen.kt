package dev.chaindesk.android.ui

import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.FilterChip
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.unit.dp
import dev.chaindesk.android.AppState
import dev.chaindesk.android.profile.NodeCatalog
import dev.chaindesk.android.profile.NodeRegion
import dev.chaindesk.android.profile.QuickExitParser
import dev.chaindesk.android.session.SessionState

@Composable
internal fun ProfileScreen(
    app: AppState,
    session: SessionState,
    editor: ProfileEditor,
    onImportFile: () -> Unit,
    onImportQrImage: () -> Unit,
    onImportText: (String) -> Unit,
    onRefreshSubscription: () -> Unit,
    onSelectFront: (String) -> Unit,
    onExcludeFront: (String, Boolean) -> Unit,
    onForgetCredentials: () -> Unit,
    onResetProfile: () -> Unit,
    onDismissError: () -> Unit,
) {
    val profile = editor.draft
    val isSingleHop = profile.topologyMode == "single"
    val idle = app.loaded && !app.busy && !session.active
    val editable = idle && app.nodes.isNotEmpty()
    val canReplace = idle && !editor.hasChanges
    val canSwitch = app.loaded && !app.busy && !editor.hasChanges && session.canSwitchFront()
    val selectedId = if (session.active) session.frontId else app.profile.selectedFrontId
    var showPassword by remember { mutableStateOf(false) }
    var confirmReset by remember { mutableStateOf(false) }
    var quickExitInput by remember { mutableStateOf("") }
    var quickExitError by remember { mutableStateOf<String?>(null) }
    var regionCode by rememberSaveable(app.nodes) { mutableStateOf(NodeRegion.ALL.code) }

    val partitioned = remember(app.nodes) { NodeCatalog.partitionNodes(app.nodes) }
    val cleanNodes = partitioned.cleanNodes
    val incompatibleNodes = partitioned.incompatibleNodes
    val regionPills = remember(cleanNodes) { NodeCatalog.groupAvailableRegions(cleanNodes) }
    val filteredCleanNodes = remember(cleanNodes, regionCode) {
        if (regionCode == NodeRegion.ALL.code) cleanNodes
        else cleanNodes.filter { NodeCatalog.detectNodeRegion(it.name).code == regionCode }
    }

    LazyColumn(
        modifier = Modifier.fillMaxSize().imePadding(),
        contentPadding = PaddingValues(horizontal = 20.dp, vertical = 16.dp),
        verticalArrangement = Arrangement.spacedBy(16.dp),
    ) {
        if (session.active) item { SupportingText("连接期间可以切换节点。修改订阅和设置前请先断开。") }
        if (!editor.hasChanges) app.errorCode?.let { code -> item { ErrorNotice(code, onDismissError) } }
        if (app.nodes.isEmpty()) {
            item {
                Section("导入订阅或节点") {
                    ImportActions(app, canReplace, onImportText, onImportQrImage, onImportFile, onDismissError)
                }
            }
        } else {
            item {
                Section("当前订阅") {
                    val available = cleanNodes.count { it.id !in app.profile.excludedFrontIds }
                    SupportingText("${cleanNodes.size} 个支持的节点 · $available 个可选")
                    val quota = NodeCatalog.formatQuotaSummary(app.profile.subscriptionUserinfo)
                    if (quota != null) {
                        SupportingText("已用 ${quota.usedGb} / ${quota.totalGb} GB（${quota.percent}%）")
                        LinearProgressIndicator(progress = { quota.progress }, modifier = Modifier.fillMaxWidth())
                    }
                    if (app.profile.updateIntervalHours > 0) SupportingText("建议每 ${app.profile.updateIntervalHours} 小时更新")
                    if (partitioned.infoAnnouncements.isNotEmpty()) {
                        SupportingText(partitioned.infoAnnouncements.joinToString(" · "))
                    }
                    if (app.profile.sourceUrl.isNotBlank()) {
                        OutlinedButton(
                            onClick = onRefreshSubscription, enabled = canReplace,
                            modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp),
                        ) { Text("刷新订阅") }
                    }
                }
            }
            item {
                ExpandableSection("更换订阅", subtitle = "剪贴板、链接、二维码或文件") {
                    ImportActions(app, canReplace, onImportText, onImportQrImage, onImportFile, onDismissError)
                }
            }
        }

        if (app.nodes.isNotEmpty()) {
            item {
                Section("连接模式") {
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        FilterChip(
                            selected = isSingleHop, enabled = editable,
                            onClick = { editor.update(profile.copy(topologyMode = "single")) },
                            label = { Text("单跳") }, modifier = Modifier.weight(1f),
                        )
                        FilterChip(
                            selected = !isSingleHop, enabled = editable,
                            onClick = { editor.update(profile.copy(topologyMode = "chain")) },
                            label = { Text("链式") }, modifier = Modifier.weight(1f),
                        )
                    }
                    SupportingText(if (isSingleHop) "通过所选节点访问网络。" else "先经过所选节点，再从固定 SOCKS5 出口访问网络。")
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
                            label = { Text("粘贴出口配置") },
                            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password, autoCorrectEnabled = false),
                            visualTransformation = PasswordVisualTransformation(),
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
                        title = "出口与 IP 校验",
                        subtitle = "单跳无需固定出口，可选填预期 IP",
                        initiallyExpanded = false,
                        content = exitEditorContent,
                    )
                } else {
                    Section("固定 SOCKS5 出口", content = exitEditorContent)
                }
            }

            item {
                ExpandableSection("路由与健康监测", subtitle = if (profile.preset == "chinaDirect") "国内直连" else "全局代理") {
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
                    ToggleRow("兼容自签证书", "会跳过订阅中明确声明的节点证书校验，仅在信任来源时开启。", profile.allowInsecureTls, editable) {
                        editor.update(profile.copy(allowInsecureTls = it))
                    }
                }
            }

            item {
                ScreenHeading(
                    "节点管理 (${cleanNodes.size})",
                    if (editor.hasChanges) "请先保存或撤销设置，再切换或排除节点。" else "点选节点即可切换，排除的节点可在这里恢复。",
                )
            }
            if (regionPills.size > 1) {
                item {
                    Row(
                        modifier = Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        regionPills.forEach { (region, count) ->
                            FilterChip(
                                selected = regionCode == region.code,
                                onClick = { regionCode = region.code },
                                label = { Text("${region.flag} ${region.label} ($count)") },
                            )
                        }
                    }
                }
            }
            items(filteredCleanNodes, key = { it.id }) { node ->
                FrontNodeRow(
                    node = node,
                    selected = node.id == selectedId,
                    excluded = node.id in app.profile.excludedFrontIds,
                    selectionEnabled = canSwitch,
                    onSelect = { onSelectFront(node.id) },
                    onExclude = { onExcludeFront(node.id, node.id !in app.profile.excludedFrontIds) },
                    exclusionEnabled = canReplace,
                    delayMs = app.nodeDelays[node.id],
                    delayErrorCode = app.nodeDelayErrors[node.id],
                )
            }
            if (incompatibleNodes.isNotEmpty()) {
                item {
                    ExpandableSection(
                        title = "已自动隐藏 ${incompatibleNodes.size} 个暂不可用节点",
                        subtitle = "如纯 IPv6 或不支持的协议，可按需展开查看原因",
                        initiallyExpanded = false,
                    ) {
                        incompatibleNodes.forEach { node ->
                            FrontNodeRow(
                                node = node,
                                selected = false,
                                excluded = false,
                                selectionEnabled = false,
                                onSelect = {},
                                delayMs = app.nodeDelays[node.id],
                                delayErrorCode = app.nodeDelayErrors[node.id],
                            )
                        }
                    }
                }
            }
        }

        item {
            ExpandableSection("清理与重置", subtitle = "清除保存密码或重置全部本地数据", initiallyExpanded = false) {
                OutlinedButton(
                    onClick = onForgetCredentials,
                    enabled = canReplace,
                    modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp),
                ) {
                    Text("清除已保存的出口认证密码")
                }
                TextButton(
                    onClick = { confirmReset = true },
                    enabled = canReplace,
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
                        if (canReplace) onResetProfile()
                    },
                    enabled = canReplace,
                ) {
                    Text("确认重置", color = MaterialTheme.colorScheme.error)
                }
            },
        )
    }
}
