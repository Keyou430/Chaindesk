package dev.chaindesk.android.vpn

import android.os.ParcelFileDescriptor
import java.io.File

/**
 * Dual-TUN Stack Adapter porting v2rayNG's `TProxyService.kt` (`hev-socks5-tunnel`)
 * alongside OmniProxy's default `sing-tun/gVisor` engine.
 */
object TunStackController {
    const val STACK_SING_TUN = "sing_tun"
    const val STACK_HEV_TUNNEL = "hev_socks5_tunnel"

    @Volatile
    private var hevLibraryLoaded: Boolean? = null

    @Volatile
    private var activeDupFd: ParcelFileDescriptor? = null

    @Volatile
    private var activeConfigFile: File? = null

    fun isHevLibraryAvailable(): Boolean {
        if (android.os.Build.VERSION.SDK_INT > 0 && android.os.Build.VERSION.SDK_INT < android.os.Build.VERSION_CODES.Q) {
            return false
        }
        hevLibraryLoaded?.let { return it }
        val loaded = try {
            Class.forName("hev.htproxy.TProxyService")
            true
        } catch (_: Throwable) {
            try {
                System.loadLibrary("hev-socks5-tunnel")
                true
            } catch (_: UnsatisfiedLinkError) {
                false
            }
        }
        hevLibraryLoaded = loaded
        return loaded
    }

    @Synchronized
    fun startHevTunnel(
        noBackupDir: File,
        vpnPfd: ParcelFileDescriptor,
        socksPort: Int,
        socksUsername: String?,
        socksPassword: String?,
        mtu: Int = 1500,
    ): Boolean {
        stopHevTunnel()
        if (!isHevLibraryAvailable()) return false
        val yaml = buildHevTunnelYaml(
            mtu = mtu,
            socksPort = socksPort,
            socksUsername = socksUsername,
            socksPassword = socksPassword,
        )
        val cfgFile = writePrivateHevConfig(noBackupDir, yaml)
        val dup = ParcelFileDescriptor.dup(vpnPfd.fileDescriptor)
        return try {
            val clazz = Class.forName("hev.htproxy.TProxyService")
            val startMethod = clazz.getMethod("TProxyStartService", String::class.java, Int::class.javaPrimitiveType)
            val started = startMethod.invoke(null, cfgFile.absolutePath, dup.fd) as? Boolean ?: false
            if (started) {
                activeDupFd = dup
                activeConfigFile = cfgFile
                true
            } else {
                runCatching { dup.close() }
                runCatching { cfgFile.delete() }
                false
            }
        } catch (_: Throwable) {
            runCatching { dup.close() }
            runCatching { cfgFile.delete() }
            false
        }
    }

    @Synchronized
    fun stopHevTunnel() {
        try {
            if (hevLibraryLoaded == true) {
                val clazz = Class.forName("hev.htproxy.TProxyService")
                val isRunning = clazz.getMethod("TProxyIsRunning").invoke(null) as? Boolean ?: false
                if (isRunning) {
                    clazz.getMethod("TProxyStopService").invoke(null)
                }
            }
        } catch (_: Throwable) {
        } finally {
            activeDupFd?.let { runCatching { it.close() } }
            activeDupFd = null
            activeConfigFile?.let { file ->
                runCatching {
                    if (file.exists()) {
                        file.writeBytes(ByteArray(file.length().coerceAtMost(4096).toInt()))
                        file.delete()
                    }
                }
            }
            activeConfigFile = null
        }
    }

    fun getHevStats(): LongArray? {
        return try {
            if (!isHevLibraryAvailable()) return null
            val clazz = Class.forName("hev.htproxy.TProxyService")
            clazz.getMethod("TProxyGetStats").invoke(null) as? LongArray
        } catch (_: Throwable) {
            null
        }
    }

    fun buildHevTunnelYaml(
        mtu: Int = 1500,
        ipv4Client: String = "172.29.0.1",
        socksPort: Int,
        socksUsername: String? = null,
        socksPassword: String? = null,
        rwTimeoutSpec: String = "300,60",
    ): String {
        require(socksPort in 1..65535) { "Invalid SOCKS5 port" }
        val parts = rwTimeoutSpec.split(",").map { it.trim() }.filter { it.isNotEmpty() }
        val tcpSec = parts.getOrNull(0)?.toIntOrNull()?.coerceIn(5, 3600) ?: 300
        val udpSec = parts.getOrNull(1)?.toIntOrNull()?.coerceIn(5, 3600) ?: 60

        val escapedUser = socksUsername?.replace("'", "''")
        val escapedPass = socksPassword?.replace("'", "''")

        return buildString {
            appendLine("tunnel:")
            appendLine("  mtu: ${mtu.coerceIn(1280, 9000)}")
            appendLine("  ipv4: $ipv4Client")
            appendLine("socks5:")
            appendLine("  port: $socksPort")
            appendLine("  address: 127.0.0.1")
            appendLine("  udp: 'udp'")
            if (!escapedUser.isNullOrEmpty() && escapedPass != null) {
                appendLine("  username: '$escapedUser'")
                appendLine("  password: '$escapedPass'")
            }
            appendLine("misc:")
            appendLine("  tcp-read-write-timeout: ${tcpSec * 1000}")
            appendLine("  udp-read-write-timeout: ${udpSec * 1000}")
            appendLine("  log-level: warn")
        }
    }

    fun writePrivateHevConfig(noBackupDir: File, yamlContent: String): File {
        val target = File(noBackupDir, "hev-socks5-tunnel.yaml")
        target.writeText(yamlContent, Charsets.UTF_8)
        target.setReadable(false, false)
        target.setReadable(true, true)
        target.setWritable(false, false)
        target.setWritable(true, true)
        return target
    }
}
