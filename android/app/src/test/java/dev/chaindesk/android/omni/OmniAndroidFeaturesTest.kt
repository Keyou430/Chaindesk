package dev.chaindesk.android.omni

import com.sun.net.httpserver.HttpServer
import dev.chaindesk.android.profile.FrontNode
import dev.chaindesk.android.profile.MobileRemedyKind
import dev.chaindesk.android.profile.MobileShieldGear
import dev.chaindesk.android.profile.NodeCatalog
import dev.chaindesk.android.profile.NodeRegion
import dev.chaindesk.android.profile.ProfileCodec
import dev.chaindesk.android.profile.ProfileData
import dev.chaindesk.android.profile.QuickExitParser
import dev.chaindesk.android.session.SessionController
import dev.chaindesk.android.session.SessionPhase
import dev.chaindesk.android.ui.InstalledAppEntry
import dev.chaindesk.android.ui.ProfileEditor
import dev.chaindesk.android.ui.filterAndSortApps
import dev.chaindesk.android.vpn.BrowserDialerController
import dev.chaindesk.android.vpn.LanPairingServer
import dev.chaindesk.android.vpn.PerAppProxyManager
import dev.chaindesk.android.vpn.RootTProxyController
import dev.chaindesk.android.vpn.TunStackController
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.BufferedInputStream
import java.io.BufferedOutputStream
import java.io.ByteArrayOutputStream
import java.net.HttpURLConnection
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.ServerSocket
import java.net.Socket
import java.security.MessageDigest
import java.util.Base64
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicReference

class OmniAndroidFeaturesTest {
    @Test
    fun migratesLegacyV2ProfileAndRoundTripsOmniV3Fields() {
        val legacySource = ProfileData(
            subscription = "proxies: []",
            sourceUrl = "https://example.com/sub",
            selectedFrontId = "node-1",
            exitHost = "exit.example.com",
            exitPort = 1080,
            rememberCredentials = true,
            exitUsername = "u1",
            exitPassword = "p1",
            preset = "chinaDirect",
        )
        val v2Bytes = ProfileCodec.encodeLegacyV2ForTest(legacySource)
        val migrated = ProfileCodec.decode(v2Bytes)
        assertEquals("chain", migrated.topologyMode)
        assertEquals("off", migrated.perAppMode)
        assertEquals("sing_tun", migrated.tunStack)
        assertEquals("u1", migrated.exitUsername)

        val v3Source = migrated.copy(
            topologyMode = "single",
            perAppMode = "disallow",
            perAppPackages = linkedSetOf("org.telegram.messenger", "com.android.chrome"),
            tunStack = TunStackController.STACK_HEV_TUNNEL,
            enableFragment = true,
            enableNoise = true,
            browserDialer = true,
        )
        val encodedV3 = ProfileCodec.encode(v3Source)
        val decodedV3 = ProfileCodec.decode(encodedV3)
        assertEquals(v3Source, decodedV3)
    }

    @Test
    fun profileEditorAllowsSingleHopWithoutStaticExitWhileGuardingChainMode() {
        val editor = ProfileEditor()
        editor.load(ProfileData(topologyMode = "single", exitHost = ""), revision = 1L)
        val singleSaved = editor.validatedProfile()
        assertTrue("Single-hop profile should validate without static SOCKS5 exit", singleSaved != null)
        assertEquals("single", singleSaved?.topologyMode)
        assertEquals(1080, singleSaved?.exitPort)

        editor.update(ProfileData(topologyMode = "chain", exitHost = ""))
        val chainRejected = editor.validatedProfile()
        assertEquals(null, chainRejected)
        assertEquals("EXIT_ADDRESS_INVALID", editor.errorCode)
    }

    @Test
    fun buildsEscapedHevSocks5TunnelYamlMatchingV2rayNGContract() {
        val yaml = TunStackController.buildHevTunnelYaml(
            mtu = 1420,
            ipv4Client = "172.29.0.1",
            socksPort = 10808,
            socksUsername = "o'hara",
            socksPassword = "p'wd",
            rwTimeoutSpec = "240,45",
        )
        assertTrue(yaml.contains("mtu: 1420"))
        assertTrue(yaml.contains("port: 10808"))
        assertTrue(yaml.contains("username: 'o''hara'"))
        assertTrue(yaml.contains("password: 'p''wd'"))
        assertTrue(yaml.contains("tcp-read-write-timeout: 240000"))
        assertTrue(yaml.contains("udp-read-write-timeout: 45000"))
    }

    @Test
    fun normalizesPerAppPackagesAndExcludesSelfPackage() {
        val normalized = PerAppProxyManager.normalizePackages(
            "dev.omniproxy.android.debug, org.telegram.messenger\ninvalid..pkg; com.termux",
            "dev.omniproxy.android.debug",
        )
        assertFalse("dev.omniproxy.android.debug" in normalized)
        assertEquals(setOf("org.telegram.messenger", "com.termux"), normalized)
    }

    @Test
    fun browserDialerControlLoopExecutesXhttpStreamingAndUnaryPacketUpTasks() {
        val upstreamReceivedPost = AtomicReference<ByteArray>()
        val upstreamServer = HttpServer.create(InetSocketAddress(InetAddress.getByName("127.0.0.1"), 0), 0)
        upstreamServer.createContext("/stream-down") { ex ->
            val data = "xhttp-stream-payload".toByteArray(Charsets.UTF_8)
            ex.sendResponseHeaders(200, data.size.toLong())
            ex.responseBody.use { it.write(data) }
        }
        upstreamServer.createContext("/packet-up") { ex ->
            upstreamReceivedPost.set(ex.requestBody.readBytes())
            ex.sendResponseHeaders(200, 0)
            ex.responseBody.close()
        }
        upstreamServer.start()
        val upstreamPort = upstreamServer.address.port

        val streamResult = AtomicReference<ByteArray>()
        val postAck = AtomicReference<String>()
        val doneLatch = CountDownLatch(2)

        val mockXrayControl = ServerSocket(0, 8, InetAddress.getByName("127.0.0.1"))
        val controlPort = mockXrayControl.localPort
        val serverThread = Thread {
            var taskIndex = 0
            while (!mockXrayControl.isClosed) {
                val sock = runCatching { mockXrayControl.accept() }.getOrNull() ?: break
                Thread {
                    sock.use { client ->
                        val input = BufferedInputStream(client.getInputStream())
                        val output = BufferedOutputStream(client.getOutputStream())
                        val reqLines = mutableListOf<String>()
                        while (true) {
                            val line = readHttpLine(input)
                            if (line.isEmpty()) break
                            reqLines.add(line)
                        }
                        if (reqLines.isEmpty()) return@use
                        val first = reqLines[0]
                        if (first.startsWith("GET / ")) {
                            val body = """<html><script>var u="/websocket?token=test_tok_99";</script></html>"""
                            val resp = "HTTP/1.1 200 OK\r\nContent-Length: ${body.length}\r\nConnection: close\r\n\r\n$body"
                            output.write(resp.toByteArray(Charsets.US_ASCII))
                            output.flush()
                            return@use
                        }
                        if (first.startsWith("GET /websocket?token=test_tok_99 ")) {
                            val keyLine = reqLines.first { it.startsWith("Sec-WebSocket-Key:", ignoreCase = true) }
                            val key = keyLine.substringAfter(':').trim()
                            val accept = Base64.getEncoder().encodeToString(
                                MessageDigest.getInstance("SHA-1")
                                    .digest((key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11").toByteArray(Charsets.US_ASCII)),
                            )
                            val hs = "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: $accept\r\n\r\n"
                            output.write(hs.toByteArray(Charsets.US_ASCII))
                            output.flush()

                            val idx = synchronized(mockXrayControl) { taskIndex++ }
                            if (idx == 0) {
                                val taskJson = """{"method":"GET","url":"http://127.0.0.1:$upstreamPort/stream-down","streamResponse":true,"extra":{"headers":{"X-Custom":"1"}}}"""
                                writeServerWsFrame(output, 0x1, taskJson.toByteArray(Charsets.UTF_8))
                                val okFrame = readClientWsFrame(input)
                                assertEquals("ok", okFrame.second.toString(Charsets.UTF_8))
                                val dataFrame = readClientWsFrame(input)
                                streamResult.set(dataFrame.second)
                                doneLatch.countDown()
                            } else if (idx == 1) {
                                val taskJson = """{"method":"POST","url":"http://127.0.0.1:$upstreamPort/packet-up","streamResponse":false,"extra":{}}"""
                                writeServerWsFrame(output, 0x1, taskJson.toByteArray(Charsets.UTF_8))
                                val readyFrame = readClientWsFrame(input)
                                assertEquals("ok", readyFrame.second.toString(Charsets.UTF_8))
                                writeServerWsFrame(output, 0x2, "packet-up-body".toByteArray(Charsets.UTF_8))
                                val finalAck = readClientWsFrame(input)
                                postAck.set(finalAck.second.toString(Charsets.UTF_8))
                                doneLatch.countDown()
                            } else {
                                Thread.sleep(200)
                            }
                        }
                    }
                }.apply { isDaemon = true; start() }
            }
        }.apply { isDaemon = true; start() }

        val dialer = BrowserDialerController(
            underlyingNetwork = null,
            sessionGeneration = 1L,
            urlConnectionOpener = { uri -> uri.toURL().openConnection() as HttpURLConnection },
        )
        try {
            assertEquals("test_tok_99", BrowserDialerController.extractControlToken("""a="/websocket?token=test_tok_99""""))
            dialer.startControlLoop("127.0.0.1:$controlPort")
            assertTrue("Expected both streaming GET and unary POST tasks to complete", doneLatch.await(8, TimeUnit.SECONDS))
            assertArrayEquals("xhttp-stream-payload".toByteArray(Charsets.UTF_8), streamResult.get())
            assertEquals("ok", postAck.get())
            assertArrayEquals("packet-up-body".toByteArray(Charsets.UTF_8), upstreamReceivedPost.get())
        } finally {
            dialer.close()
            runCatching { mockXrayControl.close() }
            upstreamServer.stop(0)
            serverThread.interrupt()
        }
    }

    private fun readHttpLine(input: BufferedInputStream): String {
        val out = ByteArrayOutputStream()
        while (true) {
            val b = input.read()
            if (b < 0 || b == '\n'.code) break
            if (b != '\r'.code) out.write(b)
        }
        return out.toString(Charsets.US_ASCII.name())
    }

    private fun writeServerWsFrame(output: BufferedOutputStream, opcode: Int, payload: ByteArray) {
        output.write(0x80 or opcode)
        output.write(payload.size)
        output.write(payload)
        output.flush()
    }

    private fun readClientWsFrame(input: BufferedInputStream): Pair<Int, ByteArray> {
        val b0 = input.read()
        val b1 = input.read()
        val opcode = b0 and 0x0F
        val masked = (b1 and 0x80) != 0
        val len = b1 and 0x7F
        val mask = if (masked) ByteArray(4).also { m ->
            var off = 0
            while (off < 4) off += input.read(m, off, 4 - off)
        } else null
        val data = ByteArray(len)
        var off = 0
        while (off < len) off += input.read(data, off, len - off)
        if (mask != null) {
            for (i in data.indices) {
                data[i] = (data[i].toInt() xor mask[i % 4].toInt()).toByte()
            }
        }
        return opcode to data
    }

    @Test
    fun daemonSnapshotSyncAppPickerFilterRootTProxyAndLanPairingWorkCorrectly() {
        // 1. :core Daemon -> UI SessionController snapshot sync
        val sessions = SessionController()
        val synced = sessions.syncFromDaemonSnapshot(
            phaseName = SessionPhase.Connected.name,
            generation = 7L,
            frontId = "node-hk-1",
            ipv4 = "203.0.113.88",
            errorCode = null,
            tunCaptured = true,
            nativeSessionId = 42L,
        )
        assertEquals(SessionPhase.Connected, synced.phase)
        assertEquals(7L, synced.generation)
        assertEquals("203.0.113.88", synced.ipv4)
        assertTrue(synced.tunCaptured)

        // 2. AppPicker search & system app filter
        val sampleApps = listOf(
            InstalledAppEntry("com.android.systemui", "System UI", 1000, isSystemApp = true),
            InstalledAppEntry("org.telegram.messenger", "Telegram", 10201, isSystemApp = false),
            InstalledAppEntry("com.android.chrome", "Chrome", 10202, isSystemApp = false),
        )
        val userOnly = filterAndSortApps(sampleApps, "", showSystem = false, selectedPackages = setOf("com.android.chrome"))
        assertEquals(listOf("com.android.chrome", "org.telegram.messenger"), userOnly.map { it.packageName })
        val queried = filterAndSortApps(sampleApps, "tele", showSystem = true, selectedPackages = emptySet())
        assertEquals(listOf("org.telegram.messenger"), queried.map { it.packageName })

        // 3. Root TProxy iptables setup & teardown UID loop prevention
        val setupCmds = RootTProxyController.buildSetupScript(localRedirPort = 10809, selfUid = 10350, bypassUids = listOf(10201))
        assertTrue(setupCmds.any { it.contains("--uid-owner 10350 -j RETURN") })
        assertTrue(setupCmds.any { it.contains("--to-ports 10809") })
        val teardownCmds = RootTProxyController.buildTeardownScript(10350)
        assertTrue(teardownCmds.any { it.contains("-F OMNIPROXY_OUT") })

        // 4. Android TV One-Time LAN Pairing Receiver
        val received = AtomicReference<String>()
        val pairLatch = CountDownLatch(1)
        val server = LanPairingServer { bundle ->
            received.set(bundle)
            pairLatch.countDown()
        }
        server.start()
        try {
            // Wrong pairing code must receive HTTP 403
            val badConn = java.net.URI("http://127.0.0.1:${server.port}/pair?code=wrong").toURL().openConnection() as HttpURLConnection
            badConn.requestMethod = "POST"
            badConn.doOutput = true
            badConn.outputStream.use { it.write("""{"magic":"OMNISYNC1"}""".toByteArray()) }
            assertEquals(403, badConn.responseCode)
            badConn.disconnect()

            // Correct one-time code with OMNISYNC1 bundle must succeed and auto-close server
            val goodPayload = """{"magic":"OMNISYNC1","ciphertext":"abc"}"""
            val goodConn = java.net.URI("http://127.0.0.1:${server.port}/pair").toURL().openConnection() as HttpURLConnection
            goodConn.requestMethod = "POST"
            goodConn.setRequestProperty("X-Omni-Pair-Code", server.pairingCode)
            goodConn.doOutput = true
            goodConn.outputStream.use { it.write(goodPayload.toByteArray()) }
            assertEquals(200, goodConn.responseCode)
            goodConn.disconnect()

            assertTrue(pairLatch.await(3, TimeUnit.SECONDS))
            assertEquals(goodPayload, received.get())
        } finally {
            server.close()
        }
    }

    @Test
    fun quickExitParserHandlesResidentialFormatsIncludingAtAndColonInPassword() {
        val urlStyle = QuickExitParser.parse("socks5://user%40a:p%3Ass@154.12.34.56:10800#%E7%BE%8E%E5%9B%BD%E5%AE%B6%E5%AE%BD")
        assertTrue(urlStyle != null)
        assertEquals("美国家宽", urlStyle?.label)
        assertEquals("154.12.34.56", urlStyle?.host)
        assertEquals(10800, urlStyle?.port)
        assertEquals("user@a", urlStyle?.username)
        assertEquals("p:ss", urlStyle?.password)

        val userPassAtHost = QuickExitParser.parse("myuser:mypass@203.0.113.10:9000")
        assertTrue(userPassAtHost != null)
        assertEquals("203.0.113.10", userPassAtHost?.host)
        assertEquals(9000, userPassAtHost?.port)
        assertEquals("myuser", userPassAtHost?.username)
        assertEquals("mypass", userPassAtHost?.password)

        val hostPortUserPassComplex = QuickExitParser.parse("154.12.34.56:10800:user:p@ss:word")
        assertTrue(hostPortUserPassComplex != null)
        assertEquals("154.12.34.56", hostPortUserPassComplex?.host)
        assertEquals(10800, hostPortUserPassComplex?.port)
        assertEquals("user", hostPortUserPassComplex?.username)
        assertEquals("p@ss:word", hostPortUserPassComplex?.password)

        val noAuth = QuickExitParser.parse("198.51.100.2:1080")
        assertTrue(noAuth != null)
        assertEquals("198.51.100.2", noAuth?.host)
        assertEquals(1080, noAuth?.port)
        assertEquals("", noAuth?.username)
        assertEquals("", noAuth?.password)

        assertEquals(null, QuickExitParser.parse(""))
        assertEquals(null, QuickExitParser.parse("198.51.100.2:99999"))
        assertEquals(null, QuickExitParser.parse("socks5://198.51.100.2:0"))
        assertEquals(null, QuickExitParser.parse("user:pass@198.51.100.2:0"))
        assertEquals(1080, QuickExitParser.parse("socks5://198.51.100.2")?.port)
    }

    @Test
    fun profileCodecV5RoundtripAndV4Compatibility() {
        val original = ProfileData(
            subscription = "vless://uuid@example.com:443#HK-01",
            topologyMode = "single",
            exitHost = "198.51.100.2",
            exitPort = 1080,
            enableUdp = true,
            enableFragment = true,
            blockQuic = false,
            allowInsecureTls = true,
            enableMux = true,
            subscriptionUserinfo = "upload=1073741824; download=2147483648; total=10737418240",
            updateIntervalHours = 12,
        )
        val encodedV5 = ProfileCodec.encode(original)
        val decodedV5 = ProfileCodec.decode(encodedV5)
        assertFalse(decodedV5.blockQuic)
        assertTrue(decodedV5.allowInsecureTls)
        assertTrue(decodedV5.enableMux)
        assertTrue(decodedV5.enableUdp)
        assertEquals(12, decodedV5.updateIntervalHours)

        // Trim the 3 V5 trailing boolean bytes and change version header 5 -> 4
        val simulatedV4 = encodedV5.copyOf(encodedV5.size - 3)
        simulatedV4[3] = 4
        val decodedV4 = ProfileCodec.decode(simulatedV4)
        assertTrue(decodedV4.blockQuic)
        assertFalse(decodedV4.allowInsecureTls)
        assertFalse(decodedV4.enableMux)
        assertTrue(decodedV4.enableUdp)
        assertEquals(12, decodedV4.updateIntervalHours)
    }

    @Test
    fun nodeCatalogPartitioningAndRegionGrouping() {
        val nodes = listOf(
            FrontNode("1", "剩余流量：85.2 GB", "vmess", "127.0.0.1", 80, "", "", "xray", false),
            FrontNode("2", "香港 BGP 01", "vless", "hk1.example.com", 443, "", "", "both", false),
            FrontNode("3", "Japan Tokyo 02", "trojan", "jp2.example.com", 443, "", "", "xray", true),
            FrontNode("4", "新加坡 IEPL", "ss", "sg.example.com", 8388, "", "", "singbox", false),
            FrontNode("5", "IPv6 不可达节点", "vless", "2001:db8::1", 443, "IPV6_LITERAL", "", "both", false),
            FrontNode("6", "美国节点 [受限]", "vmess", "us.example.com", 443, "UNSUPPORTED_TRANSPORT", "", "both", false),
            FrontNode("7", "最新网址：example.com", "vmess", "notice.example.com", 80, "", "", "xray", false),
        )
        val partitioned = NodeCatalog.partitionNodes(nodes)
        assertEquals(listOf("剩余流量：85.2 GB", "最新网址：example.com"), partitioned.infoAnnouncements)
        assertEquals(listOf("2", "3", "4"), partitioned.cleanNodes.map { it.id })
        assertEquals(listOf("5", "6"), partitioned.incompatibleNodes.map { it.id })

        assertEquals(NodeRegion.HK, NodeCatalog.detectNodeRegion("香港 BGP 01"))
        assertEquals(NodeRegion.JP, NodeCatalog.detectNodeRegion("Japan Tokyo 02"))
        assertEquals(NodeRegion.US, NodeCatalog.detectNodeRegion("美国洛杉矶 01"))
        assertEquals(NodeRegion.OTHER, NodeCatalog.detectNodeRegion("实验节点 Alpha"))

        val grouped = NodeCatalog.groupAvailableRegions(partitioned.cleanNodes)
        assertEquals(
            listOf(
                NodeRegion.ALL to 3,
                NodeRegion.HK to 1,
                NodeRegion.JP to 1,
                NodeRegion.SG to 1,
            ),
            grouped,
        )
    }

    @Test
    fun nodeCatalogShieldGearDerivationAndApplication() {
        val base = ProfileData()
        val speed = NodeCatalog.applyShieldGear(base, MobileShieldGear.SPEED)
        assertEquals(MobileShieldGear.SPEED, NodeCatalog.deriveShieldGear(speed))
        assertTrue(speed.enableUdp)
        assertFalse(speed.blockQuic)
        assertFalse(speed.enableFragment)

        val stealth = NodeCatalog.applyShieldGear(base, MobileShieldGear.STEALTH)
        assertEquals(MobileShieldGear.STEALTH, NodeCatalog.deriveShieldGear(stealth))
        assertFalse(stealth.enableUdp)
        assertTrue(stealth.blockQuic)
        assertFalse(stealth.enableFragment)

        val strict = NodeCatalog.applyShieldGear(base, MobileShieldGear.STRICT)
        assertEquals(MobileShieldGear.STRICT, NodeCatalog.deriveShieldGear(strict))
        assertFalse(strict.enableUdp)
        assertTrue(strict.blockQuic)
        assertTrue(strict.enableFragment)

        val custom = strict.copy(enableUdp = true)
        assertEquals(MobileShieldGear.CUSTOM, NodeCatalog.deriveShieldGear(custom))
    }

    @Test
    fun timeoutWithSelfSignedNodeDoesNotSuggestDisablingCertificateChecks() {
        val problem = NodeCatalog.diagnoseMobileFault("PROBE_TIMEOUT", true, false, "single")
        assertEquals(MobileRemedyKind.PICK_FASTEST, problem?.remedyKind)
        assertEquals("响应异常", NodeCatalog.formatPingErrorLabel("PING_HTTP_STATUS"))
    }

    @Test
    fun nodeCatalogQuotaPingLabelsAndFaultDiagnosis() {
        val quota = NodeCatalog.formatQuotaSummary("upload=1073741824; download=2147483648; total=10737418240")
        assertTrue(quota != null)
        assertEquals("3.00", quota?.usedGb)
        assertEquals("10.00", quota?.totalGb)
        assertEquals(30, quota?.percent)

        assertEquals(null, NodeCatalog.formatQuotaSummary(""))
        assertEquals("证书失败", NodeCatalog.formatPingErrorLabel("PING_TLS_FAILED"))
        assertEquals("DNS失败", NodeCatalog.formatPingErrorLabel("PING_DNS_FAILED"))

        val tlsFault = NodeCatalog.diagnoseMobileFault(
            errorCode = "PING_TLS_FAILED",
            hasDeclaredInsecure = true,
            allowInsecureTls = false,
            topologyMode = "single",
        )
        assertEquals(MobileRemedyKind.ENABLE_INSECURE_TLS, tlsFault?.remedyKind)

        val chainTimeout = NodeCatalog.diagnoseMobileFault(
            errorCode = "PROBE_TIMEOUT",
            hasDeclaredInsecure = false,
            allowInsecureTls = false,
            topologyMode = "chain",
        )
        assertEquals(MobileRemedyKind.SWITCH_SINGLE, chainTimeout?.remedyKind)

        val credFault = NodeCatalog.diagnoseMobileFault(
            errorCode = "EXIT_AUTH_INVALID",
            hasDeclaredInsecure = false,
            allowInsecureTls = false,
            topologyMode = "chain",
        )
        assertEquals(MobileRemedyKind.OPEN_EXIT_CONFIG, credFault?.remedyKind)
    }
}
