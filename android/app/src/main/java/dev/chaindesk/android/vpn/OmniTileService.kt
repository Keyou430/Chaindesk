package dev.chaindesk.android.vpn

import android.content.Intent
import android.net.VpnService
import android.service.quicksettings.Tile
import android.service.quicksettings.TileService
import dev.chaindesk.android.ChainDeskApplication
import dev.chaindesk.android.MainActivity
import dev.chaindesk.android.session.SessionIntent
import dev.chaindesk.android.session.SessionPhase

/**
 * Quick Settings Tile ported from v2rayNG `QSTileService.kt` and wired into
 * OmniProxy's generation-based [dev.chaindesk.android.session.SessionController].
 */
class OmniTileService : TileService() {
    private var daemonClient: DaemonClient? = null

    override fun onStartListening() {
        super.onStartListening()
        val app = application as? ChainDeskApplication
        if (app != null && daemonClient == null) {
            daemonClient = DaemonClient(this, app.model.sessions).also { it.connect() }
        }
        syncTileState()
    }

    override fun onStopListening() {
        daemonClient?.close()
        daemonClient = null
        super.onStopListening()
    }

    override fun onClick() {
        super.onClick()
        val app = application as? ChainDeskApplication ?: return
        val session = app.model.sessions.state.value
        if (session.active) {
            startService(Intent(this, ChainVpnService::class.java).setAction(ChainVpnService.ACTION_STOP))
            syncTileState()
            return
        }
        val candidates = app.model.candidates()
        if (candidates.isEmpty() || VpnService.prepare(this) != null) {
            val launch = Intent(this, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            startActivity(launch)
            return
        }
        val front = candidates.first()
        val next = app.model.sessions.submit(SessionIntent.Connect(front.id))
        if (next.phase == SessionPhase.Connecting) {
            startForegroundService(
                Intent(this, ChainVpnService::class.java)
                    .setAction(ChainVpnService.ACTION_CONNECT)
                    .putExtra(ChainVpnService.EXTRA_GENERATION, next.generation)
                    .putExtra(ChainVpnService.EXTRA_FRONT_ID, front.id),
            )
        }
        syncTileState()
    }

    private fun syncTileState() {
        val tile = qsTile ?: return
        val app = application as? ChainDeskApplication
        val phase = app?.model?.sessions?.state?.value?.phase ?: SessionPhase.Unconfigured
        tile.state = when (phase) {
            SessionPhase.Connected -> Tile.STATE_ACTIVE
            SessionPhase.Unconfigured -> Tile.STATE_UNAVAILABLE
            else -> Tile.STATE_INACTIVE
        }
        if (android.os.Build.VERSION.SDK_INT >= android.os.Build.VERSION_CODES.Q) {
            tile.subtitle = phase.name
        }
        tile.updateTile()
    }
}
