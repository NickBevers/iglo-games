package com.nickbevers.iglogames

import com.nickbevers.iglogames.api.*
import com.nickbevers.iglogames.launch.LaunchRepository
import com.nickbevers.iglogames.launch.LaunchStore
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

    private val leaf = certificate()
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
    private val setup = JSONObject().put("v", 1).put("url", "https://localhost:${server.localPort}")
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
            """{"games":[{"id":"$id","system_id":"gba","title":"Game","has_cover":false}],"next_cursor":"$cursor"}"""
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

    @Test fun retryAndRestoreThenReleaseOnce() {
        val store = object : LaunchStore {
            var data: String? = null
            override fun read() = data
            override fun write(value: String?) { data = value }
        }
        replies.add(0 to "")
        replies.add(200 to """{"id":"run","app":"Game session"}""")
        val game = Game("one", "gba", "Game", false)
        val active = LaunchRepository(client, store).launch(game)
        val ids = bodies.map { JSONObject(it).getString("request_id") }
        assertEquals(2, ids.size)
        assertEquals(ids.first(), ids.last())
        assertEquals(16, java.util.Base64.getUrlDecoder().decode(ids.first()).size)
        val restored = LaunchRepository(client, store)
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
        for ((key, value) in listOf("v" to 2, "url" to "http://localhost", "fingerprint" to "a".repeat(63))) {
            reject(JSONObject(setup.toString()).put(key, value).toString())
        }
        reject(setup.toString().dropLast(1))
        assertFalse(Setup.parse(setup.toString()).toString().contains(token))
    }
}
