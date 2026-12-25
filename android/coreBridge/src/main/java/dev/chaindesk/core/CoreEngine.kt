package dev.chaindesk.core

import org.json.JSONArray
import org.json.JSONObject

class CoreFailure(val code: String) : Exception(code)

object CoreEngine {
    fun importSubscription(source: ByteArray): JSONObject = result { NativeBridge.importSubscription(source) }
    fun importRemote(url: String, flattenProviders: Boolean = true): JSONObject = result {
        val req = JSONObject().put("url", url).put("flattenProviders", flattenProviders)
        NativeBridge.importRemote(req.toString().toByteArray(Charsets.UTF_8))
    }
    fun batchPing(
        nodes: JSONArray,
        targetUrl: String = "https://cp.cloudflare.com/generate_204",
        timeoutMs: Int = 4_000,
        concurrency: Int = 10,
        resolvedHosts: JSONObject = JSONObject(),
        allowInsecureTls: Boolean = false,
    ): JSONObject = result {
        val req = JSONObject()
            .put("nodes", nodes)
            .put("resolvedHosts", resolvedHosts)
            .put("targetUrl", targetUrl)
            .put("concurrency", concurrency)
            .put("timeoutMs", timeoutMs)
            .put("allowInsecureTls", allowInsecureTls)
        NativeBridge.batchPing(req.toString().toByteArray(Charsets.UTF_8))
    }
    fun encodeQrPngBase64(text: String, modulePixels: Int = 6): String = result {
        val req = JSONObject().put("text", text).put("modulePixels", modulePixels)
        NativeBridge.encodeQr(req.toString().toByteArray(Charsets.UTF_8))
    }.getString("pngBase64")
    fun decodeQrImage(imageBytes: ByteArray): String = result {
        NativeBridge.decodeQr(imageBytes)
    }.getString("text")
    fun exportUri(node: JSONObject): String = result {
        NativeBridge.exportUri(node.toString().toByteArray(Charsets.UTF_8))
    }.getString("uri")

    fun compile(input: JSONObject): JSONObject = result { NativeBridge.compileChain(input.toString().toByteArray(Charsets.UTF_8)) }
    fun compileOmni(input: JSONObject): JSONObject = result { NativeBridge.compileOmni(input.toString().toByteArray(Charsets.UTF_8)) }
    fun startOmni(payload: ByteArray, tunFd: Int, networkHandle: Long, callbacks: PlatformCallbacks): JSONObject =
        result { NativeBridge.startOmni(payload, tunFd, networkHandle, callbacks) }

    fun ruleManifest(): JSONObject = result { NativeBridge.ruleManifest() }
    fun setRulesDirectory(path: String): JSONObject = result {
        NativeBridge.setRulesDirectory(JSONObject().put("path", path).toString().toByteArray(Charsets.UTF_8))
    }
    fun updateSignedRules(
        manifestUrl: String,
        geoipUrl: String,
        geositeUrl: String,
        publicKey: String,
        targetDir: String,
        signatureUrl: String = "",
    ): JSONObject = result {
        val req = JSONObject()
            .put("manifestUrl", manifestUrl)
            .put("signatureUrl", signatureUrl)
            .put("geoipUrl", geoipUrl)
            .put("geositeUrl", geositeUrl)
            .put("publicKey", publicKey)
            .put("targetDir", targetDir)
        NativeBridge.updateSignedRules(req.toString().toByteArray(Charsets.UTF_8))
    }
    fun trimMemory() {
        runCatching { NativeBridge.trimMemory() }
    }
    fun resetConnections() {
        runCatching { NativeBridge.resetConnections() }
    }

    fun probe(id: Long, path: String, expectedIpv4: String, budgetMillis: Long): JSONObject = result {
        val input = JSONObject().put("path", path).put("expectedIpv4", expectedIpv4).put("budgetMillis", budgetMillis.coerceIn(1, 30_000))
        NativeBridge.probe(id, input.toString().toByteArray(Charsets.UTF_8))
    }

    fun probeUnlock(socksAddr: String, timeoutMillis: Int = 12_000): JSONObject = result {
        val input = JSONObject().put("socksAddr", socksAddr).put("timeoutMs", timeoutMillis.coerceIn(1000, 25_000))
        NativeBridge.probeUnlock(input.toString().toByteArray(Charsets.UTF_8))
    }

    fun sealSync(payload: JSONObject, passphrase: String): String = result {
        val req = JSONObject().put("payload", payload).put("passphrase", passphrase)
        NativeBridge.sealSync(req.toString().toByteArray(Charsets.UTF_8))
    }.getString("bundle")

    fun openSync(bundle: String, passphrase: String): JSONObject = result {
        val req = JSONObject().put("bundle", bundle).put("passphrase", passphrase)
        NativeBridge.openSync(req.toString().toByteArray(Charsets.UTF_8))
    }

    fun setPerAppPolicy(mode: String, uids: List<Int>): JSONObject = result {
        val arr = JSONArray().apply { uids.forEach { put(it) } }
        val req = JSONObject().put("mode", mode).put("uids", arr)
        NativeBridge.setPerAppPolicy(req.toString().toByteArray(Charsets.UTF_8))
    }

    private fun result(operation: () -> ByteArray): JSONObject {
        val decoded = try {
            JSONObject(operation().toString(Charsets.UTF_8))
        } catch (_: LinkageError) {
            throw CoreFailure("CORE_LOAD_FAILED")
        } catch (_: Exception) {
            throw CoreFailure("CORE_RESPONSE_INVALID")
        }
        if (decoded.has("errorCode")) throw CoreFailure(decoded.getString("errorCode"))
        return decoded
    }
}
