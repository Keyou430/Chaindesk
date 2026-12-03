package dev.chaindesk.android.vpn

import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.ServiceConnection
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.os.Message
import android.os.Messenger
import dev.chaindesk.android.session.SessionController
import java.io.Closeable
import java.util.concurrent.atomic.AtomicBoolean

/**
 * UI-process Messenger client that binds to [CoreDaemonService] in `:core` and synchronizes
 * live [SessionController] state snapshots across process recreation.
 */
class DaemonClient(
    private val context: Context,
    private val sessions: SessionController,
) : Closeable {
    private val bound = AtomicBoolean(false)
    @Volatile
    private var serviceMessenger: Messenger? = null

    private val clientMessenger = Messenger(
        Handler(Looper.getMainLooper()) { msg ->
            if (msg.what == CoreDaemonService.MSG_SESSION_SNAPSHOT) {
                val data = msg.data
                if (data != null) {
                    val phase = data.getString(CoreDaemonService.KEY_PHASE).orEmpty()
                    val gen = data.getLong(CoreDaemonService.KEY_GENERATION, 0L)
                    val frontId = data.getString(CoreDaemonService.KEY_FRONT_ID).orEmpty()
                    val ipv4 = data.getString(CoreDaemonService.KEY_IPV4)
                    val err = data.getString(CoreDaemonService.KEY_ERROR_CODE)
                    val captured = data.getBoolean(CoreDaemonService.KEY_TUN_CAPTURED, false)
                    val nativeId = data.getLong(CoreDaemonService.KEY_NATIVE_SESSION_ID, 0L)
                    if (gen > 0L || captured) {
                        sessions.syncFromDaemonSnapshot(phase, gen, frontId, ipv4, err, captured, nativeId)
                    }
                }
            }
            true
        },
    )

    private val connection = object : ServiceConnection {
        override fun onServiceConnected(name: ComponentName?, binder: IBinder?) {
            val remote = Messenger(binder ?: return)
            serviceMessenger = remote
            val register = Message.obtain(null, CoreDaemonService.MSG_REGISTER_CLIENT).apply {
                replyTo = clientMessenger
            }
            runCatching { remote.send(register) }
        }

        override fun onServiceDisconnected(name: ComponentName?) {
            serviceMessenger = null
        }
    }

    fun connect() {
        if (!bound.compareAndSet(false, true)) return
        val intent = Intent(context, CoreDaemonService::class.java)
        runCatching { context.bindService(intent, connection, Context.BIND_AUTO_CREATE) }
            .onFailure { bound.set(false) }
    }

    override fun close() {
        if (!bound.compareAndSet(true, false)) return
        serviceMessenger?.let { remote ->
            val unreg = Message.obtain(null, CoreDaemonService.MSG_UNREGISTER_CLIENT).apply {
                replyTo = clientMessenger
            }
            runCatching { remote.send(unreg) }
        }
        serviceMessenger = null
        runCatching { context.unbindService(connection) }
    }
}
