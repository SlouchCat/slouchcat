package com.slouchcat.core.player

import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveGuide
import com.slouchcat.core.api.generated.models.LiveGuideChannel
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveProgrammeBrief
import okhttp3.HttpUrl.Companion.toHttpUrl
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.time.Instant
import java.time.ZoneId
import java.time.ZoneOffset
import java.util.Locale

/** Concept 31, 11.5 and 13 on the device (package 6): K31-F-43 (zones, clock changes), K31-F-44, 13.2 gaps. */
class LiveGuideTest {
    private val zurich = ZoneId.of("Europe/Zurich")

    private fun at(text: String): Instant = Instant.parse(text)

    private fun brief(title: String, start: String, end: String) = LiveProgrammeBrief(title, at(start).atOffset(ZoneOffset.UTC), at(end).atOffset(ZoneOffset.UTC))

    private fun programme(title: String, start: String, end: String) = LiveProgramme(at(start).atOffset(ZoneOffset.UTC), at(end).atOffset(ZoneOffset.UTC), title)

    private fun channel(id: Long, number: Int = id.toInt(), logo: String? = null) = LiveChannel(id = id, name = "Sender $id", number = number, scarce = false, favorite = false, groupIds = emptyList(), logoVersion = logo)

    private fun local(at: Instant, zone: ZoneId = zurich) = LiveGuideTimes.time(at, zone, Locale.GERMAN)

    @Test
    fun theWindowStartsAtTheHalfHourOfTheDevicesClock() {
        assertEquals(at("2026-12-11T13:30:00Z"), LiveGuideTimes.slotStart(at("2026-12-11T13:47:12Z"), zurich))
        assertEquals(at("2026-12-11T14:00:00Z"), LiveGuideTimes.slotStart(at("2026-12-11T14:00:00Z"), zurich))
        // Kathmandu is UTC+5:45: its half hours are not those of UTC.
        val kathmandu = ZoneId.of("Asia/Kathmandu")
        val start = LiveGuideTimes.slotStart(at("2026-12-11T09:00:00Z"), kathmandu)
        assertEquals("14:30", local(start, kathmandu))
        assertEquals(at("2026-12-11T08:45:00Z"), start)
    }

    @Test
    fun whenTheClockGoesBackTheRepeatedHourShowsTwice() {
        // 25 October 2026: at 03:00 summer time the clock goes back to 02:00 (01:00 UTC).
        val second = at("2026-10-25T01:10:00Z") // 02:10 winter time, the second 02:10 of the night
        assertEquals(at("2026-10-25T01:00:00Z"), LiveGuideTimes.slotStart(second, zurich))
        val first = at("2026-10-25T00:10:00Z") // 02:10 summer time
        assertEquals(at("2026-10-25T00:00:00Z"), LiveGuideTimes.slotStart(first, zurich))
        val slots = LiveGuideTimes.slots(at("2026-10-24T23:30:00Z"), at("2026-10-25T02:00:00Z"))
        assertEquals(listOf("01:30", "02:00", "02:30", "02:00", "02:30"), slots.map { local(it) })
    }

    @Test
    fun whenTheClockGoesForwardTwoOClockIsMissing() {
        // 29 March 2026: at 02:00 winter time the clock goes to 03:00 (01:00 UTC).
        val slots = LiveGuideTimes.slots(at("2026-03-29T00:30:00Z"), at("2026-03-29T02:00:00Z"))
        assertEquals(listOf("01:30", "03:00", "03:30"), slots.map { local(it) })
        assertEquals(at("2026-03-29T01:00:00Z"), LiveGuideTimes.slotStart(at("2026-03-29T01:20:00Z"), zurich))
    }

    @Test
    fun theSameMomentShowsOnTheClockOfEachZone() {
        val moment = at("2026-12-11T19:00:00Z")
        assertEquals("20:00", local(moment, zurich))
        assertEquals("14:00", local(moment, ZoneId.of("America/New_York")))
        assertEquals("2:00 PM", LiveGuideTimes.time(moment, ZoneId.of("America/New_York"), Locale.US).replace(' ', ' '))
        assertNull(LiveGuideTimes.otherDay(moment, at("2026-12-11T08:00:00Z"), zurich, Locale.GERMAN))
        assertTrue(LiveGuideTimes.otherDay(at("2026-12-11T23:30:00Z"), moment, zurich, Locale.GERMAN) != null)
    }

    @Test
    fun nowAndNextGiveWayWhenTheProgrammeEnds() {
        val now = brief("Tagesschau", "2026-12-11T19:00:00Z", "2026-12-11T19:15:00Z")
        val next = brief("Wetter", "2026-12-11T19:15:00Z", "2026-12-11T19:20:00Z")
        val running = LiveNowNext.of(now, next, at("2026-12-11T19:03:00Z"))
        assertEquals("Tagesschau", running.now?.title)
        assertEquals("Wetter", running.next?.title)
        assertEquals(0.2f, running.progress!!, 0.001f)
        // The list is not loaded again: «Danach» runs now, what follows is not known yet.
        val later = LiveNowNext.of(now, next, at("2026-12-11T19:16:00Z"))
        assertEquals("Wetter", later.now?.title)
        assertNull(later.next)
        assertEquals(0.2f, later.progress!!, 0.001f)
        val over = LiveNowNext.of(now, next, at("2026-12-11T19:30:00Z"))
        assertTrue(over.empty)
        assertNull(over.progress)
        // Only a programme to come: no «Jetzt», no progress.
        val waiting = LiveNowNext.of(null, next, at("2026-12-11T19:00:00Z"))
        assertNull(waiting.now)
        assertEquals("Wetter", waiting.next?.title)
        assertTrue(LiveNowNext.of(null, null, at("2026-12-11T19:00:00Z")).empty)
    }

    @Test
    fun rowsHaveNoHolesAndPiecesAreMergedOnce() {
        val from = at("2026-12-11T13:30:00Z")
        val first = LiveGuide(
            listOf(
                LiveGuideChannel(1, listOf(programme("Film", "2026-12-11T12:00:00Z", "2026-12-11T14:00:00Z"), programme("News", "2026-12-11T14:30:00Z", "2026-12-11T15:00:00Z"))),
                LiveGuideChannel(2, emptyList()),
            ),
        )
        val data = LiveGuideData(from, from).plus(first, at("2026-12-11T15:30:00Z"))
        val rows = data.rows(listOf(channel(2), channel(1)))
        assertEquals(listOf(2L, 1L), rows.map { it.channel.id })
        assertTrue(rows[0].noData)
        assertFalse(rows[1].noData)
        val cells = rows[1].cells
        // The film began before the window: it starts at its edge; the gap before the news is «Keine Angabe».
        assertEquals(listOf("Film", null, "News", null), cells.map { it.programme?.title })
        assertEquals(from, cells[0].start)
        assertEquals(at("2026-12-11T15:30:00Z"), cells.last().end)
        assertEquals(cells.zipWithNext().map { it.first.end }, cells.drop(1).map { it.start })
        assertEquals(2, rows[1].cellAt(at("2026-12-11T14:40:00Z")))
        // The next piece brings the news again (it overlaps both): kept once.
        val second = LiveGuide(listOf(LiveGuideChannel(1, listOf(programme("News", "2026-12-11T14:30:00Z", "2026-12-11T15:00:00Z"), programme("Krimi", "2026-12-11T15:30:00Z", "2026-12-11T17:00:00Z")))))
        val more = data.plus(second, at("2026-12-11T21:30:00Z"))
        assertEquals(listOf("Film", null, "News", null, "Krimi", null), more.rows(listOf(channel(1))).single().cells.map { it.programme?.title })
        assertFalse(more.empty)
        assertTrue(LiveGuideData(from, from).plus(LiveGuide(listOf(LiveGuideChannel(1, emptyList()))), at("2026-12-11T19:30:00Z")).empty)
    }

    @Test
    fun theColumnsInViewFollowTheCursorOnlyWhenItLeavesThem() {
        val from = at("2026-12-11T13:30:00Z")
        val end = from.plusSeconds(24 * 3600)
        // In view: nothing moves.
        assertEquals(from, LiveGuideTimes.viewport(from, at("2026-12-11T15:10:00Z"), from, end, 4))
        // To the right out of view: the cursor's column second from the left.
        assertEquals(at("2026-12-11T15:00:00Z"), LiveGuideTimes.viewport(from, at("2026-12-11T15:40:00Z"), from, end, 4))
        // Back to the left: the cursor's column first.
        assertEquals(at("2026-12-11T14:30:00Z"), LiveGuideTimes.viewport(at("2026-12-11T15:00:00Z"), at("2026-12-11T14:45:00Z"), from, end, 4))
        // Never before the start nor beyond the end.
        assertEquals(from, LiveGuideTimes.viewport(from, from, from, end, 4))
        assertEquals(end.minusSeconds(2 * 3600), LiveGuideTimes.viewport(from, end.minusSeconds(60), from, end, 4))
    }

    @Test
    fun aLogoIsAnAddressOfTheServerWithItsVersion() {
        val server = "https://media.example.test/".toHttpUrl()
        assertEquals("https://media.example.test/api/v1/live/channels/7/logo?v=ab%2Bc", liveLogoUrl(server, channel(7, logo = "ab+c")))
        assertNull(liveLogoUrl(server, channel(7)))
        assertNull(liveLogoUrl(null, channel(7, logo = "abc")))
    }
}
