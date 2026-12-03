package dev.chaindesk.core

object NativeBridge {
    init {
        System.loadLibrary("chaindesk_jni")
    }

    external fun selfCheck(): String
    external fun validateFixture(data: ByteArray): Boolean
    external fun start(data: ByteArray, tunFd: Int, networkHandle: Long, callbacks: PlatformCallbacks): Long
    external fun stop(sessionId: Long): Boolean
    external fun blockSockets(sessionId: Long)
    external fun cancelProbe(sessionId: Long)
    external fun activate(sessionId: Long): Boolean
    external fun importSubscription(data: ByteArray): ByteArray
    external fun importRemote(data: ByteArray): ByteArray
    external fun batchPing(data: ByteArray): ByteArray
    external fun encodeQr(data: ByteArray): ByteArray
    external fun decodeQr(data: ByteArray): ByteArray
    external fun exportUri(data: ByteArray): ByteArray
    external fun compileChain(data: ByteArray): ByteArray
    external fun compileOmni(data: ByteArray): ByteArray
    external fun startChain(data: ByteArray, tunFd: Int, networkHandle: Long, callbacks: PlatformCallbacks): Long
    external fun startOmni(data: ByteArray, tunFd: Int, networkHandle: Long, callbacks: PlatformCallbacks): ByteArray
    external fun probe(sessionId: Long, data: ByteArray): ByteArray
    external fun probeUnlock(data: ByteArray): ByteArray
    external fun sealSync(data: ByteArray): ByteArray
    external fun openSync(data: ByteArray): ByteArray
    external fun setPerAppPolicy(data: ByteArray): ByteArray
    external fun ruleManifest(): ByteArray
    external fun setRulesDirectory(data: ByteArray): ByteArray
    external fun updateSignedRules(data: ByteArray): ByteArray
    external fun trimMemory()
    external fun resetConnections()
}
