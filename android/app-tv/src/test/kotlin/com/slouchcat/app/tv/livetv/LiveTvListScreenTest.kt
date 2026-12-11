package com.slouchcat.app.tv.livetv

import androidx.activity.ComponentActivity
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performKeyInput
import com.slouchcat.app.tv.audio.AudioFeature
import com.slouchcat.app.tv.player.PlayerFeature
import com.slouchcat.app.tv.testing.FakeAuth
import com.slouchcat.app.tv.testing.Pages
import com.slouchcat.app.tv.testing.TV
import com.slouchcat.app.tv.testing.TestAudio
import com.slouchcat.app.tv.testing.label
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveChannelList
import com.slouchcat.core.api.generated.models.LiveUnplayable
import com.slouchcat.core.browse.testing.FakeHome
import com.slouchcat.core.browse.testing.FakeRadio
import com.slouchcat.core.browse.testing.sessionInfo
import com.slouchcat.core.player.LiveTvController
import com.slouchcat.core.player.LiveTvZapping
import com.slouchcat.core.player.testing.FakeLiveTvPlayer
import com.slouchcat.core.strings.R
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper
import java.util.concurrent.TimeUnit
import kotlin.coroutines.EmptyCoroutineContext

/**
 * Zapping on the TV (concept 31, 11.5 and 6.4; package 3; rule 8, K31-F-50, K31-F-51): «Fernsehen»
 * plays the channel watched last at once; the channel list over the picture with its group choice
 * (Left and OK open it, Back closes it); the keys of 11.5 with a fake player; digits; a held key; the
 * channels to watch along when the slots are busy; «Hier nicht abspielbar». Every control of the list
 * reachable and labelled, Back leads out, at two widths.
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = TV)
@OptIn(ExperimentalTestApi::class)
class LiveTvListScreenTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val pages = Pages(compose)
    private val remote = pages.remote
    private val audio = TestAudio()
    private val player = FakeLiveTvPlayer()
    private val last = Remembered()

    private class Remembered(var id: Long? = null) : LastLiveChannel {
        override suspend fun read() = id

        override suspend fun write(channelId: Long) {
            id = channelId
        }
    }

    private fun channel(id: Long, name: String, number: Int, group: String? = null, unplayable: LiveUnplayable? = null) =
        LiveChannel(id = id, name = name, number = number, scarce = false, favorite = false, group = group, unplayable = unplayable)

    private var channels = listOf(
        channel(3, "Das Erste", 1, "Haupt"),
        channel(5, "ZDF", 2, "Haupt"),
        channel(7, "n-tv", 3, "News", unplayable = LiveUnplayable.ENCRYPTED),
        channel(9, "Phoenix", 4, "News"),
        channel(11, "Arte", 12, "Kultur"),
    )

    private val live = LiveTvFeature(
        player = { _, _ -> player },
        channels = { LiveChannels { ApiResult.Ok(LiveChannelList(channels, channels.mapNotNull { it.group }.distinct())) } },
        codecs = { _, _ -> null },
        last = { last },
        background = EmptyCoroutineContext,
    )

    private fun s(id: Int, vararg args: Any) = pages.s(id, *args)

    private fun idle(ms: Long) {
        compose.mainClock.advanceTimeBy(ms)
        ShadowLooper.idleMainLooper(ms, TimeUnit.MILLISECONDS)
        remote.settle()
    }

    private fun openTv() {
        val auth = FakeAuth().apply { info = ApiResult.Ok(sessionInfo().copy(liveTv = true)) }
        val features = com.slouchcat.app.tv.shell.features.filterNot { it is AudioFeature || it is LiveTvFeature || it is PlayerFeature } + audio.feature + live
        pages.show({ it.copy(home = FakeHome(), radio = FakeRadio()) }, features = features, auth = auth)
        pages.waitFor(s(R.string.nav_liveTv))
        pages.openRail(s(R.string.nav_liveTv))
        idle(FRAME)
    }

    /** The channel ids asked for, in order. */
    private fun asked(): List<Long> = player.opens.map { it.substringAfter("/live/channels/").substringBefore('/').toLong() }

    private fun panel() = compose.onAllNodes(hasTestTag(LiveTvListKeys.PANEL)).fetchSemanticsNodes()

    private val inPanel = hasAnyAncestor(hasTestTag(LiveTvListKeys.PANEL))

    private val isGroup = SemanticsMatcher("a group of the list") { it.config.getOrNull(SemanticsProperties.TestTag)?.startsWith("livetv-group-") == true }

    /**
     * Every control of the list reachable, none a trap: the lines with Up, Down and Left (Right on
     * a line opens the programme guide, `LiveTvGuideScreenTest`), the groups with Left and Right.
     */
    private fun walkList() {
        remote.assertEveryControlReachable(inPanel and !isGroup, directions = LIST_MOVES)
        remote.left()
        remote.assertFocused(s(R.string.liveTv_all))
        remote.assertEveryControlReachable(inPanel and isGroup, directions = listOf(Key.DirectionLeft, Key.DirectionRight))
        remote.down()
    }

    @Test
    fun theEntryPlaysTheChannelWatchedLastAtOnce() {
        // K31-F-50: rail entry, OK: the picture. B.13: the channel watched last on this TV.
        last.id = 9
        openTv()
        assertEquals(listOf(9L), asked())
        player.picture()
        idle(FRAME)
        pages.waitFor("Phoenix")
        compose.onNode(hasTestTag(LiveTvKeys.OVERLAY), useUnmergedTree = true).assertIsDisplayed()
    }

    @Test
    fun withoutAChannelWatchedLastTheSmallestNumberPlaysAndIsRemembered() {
        channels = channels.reversed()
        openTv()
        assertEquals(listOf(3L), asked())
        player.picture()
        idle(FRAME)
        assertEquals(3L, last.id)
    }

    @Test
    fun okOpensTheListAtTheChannelShownAndOkWatchesALine() {
        openTv()
        player.picture()
        idle(FRAME)
        remote.ok()
        idle(FRAME)
        assertTrue(panel().isNotEmpty())
        remote.assertFocused("Das Erste")
        // No preview while browsing: moving through the lines asks nothing.
        remote.down()
        remote.down()
        remote.assertFocused("n-tv")
        pages.waitFor(s(R.string.liveTv_notPlayableHere))
        remote.down()
        remote.assertFocused("Phoenix")
        assertEquals(1, player.opens.size)
        remote.ok()
        idle(FRAME)
        assertTrue(panel().isEmpty())
        assertEquals(listOf(3L, 9L), asked())
        remote.assertFocused("Phoenix")
        // Left opens the list as well; Back closes it and the picture stays.
        remote.left()
        idle(FRAME)
        remote.assertFocused("Phoenix")
        assertTrue(panel().isNotEmpty())
        remote.back()
        assertTrue(panel().isEmpty())
        compose.onNode(hasTestTag(LiveTvKeys.PICTURE)).assertExists()
        assertEquals(2, player.opens.size)
    }

    @Test
    fun theGroupChosenIsTheRingOfUpAndDown() {
        openTv()
        player.picture()
        idle(FRAME)
        remote.ok()
        idle(FRAME)
        // Left goes to the group choice, on the group chosen («Alle»).
        remote.left()
        remote.assertFocused(s(R.string.liveTv_all))
        remote.right()
        remote.right()
        remote.assertFocused("News")
        remote.ok()
        idle(FRAME)
        assertTrue(compose.onAllNodes(hasText("Das Erste") and inPanel, useUnmergedTree = true).fetchSemanticsNodes().isEmpty())
        remote.down()
        remote.down()
        remote.assertFocused("Phoenix")
        remote.ok()
        idle(FRAME)
        assertEquals("$STREAM/9/stream?prev=7&next=7", player.opens.last())
        // In full screen Up and Down stay in the group: n-tv is marked, it is shown and not asked for.
        remote.up()
        idle(FRAME)
        pages.waitFor(s(R.string.liveTv_notPlayable))
        assertEquals(listOf(3L, 9L), asked())
        // Zapping goes on from the message.
        remote.up()
        idle(FRAME)
        assertEquals(listOf(3L, 9L, 9L), asked())
    }

    @Test
    fun digitsPickAChannelInFullScreenAndJumpInTheList() {
        openTv()
        player.picture()
        idle(FRAME)
        // «1» is not unique (1 and 12): it shows and waits.
        remote.press(Key.One)
        compose.onNode(hasTestTag(LiveTvKeys.DIGITS), useUnmergedTree = true).assertIsDisplayed()
        pages.waitFor(s(R.string.liveTv_directEntry, "1"))
        remote.press(Key.Two)
        idle(FRAME)
        assertEquals(listOf(3L, 11L), asked())
        compose.onNode(hasTestTag(LiveTvKeys.DIGITS), useUnmergedTree = true).assertDoesNotExist()
        // «1» alone loads after 1.5 s.
        remote.press(Key.One)
        idle(LiveTvZapping.DIGIT_WAIT_MS)
        assertEquals(listOf(3L, 11L, 3L), asked())
        remote.up()
        idle(FRAME)
        // «1» and OK: at once; OK does not open the list then.
        remote.press(Key.One)
        remote.ok()
        idle(FRAME)
        assertEquals(listOf(3L, 11L, 3L, 5L, 3L), asked())
        assertTrue(panel().isEmpty())
        // In the list a number jumps to its line without asking.
        remote.ok()
        idle(FRAME)
        remote.press(Key.Four)
        idle(FRAME)
        remote.assertFocused("Phoenix")
        assertEquals(5, player.opens.size)
    }

    @Test
    fun aHeldKeyShowsTheChannelsAndLoadsAtRelease() {
        channels = channels.map { it.copy(unplayable = null) }
        openTv()
        player.picture()
        idle(FRAME)
        compose.onRoot().performKeyInput {
            keyDown(Key.DirectionUp)
            advanceEventTime(HOLD_MS)
        }
        remote.settle()
        val whileHeld = player.opens.size
        compose.onRoot().performKeyInput { keyUp(Key.DirectionUp) }
        remote.settle()
        // The first press loaded at once, the repeats only showed, the release loads the last one.
        assertEquals(whileHeld + 1, player.opens.size)
        assertEquals(2, whileHeld)
        assertEquals(player.opens.size - 1, player.stops)
    }

    @Test
    fun busySlotsOfferTheChannelsThatRunToWatchAlong() {
        openTv()
        var seen = 0
        var time = 0L
        while (time <= LiveTvController.GIVE_UP_MS) {
            if (player.opens.size > seen) {
                seen = player.opens.size
                player.fail(409, "live_slots_busy", channels = listOf(5, 11))
            }
            idle(FRAME * 5)
            time += FRAME * 5
        }
        pages.waitFor(s(R.string.liveTv_slotsBusyWatch))
        remote.assertFocused("ZDF")
        remote.assertEveryControlReachable()
        // Up and Down move between the rows here, they switch no channel.
        val opened = player.opens.size
        remote.down()
        remote.up()
        assertEquals(opened, player.opens.size)
        remote.right()
        remote.assertFocused("Arte")
        remote.left()
        remote.assertFocused("ZDF")
        val before = player.opens.size
        remote.ok()
        idle(FRAME)
        assertEquals(before + 1, player.opens.size)
        assertEquals(5L, asked().last())
    }

    @Test
    fun everyControlOfTheListIsReachableAndLabelledAndBackLeadsOut() {
        openTv()
        player.picture()
        idle(FRAME)
        remote.ok()
        idle(FRAME)
        walkList()
        compose.onAllNodes(androidx.compose.ui.test.hasClickAction() and inPanel).fetchSemanticsNodes().forEach { node ->
            assertTrue("unlabelled control", label(node).isNotBlank())
        }
        // Channel −/+ move by page; with five channels the last and the first line.
        remote.press(Key.ChannelDown)
        remote.assertFocused("Arte")
        remote.press(Key.ChannelUp)
        remote.assertFocused("Das Erste")
        // Back closes the list, the next Back the overlay, then the page is left.
        remote.back()
        assertTrue(panel().isEmpty())
        idle(OVERLAY_MS)
        remote.back()
        idle(FRAME)
        compose.onNode(hasTestTag(LiveTvKeys.PICTURE)).assertDoesNotExist()
        assertTrue(player.released)
    }

    @Test
    @Config(qualifiers = WIDE_TV)
    fun theListHoldsAtASecondWidth() {
        openTv()
        player.picture()
        idle(FRAME)
        remote.ok()
        idle(FRAME)
        compose.onNode(hasTestTag(LiveTvListKeys.PANEL)).assertIsDisplayed()
        remote.assertFocused("Das Erste")
        walkList()
        remote.back()
        assertTrue(panel().isEmpty())
    }

    private companion object {
        const val FRAME = 100L

        /** Long enough for the system's repeats of a held key. */
        const val HOLD_MS = 1_000L
        const val STREAM = "https://media.example.test/api/v1/live/channels"

        /** The second width (rule 8): a TV that reports 1280 × 720 dp. */
        const val WIDE_TV = "w1280dp-h720dp-land-television-xhdpi"

        /** The keys that move the focus in the list: Right opens the programme guide (`LiveTvGuideScreenTest`). */
        val LIST_MOVES = listOf(Key.DirectionUp, Key.DirectionDown, Key.DirectionLeft)
    }
}
