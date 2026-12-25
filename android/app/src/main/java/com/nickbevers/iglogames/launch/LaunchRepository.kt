package com.nickbevers.iglogames.launch

import android.content.Context
import android.content.SharedPreferences
import com.nickbevers.iglogames.api.Game
import com.nickbevers.iglogames.api.GamesClient
import com.nickbevers.iglogames.api.GamesException
import com.nickbevers.iglogames.api.Launch
import org.json.JSONException
import org.json.JSONObject
import java.io.IOException
import java.security.SecureRandom
import java.util.Base64
import javax.net.ssl.SSLException

data class ActiveLaunch(val id: String, val gameId: String, val title: String, val time: Long, val app: String)

internal interface LaunchStore {
    fun read(): String?
    fun write(value: String?)
}

internal class Preferences(private val prefs: SharedPreferences) : LaunchStore {
    override fun read() = prefs.getString("active", null)

    override fun write(value: String?) {
        check(prefs.edit().putString("active", value).commit())
    }
}

class LaunchRepository internal constructor(
    private val client: GamesClient,
    private val store: LaunchStore,
    private val send: (String, String, Boolean) -> Launch = client::launch,
    private val wallTime: () -> Long = System::currentTimeMillis,
    private val now: () -> Long = System::nanoTime,
) {
    constructor(context: Context, client: GamesClient) : this(
        client, Preferences(context.getSharedPreferences("launch", Context.MODE_PRIVATE)),
    )

    private data class Pending(val gameId: String, val requestId: String, val time: Long, val autoSave: Boolean)

    // JSONObject checked in Android 36.1 on 2026-12-25.
    private fun <T> record(parse: JSONObject.() -> T): T? = try {
        store.read()?.let { JSONObject(it).parse() }
    } catch (_: JSONException) {
        store.write(null)
        null
    }

    fun active(): ActiveLaunch? = synchronized(lock) {
        record {
            if (has("requestId")) null else ActiveLaunch(
                getString("id"), getString("gameId"), getString("title"),
                getLong("time"), getString("app"),
            )
        }
    }

    fun launch(game: Game): ActiveLaunch = synchronized(lock) {
        active()?.let { return it }
        // GameCube has no checkpoint support on the host.
        val autoSave = game.systemId != "gc"
        val pending = record { Pending(getString("gameId"), getString("requestId"), getLong("time"), optBoolean("autoSave", false)) }
        val requestId = when {
            pending == null -> newRequest(game.id, autoSave)
            wallTime() - pending.time > 30_000L -> newRequest(game.id, autoSave)
            pending.gameId == game.id -> pending.requestId
            else -> {
                val previous = try {
                    postLaunch(pending.gameId, pending.requestId, pending.autoSave)
                } catch (e: GamesException) {
                    if (e.code.wire == null) throw e
                    null
                }
                if (previous != null) client.release(previous.id)
                newRequest(game.id, autoSave)
            }
        }
        val reply = postLaunch(game.id, requestId, autoSave)
        val time = wallTime()
        store.write(
            JSONObject().put("id", reply.id).put("app", reply.app).put("gameId", game.id)
                .put("title", game.title).put("time", time).toString(),
        )
        ActiveLaunch(reply.id, game.id, game.title, time, reply.app)
    }

    private fun newRequest(gameId: String, autoSave: Boolean): String {
        val bytes = ByteArray(16).also { SecureRandom().nextBytes(it) }
        val id = Base64.getUrlEncoder().withoutPadding().encodeToString(bytes)
        store.write(JSONObject().put("gameId", gameId).put("requestId", id).put("time", wallTime()).put("autoSave", autoSave).toString())
        return id
    }

    private fun postLaunch(gameId: String, requestId: String, autoSave: Boolean): Launch {
        val start = now()
        fun post() = try {
            send(gameId, requestId, autoSave)
        } catch (e: GamesException) {
            // A malformed reply can hide a successful launch. Keep its ID for replay.
            if (e.code.wire != null) store.write(null)
            throw e
        }
        return try {
            post()
        } catch (e: IOException) {
            if (e is GamesException || e is SSLException || now() - start >= 15_000_000_000L) throw e
            post()
        }
    }

    fun release() = synchronized(lock) {
        val launch = active() ?: return@synchronized
        client.release(launch.id)
        store.write(null)
    }

    private companion object {
        val lock = Any()
    }
}
