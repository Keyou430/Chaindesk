package dev.chaindesk.android.vpn

import android.content.Context
import android.content.pm.PackageManager
import android.net.ConnectivityManager
import android.net.VpnService
import android.os.Build
import android.system.OsConstants
import java.net.InetSocketAddress

/**
 * UID Per-App Proxy & Android 10+ Connection Owner Resolver ported and hardened from v2rayNG
 * (`PerAppProxyActivity.kt`, `PackageUidResolver.kt`, `CoreServiceManager.XrayProcessFinder`).
 */
object PerAppProxyManager {
    fun normalizePackages(rawCsvOrLines: String, selfPackage: String): Set<String> {
        val result = LinkedHashSet<String>()
        rawCsvOrLines.split(',', '\n', ';', ' ')
            .map { it.trim() }
            .filter { it.isNotEmpty() && isValidPackageName(it) && it != selfPackage }
            .take(2048)
            .forEach { result.add(it) }
        return result
    }

    fun isValidPackageName(pkg: String): Boolean {
        if (pkg.length !in 3..255 || !pkg.contains('.')) return false
        return pkg.split('.').all { segment ->
            segment.isNotEmpty() &&
                (segment[0].isLetter()) &&
                segment.all { ch -> ch.isLetterOrDigit() || ch == '_' }
        }
    }

    fun applyToBuilder(
        context: Context,
        builder: VpnService.Builder,
        mode: String,
        packages: Set<String>,
    ): List<Int> {
        val selfPkg = context.packageName
        val pm = context.packageManager
        val resolvedUids = ArrayList<Int>()
        when (mode) {
            "allow" -> {
                for (pkg in packages) {
                    if (pkg == selfPkg) continue
                    try {
                        val uid = pm.getPackageUid(pkg, 0)
                        builder.addAllowedApplication(pkg)
                        resolvedUids.add(uid)
                    } catch (_: PackageManager.NameNotFoundException) {
                    }
                }
            }
            "disallow" -> {
                // Always exclude own package so outer sockets cannot re-enter TUN
                runCatching { builder.addDisallowedApplication(selfPkg) }
                for (pkg in packages) {
                    if (pkg == selfPkg) continue
                    try {
                        val uid = pm.getPackageUid(pkg, 0)
                        builder.addDisallowedApplication(pkg)
                        resolvedUids.add(uid)
                    } catch (_: PackageManager.NameNotFoundException) {
                    }
                }
            }
        }
        return resolvedUids
    }

    fun findConnectionOwnerUid(
        connectivity: ConnectivityManager?,
        networkProto: String,
        srcIp: String,
        srcPort: Int,
        destIp: String,
        destPort: Int,
    ): Int {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q || connectivity == null) return -1
        if (destIp.isBlank() || destPort <= 0 || srcPort <= 0) return -1
        val proto = when (networkProto.lowercase()) {
            "tcp" -> OsConstants.IPPROTO_TCP
            "udp" -> OsConstants.IPPROTO_UDP
            else -> return -1
        }
        return try {
            connectivity.getConnectionOwnerUid(
                proto,
                InetSocketAddress(srcIp, srcPort),
                InetSocketAddress(destIp, destPort),
            )
        } catch (_: Exception) {
            -1
        }
    }
}
