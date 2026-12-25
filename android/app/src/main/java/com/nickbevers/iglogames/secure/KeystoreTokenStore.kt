package com.nickbevers.iglogames.secure

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyPermanentlyInvalidatedException
import android.security.keystore.KeyProperties
import android.util.Base64
import java.io.IOException
import java.security.GeneralSecurityException
import java.security.KeyStore
import java.security.ProviderException
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

// Adapted from Iglo Music d0a0173. Checked 2026-12-25.
class KeystoreTokenStore(
    context: Context,
    prefsName: String = "library_token",
    private val keyAlias: String = "iglo_games_library_token",
    private val tokenDescription: String = "library token",
) {
    private val preferences = context.getSharedPreferences(prefsName, Context.MODE_PRIVATE)

    fun read(): String? = synchronized(lock) {
        if (!preferences.contains(CIPHERTEXT) && !preferences.contains(IV)) return@synchronized null
        val token = decrypt()
        if (token == null) clear()
        token
    }

    private fun decrypt(): String? {
        return try {
            val ciphertext = preferences.getString(CIPHERTEXT, null) ?: return null
            val iv = preferences.getString(IV, null) ?: return null
            val key = keyStore().getKey(keyAlias, null) as? SecretKey ?: return null
            val cipher = Cipher.getInstance(TRANSFORMATION)
            cipher.init(Cipher.DECRYPT_MODE, key, GCMParameterSpec(128, decode(iv)))
            cipher.doFinal(decode(ciphertext)).toString(Charsets.UTF_8)
        } catch (_: GeneralSecurityException) {
            null
        } catch (_: IOException) {
            null
        } catch (_: ProviderException) {
            null
        } catch (_: IllegalArgumentException) {
            null
        } catch (_: ClassCastException) {
            null
        }
    }

    fun write(token: String) {
        synchronized(lock) {
            try {
                val cipher = encryptionCipher()
                val ciphertext = cipher.doFinal(token.toByteArray(Charsets.UTF_8))
                val saved = preferences.edit()
                    .putString(CIPHERTEXT, encode(ciphertext))
                    .putString(IV, encode(cipher.iv))
                    .commit()
                check(saved)
            } catch (_: Exception) {
                throw IllegalStateException("Could not save the $tokenDescription.")
            }
        }
    }

    internal fun clear(): Boolean = synchronized(lock) {
        preferences.edit().remove(CIPHERTEXT).remove(IV).commit()
    }

    private fun keyStore(): KeyStore = KeyStore.getInstance(PROVIDER).apply { load(null) }

    private fun encryptionCipher(): Cipher {
        val store = keyStore()
        val key = store.getKey(keyAlias, null) as? SecretKey ?: generateKey()
        return try {
            Cipher.getInstance(TRANSFORMATION).apply { init(Cipher.ENCRYPT_MODE, key) }
        } catch (_: KeyPermanentlyInvalidatedException) {
            store.deleteEntry(keyAlias)
            Cipher.getInstance(TRANSFORMATION).apply { init(Cipher.ENCRYPT_MODE, generateKey()) }
        }
    }

    private fun generateKey(): SecretKey {
        val generator = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, PROVIDER)
        val spec = KeyGenParameterSpec.Builder(
            keyAlias,
            KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT,
        )
            .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
            .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
            .setKeySize(256)
            .build()
        generator.init(spec)
        return generator.generateKey()
    }

    private fun encode(bytes: ByteArray): String = Base64.encodeToString(bytes, Base64.NO_WRAP)
    private fun decode(value: String): ByteArray = Base64.decode(value, Base64.NO_WRAP)

    private companion object {
        val lock = Any()
        const val PROVIDER = "AndroidKeyStore"
        const val TRANSFORMATION = "AES/GCM/NoPadding"
        const val CIPHERTEXT = "ciphertext"
        const val IV = "iv"
    }
}
