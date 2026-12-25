package dev.chaindesk.android

import android.app.Application
import android.net.Uri
import dev.chaindesk.android.profile.DeepLinkAction
import dev.chaindesk.android.profile.DeepLinkParser
import dev.chaindesk.android.profile.FrontNode
import dev.chaindesk.android.profile.MobileShieldGear
import dev.chaindesk.android.profile.NodeCatalog
import dev.chaindesk.android.profile.ProfileData
import dev.chaindesk.android.profile.ProfileDownloader
import dev.chaindesk.android.profile.ProfileException
import dev.chaindesk.android.profile.ProfileRepository
import dev.chaindesk.android.profile.RuleAssets
import dev.chaindesk.android.session.SessionController
import dev.chaindesk.android.session.SessionIntent
import dev.chaindesk.core.CoreEngine
import dev.chaindesk.core.CoreFailure
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull
import org.json.JSONObject
import java.io.File
import java.net.Inet4Address
import java.net.InetAddress

data class AppState(
    val profile: ProfileData = ProfileData(),
    val nodes: List<FrontNode> = emptyList(),
    val nodeDelays: Map<String, Long> = emptyMap(),
    val nodeDelayErrors: Map<String, String> = emptyMap(),
    val loaded: Boolean = false,
    val busy: Boolean = false,
    val errorCode: String? = null,
    val ruleVersion: String = "",
    val ruleError: Boolean = false,
    val revision: Long = 0,
)

class AppModel(private val application: Application) {
    val sessions = SessionController()
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private val repository = ProfileRepository(application)
    private val verifiedRepository = ProfileRepository(File(application.noBackupFilesDir, "last-verified-v1.bin"), "${application.packageName}.last-verified.v1")
    private val current = MutableStateFlow(AppState())
    val state = current.asStateFlow()
    private val daemonClient: dev.chaindesk.android.vpn.DaemonClient? =
        if (!isCoreProcess(application)) dev.chaindesk.android.vpn.DaemonClient(application, sessions) else null

    init {
        daemonClient?.connect()
        scope.launch {
            val version = try { RuleAssets.prepare(application) } catch (_: Exception) { "" } catch (_: LinkageError) { "" }
            current.value = current.value.copy(ruleVersion = version, ruleError = version.isEmpty())
            try {
                val profile = repository.load() ?: ProfileData()
                val nodes = parseNodes(profile.subscription)
                current.value = current.value.copy(profile = profile, nodes = nodes, loaded = true)
                updateReady()
            } catch (error: Exception) {
                current.value = current.value.copy(loaded = true, errorCode = failureCode(error))
            } catch (_: LinkageError) {
                current.value = current.value.copy(loaded = true, errorCode = "CORE_LOAD_FAILED")
            }
        }
    }

    internal fun reloadSyncForDaemon() {
        runCatching {
            val version = if (current.value.ruleVersion.isNotEmpty()) current.value.ruleVersion else RuleAssets.prepare(application)
            val profile = repository.load() ?: ProfileData()
            val nodes = parseNodes(profile.subscription)
            current.value = current.value.copy(profile = profile, nodes = nodes, ruleVersion = version, ruleError = version.isEmpty(), loaded = true)
        }
    }

    companion object {
        private fun isCoreProcess(app: Application): Boolean =
            android.os.Build.VERSION.SDK_INT >= 28 && Application.getProcessName().endsWith(":core")
    }

    fun importFile(bytes: ByteArray) = edit {
        try { importSource(bytes, "") } finally { bytes.fill(0) }
    }

    private fun readDocument(uri: Uri): ByteArray =
        application.contentResolver.openInputStream(uri)?.use { input ->
            val output = java.io.ByteArrayOutputStream()
            val buffer = ByteArray(8192)
            while (true) {
                val count = input.read(buffer)
                if (count == -1) break
                if (output.size() + count > 10 * 1024 * 1024) throw CoreFailure("SUBSCRIPTION_TOO_LARGE")
                output.write(buffer, 0, count)
            }
            output.toByteArray()
        } ?: throw CoreFailure("FILE_READ_FAILED")

    fun importDocument(uri: Uri) = edit {
        val bytes = readDocument(uri)
        try { importSource(bytes, "") } finally { bytes.fill(0) }
    }

    fun importUrl(url: String) = edit { downloadSubscription(url) }

    private fun downloadSubscription(url: String) {
        val feed = ProfileDownloader.downloadWithMetadata(url)
        try {
            importSource(feed.bytes, url, feed.userinfoHeader, feed.updateIntervalHours)
        } finally {
            feed.bytes.fill(0)
        }
    }

    fun importQrImageDocument(uri: Uri) = edit {
        val bytes = readDocument(uri)
        val text = try { CoreEngine.decodeQrImage(bytes) } finally { bytes.fill(0) }
        importSharedText(text)
    }

    fun batchPingNodes() = measureNodes(selectFastest = false)
    fun pingAndSelectFastest() = measureNodes(selectFastest = true)

    @Synchronized private fun measureNodes(selectFastest: Boolean) {
        val start = current.value
        if (!start.loaded || start.busy) return
        val session = sessions.state.value
        if (selectFastest && session.active) return reportFailure("EDIT_REQUIRES_DISCONNECT")
        val validNodes = start.nodes.filter {
            NodeCatalog.selectable(it, if (selectFastest) start.profile.excludedFrontIds else emptySet())
        }
        if (validNodes.isEmpty()) return reportFailure("NO_VALID_FRONT")
        current.value = start.copy(busy = true, errorCode = null)
        scope.launch {
            try {
                val delays = executeBatchPing(validNodes, start.profile.allowInsecureTls)
                if (selectFastest) {
                    // 测速期间连接或配置可能已变化。仅在原会话仍空闲时提交本轮结果。
                    val now = sessions.state.value
                    if (now.active || now.generation != session.generation || current.value.revision != start.revision) {
                        throw CoreFailure("SELECTION_CHANGED")
                    }
                    val best = NodeCatalog.fastest(validNodes, start.profile.excludedFrontIds, delays)
                        ?: throw CoreFailure("NO_HEALTHY_FRONT")
                    saveFront(best.id)
                }
            } catch (error: Exception) {
                reportFailure(failureCode(error))
            } catch (_: LinkageError) {
                reportFailure("CORE_LOAD_FAILED")
            } finally {
                current.value = current.value.copy(busy = false)
            }
        }
    }

    fun enableInsecureTlsAndReping() {
        if (!current.value.loaded || current.value.busy) return
        if (sessions.state.value.active) {
            reportFailure("EDIT_REQUIRES_DISCONNECT")
            return
        }
        current.value = current.value.copy(busy = true, errorCode = null)
        scope.launch {
            try {
                val updated = current.value.profile.copy(allowInsecureTls = true)
                if (current.value.nodes.isNotEmpty() && (updated.topologyMode == "single" || updated.exitHost.isNotBlank())) {
                    validate(updated, current.value.nodes)
                }
                repository.save(updated)
                current.value = current.value.copy(
                    profile = updated,
                    errorCode = null,
                    revision = current.value.revision + 1,
                )
                updateReady()
                val validNodes = current.value.nodes.filter {
                    it.rejection.isEmpty() && !NodeCatalog.isInfoAnnouncementNode(it)
                }
                if (validNodes.isNotEmpty()) {
                    executeBatchPing(validNodes, allowInsecureTls = true)
                }
            } catch (error: Exception) {
                reportFailure(failureCode(error))
            } catch (_: LinkageError) {
                reportFailure("CORE_LOAD_FAILED")
            } finally {
                current.value = current.value.copy(busy = false)
            }
        }
    }

    private suspend fun executeBatchPing(validNodes: List<FrontNode>, allowInsecureTls: Boolean): Map<String, Long> {
        val hosts = validNodes.map { it.server.trim() }.filter { it.isNotEmpty() }.distinct()
        val resolvedPairs = coroutineScope {
            hosts.map { host ->
                async(Dispatchers.IO) {
                    val ip = withTimeoutOrNull(3_000) {
                        runCatching {
                            val addrs = InetAddress.getAllByName(host)
                            val v4 = addrs.firstOrNull { it is Inet4Address && !it.isAnyLocalAddress && !it.isMulticastAddress }
                            (v4 ?: addrs.firstOrNull { !it.isAnyLocalAddress && !it.isMulticastAddress })?.hostAddress
                        }.getOrNull()
                    }
                    if (!ip.isNullOrBlank()) host to ip else null
                }
            }.awaitAll().filterNotNull()
        }
        val resolvedHosts = JSONObject().apply {
            resolvedPairs.forEach { (host, ip) -> put(host, ip) }
        }
        val arr = org.json.JSONArray().apply { validNodes.forEach { put(JSONObject(it.document)) } }
        val res = CoreEngine.batchPing(
            arr,
            resolvedHosts = resolvedHosts,
            allowInsecureTls = allowInsecureTls,
        ).optJSONArray("results") ?: org.json.JSONArray()
        val delays = LinkedHashMap<String, Long>()
        val delayErrors = LinkedHashMap<String, String>()
        for (i in 0 until res.length()) {
            val obj = res.optJSONObject(i) ?: continue
            val nodeId = obj.optString("nodeId")
            val errCode = obj.optString("errorCode")
            delays[nodeId] = NodeCatalog.checkedDelay(obj.optLong("delayMs", -1L), obj.optBoolean("healthy"), errCode)
            if (errCode.isNotEmpty()) {
                delayErrors[nodeId] = errCode
            }
        }
        current.value = current.value.copy(nodeDelays = delays, nodeDelayErrors = delayErrors)
        return delays
    }

    fun applyShieldGear(gear: MobileShieldGear) = edit {
        var updated = NodeCatalog.applyShieldGear(current.value.profile, gear)
        if (updated.preset == "chinaDirect" && current.value.ruleVersion.isEmpty()) {
            updated = updated.copy(preset = "allProxy")
        }
        if (current.value.nodes.isNotEmpty() && (updated.topologyMode == "single" || updated.exitHost.isNotBlank())) {
            validate(updated, current.value.nodes)
        }
        repository.save(updated)
        current.value = current.value.copy(profile = updated, errorCode = null, revision = current.value.revision + 1)
        updateReady()
    }

    fun refreshRemoteSubscription() {
        val url = current.value.profile.sourceUrl.trim()
        if (!url.startsWith("https://", ignoreCase = true)) {
            reportFailure("DOWNLOAD_URL_INVALID")
            return
        }
        importUrl(url)
    }

    fun importText(rawText: String) = edit { importRawText(rawText) }

    private fun importRawText(rawText: String) {
        val bytes = rawText.toByteArray(Charsets.UTF_8)
        if (bytes.isEmpty()) throw CoreFailure("SUBSCRIPTION_UNSUPPORTED")
        try { importSource(bytes, "") } finally { bytes.fill(0) }
    }

    fun exportSelectedUri(): String? {
        val s = current.value
        val node = s.nodes.firstOrNull { it.id == s.profile.selectedFrontId && it.rejection.isEmpty() } ?: return null
        return runCatching { CoreEngine.exportUri(JSONObject(node.document)) }.getOrNull()
    }

    fun saveOmniOptions(
        topologyMode: String,
        perAppMode: String,
        rawPackages: String,
        tunStack: String,
        enableFragment: Boolean,
        enableNoise: Boolean,
        browserDialer: Boolean,
        enableUdp: Boolean = current.value.profile.enableUdp,
        blockQuic: Boolean = current.value.profile.blockQuic,
        allowInsecureTls: Boolean = current.value.profile.allowInsecureTls,
        enableMux: Boolean = current.value.profile.enableMux,
    ) = edit {
        val packages = dev.chaindesk.android.vpn.PerAppProxyManager.normalizePackages(rawPackages, application.packageName)
        val updated = current.value.profile.copy(
            topologyMode = if (topologyMode == "single") "single" else "chain",
            perAppMode = if (perAppMode in setOf("allow", "disallow")) perAppMode else "off",
            perAppPackages = packages,
            tunStack = if (tunStack == dev.chaindesk.android.vpn.TunStackController.STACK_HEV_TUNNEL) tunStack else dev.chaindesk.android.vpn.TunStackController.STACK_SING_TUN,
            enableFragment = enableFragment,
            enableNoise = enableNoise,
            browserDialer = browserDialer,
            enableUdp = enableUdp,
            blockQuic = blockQuic,
            allowInsecureTls = allowInsecureTls,
            enableMux = enableMux,
        )
        if (current.value.nodes.isNotEmpty() && (updated.topologyMode == "single" || updated.exitHost.isNotBlank())) {
            validate(updated, current.value.nodes)
        }
        repository.save(updated)
        current.value = current.value.copy(profile = updated, errorCode = null, revision = current.value.revision + 1)
        updateReady()
    }

    fun setTopologyMode(mode: String) = edit {
        val normalized = if (mode == "single") "single" else "chain"
        val updated = current.value.profile.copy(topologyMode = normalized)
        if (normalized == "single" && current.value.nodes.isNotEmpty()) {
            validate(updated, current.value.nodes)
        }
        repository.save(updated)
        current.value = current.value.copy(profile = updated, errorCode = null, revision = current.value.revision + 1)
        updateReady()
    }

    fun setRoutingPreset(preset: String) = edit {
        val normalized = if (preset == "chinaDirect") "chinaDirect" else "allProxy"
        if (normalized == "chinaDirect" && current.value.ruleVersion.isEmpty()) {
            throw CoreFailure("RULE_RESOURCE_UNAVAILABLE")
        }
        val updated = current.value.profile.copy(preset = normalized)
        repository.save(updated)
        current.value = current.value.copy(profile = updated, errorCode = null, revision = current.value.revision + 1)
        updateReady()
    }

    fun saveQuickExit(host: String, port: Int, username: String, password: String) = edit {
        val trimmedHost = host.trim()
        if (trimmedHost.isEmpty() || port !in 1..65535) throw CoreFailure("EXIT_ADDRESS_INVALID")
        val hasAuth = username.isNotEmpty() || password.isNotEmpty()
        if (hasAuth && (username.isEmpty() || password.isEmpty())) throw CoreFailure("EXIT_AUTH_INVALID")
        val updated = current.value.profile.copy(
            topologyMode = "chain",
            exitHost = trimmedHost,
            exitPort = port,
            exitAuthenticationRequired = hasAuth,
            exitUsername = if (hasAuth) username else "",
            exitPassword = if (hasAuth) password else "",
            rememberCredentials = hasAuth,
        )
        if (current.value.nodes.isNotEmpty()) {
            validate(updated, current.value.nodes)
        }
        repository.save(updated)
        current.value = current.value.copy(profile = updated, errorCode = null, revision = current.value.revision + 1)
        updateReady()
    }

    fun sealSyncBundle(passphrase: String): String {
        val s = current.value
        val p = s.profile
        val nodesArray = org.json.JSONArray()
        s.nodes.filter { it.rejection.isEmpty() }.forEach { nodesArray.put(JSONObject(it.document)) }
        val payload = JSONObject()
            .put("schemaVersion", 1)
            .put("mode", p.topologyMode)
            .put("preset", p.preset)
            .put("selectedHops", org.json.JSONArray().apply { if (p.selectedFrontId.isNotEmpty()) put(p.selectedFrontId) })
            .put("nodes", nodesArray)
            .put("exitHost", p.exitHost)
            .put("exitPort", p.exitPort)
            .put("exitUsername", if (p.rememberCredentials) p.exitUsername else "")
            .put("exitPassword", if (p.rememberCredentials) p.exitPassword else "")
            .put("expectedIpv4", p.expectedIpv4)
            .put(
                "antiDpi",
                JSONObject()
                    .put("enableFragment", p.enableFragment)
                    .put("enableNoise", p.enableNoise)
                    .put("enableMux", p.enableMux),
            )
            .put("enableUdp", p.enableUdp)
            .put("allowInsecureTls", p.allowInsecureTls)
            .put("perAppMode", p.perAppMode)
            .put("perAppPackages", org.json.JSONArray().apply { p.perAppPackages.forEach { put(it) } })
        return CoreEngine.sealSync(payload, passphrase)
    }

    fun importSyncBundle(bundle: String, passphrase: String) = edit {
        val opened = CoreEngine.openSync(bundle.trim(), passphrase)
        val nodesJson = opened.optJSONArray("nodes") ?: org.json.JSONArray()
        val uris = ArrayList<String>()
        for (i in 0 until nodesJson.length()) {
            runCatching { CoreEngine.exportUri(nodesJson.getJSONObject(i)) }.getOrNull()?.let { uris.add(it) }
        }
        val rawSub = if (uris.isNotEmpty()) uris.joinToString("\n") else current.value.profile.subscription
        val parsedNodes = parseNodes(rawSub)
        val hops = opened.optJSONArray("selectedHops")
        val selectedId = if (parsedNodes.isEmpty()) "" else preferredFront(parsedNodes, hops?.optString(0).orEmpty()).id
        val antiDpi = opened.optJSONObject("antiDpi")
        val pkgArr = opened.optJSONArray("perAppPackages")
        val pkgs = LinkedHashSet<String>()
        if (pkgArr != null) {
            for (i in 0 until pkgArr.length()) {
                val pkg = pkgArr.optString(i)
                if (dev.chaindesk.android.vpn.PerAppProxyManager.isValidPackageName(pkg)) pkgs.add(pkg)
            }
        }
        val importedUser = opened.optString("exitUsername", "")
        val importedPass = opened.optString("exitPassword", "")
        val hasImportedAuth = importedUser.isNotEmpty() || importedPass.isNotEmpty()
        val updated = current.value.profile.copy(
            subscription = rawSub,
            selectedFrontId = selectedId,
            topologyMode = if (opened.optString("mode") == "single") "single" else "chain",
            preset = if (opened.optString("preset") == "chinaDirect") "chinaDirect" else "allProxy",
            exitHost = opened.optString("exitHost", current.value.profile.exitHost),
            exitPort = opened.optInt("exitPort", 1080).coerceIn(1, 65535),
            exitUsername = if (hasImportedAuth) importedUser else current.value.profile.exitUsername,
            exitPassword = if (hasImportedAuth) importedPass else current.value.profile.exitPassword,
            exitAuthenticationRequired = if (hasImportedAuth) true else current.value.profile.exitAuthenticationRequired,
            rememberCredentials = if (hasImportedAuth) true else current.value.profile.rememberCredentials,
            expectedIpv4 = opened.optString("expectedIpv4", ""),
            enableFragment = antiDpi?.optBoolean("enableFragment") ?: false,
            enableNoise = antiDpi?.optBoolean("enableNoise") ?: false,
            enableMux = antiDpi?.optBoolean("enableMux") ?: false,
            enableUdp = opened.optBoolean("enableUdp", current.value.profile.enableUdp),
            allowInsecureTls = opened.optBoolean("allowInsecureTls", current.value.profile.allowInsecureTls),
            perAppMode = opened.optString("perAppMode", "off").let { if (it in setOf("allow", "disallow")) it else "off" },
            perAppPackages = pkgs,
        )
        repository.save(updated)
        replaceNodes(updated, parsedNodes)
    }

    fun saveProfile(profile: ProfileData) = edit {
        validate(profile, current.value.nodes)
        if (!profile.rememberCredentials) verifiedRepository.forgetCredentials()
        repository.save(profile)
        current.value = current.value.copy(profile = profile, errorCode = null, revision = current.value.revision + 1)
        updateReady()
    }

    fun selectFront(id: String) = edit { saveFront(id) }

    private fun saveFront(id: String) {
        if (current.value.nodes.none { it.id == id && NodeCatalog.selectable(it, current.value.profile.excludedFrontIds) }) {
            throw CoreFailure("NO_VALID_FRONT")
        }
        val profile = current.value.profile.copy(selectedFrontId = id)
        repository.save(profile)
        current.value = current.value.copy(profile = profile, errorCode = null, revision = current.value.revision + 1)
        updateReady()
    }

    fun excludeFront(id: String, excluded: Boolean) = edit {
        val old = current.value.profile
        val exclusions = if (excluded) old.excludedFrontIds + id else old.excludedFrontIds - id
        val eligible = current.value.nodes.filter { NodeCatalog.selectable(it, exclusions) }
        val selected = eligible.firstOrNull { it.id == old.selectedFrontId }?.id ?: eligible.firstOrNull()?.id.orEmpty()
        val profile = old.copy(excludedFrontIds = exclusions, selectedFrontId = selected)
        repository.save(profile)
        current.value = current.value.copy(profile = profile, errorCode = null, revision = current.value.revision + 1)
        updateReady()
    }

    fun forgetCredentials() = edit {
        verifiedRepository.forgetCredentials()
        repository.forgetCredentials()?.let { current.value = current.value.copy(profile = it, errorCode = null, revision = current.value.revision + 1) }
        updateReady()
    }

    fun resetProfile() = edit {
        verifiedRepository.clear()
        repository.clear()
        replaceNodes(ProfileData(), emptyList())
    }

    fun clearError() { current.value = current.value.copy(errorCode = null) }
    fun reportFailure(code: String) { current.value = current.value.copy(errorCode = code) }

    fun importClipboardOrDeepLink(rawText: String) = edit { importSharedText(rawText) }

    // 二维码、手输和剪贴板共用同一条导入路径，避免在 edit 内再次申请编辑锁。
    private fun importSharedText(rawText: String) {
        val trimmed = rawText.trim()
        when (val parsed = DeepLinkParser.parse(trimmed)) {
            is DeepLinkAction.ImportRemoteSubscription -> downloadSubscription(parsed.httpsUrl)
            is DeepLinkAction.ImportRawShareUri -> importRawText(parsed.rawUri)
            null -> importRawText(trimmed)
        }
    }

    private fun preferredFront(nodes: List<FrontNode>, preferredId: String): FrontNode {
        val eligible = nodes.filter { NodeCatalog.selectable(it, current.value.profile.excludedFrontIds) }
        return eligible.firstOrNull { it.id == preferredId } ?: eligible.firstOrNull() ?: throw CoreFailure("NO_VALID_FRONT")
    }

    private fun replaceNodes(profile: ProfileData, nodes: List<FrontNode>) {
        current.value = current.value.copy(
            profile = profile, nodes = nodes, nodeDelays = emptyMap(), nodeDelayErrors = emptyMap(),
            errorCode = null, revision = current.value.revision + 1,
        )
        updateReady()
    }

    fun trimCoreMemoryNow() {
        scope.launch { CoreEngine.trimMemory() }
    }

    fun updateSignedRules(
        manifestUrl: String,
        geoipUrl: String,
        geositeUrl: String,
        publicKey: String,
        onResult: (String) -> Unit,
    ) {
        if (current.value.busy) return
        current.value = current.value.copy(busy = true, errorCode = null)
        scope.launch {
            try {
                val targetDir = File(application.noBackupFilesDir, "rules-hotupdate").absolutePath
                val res = CoreEngine.updateSignedRules(
                    manifestUrl = manifestUrl.trim(),
                    geoipUrl = geoipUrl.trim(),
                    geositeUrl = geositeUrl.trim(),
                    publicKey = publicKey.trim(),
                    targetDir = targetDir,
                )
                CoreEngine.setRulesDirectory(targetDir)
                val updated = res.optBoolean("updated", false)
                val comment = res.optString("trustedComment")
                onResult(if (updated) "规则集验签更新成功 ($comment)" else "当前规则集已是最新签名版本 ($comment)")
            } catch (error: Exception) {
                val c = failureCode(error)
                reportFailure(c)
                onResult("规则更新拒绝: $c")
            } finally {
                current.value = current.value.copy(busy = false)
            }
        }
    }

    internal fun commitVerified(profile: ProfileData, node: FrontNode, generation: Long, nativeSessionId: Long,
        valid: () -> Boolean, activate: () -> Boolean): Boolean {
        val previous = current.value.profile
        if (profile.copy(selectedFrontId = previous.selectedFrontId) != previous ||
            current.value.nodes.none { it.id == node.id && NodeCatalog.selectable(it, previous.excludedFrontIds) }) return false
        fun pending() = sessions.isProbing(generation, nativeSessionId) && valid()
        if (!pending()) return false
        val previousVerified = verifiedRepository.load()
        val committed = previous.copy(selectedFrontId = node.id)
        var activated = false
        try {
            repository.save(committed)
            if (!pending()) return false
            verifiedRepository.save(committed)
            if (!pending() || !activate()) return false
            activated = true
            current.value = current.value.copy(profile = committed, errorCode = null, revision = current.value.revision + 1)
            return true
        } finally {
            if (!activated) {
                val primary = runCatching { repository.save(previous) }
                val history = runCatching { if (previousVerified == null) verifiedRepository.clear() else verifiedRepository.save(previousVerified) }
                if (primary.isFailure || history.isFailure) throw CoreFailure("PROFILE_WRITE_FAILED")
            }
        }
    }

    internal fun lastVerifiedFor(profile: ProfileData): Pair<ProfileData, FrontNode>? {
        val stored = verifiedRepository.load() ?: return null
        if (!stored.exitHost.trim().trimEnd('.').equals(profile.exitHost.trim().trimEnd('.'), ignoreCase = true) ||
            stored.exitPort != profile.exitPort || stored.preset != profile.preset || stored.expectedIpv4 != profile.expectedIpv4) return null
        val node = current.value.nodes.firstOrNull { it.id == stored.selectedFrontId && NodeCatalog.selectable(it, profile.excludedFrontIds) } ?: return null
        return profile.copy(selectedFrontId = node.id) to node
    }

    fun chainInput(profile: ProfileData, node: FrontNode): JSONObject {
        if (profile.exitAuthenticationRequired && (profile.exitUsername.isEmpty() || profile.exitPassword.isEmpty())) throw CoreFailure("CREDENTIALS_REQUIRED")
        if (profile.preset == "chinaDirect" && current.value.ruleVersion.isEmpty()) throw CoreFailure("RULE_RESOURCE_UNAVAILABLE")
        return JSONObject().put("front", JSONObject(node.document)).put("preset", profile.preset)
            .put("ruleVersion", current.value.ruleVersion).put("exit", JSONObject()
                .put("host", profile.exitHost).put("port", profile.exitPort)
                .put("username", profile.exitUsername).put("password", profile.exitPassword))
    }

    fun candidates(profile: ProfileData = current.value.profile): List<FrontNode> {
        val eligible = current.value.nodes.filter { NodeCatalog.selectable(it, profile.excludedFrontIds) }
        val selected = eligible.firstOrNull { it.id == profile.selectedFrontId }
        return if (profile.automaticFront) (listOfNotNull(selected) + eligible.filter { it.id != selected?.id }).take(3) else listOfNotNull(selected)
    }

    private fun importSource(bytes: ByteArray, url: String, userinfoHeader: String = "", updateIntervalHours: Int = 0) {
        val nodes = CoreEngine.importSubscription(bytes).getJSONArray("nodes").let { array -> List(array.length()) { FrontNode.from(array.getJSONObject(it)) } }
        val old = current.value.profile
        val selected = preferredFront(nodes, old.selectedFrontId)
        val nextTopology = if (old.exitHost.isBlank()) "single" else old.topologyMode
        val nextPreset = if (old.subscription.isEmpty() && current.value.ruleVersion.isNotEmpty()) "chinaDirect" else old.preset
        val profile = old.copy(
            subscription = bytes.toString(Charsets.UTF_8),
            sourceUrl = url,
            selectedFrontId = selected.id,
            topologyMode = nextTopology,
            preset = nextPreset,
            subscriptionUserinfo = userinfoHeader,
            updateIntervalHours = updateIntervalHours,
        )
        repository.save(profile)
        replaceNodes(profile, nodes)
    }

    private fun parseNodes(source: String): List<FrontNode> {
        if (source.isEmpty()) return emptyList()
        val nodes = CoreEngine.importSubscription(source.toByteArray(Charsets.UTF_8)).getJSONArray("nodes")
        return List(nodes.length()) { FrontNode.from(nodes.getJSONObject(it)) }
    }

    private fun validate(profile: ProfileData, nodes: List<FrontNode>) {
        val node = nodes.firstOrNull { it.id == profile.selectedFrontId && NodeCatalog.selectable(it, profile.excludedFrontIds) } ?: throw CoreFailure("NO_VALID_FRONT")
        if (profile.preset == "chinaDirect" && current.value.ruleVersion.isEmpty()) throw CoreFailure("RULE_RESOURCE_UNAVAILABLE")
        val topology = if (profile.topologyMode == "single") "single" else "chain"
        val omniReq = JSONObject()
            .put("topology", topology)
            .put("hops", org.json.JSONArray().put(JSONObject(node.document)))
            .put("preset", profile.preset)
            .put("ruleVersion", current.value.ruleVersion)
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
        if (topology != "single") {
            if (profile.exitHost.isBlank()) throw CoreFailure("EXIT_ADDRESS_INVALID")
            if (profile.exitAuthenticationRequired && (profile.exitUsername.isEmpty() || profile.exitPassword.isEmpty())) {
                throw CoreFailure("CREDENTIALS_REQUIRED")
            }
            omniReq.put(
                "exit",
                JSONObject()
                    .put("host", profile.exitHost)
                    .put("port", profile.exitPort)
                    .put("username", profile.exitUsername)
                    .put("password", profile.exitPassword),
            )
        }
        CoreEngine.compileOmni(omniReq)
        if (profile.expectedIpv4.isNotEmpty() && !validIpv4(profile.expectedIpv4)) throw CoreFailure("EXPECTED_IP_INVALID")
    }

    private fun updateReady() {
        val ready = runCatching { validate(current.value.profile, current.value.nodes) }.isSuccess
        sessions.submit(SessionIntent.Configure(ready))
    }

    @Synchronized private fun edit(operation: () -> Unit) {
        if (!current.value.loaded || current.value.busy) return
        if (sessions.state.value.active) { reportFailure("EDIT_REQUIRES_DISCONNECT"); return }
        current.value = current.value.copy(busy = true, errorCode = null)
        scope.launch {
            try { operation() } catch (error: Exception) { reportFailure(failureCode(error)) } catch (_: LinkageError) { reportFailure("CORE_LOAD_FAILED") }
            finally { current.value = current.value.copy(busy = false) }
        }
    }

    private fun validIpv4(value: String): Boolean {
        val parts = value.split('.')
        return parts.size == 4 && value != "0.0.0.0" && parts.all { it.isNotEmpty() && it.length <= 3 && it.all { digit -> digit in '0'..'9' } && it.toIntOrNull() in 0..255 && (it == "0" || !it.startsWith('0')) } && parts[0].toInt() !in 224..239
    }

    private fun failureCode(error: Exception): String = when (error) {
        is CoreFailure -> error.code
        is ProfileException -> error.code
        else -> "OPERATION_FAILED"
    }
}
