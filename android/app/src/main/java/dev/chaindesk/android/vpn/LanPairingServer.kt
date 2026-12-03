package dev.chaindesk.android.vpn

import java.io.BufferedInputStream
import java.io.BufferedOutputStream
import java.io.ByteArrayOutputStream
import java.io.Closeable
import java.net.Inet4Address
import java.net.InetSocketAddress
import java.net.NetworkInterface
import java.net.ServerSocket
import java.security.SecureRandom
import java.util.concurrent.atomic.AtomicBoolean

/**
 * Ephemeral One-Time LAN Pairing Receiver for Android TV (`TvMainScreen`).
 * Accepts a single `OMNISYNC1` Argon2id+AES-256-GCM encrypted bundle authenticated by a one-time
 * pairing header (`X-Omni-Pair-Code`) and immediately closes the socket after receipt or timeout.
 */
class LanPairingServer(
    private val onEncryptedBundleReceived: (String) -> Unit,
) : Closeable {
    private val closed = AtomicBoolean(false)
    val pairingCode: String = ByteArray(6).also { SecureRandom().nextBytes(it) }.joinToString("") { "%02x".format(it) }
    private val serverSocket = ServerSocket().apply {
        reuseAddress = true
        bind(InetSocketAddress("0.0.0.0", 0), 2)
        soTimeout = 180_000 // Max 3-minute pairing window
    }
    val port: Int = serverSocket.localPort

    fun pairingEndpointHint(): String {
        val lanIp = discoverLanIpv4() ?: "127.0.0.1"
        return "http://$lanIp:$port/pair?code=$pairingCode"
    }

    fun start() {
        Thread({
            try {
                while (!closed.get()) {
                    val client = runCatching { serverSocket.accept() }.getOrNull() ?: break
                    client.use { sock ->
                        sock.soTimeout = 8_000
                        val input = BufferedInputStream(sock.getInputStream())
                        val output = BufferedOutputStream(sock.getOutputStream())
                        val reqLine = readLine(input)
                        var contentLen = 0
                        var headerCode = ""
                        while (true) {
                            val h = readLine(input)
                            if (h.isEmpty()) break
                            val idx = h.indexOf(':')
                            if (idx > 0) {
                                val k = h.substring(0, idx).trim().lowercase()
                                val v = h.substring(idx + 1).trim()
                                if (k == "content-length") contentLen = v.toIntOrNull()?.coerceIn(0, 4 * 1024 * 1024) ?: 0
                                if (k == "x-omni-pair-code") headerCode = v
                            }
                        }
                        val queryCode = reqLine.substringAfter("code=", "").substringBefore(' ').substringBefore('&')
                        val validCode = OmniAutomationReceiver.constantTimeEquals(pairingCode, headerCode.ifEmpty { queryCode })
                        if (!reqLine.startsWith("POST /pair") || !validCode || contentLen <= 0) {
                            output.write("HTTP/1.1 403 Forbidden\r\nContent-Length: 0\r\nConnection: close\r\n\r\n".toByteArray())
                            output.flush()
                            return@use
                        }
                        val body = ByteArray(contentLen)
                        var off = 0
                        while (off < contentLen) {
                            val r = input.read(body, off, contentLen - off)
                            if (r < 0) break
                            off += r
                        }
                        val text = body.copyOf(off).toString(Charsets.UTF_8).trim()
                        if (!text.contains("OMNISYNC1")) {
                            output.write("HTTP/1.1 400 Bad Request\r\nContent-Length: 0\r\nConnection: close\r\n\r\n".toByteArray())
                            output.flush()
                            return@use
                        }
                        output.write("HTTP/1.1 200 OK\r\nContent-Length: 2\r\nConnection: close\r\n\r\nok".toByteArray())
                        output.flush()
                        onEncryptedBundleReceived(text)
                        close()
                    }
                }
            } finally {
                close()
            }
        }, "omni-tv-lan-pair").apply { isDaemon = true; start() }
    }

    override fun close() {
        if (!closed.compareAndSet(false, true)) return
        runCatching { serverSocket.close() }
    }

    private fun readLine(input: BufferedInputStream): String {
        val out = ByteArrayOutputStream(128)
        while (true) {
            val b = input.read()
            if (b < 0 || b == '\n'.code) break
            if (b != '\r'.code) out.write(b)
            if (out.size() > 4096) break
        }
        return out.toString(Charsets.US_ASCII.name())
    }

    companion object {
        fun discoverLanIpv4(): String? = runCatching {
            val interfaces = NetworkInterface.getNetworkInterfaces() ?: return null
            for (iface in interfaces) {
                if (!iface.isUp || iface.isLoopback) continue
                for (addr in iface.inetAddresses) {
                    if (addr is Inet4Address && !addr.isLoopbackAddress && addr.isSiteLocalAddress) {
                        return addr.hostAddress
                    }
                }
            }
            null
        }.getOrNull()
    }
}
