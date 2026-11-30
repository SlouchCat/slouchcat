package com.slouchcat.core.media.data

import com.slouchcat.core.api.ApiCaller
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.ClientIdentity
import com.slouchcat.core.api.SessionEvents
import com.slouchcat.core.api.SlouchcatHttp
import com.slouchcat.core.api.generated.models.LiveChannelState
import kotlinx.coroutines.test.runTest
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

/**
 * The groups of live TV for the viewers (concept 28 stage 1b, contract 1.48.0) against a fake
 * server: the parameter `group`, the facet `group` and a server before 1.48.0 without it
 * (`docs/dev/VERTRAEGLICHKEIT.md`), the zap list of a group.
 */
class LiveRepositoryTest {
    private val server = MockWebServer()
    private val http = SlouchcatHttp.client(ClientIdentity(ClientIdentity.Kind.TV, "0.1.0"))
    private val live = ApiLiveRepository(ApiCaller(SessionEvents()), http)

    @Before
    fun start() = server.start()

    @After
    fun stop() = server.close()

    private fun json(body: String) =
        server.enqueue(MockResponse(code = 200, body = body, headers = okhttp3.Headers.headersOf("Content-Type", "application/json")))

    private fun channel(id: Long, groups: String = "") =
        """{"id":$id,"name":"Testsender $id","state":"ok","favorite":false,"logo":{"url":"/api/v1/live/images/channel/$id/w256"},"number":$id$groups}"""

    @Test
    fun theChannelsOfAGroupAskWithItsId() = runTest {
        json("""{"items":[${channel(3, ""","groupIds":[7]""")}],"total":1,"offset":0}""")
        val page = (live.channels(server.url("/"), LiveQuery(group = 7), 0, 60) as ApiResult.Ok).value
        assertEquals(listOf(7L), page.items.single().groupIds)
        val url = server.takeRequest().url
        assertEquals("/api/v1/live/channels", url.encodedPath)
        assertEquals(listOf("7"), url.queryParameterValues("group"))
        // Without a group no parameter: an older server sees the request of stage 1a.
        json("""{"items":[${channel(1)}],"total":1,"offset":0}""")
        live.channels(server.url("/"), LiveQuery(), 0, 60)
        assertNull(server.takeRequest().url.queryParameter("group"))
    }

    /** Contract 1.50.0 adds `not_permitted`; a server before it never sends it, a newer one may send another state. */
    @Test
    fun theStateOfAChannelReadsTheNewValueAndOneNobodyKnowsYet() = runTest {
        val states = listOf("ok", "disturbed", "unknown", "not_permitted", "something_newer")
        json("""{"items":[${states.mapIndexed { i, state -> channel(i + 1L).replace("\"state\":\"ok\"", "\"state\":\"$state\"") }.joinToString(",")}],"total":5,"offset":0}""")
        val page = (live.channels(server.url("/"), LiveQuery(), 0, 60) as ApiResult.Ok).value
        assertEquals(
            listOf(LiveChannelState.OK, LiveChannelState.DISTURBED, LiveChannelState.UNKNOWN, LiveChannelState.NOT_PERMITTED, LiveChannelState.UNKNOWN_DEFAULT_OPEN_API),
            page.items.map { it.state },
        )
    }

    @Test
    fun theFacetOfTheGroupsComesInItsOrderAndAnOlderServerHasNone() = runTest {
        json("""{"country":[],"language":[],"category":[],"group":[{"id":9,"name":"Testgruppe Nord","count":4},{"id":2,"name":"Testgruppe Süd","count":1}]}""")
        val facets = (live.facets(server.url("/"), LiveQuery()) as ApiResult.Ok).value
        assertEquals(listOf(9L, 2L), facets.group?.map { it.id })
        // A server with groups of which none has a channel here: an empty facet, not none.
        json("""{"country":[],"language":[],"category":[],"group":[]}""")
        assertEquals(emptyList<Any>(), (live.facets(server.url("/"), LiveQuery()) as ApiResult.Ok).value.group)
        // Before contract 1.48.0 the field is missing: no group filter, no error.
        json("""{"country":[{"value":"CH","count":3}],"language":[],"category":[]}""")
        assertNull((live.facets(server.url("/"), LiveQuery()) as ApiResult.Ok).value.group)
    }

    @Test
    fun aGroupAloneIsTheZapListOfTheGroup() {
        assertEquals(LiveZapList.Group(7, "Testgruppe Nord"), LiveZapList.of(LiveQuery(group = 7), "Testgruppe Nord"))
        // Without its name the group stays (the page says «Gruppe»); with another filter it is the filtered list with the name.
        assertEquals(LiveZapList.Group(7, ""), LiveZapList.of(LiveQuery(group = 7)))
        assertEquals(LiveZapList.Filtered(LiveQuery(country = "CH", group = 7), "Testgruppe Nord"), LiveZapList.of(LiveQuery(country = "CH", group = 7), "Testgruppe Nord"))
        assertEquals(LiveZapList.Filtered(LiveQuery(country = "CH", favorites = true)), LiveZapList.of(LiveQuery(country = "CH", favorites = true), "Testgruppe Nord"))
        assertTrue(LiveQuery().unfiltered)
        // «Gruppe» is one filter.
        assertEquals(2, LiveQuery(country = "CH", group = 7).filters)
        assertEquals(1, LiveQuery(favorites = true).filters)
    }

    @Test
    fun theZapListsOfferTheGroupsAfterAllAndMyChannels() = runTest {
        json("""{"country":[],"language":[],"category":[],"group":[{"id":9,"name":"Testgruppe Nord","count":4},{"id":2,"name":"Testgruppe Süd","count":1}]}""")
        val lists = live.zapLists(server.url("/"), LiveZapList.Group(2, "Testgruppe Süd"))
        assertEquals(listOf(LiveZapList.Group(2, "Testgruppe Süd"), LiveZapList.All, LiveZapList.Favorites, LiveZapList.Group(9, "Testgruppe Nord")), lists)
        // An older server: the lists of stage 1a.
        json("""{"country":[],"language":[],"category":[]}""")
        assertEquals(listOf(LiveZapList.Favorites, LiveZapList.All), live.zapLists(server.url("/"), LiveZapList.Favorites))
    }
}
