package com.slouchcat.app.mobile.livetv

import com.slouchcat.core.browse.recordings.marksOf
import com.slouchcat.core.browse.recordings.GuideMark
import androidx.activity.ComponentActivity
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.assertContentDescriptionEquals
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isHeading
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
import com.slouchcat.core.player.LiveGuidePlace
import com.slouchcat.core.player.LiveGuideAxis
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
import androidx.compose.ui.unit.dp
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
        return LiveTvGuideUi(GuideState.Ready(data.rows(channels)), LiveGuideAxis(from, data.until, data.until.minusMillis(1)), now, zone, row, time, place = LiveGuidePlace(maxOf(from, time.minus(Duration.ofMinutes(45)))))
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
        // What ends the recording is apart from the two buttons a thumb rests on (H-1 of the design review of the guide).
        assertTrue("stop above watch", stop.bottom <= watch.top)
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
        return LiveTvGuideUi(GuideState.Ready(data.rows(channels)), LiveGuideAxis(from, data.until, data.until.minusMillis(1)), now, zone, 0, time, place = LiveGuidePlace(maxOf(from, time.minus(Duration.ofMinutes(45)))))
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

    /** W-C: a gap that holds now and has no programme records from now (the sheet's instant recording), never «programmieren». */
    @Test @Config(qualifiers = PHONE)
    fun aGapWithoutAProgrammeRecordsNow() {
        show(readyOf(mapOf(3L to listOf(LiveProgramme(at("2026-12-11T19:00:00Z"), at("2026-12-11T19:40:00Z"), "Vorher"))), t("2026-12-11T19:50:00Z")))
        compose.onNodeWithTag(LiveTvGuideKeys.RECORD).performClick()
        assertEquals(listOf("record:3:null:true"), asked)
    }

    /**
     * C-1 of the review of the guide: an empty cell at a later time has nothing to order. An order
     * without a programme records from now on, whatever time the cell stands at; «Schauen» stays.
     */
    @Test @Config(qualifiers = PHONE)
    fun anEmptyCellAtALaterTimeOffersNoRecording() {
        show(readyOf(mapOf(3L to listOf(LiveProgramme(at("2026-12-11T19:00:00Z"), at("2026-12-11T20:00:00Z"), "Läuft"))), t("2026-12-11T21:30:00Z")))
        assertFalse(exists(LiveTvGuideKeys.RECORD))
        assertFalse("no sentence about recording without data", exists(LiveTvGuideKeys.NOTE))
        assertTrue(exists(LiveTvGuideKeys.WATCH))
        assertEquals(emptyList<String>(), asked)
    }

    // Design review of 7b, W1 and W2.

    private val ruleEpisode = LiveProgramme(
        at("2026-12-11T21:00:00Z"),
        at("2026-12-11T22:00:00Z"),
        "Serie",
        recording = mark(LiveRecordingMark.State.LiveRecordingMarkStatePlanned, true),
        seriesRule = LiveRecordingRuleMark("rule-2", canEdit = true),
    )

    private fun bounds(tag: String) = compose.onNodeWithTag(tag, useUnmergedTree = true).fetchSemanticsNode().boundsInRoot

    private fun scrolls(node: androidx.compose.ui.semantics.SemanticsNode): Boolean {
        var at: androidx.compose.ui.semantics.SemanticsNode? = node
        while (at != null) {
            if (at.config.contains(androidx.compose.ui.semantics.SemanticsProperties.VerticalScrollAxisRange)) return true
            at = at.parent
        }
        return false
    }

    /**
     * W1: at 200 % on a short phone the title of the chosen programme stays in sight; the sentence
     * and the buttons of the recording scroll with it instead of squeezing it out.
     */
    @Test @Config(qualifiers = "w412dp-h640dp", fontScale = 2f)
    fun theTitleStaysInSightAtALargeFont() {
        show(ready(0, t("2026-12-11T20:00:00Z")))
        val description = bounds(LiveTvGuideKeys.DESCRIPTION)
        val title = compose.onNode(hasText("Krimi") and isHeading(), useUnmergedTree = true).fetchSemanticsNode()
        val shown = title.boundsInRoot
        assertTrue("title $shown in $description", shown.height > 0f && shown.top >= description.top && shown.bottom <= description.bottom)
        assertTrue("the stop button scrolls", scrolls(compose.onNodeWithTag(LiveTvGuideKeys.STOP, useUnmergedTree = true).fetchSemanticsNode()))
        assertTrue("the sentence scrolls", scrolls(compose.onNode(hasText(s(R.string.liveTv_recordings_choice_alreadyRecorded)), useUnmergedTree = true).fetchSemanticsNode()))
    }

    private fun before(first: String, second: String) {
        val a = bounds(first)
        val b = bounds(second)
        assertTrue("$first before $second", a.top < b.top || (a.top == b.top && a.left < b.left))
    }

    /**
     * W2: in the text «Aufnahme absagen», then «Serienregel öffnen»; below it «Diesen Sender schauen»,
     * then «Aufnahme öffnen» in the place of «Aufnehmen» (H-1); the sentence says what calling off means.
     */
    @Test @Config(qualifiers = PHONE)
    fun theButtonsOfAPlannedEpisodeComeInTheOrderOfTheWeb() {
        show(readyOf(mapOf(3L to listOf(LiveProgramme(at("2026-12-11T19:00:00Z"), at("2026-12-11T21:00:00Z"), "Vorher"), ruleEpisode)), t("2026-12-11T21:30:00Z")))
        before(LiveTvGuideKeys.WATCH, LiveTvGuideKeys.OPEN_RECORDING)
        before(LiveTvGuideKeys.STOP, LiveTvGuideKeys.OPEN_RULE)
        before(LiveTvGuideKeys.OPEN_RULE, LiveTvGuideKeys.WATCH)
        assertTrue(compose.onAllNodes(hasText(s(R.string.liveTv_recordings_choice_cancelRuleHelp))).fetchSemanticsNodes().isNotEmpty())
        assertTrue(compose.onAllNodes(hasText(s(R.string.liveTv_recordings_choice_alreadyPlanned))).fetchSemanticsNodes().isEmpty())
    }

    /** W2: a planned one of this profile without a rule says the call-off needs no further question. */
    @Test @Config(qualifiers = PHONE)
    fun aPlannedOneOfThisProfileSaysWhatCallingOffMeans() {
        show(ready(3, t("2026-12-11T20:30:00Z")))
        before(LiveTvGuideKeys.STOP, LiveTvGuideKeys.OPEN_RECORDING)
        assertTrue(compose.onAllNodes(hasText(s(R.string.liveTv_recordings_choice_cancelHelp))).fetchSemanticsNodes().isNotEmpty())
    }

    // Design review of 7b, B3: edge, dot and word, at most two marks, legend, «Aufnahmen» in the bar.

    private fun label(tag: String) = compose.onNodeWithTag(tag).fetchSemanticsNode().config[androidx.compose.ui.semantics.SemanticsProperties.ContentDescription].single()

    /** A planned episode of a rule: the edge over the whole height, below the title the dot and word of both marks, both in the label. */
    @Test @Config(qualifiers = PHONE)
    fun aCellShowsTwoMarksWithDotAndWordAndAnEdge() {
        show(readyOf(mapOf(3L to listOf(LiveProgramme(at("2026-12-11T19:00:00Z"), at("2026-12-11T21:00:00Z"), "Vorher"), ruleEpisode)), t("2026-12-11T21:30:00Z")))
        // Cell 0 is the gap at the start of the window, 1 «Vorher», 2 the episode (chosen, so in sight).
        assertTrue(exists(LiveTvGuideKeys.markWord(3, 2, GuideMark.Planned)))
        assertTrue(exists(LiveTvGuideKeys.markWord(3, 2, GuideMark.Series)))
        assertFalse(exists(LiveTvGuideKeys.markDot(3, 2, GuideMark.Planned)))
        assertFalse(exists(LiveTvGuideKeys.mark(3, 1)))
        assertFalse(exists(LiveTvGuideKeys.edge(3, 1)))
        val cell = bounds(LiveTvGuideKeys.cell(3, 2))
        val edge = bounds(LiveTvGuideKeys.edge(3, 2))
        val density = compose.activity.resources.displayMetrics.density
        assertEquals(3f * density, edge.width, 0.5f)
        assertEquals(cell.height, edge.height, 0.5f)
        assertEquals(cell.left, edge.left, 0.5f)
        val planned = bounds(LiveTvGuideKeys.markWord(3, 2, GuideMark.Planned))
        val series = bounds(LiveTvGuideKeys.markWord(3, 2, GuideMark.Series))
        assertTrue("one line, planned first", planned.right <= series.left && planned.top < series.bottom && series.top < planned.bottom)
        val text = label(LiveTvGuideKeys.cell(3, 2))
        assertTrue(text, text.endsWith(s(R.string.liveTv_recordings_mark_planned) + s(R.string.format_separator) + s(R.string.liveTv_recordings_mark_series)))
    }

    /** A short programme (under 20 minutes): no word, the dot and the edge stay, the word is in the label. */
    @Test @Config(qualifiers = PHONE)
    fun aShortProgrammeKeepsTheDotWithoutTheWord() {
        val short = LiveProgramme(at("2026-12-11T19:45:00Z"), at("2026-12-11T20:00:00Z"), "Kurz", recording = mark(LiveRecordingMark.State.LiveRecordingMarkStateRecording, true))
        show(readyOf(mapOf(3L to listOf(LiveProgramme(at("2026-12-11T19:00:00Z"), at("2026-12-11T19:45:00Z"), "Vorher"), short)), t("2026-12-11T19:50:00Z")))
        assertTrue(exists(LiveTvGuideKeys.markDot(3, 2, GuideMark.Running)))
        assertFalse(exists(LiveTvGuideKeys.markWord(3, 2, GuideMark.Running)))
        assertTrue(exists(LiveTvGuideKeys.edge(3, 2)))
        assertTrue(label(LiveTvGuideKeys.cell(3, 2)).endsWith(s(R.string.liveTv_recordings_mark_running)))
    }

    /** The rule for the words: wide enough and room for two lines of the title and the line of the marks. */
    @Test
    fun theWordsNeedWidthAndALine() {
        assertTrue(guideMarkWords(120.dp, 78.dp, 21.dp, 16.dp))
        assertFalse("narrow", guideMarkWords(60.dp, 78.dp, 21.dp, 16.dp))
        assertFalse("no third line", guideMarkWords(120.dp, 60.dp, 21.dp, 16.dp))
    }

    /** The order and the number of the marks, like the web's `marksOf`. */
    @Test
    fun theMarksOfAProgramme() {
        assertEquals(listOf(GuideMark.Planned, GuideMark.Series), marksOf(ruleEpisode))
        assertEquals(listOf(GuideMark.Planned), marksOf(ruleEpisode.copy(recording = mark(LiveRecordingMark.State.LiveRecordingMarkStateWaiting, true), seriesRule = null)))
        assertEquals(listOf(GuideMark.Running), marksOf(programmes.getValue(3L)[1]))
        assertEquals(emptyList<GuideMark>(), marksOf(programmes.getValue(3L)[0]))
        assertEquals(emptyList<GuideMark>(), marksOf(null))
    }

    /** The legend above the grid with its sentence, and «Aufnahmen» in the bar of the guide. */
    @Test @Config(qualifiers = PHONE)
    fun theLegendAndTheRecordingsButton() {
        show(ready(0, t("2026-12-11T20:00:00Z")))
        // One announcement with the three words and the sentence (H-a of the review of 7b; before: the heading alone).
        val said = listOf(R.string.liveTv_recordings_guide_legend, R.string.liveTv_recordings_mark_planned, R.string.liveTv_recordings_mark_running, R.string.liveTv_recordings_mark_series, R.string.liveTv_recordings_guide_hint)
        assertEquals(said.joinToString(s(R.string.format_separator)) { s(it) }, label(LiveTvGuideKeys.LEGEND))
        assertTrue(compose.onAllNodes(hasText(s(R.string.liveTv_recordings_guide_hint))).fetchSemanticsNodes().isNotEmpty())
        assertTrue("legend above the grid", bounds(LiveTvGuideKeys.LEGEND).bottom <= bounds(LiveTvGuideKeys.GRID).top)
        compose.onNodeWithTag(LiveTvGuideKeys.ALL).assertContentDescriptionEquals(s(R.string.liveTv_recordings_title)).performClick()
        assertEquals(listOf("all:Library"), asked)
    }

    /** Without recordings: no legend, no button «Aufnahmen» (E-M9). */
    @Test @Config(qualifiers = PHONE)
    fun withoutRecordingsNoLegendAndNoButton() {
        show(ready(0, t("2026-12-11T20:00:00Z")), recorded = null)
        assertFalse(exists(LiveTvGuideKeys.LEGEND))
        assertFalse(exists(LiveTvGuideKeys.ALL))
    }

    /** Inside the bar of «Fernsehen» the guide leaves the bottom edge to the bar; over the picture it keeps all edges. */
    @Test
    fun theFramedGuideLeavesTheBottomToTheBar() {
        assertFalse(guideInsetSides(framed = true).toString().contains("Bottom"))
        assertTrue(guideInsetSides(framed = false).toString().contains("Bottom"))
    }

    /** N-1 of the review of 7b: with a navigation bar of 48 px the guide as the target «Programm» ends right on the bar, no second gap. */
    @Test @Config(qualifiers = PHONE)
    fun theGuideAsATargetEndsOnTheBar() {
        compose.setContent { SlouchcatTheme { LiveTvGuide(ready(0, t("2026-12-11T20:00:00Z")), logo = { null }, events = events, recordings = recordings(), bar = {}) } }
        compose.runOnUiThread {
            val window = compose.activity.window
            androidx.core.view.WindowCompat.setDecorFitsSystemWindows(window, false)
            val insets = androidx.core.view.WindowInsetsCompat.Builder()
                .setInsets(androidx.core.view.WindowInsetsCompat.Type.navigationBars(), androidx.core.graphics.Insets.of(0, 0, 0, 48))
                .build()
            androidx.core.view.ViewCompat.dispatchApplyWindowInsets(window.decorView, insets)
        }
        compose.waitForIdle()
        val guide = bounds(LiveTvGuideKeys.GUIDE)
        val bar = bounds(LiveTvKeys.BAR)
        assertEquals("guide $guide, bar $bar", bar.top, guide.bottom, 0.5f)
    }
}
