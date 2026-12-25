package dev.chaindesk.android.profile

import java.util.Locale

enum class NodeRegion(val code: String, val label: String, val flag: String) {
    ALL("ALL", "全部", "✦"),
    HK("HK", "香港", "🇭🇰"),
    JP("JP", "日本", "🇯🇵"),
    SG("SG", "新加坡", "🇸🇬"),
    TW("TW", "台湾", "🇹🇼"),
    US("US", "美国", "🇺🇸"),
    KR("KR", "韩国", "🇰🇷"),
    EU("EU", "欧美其他", "🇪🇺"),
    OTHER("OTHER", "其他", "🌐"),
}

data class PartitionedNodes(
    val cleanNodes: List<FrontNode>,
    val incompatibleNodes: List<FrontNode>,
    val infoAnnouncements: List<String>,
)

enum class MobileShieldGear(val title: String, val badge: String, val subtitle: String) {
    SPEED("允许 UDP", "SPEED", "开启 UDP 转发，关闭 QUIC 拦截和 TLS 分片"),
    STEALTH("限制 UDP", "SHIELD", "关闭 UDP 转发，拦截 QUIC 和 853 端口"),
    STRICT("限制 UDP 并开启分片", "ANTI-DPI", "限制 UDP，同时开启 TLS 分片"),
    CUSTOM("自定义参数", "CUSTOM", "已按高级参数微调"),
}

data class QuotaSummary(
    val usedGb: String,
    val totalGb: String,
    val percent: Int,
    val progress: Float,
)

enum class MobileRemedyKind {
    ENABLE_INSECURE_TLS,
    PICK_FASTEST,
    OPEN_EXIT_CONFIG,
    SWITCH_SINGLE,
}

data class MobileFaultDiagnosis(
    val title: String,
    val detail: String,
    val remedyKind: MobileRemedyKind?,
    val remedyLabel: String?,
)

object NodeCatalog {
    private val infoNodeNameRegex = Regex(
        "剩余流量|套餐到期|到期时间|过期时间|距离下次重置|流量重置|建议.*更新.*订阅|请更新订阅|官网|备用网址|最新网址|防失联|群组|频道",
        RegexOption.IGNORE_CASE,
    )

    private data class RegionRule(
        val region: NodeRegion,
        val pattern: Regex,
    )

    private val regionRules = listOf(
        RegionRule(NodeRegion.HK, Regex("香港|(?:\\b|_)hk(?:\\b|_|\\d)|hong\\s*kong", RegexOption.IGNORE_CASE)),
        RegionRule(NodeRegion.JP, Regex("日本|东京|大阪|(?:\\b|_)jp(?:\\b|_|\\d)|japan|tokyo|osaka", RegexOption.IGNORE_CASE)),
        RegionRule(NodeRegion.SG, Regex("新加坡|狮城|(?:\\b|_)sg(?:\\b|_|\\d)|singapore", RegexOption.IGNORE_CASE)),
        RegionRule(NodeRegion.TW, Regex("台湾|台北|新北|彰化|(?:\\b|_)tw(?:\\b|_|\\d)|taiwan|taipei", RegexOption.IGNORE_CASE)),
        RegionRule(
            NodeRegion.US,
            Regex(
                "美国|洛杉矶|凤凰城|圣何塞|硅谷|西雅图|纽约|达拉斯|芝加哥|(?:\\b|_)us(?:\\b|_|\\d)|united\\s*states|america|los\\s*angeles|phoenix|seattle",
                RegexOption.IGNORE_CASE,
            ),
        ),
        RegionRule(NodeRegion.KR, Regex("韩国|首尔|(?:\\b|_)kr(?:\\b|_|\\d)|korea|seoul", RegexOption.IGNORE_CASE)),
        RegionRule(
            NodeRegion.EU,
            Regex(
                "英国|伦敦|德国|法兰克福|法国|巴黎|荷兰|阿姆斯特丹|欧洲|加拿大|多伦多|温哥华|(?:\\b|_)(?:uk|de|fr|nl|ca)(?:\\b|_|\\d)|london|frankfurt|germany|france|canada",
                RegexOption.IGNORE_CASE,
            ),
        ),
    )

    fun isInfoAnnouncementNode(node: FrontNode): Boolean {
        val host = node.server.trim().lowercase(Locale.US)
        if (host == "127.0.0.1" || host == "0.0.0.0" || host == "localhost" || host == "::1") {
            return true
        }
        return infoNodeNameRegex.containsMatchIn(node.name)
    }

    fun selectable(node: FrontNode, exclusions: Set<String>): Boolean =
        node.rejection.isEmpty() && node.id !in exclusions && !isInfoAnnouncementNode(node)

    // HTTP 错误响应也会包含耗时，只有核心确认成功的结果才能参与排序和选优。
    fun checkedDelay(ms: Long, healthy: Boolean, errorCode: String): Long =
        if (healthy && errorCode.isEmpty() && ms > 0) ms else -1L

    fun fastest(nodes: List<FrontNode>, exclusions: Set<String>, delays: Map<String, Long>): FrontNode? =
        nodes.asSequence()
            .filter { selectable(it, exclusions) && (delays[it.id] ?: -1L) > 0 }
            .minByOrNull { delays.getValue(it.id) }

    fun partitionNodes(nodes: List<FrontNode>): PartitionedNodes {
        val clean = ArrayList<FrontNode>()
        val incompatible = ArrayList<FrontNode>()
        val announcements = LinkedHashSet<String>()

        for (node in nodes) {
            if (isInfoAnnouncementNode(node)) {
                val trimmed = node.name.trim()
                if (trimmed.isNotEmpty()) announcements.add(trimmed)
                continue
            }
            if (node.rejection.isNotEmpty()) {
                incompatible.add(node)
                continue
            }
            clean.add(node)
        }
        return PartitionedNodes(
            cleanNodes = clean,
            incompatibleNodes = incompatible,
            infoAnnouncements = announcements.toList(),
        )
    }

    fun detectNodeRegion(name: String): NodeRegion {
        for (rule in regionRules) {
            if (rule.pattern.containsMatchIn(name)) {
                return rule.region
            }
        }
        return NodeRegion.OTHER
    }

    fun groupAvailableRegions(cleanNodes: List<FrontNode>): List<Pair<NodeRegion, Int>> {
        val counts = LinkedHashMap<NodeRegion, Int>()
        for (node in cleanNodes) {
            val reg = detectNodeRegion(node.name)
            counts[reg] = (counts[reg] ?: 0) + 1
        }
        val pills = ArrayList<Pair<NodeRegion, Int>>()
        pills.add(NodeRegion.ALL to cleanNodes.size)
        for (rule in regionRules) {
            val count = counts[rule.region] ?: 0
            if (count > 0) pills.add(rule.region to count)
        }
        val otherCount = counts[NodeRegion.OTHER] ?: 0
        if (otherCount > 0) pills.add(NodeRegion.OTHER to otherCount)
        return pills
    }

    fun deriveShieldGear(profile: ProfileData): MobileShieldGear {
        if (profile.blockQuic && !profile.enableUdp && profile.enableFragment) {
            return MobileShieldGear.STRICT
        }
        if (profile.blockQuic && !profile.enableUdp && !profile.enableFragment) {
            return MobileShieldGear.STEALTH
        }
        if (!profile.blockQuic && profile.enableUdp && !profile.enableFragment) {
            return MobileShieldGear.SPEED
        }
        return MobileShieldGear.CUSTOM
    }

    fun applyShieldGear(profile: ProfileData, gear: MobileShieldGear): ProfileData = when (gear) {
        MobileShieldGear.SPEED -> profile.copy(
            preset = "chinaDirect",
            enableUdp = true,
            blockQuic = false,
            enableFragment = false,
        )
        MobileShieldGear.STEALTH -> profile.copy(
            preset = "chinaDirect",
            enableUdp = false,
            blockQuic = true,
            enableFragment = false,
        )
        MobileShieldGear.STRICT -> profile.copy(
            preset = "chinaDirect",
            enableUdp = false,
            blockQuic = true,
            enableFragment = true,
        )
        MobileShieldGear.CUSTOM -> profile
    }

    fun formatQuotaSummary(userinfoHeader: String): QuotaSummary? {
        if (userinfoHeader.isBlank()) return null
        var upload = 0L
        var download = 0L
        var total = 0L
        userinfoHeader.split(';').forEach { part ->
            val kv = part.trim().split('=', limit = 2)
            if (kv.size == 2) {
                val key = kv[0].trim().lowercase(Locale.US)
                val value = kv[1].trim().toLongOrNull() ?: 0L
                when (key) {
                    "upload" -> upload = value.coerceAtLeast(0L)
                    "download" -> download = value.coerceAtLeast(0L)
                    "total" -> total = value.coerceAtLeast(0L)
                }
            }
        }
        if (total <= 0L) return null
        val used = (upload + download).coerceAtLeast(0L)
        val gb = 1073741824.0
        val usedGb = String.format(Locale.US, "%.2f", used / gb)
        val totalGb = String.format(Locale.US, "%.2f", total / gb)
        val percent = ((used.toDouble() / total.toDouble()) * 100.0).toInt().coerceIn(0, 100)
        return QuotaSummary(
            usedGb = usedGb,
            totalGb = totalGb,
            percent = percent,
            progress = percent / 100f,
        )
    }

    fun formatPingErrorLabel(errorCode: String?): String = when (errorCode) {
        "PING_TLS_FAILED" -> "证书失败"
        "PING_DNS_FAILED" -> "DNS失败"
        "PING_TIMEOUT" -> "超时"
        "ADAPTER_UNSUPPORTED" -> "不支持"
        "PING_HTTP_STATUS" -> "响应异常"
        else -> "测速失败"
    }

    fun diagnoseMobileFault(
        errorCode: String?,
        hasDeclaredInsecure: Boolean,
        allowInsecureTls: Boolean,
        topologyMode: String,
    ): MobileFaultDiagnosis? {
        if (errorCode.isNullOrBlank()) return null
        val upper = errorCode.uppercase(Locale.US)
        if (upper == "PING_TLS_FAILED" && hasDeclaredInsecure && !allowInsecureTls) {
            return MobileFaultDiagnosis(
                title = "节点证书验证失败",
                detail = "建议先检查订阅来源或更换节点。仅在信任该节点时考虑自签证书兼容。",
                remedyKind = MobileRemedyKind.ENABLE_INSECURE_TLS,
                remedyLabel = "查看证书选项",
            )
        }
        if (upper == "CREDENTIALS_REQUIRED" || upper == "EXIT_AUTH_INVALID") {
            return MobileFaultDiagnosis(
                title = "固定出口认证失败",
                detail = "请核对 SOCKS5 出口的用户名和密码。",
                remedyKind = MobileRemedyKind.OPEN_EXIT_CONFIG,
                remedyLabel = "设置固定出口",
            )
        }
        if (upper == "EXIT_ADDRESS_INVALID" || upper == "EXIT_PORT_INVALID") {
            return MobileFaultDiagnosis(
                title = "固定出口地址或端口无效",
                detail = "请检查出口地址和端口。单跳模式无需固定出口。",
                remedyKind = if (topologyMode == "chain") MobileRemedyKind.SWITCH_SINGLE else MobileRemedyKind.OPEN_EXIT_CONFIG,
                remedyLabel = if (topologyMode == "chain") "改用单跳" else "检查固定出口",
            )
        }
        if (upper in setOf("PROBE_TIMEOUT", "PROBE_UNAVAILABLE", "BOOTSTRAP_FAILED", "FRONT_DIAL_TIMEOUT")) {
            return MobileFaultDiagnosis(
                title = "连接验证未通过",
                detail = if (topologyMode == "chain") "可改用单跳检查节点，单跳将不再经过固定出口。" else "检查网络，或测速后选择可用节点。",
                remedyKind = if (topologyMode == "chain") MobileRemedyKind.SWITCH_SINGLE else MobileRemedyKind.PICK_FASTEST,
                remedyLabel = if (topologyMode == "chain") "改用单跳" else "测速并选优",
            )
        }
        return null
    }
}
