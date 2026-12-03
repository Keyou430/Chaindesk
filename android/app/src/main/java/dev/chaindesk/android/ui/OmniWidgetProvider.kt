package dev.chaindesk.android.ui

import android.app.PendingIntent
import android.appwidget.AppWidgetManager
import android.appwidget.AppWidgetProvider
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.net.VpnService
import android.widget.RemoteViews
import dev.chaindesk.android.ChainDeskApplication
import dev.chaindesk.android.MainActivity
import dev.chaindesk.android.R
import dev.chaindesk.android.session.SessionIntent
import dev.chaindesk.android.session.SessionPhase
import dev.chaindesk.android.vpn.ChainVpnService

/**
 * Home Screen Toggle AppWidget for OmniProxy.
 */
class OmniWidgetProvider : AppWidgetProvider() {
    override fun onUpdate(context: Context, appWidgetManager: AppWidgetManager, appWidgetIds: IntArray) {
        updateAllWidgets(context, appWidgetManager, appWidgetIds)
    }

    override fun onReceive(context: Context, intent: Intent) {
        super.onReceive(context, intent)
        if (intent.action == ACTION_TOGGLE) {
            val app = context.applicationContext as? ChainDeskApplication ?: return
            val session = app.model.sessions.state.value
            if (session.active) {
                app.model.sessions.submit(SessionIntent.Disconnect)
                context.startService(Intent(context, ChainVpnService::class.java).setAction(ChainVpnService.ACTION_STOP))
            } else {
                val front = app.model.candidates().firstOrNull()
                if (front == null || VpnService.prepare(context) != null) {
                    context.startActivity(Intent(context, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
                } else {
                    val next = app.model.sessions.submit(SessionIntent.Connect(front.id))
                    if (next.phase == SessionPhase.Connecting) {
                        context.startForegroundService(
                            Intent(context, ChainVpnService::class.java)
                                .setAction(ChainVpnService.ACTION_CONNECT)
                                .putExtra(ChainVpnService.EXTRA_GENERATION, next.generation)
                                .putExtra(ChainVpnService.EXTRA_FRONT_ID, front.id),
                        )
                    }
                }
            }
            refresh(context)
        }
    }

    companion object {
        const val ACTION_TOGGLE = "dev.omniproxy.android.ACTION_WIDGET_TOGGLE"

        fun refresh(context: Context) {
            val mgr = AppWidgetManager.getInstance(context) ?: return
            val ids = mgr.getAppWidgetIds(ComponentName(context, OmniWidgetProvider::class.java))
            if (ids.isNotEmpty()) {
                updateAllWidgets(context, mgr, ids)
            }
        }

        private fun updateAllWidgets(context: Context, mgr: AppWidgetManager, ids: IntArray) {
            val app = context.applicationContext as? ChainDeskApplication
            val phase = app?.model?.sessions?.state?.value?.phase ?: SessionPhase.Disconnected
            val label = if (phase == SessionPhase.Connected) "OmniProxy · 已连接" else "OmniProxy · ${phase.name}"
            val togglePi = PendingIntent.getBroadcast(
                context,
                0,
                Intent(context, OmniWidgetProvider::class.java).setAction(ACTION_TOGGLE),
                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
            )
            for (id in ids) {
                val views = RemoteViews(context.packageName, R.layout.omni_widget)
                views.setTextViewText(R.id.omni_widget_status, label)
                views.setOnClickPendingIntent(R.id.omni_widget_btn, togglePi)
                mgr.updateAppWidget(id, views)
            }
        }
    }
}
