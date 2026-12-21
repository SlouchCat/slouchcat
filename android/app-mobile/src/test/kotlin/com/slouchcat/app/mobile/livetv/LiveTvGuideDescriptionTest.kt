package com.slouchcat.app.mobile.livetv

import androidx.activity.ComponentActivity
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import com.slouchcat.app.mobile.recordings.RecordingEvents
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingMark
import com.slouchcat.core.api.generated.models.LiveRecordingRule
import com.slouchcat.core.browse.recordings.RecordingsUiState
import com.slouchcat.core.browse.testing.recordingStorage
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.player.LiveGuideDays
import com.slouchcat.core.player.LiveGuidePart
import com.slouchcat.core.player.LiveGuideRows
import com.slouchcat.core.player.LiveGuideTimes
import com.slouchcat.core.player.LiveGuideView
import com.slouchcat.core.strings.R
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneOffset
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/**
 * The description of the phone's guide after its design review: «Diesen Sender schauen»,
 * «Aufnehmen», «Frühere» and «Spätere Sendung» keep their place whatever is chosen, also while it
 * loads (H-1), and are in view on every size (H-2, H-3); the text between them scrolls and fades
 * out where more follows (H-4); one form of the day (H-7), and the time of a channel without data
 * (M-2). The clock is fixed: Friday, 20:47 in Zurich.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class LiveTvGuideDescriptionTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private val from = Instant.parse("2026-12-11T19:30:00Z")

    private fun p(title: String, start: String, end: String, description: String? = null, mark: LiveRecordingMark.State? = null) = LiveProgramme(
        Instant.parse(start).atOffset(ZoneOffset.UTC),
        Instant.parse(end).atOffset(ZoneOffset.UTC),
        title,
        description = description,
        recording = mark?.let { LiveRecordingMark("m", it, canEdit = true) },
    )

    private val programmes = listOf(
        p("Krimi", "2026-12-11T19:30:00Z", "2026-12-11T20:30:00Z"),
        p("Die lange Reise durch die Berge und zurück ins Tal der tausend Seen mit allen Verwandten und Freunden von früher", "2026-12-11T20:30:00Z", "2026-12-11T21:30:00Z", "Eine Beschreibung. ".repeat(40)),
        p("Magazin", "2026-12-11T21:30:00Z", "2026-12-11T22:30:00Z", mark = LiveRecordingMark.State.LiveRecordingMarkStatePlanned),
        p("Montagsfilm", "2026-12-14T19:30:00Z", "2026-12-14T21:30:00Z"),
    )
    private val short = Instant.parse("2026-12-11T19:47:00Z")
    private val long = Instant.parse("2026-12-11T20:30:00Z")
    private val planned = Instant.parse("2026-12-11T21:30:00Z")
    private val loading = Instant.parse("2026-12-12T12:00:00Z")
    private val monday = Instant.parse("2026-12-14T19:30:00Z")
    private val empty = Instant.parse("2026-12-14T10:00:00Z")

    private val channels = listOf("Alpenkanal", "Ohne Daten").mapIndexed { n, name -> LiveChannel(id = n + 1L, name = name, number = n + 1, scarce = false, favorite = false, groupIds = emptyList()) }

    private fun ui(time: Instant, row: Int = 0): LiveTvGuideUi {
        val view = LiveGuideView().opened(CLOCK.now, CLOCK.zone, 0).follow(Instant.parse("2026-12-15T19:30:00Z"))
        val gap = Instant.parse("2026-12-12T07:30:00Z")
        val again = Instant.parse("2026-12-14T07:30:00Z")
        val parts = listOf(LiveGuidePart(from, gap, true), LiveGuidePart(gap, again, false), LiveGuidePart(again, view.axis.until, true))
        val rows = LiveGuideRows(channels, parts) { if (it == 1L) programmes else emptyList() }
        return LiveTvGuideUi(GuideState.Ready(rows), view.axis, view.now, view.zone, row, time, place = view.place)
    }

    private var shown by mutableStateOf(ui(short))
    private val events = RecordedGuide()

    private val recordings = LiveTvRecordings(
        state = RecordingsUiState(storage = Loadable.Ready(recordingStorage())),
        images = null,
        events = object : RecordingEvents {
            override fun onStop(recording: LiveRecording) = Unit
            override fun onDeleteRule(rule: LiveRecordingRule) = Unit
        },
        onAll = {},
        onSheet = {},
        onRecord = {},
        onRetry = {},
    )

    private val groups = listOf(LiveTvGroup.Favorites, LiveTvGroup.All, LiveTvGroup.Named(1, "Schweiz"))

    private fun show() = compose.setContent {
        SlouchcatTheme { LiveTvGuide(shown, { null }, events, recordings, bar = {}, groups = groups) }
    }

    private fun choose(time: Instant, row: Int = 0) {
        shown = ui(time, row)
        compose.waitForIdle()
    }

    private fun exists(tag: String) = compose.onAllNodes(hasTestTag(tag)).fetchSemanticsNodes().isNotEmpty()

    private fun bounds(tag: String): Rect = compose.onNodeWithTag(tag).fetchSemanticsNode().let { Rect(it.positionInRoot, androidx.compose.ui.geometry.Size(it.size.width.toFloat(), it.size.height.toFloat())) }

    private fun later(): Rect = compose.onNode(hasContentDescription(s(R.string.liveTv_guideLater))).fetchSemanticsNode().boundsInRoot

    private val locale get() = compose.activity.resources.configuration.locales[0]

    /** Wholly on the screen: nothing of it is clipped away. */
    private fun inFull(tag: String) {
        val node = compose.onNodeWithTag(tag).fetchSemanticsNode()
        assertEquals("$tag is cut", bounds(tag), node.boundsInRoot)
        assertTrue(node.boundsInRoot.width > 0f)
    }

    private fun buttons() {
        show()
        val watch = bounds(LiveTvGuideKeys.WATCH)
        val record = bounds(LiveTvGuideKeys.RECORD)
        val step = later()
        inFull(LiveTvGuideKeys.WATCH)
        inFull(LiveTvGuideKeys.RECORD)
        compose.onNodeWithTag(LiveTvGuideKeys.TITLE).assertIsDisplayed()
        // A short title, a long one, a planned recording, a channel without data, on its way: nothing moves.
        for ((time, row) in listOf(long to 0, planned to 0, monday to 0, short to 1, empty to 1, loading to 0)) {
            choose(time, row)
            assertEquals("watch at $time", watch, bounds(LiveTvGuideKeys.WATCH))
            assertEquals("later at $time", step, later())
            if (exists(LiveTvGuideKeys.RECORD)) assertEquals("record at $time", record, bounds(LiveTvGuideKeys.RECORD))
        }
        choose(long)
        compose.onNodeWithTag(LiveTvGuideKeys.RECORD).assertIsEnabled()
        compose.onNodeWithTag(LiveTvGuideKeys.WATCH).performClick()
        assertEquals(listOf("watch:1"), events.calls)
    }

    @Test @Config(qualifiers = "w360dp-h640dp")
    fun theButtonsKeepTheirPlaceOnASmallPhone() = buttons()

    @Test @Config(qualifiers = "w360dp-h800dp")
    fun theButtonsKeepTheirPlaceOnANarrowPhone() = buttons()

    @Test @Config(qualifiers = PHONE)
    fun theButtonsKeepTheirPlaceOnAPhone() = buttons()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun theButtonsKeepTheirPlaceAtALargeFont() = buttons()

    @Test @Config(qualifiers = "de-w360dp-h800dp", fontScale = 2f)
    fun theButtonsKeepTheirPlaceAtALargeFontOnANarrowPhone() = buttons()

    @Test @Config(qualifiers = "de-w915dp-h412dp-land")
    fun theButtonsKeepTheirPlaceOnATurnedPhone() = buttons()

    @Test @Config(qualifiers = "w915dp-h412dp-land", fontScale = 2f)
    fun theButtonsKeepTheirPlaceOnATurnedPhoneAtALargeFont() = buttons()

    @Test @Config(qualifiers = TABLET)
    fun theButtonsKeepTheirPlaceOnATablet() = buttons()

    @Test @Config(qualifiers = "w800dp-h1280dp")
    fun theButtonsKeepTheirPlaceOnAnUprightTablet() = buttons()

    /** «Aufnehmen» of a recording there already: its page in the same place, what is dangerous in the text that scrolls. */
    @Test @Config(qualifiers = "w360dp-h640dp")
    fun theOtherActionsAreReachedByScrolling() {
        show()
        val record = bounds(LiveTvGuideKeys.RECORD)
        choose(planned)
        assertTrue(!exists(LiveTvGuideKeys.RECORD))
        inFull(LiveTvGuideKeys.OPEN_RECORDING)
        assertEquals(record, bounds(LiveTvGuideKeys.OPEN_RECORDING))
        compose.onNodeWithTag(LiveTvGuideKeys.STOP).performScrollTo().assertIsDisplayed()
        inFull(LiveTvGuideKeys.STOP)
    }

    /** H-4: the last lines fade while more follows, and stand clear at the end. */
    @Test @Config(qualifiers = PHONE)
    fun theTextFadesOnlyWhereMoreFollows() {
        fun ink(): Int {
            // The lowest line of the text that scrolls: how much of it is as bright as text.
            val image = compose.onNodeWithTag(LiveTvGuideKeys.TEXT).captureToImage().asAndroidBitmap()
            var bright = 0
            for (y in image.height - 4 until image.height) for (x in 0 until image.width) if (android.graphics.Color.luminance(image.getPixel(x, y)) > 0.2f) bright++
            return bright
        }
        show()
        choose(long)
        assertEquals("nothing bright at the lower edge", 0, ink())
        compose.onNode(hasText("Eine Beschreibung.", substring = true)).assertExists()
        // The short programme has nothing below: no fade over its text.
        choose(short)
        assertEquals(false, exists(LiveTvGuideKeys.MORE))
        choose(long)
        assertEquals(true, exists(LiveTvGuideKeys.MORE))
    }

    @Test @Config(qualifiers = PHONE)
    fun anotherDayIsNamedLikeInTheDayBar() {
        show()
        choose(monday)
        val day = LiveGuideDays.weekdayAndDate(LocalDate.parse("2026-12-14"), locale)
        val times = s(R.string.liveTv_times, LiveGuideTimes.time(monday, CLOCK.zone, locale), LiveGuideTimes.time(monday.plusSeconds(7200), CLOCK.zone, locale))
        compose.onNodeWithText(day + s(R.string.format_separator) + times).assertIsDisplayed()
    }

    /** M-2 of the code review: without data the description still says which time is chosen. */
    @Test @Config(qualifiers = PHONE)
    fun aChannelWithoutDataNamesTheTime() {
        show()
        choose(empty, row = 1)
        compose.onNodeWithText(LiveGuideDays.weekdayAndDate(LocalDate.parse("2026-12-14"), locale) + s(R.string.format_separator) + LiveGuideTimes.time(empty, CLOCK.zone, locale)).assertIsDisplayed()
        choose(short, row = 1)
        compose.onNodeWithText(LiveGuideTimes.time(short, CLOCK.zone, locale)).assertIsDisplayed()
    }
}
