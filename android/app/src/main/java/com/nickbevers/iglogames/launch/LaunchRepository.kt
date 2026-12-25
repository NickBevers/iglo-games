package com.nickbevers.iglogames.launch

import android.content.Context
import com.nickbevers.iglogames.api.Game
import com.nickbevers.iglogames.api.GamesClient
import com.nickbevers.iglogames.api.GamesException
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

private class Preferences(context: Context) : LaunchStore {
    private val prefs = context.getSharedPreferences("launch", Context.MODE_PRIVATE)

    override fun read() = prefs.getString("active", null)

    override fun write(value: String?) {
        check(prefs.edit().putString("active", value).commit())
    }
}

class LaunchRepository internal constructor(private val client: GamesClient, private val store: LaunchStore) {
    constructor(context: Context, client: GamesClient) : this(client, Preferences(context))

    fun active(): ActiveLaunch? = store.read()?.let {
        val obj = JSONObject(it)
        ActiveLaunch(
            obj.getString("id"), obj.getString("gameId"), obj.getString("title"),
            obj.getLong("time"), obj.getString("app"),
        )
    }

    fun launch(game: Game): ActiveLaunch = synchronized(lock) {
        active()?.let { return it }
        val bytes = ByteArray(16).also { SecureRandom().nextBytes(it) }
        val requestId = Base64.getUrlEncoder().withoutPadding().encodeToString(bytes)
        val start = System.nanoTime()
        val reply = try {
            client.launch(game.id, requestId)
        } catch (e: IOException) {
            if (e is GamesException || e is SSLException || System.nanoTime() - start >= 15_000_000_000L) throw e
            client.launch(game.id, requestId)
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
