package com.slouchcat.app.tv.livetv

import androidx.activity.ComponentActivity
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.isFocused
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performKeyInput
import com.slouchcat.app.tv.audio.AudioFeature
import com.slouchcat.app.tv.player.PlayerFeature
import com.slouchcat.app.tv.testing.FakeAuth
import com.slouchcat.app.tv.testing.Pages
import com.slouchcat.app.tv.testing.TV
import com.slouchcat.app.tv.testing.TestAudio
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveChannelList
import com.slouchcat.core.api.generated.models.LiveGroup
import com.slouchcat.core.api.generated.models.LiveGuide
import com.slouchcat.core.api.generated.models.LiveGuideChannel
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.browse.testing.FakeHome
import com.slouchcat.core.browse.testing.FakeRadio
import com.slouchcat.core.browse.testing.FakeRecordings
import com.slouchcat.core.browse.testing.sessionInfo
import com.slouchcat.core.player.LiveGuideDays
import com.slouchcat.core.player.LiveGuideSource
import com.slouchcat.core.player.testing.FakeLiveTvPlayer
import com.slouchcat.core.strings.R
import java.time.Duration
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import java.time.ZoneOffset
import java.util.concurrent.TimeUnit
import kotlin.coroutines.EmptyCoroutineContext
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.Rule
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper

/**
 * The group row and the day bar of the TV's guide (concept 32, E-M23 to E-M26; rule 8), over the page
 * and over the picture: the way of the focus up (grid, days, groups, «Aufnahmen») and down again to
 * the same cell, the focus stays after a jump, «Jetzt», a group on a later day, many groups with
 * the focused chip clear of the fade, held keys, digits, Back and Guide from a row, a group without
 * channels. The clock is fixed: Friday, 11 December 2026, 20:47 in Zurich.
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = TV)
@OptIn(ExperimentalTestApi::class)
class LiveTvGuideBarsTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val pages = Pages(compose)
    private val remote = pages.remote
    private val audio = TestAudio()
    private val player = FakeLiveTvPlayer()
    private var now = Instant.parse("2026-12-11T19:47:00Z")
    private val wednesday = LocalDate.of(2026, 12, 16)

    private var channels = channels(8)

    private fun channels(count: Int) = (1..count).map { LiveChannel(id = it.toLong(), name = "Kanal $it", number = it, scarce = false, favorite = false, groupIds = emptyList()) }
    private var groups = listOf(LiveGroup(1, "Nachrichten", listOf(3, 4)), LiveGroup(2, "Leer", emptyList()))

    /** An hour each, a week long, on every channel: «K3 Folge 24» starts a day after 20:00 of today. */
    private val live = LiveTvFeature(
        player = { _, _ -> player },
        channels = { LiveChannels { ApiResult.Ok(LiveChannelList(channels, groups)) } },
        codecs = { _, _ -> null },
        last = { LastLiveChannel.None },
        background = EmptyCoroutineContext,
        guide = {
            LiveGuideSource { from, hours ->
                val first = Instant.parse("2026-12-11T19:00:00Z")
                val until = from.plus(Duration.ofHours(hours.toLong()))
                ApiResult.Ok(
                    LiveGuide(
                        channels.map { channel ->
                            val programmes = (0 until HOURS).map { it to first.plusSeconds(it * 3600L) }.filter { (_, at) -> at < until && at.plusSeconds(3600) > from }
                            LiveGuideChannel(channel.id, programmes.map { (n, at) -> LiveProgramme(at.atOffset(ZoneOffset.UTC), at.plusSeconds(3600).atOffset(ZoneOffset.UTC), "K${channel.id} Folge $n") })
                        },
                        first.plusSeconds((HOURS - 1) * 3600L).atOffset(ZoneOffset.UTC),
                    ),
                )
            }
        },
        wallClock = { now },
        zone = { ZoneId.of("Europe/Zurich") },
    )

    private fun s(id: Int, vararg args: Any) = pages.s(id, *args)

    private fun idle(ms: Long = FRAME) {
        compose.mainClock.advanceTimeBy(ms)
        ShadowLooper.idleMainLooper(ms, TimeUnit.MILLISECONDS)
        remote.settle()
    }

    private fun nodes(tag: String) = compose.onAllNodes(hasTestTag(tag), useUnmergedTree = true).fetchSemanticsNodes()

    private fun exists(tag: String) = nodes(tag).isNotEmpty()

    private fun assertFocusOn(tag: String) {
        val node = compose.onAllNodes(hasTestTag(tag)).fetchSemanticsNodes().singleOrNull()
        assertTrue("$tag is not there, focus: ${remote.focusedLabel()}", node != null)
        assertTrue("$tag has no focus: ${remote.focusedLabel()}", node!!.config.getOrElse(SemanticsProperties.Focused) { false })
    }

    private fun selected(tag: String) = nodes(tag).single().config.getOrNull(SemanticsProperties.Selected)

    private fun day(day: LocalDate) = LiveTvGuideKeys.day(day)

    private fun group(id: Long) = LiveTvGuideKeys.group(LiveTvGroup.Named(id, ""))

    /** A key held for one repeat, with frames before it, so what opened or came back has the focus by then. */
    private fun slowHold(key: Key) {
        compose.onRoot().performKeyInput { keyDown(key) }
        idle()
        idle()
        compose.onRoot().performKeyInput { advanceEventTime(ONE_REPEAT_MS) }
        idle()
        compose.onRoot().performKeyInput { keyUp(key) }
        idle()
    }

    private val all = LiveTvGuideKeys.group(LiveTvGroup.All)

    /** The guide over the page «Fernsehen», or over the picture. */
    private fun openGuide(overPicture: Boolean = false, first: String = "K1 Folge 0") {
        val auth = FakeAuth().apply { info = ApiResult.Ok(sessionInfo().copy(liveTv = true)) }
        val features = com.slouchcat.app.tv.shell.features.filterNot { it is AudioFeature || it is LiveTvFeature || it is PlayerFeature } + audio.feature + live
        pages.show({ it.copy(home = FakeHome(), radio = FakeRadio(), recordings = FakeRecordings()) }, features = features, auth = auth)
        pages.waitFor(s(R.string.nav_liveTv))
        pages.openRail(s(R.string.nav_liveTv))
        idle()
        if (overPicture) {
            remote.ok()
            idle()
            player.picture()
            idle()
        }
        remote.press(Key.Guide)
        idle()
        pages.waitFor(first)
        assertFocusOn(LiveTvGuideKeys.GRID)
    }

    /** Up goes grid, days, groups, «Aufnahmen»; each row takes the focus at its choice; Down the same way back to the same cell. */
    private fun upAndDown() {
        remote.right(2)
        remote.assertFocused("K1 Folge 2")
        remote.up()
        assertFocusOn(day(LocalDate.of(2026, 12, 11)))
        remote.up()
        assertFocusOn(all)
        remote.up()
        assertFocusOn(LiveTvGuideKeys.RECORDINGS)
        // The top: no arrow leaves the guide.
        remote.up()
        remote.left()
        remote.right()
        assertFocusOn(LiveTvGuideKeys.RECORDINGS)
        remote.down()
        assertFocusOn(all)
        remote.down()
        assertFocusOn(day(LocalDate.of(2026, 12, 11)))
        remote.down()
        assertFocusOn(LiveTvGuideKeys.GRID)
        remote.assertFocused("K1 Folge 2")
        // The ends of a row do not lead to the rail or the picture.
        remote.up()
        remote.left(4)
        assertFocusOn(LiveTvGuideKeys.DAY_NOW)
        remote.right(12)
        assertFocusOn(day(LocalDate.of(2026, 12, 18)))
        remote.down()
        // Walking over the days changed nothing: only OK does.
        remote.assertFocused("K1 Folge 2")
    }

    @Test
    fun upAndDownOverThePage() {
        openGuide()
        upAndDown()
        remote.up()
        remote.assertEveryControlReachable(hasAnyAncestor(hasTestTag(LiveTvGuideKeys.GUIDE)))
    }

    @Test
    fun upAndDownOverThePicture() {
        openGuide(overPicture = true)
        upAndDown()
    }

    @Test
    @Config(qualifiers = WIDE_TV)
    fun upAndDownAtTheSecondWidth() {
        openGuide()
        upAndDown()
    }

    /** OK on a day: the focus stays on it, it is marked; Down leads to the same time of that day; «Jetzt» leads back and is never marked. */
    @Test
    fun aDayKeepsTheFocusAndNowLeadsBack() {
        openGuide()
        remote.up()
        remote.right(5)
        assertFocusOn(day(wednesday))
        assertEquals(false, selected(day(wednesday)))
        remote.ok()
        idle()
        assertFocusOn(day(wednesday))
        assertEquals(true, selected(day(wednesday)))
        assertEquals(false, selected(day(LocalDate.of(2026, 12, 11))))
        val name = LiveGuideDays.weekdayAndDate(wednesday, pages.context.resources.configuration.locales[0])
        val said = nodes(LiveTvGuideKeys.ANNOUNCEMENT).single().config[SemanticsProperties.ContentDescription].single()
        assertEquals(s(R.string.liveTv_guideDayShown, name), said.trim())
        // The corner names the day at the left edge.
        assertEquals(name, nodes(LiveTvGuideKeys.CORNER).single().config[SemanticsProperties.Text].single().text)
        remote.down()
        assertFocusOn(LiveTvGuideKeys.GRID)
        remote.assertFocused("K1 Folge 120")
        // The row takes the focus at the day of the grid again, not at its beginning.
        remote.up()
        assertFocusOn(day(wednesday))
        remote.left(6)
        assertFocusOn(LiveTvGuideKeys.DAY_NOW)
        remote.ok()
        idle()
        assertFocusOn(LiveTvGuideKeys.DAY_NOW)
        assertEquals(null, selected(LiveTvGuideKeys.DAY_NOW))
        assertEquals(true, selected(day(LocalDate.of(2026, 12, 11))))
        remote.down()
        remote.assertFocused("K1 Folge 0")
    }

    /** E-M23: a group on a later day keeps day and time and starts at its first channel; the focus stays on the group; after the guide the page shows that group. */
    @Test
    fun aGroupOnALaterDayKeepsDayAndTime() {
        openGuide()
        remote.up()
        remote.right(5)
        remote.ok()
        idle()
        remote.up()
        assertFocusOn(all)
        remote.right()
        remote.ok()
        idle()
        assertFocusOn(group(1))
        assertEquals(true, selected(group(1)))
        assertEquals(true, selected(day(wednesday)))
        assertTrue(!exists(LiveTvGuideKeys.row(1)))
        remote.down()
        assertFocusOn(day(wednesday))
        remote.down()
        remote.assertFocused("K3 Folge 120")
        remote.back()
        idle()
        assertTrue(!exists(LiveTvGuideKeys.GUIDE))
        // The page shows the same group, and the focus is on its first line.
        assertTrue(!exists(LiveTvPageKeys.row(1)))
        assertFocusOn(LiveTvPageKeys.row(3))
    }

    /**
     * L-3 of the review: another group of as many channels puts the cursor on its first one, and that
     * row is in view although the grid held on to the row that stood on top before.
     */
    @Test
    fun anotherGroupShowsItsFirstChannel() {
        channels = channels(50)
        groups = listOf(LiveGroup(1, "Ohne den Ersten", (2L..50L).toList()), LiveGroup(2, "Ohne den Letzten", (1L..49L).toList()))
        openGuide()
        remote.up(2)
        for (choice in 1L..2L) {
            remote.right()
            remote.ok()
            idle()
            assertFocusOn(group(choice))
        }
        val grid = nodes(LiveTvGuideKeys.GRID).single().boundsInRoot
        val row = nodes(LiveTvGuideKeys.row(1)).singleOrNull()?.boundsInRoot
        assertTrue("$row in $grid", row != null && row.height > 0 && row.top >= grid.top && row.bottom <= grid.bottom)
        remote.left(2)
        remote.ok()
        idle()
        remote.down(2)
        remote.assertFocused("K1 Folge 0")
    }

    /** M-3 of the review: after midnight «heute» is gone from the days; the focus on it goes to the chosen day. */
    @Test
    fun midnightWithTheFocusOnTodayLeavesItInTheDays() {
        now = Instant.parse("2026-12-11T22:50:00Z")
        openGuide(first = "K1 Folge 3")
        remote.up()
        assertFocusOn(day(LocalDate.of(2026, 12, 11)))
        now = Instant.parse("2026-12-11T23:01:00Z")
        idle(TICK_MS)
        idle()
        assertTrue(!exists(day(LocalDate.of(2026, 12, 11))))
        assertFocusOn(day(LocalDate.of(2026, 12, 12)))
        remote.down()
        assertFocusOn(LiveTvGuideKeys.GRID)
    }

    /** L-6 of the review: a held Down leaves a row above once; it does not fall through to the grid. */
    @Test
    fun aHeldDownGoesOneRowOnly() {
        openGuide()
        remote.up(3)
        assertFocusOn(LiveTvGuideKeys.RECORDINGS)
        hold(Key.DirectionDown)
        assertFocusOn(all)
        hold(Key.DirectionDown)
        assertFocusOn(day(LocalDate.of(2026, 12, 11)))
        // In the grid a held key moves on, as anywhere in it.
        hold(Key.DirectionDown)
        assertFocusOn(LiveTvGuideKeys.GRID)
        remote.press(Key.ChannelUp, times = 2)
        remote.up()
        hold(Key.DirectionUp)
        assertFocusOn(all)
    }

    /** L-6 of the review: the Guide key held opens or closes the guide once. */
    private fun heldGuideKey(overPicture: Boolean) {
        openGuide(overPicture)
        slowHold(Key.Guide)
        assertTrue("closed once", !exists(LiveTvGuideKeys.GUIDE))
        slowHold(Key.Guide)
        assertTrue("open once", exists(LiveTvGuideKeys.GUIDE))
        assertFocusOn(LiveTvGuideKeys.GRID)
    }

    @Test
    fun aHeldGuideKeyActsOnceOverThePage() = heldGuideKey(overPicture = false)

    @Test
    fun aHeldGuideKeyActsOnceOverThePicture() = heldGuideKey(overPicture = true)

    /** L-1 of the review: the server's list no longer has the chosen group; the row takes the focus at its first chip, no matter what is marked. */
    @Test
    fun aDeletedGroupIsNoTrap() {
        val gone = LiveTvGroup.Named(9, "Weg")
        var list by mutableStateOf(listOf(LiveTvGroup.All, LiveTvGroup.Named(1, "Nachrichten"), gone))
        lateinit var bar: GuideBar
        remote.show {
            bar = rememberGuideBar()
            GuideGroups(bar, list, gone, onGroup = {}, onUp = {}, onDown = {})
        }
        bar.enter()
        idle()
        assertFocusOn(group(9))
        list = listOf(LiveTvGroup.All, LiveTvGroup.Named(1, "Nachrichten"))
        idle()
        idle()
        // The focus was on the group that went.
        assertFocusOn(all)
        remote.right()
        bar.enter()
        idle()
        assertFocusOn(all)
    }

    /** Over the picture the group is the one of the ring: Channel + goes on inside it. */
    @Test
    fun aGroupOverThePictureIsTheOneOfTheRing() {
        openGuide(overPicture = true)
        remote.up(2)
        remote.right()
        remote.ok()
        idle()
        remote.back()
        idle()
        assertTrue(!exists(LiveTvGuideKeys.GUIDE))
        remote.press(Key.ChannelUp)
        idle(1_000)
        assertTrue(player.opens.toString(), player.opens.last().contains("/live/channels/3/") || player.opens.last().contains("/live/channels/4/"))
    }

    /** A group without channels says so; Down does not leave the days, another group is a way on. */
    @Test
    fun aGroupWithoutChannelsIsNoTrap() {
        openGuide()
        remote.up(2)
        remote.right(2)
        assertFocusOn(group(2))
        remote.ok()
        idle()
        pages.waitFor(s(R.string.liveTv_emptyGroup))
        assertTrue(!exists(LiveTvGuideKeys.GRID))
        assertFocusOn(group(2))
        remote.down(2)
        assertFocusOn(day(LocalDate.of(2026, 12, 11)))
        remote.up()
        remote.left(2)
        remote.ok()
        idle()
        remote.down(2)
        assertFocusOn(LiveTvGuideKeys.GRID)
        remote.assertFocused("K1 Folge 0")
    }

    /** Many groups: every one is reached, and the chip with the focus stands clear of the fade at both edges; the choice as well. */
    @Test
    fun withManyGroupsTheFocusedChipIsNeverInTheFade() {
        groups = (1..25).map { LiveGroup(it.toLong(), "Gruppe Nummer $it", listOf(it.toLong() % 8 + 1)) }
        openGuide()
        remote.up(2)
        assertFocusOn(all)
        val fade = with(compose.density) { TvDimens.xxl.toPx() }
        fun assertClear(tag: String, first: Boolean, last: Boolean) {
            val row = nodes(LiveTvGuideKeys.GROUPS).single().boundsInRoot
            val chip = compose.onAllNodes(hasTestTag(tag)).fetchSemanticsNodes().single().boundsInRoot
            assertTrue("$tag at $chip in $row", chip.left >= row.left + if (first) 0f else fade * CLEAR)
            assertTrue("$tag at $chip in $row", chip.right <= row.right - if (last) 0f else fade * CLEAR)
        }
        for (n in 1..25) {
            remote.right()
            assertFocusOn(group(n.toLong()))
            assertClear(group(n.toLong()), first = false, last = n == 25)
        }
        for (n in 24 downTo 1) {
            remote.left()
            assertFocusOn(group(n.toLong()))
            assertClear(group(n.toLong()), first = false, last = false)
        }
        // Chosen far to the right and left with the arrows: the row takes the focus at the choice again.
        remote.right(14)
        remote.ok()
        idle()
        assertFocusOn(group(15))
        remote.down(2)
        assertFocusOn(LiveTvGuideKeys.GRID)
        remote.up(2)
        assertFocusOn(group(15))
        assertClear(group(15), first = false, last = false)
    }

    /** A held Up ends at the first channel, a held Right at what is on its way; the row above needs a key pressed anew. */
    @Test
    fun aHeldKeyStaysInTheGrid() {
        openGuide()
        remote.down(5)
        remote.assertFocused("K6 Folge 0")
        hold(Key.DirectionUp)
        assertFocusOn(LiveTvGuideKeys.GRID)
        remote.assertFocused("K1 Folge 0")
        hold(Key.DirectionRight)
        assertFocusOn(LiveTvGuideKeys.GRID)
        idle(1_000)
        assertTrue(remote.focusedLabel(), !remote.focusedLabel().contains("Folge 0"))
        hold(Key.DirectionLeft)
        idle(1_000)
        hold(Key.DirectionLeft)
        remote.assertFocused("K1 Folge 0")
        remote.up()
        assertFocusOn(day(LocalDate.of(2026, 12, 11)))
    }

    /** Digits and Channel +/− act on the grid from a row above as well; Back and Guide close the guide from there. */
    @Test
    fun theOtherKeysKeepTheirMeaningInTheRows() {
        openGuide(overPicture = true)
        remote.up()
        remote.press(Key.Four)
        assertFocusOn(LiveTvGuideKeys.GRID)
        remote.assertFocused("K4 Folge 0")
        idle(3_000)
        remote.press(Key.ChannelUp)
        remote.assertFocused("K1 Folge 0")
        remote.up(2)
        remote.press(Key.ChannelDown)
        assertFocusOn(LiveTvGuideKeys.GRID)
        remote.assertFocused("K7 Folge 0")
        remote.press(Key.ChannelUp)
        remote.up(2)
        remote.press(Key.Guide)
        idle()
        assertTrue(!exists(LiveTvGuideKeys.GUIDE))
        remote.press(Key.Guide)
        idle()
        remote.up(2)
        remote.back()
        idle()
        assertTrue(!exists(LiveTvGuideKeys.GUIDE))
        assertTrue(exists(LiveTvKeys.PICTURE))
        assertEquals(1, player.opens.size)
    }

    /** The focus is seen on a day, on the chosen day and on «Jetzt», and the marked cell is another one without it. */
    @Test
    fun theFocusIsVisibleInTheRows() {
        openGuide()
        val grid = compose.onNode(hasTestTag(LiveTvGuideKeys.GRID))
        val today = compose.onNode(hasTestTag(day(LocalDate.of(2026, 12, 11))))
        remote.assertFocusVisible(today, grid)
        remote.assertFocusVisible(compose.onNode(hasTestTag(LiveTvGuideKeys.DAY_NOW)), grid)
        remote.assertFocusVisible(grid, today)
        assertEquals(1, compose.onAllNodes(isFocused()).fetchSemanticsNodes().size)
    }

    private fun hold(key: Key) {
        compose.onRoot().performKeyInput {
            keyDown(key)
            advanceEventTime(HOLD_MS)
            keyUp(key)
        }
        remote.settle()
    }

    private companion object {
        const val FRAME = 100L
        const val HOURS = 7 * 24
        const val HOLD_MS = 2_000L
        const val ONE_REPEAT_MS = 520L
        const val TICK_MS = 16_000L

        /** A focused chip grows a little into the room it keeps. */
        const val CLEAR = 0.7f

        /** The second width (rule 8): a TV that reports 1280 × 720 dp. */
        const val WIDE_TV = "w1280dp-h720dp-land-television-xhdpi"
    }
}
