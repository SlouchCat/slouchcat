package com.slouchcat.app.mobile.live

import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.performClick
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveHome
import com.slouchcat.core.api.generated.models.LiveHomeCounts
import com.slouchcat.core.api.generated.models.LiveDayEntry
import com.slouchcat.core.api.generated.models.LiveDayProgramme
import com.slouchcat.core.browse.live.LiveDayUi
import com.slouchcat.core.browse.live.LiveStart
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.data.LiveZapList
import com.slouchcat.core.strings.R
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import java.time.LocalDate

/**
 * LS-01 «Live-TV-Start» with stage 5 (concept 28 `14` 3.1, rule 8, AK-L-296): the notice «2 geplante
 * Aufnahmen brauchen deine Aufmerksamkeit» (→ LS-12) and the entries «Meine Aufnahmen · 1 läuft» and
 * «Geplant · 5 Termine», only when the server sends the counts (the right «Aufnahmen»); at two widths
 * every control labelled and 48 dp.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveStartRecordingsTest {
    @get:Rule
    val compose = createComposeRule()

    private val events = mutableListOf<String>()
    private val recorder = object : LiveStartEvents {
        override fun onTab(tab: LiveTab) { events += "tab:$tab" }
        override fun onWatch(channel: LiveChannel, list: LiveZapList) { events += "watch:${channel.id}" }
        override fun onClearRecent() { events += "clear" }
        override fun onFavorites() { events += "favorites" }
        override fun onRetry() { events += "retry" }
        override fun onRecordings() { events += "recordings" }
        override fun onScheduled() { events += "scheduled" }
        override fun onWarnings() { events += "warnings" }
    }

    private fun show(counts: LiveHomeCounts?) = compose.setContent {
        LiveTest { LiveStartScreen(Loadable.Ready(LiveStart(LiveHome(recent = listOf(CHANNELS[0]), favorites = emptyList(), epgAvailable = true, counts = counts), 7)), null, recorder) }
    }

    private fun entries() {
        show(LiveHomeCounts(recordingsRunning = 1, scheduled = 5, warnings = 2))
        compose.assertControlsThroughTheList()
        compose.reach(hasText(pluralOf(R.plurals.live_home_warnings, 2), substring = true)).assertExists()
        compose.reach(hasTestTag(LiveStartKeys.WARNINGS)).performClick()
        compose.reach(hasText(pluralOf(R.plurals.live_home_recordingsRunning, 1), substring = true) and hasClickAction()).performClick()
        compose.reach(hasText(pluralOf(R.plurals.live_home_scheduledCount, 5), substring = true) and hasClickAction()).performClick()
        assertEquals(listOf("warnings", "recordings", "scheduled"), events)
    }

    @Test @Config(qualifiers = PHONE)
    fun entriesPhone() = entries()

    @Test @Config(qualifiers = TABLET)
    fun entriesTablet() = entries()

    @Test @Config(qualifiers = PHONE)
    fun quietWithoutRunningAndWarnings() {
        show(LiveHomeCounts(recordingsRunning = 0, scheduled = 0, warnings = 0))
        compose.reach(hasTestTag(LiveStartKeys.RECORDINGS)).assertExists()
        compose.onNode(hasText(s(R.string.live_home_recordingsHint)), useUnmergedTree = true).assertExists()
        compose.onNode(hasText(s(R.string.live_home_scheduledHint)), useUnmergedTree = true).assertExists()
        assertTrue(compose.onAllNodes(hasTestTag(LiveStartKeys.WARNINGS)).fetchSemanticsNodes().isEmpty())
    }

    @Test @Config(qualifiers = PHONE)
    fun withoutTheRightNoEntries() {
        show(null)
        compose.waitForIdle()
        assertTrue(compose.onAllNodes(hasTestTag(LiveStartKeys.RECORDINGS)).fetchSemanticsNodes().isEmpty())
        assertTrue(compose.onAllNodes(hasTestTag(LiveStartKeys.SCHEDULED)).fetchSemanticsNodes().isEmpty())
        assertTrue(compose.onAllNodes(hasTestTag(LiveStartKeys.WARNINGS)).fetchSemanticsNodes().isEmpty())
    }
}

/**
 * LS-15 «Senderprogramm» with stage 5 (`14` 3.15, rule 8): «Zeit aufnehmen» on a channel without
 * programme data (LD-03 with the channel) and on every future gap (with its times), not on a gap
 * that is over; nothing without the right «Aufnahmen».
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveDayRecordTimeTest {
    @get:Rule
    val compose = createComposeRule()

    private val calls = mutableListOf<String>()
    private val channel = CHANNELS[0]
    private val days = (0L until 7L).map { TODAY.plusDays(it) }
    private val pastGap = NOW - 120 * 60_000L
    private val futureGap = NOW + 59 * 60_000L
    private val entries = listOf(
        LiveDayEntry(gapFrom = pastGap, gapTo = pastGap + 30 * 60_000L),
        LiveDayEntry(programme = running(channel)),
        LiveDayEntry(gapFrom = futureGap, gapTo = futureGap + 120 * 60_000L),
    )
    private val events = object : LiveDayEvents {
        override fun onBack() = Unit
        override fun onDay(day: LocalDate) = Unit
        override fun onWatch(channel: LiveChannel) { calls += "watch" }
        override fun onFavorite() = Unit
        override fun onOpen(ref: String) = Unit
        override fun onMenu(ref: String) = Unit
        override fun onRetry() = Unit
        override fun onRecordTime(start: Long?, end: Long?) { calls += "time:$start:$end" }
    }

    private fun show(hasEpg: Boolean, recordTime: Boolean) = compose.setContent {
        LiveTest { LiveDayScreen(LiveDayUi(days, TODAY, Loadable.Ready(LiveDayProgramme(channel, TODAY, ZONE.id, hasEpg, if (hasEpg) entries else emptyList())), channel), null, events, recordTime = recordTime) }
    }

    private fun gaps() {
        show(hasEpg = true, recordTime = true)
        compose.assertControlsThroughTheList()
        assertTrue(compose.onAllNodes(hasTestTag(LiveDayKeys.recordTime(pastGap))).fetchSemanticsNodes().isEmpty())
        compose.reach(hasTestTag(LiveDayKeys.recordTime(futureGap))).performClick()
        assertEquals(listOf("time:$futureGap:${futureGap + 120 * 60_000L}"), calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun gapsPhone() = gaps()

    @Test @Config(qualifiers = TABLET)
    fun gapsTablet() = gaps()

    private fun noEpg() {
        show(hasEpg = false, recordTime = true)
        compose.assertControlsThroughTheList()
        compose.reach(hasTestTag(LiveDayKeys.RECORD_TIME)).performClick()
        assertEquals(listOf("time:null:null"), calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun withoutProgrammeDataPhone() = noEpg()

    @Test @Config(qualifiers = TABLET)
    fun withoutProgrammeDataTablet() = noEpg()

    @Test @Config(qualifiers = PHONE)
    fun withoutTheRightNoRecordTime() {
        show(hasEpg = true, recordTime = false)
        compose.waitForIdle()
        assertTrue(compose.onAllNodes(hasTestTag(LiveDayKeys.recordTime(futureGap))).fetchSemanticsNodes().isEmpty())
    }
}
