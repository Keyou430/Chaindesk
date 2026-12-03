package dev.chaindesk.android.profile

import java.net.URI
import java.net.URLDecoder

sealed interface DeepLinkAction {
    data class ImportRemoteSubscription(val httpsUrl: String, val name: String?) : DeepLinkAction
    data class ImportRawShareUri(val rawUri: String) : DeepLinkAction
}

object DeepLinkParser {
    private val subscriptionSchemes = setOf("omniproxy", "clash", "clash-verge", "v2rayng")
    private val directNodeSchemes = setOf(
        "vless", "vmess", "ss", "ssr", "trojan",
        "hy2", "hysteria2", "hysteria", "tuic", "anytls", "wireguard", "masque",
    )

    fun parse(raw: String?): DeepLinkAction? {
        val text = raw?.trim()?.takeIf { it.isNotEmpty() && it.length <= 16384 } ?: return null
        val colonIdx = text.indexOf(':')
        if (colonIdx <= 0) return null
        val scheme = text.substring(0, colonIdx).lowercase()

        if (scheme == "https") {
            return DeepLinkAction.ImportRemoteSubscription(text, null)
        }
        if (scheme in directNodeSchemes && text.startsWith("$scheme://", ignoreCase = true)) {
            return DeepLinkAction.ImportRawShareUri(text)
        }
        if (scheme !in subscriptionSchemes) return null

        val uri = runCatching { URI(text) }.getOrNull() ?: return null
        val rawQuery = uri.rawQuery ?: return null
        var targetUrl: String? = null
        var title: String? = null

        for (pair in rawQuery.split('&')) {
            val eq = pair.indexOf('=')
            if (eq <= 0) continue
            val k = pair.substring(0, eq).lowercase()
            val v = decodeUpToTwice(pair.substring(eq + 1))
            when (k) {
                "url", "config" -> if (targetUrl == null) targetUrl = v.trim()
                "name", "remarks" -> if (title == null && v.isNotBlank()) title = v.trim()
            }
        }
        val validHttps = targetUrl?.takeIf { it.startsWith("https://", ignoreCase = true) } ?: return null
        return DeepLinkAction.ImportRemoteSubscription(validHttps, title)
    }

    private fun decodeUpToTwice(value: String): String {
        var current = value
        repeat(2) {
            if (current.startsWith("https://", ignoreCase = true)) return current
            val next = runCatching { URLDecoder.decode(current, "UTF-8") }.getOrDefault(current)
            if (next == current) return current
            current = next
        }
        return current
    }
}
