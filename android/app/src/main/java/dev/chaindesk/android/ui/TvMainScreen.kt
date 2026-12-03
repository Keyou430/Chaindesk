package dev.chaindesk.android.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import dev.chaindesk.android.AppModel
import dev.chaindesk.android.AppState
import dev.chaindesk.android.session.SessionState
import dev.chaindesk.android.vpn.LanPairingServer

/**
 * Android TV & Wide-Landscape D-Pad Two-Pane Workbench with One-Time LAN Encrypted Pairing.
 */
@Composable
fun TvMainScreen(
    app: AppState,
    session: SessionState,
    model: AppModel,
    onConnect: () -> Unit,
    onDisconnect: () -> Unit,
    onSwitchFront: (String) -> Unit,
    onExitTvMode: () -> Unit,
) {
    var pairingServer by remember { mutableStateOf<LanPairingServer?>(null) }
    var pairingHint by remember { mutableStateOf("") }
    var receivedBundle by remember { mutableStateOf("") }
    var passphrase by remember { mutableStateOf("") }
    var pairMessage by remember { mutableStateOf("") }

    DisposableEffect(Unit) {
        onDispose { pairingServer?.close() }
    }

    Row(
        modifier = Modifier
            .fillMaxSize()
            .padding(24.dp),
        horizontalArrangement = Arrangement.spacedBy(20.dp),
    ) {
        // Left Pane: Large TV Tunnel Control + LAN Encrypted Pairing
        Column(
            modifier = Modifier.weight(1f),
            verticalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            Surface(tonalElevation = 2.dp, shape = MaterialTheme.shapes.large) {
                Column(Modifier.fillMaxWidth().padding(20.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                    Row(
                        Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text("OmniProxy TV 遥控工作台", style = MaterialTheme.typography.titleLarge)
                        OutlinedButton(
                            onClick = onExitTvMode,
                            modifier = Modifier.dpadFocusable(onExitTvMode),
                        ) { Text("标准视图") }
                    }
                    Text(
                        "当前状态: ${SessionLabels.title(session)}" +
                            (session.ipv4?.let { " · 出口 IPv4: $it" } ?: ""),
                        style = MaterialTheme.typography.bodyLarge,
                    )
                    Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                        if (!session.active) {
                            Button(
                                onClick = onConnect,
                                modifier = Modifier.dpadFocusable(onConnect),
                            ) { Text("遥控一键连接 (OK)") }
                        } else {
                            Button(
                                onClick = onDisconnect,
                                modifier = Modifier.dpadFocusable(onDisconnect),
                            ) { Text("遥控断开隧道") }
                        }
                        OutlinedButton(
                            onClick = model::batchPingNodes,
                            modifier = Modifier.dpadFocusable(model::batchPingNodes),
                        ) { Text("全节点测速") }
                    }
                }
            }

            Surface(tonalElevation = 2.dp, shape = MaterialTheme.shapes.large) {
                Column(Modifier.fillMaxWidth().padding(20.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    Text("局域网一次性加密投送配对 (OMNISYNC1)", style = MaterialTheme.typography.titleMedium)
                    Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        Button(
                            onClick = {
                                pairingServer?.close()
                                val srv = LanPairingServer { bundle ->
                                    receivedBundle = bundle
                                    pairMessage = "已收到加密同步包，请输入口令解密导入"
                                }
                                srv.start()
                                pairingServer = srv
                                pairingHint = srv.pairingEndpointHint()
                            },
                        ) { Text("开启 3 分钟局域网配对监听") }
                        if (pairingServer != null) {
                            OutlinedButton(onClick = {
                                pairingServer?.close()
                                pairingServer = null
                                pairingHint = ""
                            }) { Text("关闭监听") }
                        }
                    }
                    if (pairingHint.isNotEmpty()) {
                        Text("手机/桌面端投送地址: $pairingHint", style = MaterialTheme.typography.bodySmall)
                    }
                    if (receivedBundle.isNotEmpty()) {
                        OutlinedTextField(
                            value = passphrase,
                            onValueChange = { passphrase = it },
                            visualTransformation = PasswordVisualTransformation(),
                            modifier = Modifier.fillMaxWidth(),
                            label = { Text("输入 OMNISYNC1 解密口令") },
                        )
                        Button(onClick = {
                            model.importSyncBundle(receivedBundle, passphrase)
                            receivedBundle = ""
                            passphrase = ""
                            pairMessage = "已成功解密并应用跨端节点配置"
                        }) { Text("解密并应用配置") }
                    }
                    if (pairMessage.isNotEmpty()) {
                        Text(pairMessage, style = MaterialTheme.typography.bodySmall)
                    }
                }
            }
        }

        // Right Pane: D-Pad Focusable Node List
        Surface(
            modifier = Modifier.weight(1f),
            tonalElevation = 2.dp,
            shape = MaterialTheme.shapes.large,
        ) {
            Column(Modifier.fillMaxSize().padding(20.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Text("可用节点列表（方向键上下切换，OK 键选中）", style = MaterialTheme.typography.titleMedium)
                val validNodes = app.nodes.filter { it.rejection.isEmpty() && it.id !in app.profile.excludedFrontIds }
                if (validNodes.isEmpty()) {
                    Text("尚未导入节点，请使用左侧局域网配对或切换至标准视图导入订阅。")
                } else {
                    LazyColumn(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        items(validNodes, key = { it.id }) { node ->
                            val selected = node.id == app.profile.selectedFrontId
                            val delay = app.nodeDelays[node.id]
                            val activateNode = {
                                if (session.active) onSwitchFront(node.id) else model.selectFront(node.id)
                            }
                            Surface(
                                tonalElevation = if (selected) 4.dp else 0.dp,
                                shape = MaterialTheme.shapes.medium,
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .dpadFocusable(activateNode),
                            ) {
                                Row(
                                    Modifier.fillMaxWidth().padding(14.dp),
                                    horizontalArrangement = Arrangement.SpaceBetween,
                                    verticalAlignment = Alignment.CenterVertically,
                                ) {
                                    Column(Modifier.weight(1f)) {
                                        Text(
                                            (if (selected) "● " else "") + node.name,
                                            style = MaterialTheme.typography.bodyLarge,
                                        )
                                        Text(
                                            "${node.protocol.uppercase()} · ${node.server}:${node.port}",
                                            style = MaterialTheme.typography.labelSmall,
                                        )
                                    }
                                    if (delay != null) {
                                        Text(if (delay > 0) "${delay}ms" else "超时")
                                    }
                                    OutlinedButton(onClick = activateNode) {
                                        Text(if (selected) "当前" else "切换")
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}
