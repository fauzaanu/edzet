package com.edzet.remote

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.AtomicFile
import java.io.File
import java.security.KeyStore
import java.util.Base64
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec
import org.json.JSONObject

// No editor state, file names, or QR bootstrap key are retained. The resumption
// key is device-scoped; projectId and projectName are optional display hints.
internal class Pairing(
    val origin: String,
    val projectId: String,
    val projectName: String,
    private val resumeKey: ByteArray,
    var mode: String = "",
    var ephemeral: Boolean = TransportKind.fromOrigin(origin) == TransportKind.CLOUDFLARE_QUICK,
    var lanHint: String = "",
) {
    fun snapshot() = Pairing(origin, projectId, projectName, resumeKey.copyOf(), mode, ephemeral, lanHint)
    fun invitation() = Invitation.resume(origin, resumeKey, lanHint)
    fun update(reply: JSONObject, hint: String = lanHint) {
        mode = reply.optString("mode", mode)
        ephemeral = reply.optBoolean("ephemeral", ephemeral || mode == "cloudflare_quick")
        lanHint = lanOrigin(reply.optString("lanHint", hint))
    }
    fun erase() = resumeKey.fill(0)

    fun encode(): ByteArray = JSONObject()
        .put("origin", origin)
        .put("mode", mode).put("ephemeral", ephemeral).put("lanHint", lanHint)
        .put("projectId", projectId)
        .put("projectName", projectName)
        .put("key", Base64.getUrlEncoder().withoutPadding().encodeToString(resumeKey))
        .toString().toByteArray()
}

internal class PairingStore(context: Context) {
    private val file = AtomicFile(File(context.noBackupFilesDir, "edzet-pairing"))
    private val alias = "com.edzet.remote.pairing.v1"

    private fun keystore() = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }

    private fun createKey(): SecretKey {
        val config = KeyGenParameterSpec.Builder(alias,
            KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
            .setKeySize(256)
            .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
            .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
            .build()
        return KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore").run {
            init(config)
            generateKey()
        }
    }

    fun save(pairing: Pairing) {
        val key = keystore().getKey(alias, null) as? SecretKey ?: createKey()
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.ENCRYPT_MODE, key)
        check(cipher.iv.size == 12)
        val plain = pairing.encode()
        val encrypted = try { cipher.doFinal(plain) } finally { plain.fill(0) }
        val stream = file.startWrite()
        try {
            stream.write(cipher.iv)
            stream.write(encrypted)
            file.finishWrite(stream)
        } catch (e: Exception) {
            file.failWrite(stream)
            throw e
        }
    }

    fun load(): Pairing? {
        if (!file.baseFile.exists()) return null
        val key = checkNotNull(keystore().getKey(alias, null))
        val encrypted = file.readFully()
        require(encrypted.size > 28)
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.DECRYPT_MODE, key, GCMParameterSpec(128, encrypted, 0, 12))
        val plain = cipher.doFinal(encrypted, 12, encrypted.size - 12)
        try {
            val obj = JSONObject(plain.decodeToString())
            val origin = obj.getString("origin")
            phoneUrl(origin)
            return Pairing(origin, obj.optString("projectId"), obj.optString("projectName"),
                pairingKey(obj.getString("key"))).apply { update(obj) }
        } finally { plain.fill(0) }
    }

    fun forget() {
        file.delete()
        keystore().deleteEntry(alias)
        check(!file.baseFile.exists())
    }
}
