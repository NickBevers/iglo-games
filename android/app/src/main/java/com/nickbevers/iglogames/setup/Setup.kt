package com.nickbevers.iglogames.setup

import android.content.Context
import com.nickbevers.iglogames.api.GamesClient
import com.nickbevers.iglogames.secure.KeystoreTokenStore
import org.json.JSONObject
import java.net.URI

// JSONObject and SharedPreferences checked in Android SDK sources 36.1 on 2026-12-25.
class Setup private constructor(
    val url: String,
    val fingerprint: String,
    private val token: String,
    val moonlightUuid: String,
    val moonlightAppId: String?,
) {
    internal fun authorizationHeader() = "Bearer $token"

    internal fun encode(): String = JSONObject()
        .put("v", 1)
        .put("url", url)
        .put("fingerprint", fingerprint)
        .put("token", token)
        .put("moonlight_uuid", moonlightUuid)
        .put("moonlight_app_id", moonlightAppId)
        .toString()

    companion object {
        fun parse(json: String): Setup = try {
            val obj = JSONObject(json)
            fun field(name: String) = (obj.get(name) as String).also { require(it.isNotBlank()) }
            require(obj.get("v") == 1)
            val uri = URI(field("url"))
            require(uri.scheme.equals("https", true) && uri.host != null && uri.userInfo == null)
            require(uri.rawPath in listOf("", "/") && uri.query == null && uri.fragment == null)
            require(uri.port == -1 || uri.port in 1..65535)
            val pin = field("fingerprint").lowercase()
            require(pin.matches(Regex("[0-9a-f]{64}")))
            val token = field("token")
            require(token.all { it.code in 33..126 })
            val app = if (obj.has("moonlight_app_id")) field("moonlight_app_id") else null
            require(app == null || (app.matches(Regex("[0-9]+")) && app.toIntOrNull() != null))
            Setup(uri.toString().removeSuffix("/"), pin, token, field("moonlight_uuid"), app)
        } catch (_: Exception) {
            // Parser errors can include the entire QR payload.
            throw IllegalArgumentException("Invalid phone setup.")
        }
    }
}

class SettingsStore(context: Context) {
    private val store = KeystoreTokenStore(context)

    fun read(): Setup? = store.read()?.let {
        try {
            Setup.parse(it)
        } catch (_: IllegalArgumentException) {
            store.clear()
            null
        }
    }

    fun testAndSave(setup: Setup) {
        GamesClient(setup).systems()
        // One encrypted record keeps the token and its destination together.
        store.write(setup.encode())
    }
}
