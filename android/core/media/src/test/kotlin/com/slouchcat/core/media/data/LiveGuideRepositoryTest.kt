package com.slouchcat.core.media.data

import com.slouchcat.core.api.ApiCaller
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.ClientIdentity
import com.slouchcat.core.api.SessionEvents
import com.slouchcat.core.api.SlouchcatHttp
import com.slouchcat.core.api.generated.models.LiveRecordingBrief
import com.slouchcat.core.api.generated.models.LiveReminderLead
import com.slouchcat.core.api.generated.models.Notification
import com.slouchcat.core.api.generated.models.NotificationPage
import com.slouchcat.core.media.InboxKind
import com.slouchcat.core.media.LiveInboxTarget
import com.slouchcat.core.media.NotificationTarget
import com.slouchcat.core.media.inboxKind
import com.slouchcat.core.media.isRecording
import com.slouchcat.core.media.liveFailReason
import com.slouchcat.core.media.liveTarget
import com.slouchcat.core.media.target
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.Json
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import java.time.LocalDate
import java.time.ZoneId

/**
 * The programme guide of live TV (concept 28 stage 2, contract 1.49.0) against a fake server: the
 * requests of the guide, the day, the search and the reminders, now and next on the channels, a
 * server before 1.49.0 without any of it (`docs/dev/VERTRAEGLICHKEIT.md`), and the entries of the
 * bell about live TV, also of a kind the app does not know (`08` O-1).
 */
class LiveGuideRepositoryTest {
    private val server = MockWebServer()
    private val http = SlouchcatHttp.client(ClientIdentity(ClientIdentity.Kind.TV, "0.1.0"))
    private val live = ApiLiveRepository(ApiCaller(SessionEvents()), http)

    @Before
    fun start() = server.start()

    @After
    fun stop() = server.close()

    private fun json(body: String, code: Int = 200) =
        server.enqueue(MockResponse(code = code, body = body, headers = okhttp3.Headers.headersOf("Content-Type", if (code < 300) "application/json" else "application/problem+json")))

    private fun channel(id: Long, extra: String = "") =
        """{"id":$id,"name":"Testsender $id","state":"ok","favorite":false,"logo":{"url":"/api/v1/live/images/channel/$id/w256"},"number":$id$extra}"""

    private fun programme(ref: String, start: Long, stop: Long? = start + 1_800_000) =
        """{"ref":"$ref","title":"Testsendung","start":$start${stop?.let { ",\"stop\":$it" } ?: ""}}"""

    @Test
    fun theGuideAsksForTheWindowAndTheList() = runTest {
        json("""{"from":1000,"to":2000,"rows":[{"channel":${channel(3)},"programmes":[${programme("3-1000-0000abcd", 1000)}]},{"channel":${channel(4)},"programmes":[]}],"total":9,"offset":0}""")
        val guide = (live.guide(server.url("/"), LiveZapList.Group(7, "Testgruppe"), 1000, 2000, 0, 50) as ApiResult.Ok).value
        assertEquals(listOf(3L, 4L), guide.rows.map { it.channel.id })
        // A channel without programme data has an empty row, no invented entry.
        assertTrue(guide.rows[1].programmes.isEmpty())
        val url = server.takeRequest().url
        assertEquals("/api/v1/live/guide", url.encodedPath)
        assertEquals("1000", url.queryParameter("from"))
        assertEquals("2000", url.queryParameter("to"))
        assertEquals(listOf("7"), url.queryParameterValues("group"))
        assertNull(url.queryParameter("favorites"))
        json("""{"from":1000,"to":2000,"rows":[],"total":0,"offset":0}""")
        live.guide(server.url("/"), LiveZapList.Favorites, 1000, 2000, 50, 500)
        val second = server.takeRequest().url
        assertEquals("true", second.queryParameter("favorites"))
        assertEquals("100", second.queryParameter("limit"))
    }

    @Test
    fun theDaySearchAndProgrammeAskAsTheContractSays() = runTest {
        json("""{"channel":${channel(5)},"day":"2026-11-30","tz":"Europe/Zurich","hasEpg":true,"entries":[{"gapFrom":1,"gapTo":2},{"programme":${programme("5-2-0000abcd", 2)}}]}""")
        val day = (live.day(server.url("/"), 5, LocalDate.of(2026, 11, 30), ZoneId.of("Europe/Zurich")) as ApiResult.Ok).value
        assertEquals(2, day.propertyEntries.size)
        val dayUrl = server.takeRequest().url
        assertEquals("/api/v1/live/channels/5/programmes", dayUrl.encodedPath)
        assertEquals("2026-11-30", dayUrl.queryParameter("day"))
        assertEquals("Europe/Zurich", dayUrl.queryParameter("tz"))

        json("""{"items":[],"total":0,"offset":0,"genres":[],"missingEpgChannels":2}""")
        live.search(server.url("/"), LiveProgrammeQuery(text = " tes ", genres = listOf("Testgenre"), whenStarts = LiveWhen.Tomorrow), ZoneId.of("Europe/Zurich"), 0, 50)
        val searchUrl = server.takeRequest().url
        assertEquals("/api/v1/live/programmes", searchUrl.encodedPath)
        assertEquals("tes", searchUrl.queryParameter("q"))
        // The keyword parameter keeps its name on the wire (the Kotlin client calls it differently).
        assertEquals("tomorrow", searchUrl.queryParameter("when"))
        assertEquals(listOf("Testgenre"), searchUrl.queryParameterValues("genre"))
        // A title of one character is no search term: only the genre goes.
        json("""{"items":[],"total":0,"offset":0,"genres":[],"missingEpgChannels":0}""")
        live.search(server.url("/"), LiveProgrammeQuery(text = "t", genres = listOf("Testgenre")), ZoneId.of("UTC"), 0, 50)
        assertNull(server.takeRequest().url.queryParameter("q"))

        json("""{"ref":"5-2-0000abcd","title":"Testsendung","start":2,"channel":${channel(5)},"state":"upcoming","actions":{"watch":false,"remind":true},"mine":{"reminderId":"01JTEST"}}""")
        val p = (live.programme(server.url("/"), "5-2-0000abcd") as ApiResult.Ok).value
        assertTrue(p.actions.remind)
        assertEquals("01JTEST", p.mine?.reminderId)
        assertEquals("/api/v1/live/programmes/5-2-0000abcd", server.takeRequest().url.encodedPath)
    }

    @Test
    fun remindersAreSetChangedAndRemoved() = runTest {
        val reminder = """{"id":"01JTEST","leadMinutes":15,"remindAt":1,"state":"planned","matchState":"exact","programme":${programme("5-2-0000abcd", 2)},"channel":${channel(5)}}"""
        json(reminder, 201)
        assertEquals(LiveReminderLead._15, (live.remind(server.url("/"), "5-2-0000abcd", LiveReminderLead._15) as ApiResult.Ok).value.leadMinutes)
        val create = server.takeRequest()
        assertEquals("POST", create.method)
        assertEquals("/api/v1/live/reminders", create.url.encodedPath)
        val body = Json.parseToJsonElement(create.body!!.utf8()).toString()
        assertEquals("""{"programmeRef":"5-2-0000abcd","leadMinutes":15}""", body)

        json(reminder)
        live.changeReminder(server.url("/"), "01JTEST", LiveReminderLead._0)
        val change = server.takeRequest()
        assertEquals("PATCH", change.method)
        assertEquals("""{"leadMinutes":0}""", change.body!!.utf8())

        server.enqueue(MockResponse(code = 204))
        assertTrue(live.forgetReminder(server.url("/"), "01JTEST") is ApiResult.Ok)
        assertEquals("DELETE", server.takeRequest().method)

        // A past programme: the code of the server, which the page names.
        json("""{"type":"about:blank","title":"x","status":422,"code":"live_programme_past"}""", 422)
        val past = live.remind(server.url("/"), "5-2-0000abcd", LiveReminderLead._5)
        assertEquals("live_programme_past", (past as ApiResult.Failed).code)
    }

    @Test
    fun nowAndNextComeWithTheParameterAndAnOlderServerSendsNeither() = runTest {
        json("""{"items":[${channel(1, ""","hasEpg":true,"now":${programme("1-1-0000abcd", 1)},"next":${programme("1-1800001-0000abcd", 1_800_001)}""")}],"total":1,"offset":0}""")
        val page = (live.channels(server.url("/"), LiveQuery(), 0, 60, now = true) as ApiResult.Ok).value
        assertEquals("1-1-0000abcd", page.items.single().now?.ref)
        assertEquals("true", server.takeRequest().url.queryParameter("now"))
        // Without now no parameter (the request of stage 1b).
        json("""{"items":[${channel(1)}],"total":1,"offset":0}""")
        live.channels(server.url("/"), LiveQuery(), 0, 60)
        assertNull(server.takeRequest().url.queryParameter("now"))
        // An older server: neither now nor next, no error.
        json("""{"items":[${channel(1)},${channel(2)}],"total":2,"offset":0}""")
        val older = (live.nowNext(server.url("/"), listOf(2, 1, 2)) as ApiResult.Ok).value
        assertNull(older.first().now)
        val url = server.takeRequest().url
        assertEquals(listOf("2", "1"), url.queryParameterValues("ids"))
        assertEquals("true", url.queryParameter("now"))
    }

    @Test
    fun aServerBefore149HasNoGuide() = runTest {
        // Stage 1b's start page: no epgAvailable, no rows of the programme data.
        json("""{"recent":[],"favorites":[]}""")
        val older = (live.home(server.url("/")) as ApiResult.Ok).value
        assertFalse(older.knowsGuide)
        json("""{"recent":[],"favorites":[],"epgAvailable":false}""")
        val without = (live.home(server.url("/")) as ApiResult.Ok).value
        assertTrue("a server with the guide but no programme data still knows it", without.knowsGuide)
        // The operation of the guide does not exist there: a 404, which the app never asks for.
        json("""{"type":"about:blank","title":"Not Found","status":404}""", 404)
        assertEquals(ApiResult.NotFound, live.guide(server.url("/"), LiveZapList.All, 0, 1, 0, 50))
    }

    @Test
    fun theEntriesOfTheBellAboutLiveTvAndAnUnknownKind() {
        val page = com.slouchcat.core.api.generated.infrastructure.Serializer.kotlinxSerializationJson.decodeFromString(
            NotificationPage.serializer(),
            """{"notifications":[
              {"id":1,"kind":"live_reminder","createdAt":"2026-11-30T19:55:00Z","live":{"ref":"01JTEST","title":"Testsendung","channelId":5,"channelName":"Testsender 5","at":1,"leadMinutes":5}},
              {"id":2,"kind":"live_schedule_moved","createdAt":"2026-11-30T19:55:00Z","live":{"ref":"01JTEST","at":2,"previousAt":1,"leadMinutes":5,"reason":"moved"}},
              {"id":3,"kind":"live_reminder_dropped","createdAt":"2026-11-30T19:55:00Z","live":{"ref":"01JTEST","reason":"missing"}},
              {"id":4,"kind":"live_kind_of_a_newer_server","createdAt":"2026-11-30T19:55:00Z"},
              {"id":5,"kind":"new_episode","createdAt":"2026-11-30T19:55:00Z"}
            ],"total":5,"offset":0,"limit":50,"unread":5}""",
        )
        val n = page.notifications
        assertEquals(listOf(InboxKind.LiveReminder, InboxKind.LiveScheduleMoved, InboxKind.LiveReminderDropped, InboxKind.Other, InboxKind.Episode), n.map { it.inboxKind })
        assertEquals(LiveInboxTarget.Channel(5), n[0].liveTarget())
        assertEquals(LiveInboxTarget.Reminders, n[1].liveTarget())
        assertEquals(LiveInboxTarget.None, n[2].liveTarget())
        // A kind of a newer server: a general entry without a target, the other kinds stay as they were
        // (the kinds of stage 5 are known since contract 1.52.0).
        assertEquals(Notification.Kind.UNKNOWN_DEFAULT_OPEN_API, n[3].kind)
        assertEquals(LiveInboxTarget.None, n[3].liveTarget())
        assertEquals(NotificationTarget.None, n[3].target())
        assertNull(n[4].liveTarget())
    }
    @Test
    fun theEntriesOfTheBellAboutRecordingsLeadToTheirPages() {
        val page = com.slouchcat.core.api.generated.infrastructure.Serializer.kotlinxSerializationJson.decodeFromString(
            NotificationPage.serializer(),
            """{"notifications":[
              {"id":1,"kind":"live_recording_done","createdAt":"2026-11-30T19:55:00Z","live":{"ref":"01JREC1","title":"Testsendung"}},
              {"id":2,"kind":"live_recording_incomplete","createdAt":"2026-11-30T19:55:00Z","live":{"ref":"01JREC2"}},
              {"id":3,"kind":"live_recording_failed","createdAt":"2026-11-30T19:55:00Z","live":{"ref":"01JREC3","reason":"quota_full"}},
              {"id":4,"kind":"live_recording_rejected","createdAt":"2026-11-30T19:55:00Z","live":{"ref":"01JREC4","reason":"reason_of_a_newer_server"}},
              {"id":5,"kind":"live_quota_rejected_profile","createdAt":"2026-11-30T19:55:00Z","live":{"ref":"01JREC5","profileName":"Testprofil"}},
              {"id":6,"kind":"live_schedule_unclear","createdAt":"2026-11-30T19:55:00Z","live":{"ref":"01JREC6"}},
              {"id":7,"kind":"live_schedule_conflict","createdAt":"2026-11-30T19:55:00Z","live":{"ref":"01JREC7"}},
              {"id":8,"kind":"live_recording_deleted","createdAt":"2026-11-30T19:55:00Z","live":{"ref":"01JREC8"}},
              {"id":9,"kind":"profile_pin_changed","createdAt":"2026-11-30T19:55:00Z"},
              {"id":10,"kind":"live_schedule_moved","createdAt":"2026-11-30T19:55:00Z","live":{"ref":"01JREC10","at":2,"previousAt":1}}
            ],"total":10,"offset":0,"limit":50,"unread":10}""",
        )
        val n = page.notifications
        assertEquals(
            listOf(
                InboxKind.LiveRecordingDone, InboxKind.LiveRecordingIncomplete, InboxKind.LiveRecordingFailed, InboxKind.LiveRecordingRejected,
                InboxKind.LiveQuotaRejectedProfile, InboxKind.LiveScheduleUnclear, InboxKind.LiveScheduleConflict, InboxKind.LiveRecordingDeleted,
                InboxKind.ProfilePinChanged, InboxKind.LiveRecordingMoved,
            ),
            n.map { it.inboxKind },
        )
        assertEquals(
            listOf(
                LiveInboxTarget.Recording("01JREC1"), LiveInboxTarget.Recording("01JREC2"), LiveInboxTarget.Recording("01JREC3"),
                LiveInboxTarget.Recording("01JREC4"), LiveInboxTarget.ProfileRecordings, LiveInboxTarget.Warnings, LiveInboxTarget.Warnings,
                LiveInboxTarget.Recordings, LiveInboxTarget.None, LiveInboxTarget.Scheduled,
            ),
            n.map { it.liveTarget() },
        )
        assertEquals(LiveRecordingBrief.FailReason.QUOTA_FULL, n[2].liveFailReason)
        assertEquals(LiveRecordingBrief.FailReason.UNKNOWN_DEFAULT_OPEN_API, n[3].liveFailReason)
        assertNull(n[0].liveFailReason)
        assertTrue(n.take(8).all { it.inboxKind.isRecording } && n[9].inboxKind.isRecording)
        assertFalse(n[8].inboxKind.isRecording)
    }

    /** Eighth amendment to question 37: a deleted channel cancelled appointments; the entry leads to the recordings. */
    @Test
    fun theEntryOfADeletedChannelLeadsToTheRecordings() {
        val page = com.slouchcat.core.api.generated.infrastructure.Serializer.kotlinxSerializationJson.decodeFromString(
            NotificationPage.serializer(),
            """{"notifications":[
              {"id":1,"kind":"live_channel_gone","createdAt":"2026-11-30T19:55:00Z","live":{"ref":"01JREC1","channelId":3,"channelName":"Testsender 3","count":2}}
            ],"total":1,"offset":0,"limit":50,"unread":1}""",
        )
        val n = page.notifications.single()
        assertEquals(InboxKind.LiveChannelGone, n.inboxKind)
        assertEquals(LiveInboxTarget.Recordings, n.liveTarget())
        assertTrue(n.inboxKind.isRecording)
        assertEquals(2, n.live?.count)
    }
}
