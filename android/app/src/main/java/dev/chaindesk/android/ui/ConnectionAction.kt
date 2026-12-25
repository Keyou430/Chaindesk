package dev.chaindesk.android.ui

import dev.chaindesk.android.AppState
import dev.chaindesk.android.profile.NodeCatalog
import dev.chaindesk.android.session.SessionPhase
import dev.chaindesk.android.session.SessionState

internal enum class ConnectionAction(val label: String) {
    Import("导入订阅"), Choose("选择节点"), SetExit("设置固定出口"), Settings("检查配置"),
    Connect("连接"), Retry("重新连接"), Cancel("取消连接"), Disconnect("断开连接"), Stopping("正在断开"),
}

internal fun connectionAction(app: AppState, session: SessionState): ConnectionAction {
    // 会话控制优先于配置检查，加载、测速和异常状态下也要能随时停止 VPN。
    if (session.phase == SessionPhase.Disconnecting) return ConnectionAction.Stopping
    if (session.phase == SessionPhase.Connecting || session.phase == SessionPhase.Probing) return ConnectionAction.Cancel
    if (session.active) return ConnectionAction.Disconnect
    if (app.nodes.isEmpty()) return ConnectionAction.Import
    val profile = app.profile
    if (app.nodes.none { it.id == profile.selectedFrontId && NodeCatalog.selectable(it, profile.excludedFrontIds) }) {
        return if (app.nodes.any { NodeCatalog.selectable(it, profile.excludedFrontIds) }) ConnectionAction.Choose
        else ConnectionAction.Settings
    }
    val missingCredentials = profile.exitAuthenticationRequired && (profile.exitUsername.isEmpty() || profile.exitPassword.isEmpty())
    if (profile.topologyMode == "chain" && (profile.exitHost.isBlank() || profile.exitPort !in 1..65535 || missingCredentials)) {
        return ConnectionAction.SetExit
    }
    return when (session.phase) {
        SessionPhase.Unconfigured -> ConnectionAction.Settings
        SessionPhase.RecoveryRequired -> ConnectionAction.Retry
        else -> ConnectionAction.Connect
    }
}

internal fun SessionState.canSwitchFront(): Boolean =
    !active || tunCaptured && phase in setOf(SessionPhase.Connected, SessionPhase.Degraded, SessionPhase.RecoveryRequired)
