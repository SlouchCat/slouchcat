package com.slouchcat.app.tv.livetv

import androidx.activity.ComponentActivity
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.semantics.SemanticsActions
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
import com.slouchcat.core.api.generated.models.LiveGroup
import com.slouchcat.core.api.generated.models.LiveUnplayable
import com.slouchcat.core.browse.testing.FakeHome
import com.slouchcat.core.browse.testing.FakeRadio
import com.slouchcat.core.browse.testing.sessionInfo
import com.slouchcat.core.player.LiveAudioTrack
import com.slouchcat.core.player.LiveFavorites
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
import java.util.Locale
import java.util.concurrent.TimeUnit
import kotlin.coroutines.EmptyCoroutineContext

/** The groups of the server, in the operator's order (not by name, not by id). */
internal val NEWS = LiveGroup(id = 12, name = "News", channelIds = emptyList())
internal val HAUPT = LiveGroup(id = 11, name = "Haupt", channelIds = emptyList())
internal val GROUPS = listOf(HAUPT, NEWS)

/** The choice of [group] in the group row. */
internal fun chip(group: LiveGroup) = LiveTvGroup.Named(group.id, group.name)

/**
 * What the server sends along: the groups of [order] with at least one of [channels], each with its
 * channels in the order of [channels] unless [channelOrder] names the order of a group by its id.
 */
internal fun groupsOf(channels: List<LiveChannel>, order: List<LiveGroup> = GROUPS, channelOrder: Map<Long, List<Long>> = emptyMap()) =
    order.filter { g -> channels.any { g.id in it.groupIds } }
        .map { g -> g.copy(channelIds = channelOrder[g.id] ?: channels.filter { g.id in it.groupIds }.map(LiveChannel::id)) }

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

    private fun channel(id: Long, name: String, number: Int, vararg groups: LiveGroup, unplayable: LiveUnplayable? = null) =
        LiveChannel(id = id, name = name, number = number, scarce = false, favorite = false, groupIds = groups.map(LiveGroup::id), unplayable = unplayable)

    private val kultur = LiveGroup(id = 13, name = "Kultur", channelIds = emptyList())

    private var channels = listOf(
        channel(3, "Das Erste", 1, HAUPT),
        channel(5, "ZDF", 2, HAUPT),
        channel(7, "n-tv", 3, NEWS, unplayable = LiveUnplayable.ENCRYPTED),
        channel(9, "Phoenix", 4, NEWS),
        channel(11, "Arte", 12, kultur),
    )

    /** The order of the groups the server sends. */
    private var order = GROUPS + kultur

    /** The order of the channels in a group by its id; a group not named here is by number. */
    private var channelOrder = emptyMap<Long, List<Long>>()

    private val live = LiveTvFeature(
        player = { _, _ -> player },
        channels = { LiveChannels { ApiResult.Ok(LiveChannelList(channels, groupsOf(channels, order, channelOrder))) } },
        codecs = { _, _ -> null },
        last = { last },
        background = EmptyCoroutineContext,
        favorites = { LiveFavorites { id, on -> starred += id to on; starAnswer } },
    )

    /** What `putLiveFavorite` and `deleteLiveFavorite` were asked, and their answer. */
    private val starred = mutableListOf<Pair<Long, Boolean>>()
    private var starAnswer: ApiResult<Unit> = ApiResult.Ok(Unit)

    private fun s(id: Int, vararg args: Any) = pages.s(id, *args)

    /** A profile without a recording folder (concept 32, E-M9): the TV as before, no area, no record button. */
    private val noRecordings = com.slouchcat.core.browse.testing.FakeRecordings(
        storageAnswer = com.slouchcat.core.api.ApiResult.Ok(
            com.slouchcat.core.browse.testing.recordingStorage(com.slouchcat.core.api.generated.models.LiveRecordingFolderState.LiveRecordingFolderStateUnset),
        ),
    )

    private fun idle(ms: Long) {
        compose.mainClock.advanceTimeBy(ms)
        ShadowLooper.idleMainLooper(ms, TimeUnit.MILLISECONDS)
        remote.settle()
    }

    private fun openTv() {
        val auth = FakeAuth().apply { info = ApiResult.Ok(sessionInfo().copy(liveTv = true)) }
        val features = com.slouchcat.app.tv.shell.features.filterNot { it is AudioFeature || it is LiveTvFeature || it is PlayerFeature } + audio.feature + live
        pages.show({ it.copy(home = FakeHome(), radio = FakeRadio(), recordings = noRecordings) }, features = features, auth = auth)
        pages.waitFor(s(R.string.nav_liveTv))
        pages.openRail(s(R.string.nav_liveTv))
        idle(FRAME)
        // The page «Fernsehen» (E-M2, E-M17): OK on its start line opens the live picture.
        compose.onNode(hasTestTag(LiveTvPageKeys.PAGE)).assertExists()
        remote.ok()
        idle(FRAME)
    }

    /** The channel ids asked for, in order. */
    private fun asked(): List<Long> = player.opens.map { it.substringAfter("/live/channels/").substringBefore('/').toLong() }

    private fun panel() = compose.onAllNodes(hasTestTag(LiveTvListKeys.PANEL)).fetchSemanticsNodes()

    private val inPanel = hasAnyAncestor(hasTestTag(LiveTvListKeys.PANEL))

    private val isAudioTrack = SemanticsMatcher("a sound track of the menu") { it.config.getOrNull(SemanticsProperties.TestTag)?.startsWith("livetv-audio-") == true }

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

    /** A key goes down, the frames settle (the list puts the focus on its line), then it goes up: as on a real remote. */
    private fun slowPress(key: Key, held: Long = 0) {
        compose.onRoot().performKeyInput { keyDown(key) }
        idle(FRAME)
        idle(FRAME)
        if (held > 0) {
            compose.onRoot().performKeyInput { advanceEventTime(held) }
            idle(FRAME)
        }
        compose.onRoot().performKeyInput { keyUp(key) }
        idle(FRAME)
    }

    /** N1: the release of the OK that opened the list does not click the line that got the focus meanwhile. */
    @Test
    fun theReleaseOfTheOkThatOpensTheListLeavesItOpen() {
        openTv()
        player.picture()
        idle(FRAME)
        slowPress(Key.DirectionCenter)
        assertTrue(panel().isNotEmpty())
        remote.assertFocused("Das Erste")
        assertEquals(1, player.opens.size)
        // The next press is a press of its own: it watches the line.
        remote.down()
        slowPress(Key.DirectionCenter)
        assertTrue(panel().isEmpty())
        assertEquals(listOf(3L, 5L), asked())
    }

    /** N1: OK held on the picture opens the list once; its repeats set no star and its release closes nothing. */
    @Test
    fun okHeldOnThePictureOpensTheListAndSetsNoStar() {
        openTv()
        player.picture()
        idle(FRAME)
        slowPress(Key.DirectionCenter, held = HOLD_MS)
        assertTrue(panel().isNotEmpty())
        remote.assertFocused("Das Erste")
        assertTrue(starred.isEmpty())
        assertTrue(star(3).isEmpty())
        assertEquals(1, player.opens.size)
    }

    /** N1: OK that ends a direct entry on a channel the TV cannot play: its release does not press «Zurück» of the message. */
    @Test
    fun theReleaseOfTheOkThatEndsADirectEntryDoesNotLeaveTheMessage() {
        channels = listOf(channel(3, "Das Erste", 2, HAUPT), channel(7, "n-tv", 1, NEWS, unplayable = LiveUnplayable.ENCRYPTED), channel(11, "Arte", 12, kultur))
        last.id = 3
        openTv()
        player.picture()
        idle(FRAME)
        // «1» is not unique (1 and 12): OK ends the entry on n-tv, which is never asked for.
        remote.press(Key.One)
        slowPress(Key.DirectionCenter)
        pages.waitFor(s(R.string.liveTv_notPlayable))
        remote.assertFocused(s(R.string.common_back))
        compose.onNode(hasTestTag(LiveTvKeys.PICTURE)).assertDoesNotExist()
        assertTrue("the page was left", !player.released)
        assertEquals(listOf(3L), asked())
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
    fun aChannelInTwoGroupsShowsInEachInTheServersOrder() {
        // Package 10: Phoenix is in «News» and in «Haupt»; the server names «News» first.
        channels = listOf(channel(3, "Das Erste", 1, HAUPT), channel(9, "Phoenix", 4, NEWS, HAUPT))
        order = listOf(NEWS, HAUPT)
        openTv()
        player.picture()
        idle(FRAME)
        remote.ok()
        idle(FRAME)
        remote.left()
        remote.assertFocused(s(R.string.liveTv_all))
        remote.right()
        remote.assertFocused("News")
        remote.ok()
        idle(FRAME)
        assertTrue(compose.onAllNodes(hasText("Das Erste") and inPanel, useUnmergedTree = true).fetchSemanticsNodes().isEmpty())
        assertTrue(compose.onAllNodes(hasText("Phoenix") and inPanel, useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty())
        remote.right()
        remote.assertFocused("Haupt")
        remote.ok()
        idle(FRAME)
        assertTrue(compose.onAllNodes(hasText("Das Erste") and inPanel, useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty())
        assertTrue(compose.onAllNodes(hasText("Phoenix") and inPanel, useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty())
        compose.onNode(hasTestTag(LiveTvListKeys.group(chip(HAUPT)))).assertExists()
        remote.back()
        assertTrue(panel().isEmpty())
    }

    @Test
    fun aGroupOfTheServerKeepsItsOwnOrderInTheListAndUpAndDown() {
        // Package 12: «Haupt» is ZDF, Phoenix, Das Erste and «News» Phoenix, Das Erste, n-tv, not by number.
        channels = listOf(channel(3, "Das Erste", 1, HAUPT, NEWS), channel(5, "ZDF", 2, HAUPT), channel(7, "n-tv", 3, NEWS), channel(9, "Phoenix", 4, NEWS, HAUPT))
        order = GROUPS
        channelOrder = mapOf(HAUPT.id to listOf(5L, 9L, 3L), NEWS.id to listOf(9L, 3L, 7L))
        openTv()
        player.picture()
        idle(FRAME)
        remote.ok()
        idle(FRAME)
        remote.left()
        remote.assertFocused(s(R.string.liveTv_all))
        remote.right()
        remote.assertFocused("Haupt")
        remote.ok()
        idle(FRAME)
        remote.down()
        remote.assertFocused("ZDF")
        remote.down()
        remote.assertFocused("Phoenix")
        remote.down()
        remote.assertFocused("Das Erste")
        remote.up()
        remote.assertFocused("Phoenix")
        remote.ok()
        idle(FRAME)
        // prev and next of the request come from the ring in the server's order.
        assertEquals("$STREAM/9/stream?prev=5&next=3", player.opens.last())
        player.picture()
        idle(FRAME)
        remote.up()
        idle(FRAME)
        assertEquals("$STREAM/3/stream?prev=9&next=5", player.opens.last())
        player.picture()
        idle(FRAME)
        remote.up()
        idle(FRAME)
        assertEquals(listOf(3L, 9L, 3L, 5L), asked())
        // A number in the list jumps to its channel, not to the first line at or after it.
        remote.ok()
        idle(FRAME)
        remote.press(Key.One)
        idle(FRAME)
        remote.assertFocused("Das Erste")
        remote.back()
        assertTrue(panel().isEmpty())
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

    /** N4: the list opens during a hold; the release still loads the channel the key came to. */
    @Test
    fun aHeldKeyLoadsAtReleaseAlsoWhenTheListOpenedMeanwhile() {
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
        remote.left()
        assertTrue(panel().isNotEmpty())
        compose.onRoot().performKeyInput { keyUp(Key.DirectionUp) }
        remote.settle()
        assertEquals(whileHeld + 1, player.opens.size)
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
        remote.right()
        remote.assertFocused("Arte")
        remote.left()
        remote.assertFocused("ZDF")
        // Up and Down move between the rows here, they switch no channel; Up comes back to a channel
        // of the row above (the one nearest to the button below).
        val opened = player.opens.size
        remote.down()
        remote.up()
        assertEquals(opened, player.opens.size)
        val focused = remote.focusedLabel()
        assertTrue("a channel to watch along has the focus, «$focused» has it", "ZDF" in focused || "Arte" in focused)
        val before = player.opens.size
        remote.ok()
        idle(FRAME)
        assertEquals(before + 1, player.opens.size)
        assertEquals(if ("ZDF" in focused) 5L else 11L, asked().last())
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
        // Back closes the list, the next Back the overlay, then the picture is left for the page
        // «Fernsehen» (E-M17), which ends the request; Back from the page leaves «Fernsehen».
        remote.back()
        assertTrue(panel().isEmpty())
        idle(OVERLAY_MS)
        remote.back()
        idle(FRAME)
        compose.onNode(hasTestTag(LiveTvKeys.PICTURE)).assertDoesNotExist()
        assertEquals(listOf("stop", "background"), player.calls.takeLast(2))
        compose.onNode(hasTestTag(LiveTvPageKeys.PAGE)).assertExists()
        remote.back()
        idle(FRAME)
        assertTrue(player.released)
    }

    /** OK held on the focused line: the system repeats the key, the first repeat is the long press. */
    private fun holdOk() {
        compose.onRoot().performKeyInput {
            keyDown(Key.DirectionCenter)
            advanceEventTime(HOLD_MS)
            keyUp(Key.DirectionCenter)
        }
        remote.settle()
    }

    private fun star(id: Long) = compose.onAllNodes(hasTestTag(LiveTvListKeys.star(id)), useUnmergedTree = true).fetchSemanticsNodes()

    private fun actions(id: Long) = compose.onNode(hasTestTag(LiveTvListKeys.row(id))).fetchSemanticsNode()
        .config.getOrNull(SemanticsActions.CustomActions).orEmpty().map { it.label }

    @Test
    fun okHeldSetsTheStarAndTheGroupFavoritesShowsIt() {
        openTv()
        player.picture()
        idle(FRAME)
        remote.ok()
        idle(FRAME)
        remote.down()
        remote.assertFocused("ZDF")
        // Without a star there is no «Favoriten»; a screen reader offers the star as an action.
        assertTrue(compose.onAllNodes(hasTestTag(LiveTvListKeys.group(LiveTvGroup.Favorites))).fetchSemanticsNodes().isEmpty())
        assertEquals(listOf(s(R.string.liveTv_addFavorite)), actions(5))
        holdOk()
        idle(FRAME)
        // The star shows at once, the long press watched nothing and the list stays open.
        assertEquals(listOf(5L to true), starred)
        assertTrue(star(5).isNotEmpty())
        assertEquals(listOf(s(R.string.liveTv_removeFavorite)), actions(5))
        assertEquals(listOf(3L), asked())
        assertTrue(panel().isNotEmpty())
        remote.assertFocused("ZDF")
        // «Favoriten» comes first in the group row (11.5): Left to «Alle», Left again.
        remote.left()
        remote.assertFocused(s(R.string.liveTv_all))
        remote.left()
        remote.assertFocused(s(R.string.liveTv_favorites))
        remote.ok()
        idle(FRAME)
        assertTrue(compose.onAllNodes(hasText("Das Erste") and inPanel, useUnmergedTree = true).fetchSemanticsNodes().isEmpty())
        remote.down()
        remote.assertFocused("ZDF")
        // Held again: the star goes, the group stays chosen and says how to fill it.
        holdOk()
        idle(FRAME)
        assertEquals(listOf(5L to true, 5L to false), starred)
        pages.waitFor(s(R.string.liveTv_noFavorites))
        assertTrue(star(5).isEmpty())
    }

    @Test
    fun aRefusedStarGoesBackWithAMessage() {
        starAnswer = ApiResult.NotFound
        openTv()
        player.picture()
        idle(FRAME)
        remote.ok()
        idle(FRAME)
        holdOk()
        idle(FRAME)
        assertEquals(listOf(3L to true), starred)
        pages.waitFor(s(R.string.liveTv_favoriteFailed, "Das Erste"))
        assertTrue(star(3).isEmpty())
        assertEquals(listOf(s(R.string.liveTv_addFavorite)), actions(3))
    }

    private fun language(code: String) = Locale.forLanguageTag(code).getDisplayLanguage(Locale.getDefault()).replaceFirstChar { it.titlecase(Locale.getDefault()) }

    @Test
    fun theSoundTrackIsChosenInThePlayersMenu() {
        player.audio.value = listOf(LiveAudioTrack("de", null, 2, selected = true), LiveAudioTrack("en", null, 6), LiveAudioTrack(null, null, 2))
        openTv()
        player.picture()
        idle(FRAME)
        remote.ok()
        idle(FRAME)
        // «Tonspur» above the groups, reached with the arrows like every control of the list.
        walkList()
        compose.onAllNodes(androidx.compose.ui.test.hasClickAction() and inPanel).fetchSemanticsNodes().forEach { node ->
            assertTrue("unlabelled control", label(node).isNotBlank())
        }
        remote.left()
        remote.up()
        remote.assertFocused(s(R.string.liveTv_audioTrack))
        remote.ok()
        idle(FRAME)
        // The menu of the player: the track that plays has the focus; a track without language has its number.
        remote.assertFocused(language("de"))
        pages.waitFor(s(R.string.liveTv_audioTrackNumber, "3"))
        remote.assertEveryControlReachable(isAudioTrack)
        remote.down()
        remote.assertFocused(language("en"))
        remote.ok()
        idle(FRAME)
        assertEquals(listOf(1), player.audioChoices)
        // The choice closes the menu, the list is there again; nothing was asked for.
        assertTrue(panel().isNotEmpty())
        assertEquals(1, player.opens.size)
        remote.back()
        assertTrue(panel().isEmpty())
        // The audio key of the remote opens the menu in full screen; Back closes it, the picture stays.
        remote.press(Key.MediaAudioTrack)
        idle(FRAME)
        remote.assertFocused(language("en"))
        remote.back()
        idle(FRAME)
        compose.onNode(hasTestTag(LiveTvKeys.PICTURE)).assertExists()
        assertTrue(compose.onAllNodes(hasTestTag(LiveTvKeys.audio(0))).fetchSemanticsNodes().isEmpty())
        assertEquals(1, player.opens.size)
    }

    @Test
    @Config(qualifiers = WIDE_TV)
    fun theStarAndTheSoundTrackHoldAtASecondWidth() {
        player.audio.value = listOf(LiveAudioTrack("de", null, 2, selected = true), LiveAudioTrack("fr", null, 2))
        channels = channels.map { if (it.id == 9L) it.copy(favorite = true) else it }
        openTv()
        player.picture()
        idle(FRAME)
        remote.ok()
        idle(FRAME)
        assertTrue(star(9).isNotEmpty())
        walkList()
        compose.onAllNodes(androidx.compose.ui.test.hasClickAction() and inPanel).fetchSemanticsNodes().forEach { node ->
            assertTrue("unlabelled control", label(node).isNotBlank())
        }
        remote.left()
        remote.assertFocused(s(R.string.liveTv_all))
        remote.left()
        remote.assertFocused(s(R.string.liveTv_favorites))
        remote.up()
        remote.assertFocused(s(R.string.liveTv_audioTrack))
        remote.back()
        assertTrue(panel().isEmpty())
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
