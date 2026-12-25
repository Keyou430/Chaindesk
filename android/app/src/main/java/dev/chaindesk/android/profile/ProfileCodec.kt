package dev.chaindesk.android.profile

import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.io.DataInputStream
import java.io.DataOutputStream
import java.nio.ByteBuffer
import java.nio.CharBuffer
import java.nio.charset.CodingErrorAction

internal object ProfileCodec {
    const val MAX_SUBSCRIPTION_BYTES = 10 * 1024 * 1024
    const val MAX_FILE_BYTES = 12 * 1024 * 1024
    private const val MAX_FRONT_COUNT = 5000
    private const val MAX_PACKAGE_COUNT = 2048

    fun encode(profile: ProfileData): ByteArray {
        if (profile.exitPort !in 1..65535 ||
            profile.excludedFrontIds.size > MAX_FRONT_COUNT ||
            profile.perAppPackages.size > MAX_PACKAGE_COUNT
        ) {
            throw ProfileException("PROFILE_INVALID")
        }
        val username = utf8(profile.exitUsername, 255)
        val password = utf8(profile.exitPassword, 255)
        try {
            val buffer = ByteArrayOutputStream()
            DataOutputStream(buffer).use { output ->
                output.writeInt(5)
                writeV2CoreFields(output, profile)
                output.writeString(profile.topologyMode, 16)
                output.writeString(profile.perAppMode, 16)
                output.writeInt(profile.perAppPackages.size)
                profile.perAppPackages.forEach { output.writeString(it, 256) }
                output.writeString(profile.tunStack, 32)
                output.writeBoolean(profile.enableFragment)
                output.writeBoolean(profile.enableNoise)
                output.writeBoolean(profile.browserDialer)
                output.writeBoolean(profile.enableUdp)
                output.writeString(profile.subscriptionUserinfo, 512)
                output.writeInt(profile.updateIntervalHours.coerceIn(0, 8760))
                output.writeBoolean(profile.blockQuic)
                output.writeBoolean(profile.allowInsecureTls)
                output.writeBoolean(profile.enableMux)
            }
            return buffer.toByteArray()
        } finally {
            username.fill(0)
            password.fill(0)
        }
    }

    internal fun encodeLegacyV2ForTest(profile: ProfileData): ByteArray {
        val buffer = ByteArrayOutputStream()
        DataOutputStream(buffer).use { output ->
            output.writeInt(2)
            writeV2CoreFields(output, profile)
        }
        return buffer.toByteArray()
    }

    private fun writeV2CoreFields(output: DataOutputStream, profile: ProfileData) {
        output.writeString(profile.subscription, MAX_SUBSCRIPTION_BYTES)
        output.writeString(profile.sourceUrl, 8192)
        output.writeString(profile.selectedFrontId, 256)
        output.writeInt(profile.excludedFrontIds.size)
        profile.excludedFrontIds.forEach { output.writeString(it, 256) }
        output.writeString(profile.exitHost, 253)
        output.writeInt(profile.exitPort)
        output.writeString(if (profile.rememberCredentials) profile.exitUsername else "", 255)
        output.writeString(if (profile.rememberCredentials) profile.exitPassword else "", 255)
        output.writeBoolean(profile.rememberCredentials)
        output.writeString(profile.preset, 32)
        output.writeString(profile.expectedIpv4, 15)
        output.writeBoolean(profile.automaticFront)
        output.writeBoolean(profile.healthMonitoring)
        output.writeBoolean(profile.exitAuthenticationRequired || profile.exitUsername.isNotEmpty() || profile.exitPassword.isNotEmpty())
    }

    fun decode(bytes: ByteArray): ProfileData {
        try {
            DataInputStream(ByteArrayInputStream(bytes)).use { input ->
                val version = input.readInt()
                if (version !in setOf(2, 3, 4, 5)) throw ProfileException("PROFILE_UNSUPPORTED_VERSION")
                val subscription = input.readString(MAX_SUBSCRIPTION_BYTES)
                val sourceUrl = input.readString(8192)
                val selectedFrontId = input.readString(256)
                val count = input.readInt()
                if (count !in 0..MAX_FRONT_COUNT) throw ProfileException("PROFILE_CORRUPT")
                val excluded = LinkedHashSet<String>()
                repeat(count) {
                    if (!excluded.add(input.readString(256))) throw ProfileException("PROFILE_CORRUPT")
                }
                var profile = ProfileData(
                    subscription = subscription,
                    sourceUrl = sourceUrl,
                    selectedFrontId = selectedFrontId,
                    excludedFrontIds = excluded,
                    exitHost = input.readString(253),
                    exitPort = input.readInt(),
                    exitUsername = input.readString(255),
                    exitPassword = input.readString(255),
                    rememberCredentials = input.readFlag(),
                    preset = input.readString(32),
                    expectedIpv4 = input.readString(15),
                    automaticFront = input.readFlag(),
                    healthMonitoring = input.readFlag(),
                    exitAuthenticationRequired = input.readFlag(),
                )
                if (version >= 3) {
                    val topologyMode = input.readString(16)
                    val perAppMode = input.readString(16)
                    val pkgCount = input.readInt()
                    if (pkgCount !in 0..MAX_PACKAGE_COUNT) throw ProfileException("PROFILE_CORRUPT")
                    val pkgs = LinkedHashSet<String>()
                    repeat(pkgCount) {
                        if (!pkgs.add(input.readString(256))) throw ProfileException("PROFILE_CORRUPT")
                    }
                    val tunStack = input.readString(32)
                    val enableFragment = input.readFlag()
                    val enableNoise = input.readFlag()
                    val browserDialer = input.readFlag()
                    var enableUdp = false
                    var userinfo = ""
                    var updateHours = 0
                    var blockQuic = true
                    var allowInsecureTls = false
                    var enableMux = false
                    if (version >= 4) {
                        enableUdp = input.readFlag()
                        userinfo = input.readString(512)
                        updateHours = input.readInt()
                        if (updateHours !in 0..8760) throw ProfileException("PROFILE_CORRUPT")
                    }
                    if (version >= 5) {
                        blockQuic = input.readFlag()
                        allowInsecureTls = input.readFlag()
                        enableMux = input.readFlag()
                    }
                    if (topologyMode !in setOf("single", "chain") ||
                        perAppMode !in setOf("off", "allow", "disallow") ||
                        tunStack !in setOf("sing_tun", "hev_socks5_tunnel")
                    ) {
                        throw ProfileException("PROFILE_CORRUPT")
                    }
                    profile = profile.copy(
                        topologyMode = topologyMode,
                        perAppMode = perAppMode,
                        perAppPackages = pkgs,
                        tunStack = tunStack,
                        enableFragment = enableFragment,
                        enableNoise = enableNoise,
                        browserDialer = browserDialer,
                        enableUdp = enableUdp,
                        subscriptionUserinfo = userinfo,
                        updateIntervalHours = updateHours,
                        blockQuic = blockQuic,
                        allowInsecureTls = allowInsecureTls,
                        enableMux = enableMux,
                    )
                }
                if (input.read() != -1 || profile.exitPort !in 1..65535 ||
                    (!profile.rememberCredentials && (profile.exitUsername.isNotEmpty() || profile.exitPassword.isNotEmpty()))
                ) {
                    throw ProfileException("PROFILE_CORRUPT")
                }
                return profile
            }
        } catch (error: ProfileException) {
            throw error
        } catch (_: Exception) {
            throw ProfileException("PROFILE_CORRUPT")
        }
    }

    private fun utf8(value: String, maximum: Int): ByteArray {
        if (value.length > maximum) throw ProfileException("PROFILE_TOO_LARGE")
        val bytes = try {
            Charsets.UTF_8.newEncoder().onMalformedInput(CodingErrorAction.REPORT)
                .onUnmappableCharacter(CodingErrorAction.REPORT).encode(CharBuffer.wrap(value))
        } catch (_: Exception) {
            throw ProfileException("PROFILE_INVALID")
        }
        if (bytes.remaining() > maximum) throw ProfileException("PROFILE_TOO_LARGE")
        return ByteArray(bytes.remaining()).also { bytes.get(it) }
    }

    private fun DataOutputStream.writeString(value: String, maximum: Int) {
        val bytes = utf8(value, maximum)
        try {
            writeInt(bytes.size)
            write(bytes)
        } finally {
            bytes.fill(0)
        }
    }

    private fun DataInputStream.readString(maximum: Int): String {
        val size = readInt()
        if (size !in 0..maximum || size > available()) throw ProfileException("PROFILE_CORRUPT")
        val bytes = ByteArray(size)
        try {
            readFully(bytes)
            return Charsets.UTF_8.newDecoder().onMalformedInput(CodingErrorAction.REPORT)
                .onUnmappableCharacter(CodingErrorAction.REPORT).decode(ByteBuffer.wrap(bytes)).toString()
        } finally {
            bytes.fill(0)
        }
    }

    private fun DataInputStream.readFlag(): Boolean = when (readUnsignedByte()) {
        0 -> false
        1 -> true
        else -> throw ProfileException("PROFILE_CORRUPT")
    }
}
