package com.nickbevers.iglogames.api

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.util.LruCache
import com.nickbevers.iglogames.setup.Setup
import com.nickbevers.iglogames.tls.PinMismatch
import com.nickbevers.iglogames.tls.PinnedTls
import org.json.JSONException
import org.json.JSONObject
import java.io.IOException
import java.net.URL
import java.net.URLEncoder
import javax.net.ssl.HttpsURLConnection

class GamesClient(private val setup: Setup) {
    private val tls = PinnedTls(setup.fingerprint)
    private val base = setup.url + "/api/gaming/tv/v1"

    // BitmapFactory and LruCache checked in Android SDK sources 36.1 on 2026-12-25.
    private val covers by lazy {
        object : LruCache<String, Bitmap>(8 * 1024 * 1024) {
            override fun sizeOf(key: String, value: Bitmap) = value.byteCount
        }
    }

    fun systems(): List<Console> = json("systems").items("systems") {
        Console(it.getString("id"), it.getString("label"), it.getInt("count"))
    }

    fun recent(): List<Game> = json("recent").items("games", ::game)

    fun games(system: String = "", query: String = "", cursor: String = ""): Page {
        val result = json("games?system=${encode(system)}&q=${encode(query)}&cursor=${encode(cursor)}")
        return Page(result.items("games", ::game), result.getString("next_cursor"))
    }

    fun cover(id: String): Bitmap? {
        covers.get(id)?.let { return it }
        val bytes = try {
            request("games/${encode(id)}/cover")
        } catch (e: GamesException) {
            if (e.code == ErrorCode.COVER_MISSING) return null
            throw e
        }
        val options = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        BitmapFactory.decodeByteArray(bytes, 0, bytes.size, options)
        options.inJustDecodeBounds = false
        options.inSampleSize = 1
        while (maxOf(options.outWidth, options.outHeight) / options.inSampleSize > 512) {
            options.inSampleSize *= 2
        }
        return BitmapFactory.decodeByteArray(bytes, 0, bytes.size, options)?.also { covers.put(id, it) }
    }

    fun launch(gameId: String, requestId: String): Launch {
        val body = JSONObject().put("game_id", gameId).put("request_id", requestId)
        val result = json("launches", body)
        return Launch(result.getString("id"), result.getString("app"))
    }

    fun release(id: String) {
        request("launches/${encode(id)}", "DELETE")
    }

    private fun encode(value: String) = URLEncoder.encode(value, "UTF-8").replace("+", "%20")

    private fun game(obj: JSONObject) = Game(
        obj.getString("id"), obj.getString("system_id"), obj.getString("title"), obj.getBoolean("has_cover"),
    )

    private fun <T> JSONObject.items(name: String, parse: (JSONObject) -> T): List<T> {
        val array = getJSONArray(name)
        return List(array.length()) { parse(array.getJSONObject(it)) }
    }

    private fun json(path: String, body: JSONObject? = null): JSONObject {
        val bytes = request(path, if (body == null) "GET" else "POST", body)
        return JSONObject(bytes.decodeToString())
    }

    // HttpURLConnection streaming and redirect controls checked in OpenJDK 17.0.21.1 on 2026-12-25.
    private fun request(path: String, method: String = "GET", body: JSONObject? = null): ByteArray {
        val connection = URL("$base/$path").openConnection() as HttpsURLConnection
        try {
            tls.configure(connection)
            connection.instanceFollowRedirects = false
            connection.useCaches = false
            connection.connectTimeout = 5000
            connection.readTimeout = 5000
            connection.requestMethod = method
            connection.setRequestProperty("Authorization", "Bearer ${setup.token}")
            if (body != null) {
                val bytes = body.toString().encodeToByteArray()
                connection.doOutput = true
                connection.setFixedLengthStreamingMode(bytes.size)
                connection.setRequestProperty("Content-Type", "application/json")
                connection.outputStream.use { it.write(bytes) }
            }
            val status = connection.responseCode
            if (status == 204 && method == "DELETE") return byteArrayOf()
            if (status == 200 && method != "DELETE") return connection.inputStream.use { it.readBytes() }
            val error = connection.errorStream?.use { it.readBytes().decodeToString() }.orEmpty()
            val wire = try {
                JSONObject(error).optString("error")
            } catch (_: JSONException) {
                ""
            }
            val code = ErrorCode.entries.find { it.wire == wire }
                ?: if (status == 401) ErrorCode.UNAUTHORIZED else ErrorCode.UNKNOWN
            throw GamesException(code)
        } catch (e: IOException) {
            if (generateSequence<Throwable>(e) { it.cause }.any { it is PinMismatch }) {
                throw GamesException(ErrorCode.PIN_MISMATCH)
            }
            throw e
        } finally {
            connection.disconnect()
        }
    }
}
