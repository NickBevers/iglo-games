package com.nickbevers.iglogames

import com.nickbevers.iglogames.api.*
import com.nickbevers.iglogames.launch.LaunchRepository
import com.nickbevers.iglogames.launch.Preferences
import android.content.SharedPreferences
import java.lang.reflect.Proxy
import com.nickbevers.iglogames.tls.PinnedTls
import java.net.URL
import java.security.PublicKey
import java.security.cert.Certificate
import javax.net.ssl.HttpsURLConnection
import javax.net.ssl.SSLSession
import javax.net.ssl.SSLException
import com.nickbevers.iglogames.setup.Setup
import kotlin.concurrent.thread
import java.io.IOException
import org.json.JSONObject
import org.junit.After
import org.junit.Assert.*
import org.junit.Before
import org.junit.Test
import java.net.InetAddress
import java.security.KeyStore
import java.security.MessageDigest
import java.security.PrivateKey
import java.security.cert.X509Certificate
import java.util.UUID
import java.util.concurrent.ConcurrentLinkedQueue
import javax.net.ssl.KeyManagerFactory
import javax.net.ssl.SSLContext

// CertAndKeyGen and ServerSocketFactory checked in OpenJDK 17.0.21.1 on 2026-12-25.
private class Identity {
    private val type = Class.forName("sun.security.tools.keytool.CertAndKeyGen")
    private val name = Class.forName("sun.security.x509.X500Name")
    private val generator = type.getConstructor(String::class.java, String::class.java)
        .newInstance("RSA", "SHA256withRSA")
    init {
        type.getMethod("generate", Integer.TYPE).invoke(generator, 2048)
    }

    private fun certificate() = type.getMethod("getSelfCertificate", name, java.lang.Long.TYPE)
        .invoke(generator, name.getConstructor(String::class.java).newInstance("CN=localhost"), 3600L)
        as X509Certificate

    val leaf = certificate()
    fun pin(other: Boolean = false): String {
        val cert = if (other) certificate() else leaf
        return java.util.HexFormat.of().formatHex(MessageDigest.getInstance("SHA-256").digest(cert.encoded))
    }

    fun context(): SSLContext {
        val password = UUID.randomUUID().toString().toCharArray()
        val store = KeyStore.getInstance("PKCS12").apply {
            load(null)
            setKeyEntry("test", this@Identity.type.getMethod("getPrivateKey").invoke(generator) as PrivateKey, password, arrayOf(leaf))
        }
        val factory = KeyManagerFactory.getInstance(KeyManagerFactory.getDefaultAlgorithm())
        factory.init(store, password)
        return SSLContext.getInstance("TLS").apply { init(factory.keyManagers, null, null) }
    }
}

class CatalogTest {
    private val identity = Identity()
    private val server = identity.context().serverSocketFactory.createServerSocket(0, 0, InetAddress.getByName("127.0.0.1"))
    private val token = UUID.randomUUID().toString()
    private val setup = JSONObject().put("v", 1).put("url", "https://127.0.0.1:${server.localPort}")
        .put("token", token).put("fingerprint", identity.pin()).put("moonlight_uuid", UUID.randomUUID().toString())
    private val client = GamesClient(Setup.parse(setup.toString()))
    private val replies = ConcurrentLinkedQueue<Pair<Int, String>>()
    private val paths = ConcurrentLinkedQueue<String>()
    private val bodies = ConcurrentLinkedQueue<String>()

    @Before fun start() {
        thread(isDaemon = true) {
            while (!server.isClosed) {
                try {
                    server.accept().use { socket ->
                        val reader = socket.getInputStream().bufferedReader()
                        val line = reader.readLine() ?: return@use
                        val headers = generateSequence { reader.readLine() }.takeWhile { it.isNotEmpty() }
                            .associate { it.substringBefore(':').lowercase() to it.substringAfter(':').trim() }
                        if (headers["authorization"] != "Bearer $token") return@use
                        paths.add(line.substringBeforeLast(' '))
                        val length = headers["content-length"]?.toInt() ?: 0
                        bodies.add(buildString { repeat(length) { append(reader.read().toChar()) } })
                        val (status, body) = replies.poll() ?: return@use
                        if (status == 0) return@use
                        val response = "HTTP/1.1 $status Test\r\nConnection: close\r\n" +
                            "Content-Length: ${body.length}\r\n\r\n$body"
                        socket.getOutputStream().write(response.encodeToByteArray())
                    }
                } catch (_: IOException) {
                    // A rejected certificate closes the connection during the handshake.
                }
            }
        }
    }

    @After fun stop() = server.close()

    @Test fun bearerAndUnknownFields() {
        replies.add(200 to """{"systems":[{"id":"gba","label":"GBA","count":1,"extra":2}],"future":true}""")
        assertEquals(Console("gba", "GBA", 1), client.systems().single())
        assertEquals("GET /api/gaming/tv/v1/systems", paths.single())
    }

    @Test fun sameKeyWithDifferentCertificateFails() {
        val wrong = GamesClient(Setup.parse(setup.put("fingerprint", identity.pin(true)).toString()))
        assertEquals(ErrorCode.PIN_MISMATCH, assertThrows(GamesException::class.java) { wrong.systems() }.code)
        assertTrue(paths.isEmpty())
    }

    @Test fun stableErrors() {
        val statuses = mapOf(
            ErrorCode.HOST_OFFLINE to 503, ErrorCode.SESSION_BUSY to 409, ErrorCode.GAME_MISSING to 404,
            ErrorCode.UNSUPPORTED_CONSOLE to 422, ErrorCode.CORE_MISSING to 422, ErrorCode.UNAUTHORIZED to 401,
            ErrorCode.INVALID_CURSOR to 400, ErrorCode.COVER_MISSING to 404,
        )
        for ((code, status) in statuses) {
            replies.add(status to """{"error":"${code.name.lowercase()}"}""")
            assertEquals(code, assertThrows(GamesException::class.java) { client.systems() }.code)
        }
    }

    @Test fun cursorRestartsAndStops() {
        fun page(id: String, cursor: String) = 200 to
            """{"games":[{"id":"$id","system_id":"gba","title":"Game","has_cover":false,"future":1}],"next_cursor":"$cursor"}"""
        replies.add(page("old", "next"))
        replies.add(400 to """{"error":"invalid_cursor"}""")
        replies.add(page("new", ""))
        val pager = GamePager(client, "gba", "A&B")
        assertEquals("old", pager.loadNext().single().id)
        assertEquals("new", pager.loadNext().single().id)
        assertFalse(pager.hasMore)
        pager.loadNext()
        val first = "GET /api/gaming/tv/v1/games?system=gba&q=A%26B&cursor="
        assertEquals(listOf(first, first + "next", first), paths.toList())
    }

    private val game = Game("one", "gba", "Game", false)
    private val values = mutableMapOf<String, String?>()

    // SharedPreferences checked in Android 36.1 and Proxy in OpenJDK 17.0.21.1 on 2026-12-25.
    private fun store(): Preferences {
        val type = SharedPreferences::class.java
        val pending = mutableMapOf<String, String?>()
        val fake = Proxy.newProxyInstance(type.classLoader, arrayOf(type, SharedPreferences.Editor::class.java)) {
                proxy, method, args ->
            when (method.name) {
                "getString" -> values[args[0]] ?: args[1]
                "edit" -> proxy
                "putString" -> proxy.also { pending[args[0] as String] = args[1] as String? }
                "commit" -> true.also { values.putAll(pending) }
                else -> error(method.name)
            }
        }
        return Preferences(fake as SharedPreferences)
    }

    @Test fun droppedReplySurvivesRestartAfterBudgetExpires() {
        var ticks = 0L
        val first = LaunchRepository(client, store()) { ticks++ * 15_000_000_000L }
        replies.add(0 to "")
        assertThrows(IOException::class.java) { first.launch(game) }
        assertEquals(1, paths.size)
        val restarted = LaunchRepository(client, store())
        assertNull(restarted.active())
        replies.add(200 to """{"id":"run","app":"Game session"}""")
        val active = restarted.launch(game)
        assertEquals(2, bodies.size)
        assertEquals(bodies.first(), bodies.last())
        assertEquals(active, LaunchRepository(client, store()).active())
    }

    @Test fun busyClearsPendingWithoutRetry() {
        replies.add(409 to """{"error":"session_busy"}""")
        val repository = LaunchRepository(client, store())
        assertEquals(ErrorCode.SESSION_BUSY, assertThrows(GamesException::class.java) { repository.launch(game) }.code)
        assertEquals(1, paths.size)
        assertNull(store().read())
    }

    private val success = 200 to """{"id":"run","app":"Game session"}"""

    private fun dropReply(time: Long): String {
        var ticks = 0L
        val repo = LaunchRepository(client, store(), wallTime = { time }) { ticks++ * 15_000_000_000L }
        replies.add(0 to "")
        assertThrows(IOException::class.java) { repo.launch(game) }
        return JSONObject(bodies.single()).getString("request_id")
    }

    @Test fun launchAsksForTheCheckpoint() {
        replies.add(success)
        LaunchRepository(client, store()).launch(game)
        assertEquals(true, JSONObject(bodies.single()).getBoolean("auto_save"))
    }

    @Test fun gameCubeLaunchSkipsTheCheckpoint() {
        replies.add(success)
        LaunchRepository(client, store()).launch(game.copy(systemId = "gc"))
        assertEquals(false, JSONObject(bodies.single()).getBoolean("auto_save"))
    }

    @Test fun replayOfAnotherGameKeepsItsCheckpointChoice() {
        var ticks = 0L
        val repo = LaunchRepository(client, store(), wallTime = { 1000 }) { ticks++ * 15_000_000_000L }
        replies.add(0 to "")
        assertThrows(IOException::class.java) { repo.launch(game.copy(id = "cube", systemId = "gc")) }
        replies.add(success)
        replies.add(204 to "")
        replies.add(success)
        LaunchRepository(client, store(), wallTime = { 2000 }).launch(game)
        assertEquals(false, JSONObject(bodies.elementAt(1)).getBoolean("auto_save"))
        assertEquals(true, JSONObject(bodies.last()).getBoolean("auto_save"))
    }

    @Test fun switchingGamesReplaysThenReleases() {
        dropReply(1000)
        replies.add(success)
        replies.add(204 to "")
        replies.add(success)
        LaunchRepository(client, store(), wallTime = { 2000 }).launch(game.copy(id = "two"))
        val post = "POST /api/gaming/tv/v1/launches"
        assertEquals(listOf(post, post, "DELETE /api/gaming/tv/v1/launches/run", post), paths.toList())
        assertEquals(bodies.first(), bodies.elementAt(1))
        assertEquals("two", JSONObject(bodies.last()).getString("game_id"))
    }

    @Test fun switchingGamesContinuesAfterDefiniteError() {
        dropReply(1000)
        replies.add(409 to """{"error":"session_busy"}""")
        replies.add(success)
        val repo = LaunchRepository(client, store(), wallTime = { 2000 })
        assertEquals("two", repo.launch(game.copy(id = "two")).gameId)
        assertEquals(3, paths.size)
        assertEquals(bodies.first(), bodies.elementAt(1))
    }

    @Test fun expiredRequestGetsFreshIdWithoutBusyError() {
        val stale = dropReply(1000)
        val repo = LaunchRepository(client, store(), wallTime = { 31_001 }, send = { gameId, id, autoSave ->
            replies.add(if (id == stale) 409 to """{"error":"session_busy"}""" else success)
            client.launch(gameId, id, autoSave)
        })
        assertEquals("run", repo.launch(game).id)
        assertNotEquals(stale, JSONObject(bodies.last()).getString("request_id"))
    }

    @Test fun corruptRecordIsCleared() {
        store().write("{")
        assertNull(LaunchRepository(client, store()).active())
        assertNull(store().read())
    }

    private fun assertPendingReplay() {
        val original = bodies.single()
        assertEquals(JSONObject(original).getString("request_id"), JSONObject(store().read()!!).getString("requestId"))
        replies.add(success)
        LaunchRepository(client, store()).launch(game)
        assertEquals(listOf(original, original), bodies.toList())
    }

    @Test fun sslFailureStopsAfterOneAttemptAndKeepsRequest() {
        replies.add(success)
        val repository = LaunchRepository(client, store(), send = { gameId, id, autoSave ->
            client.launch(gameId, id, autoSave)
            throw SSLException("Connection failed")
        })
        assertThrows(SSLException::class.java) { repository.launch(game) }
        assertPendingReplay()
    }

    @Test fun malformedSuccessKeepsRequest() {
        replies.add(200 to "{}")
        assertThrows(GamesException::class.java) { LaunchRepository(client, store()).launch(game) }
        assertPendingReplay()
    }

    // URL, Certificate, Proxy and SSLSession checked in OpenJDK 17.0.21.1 on 2026-12-25.
    @Test fun verifierAcceptsOnlyPinnedLeaf() {
        val tls = PinnedTls(identity.pin())
        fun verifier() = (URL("https://127.0.0.1").openConnection() as HttpsURLConnection)
            .also(tls::configure).hostnameVerifier
        val check = verifier()
        assertSame(check, verifier())
        fun accepts(vararg chain: Certificate): Boolean {
            val type = SSLSession::class.java
            val session = Proxy.newProxyInstance(type.classLoader, arrayOf(type)) { _, method, _ ->
                require(method.name == "getPeerCertificates")
                chain
            } as SSLSession
            return check.verify("localhost", session)
        }
        val other = object : Certificate("other") {
            override fun getEncoded() = identity.leaf.encoded
            override fun getPublicKey() = identity.leaf.publicKey
            override fun verify(key: PublicKey) = error("Unexpected verification")
            override fun verify(key: PublicKey, sigProvider: String) = error("Unexpected verification")
            override fun toString() = "other"
        }
        assertFalse(accepts())
        assertFalse(accepts(other))
        assertFalse(accepts(Identity().leaf))
        assertTrue(accepts(identity.leaf))
    }

    @Test fun emptyUnauthorizedAndMissingCover() {
        replies.add(401 to "")
        assertEquals(ErrorCode.UNAUTHORIZED, assertThrows(GamesException::class.java) { client.games() }.code)
        replies.add(404 to """{"error":"cover_missing"}""")
        assertNull(client.cover(game.id))
    }

    @Test fun badAndOversizedRepliesAreUnknown() {
        fun unknown(block: () -> Unit) {
            assertEquals(ErrorCode.UNKNOWN, assertThrows(GamesException::class.java) { block() }.code)
        }
        replies.add(200 to "{")
        unknown { client.games() }
        replies.add(200 to """{"systems":[{}]}""")
        unknown { client.systems() }
        replies.add(200 to "{}")
        unknown { client.launch(game.id, "request", true) }
        replies.add(200 to """{"games":[]}""" + " ".repeat(256 * 1024))
        unknown { client.recent() }
        replies.add(200 to "x".repeat(2 * 1024 * 1024 + 1))
        unknown { client.cover(game.id) }
    }

    @Test fun retryAndRestoreThenReleaseOnce() {
        replies.add(0 to "")
        replies.add(200 to """{"id":"run","app":"Game session","future":1}""")
        val active = LaunchRepository(client, store()).launch(game)
        val ids = bodies.map { JSONObject(it).getString("request_id") }
        assertEquals(2, ids.size)
        assertEquals(ids.first(), ids.last())
        assertEquals(16, java.util.Base64.getUrlDecoder().decode(ids.first()).size)
        val restored = LaunchRepository(client, store())
        assertEquals(active, restored.active())
        assertEquals(active, restored.launch(game))
        replies.add(204 to "")
        restored.release()
        restored.release()
        assertNull(restored.active())
        assertEquals("DELETE /api/gaming/tv/v1/launches/run", paths.last())
        assertEquals(3, paths.size)
    }

    @Test fun rejectsBadSetupWithoutEchoingInput() {
        fun reject(json: String) {
            val error = assertThrows(IllegalArgumentException::class.java) { Setup.parse(json) }
            assertFalse(error.toString().contains(token))
            assertNull(error.cause)
        }
        for (key in setup.keys()) {
            reject(JSONObject(setup.toString()).apply { remove(key) }.toString())
        }
        for ((key, value) in listOf(
            "v" to 2, "v" to 0, "v" to "1", "moonlight_app_id" to "123x",
            "url" to "http://localhost", "url" to "https://localhost/games",
            "url" to "https://user@localhost", "url" to "https://localhost?q=1",
            "fingerprint" to "a".repeat(63), "fingerprint" to "a".repeat(65),
            "fingerprint" to "g".repeat(64),
        )) {
            reject(JSONObject(setup.toString()).put(key, value).toString())
        }
        assertEquals("a".repeat(64), Setup.parse(setup.put("fingerprint", "A".repeat(64)).toString()).fingerprint)
        reject(setup.toString().dropLast(1))
        assertFalse(Setup.parse(setup.toString()).toString().contains(token))
    }
}
