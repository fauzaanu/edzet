package com.edzet.remote

import java.net.URI
import java.nio.ByteBuffer
import java.security.SecureRandom
import java.util.Base64
import javax.crypto.Cipher
import javax.crypto.Mac
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.SecretKeySpec
import okhttp3.Request
import okio.ByteString.Companion.toByteString

internal const val MAX_MESSAGE = 1 shl 20

// A QR code is untrusted input. Do not interpret a scanned URL as a
// deep link, route it to another app, or resolve names to validate a LAN IP.
internal class Invitation private constructor(val endpoint: String, val key: ByteArray) {
    companion object {
        fun resume(origin: String, key: ByteArray) = Invitation(phoneUrl(origin), key.copyOf())

        fun parse(payload: String): Invitation {
            require(payload.length <= 2200)
            val fields = payload.split('\n')
            require(fields.size == 3 && fields[0] == "edzet-remote-v1")
            return Invitation(phoneUrl(fields[1]), pairingKey(fields[2]))
        }
    }
}

private fun localHost(host: String): Boolean {
    if (host == "localhost") return true
    val octets = host.split('.').map {
        val value = it.toIntOrNull() ?: return false
        if (value !in 0..255 || it != value.toString()) return false
        value
    }
    return octets.size == 4 && (octets[0] == 127 || octets[0] == 10 ||
        (octets[0] == 172 && octets[1] in 16..31) ||
        (octets[0] == 192 && octets[1] == 168))
}

internal fun phoneUrl(base: String): String {
    require(base.length in 1..2048)
    val uri = URI(base)
    val host = requireNotNull(uri.host)
    require(uri.scheme == "wss" || (uri.scheme == "ws" && uri.port > 0 && localHost(host)))
    require(host.isNotBlank() && uri.port != 0 && uri.port <= 65535)
    require(!uri.rawAuthority.endsWith(":"))
    require(uri.userInfo == null && uri.query == null && uri.fragment == null)
    require(uri.path.isEmpty() || uri.rawPath == "/")
    val endpoint = base.removeSuffix("/") + "/v1/phone"
    // Validate with the same parser used by the actual WebSocket before
    // accepting the address or a pairing key.
    Request.Builder().url(endpoint)
    return endpoint
}

internal fun pairingKey(encoded: String): ByteArray {
    require(encoded.length == 43)
    val key = Base64.getUrlDecoder().decode(encoded)
    require(key.size == 32 && key.any { it.toInt() != 0 })
    require(Base64.getUrlEncoder().withoutPadding().encodeToString(key) == encoded)
    return key
}

// One channel per WebSocket. The relay learns only a pseudonymous room and
// fresh challenges. The first authenticated response proves desktop possession.
internal class Channel(private val secret: ByteArray) {
    val room = derive("edzet-v1-room").toByteString().hex()
    val challenge = ByteArray(32).also { SecureRandom().nextBytes(it) }
    private var sender: Stream? = null
    private var receiver: Stream? = null

    fun handshake(reply: ByteArray) {
        require(reply.size == 32 && sender == null)
        val context = challenge + reply
        sender = Stream(derive("edzet-v1-phone", context))
        receiver = Stream(derive("edzet-v1-desktop", context))
        secret.fill(0)
    }

    fun seal(message: ByteArray): ByteArray {
        require(message.size in 1..MAX_MESSAGE)
        return checkNotNull(sender).crypt(Cipher.ENCRYPT_MODE, message)
    }

    fun open(frame: ByteArray): ByteArray {
        require(frame.size in 17..MAX_MESSAGE + 16)
        return checkNotNull(receiver).crypt(Cipher.DECRYPT_MODE, frame)
    }

    private fun derive(label: String, context: ByteArray = byteArrayOf()): ByteArray =
        Mac.getInstance("HmacSHA256").run {
            init(SecretKeySpec(secret, "HmacSHA256"))
            update(label.toByteArray())
            doFinal(context)
        }

    private class Stream(key: ByteArray) {
        private val aes = SecretKeySpec(key, "AES")
        // Each direction is serialized independently. Reinitialize the cipher
        // for every frame with its own strictly increasing nonce.
        private val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        private val nonce = ByteBuffer.allocate(12)
        private var sequence = 0L

        fun crypt(mode: Int, input: ByteArray): ByteArray {
            check(sequence < Long.MAX_VALUE)
            nonce.putLong(4, ++sequence)
            return cipher.run {
                init(mode, aes, GCMParameterSpec(128, nonce.array()))
                doFinal(input)
            }
        }
    }
}
