package dev.chaindesk.android.vpn

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.net.VpnService
import dev.chaindesk.android.ChainDeskApplication
import dev.chaindesk.android.session.SessionIntent
import dev.chaindesk.android.session.SessionPhase
import java.io.File
import java.security.MessageDigest
import java.security.SecureRandom

/**
 * Explicit Tasker / Automation BroadcastReceiver hardened with a per-install CSPRNG bearer token
 * so untrusted third-party apps cannot silently start or stop the VPN without user authorization.
 */
class OmniAutomationReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent?) {
        if (intent?.action != ACTION_AUTOMATION) return
        val expectedToken = readAutomationToken(context.noBackupFilesDir) ?: return
        val providedToken = intent.getStringExtra(EXTRA_TOKEN).orEmpty()
        if (!constantTimeEquals(expectedToken, providedToken)) return

        val command = intent.getStringExtra(EXTRA_COMMAND)?.lowercase().orEmpty()
        val app = context.applicationContext as? ChainDeskApplication ?: return
        when (command) {
            "stop", "disconnect" -> {
                app.model.sessions.submit(SessionIntent.Disconnect)
                context.startService(Intent(context, ChainVpnService::class.java).setAction(ChainVpnService.ACTION_STOP))
            }
            "start", "connect" -> {
                if (VpnService.prepare(context) != null) return
                val front = app.model.candidates().firstOrNull() ?: return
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
    }

    companion object {
        const val ACTION_AUTOMATION = "dev.omniproxy.android.ACTION_AUTOMATION_CONTROL"
        const val EXTRA_TOKEN = "token"
        const val EXTRA_COMMAND = "command"
        private const val TOKEN_FILE = "automation-token.txt"

        fun getOrCreateAutomationToken(noBackupDir: File): String {
            readAutomationToken(noBackupDir)?.let { return it }
            val bytes = ByteArray(16).also { SecureRandom().nextBytes(it) }
            val token = bytes.joinToString("") { "%02x".format(it) }
            val file = File(noBackupDir, TOKEN_FILE)
            file.writeText(token, Charsets.UTF_8)
            file.setReadable(false, false)
            file.setReadable(true, true)
            return token
        }

        fun readAutomationToken(noBackupDir: File): String? {
            val file = File(noBackupDir, TOKEN_FILE)
            if (!file.isFile) return null
            return runCatching { file.readText(Charsets.UTF_8).trim() }.getOrNull()?.takeIf { it.length >= 32 }
        }

        internal fun constantTimeEquals(a: String, b: String): Boolean =
            MessageDigest.isEqual(a.toByteArray(Charsets.UTF_8), b.toByteArray(Charsets.UTF_8))
    }
}
