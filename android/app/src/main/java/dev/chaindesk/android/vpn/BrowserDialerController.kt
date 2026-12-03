package dev.chaindesk.android.vpn

import android.net.Network
import java.io.BufferedInputStream
import java.io.BufferedOutputStream
import java.io.ByteArrayOutputStream
import java.io.Closeable
import java.io.EOFException
import java.io.InputStream
import java.io.OutputStream
import java.net.HttpURLConnection
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.ServerSocket
import java.net.Socket
import java.net.URI
import java.security.MessageDigest
import java.security.SecureRandom
import java.util.Base64
import java.util.Collections
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicBoolean
import javax.net.SocketFactory
import javax.net.ssl.HttpsURLConnection
import javax.net.ssl.SSLContext
import javax.net.ssl.SSLSocket
import javax.net.ssl.SSLSocketFactory

/**
 * Native Conscrypt TLS Fingerprint BrowserDialer ported and hardened from v2rayNG's `DialerNativeService.kt`.
 *
 * Connects to Xray's local `127.0.0.1:<port>` control HTTP/WebSocket endpoint, extracts the control token,
 * maintains an idle RFC 6455 control WebSocket pool, and executes `WS`, streaming `GET`, and unary `POST`
 * packet-up XHTTP dial tasks over Android's native BoringSSL/Conscrypt stack bound to [underlyingNetwork]
 * (or custom [sslFactoryOverride] / [urlConnectionOpener] in JVM unit tests).
 */
class BrowserDialerController(
    private val underlyingNetwork: Network?,
    val sessionGeneration: Long,
    sslFactoryOverride: SSLSocketFactory? = null,
    private val urlConnectionOpener: ((URI) -> HttpURLConnection)? = null,
) : Closeable {
    private val closed = AtomicBoolean(false)
    private val controlOpening = AtomicBoolean(false)
    private val activeSockets = Collections.newSetFromMap(ConcurrentHashMap<Socket, Boolean>())
    private val controlConnections = Collections.newSetFromMap(ConcurrentHashMap<Rfc6455Client, Boolean>())
    private val sslFactory: SSLSocketFactory = sslFactoryOverride ?: BoundConscryptSocketFactory(underlyingNetwork)
    private val executor = Executors.newCachedThreadPool { r ->
        Thread(r, "omni-browser-dialer-$sessionGeneration").apply { isDaemon = true }
    }

    fun openHttpsConnection(targetUri: URI, method: String, headers: Map<String, String>): HttpURLConnection {
        check(!closed.get()) { "BROWSER_DIALER_CLOSED" }
        val scheme = targetUri.scheme?.lowercase()
        require(scheme == "https" || (urlConnectionOpener != null && scheme == "http")) { "BROWSER_DIALER_HTTPS_REQUIRED" }
        val rawConn = urlConnectionOpener?.invoke(targetUri)
            ?: if (underlyingNetwork != null) {
                underlyingNetwork.openConnection(targetUri.toURL()) as HttpURLConnection
            } else {
                targetUri.toURL().openConnection() as HttpURLConnection
            }
        if (rawConn is HttpsURLConnection) {
            rawConn.sslSocketFactory = sslFactory
        }
        rawConn.requestMethod = method
        rawConn.connectTimeout = 8_000
        rawConn.readTimeout = if (method == "GET") 0 else 15_000
        rawConn.instanceFollowRedirects = false
        rawConn.useCaches = false
        rawConn.setRequestProperty("Cache-Control", "no-cache, no-store, must-revalidate")
        for ((k, v) in headers) {
            if (!isBlockedHeader(k)) {
                rawConn.setRequestProperty(k, v)
            }
        }
        return rawConn
    }

    /**
     * Starts the background Xray `browser_dialer` control loop connecting to `127.0.0.1:<port>`.
     */
    fun startControlLoop(dialerAddr: String) {
        if (dialerAddr.isBlank() || closed.get()) return
        executor.execute {
            var wsControlUri: URI? = null
            while (!closed.get()) {
                if (wsControlUri == null) {
                    wsControlUri = resolveControlWsUri(dialerAddr)
                    if (wsControlUri == null) {
                        sleepQuietly(250)
                        continue
                    }
                }
                maintainIdleControlSocket(wsControlUri)
                sleepQuietly(500)
            }
        }
    }

    internal fun resolveControlWsUri(rawAddr: String): URI? {
        val normalized = if (rawAddr.contains("://")) rawAddr.trim() else "http://${rawAddr.trim()}"
        val base = runCatching { URI(normalized) }.getOrNull() ?: return null
        val host = base.host ?: return null
        if (host != "127.0.0.1" && host != "localhost") return null
        val port = if (base.port > 0) base.port else 80
        return runCatching {
            val conn = URI("http", null, host, port, "/", null, null).toURL().openConnection() as HttpURLConnection
            conn.connectTimeout = 1_500
            conn.readTimeout = 1_500
            conn.instanceFollowRedirects = false
            try {
                if (conn.responseCode !in 200..299) return null
                val html = conn.inputStream.bufferedReader(Charsets.UTF_8).use { it.readText() }
                val token = extractControlToken(html) ?: return null
                URI("ws", null, host, port, "/websocket", "token=$token", null)
            } finally {
                conn.disconnect()
            }
        }.getOrNull()
    }

    private fun maintainIdleControlSocket(wsUri: URI) {
        if (closed.get() || !controlOpening.compareAndSet(false, true)) return
        executor.execute {
            var acceptedTask = false
            var client: Rfc6455Client? = null
            try {
                val sock = Socket()
                sock.connect(InetSocketAddress(wsUri.host, wsUri.port), 2_000)
                activeSockets.add(sock)
                val ws = Rfc6455Client.connect(sock, wsUri, emptyList())
                client = ws
                controlConnections.add(ws)

                val firstFrame = ws.readFrame() ?: return@execute
                if (firstFrame.opcode != OPCODE_TEXT) {
                    ws.sendText("fail")
                    ws.close(1002)
                    return@execute
                }
                acceptedTask = true
                controlOpening.set(false)
                maintainIdleControlSocket(wsUri)

                val task = DialerTask.parse(firstFrame.payload.toString(Charsets.UTF_8))
                if (task == null) {
                    ws.sendText("fail")
                    ws.close(1007)
                    return@execute
                }
                dispatchTask(ws, task)
            } catch (_: Throwable) {
                if (!acceptedTask) {
                    controlOpening.set(false)
                }
            } finally {
                if (!acceptedTask) {
                    controlOpening.set(false)
                }
                client?.let {
                    controlConnections.remove(it)
                    runCatching { it.close(1000) }
                }
            }
        }
    }

    private fun dispatchTask(controlWs: Rfc6455Client, task: DialerTask) {
        when {
            task.method.equals("WS", ignoreCase = true) -> handleWsRelayTask(controlWs, task)
            task.method.equals("GET", ignoreCase = true) && task.streamResponse -> handleStreamingGetTask(controlWs, task)
            !task.streamResponse -> handleUnaryTask(controlWs, task)
            else -> {
                controlWs.sendText("fail")
                controlWs.close(1003)
            }
        }
    }

    private fun handleWsRelayTask(controlWs: Rfc6455Client, task: DialerTask) {
        val targetUri = runCatching { URI(task.url) }.getOrNull()
        val scheme = targetUri?.scheme?.lowercase()
        if (targetUri == null || (scheme != "wss" && (urlConnectionOpener == null || scheme != "ws"))) {
            controlWs.sendText("fail")
            controlWs.close(1003)
            return
        }
        val port = if (targetUri.port > 0) targetUri.port else if (scheme == "wss") 443 else 80
        var upstreamWs: Rfc6455Client? = null
        try {
            val sock = if (scheme == "wss") {
                sslFactory.createSocket(targetUri.host, port)
            } else {
                Socket(targetUri.host, port).also { activeSockets.add(it) }
            }
            upstreamWs = Rfc6455Client.connect(sock, targetUri, task.protocols, task.headers)
            controlWs.sendText("ok")
            val up = upstreamWs
            val readerFuture = executor.submit {
                try {
                    while (!closed.get()) {
                        val frame = up.readFrame() ?: break
                        if (frame.opcode == OPCODE_TEXT) {
                            controlWs.sendText(frame.payload.toString(Charsets.UTF_8))
                        } else if (frame.opcode == OPCODE_BINARY) {
                            controlWs.sendBinary(frame.payload)
                        }
                    }
                } catch (_: Throwable) {
                } finally {
                    runCatching { controlWs.close(1000) }
                }
            }
            while (!closed.get()) {
                val frame = controlWs.readFrame() ?: break
                if (frame.opcode == OPCODE_TEXT) {
                    up.sendText(frame.payload.toString(Charsets.UTF_8))
                } else if (frame.opcode == OPCODE_BINARY) {
                    up.sendBinary(frame.payload)
                }
            }
            readerFuture.cancel(true)
        } catch (_: Throwable) {
            runCatching { controlWs.sendText("fail") }
        } finally {
            runCatching { upstreamWs?.close(1000) }
            runCatching { controlWs.close(1000) }
        }
    }

    private fun handleStreamingGetTask(controlWs: Rfc6455Client, task: DialerTask) {
        val targetUri = runCatching { URI(task.url) }.getOrNull() ?: run {
            controlWs.sendText("fail")
            return
        }
        controlWs.sendText("ok")
        var conn: HttpURLConnection? = null
        try {
            val headers = LinkedHashMap(task.headers)
            task.referrer?.let { headers["Referer"] = it }
            conn = openHttpsConnection(targetUri, "GET", headers)
            conn.inputStream.use { stream ->
                val buf = ByteArray(8192)
                while (!closed.get()) {
                    val read = stream.read(buf)
                    if (read < 0) break
                    if (read > 0) {
                        controlWs.sendBinary(buf.copyOf(read))
                    }
                }
            }
        } catch (_: Throwable) {
            runCatching { controlWs.sendText("fail") }
        } finally {
            conn?.disconnect()
            runCatching { controlWs.close(1000) }
        }
    }

    private fun handleUnaryTask(controlWs: Rfc6455Client, task: DialerTask) {
        val targetUri = runCatching { URI(task.url) }.getOrNull() ?: run {
            controlWs.sendText("fail")
            return
        }
        controlWs.sendText("ok")
        controlWs.setSoTimeout(15_000)
        val payloadFrame = runCatching { controlWs.readFrame() }.getOrNull()
        val bodyBytes = payloadFrame?.payload
        var conn: HttpURLConnection? = null
        try {
            val headers = LinkedHashMap(task.headers)
            task.referrer?.let { headers["Referer"] = it }
            val method = task.method.uppercase()
            conn = openHttpsConnection(targetUri, method, headers)
            if (method != "GET" && method != "HEAD") {
                conn.doOutput = true
                val toSend = bodyBytes ?: ByteArray(0)
                conn.setFixedLengthStreamingMode(toSend.size)
                conn.outputStream.use { it.write(toSend) }
            }
            val code = conn.responseCode
            runCatching { conn.inputStream?.close() }
            controlWs.sendText(if (code in 200..299) "ok" else "fail")
        } catch (_: Throwable) {
            runCatching { controlWs.sendText("fail") }
        } finally {
            conn?.disconnect()
            runCatching { controlWs.close(1000) }
        }
    }

    override fun close() {
        if (!closed.compareAndSet(false, true)) return
        for (ws in controlConnections) {
            runCatching { ws.close(1000) }
        }
        controlConnections.clear()
        for (sock in activeSockets) {
            runCatching { sock.close() }
        }
        activeSockets.clear()
        executor.shutdownNow()
    }

    private inner class BoundConscryptSocketFactory(
        private val network: Network?,
    ) : SSLSocketFactory() {
        private val delegate: SSLSocketFactory = SSLContext.getDefault().socketFactory
        private val rawFactory: SocketFactory get() = network?.socketFactory ?: SocketFactory.getDefault()

        override fun getDefaultCipherSuites(): Array<String> = delegate.defaultCipherSuites
        override fun getSupportedCipherSuites(): Array<String> = delegate.supportedCipherSuites

        override fun createSocket(s: Socket?, host: String?, port: Int, autoClose: Boolean): Socket =
            track(delegate.createSocket(s, host, port, autoClose))

        override fun createSocket(host: String?, port: Int): Socket {
            val raw = rawFactory.createSocket(host, port)
            return track(delegate.createSocket(raw, host, port, true))
        }

        override fun createSocket(host: String?, port: Int, localHost: InetAddress?, localPort: Int): Socket {
            val raw = rawFactory.createSocket(host, port, localHost, localPort)
            return track(delegate.createSocket(raw, host, port, true))
        }

        override fun createSocket(host: InetAddress?, port: Int): Socket {
            val raw = rawFactory.createSocket(host, port)
            return track(delegate.createSocket(raw, host?.hostAddress, port, true))
        }

        override fun createSocket(address: InetAddress?, port: Int, localAddress: InetAddress?, localPort: Int): Socket {
            val raw = rawFactory.createSocket(address, port, localAddress, localPort)
            return track(delegate.createSocket(raw, address?.hostAddress, port, true))
        }

        private fun track(socket: Socket): Socket {
            if (closed.get()) {
                runCatching { socket.close() }
                throw IllegalStateException("BROWSER_DIALER_CLOSED")
            }
            if (socket is SSLSocket) {
                socket.enabledProtocols = socket.supportedProtocols.filter {
                    it == "TLSv1.3" || it == "TLSv1.2"
                }.toTypedArray()
            }
            activeSockets.add(socket)
            return socket
        }
    }

    internal data class DialerTask(
        val method: String,
        val url: String,
        val streamResponse: Boolean,
        val headers: Map<String, String>,
        val protocols: List<String>,
        val referrer: String?,
    ) {
        companion object {
            @Suppress("UNCHECKED_CAST")
            fun parse(jsonText: String): DialerTask? = runCatching {
                val root = MiniJsonParser(jsonText).parseValue() as? Map<String, Any?> ?: return null
                val method = (root["method"] as? String)?.trim().orEmpty()
                val url = (root["url"] as? String)?.trim().orEmpty()
                if (method.isEmpty() || url.isEmpty()) return null
                val stream = (root["streamResponse"] as? Boolean) ?: false
                val extra = root["extra"] as? Map<String, Any?>
                val hdrs = LinkedHashMap<String, String>()
                (extra?.get("headers") as? Map<String, Any?>)?.forEach { (k, v) ->
                    if (!isBlockedHeader(k) && v != null) hdrs[k] = v.toString()
                }
                val protos = ArrayList<String>()
                when (val rawProto = extra?.get("protocol")) {
                    is String -> if (rawProto.isNotBlank()) protos.add(rawProto)
                    is List<*> -> rawProto.forEach { item ->
                        val p = item?.toString().orEmpty()
                        if (p.isNotBlank()) protos.add(p)
                    }
                }
                val ref = (extra?.get("referrer") as? String)?.takeIf { it.isNotBlank() }
                DialerTask(method, url, stream, hdrs, protos, ref)
            }.getOrNull()
        }
    }

    private class MiniJsonParser(private val src: String) {
        private var pos = 0

        fun parseValue(): Any? {
            skipWs()
            if (pos >= src.length) throw IllegalArgumentException("Unexpected EOF")
            return when (src[pos]) {
                '{' -> parseObject()
                '[' -> parseArray()
                '"' -> parseString()
                't' -> { expect("true"); true }
                'f' -> { expect("false"); false }
                'n' -> { expect("null"); null }
                else -> parseNumber()
            }
        }

        private fun parseObject(): Map<String, Any?> {
            pos++ // '{'
            val map = LinkedHashMap<String, Any?>()
            skipWs()
            if (pos < src.length && src[pos] == '}') { pos++; return map }
            while (true) {
                skipWs()
                val key = parseString()
                skipWs()
                if (pos >= src.length || src[pos] != ':') throw IllegalArgumentException("Expected ':'")
                pos++
                map[key] = parseValue()
                skipWs()
                if (pos >= src.length) throw IllegalArgumentException("Unterminated object")
                when (src[pos]) {
                    ',' -> pos++
                    '}' -> { pos++; return map }
                    else -> throw IllegalArgumentException("Unexpected char in object")
                }
            }
        }

        private fun parseArray(): List<Any?> {
            pos++ // '['
            val list = ArrayList<Any?>()
            skipWs()
            if (pos < src.length && src[pos] == ']') { pos++; return list }
            while (true) {
                list.add(parseValue())
                skipWs()
                if (pos >= src.length) throw IllegalArgumentException("Unterminated array")
                when (src[pos]) {
                    ',' -> pos++
                    ']' -> { pos++; return list }
                    else -> throw IllegalArgumentException("Unexpected char in array")
                }
            }
        }

        private fun parseString(): String {
            if (pos >= src.length || src[pos] != '"') throw IllegalArgumentException("Expected '\"'")
            pos++
            val sb = StringBuilder()
            while (pos < src.length) {
                val c = src[pos++]
                if (c == '"') return sb.toString()
                if (c == '\\') {
                    if (pos >= src.length) throw IllegalArgumentException("Invalid escape")
                    when (val esc = src[pos++]) {
                        '"', '\\', '/' -> sb.append(esc)
                        'b' -> sb.append('\b')
                        'f' -> sb.append('\u000C')
                        'n' -> sb.append('\n')
                        'r' -> sb.append('\r')
                        't' -> sb.append('\t')
                        'u' -> {
                            val hex = src.substring(pos, pos + 4)
                            pos += 4
                            sb.append(hex.toInt(16).toChar())
                        }
                        else -> throw IllegalArgumentException("Unknown escape")
                    }
                } else {
                    sb.append(c)
                }
            }
            throw IllegalArgumentException("Unterminated string")
        }

        private fun parseNumber(): Number {
            val start = pos
            while (pos < src.length && src[pos] in "0123456789+-eE.") pos++
            val raw = src.substring(start, pos)
            return raw.toLongOrNull() ?: raw.toDouble()
        }

        private fun expect(lit: String) {
            if (!src.startsWith(lit, pos)) throw IllegalArgumentException("Expected $lit")
            pos += lit.length
        }

        private fun skipWs() {
            while (pos < src.length && src[pos].isWhitespace()) pos++
        }
    }

    internal class WsFrame(val opcode: Int, val payload: ByteArray)

    internal class Rfc6455Client private constructor(
        private val socket: Socket,
        private val input: InputStream,
        private val output: OutputStream,
    ) : Closeable {
        private val writeLock = Any()
        private val rng = SecureRandom()

        fun setSoTimeout(ms: Int) {
            socket.soTimeout = ms
        }

        fun sendText(text: String) = sendFrame(OPCODE_TEXT, text.toByteArray(Charsets.UTF_8))
        fun sendBinary(bytes: ByteArray) = sendFrame(OPCODE_BINARY, bytes)

        private fun sendFrame(opcode: Int, payload: ByteArray) {
            val mask = ByteArray(4).also { rng.nextBytes(it) }
            val header = ByteArrayOutputStream(14)
            header.write(0x80 or (opcode and 0x0F))
            when {
                payload.size <= 125 -> header.write(0x80 or payload.size)
                payload.size <= 65535 -> {
                    header.write(0x80 or 126)
                    header.write((payload.size ushr 8) and 0xFF)
                    header.write(payload.size and 0xFF)
                }
                else -> {
                    header.write(0x80 or 127)
                    val len = payload.size.toLong()
                    for (shift in 56 downTo 0 step 8) {
                        header.write(((len ushr shift) and 0xFF).toInt())
                    }
                }
            }
            header.write(mask)
            val masked = ByteArray(payload.size)
            for (i in payload.indices) {
                masked[i] = (payload[i].toInt() xor mask[i % 4].toInt()).toByte()
            }
            synchronized(writeLock) {
                output.write(header.toByteArray())
                output.write(masked)
                output.flush()
            }
        }

        fun readFrame(): WsFrame? {
            var messageOpcode = -1
            val messageBuffer = ByteArrayOutputStream()
            while (true) {
                val b0 = input.read()
                if (b0 < 0) return null
                val b1 = input.read()
                if (b1 < 0) return null
                val fin = (b0 and 0x80) != 0
                val opcode = b0 and 0x0F
                val masked = (b1 and 0x80) != 0
                var length = (b1 and 0x7F).toLong()
                if (length == 126L) {
                    length = ((readByteExact() shl 8) or readByteExact()).toLong()
                } else if (length == 127L) {
                    length = 0L
                    repeat(8) { length = (length shl 8) or readByteExact().toLong() }
                }
                if (length < 0L || length > 8 * 1024 * 1024L) throw IllegalStateException("WS_FRAME_TOO_LARGE")
                val maskKey = if (masked) ByteArray(4).also { readFully(it) } else null
                val chunk = ByteArray(length.toInt())
                readFully(chunk)
                if (maskKey != null) {
                    for (i in chunk.indices) {
                        chunk[i] = (chunk[i].toInt() xor maskKey[i % 4].toInt()).toByte()
                    }
                }
                when (opcode) {
                    OPCODE_CLOSE -> return null
                    OPCODE_PING -> sendFrame(OPCODE_PONG, chunk)
                    OPCODE_PONG -> continue
                    OPCODE_CONTINUATION -> {
                        messageBuffer.write(chunk)
                        if (fin && messageOpcode >= 0) {
                            return WsFrame(messageOpcode, messageBuffer.toByteArray())
                        }
                    }
                    else -> {
                        if (fin) return WsFrame(opcode, chunk)
                        messageOpcode = opcode
                        messageBuffer.reset()
                        messageBuffer.write(chunk)
                    }
                }
            }
        }

        fun close(code: Int) {
            runCatching {
                val payload = byteArrayOf(((code ushr 8) and 0xFF).toByte(), (code and 0xFF).toByte())
                sendFrame(OPCODE_CLOSE, payload)
            }
            runCatching { socket.close() }
        }

        override fun close() = close(1000)

        private fun readByteExact(): Int {
            val b = input.read()
            if (b < 0) throw EOFException()
            return b
        }

        private fun readFully(buf: ByteArray) {
            var off = 0
            while (off < buf.size) {
                val n = input.read(buf, off, buf.size - off)
                if (n < 0) throw EOFException()
                off += n
            }
        }

        companion object {
            fun connect(
                socket: Socket,
                uri: URI,
                protocols: List<String>,
                extraHeaders: Map<String, String> = emptyMap(),
            ): Rfc6455Client {
                val input = BufferedInputStream(socket.getInputStream())
                val output = BufferedOutputStream(socket.getOutputStream())
                val nonce = ByteArray(16).also { SecureRandom().nextBytes(it) }
                val secKey = Base64.getEncoder().encodeToString(nonce)
                val pathAndQuery = buildString {
                    append(uri.rawPath?.takeIf { it.isNotEmpty() } ?: "/")
                    if (!uri.rawQuery.isNullOrEmpty()) {
                        append('?').append(uri.rawQuery)
                    }
                }
                val hostHeader = if (uri.port > 0 && uri.port != 80 && uri.port != 443) "${uri.host}:${uri.port}" else uri.host
                val req = buildString {
                    append("GET $pathAndQuery HTTP/1.1\r\n")
                    append("Host: $hostHeader\r\n")
                    append("Upgrade: websocket\r\n")
                    append("Connection: Upgrade\r\n")
                    append("Sec-WebSocket-Key: $secKey\r\n")
                    append("Sec-WebSocket-Version: 13\r\n")
                    if (protocols.isNotEmpty()) {
                        append("Sec-WebSocket-Protocol: ${protocols.joinToString(",")}\r\n")
                    }
                    for ((k, v) in extraHeaders) {
                        if (!isBlockedHeader(k) && !k.contains('\r') && !k.contains('\n') && !v.contains('\r') && !v.contains('\n')) {
                            append("$k: $v\r\n")
                        }
                    }
                    append("\r\n")
                }
                output.write(req.toByteArray(Charsets.US_ASCII))
                output.flush()

                val statusLine = readAsciiLine(input)
                if (!statusLine.startsWith("HTTP/1.1 101")) {
                    throw IllegalStateException("WS_UPGRADE_FAILED: $statusLine")
                }
                var acceptHeader: String? = null
                while (true) {
                    val line = readAsciiLine(input)
                    if (line.isEmpty()) break
                    val idx = line.indexOf(':')
                    if (idx > 0 && line.substring(0, idx).trim().equals("Sec-WebSocket-Accept", ignoreCase = true)) {
                        acceptHeader = line.substring(idx + 1).trim()
                    }
                }
                val expectedAccept = Base64.getEncoder().encodeToString(
                    MessageDigest.getInstance("SHA-1")
                        .digest((secKey + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11").toByteArray(Charsets.US_ASCII)),
                )
                if (acceptHeader != expectedAccept) {
                    throw IllegalStateException("WS_ACCEPT_MISMATCH")
                }
                return Rfc6455Client(socket, input, output)
            }

            private fun readAsciiLine(input: InputStream): String {
                val out = ByteArrayOutputStream(128)
                while (true) {
                    val b = input.read()
                    if (b < 0) throw EOFException()
                    if (b == '\n'.code) break
                    if (b != '\r'.code) out.write(b)
                    if (out.size() > 8192) throw IllegalStateException("HTTP_HEADER_TOO_LARGE")
                }
                return out.toString(Charsets.US_ASCII.name())
            }
        }
    }

    companion object {
        private const val OPCODE_CONTINUATION = 0x0
        private const val OPCODE_TEXT = 0x1
        private const val OPCODE_BINARY = 0x2
        private const val OPCODE_CLOSE = 0x8
        private const val OPCODE_PING = 0x9
        private const val OPCODE_PONG = 0xA

        private val TOKEN_REGEX = Regex("""/websocket\?token=([^"'\s&<>]+)""")

        private val BLOCKED_HEADERS = setOf(
            "host", "content-length", "transfer-encoding", "content-encoding",
            "connection", "upgrade", "sec-websocket-key", "sec-websocket-version",
            "sec-websocket-protocol", "cookie", "set-cookie", "origin", "user-agent",
        )

        val ALLOWED_METHODS = setOf(
            HttpURLConnection.HTTP_OK,
            HttpURLConnection.HTTP_NO_CONTENT,
        )

        fun allocateLoopbackEndpoint(): String {
            ServerSocket(0, 1, InetAddress.getByName("127.0.0.1")).use { ss ->
                return "127.0.0.1:${ss.localPort}"
            }
        }

        fun extractControlToken(html: String): String? =
            TOKEN_REGEX.find(html)?.groupValues?.getOrNull(1)?.takeIf { it.isNotBlank() }

        private fun isBlockedHeader(name: String): Boolean = name.lowercase() in BLOCKED_HEADERS

        private fun sleepQuietly(ms: Long) {
            try {
                Thread.sleep(ms)
            } catch (_: InterruptedException) {
                Thread.currentThread().interrupt()
            }
        }
    }
}
