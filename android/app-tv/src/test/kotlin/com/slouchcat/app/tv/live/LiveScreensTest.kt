package com.slouchcat.app.tv.live

import androidx.activity.ComponentActivity
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.test.core.app.ApplicationProvider
import com.slouchcat.app.tv.testing.Dpad
import com.slouchcat.app.tv.testing.TV
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveChannelState
import com.slouchcat.core.api.generated.models.LiveFacetCount
import com.slouchcat.core.api.generated.models.LiveGroupFacet
import androidx.compose.ui.test.assertTextEquals
import com.slouchcat.core.api.generated.models.LiveHome
import com.slouchcat.core.browse.live.LiveArrange
import com.slouchcat.core.browse.live.LiveChannelsUi
import com.slouchcat.core.browse.live.LiveStart
import com.slouchcat.core.browse.testing.testChannel
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.Paged
import com.slouchcat.core.media.data.LiveQuery
import com.slouchcat.core.media.data.LiveZapList
import com.slouchcat.core.strings.R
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
 * The D-pad tests of LS-01, LS-02 and LS-03 of the TV app (concept 28 `14` 3.1 to 3.3, rule 8,
 * AK-L-297): the start focus, every control reached with the arrows and labelled, no focus trap,
 * the keys of the remote (OK, →, Kanal +/−, digits), Back closes what is open and else leaves.
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = TV)
class LiveScreensTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val remote = Dpad(compose)
    private val context = ApplicationProvider.getApplicationContext<android.content.Context>()

    private fun s(id: Int, vararg args: Any) = context.getString(id, *args)

    private val channels = (1L..8L).map { testChannel(it) }

    private fun watch(channel: LiveChannel) = s(R.string.live_channels_watchNumber, channel.number.toString(), channel.name)

    /** Back would leave the page: no callback of the page catches it. */
    private fun backLeaves(): Boolean = !compose.activity.onBackPressedDispatcher.hasEnabledCallbacks()

    private class StartEvents : LiveStartEvents {
        val calls = mutableListOf<String>()
        override fun onTab(tab: LiveTab) { calls += "tab:$tab" }
        override fun onWatch(channel: LiveChannel, list: LiveZapList) { calls += "watch:${channel.id}:$list" }
        override fun onClearRecent() { calls += "clear" }
        override fun onFavorites() { calls += "favorites" }
        override fun onRetry() { calls += "retry" }
    }

    @Test
    fun theStartWithRecentFavouritesAndShortcuts() {
        val events = StartEvents()
        val start = LiveStart(LiveHome(recent = listOf(channels[2], channels[0]), favorites = listOf(channels[1].copy(favorite = true))), total = 8)
        remote.show { LiveStartScreen(Loadable.Ready(start), null, events) }
        remote.assertFocused(watch(channels[2]))
        remote.ok()
        assertEquals("watch:3:Recent", events.calls.last())
        remote.right(2)
        remote.assertFocused(s(R.string.live_home_clearRecent))
        remote.ok()
        assertEquals("clear", events.calls.last())
        remote.down()
        remote.assertFocused(watch(channels[1]))
        remote.right()
        remote.assertFocused(s(R.string.live_home_all))
        remote.ok()
        assertEquals("favorites", events.calls.last())
        remote.down()
        remote.assertFocused(s(R.string.live_home_allChannels))
        remote.ok()
        assertEquals("tab:Channels", events.calls.last())
        // ↑ from the first row leads into the tab row.
        remote.up(3)
        val tab = remote.focusedLabel()
        assertTrue(tab, tab.contains(s(R.string.live_tabs_start)) || tab.contains(s(R.string.live_tabs_channels)))
        assertTrue(backLeaves())
        remote.assertFocusVisible(compose.onNodeWithText(s(R.string.live_tabs_channels)), compose.onNodeWithText(s(R.string.live_tabs_start)))
    }

    @Test
    fun everyControlOfTheStartIsReachable() {
        val start = LiveStart(LiveHome(recent = listOf(channels[2], channels[0]), favorites = listOf(channels[1].copy(favorite = true))), total = 8)
        remote.show { LiveStartScreen(Loadable.Ready(start), null, StartEvents()) }
        // On a fresh page: a row that comes back lands on its last card (focusRestorer), the walk needs the first.
        remote.assertEveryControlReachable()
    }

    @Test
    fun withoutChannelsTheStartSaysSoAndKeepsTheTabs() {
        remote.show { LiveStartScreen(Loadable.Empty, null, StartEvents()) }
        compose.onNodeWithText(s(R.string.live_home_empty_title)).assertIsDisplayed()
        remote.assertFocused(s(R.string.live_tabs_start))
        remote.assertEveryControlReachable()
        assertTrue(backLeaves())
    }

    private class ChannelEvents : LiveChannelsEvents {
        val calls = mutableListOf<String>()
        override fun onTab(tab: LiveTab) { calls += "tab:$tab" }
        override fun onSearch(text: String) { calls += "search:$text" }
        override fun onCountry(code: String?) { calls += "country:$code" }
        override fun onLanguage(code: String?) { calls += "language:$code" }
        override fun onList(list: LiveZapList) { calls += "list:${listKey(list)}" }
        override fun onClear() { calls += "clear" }
        override fun onFavorite(channel: LiveChannel) { calls += "heart:${channel.id}" }
        override fun onWatch(channel: LiveChannel) { calls += "watch:${channel.id}" }
        override fun onNearEnd() = Unit
        override fun onRetry() { calls += "retry" }
    }

    private val facets = listOf(LiveFacetCount("CH", 5), LiveFacetCount("DE", 3))

    @Test
    fun theChannelsAreRowsWithTheHeartAtTheEnd() {
        val events = ChannelEvents()
        val list = channels.mapIndexed { i, c -> if (i == 3) c.copy(state = LiveChannelState.DISTURBED) else c }
        remote.show { LiveChannelsScreen(LiveChannelsUi(countries = facets, all = 8), Paged(Loadable.Ready(list), total = 8), null, events) }
        remote.assertFocused(watch(list[0]))
        // The line of a channel: no programme data in stage 1a; a disturbed one says so.
        remote.assertFocused(s(R.string.live_epg_none))
        remote.ok()
        assertEquals("watch:1", events.calls.last())
        remote.right()
        remote.assertFocused(s(R.string.live_channels_favorite_add, list[0].name))
        remote.ok()
        assertEquals("heart:1", events.calls.last())
        remote.left()
        remote.down(3)
        remote.assertFocused(s(R.string.live_channels_unavailable))
        // Sign and word «Gestört» as on the card and the banner (`14` 3.2).
        remote.assertFocused(s(R.string.live_channels_disturbed))
        // Kanal +/−: seven rows.
        remote.press(Key.ChannelUp)
        remote.assertFocused(watch(list[0]))
        remote.press(Key.ChannelDown)
        remote.assertFocused(watch(list[7]))
        assertTrue(backLeaves())
    }

    @Test
    fun everyControlOfTheChannelsIsReachable() {
        remote.show { LiveChannelsScreen(LiveChannelsUi(countries = facets, all = 8), Paged(Loadable.Ready(channels), total = 8), null, ChannelEvents()) }
        remote.assertEveryControlReachable()
    }

    @Test
    fun aDigitJumpsToTheChannelWithThatNumber() {
        val events = ChannelEvents()
        remote.show { LiveChannelsScreen(LiveChannelsUi(all = 8), Paged(Loadable.Ready(channels), total = 8), null, events) }
        // Numbers 1 to 8: one digit is complete, the switch comes at once.
        remote.press(Key.Five)
        remote.assertFocused(watch(channels[4]))
        // A number without a channel says so.
        remote.press(Key.Nine)
        compose.onNodeWithText(s(R.string.live_player_noChannelNumber, "9")).assertIsDisplayed()
    }

    @Test
    fun theFiltersComeFromTheRightAndBackClosesThemFirst() {
        val events = ChannelEvents()
        var ui by mutableStateOf(LiveChannelsUi(countries = facets, all = 8))
        remote.show { LiveChannelsScreen(ui, Paged(Loadable.Ready(channels), total = 8), null, events) }
        remote.up()
        if (!remote.focusedLabel().contains(s(R.string.live_channels_filters_label))) remote.right()
        remote.assertFocused(s(R.string.live_channels_filters_label))
        remote.ok()
        // Stage 1b: «Gruppe» first, «Land» below it.
        remote.assertFocused(s(R.string.live_channels_group))
        remote.down()
        remote.assertFocused(s(R.string.live_channels_country))
        assertFalse(backLeaves())
        remote.assertEveryControlReachable(hasAnyAncestor(SemanticsMatcher.keyIsDefined(SemanticsProperties.PaneTitle)))
        remote.ok()
        // The countries with their counts; the first entry takes the filter away.
        remote.assertFocused(s(R.string.live_channels_filters_clear))
        remote.down()
        remote.ok()
        assertEquals("country:CH", events.calls.last())
        // Back to the filters, Back closes them.
        remote.assertFocused(s(R.string.live_channels_country))
        remote.back()
        assertTrue(backLeaves())
        // A filter set: «Filter entfernen» next to the chips, the count «3 von 8».
        ui = ui.copy(query = LiveQuery(country = "DE"))
        remote.settle()
        compose.onNodeWithTag(LiveKeys.CLEAR).assertIsDisplayed()
    }

    private val groups = listOf(LiveGroupFacet(2, "Testgruppe Nord", 3), LiveGroupFacet(1, "Testgruppe Süd", 4))

    private fun count(n: Int) = context.resources.getQuantityString(R.plurals.live_channels_count, n, n.toString())

    /** The filters of LS-02 open from the chip «Filter» (↑ from the first row, maybe → past the search). */
    private fun openFilters() {
        remote.up()
        if (!remote.focusedLabel().contains(s(R.string.live_channels_filters_label))) remote.right()
        remote.assertFocused(s(R.string.live_channels_filters_label))
        remote.ok()
    }

    @Test
    fun oneFacetGroupWithAllMyChannelsAndTheGroups() {
        val events = ChannelEvents()
        var ui by mutableStateOf(LiveChannelsUi(countries = facets, groups = groups, allCount = 8, favoritesCount = 2, all = 8))
        var shown by mutableStateOf(Paged(Loadable.Ready(channels), total = 8))
        remote.show { LiveChannelsScreen(ui, shown, null, events) }
        openFilters()
        // `14` LS-02: «Gruppe» first (mockup `ltv02FilterHtml`), then Land and Sprache; no switch «Meine Sender».
        remote.assertFocused(s(R.string.live_channels_group))
        remote.assertFocused(s(R.string.live_channels_allChannels))
        compose.onNodeWithTag(LiveKeys.filter("favorites")).assertDoesNotExist()
        remote.assertEveryControlReachable(hasAnyAncestor(SemanticsMatcher.keyIsDefined(SemanticsProperties.PaneTitle)))
        remote.ok()
        // «Alle Sender», «Meine Sender», then the groups in the order of the administration, each with its count.
        remote.assertFocused(s(R.string.live_channels_allChannels))
        remote.assertFocused(count(8))
        compose.onNodeWithTag(LiveKeys.option("group", null)).assertExists()
        compose.onNodeWithText(s(R.string.live_channels_filters_clear)).assertDoesNotExist()
        remote.assertEveryControlReachable(hasAnyAncestor(SemanticsMatcher.keyIsDefined(SemanticsProperties.PaneTitle)))
        remote.down()
        remote.assertFocused(s(R.string.live_channels_myChannels))
        remote.assertFocused(count(2))
        remote.down(2)
        remote.assertFocused("Testgruppe Süd")
        remote.assertFocused(count(4))
        remote.ok()
        assertEquals("list:g1", events.calls.last())
        // Back in the filters on «Gruppe»; Back closes them.
        remote.assertFocused(s(R.string.live_channels_group))
        remote.back()
        assertTrue(backLeaves())
        // While the group loads its head keeps the line with the name; then «Testgruppe Süd · 4 Sender».
        ui = ui.copy(query = LiveQuery(group = 1), groupName = "Testgruppe Süd")
        shown = Paged(Loadable.Loading)
        remote.settle()
        compose.onNodeWithTag(LiveKeys.GROUP_HEAD).assertTextEquals("Testgruppe Süd")
        shown = Paged(Loadable.Ready(channels.filter { it.id % 2 == 1L }), total = 4)
        remote.settle()
        compose.onNodeWithTag(LiveKeys.GROUP_HEAD).assertTextEquals(context.resources.getQuantityString(R.plurals.live_channels_groupHead, 4, "4", "Testgruppe Süd"))
        compose.onNodeWithText(context.resources.getQuantityString(R.plurals.live_channels_filters_open, 1, 1)).assertIsDisplayed()
        remote.assertEveryControlReachable()
        // The chosen group has the focus in its choice; «Gruppe» names it; «Alle Sender» takes it away.
        openFilters()
        remote.assertFocused("Testgruppe Süd")
        remote.ok()
        remote.assertFocused("Testgruppe Süd")
        remote.up(3)
        remote.assertFocused(s(R.string.live_channels_allChannels))
        remote.ok()
        assertEquals("list:all", events.calls.last())
        remote.back()
        assertTrue(backLeaves())
    }

    @Test
    fun theResetChipIsWholeAndWrapsBesideThePreview() {
        val events = ChannelEvents()
        // Every chip at its longest: a search, «Filter (3)» and «Filter entfernen».
        val ui = LiveChannelsUi(query = LiveQuery(text = "Testsender", country = "CH", language = "de", group = 1), groups = groups, groupName = "Testgruppe Süd", all = 8)
        remote.show { LiveChannelsScreen(ui, Paged(Loadable.Ready(channels.take(1)), total = 1), null, events) }
        compose.onNodeWithTag(LiveKeys.CLEAR).assertIsDisplayed()
        // The whole text, not cut: its layout has no overflow, and the chip ends inside the screen.
        val text = compose.onNodeWithText(s(R.string.live_channels_noMatch_action), useUnmergedTree = true).fetchSemanticsNode()
        val layout = mutableListOf<TextLayoutResult>()
        text.config[SemanticsActions.GetTextLayoutResult].action?.invoke(layout)
        assertFalse(layout.single().hasVisualOverflow)
        val chip = compose.onNodeWithTag(LiveKeys.CLEAR).fetchSemanticsNode().boundsInRoot
        assertTrue(chip.right <= compose.onRoot().fetchSemanticsNode().size.width)
        remote.assertEveryControlReachable()
        assertTrue(backLeaves())
    }

    @Test
    fun aCountryChosenBringsTheFocusBackToLand() {
        val events = ChannelEvents()
        remote.show { LiveChannelsScreen(LiveChannelsUi(countries = facets, groups = groups, all = 8), Paged(Loadable.Ready(channels), total = 8), null, events) }
        openFilters()
        remote.down()
        remote.assertFocused(s(R.string.live_channels_country))
        remote.ok()
        remote.down()
        remote.ok()
        assertEquals("country:CH", events.calls.last())
        remote.assertFocused(s(R.string.live_channels_country))
    }

    @Test
    fun aServerWithoutGroupsOffersAllAndMyChannels() {
        // Before contract 1.48.0 the facets carry no `group` (`docs/dev/VERTRAEGLICHKEIT.md`): «Gruppe» holds all and «Meine Sender».
        val events = ChannelEvents()
        remote.show { LiveChannelsScreen(LiveChannelsUi(countries = facets, allCount = 8, favoritesCount = 0, all = 8), Paged(Loadable.Ready(channels), total = 8), null, events) }
        openFilters()
        remote.assertFocused(s(R.string.live_channels_group))
        remote.ok()
        remote.down()
        remote.assertFocused(s(R.string.live_channels_myChannels))
        remote.down()
        remote.assertFocused(s(R.string.live_channels_myChannels))
        remote.ok()
        assertEquals("list:fav", events.calls.last())
        compose.onNodeWithTag(LiveKeys.GROUP_HEAD).assertDoesNotExist()
        remote.back()
        assertTrue(backLeaves())
    }

    @Test
    fun noChannelMatchesTheFilterOffersToRemoveIt() {
        val events = ChannelEvents()
        remote.show { LiveChannelsScreen(LiveChannelsUi(query = LiveQuery(text = "xyz"), all = 8), Paged(Loadable.Empty), null, events) }
        compose.onNodeWithText(s(R.string.live_channels_noMatch_title)).assertIsDisplayed()
        remote.assertFocused(s(R.string.live_channels_noMatch_action))
        remote.ok()
        assertEquals("clear", events.calls.last())
        remote.assertEveryControlReachable()
    }

    private class FavoriteEvents : LiveFavoritesEvents {
        val calls = mutableListOf<String>()
        override fun onTab(tab: LiveTab) { calls += "tab:$tab" }
        override fun onArrange() { calls += "arrange" }
        override fun onPick(channel: LiveChannel) { calls += "pick:${channel.id}" }
        override fun onMove(direction: Int): Boolean {
            calls += "move:$direction"
            return true
        }
        override fun onCancelMove() { calls += "cancel" }
        override fun onRemove(channel: LiveChannel) { calls += "remove:${channel.id}" }
        override fun onWatch(channel: LiveChannel) { calls += "watch:${channel.id}" }
        override fun onChannels() { calls += "channels" }
        override fun onRetry() { calls += "retry" }
    }

    @Test
    fun myChannelsArrangeWithOkUpDownAndBack() {
        val events = FavoriteEvents()
        val favorites = channels.take(3).map { it.copy(favorite = true) }
        var arrange by mutableStateOf<LiveArrange?>(null)
        remote.show { LiveFavoritesScreen(Loadable.Ready(favorites), arrange, null, events) }
        remote.assertFocused(watch(favorites[0]))
        remote.assertEveryControlReachable()
        remote.ok()
        assertEquals("watch:1", events.calls.last())
        remote.right()
        remote.assertFocused(s(R.string.live_favorites_remove, favorites[0].name))
        remote.left()
        assertTrue(backLeaves())
        // «Ordnen»: OK picks the row up; while it hangs ↑/↓ move it, Back puts it back.
        arrange = LiveArrange()
        remote.settle()
        compose.onNodeWithText(s(R.string.live_favorites_done)).assertIsDisplayed()
        remote.assertFocused(s(R.string.live_favorites_position, 3, favorites[0].name, "1"))
        remote.ok()
        assertEquals("pick:1", events.calls.last())
        arrange = LiveArrange(held = 1, before = listOf(1, 2, 3))
        remote.settle()
        remote.down()
        assertEquals("move:1", events.calls.last())
        remote.up()
        assertEquals("move:-1", events.calls.last())
        // No heart and no tab while a row hangs.
        remote.right()
        remote.assertFocused(favorites[0].name)
        remote.back()
        assertEquals("cancel", events.calls.last())
        arrange = LiveArrange()
        remote.settle()
        remote.back()
        assertEquals("arrange", events.calls.last())
    }

    @Test
    fun withoutFavouritesItLeadsToTheChannels() {
        val events = FavoriteEvents()
        remote.show { LiveFavoritesScreen(Loadable.Empty, null, null, events) }
        remote.assertFocused(s(R.string.live_favorites_empty_action))
        remote.ok()
        assertEquals("channels", events.calls.last())
        remote.assertEveryControlReachable()
        assertTrue(backLeaves())
    }

    @Test
    @Config(qualifiers = "w1280dp-h720dp-land-television-mdpi")
    fun theChannelsOnALargerTv() {
        val events = ChannelEvents()
        remote.show { LiveChannelsScreen(LiveChannelsUi(all = 8), Paged(Loadable.Ready(channels), total = 8), null, events) }
        remote.assertFocused(watch(channels[0]))
        remote.assertEveryControlReachable()
        compose.onNodeWithTag(LiveKeys.row(8)).assertIsDisplayed()
    }
}
