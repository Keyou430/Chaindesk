package dev.chaindesk.android.ui

import android.content.ClipboardManager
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
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import dev.chaindesk.android.AppState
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
    onOpenOmniTools: () -> Unit = {},
    onToggleTopology: ((String) -> Unit)? = null,
    onSetPreset: ((String) -> Unit)? = null,
    onImportClipboard: ((String) -> Unit)? = null,
    onImportQrImage: (() -> Unit)? = null,
    onSaveQuickExit: ((String, Int, String, String) -> Unit)? = null,
    onBatchPing: (() -> Unit)? = null,
    onPickFastest: (() -> Unit)? = null,
    onDismissError: () -> Unit,
) {
    var showFronts by remember { mutableStateOf(false) }
    var pickerQuery by rememberSaveable { mutableStateOf("") }
    var quickExitInput by rememberSaveable { mutableStateOf("") }
    var localHint by rememberSaveable { mutableStateOf<String?>(null) }
    val context = LocalContext.current

    val isSingleHop = app.profile.topologyMode == "single"
    val selectedId = if (session.active) session.frontId else app.profile.selectedFrontId
    val front = app.nodes.firstOrNull { it.id == selectedId }
    val frontDelay = front?.let { app.nodeDelays[it.id] }
    val canSwitch = !app.busy && app.loaded && (
        !session.active || (session.tunCaptured && session.phase in setOf(SessionPhase.Connected, SessionPhase.Degraded, SessionPhase.RecoveryRequired))
    )
    val exitValid = isSingleHop || (
        app.profile.exitHost.isNotBlank() &&
            (!app.profile.exitAuthenticationRequired || (app.profile.exitUsername.isNotEmpty() && app.profile.exitPassword.isNotEmpty()))
    )
    val canConnect = app.loaded && !app.busy && session.phase != SessionPhase.Unconfigured &&
        front != null && front.rejection.isEmpty() && front.id !in app.profile.excludedFrontIds && exitValid

    val heroContainerColor = when (session.phase) {
        SessionPhase.Connected -> MaterialTheme.colorScheme.secondaryContainer.copy(alpha = 0.55f)
        SessionPhase.Connecting, SessionPhase.Probing, SessionPhase.Degraded -> MaterialTheme.colorScheme.tertiaryContainer.copy(alpha = 0.55f)
        else -> MaterialTheme.colorScheme.surface
    }
    val heroBorderColor = when (session.phase) {
        SessionPhase.Connected -> MaterialTheme.colorScheme.secondary
        SessionPhase.Connecting, SessionPhase.Probing, SessionPhase.Degraded -> MaterialTheme.colorScheme.tertiary
        else -> MaterialTheme.colorScheme.outlineVariant
    }

    LazyColumn(
        modifier = Modifier.fillMaxSize(),
        contentPadding = PaddingValues(horizontal = 20.dp, vertical = 16.dp),
        verticalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        app.errorCode?.let { code -> item { ErrorNotice(code, onDismissError) } }
        session.errorCode?.takeIf { it != app.errorCode }?.let { code -> item { ErrorNotice(code) } }
        localHint?.let { hint ->
            item {
                Surface(
                    color = MaterialTheme.colorScheme.secondaryContainer.copy(alpha = 0.65f),
                    shape = MaterialTheme.shapes.medium,
                ) {
                    Row(
                        Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 10.dp),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text(hint, style = MaterialTheme.typography.bodyMedium, modifier = Modifier.weight(1f))
                        TextButton(onClick = { localHint = null }) { Text("好") }
                    }
                }
            }
        }

        // Empty State: Zero-Friction 1-Tap Onboarding
        if (app.nodes.isEmpty()) {
            item {
                Surface(
                    color = MaterialTheme.colorScheme.surface,
                    shape = MaterialTheme.shapes.large,
                    border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant),
                    tonalElevation = 2.dp,
                ) {
                    Column(
                        Modifier.fillMaxWidth().padding(22.dp),
                        verticalArrangement = Arrangement.spacedBy(14.dp),
                    ) {
                        Text(
                            "欢迎使用 OmniProxy",
                            style = MaterialTheme.typography.headlineSmall,
                            modifier = Modifier.semantics { heading() },
                        )
                        SupportingText("复制机场订阅链接或节点分享链后，点击下方按钮即可一键导入并连接。")
                        Button(
                            onClick = {
                                val cm = context.getSystemService(ClipboardManager::class.java)
                                val clip = cm?.primaryClip?.takeIf { it.itemCount > 0 }
                                    ?.getItemAt(0)?.coerceToText(context)?.toString().orEmpty()
                                if (clip.isBlank()) {
                                    localHint = "剪贴板为空，请先复制订阅链接或分享链，或点击下方「输入链接」"
                                } else {
                                    localHint = null
                                    if (onImportClipboard != null) {
                                        onImportClipboard(clip)
                                    } else {
                                        onOpenOmniTools()
                                    }
                                }
                            },
                            enabled = app.loaded && !app.busy,
                            modifier = Modifier.fillMaxWidth().heightIn(min = 54.dp),
                        ) {
                            Text("从剪贴板一键导入", style = MaterialTheme.typography.labelLarge)
                        }
                        Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                            if (onImportQrImage != null) {
                                OutlinedButton(
                                    onClick = onImportQrImage,
                                    enabled = app.loaded && !app.busy,
                                    modifier = Modifier.weight(1f).heightIn(min = 46.dp),
                                ) {
                                    Text("识别二维码")
                                }
                            }
                            OutlinedButton(
                                onClick = onOpenProfile,
                                modifier = Modifier.weight(1f).heightIn(min = 46.dp),
                            ) {
                                Text("输入订阅链接")
                            }
                        }
                    }
                }
            }
            return@LazyColumn
        }

        // 1. Clean Hero Card
        item {
            Surface(
                color = heroContainerColor,
                shape = MaterialTheme.shapes.large,
                border = BorderStroke(1.dp, heroBorderColor),
                tonalElevation = 2.dp,
            ) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(20.dp)
                        .semantics { liveRegion = LiveRegionMode.Polite },
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    Row(
                        Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text(
                            if (app.loaded) SessionLabels.title(session) else "正在读取配置...",
                            style = MaterialTheme.typography.headlineLarge,
                            modifier = Modifier.semantics { heading() },
                        )
                        if (session.ipv4 != null) {
                            StatusBadge(label = "IP: ${session.ipv4}")
                        }
                    }

                    SupportingText(
                        when {
                            !app.loaded -> "正在初始化引擎与分流规则..."
                            session.active -> SessionLabels.detail(session, singleHop = isSingleHop)
                            !isSingleHop && !exitValid -> "请先在下方粘贴或填写静态 SOCKS5 落地出口"
                            else -> if (isSingleHop) "普通代理已就绪 · 点击下方一键连接" else "链式落地已就绪（${app.profile.exitHost}:${app.profile.exitPort}）"
                        },
                    )

                    if (session.phase in setOf(SessionPhase.Connecting, SessionPhase.Probing, SessionPhase.Disconnecting)) {
                        LinearProgressIndicator(Modifier.fillMaxWidth())
                    }

                    Button(
                        onClick = if (session.active) onDisconnect else onConnect,
                        enabled = if (session.active) session.phase != SessionPhase.Disconnecting else canConnect,
                        modifier = Modifier.fillMaxWidth().heightIn(min = 56.dp),
                    ) {
                        Text(
                            when {
                                session.phase == SessionPhase.Disconnecting -> "正在断开..."
                                session.phase in setOf(SessionPhase.Connecting, SessionPhase.Probing) -> "取消连接"
                                session.active -> "断开连接"
                                session.phase == SessionPhase.RecoveryRequired -> "重试连接"
                                else -> "一键连接"
                            },
                            style = MaterialTheme.typography.labelLarge,
                        )
                    }

                    if (!session.active) {
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .horizontalScroll(rememberScrollState()),
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            if (onToggleTopology != null) {
                                FilterChip(
                                    selected = isSingleHop,
                                    enabled = !app.busy,
                                    onClick = { if (!isSingleHop) onToggleTopology("single") },
                                    label = { Text("普通代理") },
                                )
                                FilterChip(
                                    selected = !isSingleHop,
                                    enabled = !app.busy,
                                    onClick = { if (isSingleHop) onToggleTopology("chain") },
                                    label = { Text("链式落地") },
                                )
                            }
                            if (onSetPreset != null) {
                                FilterChip(
                                    selected = app.profile.preset == "chinaDirect",
                                    enabled = !app.busy && !app.ruleError,
                                    onClick = {
                                        if (app.profile.preset != "chinaDirect") onSetPreset("chinaDirect")
                                    },
                                    label = { Text("智能分流") },
                                )
                                FilterChip(
                                    selected = app.profile.preset == "allProxy",
                                    enabled = !app.busy,
                                    onClick = {
                                        if (app.profile.preset != "allProxy") onSetPreset("allProxy")
                                    },
                                    label = { Text("全局代理") },
                                )
                            }
                        }
                    }
                }
            }
        }

        // 2. Inline Chain Exit Quick-Paste Card (only in Chain mode when disconnected)
        if (!isSingleHop && !session.active && onSaveQuickExit != null) {
            item {
                Section("固定 SOCKS5 落地出口") {
                    if (app.profile.exitHost.isNotBlank()) {
                        SupportingText(
                            "当前落地：${app.profile.exitHost}:${app.profile.exitPort}" +
                                if (app.profile.exitAuthenticationRequired) "（已加密保存密码）" else "（免密）",
                        )
                    } else {
                        SupportingText("支持直接粘贴 ip:端口:账号:密码 或 socks5://账号:密码@ip:端口")
                    }
                    Row(
                        Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        OutlinedTextField(
                            value = quickExitInput,
                            onValueChange = { quickExitInput = it },
                            singleLine = true,
                            enabled = !app.busy,
                            label = { Text("粘贴落地 IP（ip:端口:账号:密码）") },
                            modifier = Modifier.weight(1f),
                        )
                        Button(
                            onClick = {
                                val parsed = QuickExitParser.parse(quickExitInput)
                                if (parsed == null) {
                                    localHint = "无法识别落地格式，请粘贴如 154.12.34.56:10800:user:pass"
                                } else {
                                    onSaveQuickExit(parsed.host, parsed.port, parsed.username, parsed.password)
                                    quickExitInput = ""
                                    localHint = "已识别并保存落地出口：${parsed.host}:${parsed.port}"
                                }
                            },
                            enabled = !app.busy && quickExitInput.isNotBlank(),
                            modifier = Modifier.heightIn(min = 52.dp),
                        ) {
                            Text("保存")
                        }
                    }
                }
            }
        }

        // 3. Compact Node Switcher Card
        item {
            Section("当前节点") {
                Row(
                    Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Column(Modifier.weight(1f).padding(end = 8.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        Text(
                            front?.name?.ifBlank { "未命名节点" } ?: "尚未选择节点",
                            style = MaterialTheme.typography.titleMedium,
                            fontWeight = FontWeight.SemiBold,
                            maxLines = 2,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.semantics {
                                contentDescription = front?.name?.ifBlank { "未命名节点" } ?: "尚未选择节点"
                            },
                        )
                        front?.let {
                            SupportingText("${protocolLabel(it.protocol)} · ${it.server}:${it.port}")
                        }
                    }
                    if (frontDelay != null) {
                        StatusBadge(
                            label = if (frontDelay > 0) "${frontDelay} ms" else "超时",
                            containerColor = if (frontDelay > 0) MaterialTheme.colorScheme.secondaryContainer else MaterialTheme.colorScheme.errorContainer,
                            contentColor = if (frontDelay > 0) MaterialTheme.colorScheme.onSecondaryContainer else MaterialTheme.colorScheme.onErrorContainer,
                        )
                    }
                }

                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    OutlinedButton(
                        onClick = { showFronts = true },
                        enabled = app.nodes.isNotEmpty() && canSwitch,
                        modifier = Modifier.weight(1f).heightIn(min = 46.dp),
                    ) {
                        Text(if (session.active) "在线换节点" else "切换节点 (${app.nodes.size})")
                    }
                    if (onBatchPing != null) {
                        OutlinedButton(
                            onClick = onBatchPing,
                            enabled = !app.busy && app.nodes.isNotEmpty(),
                            modifier = Modifier.weight(1f).heightIn(min = 46.dp),
                        ) {
                            Text("一键测速")
                        }
                    }
                }
                if (app.nodeDelays.isNotEmpty() && !session.active && onPickFastest != null) {
                    TextButton(onClick = onPickFastest) {
                        Text("自动选中最低延迟节点")
                    }
                }
            }
        }

        // 4. Lightweight Footer Links
        item {
            Row(
                Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.Center,
            ) {
                TextButton(onClick = onOpenProfile) { Text("管理订阅与落地") }
                TextButton(onClick = onOpenOmniTools) { Text("二维码与高级工具") }
            }
        }
    }

    if (showFronts) {
        val sortedPickerNodes = remember(app.nodes, app.nodeDelays, pickerQuery) {
            val q = pickerQuery.trim().lowercase()
            app.nodes
                .filter { n ->
                    q.isEmpty() || n.name.lowercase().contains(q) || n.protocol.lowercase().contains(q) || n.server.lowercase().contains(q)
                }
                .sortedBy { n ->
                    val ms = app.nodeDelays[n.id] ?: -1L
                    if (ms > 0) ms else Long.MAX_VALUE
                }
        }
        AlertDialog(
            onDismissRequest = { showFronts = false },
            title = { Text(if (session.active) "在线切换节点" else "选择代理节点") },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    OutlinedTextField(
                        value = pickerQuery,
                        onValueChange = { pickerQuery = it },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth(),
                        label = { Text("搜索节点名称或地区") },
                    )
                    LazyColumn(
                        Modifier.heightIn(max = 380.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        items(sortedPickerNodes, key = { it.id }) { node ->
                            FrontNodeRow(
                                node = node,
                                selected = node.id == selectedId,
                                excluded = node.id in app.profile.excludedFrontIds,
                                selectionEnabled = canSwitch,
                                delayMs = app.nodeDelays[node.id],
                                onSelect = {
                                    onSelectFront(node.id)
                                    showFronts = false
                                },
                            )
                        }
                    }
                }
            },
            confirmButton = {
                TextButton(onClick = { showFronts = false }) { Text("关闭") }
            },
        )
    }
}
