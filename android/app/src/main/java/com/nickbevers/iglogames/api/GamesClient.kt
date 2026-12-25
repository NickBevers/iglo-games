package com.nickbevers.iglogames.api

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.util.LruCache
import com.nickbevers.iglogames.setup.Setup
import com.nickbevers.iglogames.tls.PinMismatch
import com.nickbevers.iglogames.tls.PinnedTls
import org.json.JSONException
import org.json.JSONObject
import java.io.ByteArrayOutputStream
import java.io.InputStream
import java.io.IOException
import java.net.URL
import java.net.URLEncoder
import javax.net.ssl.HttpsURLConnection
import javax.net.ssl.SSLPeerUnverifiedException

private const val JSON_LIMIT = 256 * 1024
private const val COVER_LIMIT = 2 * 1024 * 1024

class GamesClient(private val setup: Setup) {
    private val tls = PinnedTls(setup.fingerprint)
    private val base = setup.url + "/api/gaming/tv/v1"

    // BitmapFactory and LruCache checked in Android SDK sources 36.1 on 2026-12-25.
    // Lazy.isInitialized checked in Kotlin 2.2.21 on 2026-12-25.
    private val covers = lazy {
        object : LruCache<String, Bitmap>(8 * 1024 * 1024) {
            override fun sizeOf(key: String, value: Bitmap) = value.byteCount
        }
    }

    fun systems(): List<Console> = json("systems") { result ->
        result.items("systems") {
            Console(it.getString("id"), it.getString("label"), it.getInt("count"))
        }
    }

    fun recent(): List<Game> = json("recent") { it.items("games", ::game) }

    fun games(system: String = "", query: String = "", cursor: String = ""): Page {
        return json("games?system=${encode(system)}&q=${encode(query)}&cursor=${encode(cursor)}") { result ->
            Page(result.items("games", ::game), result.getString("next_cursor"))
        }
    }

    fun cover(id: String): Bitmap? {
        if (covers.isInitialized()) covers.value.get(id)?.let { return it }
        val bytes = try {
            request("games/${encode(id)}/cover", limit = COVER_LIMIT)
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
        return BitmapFactory.decodeByteArray(bytes, 0, bytes.size, options)?.also { covers.value.put(id, it) }
    }

    fun launch(gameId: String, requestId: String, autoSave: Boolean): Launch {
        // Ask for the same once a minute checkpoint as the TV. The host only writes it to
        // .state.iglo-auto and never loads it at start, so the in-game save stays the real one.
        val body = JSONObject().put("game_id", gameId).put("request_id", requestId).put("auto_save", autoSave)
        return json("launches", body) { Launch(it.getString("id"), it.getString("app")) }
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

    private fun <T> json(path: String, body: JSONObject? = null, parse: (JSONObject) -> T): T = try {
        val bytes = request(path, if (body == null) "GET" else "POST", body)
        parse(JSONObject(bytes.decodeToString()))
    } catch (_: JSONException) {
        throw GamesException(ErrorCode.UNKNOWN)
    }

    // Stream reads checked in OpenJDK 17.0.21.1 on 2026-12-25.
    private fun InputStream.bounded(limit: Int): ByteArray {
        val out = ByteArrayOutputStream()
        val buffer = ByteArray(8192)
        while (true) {
            val count = read(buffer, 0, minOf(buffer.size, limit - out.size() + 1))
            if (count < 0) return out.toByteArray()
            if (out.size() + count > limit) throw GamesException(ErrorCode.UNKNOWN)
            out.write(buffer, 0, count)
        }
    }

    // HttpURLConnection streaming and redirect controls checked in OpenJDK 17.0.21.1 on 2026-12-25.
    private fun request(path: String, method: String = "GET", body: JSONObject? = null, limit: Int = JSON_LIMIT): ByteArray {
        val connection = URL("$base/$path").openConnection() as HttpsURLConnection
        try {
            tls.configure(connection)
            connection.instanceFollowRedirects = false
            connection.useCaches = false
            connection.connectTimeout = 5000
            connection.readTimeout = 5000
            connection.requestMethod = method
            connection.setRequestProperty("Authorization", setup.authorizationHeader())
            if (body != null) {
                val bytes = body.toString().encodeToByteArray()
                connection.doOutput = true
                connection.setFixedLengthStreamingMode(bytes.size)
                connection.setRequestProperty("Content-Type", "application/json")
                connection.outputStream.use { it.write(bytes) }
            }
            val status = connection.responseCode
            if (status == 204 && method == "DELETE") return byteArrayOf()
            if (status == 200 && method != "DELETE") return connection.inputStream.use { it.bounded(limit) }
            val error = connection.errorStream?.use { it.bounded(JSON_LIMIT).decodeToString() }.orEmpty()
            val wire = try {
                JSONObject(error).optString("error")
            } catch (_: JSONException) {
                ""
            }
            val code = ErrorCode.entries.find { it.wire == wire }
                ?: if (status == 401) ErrorCode.UNAUTHORIZED else ErrorCode.UNKNOWN
            throw GamesException(code)
        } catch (e: IOException) {
            if (generateSequence<Throwable>(e) { it.cause }.any { it is PinMismatch || it is SSLPeerUnverifiedException }) {
                throw GamesException(ErrorCode.PIN_MISMATCH)
            }
            throw e
        } finally {
            connection.disconnect()
        }
    }
}
