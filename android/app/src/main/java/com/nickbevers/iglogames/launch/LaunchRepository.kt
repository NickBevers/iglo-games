package com.nickbevers.iglogames.launch

import android.content.Context
import android.content.SharedPreferences
import com.nickbevers.iglogames.api.Game
import com.nickbevers.iglogames.api.GamesClient
import com.nickbevers.iglogames.api.GamesException
import com.nickbevers.iglogames.api.Launch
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
    private val send: (String, String) -> Launch = client::launch,
    private val now: () -> Long = System::nanoTime,
) {
    constructor(context: Context, client: GamesClient) : this(
        client, Preferences(context.getSharedPreferences("launch", Context.MODE_PRIVATE)),
    )

    private fun record() = store.read()?.let { JSONObject(it) }

    fun active(): ActiveLaunch? = record()?.toActive()

    private fun JSONObject.toActive(): ActiveLaunch? {
        if (has("requestId")) return null
        return ActiveLaunch(
            getString("id"), getString("gameId"), getString("title"),
            getLong("time"), getString("app"),
        )
    }

    fun launch(game: Game): ActiveLaunch = synchronized(lock) {
        val pending = record()
        pending?.toActive()?.let { return it }
        val requestId = if (pending != null && pending.getString("gameId") == game.id) {
            pending.getString("requestId")
        } else {
            val bytes = ByteArray(16).also { SecureRandom().nextBytes(it) }
            val id = Base64.getUrlEncoder().withoutPadding().encodeToString(bytes)
            store.write(JSONObject().put("gameId", game.id).put("requestId", id).toString())
            id
        }
        val start = now()
        fun post() = try {
            send(game.id, requestId)
        } catch (e: GamesException) {
            // A malformed reply can hide a successful launch. Keep its ID for replay.
            if (e.code.wire != null) store.write(null)
            throw e
        }
        val reply = try {
            post()
        } catch (e: IOException) {
            if (e is GamesException || e is SSLException || now() - start >= 15_000_000_000L) throw e
            post()
        }
        val time = System.currentTimeMillis()
        store.write(
            JSONObject().put("id", reply.id).put("app", reply.app).put("gameId", game.id)
                .put("title", game.title).put("time", time).toString(),
        )
        ActiveLaunch(reply.id, game.id, game.title, time, reply.app)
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
