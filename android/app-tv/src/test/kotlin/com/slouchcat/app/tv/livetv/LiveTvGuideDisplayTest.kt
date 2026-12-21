package com.slouchcat.app.tv.livetv

import androidx.activity.ComponentActivity
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.slouchcat.app.tv.testing.Dpad
import com.slouchcat.app.tv.testing.TV
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveGuide
import com.slouchcat.core.api.generated.models.LiveGuideChannel
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveRecordingMark
import com.slouchcat.core.player.LiveGuideDays
import com.slouchcat.core.player.LiveGuideSource
import com.slouchcat.core.player.LiveGuideTimes
import com.slouchcat.core.strings.R
import java.time.Duration
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import java.time.ZoneOffset
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.CompletableDeferred
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper

/**
 * What the guide of the TV shows (concept 32, E-M24): titles in the part of a cell that is in view,
 * a rest too small for one without it but with its marks; what is on its way, what did not load, with
 * «Nochmals» below the last channel; nothing known behind the last programme; the end of the axis;
 * the description that keeps its height. The clock is fixed: Friday, 11 December 2026, 20:47 in Zurich.
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = TV)
class LiveTvGuideDisplayTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val remote = Dpad(compose)
    private val zurich = ZoneId.of("Europe/Zurich")
    private val now = Instant.parse("2026-12-11T19:47:00Z")

    private var channels = (1..3).map { LiveChannel(id = it.toLong(), name = "Kanal $it", number = it, scarce = false, favorite = false, groupIds = emptyList()) }
    private var programmes: Map<Long, List<LiveProgramme>> = emptyMap()
    private var dataUntil: Instant? = null

    /** What the server answers for a window; `null`: the programmes. A gate holds the answer back. */
    private var refuse: ApiResult<LiveGuide>? = null
    private var gate: CompletableDeferred<Unit>? = null
    private var withRecordings = true
    private var groups by mutableStateOf(emptyList<LiveTvGroup>())

    private val vm by lazy {
        LiveTvGuideViewModel(
            LiveGuideSource { from, hours ->
                gate?.await()
                val until = from.plus(Duration.ofHours(hours.toLong()))
                refuse ?: ApiResult.Ok(
                    LiveGuide(
                        channels.map { c -> LiveGuideChannel(c.id, programmes[c.id].orEmpty().filter { it.end.toInstant() > from && it.start.toInstant() < until }) },
                        dataUntil?.atOffset(ZoneOffset.UTC),
                    ),
                )
            },
            clock = { now },
            zone = { zurich },
        )
    }

    private fun p(title: String, start: String, end: String, description: String? = null, mark: Boolean = false, state: LiveRecordingMark.State = LiveRecordingMark.State.LiveRecordingMarkStatePlanned) = LiveProgramme(
        Instant.parse(start).atOffset(ZoneOffset.UTC),
        Instant.parse(end).atOffset(ZoneOffset.UTC),
        title,
        description = description,
        recording = LiveRecordingMark("rec", state, canEdit = true).takeIf { mark },
    )

    private fun s(id: Int, vararg args: Any) = compose.activity.getString(id, *args)

    private val locale get() = compose.activity.resources.configuration.locales[0]

    private fun time(utc: String) = LiveGuideTimes.time(Instant.parse(utc), zurich, locale)

    private fun idle(ms: Long = 300) {
        compose.mainClock.advanceTimeBy(ms)
        ShadowLooper.idleMainLooper(ms, TimeUnit.MILLISECONDS)
        remote.settle()
    }

    private fun open() {
        remote.show {
            val ui by vm.ui.collectAsStateWithLifecycle()
            LiveTvGuide(
                ui,
                logo = { null },
                events = object : LiveTvGuideEvents {
                    override fun onMove(delta: Int) = vm.move(delta)
                    override fun onStep(delta: Int, held: Boolean) = vm.step(delta, held)
                    override fun onDay(day: LocalDate?) = vm.day(day)
                    override fun onGroup(choice: LiveTvGroup) = Unit
                    override fun onJump(number: Int) = vm.jump(number)
                    override fun onWatch(channelId: Long) = Unit
                    override fun onClose() = vm.close()
                    override fun onRetry() = vm.retry()
                },
                choices = GuideChoices(onOpen = { _, _, _ -> }, recordings = GuideRecordings(onRecordKey = { _, _ -> }, onAll = {}).takeIf { withRecordings }),
                groups = groups,
            )
        }
        vm.open(channels, channelId = 1)
        idle()
    }

    private fun nodes(tag: String) = compose.onAllNodes(hasTestTag(tag), useUnmergedTree = true).fetchSemanticsNodes()

    private fun text(tag: String) = nodes(tag).single().config[SemanticsProperties.Text].single().text

    private fun bounds(tag: String) = nodes(tag).single().boundsInRoot

    private fun focused(tag: String) = nodes(tag).single().config.getOrElse(SemanticsProperties.Focused) { false }

    @Test
    fun aTitleStaysInViewAndARestTooSmallKeepsOnlyItsMark() {
        val film = "2026-12-11T18:00:00Z"
        programmes = mapOf(
            1L to listOf(
                p("Ein langer Film", film, "2026-12-11T20:05:00Z", mark = true),
                p("Wetter", "2026-12-11T20:05:00Z", "2026-12-11T20:15:00Z"),
                p("Krimi", "2026-12-11T20:15:00Z", "2026-12-11T22:00:00Z"),
            ),
        )
        dataUntil = Instant.parse("2026-12-11T20:15:00Z")
        open()
        val title = LiveTvGuideKeys.title(1, Instant.parse(film).coerceAtLeast(vm.ui.value.axis.from))
        val column = with(compose.density) { com.slouchcat.app.tv.ui.TvDimens.Card.Wide.toPx() }
        // It began before the axis: its title starts where the cells do.
        assertTrue(bounds(title).left > bounds(LiveTvGuideKeys.GRID).left + column)
        remote.right(2)
        remote.assertFocused("Krimi")
        // The grid stands on the half hour (T-3 of the design review): five minutes of the film are left in view: no letters of it, but its mark.
        assertTrue(nodes(title).isEmpty())
        assertTrue(nodes(LiveTvGuideKeys.marks(1, vm.ui.value.axis.from)).isNotEmpty())
        // The programme that is short as a whole keeps its title.
        assertTrue(nodes(LiveTvGuideKeys.title(1, Instant.parse("2026-12-11T20:05:00Z"))).isNotEmpty())
    }

    /** Eight minutes with a mark leave room for the mark, not for a letter: no lone «…» beside it. */
    @Test
    fun aShortProgrammeWithAMarkShowsNoLoneEllipsis() {
        val start = Instant.parse("2026-12-11T20:25:00Z")
        programmes = mapOf(1L to listOf(p("Wetter", "2026-12-11T20:25:00Z", "2026-12-11T20:33:00Z", mark = true)))
        open()
        assertTrue(nodes(LiveTvGuideKeys.marks(1, start)).isNotEmpty())
        assertTrue(nodes(LiveTvGuideKeys.title(1, start)).isEmpty())
    }

    /** At a large font the description keeps its two lines (the device enlarges a taller line less than two single ones). */
    @Test
    fun aLargeFontKeepsTwoLinesOfTheDescription() {
        org.robolectric.RuntimeEnvironment.setFontScale(1.3f)
        programmes = mapOf(1L to listOf(p("Krimi", "2026-12-11T19:30:00Z", "2026-12-11T21:00:00Z", description = "Eine lange Beschreibung. ".repeat(20))))
        open()
        val layouts = mutableListOf<androidx.compose.ui.text.TextLayoutResult>()
        compose.onNode(androidx.compose.ui.test.hasText("Eine lange", substring = true), useUnmergedTree = true)
            .fetchSemanticsNode().config[androidx.compose.ui.semantics.SemanticsActions.GetTextLayoutResult].action!!(layouts)
        assertEquals(2, layouts.single().lineCount)
    }

    /** L-2 of the review: without recordings the line below the grid keeps its place too, so «Nochmals» moves nothing. */
    @Test
    fun aFailureWithoutRecordingsMovesNothing() {
        withRecordings = false
        programmes = mapOf(1L to listOf(p("Krimi", "2026-12-11T19:30:00Z", "2026-12-11T21:00:00Z")))
        dataUntil = Instant.parse("2026-12-15T20:00:00Z")
        open()
        val grid = bounds(LiveTvGuideKeys.GRID)
        refuse = ApiResult.Offline
        vm.day(LocalDate.of(2026, 12, 14))
        idle()
        assertTrue(nodes(LiveTvGuideKeys.FAILED).isNotEmpty())
        assertEquals(grid, bounds(LiveTvGuideKeys.GRID))
        // L-8: it is the words that are said, not the row with its button.
        val said = nodes(LiveTvGuideKeys.FAILED).single()
        assertTrue(said.config.getOrNull(SemanticsProperties.LiveRegion) == null)
        assertTrue(compose.onAllNodes(androidx.compose.ui.test.hasText(s(R.string.errors_code_unknown)), useUnmergedTree = true).fetchSemanticsNodes().single().config.getOrNull(SemanticsProperties.LiveRegion) != null)
    }

    /** T-4 of the design review: the line of the title holds its letters with what hangs below them («g», «ü» stay whole). */
    @Test
    fun theTitleHasRoomForItsDescenders() {
        programmes = mapOf(1L to listOf(p("Jörg gegen Peggy", "2026-12-11T19:30:00Z", "2026-12-11T21:00:00Z")))
        open()
        val layouts = mutableListOf<androidx.compose.ui.text.TextLayoutResult>()
        val node = nodes(LiveTvGuideKeys.TITLE).single()
        node.config[androidx.compose.ui.semantics.SemanticsActions.GetTextLayoutResult].action!!(layouts)
        val line = layouts.single().getLineBottom(0)
        val room = with(compose.density) { com.slouchcat.app.tv.ui.TvDimens.borderThick.toPx() }
        assertTrue("${node.boundsInRoot.height} for a line of $line", node.boundsInRoot.height >= line + room)
    }

    /** T-5 of the design review: at the last channel a whole row stands on top, and no row is cut anywhere in view. */
    @Test
    fun atTheEndOfTheListAWholeRowStandsOnTop() {
        channels = (1..40).map { LiveChannel(id = it.toLong(), name = "Kanal $it", number = it, scarce = false, favorite = false, groupIds = emptyList()) }
        programmes = mapOf(1L to listOf(p("Krimi", "2026-12-11T19:30:00Z", "2026-12-11T21:00:00Z")))
        open()
        val top = bounds(LiveTvGuideKeys.row(1)).top
        val whole = bounds(LiveTvGuideKeys.row(1)).height
        fun assertWholeOnTop() {
            val rows = channels.flatMap { nodes(LiveTvGuideKeys.row(it.id)) }.map { it.boundsInRoot }.filter { it.height > 0 }
            assertEquals(top, rows.minOf { it.top })
            assertEquals(whole, rows.minBy { it.top }.height)
        }
        assertWholeOnTop()
        vm.jump(40)
        idle()
        assertWholeOnTop()
        remote.assertFocused("Kanal 40")
        val last = bounds(LiveTvGuideKeys.row(40))
        assertEquals(whole, last.height)
        vm.move(-15)
        idle()
        assertWholeOnTop()
    }

    /** T-6 of the design review: the words of the marks stand in the head, also of a cell too narrow for them. */
    @Test
    fun theHeadNamesTheMarksOfTheCell() {
        programmes = mapOf(1L to listOf(p("Wetter", "2026-12-11T19:40:00Z", "2026-12-11T19:55:00Z", mark = true)))
        open()
        val times = s(R.string.liveTv_times, time("2026-12-11T19:40:00Z"), time("2026-12-11T19:55:00Z"))
        val line = "$times · ${s(R.string.liveTv_recordings_mark_planned)}"
        assertTrue(compose.onAllNodes(androidx.compose.ui.test.hasText(line, substring = true), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty())
    }

    /** The second design review: the head and a screen reader say «Aufnahme läuft»; «Läuft» alone would be the programme. */
    @Test
    @Config(qualifiers = "+de")
    fun aRunningRecordingIsNamedInFullWhereNoShapeStandsBesideIt() {
        programmes = mapOf(1L to listOf(p("Krimi", "2026-12-11T19:30:00Z", "2026-12-11T21:00:00Z", mark = true, state = LiveRecordingMark.State.LiveRecordingMarkStateRecording)))
        open()
        val full = s(R.string.liveTv_recordings_state_recording)
        val times = s(R.string.liveTv_times, time("2026-12-11T19:30:00Z"), time("2026-12-11T21:00:00Z"))
        assertTrue(compose.onAllNodes(androidx.compose.ui.test.hasText("$times · $full", substring = true), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty())
        assertTrue(remote.focusedLabel(), remote.focusedLabel().endsWith("· $full"))
        // Beside its shape, in the cell and the legend, the short word stays.
        val short = s(R.string.liveTv_recordings_mark_running)
        assertEquals(short, text(LiveTvGuideKeys.markWord(1, Instant.parse("2026-12-11T19:30:00Z"))))
        assertTrue(short in nodes(LiveTvGuideKeys.LEGEND).single().config[SemanticsProperties.ContentDescription].single())
    }

    /** N-2 of the second code review: the server has no groups any more while the focus is on one; the row goes, the days take it. */
    @Test
    fun theRowOfTheGroupsGoesWithoutTheFocus() {
        programmes = mapOf(1L to listOf(p("Krimi", "2026-12-11T19:30:00Z", "2026-12-11T21:00:00Z")))
        val news = LiveTvGroup.Named(1, "Nachrichten")
        val today = LiveTvGuideKeys.day(LocalDate.of(2026, 12, 11))
        groups = listOf(LiveTvGroup.All, news)
        open()
        remote.up(2)
        remote.right()
        assertTrue(focused(LiveTvGuideKeys.group(news)))
        groups = listOf(LiveTvGroup.All)
        idle()
        assertTrue(nodes(LiveTvGuideKeys.GROUPS).isEmpty())
        assertTrue(remote.focusedLabel(), focused(today))
        // Gone while the focus is elsewhere, it moves nothing.
        groups = listOf(LiveTvGroup.All, news)
        remote.down()
        assertTrue(focused(LiveTvGuideKeys.GRID))
        groups = listOf(LiveTvGroup.All)
        idle()
        assertTrue(focused(LiveTvGuideKeys.GRID))
    }

    /** T-7 of the design review: the line below the grid says what OK does, short and held, with and without recordings. */
    @Test
    fun theLegendSaysWhatOkDoes() {
        programmes = mapOf(1L to listOf(p("Krimi", "2026-12-11T19:30:00Z", "2026-12-11T21:00:00Z")))
        open()
        assertTrue(nodes(LiveTvGuideKeys.LEGEND).single().config[SemanticsProperties.ContentDescription].single().endsWith(s(R.string.tv_liveTv_guideHintRecord)))
    }

    @Test
    fun withoutRecordingsTheLineBelowTheGridSaysWhatOkDoes() {
        withRecordings = false
        programmes = mapOf(1L to listOf(p("Krimi", "2026-12-11T19:30:00Z", "2026-12-11T21:00:00Z")))
        open()
        assertEquals(s(R.string.tv_liveTv_guideHint), text(LiveTvGuideKeys.LEGEND))
    }

    @Test
    fun theRuleForARest() {
        with(com.slouchcat.app.tv.ui.TvDimens) {
            assertTrue(guideTitleRest(width = xl, whole = Card.Wide))
            assertTrue(!guideTitleRest(width = xl, whole = xl))
            assertTrue(!guideTitleRest(width = Menu.Item + m, whole = Card.Wide))
        }
    }

    /** The marked cell says that it is on its way, so the remote does not seem dead; the description as well, at its height. */
    @Test
    fun aCellOnItsWaySaysSoAndNothingBelowMoves() {
        programmes = mapOf(1L to listOf(p("Krimi", "2026-12-11T19:30:00Z", "2026-12-11T21:00:00Z", description = "Ein Fall.\nNoch eine Zeile.\nUnd noch eine.")))
        val hold = CompletableDeferred<Unit>()
        gate = hold
        open()
        assertEquals(s(R.string.common_loading), text(LiveTvGuideKeys.WAITING))
        assertEquals(s(R.string.common_loading), text(LiveTvGuideKeys.TITLE))
        remote.assertFocused(s(R.string.common_loading))
        val grid = bounds(LiveTvGuideKeys.GRID)
        hold.complete(Unit)
        idle()
        assertEquals("Krimi", text(LiveTvGuideKeys.TITLE))
        assertTrue(nodes(LiveTvGuideKeys.WAITING).isEmpty())
        assertEquals(grid, bounds(LiveTvGuideKeys.GRID))
        // Behind it nothing is known: said once, with the time the cursor stands at.
        remote.right()
        assertEquals(s(R.string.liveTv_noGuide), text(LiveTvGuideKeys.TITLE))
        remote.assertFocused(time("2026-12-11T21:00:00Z"))
        assertEquals(grid, bounds(LiveTvGuideKeys.GRID))
    }

    /** A day that does not load: its moment instead of «Wird geladen …», «Nochmals» by Down from the last channel. */
    @Test
    fun aPartThatDoesNotLoadSaysItsMomentAndRetryIsReached() {
        programmes = mapOf(1L to listOf(p("Krimi", "2026-12-11T19:30:00Z", "2026-12-11T21:00:00Z"), p("Spät", "2026-12-15T19:00:00Z", "2026-12-15T21:00:00Z")))
        dataUntil = Instant.parse("2026-12-18T19:00:00Z")
        open()
        val grid = bounds(LiveTvGuideKeys.GRID)
        refuse = ApiResult.Offline
        val tuesday = LocalDate.of(2026, 12, 15)
        vm.day(tuesday)
        idle()
        val moment = LiveGuideDays.weekdayAndDate(tuesday, locale) + s(R.string.format_separator) + time("2026-12-15T19:30:00Z")
        assertEquals(moment, text(LiveTvGuideKeys.TITLE))
        assertEquals(moment, text(LiveTvGuideKeys.WAITING))
        remote.assertFocused(moment)
        assertTrue(nodes(LiveTvGuideKeys.FAILED).isNotEmpty())
        assertEquals("nothing moves", grid, bounds(LiveTvGuideKeys.GRID))
        remote.down(3)
        assertTrue(focused(LiveTvGuideKeys.RETRY))
        remote.left()
        remote.right()
        remote.down()
        assertTrue(focused(LiveTvGuideKeys.RETRY))
        remote.up()
        assertTrue(focused(LiveTvGuideKeys.GRID))
        remote.down()
        refuse = null
        remote.ok()
        idle()
        assertTrue(nodes(LiveTvGuideKeys.FAILED).isEmpty())
        assertTrue(focused(LiveTvGuideKeys.GRID))
        remote.up(2)
        assertEquals("Spät", text(LiveTvGuideKeys.TITLE))
    }

    /** The end of the axis: the last programme can be read, the header names midnight with its date, the corner the day at the edge. */
    @Test
    fun theEndOfTheAxisShowsTheLastProgramme() {
        programmes = mapOf(1L to listOf(p("Letzte Sendung", "2026-12-13T22:45:00Z", "2026-12-14T00:30:00Z")))
        dataUntil = Instant.parse("2026-12-13T22:45:00Z")
        open()
        vm.day(LocalDate.of(2026, 12, 13))
        idle()
        repeat(4) {
            remote.right()
            idle()
        }
        assertEquals("Letzte Sendung", text(LiveTvGuideKeys.TITLE))
        assertEquals(LiveGuideDays.weekdayAndDate(LocalDate.of(2026, 12, 13), locale), text(LiveTvGuideKeys.CORNER))
        val midnight = time("2026-12-13T23:00:00Z") + s(R.string.format_separator) + LiveGuideDays.weekdayAndDate(LocalDate.of(2026, 12, 14), locale)
        assertTrue(compose.onAllNodes(androidx.compose.ui.test.hasText(midnight), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty())
        assertTrue(nodes(LiveTvGuideKeys.title(1, Instant.parse("2026-12-13T22:45:00Z"))).isNotEmpty())
    }
}
