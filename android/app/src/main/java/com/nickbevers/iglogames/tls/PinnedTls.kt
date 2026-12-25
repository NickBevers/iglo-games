package com.nickbevers.iglogames.tls

import java.security.MessageDigest
import java.security.cert.CertificateException
import java.security.cert.X509Certificate
import javax.net.ssl.HttpsURLConnection
import javax.net.ssl.SSLContext
import javax.net.ssl.SSLPeerUnverifiedException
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
        if (!matches(leaf)) throw PinMismatch()
    }

    private fun matches(leaf: X509Certificate): Boolean {
        val hash = MessageDigest.getInstance("SHA-256").digest(leaf.encoded)
        return hash.joinToString("") { "%02x".format(it) } == pin
    }

    fun configure(connection: HttpsURLConnection) {
        connection.sslSocketFactory = factory
        // SSLSession and HttpsURLConnection checked in OpenJDK 17.0.21.1 on 2026-12-25.
        connection.hostnameVerifier = javax.net.ssl.HostnameVerifier { _, session ->
            try {
                val leaf = session.peerCertificates.firstOrNull() as? X509Certificate
                leaf != null && matches(leaf)
            } catch (_: SSLPeerUnverifiedException) {
                false
            } catch (_: CertificateException) {
                false
            }
        }
    }
}
