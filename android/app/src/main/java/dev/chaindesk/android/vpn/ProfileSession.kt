package dev.chaindesk.android.vpn

import android.net.Network
import android.os.Handler
import android.os.SystemClock
import dev.chaindesk.android.profile.FrontNode
import dev.chaindesk.android.profile.NodeCatalog
import dev.chaindesk.android.profile.ProfileData
import dev.chaindesk.android.profile.ProfileException
import dev.chaindesk.android.session.SessionIntent
import dev.chaindesk.android.session.SessionPhase
import dev.chaindesk.core.CoreEngine
import dev.chaindesk.core.CoreFailure
import dev.chaindesk.core.NativeBridge
import org.json.JSONArray
import org.json.JSONObject
import java.net.Inet4Address
import java.util.concurrent.Executors
import java.util.concurrent.Future
import java.util.concurrent.TimeUnit

class ProfileSession(private val service: ChainVpnService, private val worker: Handler) {
    private val model get() = service.model
    private val controller get() = model.sessions
    private val resolver = Executors.newFixedThreadPool(2) { Thread(it, "chain-bootstrap").apply { isDaemon = true } }
    @Volatile private var pendingResolve: Pair<Long, Future<*>>? = null
    @Volatile private var generation = 0L

    fun cancelPending() {
        pendingResolve?.second?.cancel(true)
        worker.removeCallbacks(healthCheck)
        service.cancelNativeAsync()
    }

    fun close() { cancelPending(); resolver.shutdownNow() }

    fun connect(token: Long, requestedFront: String?) {
        generation = token
        if (!current(token)) return
        worker.removeCallbacks(healthCheck)
        var failure = "PROBE_UNAVAILABLE"
        val deadline = SystemClock.elapsedRealtime() + 30_000
        try {
            val profile = model.state.value.profile
            val candidates = if (requestedFront != null) {
                model.state.value.nodes.filter { it.id == requestedFront && NodeCatalog.selectable(it, profile.excludedFrontIds) }
            } else {
                model.candidates(profile)
            }
            if (candidates.isEmpty()) throw CoreFailure("NO_VALID_FRONT")
            service.stopProductCore()
            val previous = model.lastVerifiedFor(profile)
            val network = service.productNetwork()
            service.captureProductTun(network, profile)
            controller.submit(SessionIntent.Captured(token))
            for (node in candidates.take(3)) {
                if (!current(token)) { service.stopProductCore(); return }
                val budget = deadline - SystemClock.elapsedRealtime() - if (previous != null) 8_000 else 0
                if (budget <= 0) { failure = "PROBE_TIMEOUT"; break }
                try {
                    if (attempt(profile, node, token, minOf(budget, 12_000))) return
                } catch (error: Exception) {
                    failure = code(error)
                    service.stopProductCore()
                    if (!current(token)) return
                }
            }
            if (previous != null && current(token)) {
                val remaining = deadline - SystemClock.elapsedRealtime()
                if (remaining > 0) {
                    try {
                        if (attempt(previous.first, previous.second, token, minOf(remaining, 8_000))) return
                    } catch (_: Exception) { service.stopProductCore(); failure = "RECOVERY_FAILED" }
                }
            }
        } catch (error: Exception) {
            failure = code(error)
        } catch (_: LinkageError) {
            failure = "CORE_LOAD_FAILED"
        }
        service.stopProductCore()
        if (!service.stopping && controller.state.value.generation == token) {
            controller.submit(SessionIntent.Failed(token, failure, service.hasTun))
            service.refreshProfileNotification()
            if (!service.hasTun) service.finishWithoutCapture() else scheduleHealth()
        }
    }

    private fun attempt(profile: ProfileData, node: FrontNode, token: Long, budget: Long): Boolean {
        val deadline = SystemClock.elapsedRealtime() + budget
        controller.submit(SessionIntent.Trying(token, node.id))
        val network = service.productNetwork()

        val omniInput = buildOmniInput(profile, node)
        val compiledPlan = CoreEngine.compileOmni(omniInput)
        val resolvedHosts = JSONObject()

        val nodeDoc = JSONObject(node.document)
        nodeDoc.optString("server").takeIf { it.isNotEmpty() }?.let { host ->
            resolvedHosts.put(host, resolve(network, host, deadline, token))
        }
        if (profile.topologyMode != "single" && profile.exitHost.isNotEmpty()) {
            resolvedHosts.put(profile.exitHost, resolve(network, profile.exitHost, deadline, token))
        }
        val mihomoCfg = compiledPlan.optString("mihomoConfig")
        if (mihomoCfg.isNotEmpty()) {
            val proxies = JSONObject(mihomoCfg).optJSONArray("proxies") ?: JSONArray()
            for (i in 0 until proxies.length()) {
                val pObj = proxies.optJSONObject(i) ?: continue
                if (pObj.optString("name") == "CHAIN_XRAY_BRIDGE_NODE") continue
                pObj.optString("server").takeIf { it.isNotEmpty() && !resolvedHosts.has(it) }?.let { host ->
                    resolvedHosts.put(host, resolve(network, host, deadline, token))
                }
                pObj.optJSONObject("xhttp-opts")?.optJSONObject("download-settings")?.optString("server")
                    ?.takeIf { it.isNotEmpty() && !resolvedHosts.has(it) }?.let { host ->
                        resolvedHosts.put(host, resolve(network, host, deadline, token))
                    }
                pObj.optJSONArray("peers")?.let { peers ->
                    for (pIdx in 0 until peers.length()) {
                        val host = peers.optJSONObject(pIdx)?.optString("server").orEmpty()
                        if (host.isNotEmpty() && !resolvedHosts.has(host)) {
                            resolvedHosts.put(host, resolve(network, host, deadline, token))
                        }
                    }
                }
            }
        }

        if (!current(token)) return false
        service.captureProductTun(network, profile)
        val id = service.startOmniProductCore(omniInput, resolvedHosts, profile, network, token)
        if (!current(token)) { service.stopProductCore(); return false }
        controller.submit(SessionIntent.Started(token, id))
        service.refreshProfileNotification()
        val remaining = deadline - SystemClock.elapsedRealtime()
        if (remaining <= 0) throw CoreFailure("PROBE_TIMEOUT")
        val result = CoreEngine.probe(id, "exit", profile.expectedIpv4, remaining)
        if (!result.optBoolean("healthy")) throw CoreFailure("PROBE_UNAVAILABLE")
        if (!current(token) || service.nativeSessionId != id) return false
        val valid = { SystemClock.elapsedRealtime() < deadline && service.bindingIsCurrent(network, id) }
        if (!model.commitVerified(profile, node, token, id, valid) {
                controller.verifyAndActivate(token, id, result.optString("ipv4").ifEmpty { null }) {
                    valid() && NativeBridge.activate(id)
                }
            }) {
            throw CoreFailure(if (SystemClock.elapsedRealtime() >= deadline) "PROBE_TIMEOUT" else "CORE_SESSION_STALE")
        }
        service.refreshProfileNotification()
        scheduleHealth()
        return true
    }

    private fun buildOmniInput(profile: ProfileData, node: FrontNode): JSONObject {
        val ruleVersion = model.state.value.ruleVersion
        if (profile.preset == "chinaDirect" && ruleVersion.isEmpty()) {
            throw CoreFailure("RULE_RESOURCE_UNAVAILABLE")
        }
        val req = JSONObject()
            .put("topology", if (profile.topologyMode == "single") "single" else "chain")
            .put("hops", JSONArray().put(JSONObject(node.document)))
            .put("preset", profile.preset)
            .put("ruleVersion", ruleVersion)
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
        if (profile.topologyMode != "single") {
            if (profile.exitAuthenticationRequired && (profile.exitUsername.isEmpty() || profile.exitPassword.isEmpty())) {
                throw CoreFailure("CREDENTIALS_REQUIRED")
            }
            req.put(
                "exit",
                JSONObject()
                    .put("host", profile.exitHost)
                    .put("port", profile.exitPort)
                    .put("username", profile.exitUsername)
                    .put("password", profile.exitPassword),
            )
        }
        return req
    }

    private fun resolve(network: Network, host: String, deadline: Long, token: Long): String {
        val future = resolver.submit<String> {
            network.getAllByName(host).filterIsInstance<Inet4Address>().firstOrNull { !it.isAnyLocalAddress && !it.isMulticastAddress }?.hostAddress ?: throw CoreFailure("BOOTSTRAP_REQUIRED")
        }
        pendingResolve = token to future
        return try {
            val remaining = minOf(3_000, deadline - SystemClock.elapsedRealtime())
            if (remaining <= 0) throw CoreFailure("PROBE_TIMEOUT")
            future.get(remaining, TimeUnit.MILLISECONDS)
        } catch (_: Exception) {
            future.cancel(true)
            throw CoreFailure("BOOTSTRAP_FAILED")
        } finally { pendingResolve = null }
    }

    fun networkChanged(previousBinding: Network?) {
        val token = generation
        val nativeId = service.nativeSessionId
        if (controller.state.value.generation != token) return
        controller.submit(SessionIntent.NetworkLost(token, nativeId))
        pendingResolve?.takeIf { it.first == token }?.second?.cancel(true)
        service.cancelNativeAsync(nativeId)
        worker.post {
            if (controller.state.value.generation != token || !service.boundTo(previousBinding) ||
                service.nativeSessionId != 0L && service.nativeSessionId != nativeId) return@post
            worker.removeCallbacks(healthCheck)
            service.stopProductCore()
            if (!service.stopping && controller.state.value.generation == token) {
                controller.submit(SessionIntent.Failed(token, "NETWORK_LOST", service.hasTun))
                service.refreshProfileNotification()
                if (service.hasTun && runCatching { service.productNetwork() }.isSuccess) {
                    val state = controller.state.value
                    val replacement = controller.submit(SessionIntent.Switch(state.frontId))
                    if (replacement.generation != token) connect(replacement.generation, if (model.state.value.profile.automaticFront) null else state.frontId)
                }
            }
        }
    }

    private fun scheduleHealth() {
        worker.removeCallbacks(healthCheck)
        if (!service.stopping && model.state.value.profile.healthMonitoring && service.hasTun && controller.state.value.phase == SessionPhase.Connected) worker.postDelayed(healthCheck, 60_000)
    }

    fun onDeviceWakeFromDoze() {
        worker.post {
            if (service.stopping || !service.hasTun || controller.state.value.phase != SessionPhase.Connected) return@post
            CoreEngine.resetConnections()
            worker.removeCallbacks(healthCheck)
            worker.postDelayed(healthCheck, 400)
        }
    }

    private val healthCheck = object : Runnable {
        override fun run() {
            if (service.stopping || !model.state.value.profile.healthMonitoring) return
            val state = controller.state.value
            if (state.phase != SessionPhase.Connected) return
            try {
                val result = CoreEngine.probe(state.nativeSessionId, "exit", model.state.value.profile.expectedIpv4, 12_000)
                controller.submit(SessionIntent.Observation(state.generation, state.nativeSessionId, result.optString("ipv4").ifEmpty { null }, result.optString("observationCode").ifEmpty { null }))
            } catch (error: Exception) {
                val failure = code(error)
                if (controller.state.value.generation != state.generation || service.stopping) return
                val outcome = controller.submit(SessionIntent.HealthFailed(state.generation, state.nativeSessionId, failure, model.state.value.profile.expectedIpv4.isNotEmpty()))
                if (outcome.generation == state.generation && outcome.phase == SessionPhase.Degraded) {
                    service.stopProductCore()
                    service.refreshProfileNotification()
                    if (failure !in setOf("IP_UNAVAILABLE", "IP_INCONSISTENT", "IP_MISMATCH") && model.state.value.profile.automaticFront) {
                        val replacement = controller.submit(SessionIntent.Switch(state.frontId))
                        if (replacement.generation != state.generation) connect(replacement.generation, null)
                    }
                }
            }
            service.refreshProfileNotification()
            scheduleHealth()
        }
    }

    private fun current(token: Long): Boolean = !service.stopping && controller.state.value.generation == token &&
        controller.state.value.phase in setOf(SessionPhase.Connecting, SessionPhase.Probing)

    private fun code(error: Exception): String = when (error) { is CoreFailure -> error.code; is ProfileException -> error.code; else -> "CONNECTION_FAILED" }
}
