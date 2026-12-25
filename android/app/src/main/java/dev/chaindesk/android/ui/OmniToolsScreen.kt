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
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import dev.chaindesk.android.AppModel
import dev.chaindesk.android.AppState
import dev.chaindesk.android.vpn.TunStackController
import dev.chaindesk.core.CoreEngine
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.json.JSONArray

@Composable
fun OmniToolsScreen(
    app: AppState,
    model: AppModel,
    sessionActive: Boolean,
) {
    val editable = app.loaded && !app.busy && !sessionActive
    var sharedUri by remember(app.revision) { mutableStateOf("") }
    var topology by rememberSaveable(app.revision) { mutableStateOf(app.profile.topologyMode) }
    var perAppMode by rememberSaveable(app.revision) { mutableStateOf(app.profile.perAppMode) }
    var perAppPkgs by rememberSaveable(app.revision) { mutableStateOf(app.profile.perAppPackages.joinToString(", ")) }
    var tunStack by rememberSaveable(app.revision) { mutableStateOf(app.profile.tunStack) }
    var enableFragment by rememberSaveable(app.revision) { mutableStateOf(app.profile.enableFragment) }
    var enableNoise by rememberSaveable(app.revision) { mutableStateOf(app.profile.enableNoise) }
    var browserDialer by rememberSaveable(app.revision) { mutableStateOf(app.profile.browserDialer) }
    var enableUdp by rememberSaveable(app.revision) { mutableStateOf(app.profile.enableUdp) }
    var blockQuic by rememberSaveable(app.revision) { mutableStateOf(app.profile.blockQuic) }
    var allowInsecureTls by rememberSaveable(app.revision) { mutableStateOf(app.profile.allowInsecureTls) }
    var enableMux by rememberSaveable(app.revision) { mutableStateOf(app.profile.enableMux) }
    var showAppPicker by rememberSaveable { mutableStateOf(false) }
    var unlockProbeAddr by rememberSaveable { mutableStateOf("127.0.0.1:10808") }
    var probingUnlock by rememberSaveable { mutableStateOf(false) }
    var unlockFeedback by rememberSaveable { mutableStateOf("") }
    var unlockResultsRaw by rememberSaveable { mutableStateOf("") }
    val uiScope = rememberCoroutineScope()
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

    var syncPassphrase by remember { mutableStateOf("") }
    var syncBundle by remember { mutableStateOf("") }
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
        ScreenHeading("工具", if (sessionActive) "修改配置或恢复同步前，请先断开连接。" else "按需调整高级设置，或在设备间同步配置。")
        app.errorCode?.let { ErrorNotice(it, model::clearError) }
        if (app.nodes.isNotEmpty()) {
            ExpandableSection("导出当前节点", subtitle = "分享链接可能包含凭证，请妥善保管") {
                OutlinedButton(
                    onClick = {
                        if (sharedUri.isNotEmpty()) sharedUri = ""
                        else sharedUri = model.exportSelectedUri().orEmpty()
                    },
                    enabled = app.loaded && !app.busy && app.profile.selectedFrontId.isNotBlank(),
                ) { Text(if (sharedUri.isEmpty()) "显示分享链接" else "隐藏分享链接") }
                if (sharedUri.isNotEmpty()) {
                    OutlinedTextField(
                        value = sharedUri, onValueChange = {}, readOnly = true,
                        modifier = Modifier.fillMaxWidth(), maxLines = 4, label = { Text("节点分享链接") },
                    )
                }
            }
        }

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
                    enabled = editable,
                    selected = topology == "single",
                    onClick = { topology = "single" },
                    label = { Text("普通单跳直连") },
                )
                FilterChip(
                    enabled = editable,
                    selected = topology == "chain",
                    onClick = { topology = "chain" },
                    label = { Text("固定出口链式") },
                )
                FilterChip(
                    enabled = editable,
                    selected = tunStack == TunStackController.STACK_SING_TUN,
                    onClick = { tunStack = TunStackController.STACK_SING_TUN },
                    label = { Text("TUN: sing-tun") },
                )
                FilterChip(
                    enabled = editable,
                    selected = tunStack == TunStackController.STACK_HEV_TUNNEL,
                    onClick = { tunStack = TunStackController.STACK_HEV_TUNNEL },
                    label = { Text("TUN: hev-socks5") },
                )
            }

            ToggleRow(
                title = "Xray TLS / REALITY 握手分片 (Fragment)",
                description = "拆分 TLS ClientHello 绕过 SNI 深度包检测阻断",
                checked = enableFragment,
                enabled = editable,
                onChange = { enableFragment = it },
            )
            ToggleRow(
                title = "Xray UDP 抗特征噪声 (FinalMask Noise)",
                description = "对抗 QUIC / WireGuard / HY2 握手协议指纹识别",
                checked = enableNoise,
                enabled = editable,
                onChange = { enableNoise = it },
            )
            ToggleRow(
                title = "Android Conscrypt 原生浏览器指纹拨号",
                description = "复用系统 TLS 栈指纹服务 XHTTP 传输层",
                checked = browserDialer,
                enabled = editable,
                onChange = { browserDialer = it },
            )
            ToggleRow(
                title = "启用受控 UDP / QUIC 流量转发",
                description = "允许游戏、语音与 HTTP/3 QUIC 流量经隧道转发",
                checked = enableUdp,
                enabled = editable,
                onChange = { enableUdp = it },
            )
            ToggleRow(
                title = "阻断 QUIC 与 853 加密 DNS 侧漏",
                description = "强制浏览器回退 HTTPS/TCP 走代理，避免 HTTP/3 直连泄漏",
                checked = blockQuic,
                enabled = editable,
                onChange = { blockQuic = it },
            )
            ToggleRow(
                title = "兼容机场自签证书节点 (skip-cert-verify)",
                description = "仅对原订阅已声明自签证书的伪装节点放行 TLS 校验",
                checked = allowInsecureTls,
                enabled = editable,
                onChange = { allowInsecureTls = it },
            )
            ToggleRow(
                title = "启用 Xray Mux.Cool 多路并发复用",
                description = "通过单条 TLS/REALITY 连接复用多路小包请求，降低握手开销",
                checked = enableMux,
                enabled = editable,
                onChange = { enableMux = it },
            )

            SupportingText("分应用代理策略 (Per-App VPN)")
            Row(
                modifier = Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                listOf("off" to "全局应用接管", "allow" to "仅代理白名单", "disallow" to "绕过黑名单").forEach { (mode, label) ->
                    FilterChip(
                        enabled = editable,
                        selected = perAppMode == mode,
                        onClick = { perAppMode = mode },
                        label = { Text(label) },
                    )
                }
            }
            if (perAppMode != "off") {
                OutlinedButton(
                    enabled = editable,
                    onClick = { showAppPicker = true },
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Text("可视化勾选已安装应用 (AppPicker)")
                }
                OutlinedTextField(
                    enabled = editable,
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
                        blockQuic = blockQuic,
                        allowInsecureTls = allowInsecureTls,
                        enableMux = enableMux,
                    )
                },
                enabled = editable,
                modifier = Modifier.fillMaxWidth().heightIn(min = 50.dp),
            ) {
                Text("保存高级设置")
            }
        }

        // 2b. AI & Streaming Unlock Probe (Port-Isolated Check)
        ExpandableSection(
            title = "AI / 流媒体解锁实测",
            subtitle = "经本地 SOCKS5 代理端口验证 Claude / ChatGPT / Gemini 可用性与地区",
            initiallyExpanded = false,
        ) {
            SupportingText("请先启动上方「纯端口模式 (10808)」或输入已运行的本地 SOCKS5 端口执行探测。")
            OutlinedTextField(
                value = unlockProbeAddr,
                onValueChange = { unlockProbeAddr = it },
                modifier = Modifier.fillMaxWidth(),
                singleLine = true,
                label = { Text("本地 SOCKS5 探测地址") },
            )
            Button(
                onClick = {
                    val targetAddr = unlockProbeAddr.trim()
                    if (targetAddr.isEmpty()) {
                        unlockFeedback = "请输入本地 SOCKS5 地址"
                        return@Button
                    }
                    probingUnlock = true
                    unlockFeedback = ""
                    uiScope.launch {
                        val res = runCatching {
                            withContext(Dispatchers.IO) { CoreEngine.probeUnlock(targetAddr) }
                        }
                        probingUnlock = false
                        res.onSuccess { obj ->
                            val arr = obj.optJSONArray("results") ?: JSONArray()
                            unlockResultsRaw = arr.toString()
                            unlockFeedback = "已完成 ${arr.length()} 项 AI 与流媒体解锁实测"
                        }.onFailure { err ->
                            unlockFeedback = "探测失败：${err.message}"
                        }
                    }
                },
                enabled = !probingUnlock,
                modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp),
            ) {
                Text(if (probingUnlock) "正在探测中..." else "开始解锁实测")
            }
            if (unlockFeedback.isNotEmpty()) {
                SupportingText(unlockFeedback)
            }
            if (unlockResultsRaw.isNotEmpty()) {
                val resultsArr = runCatching { JSONArray(unlockResultsRaw) }.getOrNull() ?: JSONArray()
                for (idx in 0 until resultsArr.length()) {
                    val item = resultsArr.optJSONObject(idx) ?: continue
                    val svc = item.optString("service")
                    val status = item.optString("status")
                    val region = item.optString("region")
                    val ms = item.optLong("latencyMs", 0L)
                    Row(
                        Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Column(Modifier.weight(1f)) {
                            Text(svc, style = MaterialTheme.typography.bodyMedium)
                            SupportingText("${region.ifBlank { "--" }} · ${ms}ms")
                        }
                        StatusBadge(
                            label = status.uppercase(),
                            containerColor = when (status) {
                                "unlocked" -> MaterialTheme.colorScheme.primaryContainer
                                "restricted", "risky_challenge" -> MaterialTheme.colorScheme.tertiaryContainer
                                else -> MaterialTheme.colorScheme.errorContainer
                            },
                            contentColor = when (status) {
                                "unlocked" -> MaterialTheme.colorScheme.onPrimaryContainer
                                "restricted", "risky_challenge" -> MaterialTheme.colorScheme.onTertiaryContainer
                                else -> MaterialTheme.colorScheme.onErrorContainer
                            },
                        )
                    }
                }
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
                        syncFeedback = ""
                    },
                    enabled = editable && syncBundle.isNotBlank() && syncPassphrase.isNotEmpty(),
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
