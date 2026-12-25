package dev.chaindesk.android.ui

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.path
import androidx.compose.ui.unit.dp
import dev.chaindesk.android.AppModel

@Composable
fun ChainDeskApp(
    model: AppModel,
    editor: ProfileEditor,
    onImportFile: () -> Unit,
    onConnect: () -> Unit,
    onDisconnect: () -> Unit,
    onSwitchFront: (String) -> Unit,
    diagnosticPreview: String?,
    diagnosticHash: String?,
    onPreviewDiagnostics: () -> Unit,
    onExportDiagnostics: () -> Unit,
    onImportQrImage: () -> Unit = {},
) {
    val app by model.state.collectAsState()
    val session by model.sessions.state.collectAsState()
    val configuration = androidx.compose.ui.platform.LocalConfiguration.current
    val isTelevisionDefault = (configuration.uiMode and android.content.res.Configuration.UI_MODE_TYPE_MASK) ==
        android.content.res.Configuration.UI_MODE_TYPE_TELEVISION
    var tvMode by rememberSaveable { mutableStateOf(isTelevisionDefault) }
    var tab by rememberSaveable { mutableIntStateOf(0) }
    var pendingTab by rememberSaveable { mutableIntStateOf(-1) }
    fun navigate(destination: Int) {
        if (destination == tab) return
        if (tab == 1 && editor.hasChanges) pendingTab = destination
        else if (destination == 4) tvMode = true
        else tab = destination
    }
    LaunchedEffect(app.loaded, app.revision) {
        if (app.loaded) editor.load(app.profile, app.revision)
    }
    ChainDeskTheme {
        if (tvMode) {
            Surface(Modifier.fillMaxSize(), color = MaterialTheme.colorScheme.background) {
                TvMainScreen(
                    app = app,
                    session = session,
                    model = model,
                    onConnect = onConnect,
                    onDisconnect = onDisconnect,
                    onSwitchFront = onSwitchFront,
                    onExitTvMode = { tvMode = false },
                )
            }
            return@ChainDeskTheme
        }
        BackHandler(enabled = tab != 0) { navigate(0) }
        if (pendingTab >= 0) {
            AlertDialog(
                onDismissRequest = { pendingTab = -1 },
                title = { Text("有未保存的设置") },
                text = { Text("返回编辑可保存修改，直接离开将放弃本次修改。") },
                dismissButton = { TextButton(onClick = { pendingTab = -1 }) { Text("继续编辑") } },
                confirmButton = {
                    TextButton(onClick = {
                        editor.discardChanges()
                        if (pendingTab == 4) tvMode = true else tab = pendingTab
                        pendingTab = -1
                    }) { Text("放弃并离开") }
                },
            )
        }
        Scaffold(
            containerColor = MaterialTheme.colorScheme.background,
            topBar = {
                Surface(color = MaterialTheme.colorScheme.surface, tonalElevation = 1.dp) {
                    Column(Modifier.statusBarsPadding()) {
                        Row(
                            Modifier
                                .fillMaxWidth()
                                .padding(horizontal = 20.dp, vertical = 2.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            if (tab == 1 && editor.hasChanges) {
                                Text("未保存", Modifier.weight(1f), style = MaterialTheme.typography.titleMedium)
                                TextButton(enabled = !app.busy, onClick = {
                                    editor.discardChanges()
                                    model.clearError()
                                }) { Text("撤销") }
                                Button(
                                    enabled = app.loaded && !app.busy && !session.active,
                                    onClick = { editor.validatedProfile()?.let(model::saveProfile) },
                                ) { Text("保存设置") }
                            } else {
                                Text("OmniProxy", Modifier.weight(1f), style = MaterialTheme.typography.titleLarge)
                                TextButton(onClick = { navigate(4) }) {
                                    Text("电视模式", style = MaterialTheme.typography.labelLarge)
                                }
                            }
                        }
                        if (tab == 1 && editor.hasChanges) {
                            (editor.errorCode ?: app.errorCode)?.let {
                                Text(SessionLabels.error(it), Modifier.padding(horizontal = 20.dp, vertical = 6.dp),
                                    color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodyMedium)
                            }
                        }
                        if (app.busy || !app.loaded) {
                            LinearProgressIndicator(Modifier.fillMaxWidth())
                        } else {
                            HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.5f))
                        }
                    }
                }
            },
            bottomBar = {
                NavigationBar(
                    containerColor = MaterialTheme.colorScheme.surface,
                    tonalElevation = 2.dp,
                ) {
                    listOf("连接", "订阅", "工具", "诊断").forEachIndexed { index, title ->
                        NavigationBarItem(
                            selected = tab == index,
                            onClick = { navigate(index) },
                            icon = {
                                Icon(
                                    imageVector = navigationIcons[index],
                                    contentDescription = null,
                                    modifier = Modifier.size(22.dp),
                                )
                            },
                            label = { Text(title) },
                        )
                    }
                }
            },
        ) { padding ->
            Box(Modifier.fillMaxSize().padding(padding), contentAlignment = Alignment.TopCenter) {
                Box(Modifier.widthIn(max = 760.dp).fillMaxHeight()) {
                    when (tab) {
                        0 -> ConnectionScreen(
                            app = app,
                            session = session,
                            onConnect = onConnect,
                            onDisconnect = onDisconnect,
                            onSelectFront = { if (session.active) onSwitchFront(it) else model.selectFront(it) },
                            onOpenProfile = { tab = 1 },
                            onImportFile = onImportFile,
                            onToggleTopology = model::setTopologyMode,
                            onSetPreset = model::setRoutingPreset,
                            onImportText = model::importClipboardOrDeepLink,
                            onImportQrImage = onImportQrImage,
                            onSaveQuickExit = model::saveQuickExit,
                            onBatchPing = model::batchPingNodes,
                            onPickFastest = model::pingAndSelectFastest,
                            onApplyShieldGear = model::applyShieldGear,
                            onEnableInsecureTlsAndReping = model::enableInsecureTlsAndReping,
                            onDismissError = model::clearError,
                        )
                        1 -> ProfileScreen(
                            app, session, editor, onImportFile, onImportQrImage, model::importClipboardOrDeepLink,
                            model::refreshRemoteSubscription,
                            onSelectFront = { if (session.active) onSwitchFront(it) else model.selectFront(it) },
                            onExcludeFront = model::excludeFront,
                            onForgetCredentials = model::forgetCredentials,
                            onResetProfile = model::resetProfile,
                            onDismissError = model::clearError,
                        )
                        2 -> OmniToolsScreen(app, model, session.active)
                        else -> DiagnosticsScreen(app, diagnosticPreview, diagnosticHash, onPreviewDiagnostics, onExportDiagnostics, model::clearError)
                    }
                }
            }
        }
    }
}

/**
 * 4 crisp vector icons using Color.White stroke so Material3 Icon tints them automatically
 * via LocalContentColor in both Light and Dark themes.
 */
private val navigationIcons = List(4) { index ->
    ImageVector.Builder(
        name = "omni_nav_$index",
        defaultWidth = 24.dp,
        defaultHeight = 24.dp,
        viewportWidth = 24f,
        viewportHeight = 24f,
    ).apply {
        path(
            stroke = SolidColor(Color.White),
            strokeLineWidth = 1.9f,
            strokeLineCap = StrokeCap.Round,
            strokeLineJoin = StrokeJoin.Round,
        ) {
            when (index) {
                // 0: Shield / Optical Bay
                0 -> {
                    moveTo(12f, 3f)
                    lineTo(19f, 6f)
                    lineTo(19f, 11.5f)
                    curveTo(19f, 16.2f, 16f, 19.6f, 12f, 21f)
                    curveTo(8f, 19.6f, 5f, 16.2f, 5f, 11.5f)
                    lineTo(5f, 6f)
                    close()
                    moveTo(9.5f, 12f)
                    lineTo(11.3f, 13.8f)
                    lineTo(15f, 10.1f)
                }
                // 1: Sliders / Subscription Config
                1 -> {
                    moveTo(4f, 6f); lineTo(20f, 6f)
                    moveTo(4f, 12f); lineTo(20f, 12f)
                    moveTo(4f, 18f); lineTo(20f, 18f)
                    moveTo(8f, 4f); lineTo(8f, 8f)
                    moveTo(16f, 10f); lineTo(16f, 14f)
                    moveTo(10f, 16f); lineTo(10f, 20f)
                }
                // 2: Bolt / Core Lab
                2 -> {
                    moveTo(13f, 2.5f)
                    lineTo(5.5f, 13.5f)
                    lineTo(11.5f, 13.5f)
                    lineTo(10.5f, 21.5f)
                    lineTo(18.5f, 10.5f)
                    lineTo(12.5f, 10.5f)
                    close()
                }
                // 3: Pulse / Diagnostics & Observe
                else -> {
                    moveTo(3f, 12f)
                    lineTo(7f, 12f)
                    lineTo(9.8f, 6f)
                    lineTo(14.2f, 18f)
                    lineTo(17f, 12f)
                    lineTo(21f, 12f)
                }
            }
        }
    }.build()
}
