package com.nickbevers.iglogames.tls

import java.security.MessageDigest
import java.security.cert.CertificateException
import java.security.cert.X509Certificate
import javax.net.ssl.HttpsURLConnection
import javax.net.ssl.SSLContext
import javax.net.ssl.X509TrustManager

internal class PinMismatch : CertificateException()

// Iglo Music d0a0173 checked 2026-12-25. Games pins the whole leaf certificate.
internal class PinnedTls(private val pin: String) : X509TrustManager {
    private val factory = SSLContext.getInstance("TLS").apply {
        init(null, arrayOf(this@PinnedTls), null)
    }.socketFactory

    override fun getAcceptedIssuers(): Array<X509Certificate> = emptyArray()

    override fun checkClientTrusted(chain: Array<out X509Certificate>?, authType: String?) {
        throw CertificateException("Client certificates are not supported.")
    }

    override fun checkServerTrusted(chain: Array<out X509Certificate>?, authType: String?) {
        val leaf = chain?.firstOrNull() ?: throw PinMismatch()
        val hash = MessageDigest.getInstance("SHA-256").digest(leaf.encoded)
        if (hash.joinToString("") { "%02x".format(it) } != pin) throw PinMismatch()
    }

    fun configure(connection: HttpsURLConnection) {
        connection.sslSocketFactory = factory
    }
}
