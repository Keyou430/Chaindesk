package dev.chaindesk.android.vpn

/**
 * Opt-in Root Transparent Proxy (`iptables` / `ip6tables` REDIRECT/TPROXY) controller
 * with strict UID loop-avoidance (`--uid-owner <selfUid>`) and deterministic atomic teardown.
 */
object RootTProxyController {
    private const val CHAIN_NAME = "OMNIPROXY_OUT"

    fun buildSetupScript(
        localRedirPort: Int,
        selfUid: Int,
        bypassUids: List<Int> = emptyList(),
    ): List<String> {
        require(localRedirPort in 1024..65535) { "Invalid local redirect port" }
        require(selfUid >= 0) { "Invalid application UID" }
        val sanitizedBypass = bypassUids.filter { it >= 0 }.distinct()
        return buildList {
            add("iptables -t nat -N $CHAIN_NAME 2>/dev/null || iptables -t nat -F $CHAIN_NAME")
            // Prevent OmniProxy's own sockets and root/system loopbacks from re-entering TProxy
            add("iptables -t nat -A $CHAIN_NAME -m owner --uid-owner $selfUid -j RETURN")
            for (uid in sanitizedBypass) {
                add("iptables -t nat -A $CHAIN_NAME -m owner --uid-owner $uid -j RETURN")
            }
            for (cidr in RESERVED_BYPASS_CIDRS) {
                add("iptables -t nat -A $CHAIN_NAME -d $cidr -j RETURN")
            }
            add("iptables -t nat -A $CHAIN_NAME -p tcp -j REDIRECT --to-ports $localRedirPort")
            add("iptables -t nat -C OUTPUT -p tcp -j $CHAIN_NAME 2>/dev/null || iptables -t nat -A OUTPUT -p tcp -j $CHAIN_NAME")
            // Block IPv6 direct leak while Root TProxy is active
            add("ip6tables -C OUTPUT -m owner --uid-owner $selfUid -j ACCEPT 2>/dev/null || ip6tables -I OUTPUT 1 -m owner --uid-owner $selfUid -j ACCEPT")
            add("ip6tables -C OUTPUT -p tcp -j REJECT 2>/dev/null || ip6tables -A OUTPUT -p tcp -j REJECT")
        }
    }

    fun buildTeardownScript(selfUid: Int): List<String> {
        require(selfUid >= 0) { "Invalid application UID" }
        return listOf(
            "iptables -t nat -D OUTPUT -p tcp -j $CHAIN_NAME 2>/dev/null || true",
            "iptables -t nat -F $CHAIN_NAME 2>/dev/null || true",
            "iptables -t nat -X $CHAIN_NAME 2>/dev/null || true",
            "ip6tables -D OUTPUT -p tcp -j REJECT 2>/dev/null || true",
            "ip6tables -D OUTPUT -m owner --uid-owner $selfUid -j ACCEPT 2>/dev/null || true",
        )
    }

    fun executeRootCommands(commands: List<String>): Boolean {
        return try {
            val proc = ProcessBuilder("su", "-c", commands.joinToString(" && "))
                .redirectErrorStream(true)
                .start()
            proc.outputStream.close()
            proc.waitFor() == 0
        } catch (_: Exception) {
            false
        }
    }

    private val RESERVED_BYPASS_CIDRS = listOf(
        "127.0.0.0/8",
        "10.0.0.0/8",
        "172.16.0.0/12",
        "192.168.0.0/16",
        "169.254.0.0/16",
        "224.0.0.0/4",
    )
}
