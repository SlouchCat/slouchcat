package com.slouchcat.app.mobile.livetv

import androidx.activity.ComponentActivity
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import com.slouchcat.app.mobile.recordings.RecordingEvents
import com.slouchcat.app.mobile.testing.assertEveryControlLabelledAndTappable
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveGuide
import com.slouchcat.core.api.generated.models.LiveGuideChannel
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingMark
import com.slouchcat.core.api.generated.models.LiveRecordingRule
import com.slouchcat.core.api.generated.models.LiveRecordingRuleMark
import com.slouchcat.core.browse.recordings.RecordingsTab
import com.slouchcat.core.browse.recordings.RecordingsUiState
import com.slouchcat.core.browse.testing.recordingStorage
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.player.LiveGuideData
import com.slouchcat.core.player.LiveGuideTimes
import com.slouchcat.core.strings.R
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import java.time.Duration
import java.time.Instant
import java.time.ZoneOffset

/**
 * The recordings in «Programmführer» on the phone (concept 32, 14.6, B2; E-M1, E-M9, E-M11, V-6):
 * the marks in the cells with a sign and a word, «Diesen Sender schauen» first, then what fits the
 * chosen programme: «Aufnehmen» (with or without programme data), «Aufnahme absagen» or «Aufnahme
 * beenden» only with `canEdit` of the mark, «Aufnahme öffnen» and «Serienregel öffnen» to the page;
 * nothing for a programme that is over; without recordings the guide stays as before. Two widths,
 * 200 % font. The clock is fixed: 20:47 in Zurich.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveTvGuideRecordingsTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private val events = RecordedGuide()
    private val asked = mutableListOf<String>()
    private val now = CLOCK.now
    private val zone = CLOCK.zone

    private fun at(text: String) = Instant.parse(text).atOffset(ZoneOffset.UTC)

    private fun channel(id: Long, name: String, number: Int) = LiveChannel(id = id, name = name, number = number, scarce = false, favorite = false, groupIds = emptyList())

    private val channels = listOf(channel(3, "Das Erste", 1), channel(5, "ZDF", 2), channel(9, "Phoenix", 3), channel(11, "arte", 4))

    private fun mark(state: LiveRecordingMark.State, canEdit: Boolean?) = LiveRecordingMark("m-$state-$canEdit", state, canEdit)

    /**
     * Channel 3: a programme that is over, then «Krimi» running and recorded by this profile, then
     * «Tatort» planned by another profile. Channel 5: «heute-show» running, no mark, a series rule.
     * Channel 9 has no programme data. Channel 11: «Doku» later, planned by this profile.
     */
    private val programmes: Map<Long, List<LiveProgramme>> = mapOf(
        3L to listOf(
            LiveProgramme(at("2026-12-11T19:00:00Z"), at("2026-12-11T19:30:00Z"), "Tagesschau"),
            LiveProgramme(at("2026-12-11T19:30:00Z"), at("2026-12-11T21:00:00Z"), "Krimi", recording = mark(LiveRecordingMark.State.LiveRecordingMarkStateRecording, true)),
            LiveProgramme(at("2026-12-11T21:00:00Z"), at("2026-12-11T22:30:00Z"), "Tatort", recording = mark(LiveRecordingMark.State.LiveRecordingMarkStatePlanned, false)),
        ),
        5L to listOf(LiveProgramme(at("2026-12-11T19:30:00Z"), at("2026-12-11T21:00:00Z"), "heute-show", seriesRule = LiveRecordingRuleMark("rule-1", canEdit = true))),
        11L to listOf(
            LiveProgramme(at("2026-12-11T19:00:00Z"), at("2026-12-11T20:00:00Z"), "Vorher"),
            LiveProgramme(at("2026-12-11T20:00:00Z"), at("2026-12-11T21:00:00Z"), "Doku", recording = mark(LiveRecordingMark.State.LiveRecordingMarkStatePlanned, true)),
        ),
    )

    private fun ready(row: Int, time: Instant): LiveTvGuideUi {
        val from = LiveGuideTimes.slotStart(now, zone).minus(Duration.ofHours(1))
        val until = from.plus(Duration.ofHours(6))
        val data = LiveGuideData(from, from).plus(LiveGuide(channels.map { LiveGuideChannel(it.id, programmes[it.id].orEmpty()) }), until)
        return LiveTvGuideUi(GuideState.Ready(data.rows(channels)), from, from.plus(Duration.ofHours(24)), data.until, now, zone, row, time)
    }

    private fun recordings() = LiveTvRecordings(
        state = RecordingsUiState(storage = Loadable.Ready(recordingStorage())),
        images = null,
        events = object : RecordingEvents {
            override fun onStop(recording: LiveRecording) = Unit
            override fun onDeleteRule(rule: LiveRecordingRule) = Unit
        },
        onAll = { tab: RecordingsTab -> asked += "all:$tab" },
        onSheet = {},
        onRecord = {},
        onRetry = {},
        onRecordProgramme = { channel, programme, running -> asked += "record:${channel.id}:${programme?.title}:$running" },
        onStopMark = { mark, title, rule -> asked += if (rule) "stop:${mark.state.value}:$title:rule" else "stop:${mark.state.value}:$title" },
    )

    private fun show(ui: LiveTvGuideUi, recorded: LiveTvRecordings? = recordings()) {
        compose.setContent { SlouchcatTheme { LiveTvGuide(ui, logo = { null }, events = events, recordings = recorded) } }
        compose.waitForIdle()
    }

    private fun exists(tag: String) = compose.onAllNodes(hasTestTag(tag), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()

    private fun t(utc: String) = Instant.parse(utc)

    private fun checkPage() {
        show(ready(0, t("2026-12-11T20:00:00Z")))
        compose.assertEveryControlLabelledAndTappable()
    }

    @Test @Config(qualifiers = PHONE)
    fun withRecordingsPhone() = checkPage()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun withRecordingsPhoneLargeFont() = checkPage()

    @Test @Config(qualifiers = TABLET)
    fun withRecordingsTablet() = checkPage()

    @Test @Config(qualifiers = TABLET, fontScale = 2f)
    fun withRecordingsTabletLargeFont() = checkPage()

    /** The marks: a sign in the cell and the word with the cell; a cell without a mark has neither. */
    @Test @Config(qualifiers = PHONE)
    fun theMarksHaveASignAndAWord() {
        show(ready(0, t("2026-12-11T20:00:00Z")))
        // Channel 3 after the gap at the start of the window: «Tagesschau» (1) without, «Krimi» (2) with a mark.
        assertTrue(exists(LiveTvGuideKeys.mark(3, 2)))
        assertFalse(exists(LiveTvGuideKeys.mark(3, 1)))
        val label = compose.onNodeWithTag(LiveTvGuideKeys.cell(3, 2)).fetchSemanticsNode().config[androidx.compose.ui.semantics.SemanticsProperties.ContentDescription].single()
        assertTrue(label, label.endsWith(s(R.string.liveTv_recordings_mark_running)))
        assertTrue("the series rule of channel 5 (after a gap)", exists(LiveTvGuideKeys.mark(5, 1)))
    }

    /** E-M1 and V-6: «Schauen» first; a running recording of this profile ends from the guide, then the page. */
    @Test @Config(qualifiers = PHONE)
    fun aRunningRecordingOfThisProfile() {
        show(ready(0, t("2026-12-11T20:00:00Z")))
        val watch = compose.onNodeWithTag(LiveTvGuideKeys.WATCH).fetchSemanticsNode().boundsInRoot
        val stop = compose.onNodeWithTag(LiveTvGuideKeys.STOP).fetchSemanticsNode().boundsInRoot
        assertTrue("watch before stop", watch.left < stop.left || watch.top < stop.top)
        compose.onNodeWithTag(LiveTvGuideKeys.STOP).performClick()
        compose.onNodeWithTag(LiveTvGuideKeys.OPEN_RECORDING).performClick()
        assertTrue(compose.onAllNodes(hasText(s(R.string.liveTv_recordings_choice_alreadyRecorded))).fetchSemanticsNodes().isNotEmpty())
        assertEquals(listOf("stop:recording:Krimi", "all:Running"), asked)
    }

    /** V-6: a planned one of another profile has no change, only the page. */
    @Test @Config(qualifiers = PHONE)
    fun aPlannedOneOfAnotherProfile() {
        show(ready(0, t("2026-12-11T21:30:00Z")))
        assertFalse(exists(LiveTvGuideKeys.STOP))
        assertFalse(exists(LiveTvGuideKeys.RECORD))
        compose.onNodeWithTag(LiveTvGuideKeys.OPEN_RECORDING).performClick()
        assertEquals(listOf("all:Upcoming"), asked)
    }

    /** A later planned one of this profile is called off from the guide. */
    @Test @Config(qualifiers = PHONE)
    fun aPlannedOneOfThisProfileIsCalledOff() {
        show(ready(3, t("2026-12-11T20:30:00Z")))
        compose.onNode(hasContentDescription(s(R.string.liveTv_recordings_choice_cancel)) or hasText(s(R.string.liveTv_recordings_choice_cancel))).assertExists()
        compose.onNodeWithTag(LiveTvGuideKeys.STOP).performClick()
        assertEquals(listOf("stop:planned:Doku"), asked)
    }

    /** E-M11: a running programme without a mark records from now on; a series rule leads to the rules. */
    @Test @Config(qualifiers = PHONE)
    fun aRunningProgrammeWithoutAMark() {
        show(ready(1, t("2026-12-11T20:00:00Z")))
        compose.onNodeWithTag(LiveTvGuideKeys.RECORD).performClick()
        compose.onNodeWithTag(LiveTvGuideKeys.OPEN_RECORDING).performClick()
        assertEquals(listOf("record:5:heute-show:true", "all:Rules"), asked)
    }

    /** Without programme data: «Aufnehmen» with a length; over: nothing to record. */
    @Test @Config(qualifiers = PHONE)
    fun noProgrammeDataAndAProgrammeThatIsOver() {
        show(ready(2, t("2026-12-11T20:00:00Z")))
        assertTrue(compose.onAllNodes(hasText(s(R.string.liveTv_recordings_choice_recordNoGuide))).fetchSemanticsNodes().isNotEmpty())
        compose.onNodeWithTag(LiveTvGuideKeys.RECORD).performClick()
        assertEquals(listOf("record:9:null:true"), asked)
    }

    @Test @Config(qualifiers = PHONE)
    fun aProgrammeThatIsOverOffersNothing() {
        show(ready(0, t("2026-12-11T19:10:00Z")))
        assertFalse(exists(LiveTvGuideKeys.RECORD))
        assertFalse(exists(LiveTvGuideKeys.STOP))
        assertTrue(compose.onAllNodes(hasText(s(R.string.liveTv_recordings_choice_ended))).fetchSemanticsNodes().isNotEmpty())
    }

    /** E-M9: without recordings no mark and no button, as before. */
    @Test @Config(qualifiers = PHONE)
    fun withoutRecordingsTheGuideStaysAsBefore() {
        show(ready(0, t("2026-12-11T20:00:00Z")), recorded = null)
        assertFalse(exists(LiveTvGuideKeys.mark(3, 2)))
        assertFalse(exists(LiveTvGuideKeys.STOP))
        assertFalse(exists(LiveTvGuideKeys.RECORD))
        assertTrue(exists(LiveTvGuideKeys.WATCH))
    }

    // Correction round of 7b (W-A behaviour, W-B, W-C).

    private fun readyOf(shown: Map<Long, List<LiveProgramme>>, time: Instant): LiveTvGuideUi {
        val from = LiveGuideTimes.slotStart(now, zone).minus(Duration.ofHours(1))
        val until = from.plus(Duration.ofHours(6))
        val data = LiveGuideData(from, from).plus(LiveGuide(channels.map { LiveGuideChannel(it.id, shown[it.id].orEmpty()) }), until)
        return LiveTvGuideUi(GuideState.Ready(data.rows(channels)), from, from.plus(Duration.ofHours(24)), data.until, now, zone, 0, time)
    }

    /** A planned episode of a series rule: «Aufnahme absagen» names the rule for the message (W-B), and «Serienregel öffnen» is there beside «Aufnahme öffnen» (W-A). */
    @Test @Config(qualifiers = PHONE)
    fun aPlannedEpisodeOfARuleOffersTheRuleToo() {
        val episode = LiveProgramme(
            at("2026-12-11T21:00:00Z"),
            at("2026-12-11T22:00:00Z"),
            "Serie",
            recording = mark(LiveRecordingMark.State.LiveRecordingMarkStatePlanned, true),
            seriesRule = LiveRecordingRuleMark("rule-2", canEdit = true),
        )
        show(readyOf(mapOf(3L to listOf(LiveProgramme(at("2026-12-11T19:00:00Z"), at("2026-12-11T21:00:00Z"), "Vorher"), episode)), t("2026-12-11T21:30:00Z")))
        compose.onNodeWithTag(LiveTvGuideKeys.STOP).performClick()
        compose.onNodeWithTag(LiveTvGuideKeys.OPEN_RECORDING).performClick()
        compose.onNodeWithTag(LiveTvGuideKeys.OPEN_RULE).performClick()
        assertEquals(listOf("stop:planned:Serie:rule", "all:Upcoming", "all:Rules"), asked)
    }

    /** W-C: a gap without a programme records from now (the sheet's instant recording), never «programmieren». */
    @Test @Config(qualifiers = PHONE)
    fun aGapWithoutAProgrammeRecordsNow() {
        show(readyOf(mapOf(3L to listOf(LiveProgramme(at("2026-12-11T19:00:00Z"), at("2026-12-11T20:00:00Z"), "Vorher"))), t("2026-12-11T21:30:00Z")))
        compose.onNodeWithTag(LiveTvGuideKeys.RECORD).performClick()
        assertEquals(listOf("record:3:null:true"), asked)
    }
}
