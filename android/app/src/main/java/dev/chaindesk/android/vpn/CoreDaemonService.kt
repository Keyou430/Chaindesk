package dev.chaindesk.android.vpn

import android.app.Service
import android.content.Intent
import android.os.Bundle
import android.os.Handler
import android.os.HandlerThread
import android.os.IBinder
import android.os.Message
import android.os.Messenger
import dev.chaindesk.android.ChainDeskApplication
import dev.chaindesk.android.session.SessionState
import dev.chaindesk.core.CoreEngine
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch
import java.util.Collections
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicLong

/**
 * Isolated `:core` daemon process controller inspired by v2rayNG `:RunSoLibV2RayDaemon`,
 * providing bidirectional generation-verified Messenger IPC so killing/recreating the UI process
 * preserves live tunnel state, observed exit IPv4, and generation counters.
 */
class CoreDaemonService : Service() {
    private val daemonThread = HandlerThread("omni-core-daemon").apply { start() }
    private val generation = AtomicLong(0L)
    private val clients = Collections.newSetFromMap(ConcurrentHashMap<Messenger, Boolean>())
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)

    private val incomingMessenger = Messenger(
        Handler(daemonThread.looper) { msg ->
            handleMessage(msg)
            true
        },
    )

    override fun onCreate() {
        super.onCreate()
        val app = application as? ChainDeskApplication ?: return
        scope.launch {
            app.model.sessions.state.collect { state ->
                if (state.generation > generation.get()) {
                    generation.set(state.generation)
                }
                broadcastSnapshot(state)
            }
        }
    }

    private fun handleMessage(msg: Message) {
        val replyTo = msg.replyTo
        val reqGen = msg.data?.getLong(KEY_GENERATION, -1L) ?: -1L
        val app = application as? ChainDeskApplication
        when (msg.what) {
            MSG_REGISTER_CLIENT -> {
                if (replyTo != null) {
                    clients.add(replyTo)
                    app?.model?.sessions?.state?.value?.let { sendSnapshotTo(replyTo, it) }
                }
            }
            MSG_UNREGISTER_CLIENT -> {
                if (replyTo != null) clients.remove(replyTo)
            }
            MSG_PING_DAEMON -> {
                if (replyTo != null) {
                    val selfCheck = runCatching { CoreEngine.ruleManifest().optString("ruleVersion") }.getOrDefault("")
                    val reply = Message.obtain(null, MSG_DAEMON_STATUS).apply {
                        data = Bundle().apply {
                            putLong(KEY_GENERATION, generation.get())
                            putString(KEY_RULE_VERSION, selfCheck)
                        }
                    }
                    runCatching { replyTo.send(reply) }
                }
            }
            MSG_ADVANCE_GENERATION -> {
                if (reqGen > generation.get()) {
                    generation.set(reqGen)
                }
                if (replyTo != null) {
                    val reply = Message.obtain(null, MSG_DAEMON_STATUS).apply {
                        data = Bundle().apply { putLong(KEY_GENERATION, generation.get()) }
                    }
                    runCatching { replyTo.send(reply) }
                }
            }
        }
    }

    private fun broadcastSnapshot(state: SessionState) {
        val stale = ArrayList<Messenger>()
        for (client in clients) {
            if (!sendSnapshotTo(client, state)) {
                stale.add(client)
            }
        }
        stale.forEach { clients.remove(it) }
    }

    private fun sendSnapshotTo(client: Messenger, state: SessionState): Boolean {
        val msg = Message.obtain(null, MSG_SESSION_SNAPSHOT).apply {
            data = Bundle().apply {
                putString(KEY_PHASE, state.phase.name)
                putLong(KEY_GENERATION, state.generation)
                putString(KEY_FRONT_ID, state.frontId)
                putString(KEY_IPV4, state.ipv4)
                putString(KEY_ERROR_CODE, state.errorCode)
                putBoolean(KEY_TUN_CAPTURED, state.tunCaptured)
                putLong(KEY_NATIVE_SESSION_ID, state.nativeSessionId)
            }
        }
        return runCatching { client.send(msg) }.isSuccess
    }

    override fun onBind(intent: Intent?): IBinder = incomingMessenger.binder

    override fun onTrimMemory(level: Int) {
        super.onTrimMemory(level)
        if (level >= android.content.ComponentCallbacks2.TRIM_MEMORY_RUNNING_LOW ||
            level >= android.content.ComponentCallbacks2.TRIM_MEMORY_BACKGROUND
        ) {
            scope.launch { CoreEngine.trimMemory() }
        }
    }

    override fun onDestroy() {
        scope.cancel()
        clients.clear()
        daemonThread.quitSafely()
        super.onDestroy()
    }

    companion object {
        const val MSG_PING_DAEMON = 1
        const val MSG_ADVANCE_GENERATION = 2
        const val MSG_REGISTER_CLIENT = 3
        const val MSG_UNREGISTER_CLIENT = 4
        const val MSG_DAEMON_STATUS = 100
        const val MSG_SESSION_SNAPSHOT = 101

        const val KEY_GENERATION = "generation"
        const val KEY_RULE_VERSION = "ruleVersion"
        const val KEY_PHASE = "phase"
        const val KEY_FRONT_ID = "frontId"
        const val KEY_IPV4 = "ipv4"
        const val KEY_ERROR_CODE = "errorCode"
        const val KEY_TUN_CAPTURED = "tunCaptured"
        const val KEY_NATIVE_SESSION_ID = "nativeSessionId"
    }
}
