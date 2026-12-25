package dev.chaindesk.android.profile

data class ProfileData(
    val subscription: String = "",
    val sourceUrl: String = "",
    val selectedFrontId: String = "",
    val excludedFrontIds: Set<String> = emptySet(),
    val exitHost: String = "",
    val exitPort: Int = 1080,
    val exitUsername: String = "",
    val exitPassword: String = "",
    val rememberCredentials: Boolean = false,
    val preset: String = "allProxy",
    val expectedIpv4: String = "",
    val automaticFront: Boolean = false,
    val healthMonitoring: Boolean = false,
    val exitAuthenticationRequired: Boolean = false,
    // OmniProxy V3 extensions (backward-compatible with V2 storage)
    val topologyMode: String = "chain", // "single" or "chain"
    val perAppMode: String = "off", // "off", "allow", "disallow"
    val perAppPackages: Set<String> = emptySet(),
    val tunStack: String = "sing_tun", // "sing_tun" or "hev_socks5_tunnel"
    val enableFragment: Boolean = false,
    val enableNoise: Boolean = false,
    val browserDialer: Boolean = false,
    // OmniProxy V4 extensions
    val enableUdp: Boolean = false,
    val subscriptionUserinfo: String = "",
    val updateIntervalHours: Int = 0,
    // OmniProxy V5 extensions
    val blockQuic: Boolean = true,
    val allowInsecureTls: Boolean = false,
    val enableMux: Boolean = false,
)
