package dev.chaindesk.android.omni

import dev.chaindesk.android.AppState
import dev.chaindesk.android.profile.DeepLinkAction
import dev.chaindesk.android.profile.DeepLinkParser
import dev.chaindesk.android.profile.FrontNode
import dev.chaindesk.android.profile.NodeCatalog
import dev.chaindesk.android.profile.ProfileData
import dev.chaindesk.android.session.SessionPhase
import dev.chaindesk.android.session.SessionState
import dev.chaindesk.android.ui.ConnectionAction
import dev.chaindesk.android.ui.ProfileEditor
import dev.chaindesk.android.ui.connectionAction
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class MobileWorkflowTest {
    private val node = FrontNode("a", "Tokyo", "ss", "example.org", 443, "", "{}")
    private val profile = ProfileData(selectedFrontId = "a", topologyMode = "single")
    private val app = AppState(profile = profile, nodes = listOf(node), loaded = true)
    private val ready = SessionState(phase = SessionPhase.Ready)

    @Test
    fun onlySuccessfulMeasurementsFromEligibleNodesCanWin() {
        val nodes = listOf(
            node, node.copy(id = "b"), node.copy(id = "c", name = "剩余流量"),
            node.copy(id = "d", rejection = "UNSUPPORTED"), node.copy(id = "e"),
        )
        val delays = mapOf(
            "a" to NodeCatalog.checkedDelay(5, false, "PING_HTTP_STATUS"),
            "b" to 32L, "c" to 1L, "d" to 2L, "e" to 3L,
        )
        assertEquals(-1L, delays["a"])
        assertEquals(-1L, NodeCatalog.checkedDelay(12, false, ""))
        assertEquals(-1L, NodeCatalog.checkedDelay(0, true, ""))
        assertEquals(-1L, NodeCatalog.checkedDelay(7, true, "PING_TIMEOUT"))
        assertEquals(19L, NodeCatalog.checkedDelay(19, true, ""))
        assertEquals("b", NodeCatalog.fastest(nodes, setOf("e"), delays)?.id)
        assertNull(NodeCatalog.fastest(nodes, setOf("e", "b"), delays))
        assertNull(NodeCatalog.fastest(nodes, emptySet(), emptyMap()))
    }

    @Test
    fun nextActionRespectsConfigurationAndCanRecoverWhenAllNodesAreExcluded() {
        assertEquals(ConnectionAction.Import, connectionAction(AppState(loaded = true), ready))
        assertEquals(ConnectionAction.Connect, connectionAction(app, ready))
        val chain = profile.copy(topologyMode = "chain")
        assertEquals(ConnectionAction.SetExit, connectionAction(app.copy(profile = chain), SessionState()))
        val auth = chain.copy(exitHost = "exit.example", exitAuthenticationRequired = true)
        assertEquals(ConnectionAction.SetExit, connectionAction(app.copy(profile = auth), ready))
        val complete = auth.copy(exitUsername = "user", exitPassword = "pass")
        assertEquals(ConnectionAction.Connect, connectionAction(app.copy(profile = complete), ready))
        assertEquals(ConnectionAction.Settings, connectionAction(app.copy(profile = complete), SessionState()))
        assertEquals(ConnectionAction.Settings, connectionAction(app.copy(profile = profile.copy(excludedFrontIds = setOf("a"))), ready))
        assertEquals(ConnectionAction.Choose, connectionAction(app.copy(profile = profile.copy(selectedFrontId = "")), ready))
    }

    @Test
    fun activeAndPendingSessionsAlwaysHaveAnExitEvenWhileBusy() {
        val busy = AppState(loaded = false, busy = true)
        for (phase in listOf(SessionPhase.Connecting, SessionPhase.Probing)) {
            assertEquals(ConnectionAction.Cancel, connectionAction(busy, SessionState(phase)))
        }
        for (phase in listOf(SessionPhase.Connected, SessionPhase.Degraded, SessionPhase.RecoveryRequired)) {
            assertEquals(ConnectionAction.Disconnect, connectionAction(busy, SessionState(phase, tunCaptured = true)))
        }
        assertEquals(ConnectionAction.Stopping, connectionAction(app, SessionState(SessionPhase.Disconnecting)))
        assertEquals(ConnectionAction.Retry, connectionAction(app, SessionState(SessionPhase.RecoveryRequired)))
    }

    @Test
    fun editedSettingsStayDirtyUntilSavedOrDiscarded() {
        val editor = ProfileEditor()
        editor.load(profile, 1)
        assertEquals(false, editor.hasChanges)
        editor.portInput = "70000"
        editor.update(profile.copy(topologyMode = "chain", exitHost = "exit.example"))
        editor.load(profile, 1)
        assertEquals(true, editor.hasChanges)
        assertNull(editor.validatedProfile())
        assertEquals("EXIT_PORT_INVALID", editor.errorCode)
        editor.portInput = "1081"
        assertNull(editor.errorCode)
        editor.discardChanges()
        assertEquals(false, editor.hasChanges)
        assertEquals("1080", editor.portInput)
        assertNull(editor.errorCode)
        assertEquals(profile, editor.draft)
        editor.portInput = "1081"
        assertEquals(true, editor.hasChanges)
        editor.load(profile.copy(exitPort = 1081), 2)
        assertEquals(false, editor.hasChanges)
    }

    @Test
    fun qrAndClipboardUseTheSameHttpsAndShareUriRules() {
        val link = "https://example.org/sub?token=a%2Bb"
        assertEquals(DeepLinkAction.ImportRemoteSubscription(link, null), DeepLinkParser.parse(" $link\n"))
        assertEquals(DeepLinkAction.ImportRemoteSubscription("https://example.org/sub", null),
            DeepLinkParser.parse("omniproxy://install?url=https%3A%2F%2Fexample.org%2Fsub"))
        val share = "ss://example@example.org:443#test"
        assertEquals(DeepLinkAction.ImportRawShareUri(share), DeepLinkParser.parse(share))
        assertNull(DeepLinkParser.parse("http://example.org/sub"))
    }
}
