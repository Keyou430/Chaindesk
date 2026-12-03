package dev.chaindesk.android.ui

import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.FilterChip
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import dev.chaindesk.android.AppModel
import dev.chaindesk.android.AppState
import dev.chaindesk.android.vpn.TunStackController

@Composable
fun OmniToolsScreen(
    app: AppState,
    model: AppModel,
    onImportQrImage: () -> Unit = {},
) {
    var pasteText by rememberSaveable { mutableStateOf("") }
    var nodeSearchQuery by rememberSaveable { mutableStateOf("") }
    var sharedUri by rememberSaveable { mutableStateOf("") }
    var quickNotice by rememberSaveable { mutableStateOf("") }
    var topology by rememberSaveable(app.revision) { mutableStateOf(app.profile.topologyMode) }
    var perAppMode by rememberSaveable(app.revision) { mutableStateOf(app.profile.perAppMode) }
    var perAppPkgs by rememberSaveable(app.revision) { mutableStateOf(app.profile.perAppPackages.joinToString(", ")) }
    var tunStack by rememberSaveable(app.revision) { mutableStateOf(app.profile.tunStack) }
    var enableFragment by rememberSaveable(app.revision) { mutableStateOf(app.profile.enableFragment) }
    var enableNoise by rememberSaveable(app.revision) { mutableStateOf(app.profile.enableNoise) }
    var browserDialer by rememberSaveable(app.revision) { mutableStateOf(app.profile.browserDialer) }
    var enableUdp by rememberSaveable(app.revision) { mutableStateOf(app.profile.enableUdp) }
    var showAppPicker by rememberSaveable { mutableStateOf(false) }
    val context = androidx.compose.ui.platform.LocalContext.current

    if (showAppPicker) {
        val initialSet = dev.chaindesk.android.vpn.PerAppProxyManager.normalizePackages(perAppPkgs, context.packageName)
        AppPickerDialog(
            initialSelection = initialSet,
            onDismiss = { showAppPicker = false },
            onConfirm = { picked ->
                perAppPkgs = picked.joinToString(", ")
                showAppPicker = false
            },
        )
    }

    var syncPassphrase by rememberSaveable { mutableStateOf("") }
    var syncBundle by rememberSaveable { mutableStateOf("") }
    var syncFeedback by rememberSaveable { mutableStateOf("") }
    var ruleManifestUrl by rememberSaveable { mutableStateOf("") }
    var ruleGeoipUrl by rememberSaveable { mutableStateOf("") }
    var ruleGeositeUrl by rememberSaveable { mutableStateOf("") }
    var rulePublicKey by rememberSaveable { mutableStateOf("") }
    var ruleUpdateFeedback by rememberSaveable { mutableStateOf("") }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .verticalScroll(rememberScrollState())
            .padding(horizontal = 20.dp, vertical = 16.dp),
        verticalArrangement = Arrangement.spacedBy(16.dp),
    ) {
        ScreenHeading(
            "工具箱",
            "剪贴板/二维码导入，以及按需展开的分应用代理、抗阻断与跨端加密同步。",
        )

        app.errorCode?.let { code ->
            ErrorNotice(code, model::clearError)
        }
        if (quickNotice.isNotEmpty()) {
            StatusBadge(label = quickNotice)
        }

        // 1. Universal Share URI / Base64 / Xray JSON Import & Export
        Section("剪贴板、二维码与节点导入") {
            OutlinedTextField(
                value = pasteText,
                onValueChange = { pasteText = it },
                modifier = Modifier.fillMaxWidth(),
                minLines = 2,
                maxLines = 5,
                label = { Text("粘贴 HTTPS 订阅、vless/vmess/hy2/anytls/ss 分享链、Base64 或 YAML") },
            )
            Row(
                modifier = Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Button(onClick = {
                    val cm = context.getSystemService(android.content.ClipboardManager::class.java)
                    val clip = cm?.primaryClip?.takeIf { it.itemCount > 0 }?.getItemAt(0)?.coerceToText(context)?.toString().orEmpty()
                    if (clip.isNotBlank()) {
                        pasteText = clip
                        model.importClipboardOrDeepLink(clip)
                        quickNotice = "已读取剪贴板并提交智能解析"
                    } else {
                        quickNotice = "剪贴板为空，请先复制订阅链接或节点分享链"
                    }
                }) { Text("剪贴板一键导入") }
                OutlinedButton(onClick = { model.importClipboardOrDeepLink(pasteText) }) { Text("解析文本框") }
                OutlinedButton(onClick = onImportQrImage) { Text("识别二维码图片") }
            }

            Row(
                modifier = Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                OutlinedButton(onClick = model::batchPingNodes) { Text("批量真连接测速") }
                if (app.nodeDelays.isNotEmpty()) {
                    OutlinedButton(onClick = {
                        val picked = model.selectFastestHealthyFront()
                        if (picked != null) quickNotice = "已优选最低延迟节点：$picked"
                    }) {
                        Text("优选最快节点")
                    }
                }
                OutlinedButton(onClick = { sharedUri = model.exportSelectedUri().orEmpty() }) {
                    Text("导出当前节点 URI")
                }
            }

            if (app.profile.subscriptionUserinfo.isNotEmpty()) {
                SupportingText(
                    "订阅流量头: ${app.profile.subscriptionUserinfo}" +
                        if (app.profile.updateIntervalHours > 0) " · 更新周期 ${app.profile.updateIntervalHours}h" else "",
                )
            }

            if (app.nodes.isNotEmpty()) {
                OutlinedTextField(
                    value = nodeSearchQuery,
                    onValueChange = { nodeSearchQuery = it },
                    modifier = Modifier.fillMaxWidth(),
                    singleLine = true,
                    label = { Text("快速检索并点选节点（按测速延迟升序）") },
                )
                val filteredSorted = app.nodes
                    .filter { n ->
                        n.rejection.isEmpty() && (
                            nodeSearchQuery.isBlank() ||
                                n.name.contains(nodeSearchQuery.trim(), ignoreCase = true) ||
                                n.protocol.contains(nodeSearchQuery.trim(), ignoreCase = true) ||
                                n.server.contains(nodeSearchQuery.trim(), ignoreCase = true)
                        )
                    }
                    .sortedBy { n ->
                        val ms = app.nodeDelays[n.id] ?: -1L
                        if (ms > 0) ms else Long.MAX_VALUE
                    }
                    .take(10)
                if (filteredSorted.isNotEmpty()) {
                    Row(
                        modifier = Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        filteredSorted.forEach { n ->
                            val ms = app.nodeDelays[n.id] ?: -1L
                            val isSelected = n.id == app.profile.selectedFrontId
                            FilterChip(
                                selected = isSelected,
                                onClick = { model.selectFront(n.id) },
                                label = {
                                    Text("${n.name}${if (ms > 0) " · ${ms}ms" else ""}")
                                },
                            )
                        }
                    }
                }
            }

            if (sharedUri.isNotEmpty()) {
                OutlinedTextField(
                    value = sharedUri,
                    onValueChange = {},
                    readOnly = true,
                    modifier = Modifier.fillMaxWidth(),
                    label = { Text("标准分享 URI（可跨端粘贴导入）") },
                )
            }
        }

        // 2. Dual-Core Anti-DPI + TUN Stack + Per-App Proxy
        ExpandableSection(
            title = "分应用代理、防阻断与双核参数",
            subtitle = "按需调整白名单/黑名单、TLS 分片与 TUN 引擎栈",
            initiallyExpanded = false,
        ) {
            SupportingText("拓扑与内核虚拟网卡栈")
            Row(
                modifier = Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                FilterChip(
                    selected = topology == "single",
                    onClick = { topology = "single" },
                    label = { Text("普通单跳直连") },
                )
                FilterChip(
                    selected = topology == "chain",
                    onClick = { topology = "chain" },
                    label = { Text("固定出口链式") },
                )
                FilterChip(
                    selected = tunStack == TunStackController.STACK_SING_TUN,
                    onClick = { tunStack = TunStackController.STACK_SING_TUN },
                    label = { Text("TUN: sing-tun") },
                )
                FilterChip(
                    selected = tunStack == TunStackController.STACK_HEV_TUNNEL,
                    onClick = { tunStack = TunStackController.STACK_HEV_TUNNEL },
                    label = { Text("TUN: hev-socks5") },
                )
            }

            ToggleRow(
                title = "Xray TLS / REALITY 握手分片 (Fragment)",
                description = "拆分 TLS ClientHello 绕过 SNI 深度包检测阻断",
                checked = enableFragment,
                enabled = !app.busy,
                onChange = { enableFragment = it },
            )
            ToggleRow(
                title = "Xray UDP 抗特征噪声 (FinalMask Noise)",
                description = "对抗 QUIC / WireGuard / HY2 握手协议指纹识别",
                checked = enableNoise,
                enabled = !app.busy,
                onChange = { enableNoise = it },
            )
            ToggleRow(
                title = "Android Conscrypt 原生浏览器指纹拨号",
                description = "复用系统 TLS 栈指纹服务 XHTTP 传输层",
                checked = browserDialer,
                enabled = !app.busy,
                onChange = { browserDialer = it },
            )
            ToggleRow(
                title = "启用受控 UDP / QUIC 流量转发",
                description = "允许游戏、语音与 HTTP/3 QUIC 流量经隧道转发",
                checked = enableUdp,
                enabled = !app.busy,
                onChange = { enableUdp = it },
            )

            SupportingText("分应用代理策略 (Per-App VPN)")
            Row(
                modifier = Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                listOf("off" to "全局应用接管", "allow" to "仅代理白名单", "disallow" to "绕过黑名单").forEach { (mode, label) ->
                    FilterChip(
                        selected = perAppMode == mode,
                        onClick = { perAppMode = mode },
                        label = { Text(label) },
                    )
                }
            }
            if (perAppMode != "off") {
                OutlinedButton(
                    onClick = { showAppPicker = true },
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Text("可视化勾选已安装应用 (AppPicker)")
                }
                OutlinedTextField(
                    value = perAppPkgs,
                    onValueChange = { perAppPkgs = it },
                    modifier = Modifier.fillMaxWidth(),
                    label = { Text("受管应用包名（逗号或换行分隔）") },
                )
            }

            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                OutlinedButton(
                    onClick = {
                        context.startForegroundService(
                            android.content.Intent(context, dev.chaindesk.android.vpn.OmniProxyOnlyService::class.java)
                                .setAction(dev.chaindesk.android.vpn.OmniProxyOnlyService.ACTION_START),
                        )
                    },
                    modifier = Modifier.weight(1f),
                ) { Text("纯端口模式 (10808)") }
                OutlinedButton(
                    onClick = {
                        context.startService(
                            android.content.Intent(context, dev.chaindesk.android.vpn.OmniProxyOnlyService::class.java)
                                .setAction(dev.chaindesk.android.vpn.OmniProxyOnlyService.ACTION_STOP),
                        )
                    },
                    modifier = Modifier.weight(1f),
                ) { Text("停止纯端口") }
            }

            Button(
                onClick = {
                    model.saveOmniOptions(
                        topologyMode = topology,
                        perAppMode = perAppMode,
                        rawPackages = perAppPkgs,
                        tunStack = tunStack,
                        enableFragment = enableFragment,
                        enableNoise = enableNoise,
                        browserDialer = browserDialer,
                        enableUdp = enableUdp,
                    )
                    quickNotice = "全能双核参数已加密保存"
                },
                modifier = Modifier.fillMaxWidth().heightIn(min = 50.dp),
            ) {
                Text("保存全能引擎参数")
            }
        }

        // 3. Argon2id + AES-256-GCM Cross-Device Sync
        ExpandableSection(
            title = "电脑与手机加密配置同步",
            subtitle = "使用 OMNISYNC1 加密信封在 Windows / 手机 / TV 之间安全同步",
            initiallyExpanded = false,
        ) {
            SupportingText("与 Windows 桌面端及 Android TV 互通，采用 Argon2id 密钥派生与 AES-256-GCM 认证加密。")
            OutlinedTextField(
                value = syncPassphrase,
                onValueChange = { syncPassphrase = it },
                visualTransformation = PasswordVisualTransformation(),
                modifier = Modifier.fillMaxWidth(),
                singleLine = true,
                label = { Text("主加密口令（至少 8 位）") },
            )
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Button(
                    onClick = {
                        runCatching { model.sealSyncBundle(syncPassphrase) }
                            .onSuccess {
                                syncBundle = it
                                syncFeedback = "已生成 Argon2id + AES-256-GCM 同步密文包"
                            }
                            .onFailure { syncFeedback = "生成失败: ${it.message}" }
                    },
                    modifier = Modifier.weight(1f),
                ) { Text("生成加密包") }
                OutlinedButton(
                    onClick = {
                        model.importSyncBundle(syncBundle, syncPassphrase)
                        syncFeedback = "已提交解密并恢复跨端配置"
                    },
                    modifier = Modifier.weight(1f),
                ) { Text("解密恢复配置") }
            }
            if (syncFeedback.isNotEmpty()) {
                SupportingText(syncFeedback)
            }
            OutlinedTextField(
                value = syncBundle,
                onValueChange = { syncBundle = it },
                modifier = Modifier.fillMaxWidth(),
                minLines = 2,
                maxLines = 4,
                label = { Text("OMNISYNC1 加密信封内容") },
            )
        }

        // 4. Ed25519 Signed Rule Hot-Update & Android Native Memory Trim
        ExpandableSection(
            title = "规则热更新与内存回收",
            subtitle = "Ed25519 验签规则库热更新 · 内核空闲内存回收",
            initiallyExpanded = false,
        ) {
            OutlinedTextField(
                value = ruleManifestUrl,
                onValueChange = { ruleManifestUrl = it },
                modifier = Modifier.fillMaxWidth(),
                singleLine = true,
                label = { Text("签名清单 HTTPS 地址 (SHA256SUMS.txt)") },
            )
            OutlinedTextField(
                value = ruleGeoipUrl,
                onValueChange = { ruleGeoipUrl = it },
                modifier = Modifier.fillMaxWidth(),
                singleLine = true,
                label = { Text("geoip.dat HTTPS 地址") },
            )
            OutlinedTextField(
                value = ruleGeositeUrl,
                onValueChange = { ruleGeositeUrl = it },
                modifier = Modifier.fillMaxWidth(),
                singleLine = true,
                label = { Text("geosite.dat HTTPS 地址") },
            )
            OutlinedTextField(
                value = rulePublicKey,
                onValueChange = { rulePublicKey = it },
                modifier = Modifier.fillMaxWidth(),
                singleLine = true,
                label = { Text("omnisign / Minisign Ed25519 公钥") },
            )
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Button(
                    onClick = {
                        model.updateSignedRules(
                            manifestUrl = ruleManifestUrl,
                            geoipUrl = ruleGeoipUrl,
                            geositeUrl = ruleGeositeUrl,
                            publicKey = rulePublicKey,
                        ) { msg -> ruleUpdateFeedback = msg }
                    },
                    modifier = Modifier.weight(1f),
                ) { Text("验签热更新规则") }
                OutlinedButton(
                    onClick = {
                        model.trimCoreMemoryNow()
                        ruleUpdateFeedback = "已向内核发送 MADV_DONTNEED 释放空闲堆页"
                    },
                    modifier = Modifier.weight(1f),
                ) { Text("回收空闲内存") }
            }
            if (ruleUpdateFeedback.isNotEmpty()) {
                SupportingText(ruleUpdateFeedback)
            }
        }
    }
}
