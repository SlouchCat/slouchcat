package com.slouchcat.core.session

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

/** The server code (concept 35, 3.1) against the vectors the web app reads too. */
class ServerCodeTest {
    private val cases: List<JsonObject> by lazy {
        val dir = System.getProperty("slouchcat.vectors") ?: error("slouchcat.vectors not set")
        val root = Json.parseToJsonElement(File(dir, "server-code.json").readText()).jsonObject
        assertEquals("slouchcat-server-code-vectors-v1", root["format"]!!.jsonPrimitive.content)
        root["cases"]!!.jsonArray.map { it.jsonObject }
    }

    private fun JsonObject.text(key: String): String? = get(key)?.jsonPrimitive?.contentOrNull

    @Test
    fun everyVectorHolds() {
        var encoded = 0
        var read = 0
        for (case in cases) {
            val name = case.text("name")!!
            val input = case["input"]!!.jsonObject
            val expected = case["expected"]!!.jsonObject
            if (name.startsWith("encode: ")) {
                encoded++
                val address = ServerCode.address(input.text("address")!!)
                if ("address" in expected) assertEquals(name, expected.text("address"), address?.let(ServerAddress::display))
                assertEquals(name, expected.text("code"), address?.let { ServerCode.encode(it, input.text("serverKey")!!) })
            } else {
                assertTrue(name, name.startsWith("read: "))
                read++
                when (val result = ServerCode.read(input.text("code")!!)) {
                    is ServerCode.Read.Ok -> {
                        assertEquals(name, expected.text("kind"), "ok")
                        assertEquals(name, expected.text("address"), ServerAddress.display(result.address))
                        assertEquals(name, expected.text("serverKey"), result.serverKey)
                    }
                    ServerCode.Read.Newer -> assertEquals(name, expected.text("kind"), "newer")
                    ServerCode.Read.Foreign -> assertEquals(name, expected.text("kind"), "foreign")
                }
            }
        }
        assertTrue("vectors of both kinds", encoded > 0 && read > 0)
    }
}
