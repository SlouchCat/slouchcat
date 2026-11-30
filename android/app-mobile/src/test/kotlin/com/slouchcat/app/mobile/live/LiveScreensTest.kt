package com.slouchcat.app.mobile.live

import android.content.Context
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isHeading
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasParent
import androidx.compose.ui.test.assert
import androidx.compose.ui.test.hasAnyDescendant
import androidx.compose.ui.test.assertIsNotSelected
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.performClick
import androidx.test.core.app.ApplicationProvider
import com.slouchcat.app.mobile.testing.assertEveryControlLabelledAndTappable
import com.slouchcat.app.mobile.testing.assertEveryControlLabelledAndTappableWhenScrolled
import com.slouchcat.app.mobile.testing.reveal
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveChannelState
import com.slouchcat.core.api.generated.models.LiveFacetCount
import com.slouchcat.core.api.generated.models.LiveGroupFacet
import com.slouchcat.core.api.generated.models.LiveHome
import com.slouchcat.core.browse.live.LiveArrange
import com.slouchcat.core.browse.live.LiveChannelsUi
import com.slouchcat.core.browse.live.LiveStart
import com.slouchcat.core.browse.testing.testChannel
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.Paged
import com.slouchcat.core.media.data.LiveQuery
import com.slouchcat.core.media.data.LiveZapList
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

internal val CHANNELS: List<LiveChannel> = (1L..6L).map { testChannel(it) } +
    testChannel(7, name = "Testsender Stoerung", state = LiveChannelState.DISTURBED)

/** «7 Testsender 7 einschalten». */
internal fun watch(channel: LiveChannel) = s(R.string.live_channels_watchNumber, channel.number.toString(), channel.name)

private class StartCalls : LiveStartEvents {
    val calls = mutableListOf<String>()
    override fun onTab(tab: LiveTab) { calls += "tab:$tab" }
    override fun onWatch(channel: LiveChannel, list: LiveZapList) { calls += "watch:${channel.id}:$list" }
    override fun onClearRecent() { calls += "clear" }
    override fun onFavorites() { calls += "favorites" }
    override fun onRetry() { calls += "retry" }
}

private class ChannelsCalls : LiveChannelsEvents {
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

private class FavoritesCalls : LiveFavoritesEvents {
    val calls = mutableListOf<String>()
    override fun onTab(tab: LiveTab) { calls += "tab:$tab" }
    override fun onArrange() { calls += "arrange" }
    override fun onStep(channel: LiveChannel, direction: Int) { calls += "step:${channel.id}:$direction" }
    override fun onRemove(channel: LiveChannel) { calls += "remove:${channel.id}" }
    override fun onWatch(channel: LiveChannel) { calls += "watch:${channel.id}" }
    override fun onChannels() { calls += "channels" }
    override fun onRetry() { calls += "retry" }
}

/**
 * LS-01 «Live-TV-Start» of the phone app (rule 8, concept 28 `14` 3.1): two widths and 200 % font,
 * every control labelled and at least 48 dp, a card switches on with the row's zap list, «Liste
 * leeren», «Alle» of «Meine Sender», the shortcuts; empty and failed.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveStartScreenTest {
    @get:Rule
    val compose = createComposeRule()

    private val events = StartCalls()
    private val start = LiveStart(LiveHome(recent = listOf(CHANNELS[2], CHANNELS[0]), favorites = listOf(CHANNELS[1].copy(favorite = true))), total = 7)

    private fun show(state: Loadable<LiveStart>) = compose.setContent { SlouchcatTheme { LiveStartScreen(state, null, events) } }

    private fun startPage() {
        show(Loadable.Ready(start))
        compose.onNode(hasText(s(R.string.live_home_title)) and isHeading()).assertIsDisplayed()
        compose.assertEveryControlLabelledAndTappableWhenScrolled()
        compose.onNode(hasContentDescription(watch(CHANNELS[2]), substring = true) and hasClickAction()).performClick()
        compose.onNode(hasText(s(R.string.live_home_clearRecent)) and hasClickAction()).performClick()
        compose.onNode(hasContentDescription(s(R.string.app_browse_showAllLabel, s(R.string.live_home_favorites))) and hasClickAction()).performClick()
        compose.reveal(compose.onNode(hasText(s(R.string.live_home_allChannels)) and hasClickAction())).performClick()
        compose.onNode(hasText(s(R.string.live_tabs_channels)) and hasClickAction()).performClick()
        assertEquals(listOf("watch:3:Recent", "clear", "favorites", "tab:Channels", "tab:Channels"), events.calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun startPhone() = startPage()

    @Test @Config(qualifiers = TABLET)
    fun startTablet() = startPage()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun startPhoneLargeFont() = startPage()

    @Test @Config(qualifiers = TABLET, fontScale = 2f)
    fun startTabletLargeFont() = startPage()

    @Test @Config(qualifiers = PHONE)
    fun aFavouriteCardZapsThroughMyChannels() {
        show(Loadable.Ready(start))
        compose.onNode(hasContentDescription(watch(CHANNELS[1]), substring = true) and hasClickAction()).performClick()
        assertEquals("watch:2:Favorites", events.calls.single())
    }

    @Test @Config(qualifiers = PHONE)
    fun withoutChannelsTheEmptyPage() {
        show(Loadable.Empty)
        compose.onNode(hasText(s(R.string.live_home_empty_title))).assertIsDisplayed()
        compose.onNode(hasText(s(R.string.live_home_empty_body))).assertIsDisplayed()
    }

    @Test @Config(qualifiers = PHONE)
    fun aFailedReadOffersRetry() {
        show(Loadable.Failed(LoadError.Failed))
        compose.onNode(hasText(s(R.string.app_state_retry)) and hasClickAction()).performClick()
        assertEquals(listOf("retry"), events.calls)
    }
}

/**
 * LS-02 «Senderübersicht» of the phone app (rule 8, `14` 3.2): two widths and 200 % font, the
 * count, the heart, a row switches on, «Filter» opens LD-09 with Land, Sprache and «Meine Sender»,
 * the active filters remove themselves, no match offers «Filter entfernen».
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveChannelsScreenTest {
    @get:Rule
    val compose = createComposeRule()

    private val events = ChannelsCalls()
    private val ui = LiveChannelsUi(
        countries = listOf(LiveFacetCount("CH", 4), LiveFacetCount("DE", 3)),
        languages = listOf(LiveFacetCount("de", 7)),
        all = 7,
    )

    private fun show(ui: LiveChannelsUi = this.ui, channels: Paged<LiveChannel> = Paged(Loadable.Ready(CHANNELS), CHANNELS.size), sheet: Boolean = false) =
        compose.setContent { SlouchcatTheme { LiveChannelsScreen(ui, channels, null, events, initialFilterSheet = sheet) } }

    private fun channels() {
        show()
        compose.onNode(hasText(s(R.string.live_channels_title)) and isHeading()).assertIsDisplayed()
        compose.onNode(hasText(pluralOf(R.plurals.live_channels_count, 7))).assertExists()
        // A lazy list: the controls on screen (rows below are not composed).
        compose.assertEveryControlLabelledAndTappable()
        compose.onNode(hasContentDescription(s(R.string.live_channels_favorite_add, CHANNELS[0].name)) and hasClickAction()).performClick()
        compose.onNode(hasContentDescription(watch(CHANNELS[1]), substring = true) and hasClickAction()).performClick()
        compose.onNode(hasText(s(R.string.live_channels_filters_label)) and hasClickAction()).performClick()
        compose.onNode(hasText(s(R.string.live_tabs_start)) and hasClickAction()).performClick()
        assertEquals(listOf("heart:1", "watch:2", "tab:Start"), events.calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun channelsPhone() = channels()

    @Test @Config(qualifiers = TABLET)
    fun channelsTablet() = channels()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun channelsPhoneLargeFont() = channels()

    @Test @Config(qualifiers = TABLET, fontScale = 2f)
    fun channelsTabletLargeFont() = channels()

    @Test @Config(qualifiers = PHONE)
    fun aDisturbedChannelSaysSoAndStillSwitchesOn() {
        show()
        val disturbed = CHANNELS.last()
        compose.reveal(compose.onNode(hasContentDescription(watch(disturbed), substring = true) and hasClickAction()))
        // Sign and word «Gestört» as on the card and the banner (`14` 3.2).
        compose.onNode(hasContentDescription(s(R.string.live_channels_disturbed), substring = true) and hasClickAction()).assertExists()
        compose.onNode(hasContentDescription(s(R.string.live_channels_unavailable), substring = true) and hasClickAction()).performClick()
        assertEquals("watch:7", events.calls.single())
    }

    private fun filterSheet() {
        show(sheet = true)
        compose.onNode(hasText(s(R.string.live_channels_country).uppercase())).assertExists()
        compose.assertEveryControlLabelledAndTappableWhenScrolled()
        compose.reveal(compose.onNode(hasText(liveCountry("CH")) and hasClickAction())).performClick()
        // «Meine Sender» is an entry of «Gruppe» (`14` LS-02), no switch.
        compose.reveal(compose.onNode(hasText(s(R.string.live_channels_myChannels)) and hasClickAction())).performClick()
        assertEquals(listOf("country:CH", "list:fav"), events.calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun filterSheetPhone() = filterSheet()

    @Test @Config(qualifiers = TABLET)
    fun filterSheetTablet() = filterSheet()

    private val groups = listOf(LiveGroupFacet(2, "Testgruppe Nord", 3), LiveGroupFacet(1, "Testgruppe Süd", 4))

    /**
     * Stage 1b (`14` 5.9 and LS-02, mockup `chFilterSheet`): «Gruppe» first, one facet: «Alle Sender»,
     * «Meine Sender», the groups in the order of the administration, each with its count like the TV.
     */
    private fun filterSheetWithGroups() {
        show(ui.copy(groups = groups, allCount = 7, favoritesCount = 2), sheet = true)
        val group = compose.onNode(hasText(s(R.string.live_channels_group).uppercase()) and isHeading()).fetchSemanticsNode()
        val country = compose.onNode(hasText(s(R.string.live_channels_country).uppercase()) and isHeading()).fetchSemanticsNode()
        assertTrue("Gruppe above Land", group.boundsInRoot.top < country.boundsInRoot.top)
        compose.assertEveryControlLabelledAndTappableWhenScrolled()
        val order = listOf(LiveZapList.All, LiveZapList.Favorites, LiveZapList.Group(2, "Testgruppe Nord"), LiveZapList.Group(1, "Testgruppe Süd"))
            .map { compose.onNodeWithTag(LiveChannelsKeys.list(it)).fetchSemanticsNode().boundsInRoot.top }
        assertEquals("all, my channels, then the order of the administration", order.sorted(), order)
        // The counts, and «Alle Sender» chosen.
        for ((list, count) in listOf(LiveZapList.All to 7, LiveZapList.Favorites to 2, LiveZapList.Group(1, "Testgruppe Süd") to 4)) {
            compose.onNodeWithTag(LiveChannelsKeys.list(list)).assert(hasAnyDescendant(hasText(pluralOf(R.plurals.live_channels_count, count))))
        }
        compose.onNode(hasText(s(R.string.live_channels_allChannels)) and hasClickAction()).assertIsSelected()
        compose.reveal(compose.onNode(hasText("Testgruppe Süd") and hasClickAction())).performClick()
        compose.reveal(compose.onNode(hasText(s(R.string.live_channels_allChannels)) and hasClickAction())).performClick()
        assertEquals(listOf("list:g1", "list:all"), events.calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun filterSheetWithGroupsPhone() = filterSheetWithGroups()

    @Test @Config(qualifiers = TABLET)
    fun filterSheetWithGroupsTablet() = filterSheetWithGroups()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun filterSheetWithGroupsPhoneLargeFont() = filterSheetWithGroups()

    @Test @Config(qualifiers = PHONE)
    fun aServerWithoutGroupsOffersAllAndMyChannels() {
        // Before contract 1.48.0 the facets carry no `group` (`docs/dev/VERTRAEGLICHKEIT.md`): «Gruppe» holds all and «Meine Sender».
        show(ui.copy(query = LiveQuery(favorites = true)), sheet = true)
        compose.onNode(hasText(s(R.string.live_channels_group).uppercase())).assertExists()
        compose.onNodeWithTag(LiveChannelsKeys.list(LiveZapList.Favorites)).assertExists()
        // The rows of the sheet (the active filter «Meine Sender» stays behind it).
        fun row(list: LiveZapList) = compose.onNode(hasParent(hasTestTag(LiveChannelsKeys.list(list))) and hasClickAction())
        row(LiveZapList.Favorites).assertIsSelected()
        // «Alle Sender» is not chosen while «Meine Sender» is (LD-09, design review 1b).
        row(LiveZapList.All).assertIsNotSelected()
        compose.reveal(row(LiveZapList.All)).performClick()
        assertEquals(listOf("list:all"), events.calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun aGroupHiddenBySearchStaysChosenAndCanBeTakenAway() {
        show(ui.copy(query = LiveQuery(text = "x", group = 1), groups = emptyList(), groupName = "Testgruppe Süd"), sheet = true)
        compose.onNode(hasText(s(R.string.live_channels_allChannels)) and hasClickAction()).assertIsNotSelected()
        compose.reveal(compose.onNode(hasText(s(R.string.live_channels_allChannels)) and hasClickAction())).performClick()
        assertEquals(listOf("list:all"), events.calls)
    }

    private fun groupChosen() {
        // Only the channels of the group: the head «4 Sender» and the rows agree.
        val members = CHANNELS.filter { it.id % 2 == 1L }.map { it.copy(groupIds = listOf(1)) }
        show(ui.copy(query = LiveQuery(group = 1), groups = groups, groupName = "Testgruppe Süd"), Paged(Loadable.Ready(members), members.size))
        val shown = members
        // The head of the group «Testgruppe Süd · 4 Sender» as a heading, «Filter (1)», the group as an active filter.
        val head = ApplicationProvider.getApplicationContext<Context>().resources
            .getQuantityString(R.plurals.live_channels_groupHead, shown.size, shown.size.toString(), "Testgruppe Süd")
        compose.onNodeWithTag(LiveChannelsKeys.GROUP_HEAD).assertIsDisplayed()
        compose.onNode(hasText(head.uppercase()) and isHeading()).assertIsDisplayed()
        compose.onNode(hasText(pluralOf(R.plurals.live_channels_filters_open, 1)) and hasClickAction()).assertExists()
        compose.assertEveryControlLabelledAndTappable()
        // The list is the group: every member a row, no other channel.
        for (channel in members) compose.reveal(compose.onNode(hasContentDescription(watch(channel), substring = true) and hasClickAction())).assertExists()
        for (other in CHANNELS.filter { it.id % 2 == 0L }) compose.onNode(hasContentDescription(watch(other), substring = true) and hasClickAction()).assertDoesNotExist()
        compose.reveal(compose.onNode(hasContentDescription(watch(shown[1]), substring = true) and hasClickAction())).performClick()
        compose.reveal(compose.onNode(hasContentDescription(s(R.string.live_channels_filters_remove, "Testgruppe Süd")) and hasClickAction())).performClick()
        assertEquals(listOf("watch:3", "list:all"), events.calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun aChosenGroupShowsItsHeadPhone() = groupChosen()

    @Test @Config(qualifiers = TABLET)
    fun aChosenGroupShowsItsHeadTablet() = groupChosen()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun aChosenGroupShowsItsHeadPhoneLargeFont() = groupChosen()

    @Test @Config(qualifiers = PHONE)
    fun theActiveFiltersRemoveThemselves() {
        show(ui.copy(query = LiveQuery(country = "DE", favorites = true)), Paged(Loadable.Ready(CHANNELS.take(2)), 2))
        compose.onNode(hasText(pluralOf(R.plurals.live_channels_filters_open, 2)) and hasClickAction()).assertExists()
        compose.onNode(hasContentDescription(s(R.string.live_channels_filters_remove, liveCountry("DE"))) and hasClickAction()).performClick()
        compose.onNode(hasText(s(R.string.live_channels_filters_reset)) and hasClickAction()).performClick()
        assertEquals(listOf("country:null", "clear"), events.calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun noMatchOffersToRemoveTheFilters() {
        show(ui.copy(query = LiveQuery(text = "zzz")), Paged(Loadable.Empty))
        compose.onNode(hasText(s(R.string.live_channels_noMatch_title))).assertIsDisplayed()
        compose.onNode(hasText(s(R.string.live_channels_noMatch_action)) and hasClickAction()).performClick()
        assertEquals(listOf("clear"), events.calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun withoutChannelsTheEmptyText() {
        show(channels = Paged(Loadable.Empty))
        compose.onNode(hasText(s(R.string.live_channels_empty_title))).assertIsDisplayed()
    }
}

/**
 * LS-03 «Meine Sender» of the phone app (rule 8, `14` 3.3): two widths and 200 % font, the heart
 * removes, «Ordnen» gives each row up, down and remove (the ends cannot move further), «Fertig»;
 * empty with «Zu den Sendern».
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveFavoritesScreenTest {
    @get:Rule
    val compose = createComposeRule()

    private val events = FavoritesCalls()
    private val favorites = listOf(CHANNELS[4], CHANNELS[1], CHANNELS[2]).map { it.copy(favorite = true) }

    private fun show(state: Loadable<List<LiveChannel>> = Loadable.Ready(favorites), arrange: LiveArrange? = null) =
        compose.setContent { SlouchcatTheme { LiveFavoritesScreen(state, arrange, null, events) } }

    private fun list() {
        show()
        compose.onNode(hasText(s(R.string.live_favorites_title)) and isHeading()).assertIsDisplayed()
        compose.assertEveryControlLabelledAndTappable()
        compose.onNode(hasContentDescription(s(R.string.live_channels_favorite_remove, favorites[0].name)) and hasClickAction()).performClick()
        compose.onNode(hasContentDescription(watch(favorites[1]), substring = true) and hasClickAction()).performClick()
        compose.onNode(hasText(s(R.string.live_favorites_order)) and hasClickAction()).performClick()
        assertEquals(listOf("remove:5", "watch:2", "arrange"), events.calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun favoritesPhone() = list()

    @Test @Config(qualifiers = TABLET)
    fun favoritesTablet() = list()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun favoritesPhoneLargeFont() = list()

    private fun arranging() {
        show(arrange = LiveArrange())
        compose.assertEveryControlLabelledAndTappable()
        // The first cannot go up, the last cannot go down.
        assertTrue(compose.onAllNodes(hasContentDescription(s(R.string.live_favorites_moveUp, favorites[0].name))).fetchSemanticsNodes().single().config.contains(androidx.compose.ui.semantics.SemanticsProperties.Disabled))
        compose.onNode(hasContentDescription(s(R.string.live_favorites_moveDown, favorites[0].name)) and hasClickAction()).performClick()
        compose.onNode(hasContentDescription(s(R.string.live_favorites_moveUp, favorites[2].name)) and hasClickAction()).performClick()
        compose.onNode(hasContentDescription(s(R.string.live_favorites_remove, favorites[1].name)) and hasClickAction()).performClick()
        compose.onNode(hasText(s(R.string.live_favorites_done)) and hasClickAction()).performClick()
        assertEquals(listOf("step:5:1", "step:3:-1", "remove:2", "arrange"), events.calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun arrangingPhone() = arranging()

    @Test @Config(qualifiers = TABLET)
    fun arrangingTablet() = arranging()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun arrangingPhoneLargeFont() = arranging()

    @Test @Config(qualifiers = PHONE)
    fun withoutFavouritesTheWayToTheChannels() {
        show(Loadable.Empty)
        compose.onNode(hasText(s(R.string.live_favorites_empty_title))).assertIsDisplayed()
        compose.onAllNodes(hasText(s(R.string.live_favorites_empty_action)) and hasClickAction()).onFirst().performClick()
        assertEquals(listOf("channels"), events.calls)
    }
}

/** The name of a country as the page shows it. */
internal fun liveCountry(code: String): String =
    java.util.Locale.Builder().setRegion(code).build().getDisplayCountry(ApplicationProvider.getApplicationContext<Context>().resources.configuration.locales[0])

/** A plural text with its count as the page writes it. */
internal fun pluralOf(id: Int, count: Int): String =
    ApplicationProvider.getApplicationContext<Context>().resources.getQuantityString(id, count).replace("%1\$d", "%1\$s").format(count.toString())
