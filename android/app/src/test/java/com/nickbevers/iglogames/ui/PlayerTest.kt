package com.nickbevers.iglogames.ui

import com.nickbevers.iglogames.handoff.Moonlight
import kotlinx.coroutines.runBlocking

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

class PlayerTest {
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

    private val store = object : LaunchStore {
        var data: String? = null
        override fun read() = data
        override fun write(value: String?) { data = value }
    }
    private val game = Game("one", "gba", "Game", false)

    private fun player(open: (String) -> Unit): Player {
        val repo = LaunchRepository(client, store)
        return Player(repo::active, repo::launch, repo::release, open)
    }

    @Test fun onlyMoonlightFieldsLeaveTheApp() {
        val uuid = setup.getString("moonlight_uuid")
        val expected = mapOf("UUID" to uuid, "AppName" to "Session")
        val shortcut = Moonlight(Setup.parse(setup.toString()), "Session")
        assertEquals("com.limelight/com.limelight.ShortcutTrampoline",
            "${shortcut.packageName}/${shortcut.activity}")
        assertTrue(shortcut.extras == expected)
        setup.put("moonlight_app_id", "42")
        val withId = Moonlight(Setup.parse(setup.toString()), "Session")
        assertTrue(withId.extras == expected + ("AppId" to "42"))
        assertFalse(withId.extras.containsValue(token))
    }

    @Test fun missingMoonlightReleasesOnce() = runBlocking {
        replies.add(200 to """{"id":"run","app":"Session"}""")
        replies.add(204 to "")
        val player = player { throw SecurityException() }
        assertEquals("Install Moonlight from F-Droid, then try again.", player.play(game))
        assertNull(player.restore())
        assertEquals(1, paths.count { it == "DELETE /api/gaming/tv/v1/launches/run" })
    }

    @Test fun failedReleaseKeepsQuitAvailable() = runBlocking {
        replies.add(200 to """{"id":"run","app":"Session"}""")
        replies.add(503 to """{"error":"host_offline"}""")
        val player = player { throw SecurityException() }
        assertEquals("Install Moonlight from F-Droid, then try again.", player.play(game))
        assertEquals("run", player.restore()?.id)
    }

    @Test fun restoreResumeAndQuit() = runBlocking {
        replies.add(200 to """{"id":"run","app":"Session"}""")
        val opened = mutableListOf<String>()
        player { opened.add(it) }.play(game)
        val restored = player { opened.add(it) }
        assertEquals(game.title, restored.restore()?.title)
        restored.play(game)
        assertEquals(1, opened.size)
        restored.play(null)
        assertEquals(listOf("Session", "Session"), opened)
        replies.add(204 to "")
        restored.quit()
        assertNull(restored.restore())
        assertEquals("DELETE /api/gaming/tv/v1/launches/run", paths.last())
        assertEquals(2, paths.size)
    }

    @Test fun busyMessage() = runBlocking {
        replies.add(409 to """{"error":"session_busy"}""")
        try {
            player { fail() }.play(game)
            fail()
        } catch (e: GamesException) {
            assertEquals("A game is running on another screen. Quit it there first.", messageFor(e))
        }
    }

    @Test fun backLeavesSearchInTheSameConsole() {
        assertEquals(Browse("gba"), Browse("gba", "emerald").back())
    }
}
