package dev.chaindesk.android.ui

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.FilterChip
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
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
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import dev.chaindesk.android.AppState
import dev.chaindesk.android.profile.MobileRemedyKind
import dev.chaindesk.android.profile.MobileShieldGear
import dev.chaindesk.android.profile.NodeCatalog
import dev.chaindesk.android.profile.NodeRegion
import dev.chaindesk.android.profile.QuickExitParser
import dev.chaindesk.android.session.SessionPhase
import dev.chaindesk.android.session.SessionState

@Composable
internal fun ConnectionScreen(
    app: AppState,
    session: SessionState,
    onConnect: () -> Unit,
    onDisconnect: () -> Unit,
    onSelectFront: (String) -> Unit,
    onOpenProfile: () -> Unit,
    onImportFile: () -> Unit,
    onToggleTopology: (String) -> Unit,
    onSetPreset: (String) -> Unit,
    onImportText: (String) -> Unit,
    onImportQrImage: () -> Unit,
    onSaveQuickExit: (String, Int, String, String) -> Unit,
    onBatchPing: () -> Unit,
    onPickFastest: () -> Unit,
    onApplyShieldGear: (MobileShieldGear) -> Unit,
    onEnableInsecureTlsAndReping: () -> Unit,
    onDismissError: () -> Unit,
) {
    var showFronts by remember { mutableStateOf(false) }
    var pickerQuery by rememberSaveable { mutableStateOf("") }
    var selectedRegionCode by rememberSaveable { mutableStateOf(NodeRegion.ALL.code) }
    var showExit by remember { mutableStateOf(false) }
    var confirmTls by remember { mutableStateOf(false) }
    val partitioned = remember(app.nodes) { NodeCatalog.partitionNodes(app.nodes) }
    val cleanNodes = partitioned.cleanNodes
    val incompatibleNodes = partitioned.incompatibleNodes
    val regionPills = remember(cleanNodes) { NodeCatalog.groupAvailableRegions(cleanNodes) }
    val availableCount = remember(cleanNodes, app.profile.excludedFrontIds) {
        cleanNodes.count { it.id !in app.profile.excludedFrontIds }
    }
    val isSingleHop = app.profile.topologyMode == "single"
    val selectedId = if (session.active) session.frontId.ifEmpty { app.profile.selectedFrontId } else app.profile.selectedFrontId
    val front = cleanNodes.firstOrNull { it.id == selectedId && it.id !in app.profile.excludedFrontIds }
    val frontDelay = front?.let { app.nodeDelays[it.id] }
    val currentGear = NodeCatalog.deriveShieldGear(app.profile)
    val editable = app.loaded && !app.busy && !session.active
    val canSwitch = app.loaded && !app.busy && session.canSwitchFront()
    val action = connectionAction(app, session)
    val error = app.errorCode ?: session.errorCode
    val tlsFailure = front?.let { app.nodeDelayErrors[it.id] == "PING_TLS_FAILED" } == true
    val fault = NodeCatalog.diagnoseMobileFault(
        errorCode = if (tlsFailure && (error == null || error == "NO_HEALTHY_FRONT")) "PING_TLS_FAILED" else error,
        hasDeclaredInsecure = front?.declaredInsecureTls == true,
        allowInsecureTls = app.profile.allowInsecureTls,
        topologyMode = app.profile.topologyMode,
    )
    fun openExit() {
        onDismissError()
        showExit = true
    }

    val heroContainerColor = when (session.phase) {
        SessionPhase.Connected -> MaterialTheme.colorScheme.primaryContainer.copy(alpha = 0.45f)
        SessionPhase.Connecting, SessionPhase.Probing, SessionPhase.Degraded -> MaterialTheme.colorScheme.tertiaryContainer.copy(alpha = 0.45f)
        SessionPhase.RecoveryRequired -> MaterialTheme.colorScheme.errorContainer.copy(alpha = 0.45f)
        else -> MaterialTheme.colorScheme.surface
    }
    val heroBorderColor = when (session.phase) {
        SessionPhase.Connected -> MaterialTheme.colorScheme.primary
        SessionPhase.Connecting, SessionPhase.Probing, SessionPhase.Degraded -> MaterialTheme.colorScheme.tertiary
        SessionPhase.RecoveryRequired -> MaterialTheme.colorScheme.error
        else -> MaterialTheme.colorScheme.outlineVariant
    }

    LazyColumn(
        modifier = Modifier.fillMaxSize(),
        contentPadding = PaddingValues(horizontal = 20.dp, vertical = 16.dp),
        verticalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        if (!app.loaded && !session.active) {
            item { SupportingText("正在读取配置…") }
        } else if (action == ConnectionAction.Import) {
            item {
                Section("导入订阅或节点") {
                    SupportingText("导入后会选中一个可用节点，点击「连接」即可使用。")
                    ImportActions(app, editable, onImportText, onImportQrImage, onImportFile, onDismissError)
                }
            }
        } else {
            item {
                Surface(
                    color = heroContainerColor,
                    shape = MaterialTheme.shapes.large,
                    border = BorderStroke(1.dp, heroBorderColor),
                ) {
                    Column(
                        Modifier.fillMaxWidth().padding(18.dp),
                        verticalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        Text(
                            SessionLabels.title(session),
                            style = MaterialTheme.typography.headlineLarge,
                            modifier = Modifier.semantics { heading(); liveRegion = LiveRegionMode.Polite },
                        )
                        if (front != null) {
                            Row(
                                Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                Text(
                                    front.name.ifBlank { "未命名节点" },
                                    Modifier.weight(1f), style = MaterialTheme.typography.titleMedium,
                                    maxLines = 2, overflow = TextOverflow.Ellipsis,
                                )
                                if (frontDelay != null) {
                                    StatusBadge(if (frontDelay > 0) "$frontDelay ms" else NodeCatalog.formatPingErrorLabel(app.nodeDelayErrors[front.id]))
                                }
                            }
                        }
                        if (session.active || action in setOf(ConnectionAction.Choose, ConnectionAction.Settings, ConnectionAction.SetExit)) {
                            SupportingText(when (action) {
                                ConnectionAction.SetExit -> "链式模式需要有效的 SOCKS5 出口和凭证。"
                                ConnectionAction.Choose -> "请选择一个可用节点。"
                                ConnectionAction.Settings -> if (availableCount == 0) "没有可选节点，请在订阅页恢复节点或更换订阅。" else "请检查订阅页中的连接设置。"
                                else -> SessionLabels.detail(session, isSingleHop)
                            })
                        }
                        if (session.active) {
                            SupportingText(
                                (if (isSingleHop) "单跳" else "链式 · ${app.profile.exitHost}:${app.profile.exitPort}") +
                                    if (app.profile.preset == "chinaDirect") " · 国内直连" else " · 全局代理",
                            )
                        }
                        if (action == ConnectionAction.Cancel || action == ConnectionAction.Stopping) {
                            LinearProgressIndicator(Modifier.fillMaxWidth())
                        }
                        Button(
                            onClick = {
                                when (action) {
                                    ConnectionAction.Cancel, ConnectionAction.Disconnect -> onDisconnect()
                                    ConnectionAction.Choose -> showFronts = true
                                    ConnectionAction.SetExit -> openExit()
                                    ConnectionAction.Settings, ConnectionAction.Import -> onOpenProfile()
                                    ConnectionAction.Connect, ConnectionAction.Retry -> onConnect()
                                    ConnectionAction.Stopping -> Unit
                                }
                            },
                            enabled = action != ConnectionAction.Stopping && (session.active || editable),
                            modifier = Modifier.fillMaxWidth().heightIn(min = 56.dp),
                        ) { Text(action.label, style = MaterialTheme.typography.titleMedium) }
                        if (availableCount > 0 && action != ConnectionAction.Choose) {
                            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                OutlinedButton(
                                    onClick = { showFronts = true }, enabled = canSwitch,
                                    modifier = Modifier.weight(1f).heightIn(min = 48.dp),
                                    contentPadding = PaddingValues(horizontal = 8.dp),
                                ) { Text("换节点 ($availableCount)") }
                                OutlinedButton(
                                    onClick = if (session.active) onBatchPing else onPickFastest,
                                    enabled = canSwitch,
                                    modifier = Modifier.weight(1f).heightIn(min = 48.dp),
                                    contentPadding = PaddingValues(horizontal = 8.dp),
                                ) { Text(if (session.active) "仅测速" else "测速并选优") }
                            }
                        }
                    }
                }
            }
        }
        if (fault != null && !session.active && fault.remedyKind != null && fault.remedyLabel != null) {
            item {
                Surface(color = MaterialTheme.colorScheme.errorContainer, shape = MaterialTheme.shapes.medium) {
                    Column(Modifier.fillMaxWidth().padding(16.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        Text(fault.title, style = MaterialTheme.typography.titleMedium)
                        Text(fault.detail, style = MaterialTheme.typography.bodyMedium)
                        if (error == "NO_HEALTHY_FRONT") Text("未切换节点。", style = MaterialTheme.typography.bodyMedium)
                        Row(
                            Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.SpaceBetween,
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            TextButton(
                                enabled = editable,
                                onClick = {
                                    when (fault.remedyKind) {
                                        MobileRemedyKind.ENABLE_INSECURE_TLS -> confirmTls = true
                                        MobileRemedyKind.PICK_FASTEST -> onPickFastest()
                                        MobileRemedyKind.OPEN_EXIT_CONFIG -> openExit()
                                        MobileRemedyKind.SWITCH_SINGLE -> onToggleTopology("single")
                                    }
                                },
                            ) { Text(fault.remedyLabel) }
                            if (app.errorCode != null && !tlsFailure) TextButton(onClick = onDismissError) { Text("知道了") }
                        }
                    }
                }
            }
        } else if (error != null) {
            item { ErrorNotice(error, if (app.errorCode != null) onDismissError else null) }
        }
        if (app.loaded && !session.active && availableCount > 0) {
            item {
                Section("连接设置") {
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        FilterChip(
                            selected = isSingleHop, enabled = editable,
                            onClick = { if (!isSingleHop) onToggleTopology("single") },
                            label = { Text("单跳") }, modifier = Modifier.weight(1f),
                        )
                        FilterChip(
                            selected = !isSingleHop, enabled = editable,
                            onClick = {
                                if (isSingleHop && app.profile.exitHost.isBlank()) openExit()
                                else if (isSingleHop) onToggleTopology("chain")
                            },
                            label = { Text("链式") }, modifier = Modifier.weight(1f),
                        )
                    }
                    if (!isSingleHop && action != ConnectionAction.SetExit) {
                        TextButton(onClick = { openExit() }, enabled = editable) {
                            Text("固定出口  ${app.profile.exitHost}:${app.profile.exitPort}  ·  修改", maxLines = 2, overflow = TextOverflow.Ellipsis)
                        }
                    }
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        FilterChip(
                            selected = app.profile.preset == "chinaDirect", enabled = editable && !app.ruleError,
                            onClick = { if (app.profile.preset != "chinaDirect") onSetPreset("chinaDirect") },
                            label = { Text("国内直连") }, modifier = Modifier.weight(1f),
                        )
                        FilterChip(
                            selected = app.profile.preset == "allProxy", enabled = editable,
                            onClick = { if (app.profile.preset != "allProxy") onSetPreset("allProxy") },
                            label = { Text("全局代理") }, modifier = Modifier.weight(1f),
                        )
                    }
                    if (app.ruleError) SupportingText("分流规则不可用，请选择全局代理。")
                }
            }
            item {
                ExpandableSection("更多连接选项", subtitle = currentGear.title) {
                    listOf(MobileShieldGear.SPEED, MobileShieldGear.STEALTH, MobileShieldGear.STRICT).forEach { gear ->
                        ChoiceRow(gear.title, gear.subtitle, gear == currentGear, editable) {
                            if (gear != currentGear) onApplyShieldGear(gear)
                        }
                    }
                }
            }
        }
    }

    if (showExit) {
        ConnectionInputDialog(
            app = app, enabled = editable, forExit = true, onDismiss = { showExit = false },
            onSubmit = { text ->
                QuickExitParser.parse(text)?.let { onSaveQuickExit(it.host, it.port, it.username, it.password) }
            },
            onClearError = onDismissError,
        )
    }
    if (confirmTls) {
        AlertDialog(
            onDismissRequest = { confirmTls = false },
            title = { Text("允许跳过证书校验？") },
            text = { Text("此设置会影响订阅中声明跳过校验的所有节点，可能无法验证服务器身份。仅在信任来源时开启。") },
            dismissButton = { TextButton(onClick = { confirmTls = false }) { Text("取消") } },
            confirmButton = {
                TextButton(enabled = editable, onClick = {
                    confirmTls = false
                    onEnableInsecureTlsAndReping()
                }) { Text("允许并重测") }
            },
        )
    }

    if (showFronts) {
        val sortedPickerNodes = remember(cleanNodes, app.nodeDelays, pickerQuery, selectedRegionCode) {
            val q = pickerQuery.trim().lowercase()
            cleanNodes
                .filter { n ->
                    val regionMatch = selectedRegionCode == NodeRegion.ALL.code ||
                        NodeCatalog.detectNodeRegion(n.name).code == selectedRegionCode
                    val queryMatch = q.isEmpty() ||
                        n.name.lowercase().contains(q) ||
                        n.protocol.lowercase().contains(q) ||
                        n.server.lowercase().contains(q)
                    regionMatch && queryMatch
                }
                .sortedBy { n ->
                    val ms = app.nodeDelays[n.id] ?: -1L
                    if (ms > 0) ms else Long.MAX_VALUE
                }
        }
        AlertDialog(
            onDismissRequest = { showFronts = false },
            title = { Text(if (session.active) "在线切换节点" else "选择节点") },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    OutlinedTextField(
                        value = pickerQuery,
                        onValueChange = { pickerQuery = it },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth(),
                        label = { Text("搜索地区、节点名称或协议") },
                    )
                    if (regionPills.size > 1) {
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .horizontalScroll(rememberScrollState()),
                            horizontalArrangement = Arrangement.spacedBy(6.dp),
                        ) {
                            regionPills.forEach { (region, count) ->
                                FilterChip(
                                    selected = selectedRegionCode == region.code,
                                    onClick = { selectedRegionCode = region.code },
                                    label = { Text("${region.flag} ${region.label} ($count)") },
                                )
                            }
                        }
                    }
                    if (sortedPickerNodes.isEmpty()) SupportingText("没有匹配的节点，请调整搜索条件。")
                    LazyColumn(
                        Modifier.heightIn(max = 360.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        items(sortedPickerNodes, key = { it.id }) { node ->
                            FrontNodeRow(
                                node = node,
                                selected = node.id == selectedId,
                                excluded = node.id in app.profile.excludedFrontIds,
                                selectionEnabled = canSwitch,
                                delayMs = app.nodeDelays[node.id],
                                delayErrorCode = app.nodeDelayErrors[node.id],
                                onSelect = {
                                    onSelectFront(node.id)
                                    showFronts = false
                                },
                            )
                        }
                        if (incompatibleNodes.isNotEmpty()) {
                            item {
                                ExpandableSection(
                                    title = "已收纳 ${incompatibleNodes.size} 个暂不支持节点",
                                    initiallyExpanded = false,
                                ) {
                                    incompatibleNodes.forEach { item ->
                                        SupportingText("${item.name} · ${SessionLabels.error(item.rejection)}")
                                    }
                                }
                            }
                        }
                    }
                }
            },
            dismissButton = {
                TextButton(onClick = onBatchPing, enabled = canSwitch) { Text(if (app.busy) "测速中…" else "仅测速") }
            },
            confirmButton = {
                TextButton(onClick = { showFronts = false }) { Text("关闭") }
            },
        )
    }
}
