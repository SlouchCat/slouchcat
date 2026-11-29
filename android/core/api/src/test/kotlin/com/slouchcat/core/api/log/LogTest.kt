package com.slouchcat.core.api.log

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.IOException

class LogTest {
    private val lines = mutableListOf<String>()

    private fun capture(block: () -> Unit): String {
        val before = Log.sink
        Log.sink = object : LogSink {
            override fun write(priority: Int, tag: String, message: String) {
                lines += "$priority $tag $message"
            }
        }
        try {
            block()
        } finally {
            Log.sink = before
        }
        return lines.joinToString("\n")
    }

    @Test
    fun secretFieldsAreRedactedByName() {
        val out = capture {
            Log.i("auth", "signed in", "token" to "abc123", "device-id" to "dev-9", "Voucher" to "v-1", "version" to "1.42.0")
        }
        assertEquals("4 auth signed in token=[redacted] device-id=[redacted] Voucher=[redacted] version=1.42.0", out)
    }

    @Test
    fun thePushAddressIsScrubbed() {
        val out = capture { Log.w("push", "bad address https://push.example.test/v1/push/1.SEALEDTOKEN0123456789 here") }
        assertFalse(out, "SEALEDTOKEN" in out)
        assertTrue(out, "/v1/push/[redacted] here" in out)
    }

    @Test
    fun messagesAndErrorsAreScrubbed() {
        val error = IOException(
            "failed: http://192.0.2.10:8096/api/v1/items/01J/stream?st=STREAMTOKEN&x=1",
            IllegalStateException("header Authorization: Bearer abc.def and X-Slouchcat-Device: dev-9"),
        )
        val out = capture { Log.w("player", "start failed for ?dt=DLTOKEN", error = error) }
        for (secret in listOf("STREAMTOKEN", "abc.def", "dev-9", "DLTOKEN")) {
            assertFalse("$secret leaked: $out", secret in out)
        }
        assertTrue(out, "st=[redacted]&x=1" in out)
        assertTrue(out, "error=java.io.IOException" in out)
        assertTrue(out, "cause=java.lang.IllegalStateException" in out)
    }

    @Test
    fun theLiveTokenIsScrubbedAndTheLiveKeysAreSecret() {
        val out = capture {
            Log.w("live", "playlist /api/v1/live/play/01J/3/index.m3u8?lt=LIVETOKEN&x=1", "playlistUrl" to "/api/v1/live/play/01J/3/index.m3u8?lt=OTHER")
        }
        for (secret in listOf("LIVETOKEN", "OTHER")) assertFalse("$secret leaked: $out", secret in out)
        assertTrue(out, "lt=[redacted]&x=1" in out)
        // concept 28 stage 0: the keys of server/internal/logging (sensitiveKeys) the app shares
        for (key in listOf("lt", "set_cookie", "username", "source_url", "stream_url", "epg_url", "manifest_url", "segment_url", "key_url", "source_headers", "headers", "xtream_user")) {
            assertTrue(key, Redaction.isSecret(key))
        }
        // `lt` only as the whole name, as on the server: no `alt`, `default`, `result`
        for (key in listOf("alt", "default", "result", "channel")) assertFalse(key, Redaction.isSecret(key))
    }

    @Test
    fun secretKeysIgnoreCaseAndSeparatorsAndMatchAsSuffix() {
        for (key in listOf(
            "token", "Bearer_Token", "X-Slouchcat-Device", "pickupSecret", "newPassword", "fcm_token",
            "accessToken", "appToken", "refreshToken", "push_endpoint", "apiKey", "pairingVoucher", "st", "deviceId",
            "pickup_hash", "pair_id", "meeting_point_id", "packet", "sealed_token", "slouchcat_device",
            // The Web Push subscription secret (keys.auth), as a whole name only.
            "auth", "AUTH",
        )) {
            assertTrue(key, Redaction.isSecret(key))
        }
        for (key in listOf("version", "host", "list", "status", "encrypted", "oauth", "author", "authState")) {
            assertFalse(key, Redaction.isSecret(key))
        }
    }

    @Test
    fun jsonInAnErrorTextLosesItsSecrets() {
        val out = Redaction.scrub("""bad answer {"token":"abc","deviceId":"dev-1","voucher":"v\"x","name":"Wohnzimmer"}""")
        for (secret in listOf("abc", "dev-1", "v\\\"x")) assertFalse("$secret in $out", secret in out)
        assertTrue(out, "\"name\":\"Wohnzimmer\"" in out)
    }

    @Test
    fun aSerializationErrorShowsOnlyItsClass() {
        val error = runCatching {
            kotlinx.serialization.json.Json.parseToJsonElement("""{"token":"abc123","deviceId":"dev-9"""")
        }.exceptionOrNull()!!
        val out = capture { Log.w("auth", "answer unreadable", error = error) }
        assertTrue(out, "kotlinx.serialization" in out)
        assertFalse(out, "abc123" in out)
        assertFalse(out, "dev-9" in out)
    }
}
