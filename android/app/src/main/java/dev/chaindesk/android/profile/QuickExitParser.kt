package dev.chaindesk.android.profile

import java.net.URI
import java.net.URLDecoder

data class QuickExit(
    val label: String,
    val host: String,
    val port: Int,
    val username: String,
    val password: String,
)

/**
 * Parses common static residential / SOCKS5 exit strings in one paste:
 *  1) socks5://user:pass@154.12.34.56:10800#美国原生ISP
 *  2) user:pass@154.12.34.56:10800
 *  3) 154.12.34.56:10800:user:pass
 *  4) 154.12.34.56:10800
 */
object QuickExitParser {
    private val schemeRegex = Regex("^(socks5h?|https?)://", RegexOption.IGNORE_CASE)

    fun parse(raw: String): QuickExit? {
        val trimmed = raw.trim()
        if (trimmed.isEmpty()) return null

        // Format 1: URL scheme
        if (schemeRegex.containsMatchIn(trimmed)) {
            val uri = runCatching { URI(trimmed) }.getOrNull() ?: return null
            val host = uri.host?.trim().orEmpty()
            val port = if (uri.port == -1) 1080 else uri.port
            if (!isValidHostPort(host, port)) return null
            val (user, pass) = parseUserInfo(uri.rawUserInfo)
            val label = uri.rawFragment
                ?.let { runCatching { URLDecoder.decode(it, "UTF-8") }.getOrNull() }
                ?.trim()
                ?.takeIf { it.isNotEmpty() }
                ?: "$host:$port"
            return QuickExit(label, host, port, user, pass)
        }

        // Format 2: user:pass@host:port (fall through if '@' actually belongs to password in host:port:user:p@ss)
        if ('@' in trimmed) {
            val uri = runCatching { URI("socks5://$trimmed") }.getOrNull()
            if (uri != null) {
                val host = uri.host?.trim().orEmpty()
                val port = if (uri.port == -1) 1080 else uri.port
                if (isValidHostPort(host, port)) {
                    val (user, pass) = parseUserInfo(uri.rawUserInfo)
                    return QuickExit("$host:$port", host, port, user, pass)
                }
            }
        }

        // Format 3 & 4: host:port:user:pass OR host:port
        val parts = trimmed.split(':')
        if (parts.size >= 2) {
            val host = parts[0].trim()
            val port = parts[1].trim().toIntOrNull() ?: return null
            if (!isValidHostPort(host, port)) return null
            val username = if (parts.size >= 3) parts[2] else ""
            val password = if (parts.size >= 4) parts.drop(3).joinToString(":") else ""
            return QuickExit("$host:$port", host, port, username, password)
        }
        return null
    }

    private fun parseUserInfo(rawUserInfo: String?): Pair<String, String> {
        if (rawUserInfo.isNullOrEmpty()) return "" to ""
        val idx = rawUserInfo.indexOf(':')
        val rawUser = if (idx >= 0) rawUserInfo.substring(0, idx) else rawUserInfo
        val rawPass = if (idx >= 0) rawUserInfo.substring(idx + 1) else ""
        val user = runCatching { URLDecoder.decode(rawUser, "UTF-8") }.getOrDefault(rawUser)
        val pass = runCatching { URLDecoder.decode(rawPass, "UTF-8") }.getOrDefault(rawPass)
        return user to pass
    }

    private fun isValidHostPort(host: String, port: Int): Boolean {
        if (host.isEmpty() || host.length > 253 || port !in 1..65535) return false
        return host.none { it.isWhitespace() || it.isISOControl() || it in ":/@?#[]\\" }
    }
}
