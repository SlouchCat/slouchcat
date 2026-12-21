package com.slouchcat.app.mobile.livetv

import androidx.activity.ComponentActivity
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToKey
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipe
import androidx.compose.ui.test.swipeUp
import com.slouchcat.app.mobile.recordings.RecordingEvents
import com.slouchcat.app.mobile.testing.assertEveryControlLabelledAndTappable
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveGuide
import com.slouchcat.core.api.generated.models.LiveGuideChannel
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingRule
import com.slouchcat.core.browse.recordings.RecordingsUiState
import com.slouchcat.core.browse.testing.recordingStorage
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.player.LiveGuideDays
import com.slouchcat.core.player.LiveGuideSource
import com.slouchcat.core.strings.R
import java.time.Duration
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneOffset
import java.util.Locale
import kotlinx.coroutines.awaitCancellation
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/**
 * Groups and days above the guide of the phone (concept 32, E-M23 to E-M25; rule 8), with its view
 * model and a week of programmes: both rows and the grid in view together, every control labelled
 * and reached by a tap, Back leads out; a day at the same time; another group keeps it; names and
 * placeholders before the answer; what a cell says stays in view; only what is near the screen is
 * drawn. Native graphics, so text has its real width. The clock is fixed: Friday, 20:47 in Zurich.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class LiveTvGuideDaysScreenTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private val calls = mutableListOf<String>()
    private val asked = mutableListOf<Instant>()
    private var hold = false
    private var refuse = false

    private fun channel(id: Long) = LiveChannel(id = id, name = "Sender $id", number = id.toInt(), scarce = false, favorite = false, groupIds = emptyList())

    private var channels = (1L..12L).map(::channel)
    private val sport = LiveTvGroup.Named(4, "Sport")
    private val groups = listOf(LiveTvGroup.Favorites, LiveTvGroup.All, LiveTvGroup.Named(1, "Schweiz"), LiveTvGroup.Named(2, "Deutschland"), LiveTvGroup.Named(3, "Filme und Serien"), sport)

    private val end = Instant.parse("2026-12-17T19:00:00Z")
    private val long = "Die lange Reise durch die Berge und zurück ins Tal der tausend Seen"

    /** Channel n: programmes of three hours from 18:00 UTC on, up to [end]; channel 3 has none, channel 2 ends on Saturday. */
    private fun programmes(id: Long, from: Instant, until: Instant): List<LiveProgramme> = generateSequence(Instant.parse("2026-12-11T18:00:00Z")) { it.plus(Duration.ofHours(3)) }
        .takeWhile { it <= if (id == 2L) Instant.parse("2026-12-12T18:00:00Z") else end }
        .filter { id != 3L && it < until && it.plus(Duration.ofHours(3)) > from }
        .map { LiveProgramme(it.atOffset(ZoneOffset.UTC), it.plus(Duration.ofHours(3)).atOffset(ZoneOffset.UTC), if (id == 1L) long else "Sendung $id", description = if (id == 1L) "Eine Beschreibung. ".repeat(30) else null) }
        .toList()

    private val source = LiveGuideSource { from, hours ->
        asked += from
        if (hold) awaitCancellation()
        val until = from.plus(Duration.ofHours(hours.toLong()))
        if (refuse) ApiResult.Offline else ApiResult.Ok(LiveGuide(channels.map { LiveGuideChannel(it.id, programmes(it.id, from, until)) }, dataUntil = end.atOffset(ZoneOffset.UTC)))
    }

    private val vm by lazy { LiveTvGuideViewModel(source, { CLOCK.now }, { CLOCK.zone }) }
    private var group by mutableStateOf<LiveTvGroup>(LiveTvGroup.All)

    private val events = object : LiveTvGuideEvents {
        override fun onChoose(row: Int, at: Instant) = vm.choose(row, at)
        override fun onStep(delta: Int) = vm.step(delta)
        override fun onSeen(from: Instant, until: Instant, place: Long, moving: Boolean) = vm.seen(from, until, place, moving)
        override fun onDay(day: LocalDate?) = vm.day(day)
        override fun onGroup(choice: LiveTvGroup) {
            group = choice
            vm.group(choice, if (choice == sport) channels.takeLast(3) else if (choice == LiveTvGroup.Favorites) emptyList() else channels)
        }
        override fun onWatch(channelId: Long) { calls += "watch:$channelId" }
        override fun onClose() { calls += "close" }
        override fun onRetry() = vm.retry()
    }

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

    private fun show(channelId: Long = 1) {
        vm.open(channels, channelId)
        compose.setContent {
            SlouchcatTheme {
                val ui by vm.ui.collectAsState()
                LiveTvGuide(ui, { null }, events, recordings, groups = groups, group = group)
            }
        }
        settle()
    }

    /** The scroll rests (150 ms on the main looper), then what it asked for is drawn. */
    private fun settle() {
        compose.waitForIdle()
        org.robolectric.shadows.ShadowLooper.idleMainLooper(400, java.util.concurrent.TimeUnit.MILLISECONDS)
        compose.waitForIdle()
    }

    private fun exists(matcher: SemanticsMatcher) = compose.onAllNodes(matcher, useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()

    private fun bounds(tag: String): Rect = compose.onNodeWithTag(tag, useUnmergedTree = true).fetchSemanticsNode().boundsInRoot

    private fun tapDay(day: String) {
        compose.onNodeWithTag(LiveTvGuideKeys.DAYS).performScrollToKey(day)
        compose.onNodeWithTag(LiveTvGuideKeys.day(LocalDate.parse(day))).performClick()
        settle()
    }

    private val locale: Locale get() = compose.activity.resources.configuration.locales[0]

    private fun cellTag(node: androidx.compose.ui.semantics.SemanticsNode) = node.config.getOrNull(SemanticsProperties.TestTag).orEmpty()

    private fun cells() = compose.onAllNodes(SemanticsMatcher("cell") { Regex("livetv-guide-cell-\\d+-\\d+").matches(cellTag(it)) }).fetchSemanticsNodes()

    // ---------- the page ----------

    /** Groups, days and grid at once; every control labelled and tappable; a tap on each kind; Back leads out. */
    private fun page() {
        show()
        for (tag in listOf(LiveTvGuideKeys.GROUPS, LiveTvGuideKeys.DAYS, LiveTvGuideKeys.GRID, LiveTvGuideKeys.CORNER, LiveTvGuideKeys.row(1), LiveTvGuideKeys.cell(1, 0))) {
            compose.onNodeWithTag(tag).assertIsDisplayed()
        }
        compose.assertEveryControlLabelledAndTappable()
        compose.onNodeWithTag(LiveTvGuideKeys.group(LiveTvGroup.All)).assertIsSelected()
        compose.onNodeWithTag(LiveTvGuideKeys.day(LocalDate.parse("2026-12-11"))).assertIsSelected()
        // The last group and the last day are reached by scrolling their rows.
        compose.onNodeWithTag(LiveTvGuideKeys.GROUPS).performScrollToKey(LiveTvListKeys.group(sport))
        compose.onNodeWithTag(LiveTvGuideKeys.group(sport)).performClick()
        settle()
        compose.onNodeWithTag(LiveTvGuideKeys.group(sport)).assertIsSelected()
        compose.onNodeWithTag(LiveTvGuideKeys.row(10)).assertIsDisplayed()
        tapDay("2026-12-17")
        compose.onNodeWithTag(LiveTvGuideKeys.day(LocalDate.parse("2026-12-17"))).assertIsSelected()
        compose.activityRule.scenario.onActivity { it.onBackPressedDispatcher.onBackPressed() }
        assertEquals(listOf("close"), calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun pagePhone() = page()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun pagePhoneLargeFont() = page()

    @Test @Config(qualifiers = "w360dp-h640dp")
    fun pageOnASmallPhone() = page()

    @Test @Config(qualifiers = "w915dp-h412dp-land")
    fun pageOnATurnedPhone() = page()

    @Test @Config(qualifiers = TABLET)
    fun pageTablet() = page()

    @Test @Config(qualifiers = TABLET, fontScale = 2f)
    fun pageTabletLargeFont() = page()

    // ---------- the days ----------

    /** E-M25: a day leads to the same time, the corner, the chip and a screen reader name it; the bar follows a scroll; «Jetzt» leads back. */
    @Test @Config(qualifiers = PHONE)
    fun aDayShowsItsProgrammesAtTheSameTime() {
        show()
        fun corner() = compose.onNodeWithTag(LiveTvGuideKeys.CORNER).fetchSemanticsNode().config[SemanticsProperties.Text].single().text
        fun said() = compose.onNodeWithTag(LiveTvGuideKeys.ANNOUNCEMENT).fetchSemanticsNode().config[SemanticsProperties.ContentDescription].single()
        fun name(day: String) = LiveGuideDays.weekdayAndDate(LocalDate.parse(day), locale)
        assertEquals(name("2026-12-11"), corner())
        assertEquals("", said())
        assertTrue("the first two days by their words", exists(hasText(s(R.string.liveTv_recordings_today))) && exists(hasText(s(R.string.liveTv_recordings_tomorrow))))
        tapDay("2026-12-14")
        assertEquals(name("2026-12-14"), corner())
        assertEquals(s(R.string.liveTv_guideDayShown, name("2026-12-14")), said())
        // 72 and 78 hours on, nothing in between.
        assertEquals(listOf(0L, 6L, 72L, 78L), asked.map { Duration.between(vm.ui.value.axis.from, it).toHours() })
        // 20:30 on Monday: the programme of 19:00 stands at the left edge and is marked.
        val marked = cells().single { it.config.getOrNull(SemanticsProperties.Selected) == true }
        assertTrue(marked.config[SemanticsProperties.ContentDescription].single().contains(long))
        assertFalse(exists(hasTestTag(LiveTvGuideKeys.NOW)) && bounds(LiveTvGuideKeys.NOW).width > 0f)
        // Four hours to the right it is Tuesday.
        repeat(5) { compose.onNodeWithTag(LiveTvGuideKeys.GRID).performTouchInput { swipe(centerRight, centerLeft, 600) } }
        settle()
        compose.onNodeWithTag(LiveTvGuideKeys.day(LocalDate.parse("2026-12-15"))).assertIsSelected()
        assertEquals(name("2026-12-15"), corner())
        compose.onNodeWithTag(LiveTvGuideKeys.DAYS).performScrollToKey(LiveTvGuideKeys.DAY_NOW)
        compose.onNodeWithTag(LiveTvGuideKeys.DAY_NOW).performClick()
        settle()
        assertEquals(name("2026-12-11"), corner())
        assertTrue(bounds(LiveTvGuideKeys.NOW).width > 0f)
        assertEquals(s(R.string.liveTv_guideDayShown, s(R.string.liveTv_recordings_today)), said())
    }

    /** E-M23 with item 10 of the third addendum: another group starts at its first channel, day and time stay; an empty one says so. */
    @Test @Config(qualifiers = PHONE)
    fun anotherGroupKeepsTheDay() {
        show(channelId = 12)
        tapDay("2026-12-14")
        val requests = asked.size
        compose.onNodeWithTag(LiveTvGuideKeys.GROUPS).performScrollToKey(LiveTvListKeys.group(sport))
        compose.onNodeWithTag(LiveTvGuideKeys.group(sport)).performClick()
        settle()
        compose.onNodeWithTag(LiveTvGuideKeys.day(LocalDate.parse("2026-12-14"))).assertIsSelected()
        compose.onNodeWithTag(LiveTvGuideKeys.row(10)).assertIsDisplayed()
        assertFalse(exists(hasTestTag(LiveTvGuideKeys.row(1))))
        assertEquals("the loaded windows stay", requests, asked.size)
        compose.onNodeWithTag(LiveTvGuideKeys.GROUPS).performScrollToKey(LiveTvListKeys.group(LiveTvGroup.Favorites))
        compose.onNodeWithTag(LiveTvGuideKeys.group(LiveTvGroup.Favorites)).performClick()
        settle()
        assertTrue(exists(hasText(s(R.string.liveTv_noFavorites))))
        compose.onNodeWithTag(LiveTvGuideKeys.DAYS).assertIsDisplayed()
    }

    // ---------- loading ----------

    /** Item 6 of the third addendum: before the answer the channels, the times and placeholders by the hour; nothing to order. */
    @Test @Config(qualifiers = PHONE)
    fun theChannelsStandBeforeTheAnswer() {
        hold = true
        show()
        compose.onNodeWithTag(LiveTvGuideKeys.row(1)).assertIsDisplayed()
        assertTrue(exists(hasText("Sender 1")))
        assertTrue(exists(hasText(s(R.string.common_loading))))
        assertTrue(cells().isNotEmpty())
        assertTrue(cells().all { it.config[SemanticsProperties.ContentDescription].single().endsWith(s(R.string.common_loading)) })
        assertFalse(exists(hasTestTag(LiveTvGuideKeys.RECORD)))
        compose.assertEveryControlLabelledAndTappable()
    }

    /** L-3 of the code review: a finger that holds the grid still loads nothing; the lifted one does. */
    @Test @Config(qualifiers = PHONE)
    fun nothingLoadsUnderTheFinger() {
        show()
        asked.clear()
        val grid = compose.onNodeWithTag(LiveTvGuideKeys.GRID)
        repeat(9) { grid.performTouchInput { swipe(centerRight, centerLeft, 300) } }
        grid.performTouchInput {
            down(center)
            moveBy(androidx.compose.ui.geometry.Offset(-200f, 0f))
        }
        val before = asked.toList()
        repeat(3) { settle() }
        assertEquals(before, asked)
        grid.performTouchInput { up() }
        settle()
        assertTrue(asked.size > before.size)
    }

    /** A part that fails says so over the grid without moving it; «Nochmals» asks for that part only. */
    @Test @Config(qualifiers = PHONE)
    fun aPartThatFailsIsAskedForAgain() {
        show()
        val grid = bounds(LiveTvGuideKeys.GRID)
        refuse = true
        tapDay("2026-12-15")
        compose.onNodeWithTag(LiveTvGuideKeys.FAILED).assertIsDisplayed()
        assertEquals(grid, bounds(LiveTvGuideKeys.GRID))
        compose.assertEveryControlLabelledAndTappable()
        refuse = false
        asked.clear()
        compose.onNodeWithTag(LiveTvGuideKeys.RETRY).performClick()
        settle()
        assertEquals(listOf(96L, 102L), asked.map { Duration.between(vm.ui.value.axis.from, it).toHours() })
        assertFalse(exists(hasTestTag(LiveTvGuideKeys.FAILED)))
        compose.onNodeWithTag(LiveTvGuideKeys.day(LocalDate.parse("2026-12-15"))).assertIsSelected()
    }

    // ---------- the cells ----------

    /** Items 2 and 3: what a cell says stands in the part in view, also of a long title and of «Keine Programmdaten». */
    @Test @Config(qualifiers = PHONE)
    fun theTitlesStayInView() {
        show()
        tapDay("2026-12-13")
        val left = bounds(LiveTvGuideKeys.row(1)).left + bounds(LiveTvGuideKeys.CORNER).width
        val right = bounds(LiveTvGuideKeys.GRID).right
        val titles = compose.onAllNodes(SemanticsMatcher("title") { Regex("livetv-guide-cell-[1-4]-\\d+-title").matches(cellTag(it)) }, useUnmergedTree = true).fetchSemanticsNodes().filter { it.boundsInRoot.width > 0f }
        assertTrue(titles.size >= 4)
        for (title in titles) {
            val x = title.positionInRoot.x
            assertTrue("${cellTag(title)} from $x to ${x + title.size.width}, grid from $left to $right", x >= left && x + title.size.width <= right + 0.5f)
        }
        // Channel 2 ends on Saturday: «Keine Programmdaten» without «Aufnehmen».
        val empty = cells().single { cellTag(it).startsWith("livetv-guide-cell-2-") && it.boundsInRoot.width > 0f }
        assertTrue(empty.config[SemanticsProperties.ContentDescription].single().contains(s(R.string.liveTv_noGuide)))
        compose.onNodeWithTag(cellTag(empty)).performClick()
        settle()
        assertFalse(exists(hasTestTag(LiveTvGuideKeys.RECORD)))
        assertTrue(exists(hasTestTag(LiveTvGuideKeys.WATCH)))
    }

    /** Item 7: the grid stays where it is, whatever the description says. */
    @Test @Config(qualifiers = PHONE)
    fun theGridStaysWhileTheChoiceChanges() {
        show()
        val grid = bounds(LiveTvGuideKeys.GRID)
        compose.onNodeWithTag(LiveTvGuideKeys.cell(3, 0)).performClick()
        settle()
        assertEquals(grid, bounds(LiveTvGuideKeys.GRID))
    }

    /** Item 9: of 30 000 channels and a week only what is near the screen is there. */
    @Test @Config(qualifiers = PHONE)
    fun onlyWhatIsNearTheScreenIsDrawn() {
        channels = (1L..30_000L).map(::channel)
        // The answer of the test names the first channels only; the others are «Keine Programmdaten».
        val all = channels
        channels = all.take(20)
        vm.open(all, 1)
        compose.setContent {
            SlouchcatTheme {
                val ui by vm.ui.collectAsState()
                LiveTvGuide(ui, { null }, events, recordings, groups = groups, group = group)
            }
        }
        settle()
        repeat(3) { compose.onNodeWithTag(LiveTvGuideKeys.GRID).performTouchInput { swipe(centerRight, centerLeft, 300) } }
        settle()
        val rows = compose.onAllNodes(SemanticsMatcher("row") { cellTag(it).startsWith("livetv-guide-row-") }).fetchSemanticsNodes().size
        assertTrue("$rows rows", rows in 3..12)
        assertTrue("${cells().size} cells in $rows rows", cells().size <= rows * 5)
    }

    /** A turned phone (a new activity) keeps the time and the channels it shows. */
    @Test @Config(qualifiers = PHONE)
    fun theGridKeepsItsPlaceWhenItComesBack() {
        val restoration = androidx.compose.ui.test.junit4.StateRestorationTester(compose)
        vm.open(channels, 1)
        restoration.setContent {
            SlouchcatTheme {
                val ui by vm.ui.collectAsState()
                LiveTvGuide(ui, { null }, events, recordings, groups = groups, group = group)
            }
        }
        settle()
        tapDay("2026-12-14")
        compose.onNodeWithTag(LiveTvGuideKeys.GRID).performTouchInput { swipe(centerRight, centerLeft, 600) }
        compose.onNodeWithTag(LiveTvGuideKeys.GRID).performTouchInput { swipeUp() }
        settle()
        fun shown() = cells().filter { it.boundsInRoot.width > 0f && it.boundsInRoot.height > 40f }.map { cellTag(it) to it.boundsInRoot }.toSet()
        val before = shown()
        restoration.emulateSavedInstanceStateRestore()
        settle()
        assertEquals(before, shown())
    }
}
