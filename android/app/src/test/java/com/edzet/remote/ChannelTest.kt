package com.edzet.remote

import java.nio.ByteBuffer
import java.util.Base64
import javax.crypto.AEADBadTagException
import javax.crypto.Cipher
import javax.crypto.Mac
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.SecretKeySpec
import org.junit.Assert.*
import org.junit.Test

class ChannelTest {
    private val fixture = ByteArray(32) { it.toByte() }
    private val desktop = ByteArray(32) { (it + 32).toByte() }

    @Test fun validateRelayOrigin() {
        assertEquals("wss://relay.example/v1/phone", phoneUrl("wss://relay.example/"))
        assertEquals("ws://127.0.0.1:8787/v1/phone", phoneUrl("ws://127.0.0.1:8787"))
        for (host in listOf("10.0.2.2", "172.16.0.1", "172.31.255.254", "192.168.1.90", "127.0.0.1")) {
            assertEquals("ws://$host:8787/v1/phone", phoneUrl("ws://$host:8787"))
        }
        for (bad in listOf(
            "ws://11.0.0.1:8080", "ws://172.15.1.1:8080", "ws://172.32.1.1:8080",
            "ws://192.169.0.1:8080", "ws://192.168.1.1.example:8080", "ws://010.0.1.2:8080",
            "ws://10.0.0.999:80", "ws://10.1:8080", "ws://10.0.0.1:80@attacker.example",
            "http://localhost", "ws://relay.example", "ws://localhost.example", "ws://127.0.0.1@evil.example",
            "ws://10.0.2.2", "wss://relay.example:0", "wss://relay.example:", "wss://relay.example:70000",
            "wss://relay.example/test", "wss://relay.example?", "wss://relay.example#",
            "wss://user@relay.example", "wss://", "wss://relay.example/%2F", "wss:\\relay.example",
        )) assertTrue(bad, runCatching { phoneUrl(bad) }.isFailure)
    }

    @Test fun onlyExactInvitationFormat() {
        val key = Base64.getUrlEncoder().withoutPadding().encodeToString(fixture)
        val code = "edzet-remote-v1\nws://192.168.0.10:8181\n$key"
        val pair = Invitation.parse(code)
        assertEquals("ws://192.168.0.10:8181/v1/phone", pair.endpoint)
        assertArrayEquals(fixture, pair.key)
        for (bad in listOf(code + "\n", code.replace("v1", "v0"), " $code", code.replace("\n", "\r\n"),
            code.replace("192.168.", "192.169."), key, "https://example.com", code + "=", code + "\nextra")) {
            assertTrue(runCatching { Invitation.parse(bad) }.isFailure)
        }
    }

    @Test fun requireCanonicalNonzeroKey() {
        val valid = Base64.getUrlEncoder().withoutPadding().encodeToString(fixture)
        assertArrayEquals(fixture, pairingKey(valid))
        for (bad in listOf(valid + "=", valid.dropLast(1), "A".repeat(43), "!".repeat(43), valid.dropLast(1) + "9")) {
            assertThrows(IllegalArgumentException::class.java) { pairingKey(bad) }
        }
    }

    private fun desktopFrame(channel: Channel, seq: Long): ByteArray {
        val mac = Mac.getInstance("HmacSHA256")
        mac.init(SecretKeySpec(fixture, "HmacSHA256"))
        val key = mac.doFinal("edzet-v1-desktop".toByteArray() + channel.challenge + desktop)
        val nonce = ByteBuffer.allocate(12).putLong(4, seq).array()
        return Cipher.getInstance("AES/GCM/NoPadding").run {
            init(Cipher.ENCRYPT_MODE, SecretKeySpec(key, "AES"), GCMParameterSpec(128, nonce))
            doFinal("hello".toByteArray())
        }
    }

    private fun channel() = Channel(fixture.copyOf()).apply { handshake(desktop) }

    @Test fun successiveFramesUseIndependentNonces() {
        val session = channel()
        val message = "hello".encodeToByteArray()
        val mac = Mac.getInstance("HmacSHA256")
        mac.init(SecretKeySpec(fixture, "HmacSHA256"))
        val key = mac.doFinal("edzet-v1-phone".toByteArray() + session.challenge + desktop)
        for (seq in 1L..260L) {
            val nonce = ByteBuffer.allocate(12).putLong(4, seq).array()
            val decoder = Cipher.getInstance("AES/GCM/NoPadding")
            decoder.init(Cipher.DECRYPT_MODE, SecretKeySpec(key, "AES"), GCMParameterSpec(128, nonce))
            assertArrayEquals(message, decoder.doFinal(session.seal(message)))
            assertArrayEquals(message, session.open(desktopFrame(session, seq)))
        }
    }

    @Test fun acceptOrderedRepliesOnly() {
        val session = channel()
        val reply = desktopFrame(session, 1)
        assertEquals("hello", session.open(reply).decodeToString())
        assertThrows(AEADBadTagException::class.java) { session.open(reply) }
        assertThrows(AEADBadTagException::class.java) { channel().open(reply) }
        val other = channel()
        assertThrows(AEADBadTagException::class.java) { other.open(desktopFrame(other, 2)) }
    }

    @Test fun rejectReflectionAndTampering() {
        val session = channel()
        assertThrows(AEADBadTagException::class.java) { session.open(session.seal("hello".toByteArray())) }
        val other = channel()
        val frame = desktopFrame(other, 1)
        frame[0] = frame[0].inc()
        assertThrows(AEADBadTagException::class.java) { other.open(frame) }
    }
}
