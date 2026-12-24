package com.slouchcat.core.session

import com.slouchcat.core.api.crypto.Base64Url
import com.slouchcat.core.api.crypto.Ed25519
import okhttp3.HttpUrl
import java.nio.charset.CharacterCodingException

/**
 * The server code (concept 35 section 3): the text of the QR code that hands a server to another
 * phone, `SLOUCHCAT-SERVER.1.<address, base64url>.<server key, base64url>`. It carries no
 * credentials. Plain text and no link, so a camera app offers nothing to open. The web app writes
 * the same codes; both test against `testdata/crypto/server-code.json`.
 */
object ServerCode {
    /** The longest code, the same limit as for the code of a TV (`ScannedCode.MAX_LENGTH`). */
    const val MAX_LENGTH = 512

    private const val PREFIX = "SLOUCHCAT-SERVER"
    private const val VERSION = "1"
    private val version = Regex("[1-9][0-9]{0,2}")

    sealed interface Read {
        /** [address] normalised as [ServerAddress.parse] does it; [serverKey] is the key its server must have. */
        data class Ok(val address: HttpUrl, val serverKey: String) : Read

        /** A server code of a higher version than this app reads. */
        data object Newer : Read

        /** Anything else: another QR code, text, something broken. */
        data object Foreign : Read
    }

    /** An address for a code: as [ServerAddress.parse], but the scheme is mandatory; `null` for anything else. */
    fun address(text: String): HttpUrl? {
        if (!text.startsWith("http://", ignoreCase = true) && !text.startsWith("https://", ignoreCase = true)) return null
        return (ServerAddress.parse(text) as? ParsedAddress.Valid)?.url
    }

    /** Whether [text] is a server key: 32 bytes as canonical base64url. */
    fun isKey(text: String): Boolean = canonical(text)?.size == Ed25519.PUBLIC_KEY_BYTES

    /** The code for an [address] of this object or of [ServerAddress.parse]; `null` without a valid key or when it gets too long. */
    fun encode(address: HttpUrl, serverKey: String): String? {
        if (!isKey(serverKey)) return null
        val field = Base64Url.encode(ServerAddress.display(address).encodeToByteArray())
        return "$PREFIX.$VERSION.$field.$serverKey".takeIf { it.length <= MAX_LENGTH }
    }

    fun read(text: String): Read {
        val trimmed = text.trim()
        if (trimmed.length > MAX_LENGTH) return Read.Foreign
        val fields = trimmed.split('.')
        if (fields.size < 2 || fields[0] != PREFIX || !version.matches(fields[1])) return Read.Foreign
        // A later version may have other fields: only the first two are fixed for good.
        if (fields[1] != VERSION) return Read.Newer
        if (fields.size != 4 || !isKey(fields[3])) return Read.Foreign
        val address = decode(fields[2])?.let(::address) ?: return Read.Foreign
        return Read.Ok(address, fields[3])
    }

    private fun decode(field: String): String? {
        return try {
            canonical(field)?.decodeToString(throwOnInvalidSequence = true)
        } catch (e: CharacterCodingException) {
            null
        }
    }

    /**
     * The bytes of [field], `null` unless it is the one way to write them: no padding, no other
     * alphabet, no spare bits set in the last character. So the same server has one key and one code.
     */
    private fun canonical(field: String): ByteArray? = Base64Url.decode(field)?.takeIf { it.isNotEmpty() && Base64Url.encode(it) == field }
}
