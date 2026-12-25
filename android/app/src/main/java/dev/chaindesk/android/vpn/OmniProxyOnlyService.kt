package dev.chaindesk.android.vpn

import android.Manifest
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Intent
import android.content.pm.PackageManager
import android.content.pm.ServiceInfo
import android.net.ConnectivityManager
import android.os.Build
import android.os.Handler
import android.os.HandlerThread
import android.os.IBinder
import dev.chaindesk.android.ChainDeskApplication
import dev.chaindesk.android.MainActivity
import dev.chaindesk.android.R
import dev.chaindesk.core.CoreEngine
import dev.chaindesk.core.NativeBridge
import dev.chaindesk.core.PlatformCallbacks
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.net.Inet4Address

/**
 * Foreground Local SOCKS5 Proxy-Only Service ported from v2rayNG's `V2RayProxyOnlyService.kt`.
 * Runs inside `:core` without capturing an Android VpnService TUN interface, exposing a local
 * loopback SOCKS5 port (`127.0.0.1:10808`) for browsers, Termux, or opt-in Root TProxy.
 */
class OmniProxyOnlyService : Service(), PlatformCallbacks {
    private val workerThread = HandlerThread("omni-proxy-only").apply { start() }
    private val worker = Handler(workerThread.looper)
    @Volatile
    private var activeSessionId = 0L

    override fun onCreate() {
        super.onCreate()
        getSystemService(NotificationManager::class.java).createNotificationChannel(
            NotificationChannel(CHANNEL_ID, getString(R.string.vpn_channel), NotificationManager.IMPORTANCE_LOW),
        )
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (intent?.action == ACTION_STOP) {
            worker.post {
                stopProxySession()
                stopForeground(STOP_FOREGROUND_REMOVE)
                stopSelf()
            }
            return START_NOT_STICKY
        }
        val port = intent?.getIntExtra(EXTRA_LOCAL_PORT, DEFAULT_SOCKS_PORT)?.coerceIn(1024, 65535) ?: DEFAULT_SOCKS_PORT
        if (Build.VERSION.SDK_INT >= 33 && checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) {
            stopSelf(startId)
            return START_NOT_STICKY
        }
        val notif = buildNotification("本地代理模式运行中 · 127.0.0.1:$port")
        if (Build.VERSION.SDK_INT >= 34) {
            startForeground(NOTIF_ID, notif, ServiceInfo.FOREGROUND_SERVICE_TYPE_SYSTEM_EXEMPTED)
        } else {
            startForeground(NOTIF_ID, notif)
        }
        worker.post { startProxySession(port) }
        return START_NOT_STICKY
    }

    private fun startProxySession(localPort: Int) {
        stopProxySession()
        val app = application as? ChainDeskApplication ?: return
        app.model.reloadSyncForDaemon()
        val state = app.model.state.value
        val profile = state.profile
        val node = app.model.candidates(profile).firstOrNull() ?: return
        val cm = getSystemService(ConnectivityManager::class.java)
        val net = cm.activeNetwork ?: return
        val resolved = JSONObject()
        val nodeDoc = JSONObject(node.document)
        val srv = nodeDoc.optString("server")
        if (srv.isNotEmpty()) {
            val ip = runCatching {
                net.getAllByName(srv).filterIsInstance<Inet4Address>().firstOrNull()?.hostAddress
            }.getOrNull() ?: return
            resolved.put(srv, ip)
        }
        if (profile.topologyMode != "single" && profile.exitHost.isNotEmpty()) {
            val ip = runCatching {
                net.getAllByName(profile.exitHost).filterIsInstance<Inet4Address>().firstOrNull()?.hostAddress
            }.getOrNull() ?: return
            resolved.put(profile.exitHost, ip)
        }
        val omni = JSONObject()
            .put("topology", profile.topologyMode)
            .put("hops", JSONArray().put(nodeDoc))
            .put("preset", profile.preset)
            .put("ruleVersion", state.ruleVersion)
            .put("enableUdp", profile.enableUdp)
            .put("blockQuic", profile.blockQuic)
            .put("allowInsecureTls", profile.allowInsecureTls)
            .put(
                "antiDpi",
                JSONObject()
                    .put("enableFragment", profile.enableFragment)
                    .put("enableNoise", profile.enableNoise)
                    .put("enableMux", profile.enableMux),
            )
        if (profile.topologyMode != "single" && profile.exitHost.isNotEmpty()) {
            omni.put("exit", JSONObject().put("host", profile.exitHost).put("port", profile.exitPort).put("username", profile.exitUsername).put("password", profile.exitPassword))
        }
        val payload = JSONObject()
            .put("omni", omni)
            .put("resolvedHosts", resolved)
            .put("tunStack", "proxy_only")
            .put("localSocksPort", localPort)
            .put("xrayBinaryPath", File(applicationInfo.nativeLibraryDir, "libxray_exec.so").takeIf { it.isFile }?.absolutePath.orEmpty())
            .put("xrayAssetDir", File(noBackupFilesDir, "rules").absolutePath)
            .toString()
            .toByteArray(Charsets.UTF_8)
        try {
            val info = CoreEngine.startOmni(payload, -1, net.networkHandle, this)
            activeSessionId = info.optLong("sessionId", 0L)
        } catch (_: Exception) {
            stopSelf()
        } finally {
            payload.fill(0)
        }
    }

    private fun stopProxySession() {
        val id = activeSessionId
        if (id != 0L) {
            NativeBridge.blockSockets(id)
            NativeBridge.stop(id)
            activeSessionId = 0L
        }
    }

    override fun protectSocket(fd: Int, networkHandle: Long): Boolean = true

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onDestroy() {
        stopProxySession()
        workerThread.quitSafely()
        super.onDestroy()
    }

    private fun buildNotification(text: String): Notification {
        val openPi = PendingIntent.getActivity(this, 0, Intent(this, MainActivity::class.java), PendingIntent.FLAG_IMMUTABLE)
        val stopPi = PendingIntent.getService(this, 1, Intent(this, OmniProxyOnlyService::class.java).setAction(ACTION_STOP), PendingIntent.FLAG_IMMUTABLE)
        return Notification.Builder(this, CHANNEL_ID)
            .setSmallIcon(android.R.drawable.stat_sys_warning)
            .setContentTitle(getString(R.string.app_name))
            .setContentText(text)
            .setContentIntent(openPi)
            .setOngoing(true)
            .addAction(Notification.Action.Builder(null, getString(R.string.vpn_stop), stopPi).build())
            .build()
    }

    companion object {
        const val ACTION_START = "dev.omniproxy.android.PROXY_ONLY_START"
        const val ACTION_STOP = "dev.omniproxy.android.PROXY_ONLY_STOP"
        const val EXTRA_LOCAL_PORT = "localPort"
        const val DEFAULT_SOCKS_PORT = 10808
        private const val CHANNEL_ID = "omni-proxy-only"
        private const val NOTIF_ID = 11
    }
}
