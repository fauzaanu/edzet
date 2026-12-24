package com.edzet.remote

import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.net.URI
import java.nio.ByteBuffer
import java.security.SecureRandom
import java.util.Base64
import java.util.zip.GZIPInputStream
import java.util.zip.GZIPOutputStream
import javax.crypto.Cipher
import javax.crypto.Mac
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.SecretKeySpec
import okhttp3.Request
import okio.ByteString.Companion.toByteString

internal const val MAX_MESSAGE = 1 shl 20
internal const val MAX_DECODED_PAYLOAD = 16 shl 20
internal const val MAX_HEADER_JSON = 64 shl 10
internal const val GZIP_THRESHOLD = 512

internal const val ENVELOPE_JSON: Byte = '{'.code.toByte()
internal const val ENVELOPE_GZIP_JSON: Byte = 0x01
internal const val ENVELOPE_BINARY: Byte = 0x02
internal const val ENVELOPE_GZIP_BINARY: Byte = 0x03

internal class WireEnvelope(val json: ByteArray, val binary: ByteArray? = null, val kind: Byte = ENVELOPE_JSON)

internal fun gzipBytes(src: ByteArray): ByteArray {
    val out = ByteArrayOutputStream(minOf(src.size, 64 shl 10))
    GZIPOutputStream(out).use { it.write(src) }
    return out.toByteArray()
}

internal fun gunzipBytes(src: ByteArray, offset: Int, length: Int, limit: Int = MAX_DECODED_PAYLOAD): ByteArray {
    val out = ByteArrayOutputStream(minOf(length * 2, 64 shl 10).coerceAtLeast(64))
    val buf = ByteArray(8192)
    var total = 0
    GZIPInputStream(ByteArrayInputStream(src, offset, length)).use { gz ->
        while (true) {
            val n = gz.read(buf)
            if (n < 0) break
            total += n
            require(total <= limit) { "Compressed payload exceeds limit" }
            out.write(buf, 0, n)
        }
    }
    return out.toByteArray()
}

internal fun encodeJsonEnvelope(jsonBytes: ByteArray, allowGzip: Boolean): ByteArray {
    require(jsonBytes.isNotEmpty() && jsonBytes[0] == ENVELOPE_JSON)
    if (!allowGzip || jsonBytes.size < GZIP_THRESHOLD) return jsonBytes
    val gz = gzipBytes(jsonBytes)
    if (1 + gz.size >= jsonBytes.size || 1 + gz.size > MAX_MESSAGE) return jsonBytes
    return ByteArray(1 + gz.size).also {
        it[0] = ENVELOPE_GZIP_JSON
        gz.copyInto(it, 1)
    }
}

internal fun encodeBinaryEnvelope(headerJson: ByteArray, binary: ByteArray, allowGzip: Boolean = false): ByteArray {
    require(headerJson.size in 2..MAX_HEADER_JSON && headerJson[0] == ENVELOPE_JSON)
    if (allowGzip && binary.size >= GZIP_THRESHOLD) {
        val gz = gzipBytes(binary)
        if (gz.size < binary.size && 5 + headerJson.size + gz.size <= MAX_MESSAGE) {
            return packBinaryFrame(ENVELOPE_GZIP_BINARY, headerJson, gz)
        }
    }
    require(5 + headerJson.size + binary.size <= MAX_MESSAGE)
    return packBinaryFrame(ENVELOPE_BINARY, headerJson, binary)
}

private fun packBinaryFrame(kind: Byte, headerJson: ByteArray, payload: ByteArray): ByteArray {
    val out = ByteArray(5 + headerJson.size + payload.size)
    out[0] = kind
    val hdrLen = headerJson.size
    out[1] = (hdrLen ushr 24).toByte()
    out[2] = (hdrLen ushr 16).toByte()
    out[3] = (hdrLen ushr 8).toByte()
    out[4] = hdrLen.toByte()
    headerJson.copyInto(out, 5)
    payload.copyInto(out, 5 + hdrLen)
    return out
}

internal fun decodeEnvelope(frame: ByteArray, maxDecoded: Int = MAX_DECODED_PAYLOAD): WireEnvelope {
    require(frame.isNotEmpty()) { "Empty frame" }
    return when (val kind = frame[0]) {
        ENVELOPE_JSON -> {
            require(frame.size <= maxDecoded)
            WireEnvelope(frame, null, kind)
        }
        ENVELOPE_GZIP_JSON -> {
            require(frame.size > 1)
            val json = gunzipBytes(frame, 1, frame.size - 1, maxDecoded)
            require(json.isNotEmpty() && json[0] == ENVELOPE_JSON)
            WireEnvelope(json, null, kind)
        }
        ENVELOPE_BINARY, ENVELOPE_GZIP_BINARY -> {
            require(frame.size >= 5) { "Truncated binary header" }
            val hdrLen = ((frame[1].toInt() and 0xff) shl 24) or
                ((frame[2].toInt() and 0xff) shl 16) or
                ((frame[3].toInt() and 0xff) shl 8) or
                (frame[4].toInt() and 0xff)
            require(hdrLen in 2..MAX_HEADER_JSON && 5 + hdrLen <= frame.size) { "Invalid binary header length" }
            val hdr = frame.copyOfRange(5, 5 + hdrLen)
            require(hdr[0] == ENVELOPE_JSON)
            val payloadOffset = 5 + hdrLen
            val payloadLen = frame.size - payloadOffset
            val bin = if (kind == ENVELOPE_BINARY) {
                require(payloadLen <= maxDecoded)
                frame.copyOfRange(payloadOffset, frame.size)
            } else {
                require(payloadLen > 0)
                gunzipBytes(frame, payloadOffset, payloadLen, maxDecoded)
            }
            WireEnvelope(hdr, bin, kind)
        }
        else -> throw IllegalArgumentException("Unknown frame type: ${kind.toInt() and 0xff}")
    }
}

// A QR code is untrusted input. Do not interpret a scanned URL as a
// deep link, route it to another app, or resolve names to validate a LAN IP.
internal class Invitation private constructor(val endpoint: String, val key: ByteArray, val lanHint: String = "") {
    fun local(): Invitation? = lanHint.takeIf { it.isNotEmpty() && phoneUrl(it) != endpoint }
        ?.let { Invitation(phoneUrl(it), key.copyOf()) }

    companion object {
        fun resume(origin: String, key: ByteArray, hint: String = "") =
            Invitation(phoneUrl(origin), key.copyOf(), lanOrigin(hint))

        fun parse(payload: String): Invitation {
            require(payload.length <= 2200)
            val fields = payload.split('\n')
            require(fields.size in 3..4 && fields[0] == "edzet-remote-v1")
            val hint = fields.getOrNull(3)?.let { lanOrigin(it).also { origin -> require(origin.isNotEmpty()) } }.orEmpty()
            return Invitation(phoneUrl(fields[1]), pairingKey(fields[2]), hint)
        }
    }
}

internal fun lanOrigin(value: String): String = value.takeIf {
    it.startsWith("ws://") && runCatching { phoneUrl(it) }.isSuccess
}.orEmpty()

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
    @Volatile private var sender: Stream? = null
    @Volatile private var receiver: Stream? = null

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
