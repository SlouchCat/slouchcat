package com.slouchcat.app.mobile.livetv

import android.content.Context
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertContentDescriptionEquals
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.assertTextEquals
import androidx.compose.ui.test.onChildren
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.assertIsNotSelected
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.test.core.app.ApplicationProvider
import com.slouchcat.app.mobile.testing.assertEveryControlLabelledAndTappable
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveGroup
import com.slouchcat.core.api.generated.models.LiveUnplayable
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.player.LiveTvError
import com.slouchcat.core.player.LiveTvState
import com.slouchcat.core.strings.R
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

internal const val PHONE = "w412dp-h915dp"
internal const val TABLET = "w1280dp-h800dp-land"

internal fun s(id: Int, vararg args: Any): String = ApplicationProvider.getApplicationContext<Context>().getString(id, *args)

/** The groups of the server, in the operator's order (not by name, not by id). */
internal val NEWS = LiveGroup(id = 12, name = "News", channelIds = emptyList())
internal val HAUPT = LiveGroup(id = 11, name = "Haupt", channelIds = emptyList())
internal val GROUPS = listOf(HAUPT, NEWS)

/** The chip of [group]. */
internal fun chip(group: LiveGroup) = LiveTvGroup.Named(group.id, group.name)

internal fun channel(id: Long, name: String, number: Int, vararg groups: LiveGroup, scarce: Boolean = false, unplayable: LiveUnplayable? = null, favorite: Boolean = false) =
    LiveChannel(id = id, name = name, number = number, scarce = scarce, favorite = favorite, groupIds = groups.map(LiveGroup::id), unplayable = unplayable)

/**
 * What the server sends along: the groups of [order] with at least one of [channels], each with its
 * channels in the order of [channels] unless [channelOrder] names the order of a group by its id.
 */
internal fun groupsOf(channels: List<LiveChannel>, order: List<LiveGroup> = GROUPS, channelOrder: Map<Long, List<Long>> = emptyMap()) =
    order.filter { g -> channels.any { g.id in it.groupIds } }
        .map { g -> g.copy(channelIds = channelOrder[g.id] ?: channels.filter { g.id in it.groupIds }.map(LiveChannel::id)) }

internal val CHANNELS = listOf(channel(3, "Das Erste", 1, HAUPT), channel(5, "ZDF", 2, HAUPT), channel(7, "n-tv", 3, NEWS))

/** A list with [CHANNELS] and their groups; channel 3 plays unless [error] or [playing] say otherwise. */
internal fun readyUi(
    channels: List<LiveChannel> = CHANNELS,
    group: LiveTvGroup = LiveTvGroup.All,
    playing: Boolean = true,
    error: LiveTvError? = null,
    running: List<Long> = emptyList(),
    channelOrder: Map<Long, List<Long>> = emptyMap(),
) = LiveTvUi(
    list = ChannelList.Ready(channels, groupsOf(channels, channelOrder = channelOrder)),
    live = LiveTvState(channelId = channels.first().id, playing = playing && error == null, error = error, running = running),
    group = group,
)

/** Records what the live TV page asks for. */
internal class RecordedLiveTv : LiveTvEvents {
    val calls = mutableListOf<String>()
    override fun onRetry() { calls += "retry" }
    override fun onBack() { calls += "back" }
    override fun onPlay(channelId: Long) { calls += "play:$channelId" }
    override fun onStep(delta: Int) { calls += "step:$delta" }
    override fun onGroup(choice: LiveTvGroup) {
        calls += "group:" + when (choice) {
            LiveTvGroup.Favorites -> "Favorites"
            LiveTvGroup.All -> "All"
            is LiveTvGroup.Named -> choice.name
        }
    }
    override fun onFavorite(channelId: Long) { calls += "star:$channelId" }
    override fun onAudio(index: Int) { calls += "audio:$index" }
    override fun onPlayPause() { calls += "playPause" }
    override fun onLive() { calls += "live" }

    /** What [onListShown] said, in order. */
    val listShown = mutableListOf<Boolean>()
    override fun onListShown(shown: Boolean) { listShown += shown }
    override fun onGuide() { calls += "guide" }
}

/** The clock of the tests: 20:47 in Zurich. */
internal val CLOCK = LiveTvClock(java.time.Instant.parse("2026-12-11T19:47:00Z"), java.time.ZoneId.of("Europe/Zurich"))

/** Records what the guide asks for. */
internal class RecordedGuide : LiveTvGuideEvents {
    val calls = mutableListOf<String>()
    override fun onChoose(row: Int, at: java.time.Instant) { calls += "choose:$row:$at" }
    override fun onStep(delta: Int) { calls += "step:$delta" }
    override fun onSeen(from: java.time.Instant, until: java.time.Instant, place: Long, moving: Boolean) = Unit
    override fun onDay(day: java.time.LocalDate?) { calls += "day:${day ?: "now"}" }
    override fun onGroup(choice: LiveTvGroup) { calls += "group:" + LiveTvListKeys.group(choice) }
    override fun onWatch(channelId: Long) { calls += "watch:$channelId" }
    override fun onClose() { calls += "close" }
    override fun onRetry() { calls += "retry" }
}

/**
 * «Senderliste» on the phone (concept 31, 11.5; rule 8): two widths, 200 % font; «Alle» and the
 * groups as chips, a line plays its channel and closes the panel, the channel shown is marked; an
 * empty group says so; without groups there is no choice; «Hier nicht abspielbar» (B.14).
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveTvListScreenTest {
    @get:Rule
    val compose = createComposeRule()

    private val events = RecordedLiveTv()
    private var chosen = 0

    private fun show(ui: LiveTvUi = readyUi()) = compose.setContent {
        SlouchcatTheme { LiveTvChannelList(ui, events, CLOCK, logo = { null }, onChosen = { chosen++ }) }
    }

    private fun list() {
        show()
        compose.onNodeWithTag(LiveTvListKeys.row(3)).assertIsSelected()
        compose.onNodeWithTag(LiveTvListKeys.row(5)).assertIsNotSelected()
        compose.assertEveryControlLabelledAndTappable()
        compose.onNodeWithTag(LiveTvListKeys.group(chip(NEWS))).performClick()
        compose.onNodeWithTag(LiveTvListKeys.group(LiveTvGroup.All)).performClick()
        compose.onNodeWithText("ZDF").performClick()
        assertEquals(listOf("group:News", "group:All", "play:5"), events.calls)
        assertEquals(1, chosen)
    }

    @Test @Config(qualifiers = PHONE)
    fun listPhone() = list()

    @Test @Config(qualifiers = TABLET)
    fun listTablet() = list()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun listPhoneLargeFont() = list()

    @Test @Config(qualifiers = TABLET, fontScale = 2f)
    fun listTabletLargeFont() = list()

    @Test @Config(qualifiers = PHONE)
    fun aGroupShowsOnlyItsChannels() {
        show(readyUi(group = chip(NEWS)))
        compose.onNodeWithText("n-tv").assertExists()
        compose.onNodeWithText("ZDF").assertDoesNotExist()
        compose.onNodeWithTag(LiveTvListKeys.group(chip(NEWS))).assertIsSelected()
    }

    @Test @Config(qualifiers = PHONE)
    fun anEmptyGroupSaysSo() {
        show(readyUi(group = LiveTvGroup.Named(99, "Sport")))
        compose.onNodeWithText(s(R.string.liveTv_emptyGroup)).assertExists()
    }

    @Test @Config(qualifiers = PHONE)
    fun aChannelTheServerMarksUnplayableSaysSoAndStaysChoosable() {
        show(readyUi(channels = listOf(channel(3, "Das Erste", 1), channel(5, "Pay TV", 2, unplayable = LiveUnplayable.ENCRYPTED))))
        compose.onNodeWithText(s(R.string.liveTv_notPlayableHere)).assertExists()
        compose.onNodeWithText("Pay TV").performClick()
        assertEquals(listOf("play:5"), events.calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun withoutGroupsThereIsNoChoice() {
        show(readyUi(channels = listOf(channel(3, "Das Erste", 1), channel(5, "ZDF", 2))))
        assertTrue(compose.onAllNodes(hasTestTag(LiveTvListKeys.GROUPS)).fetchSemanticsNodes().isEmpty())
        compose.onNodeWithText("ZDF").assertExists()
    }

    /** K31-F-52: the star is a button on every line, not a long press; «Favoriten» comes first while the profile has one. */
    private fun stars() {
        show(readyUi(channels = listOf(CHANNELS[0], CHANNELS[1].copy(favorite = true), CHANNELS[2])))
        compose.onNodeWithTag(LiveTvListKeys.star(3)).assertContentDescriptionEquals(s(R.string.liveTv_addFavorite))
        compose.onNodeWithTag(LiveTvListKeys.star(5)).assertContentDescriptionEquals(s(R.string.liveTv_removeFavorite))
        compose.onNodeWithTag(LiveTvListKeys.GROUPS).onChildren().onFirst().assertTextEquals(s(R.string.liveTv_favorites))
        compose.assertEveryControlLabelledAndTappable()
        compose.onNodeWithTag(LiveTvListKeys.star(3)).performClick()
        compose.onNodeWithTag(LiveTvListKeys.star(5)).performClick()
        compose.onNodeWithTag(LiveTvListKeys.group(LiveTvGroup.Favorites)).performClick()
        // The star does not play the channel.
        assertEquals(listOf("star:3", "star:5", "group:Favorites"), events.calls)
        assertEquals(0, chosen)
    }

    @Test @Config(qualifiers = PHONE)
    fun theStarIsAButtonPhone() = stars()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun theStarIsAButtonPhoneLargeFont() = stars()

    @Test @Config(qualifiers = TABLET)
    fun theStarIsAButtonTablet() = stars()

    /** The last star went while «Favoriten» was chosen: the group stays and says how to fill it. */
    @Test @Config(qualifiers = PHONE)
    fun noFavoritesSaysHowToMarkOne() {
        show(readyUi(group = LiveTvGroup.Favorites))
        compose.onNodeWithText(s(R.string.liveTv_noFavorites)).assertExists()
        compose.onNodeWithTag(LiveTvListKeys.group(LiveTvGroup.Favorites)).assertIsSelected()
    }

    /** Package 10: a channel in two groups shows in each; the chips follow the server's order and say its names. */
    private fun twoGroups(group: LiveGroup) {
        val both = listOf(channel(3, "Das Erste", 1, HAUPT), channel(7, "n-tv", 3, NEWS, HAUPT))
        show(readyUi(channels = both, group = chip(group)))
        compose.onNodeWithTag(LiveTvListKeys.group(chip(group))).assertIsSelected().assertTextEquals(group.name)
        compose.onNodeWithText("n-tv").assertExists()
        compose.assertEveryControlLabelledAndTappable()
        compose.onNodeWithText("n-tv").performClick()
        assertEquals(listOf("play:7"), events.calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun aChannelInTwoGroupsShowsInHauptPhone() = twoGroups(HAUPT)

    @Test @Config(qualifiers = TABLET)
    fun aChannelInTwoGroupsShowsInNewsTablet() = twoGroups(NEWS)

    @Test @Config(qualifiers = PHONE)
    fun theChipsFollowTheServersOrder() {
        show(readyUi().copy(list = ChannelList.Ready(CHANNELS, groupsOf(CHANNELS, listOf(NEWS, HAUPT)))))
        compose.onNodeWithTag(LiveTvListKeys.GROUPS).onChildren().assertCountEquals(3)
        compose.onNodeWithTag(LiveTvListKeys.GROUPS).onChildren()[1].assertTextEquals("News")
        compose.onNodeWithTag(LiveTvListKeys.GROUPS).onChildren()[2].assertTextEquals("Haupt")
    }

    /** The channel ids of the lines from top to bottom. */
    private fun lines(): List<Long> = compose.onAllNodes(SemanticsMatcher("a line of the list") { it.config.getOrNull(SemanticsProperties.TestTag)?.startsWith("livetv-row-") == true })
        .fetchSemanticsNodes().sortedBy { it.boundsInRoot.top }.map { it.config[SemanticsProperties.TestTag].removePrefix("livetv-row-").toLong() }

    /**
     * Package 12: a group of the server keeps its own order (`channelIds`), not the numbers; the same
     * channel stands at another place in another group, an id without a channel is passed over, «Alle» is by number.
     */
    private fun ownOrder() {
        val all = listOf(channel(3, "Das Erste", 1, HAUPT, NEWS), channel(5, "ZDF", 2, HAUPT), channel(7, "n-tv", 3, NEWS), channel(9, "Phoenix", 4, NEWS, HAUPT))
        val order = mapOf(NEWS.id to listOf(9L, 3L, 42L, 7L), HAUPT.id to listOf(5L, 3L, 9L))
        var group: LiveTvGroup by mutableStateOf(chip(NEWS))
        compose.setContent {
            SlouchcatTheme { LiveTvChannelList(readyUi(channels = all, group = group, channelOrder = order), events, CLOCK, logo = { null }, onChosen = { chosen++ }) }
        }
        assertEquals(listOf(9L, 3L, 7L), lines())
        compose.assertEveryControlLabelledAndTappable()
        group = chip(HAUPT)
        compose.waitForIdle()
        assertEquals(listOf(5L, 3L, 9L), lines())
        group = LiveTvGroup.All
        compose.waitForIdle()
        assertEquals(listOf(3L, 5L, 7L, 9L), lines())
        compose.onNodeWithText("Phoenix").performClick()
        assertEquals(listOf("play:9"), events.calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun aGroupKeepsTheServersOrderPhone() = ownOrder()

    @Test @Config(qualifiers = TABLET)
    fun aGroupKeepsTheServersOrderTablet() = ownOrder()

    /** Without a star there is no «Favoriten» (B.30). */
    @Test @Config(qualifiers = PHONE)
    fun withoutAStarThereIsNoFavoritesGroup() {
        show()
        assertTrue(compose.onAllNodes(hasTestTag(LiveTvListKeys.group(LiveTvGroup.Favorites))).fetchSemanticsNodes().isEmpty())
    }
}
