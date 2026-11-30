package com.slouchcat.app.mobile.live

import android.content.Context
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasAnyDescendant
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.test.core.app.ApplicationProvider
import com.slouchcat.app.mobile.player.CONTROLS_HIDE_MS
import com.slouchcat.core.design.SlouchcatButton
import com.slouchcat.core.player.LiveMessage
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isHeading
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import com.slouchcat.app.mobile.testing.assertEveryControlLabelledAndTappable
import com.slouchcat.app.mobile.testing.assertEveryControlLabelledAndTappableWhenScrolled
import com.slouchcat.app.mobile.testing.reveal
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveStartingReason
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.data.LiveQuery
import com.slouchcat.core.media.data.LiveZapList
import com.slouchcat.core.player.LiveError
import com.slouchcat.core.player.LiveRules
import com.slouchcat.core.player.LiveState
import com.slouchcat.core.strings.R
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

private class PlayerCalls : LivePlayerEvents {
    val calls = mutableListOf<String>()
    override fun onZap(direction: Int) { calls += "zap:$direction" }
    override fun onSelect(channel: LiveChannel) { calls += "select:${channel.id}" }
    override fun onRetry() { calls += "retry" }
    override fun onChooseList(list: LiveZapList) { calls += "list:$list" }
    override fun onBack() { calls += "back" }
    override fun onHome() { calls += "home" }
    val zapUi = mutableListOf<Boolean>()
    override fun onZapUi(open: Boolean) { zapUi += open }
}

/** A phone on its side and a tablet upright, beside the two widths of the other pages. */
private const val PHONE_ACROSS = "w915dp-h412dp-land"
private const val TABLET_UPRIGHT = "w800dp-h1280dp"

/**
 * LS-07 «Live-Player» of the phone app (rule 8, concept 28 `14` 4.5, 4.8, 4.11, 4.12): upright the
 * picture with the channel card and the channel list below, across the picture alone with the list
 * from the right; every control labelled and at least 48 dp, ◂ and ▸ zap, a row switches, «Liste
 * wählen», back; the loading and error pictures with their buttons.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LivePlayerScreenTest {
    @get:Rule
    val compose = createComposeRule()

    private val events = PlayerCalls()
    private val playing = LiveState(channel = CHANNELS[1], list = CHANNELS, since = 0, picture = true, playing = true)
    private val ui = LivePlayerUi(list = LiveZapList.All, lists = listOf(LiveZapList.All, LiveZapList.Favorites), zap = CHANNELS, loading = false)

    private fun show(state: LiveState = playing, ui: LivePlayerUi = this.ui, now: Long = 0) = compose.setContent {
        SlouchcatTheme { LivePlayerScreen(state, ui, null, events, now = { now }, screenReader = true) }
    }

    /** The sign «Ersatzquelle» beside a name (stage 3). */
    private fun fallbackSigns() = compose.onAllNodesWithTag(LivePlayerKeys.FALLBACK, useUnmergedTree = true)

    private fun upright() {
        show()
        compose.onNodeWithTag(LivePlayerKeys.CONTROLS).assertIsDisplayed()
        compose.assertEveryControlLabelledAndTappable()
        compose.onNode(hasContentDescription(s(R.string.live_player_nextChannel)) and hasClickAction()).performClick()
        compose.onNode(hasContentDescription(s(R.string.live_player_previousChannel)) and hasClickAction()).performClick()
        // The list under the picture: the channel that plays is marked, another switches.
        compose.onNode(hasContentDescription(s(R.string.live_player_current), substring = true) and hasClickAction()).assertExists()
        compose.reveal(compose.onNode(hasContentDescription(watch(CHANNELS[3]), substring = true) and hasClickAction())).performClick()
        compose.reveal(compose.onNode(hasText(s(R.string.live_player_listOf, s(R.string.live_channels_allChannels))) and hasClickAction())).performClick()
        compose.onNode(hasText(s(R.string.live_channels_myChannels)) and hasClickAction()).performClick()
        compose.onNode(hasContentDescription(s(R.string.live_player_back)) and hasClickAction()).performClick()
        assertEquals(listOf("zap:1", "zap:-1", "select:4", "list:Favorites", "back"), events.calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun uprightPhone() = upright()

    @Test @Config(qualifiers = TABLET_UPRIGHT)
    fun uprightTablet() = upright()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun uprightPhoneLargeFont() = upright()

    private fun across() {
        show()
        compose.assertEveryControlLabelledAndTappable()
        // Across the list opens from the right over the picture; a row switches and closes it.
        compose.onNode(hasContentDescription(s(R.string.live_player_channelList)) and hasClickAction()).performClick()
        compose.onNodeWithTag(LivePlayerKeys.PANEL).assertIsDisplayed()
        compose.assertEveryControlLabelledAndTappable()
        compose.reveal(compose.onNode(hasContentDescription(watch(CHANNELS[4]), substring = true) and hasClickAction())).performClick()
        compose.onNodeWithTag(LivePlayerKeys.PANEL).assertDoesNotExist()
        compose.onNode(hasContentDescription(s(R.string.live_player_nextChannel)) and hasClickAction()).performClick()
        assertEquals(listOf("select:5", "zap:1"), events.calls)
    }

    @Test @Config(qualifiers = PHONE_ACROSS)
    fun acrossPhone() = across()

    @Test @Config(qualifiers = TABLET)
    fun acrossTablet() = across()

    @Test @Config(qualifiers = PHONE_ACROSS, fontScale = 2f)
    fun acrossPhoneLargeFont() = across()

    @Test @Config(qualifiers = PHONE_ACROSS)
    fun aSwitchShowsTheBannerAtOnceAndTheLoadingSignLater() {
        val switching = LiveState(channel = CHANNELS[2], list = CHANNELS, since = 0)
        show(switching, now = 100)
        compose.onNodeWithTag(LivePlayerKeys.BANNER).assertIsDisplayed()
        compose.onNodeWithTag(LivePlayerKeys.LOADING).assertDoesNotExist()
    }

    @Test @Config(qualifiers = PHONE)
    fun uprightTheCardNamesTheNewChannelAtOnceAndTheLoadingSignFollows() {
        show(LiveState(channel = CHANNELS[2], list = CHANNELS, since = 0), now = LiveRules.SPINNER_MS + 1)
        compose.onNode(hasText(CHANNELS[2].name) and androidx.compose.ui.test.isHeading()).assertExists()
        compose.onNode(hasText(s(R.string.live_player_loading, CHANNELS[2].name))).assertExists()
    }

    @Test @Config(qualifiers = PHONE)
    fun aSlowStartNamesTheServersReason() {
        val slow = LiveState(channel = CHANNELS[2], list = CHANNELS, since = 0, startingReason = LiveStartingReason.CONNECTING)
        show(slow, now = LiveRules.SLOW_MS + 1)
        compose.onNode(hasText(s(R.string.live_player_slow), substring = true) and hasText(s(R.string.live_player_starting_connecting), substring = true)).assertExists()
    }

    @Test @Config(qualifiers = PHONE)
    fun aStallKeepsThePictureAndSaysItReconnects() {
        show(playing.copy(reconnecting = true))
        compose.onNode(hasText(s(R.string.live_player_reconnecting))).assertExists()
    }

    private fun error(error: LiveError, vararg buttons: Int) {
        show(playing.copy(picture = false, playing = false, error = error, retryInSeconds = 20))
        compose.onNodeWithTag(LivePlayerKeys.ERROR).assertIsDisplayed()
        compose.assertEveryControlLabelledAndTappable()
        for (button in buttons) compose.onNode(hasText(s(button)) and hasClickAction()).performClick()
    }

    @Test @Config(qualifiers = PHONE)
    fun unreachableOffersRetryAndAnotherChannel() {
        error(LiveError.Unreachable, R.string.live_errors_retry, R.string.live_errors_otherChannel)
        compose.onNode(hasText(s(R.string.live_errors_unreachable, CHANNELS[1].name))).assertExists()
        compose.onNode(hasText(s(R.string.live_player_retryIn, "20"))).assertExists()
        assertEquals(listOf("retry"), events.calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun theStreamLimitLeadsBack() {
        error(LiveError.StreamLimit, R.string.live_errors_back)
        assertEquals(listOf("back"), events.calls)
    }

    @Test @Config(qualifiers = TABLET)
    fun aRevokedRightLeadsToTheStart() {
        error(LiveError.RightRevoked, R.string.live_errors_toStart)
        compose.onNode(hasText(s(R.string.live_errors_rightRevoked))).assertExists()
        assertEquals(listOf("home"), events.calls)
    }

    @Test @Config(qualifiers = TABLET)
    fun anotherChannelAcrossOpensTheList() {
        error(LiveError.NotPlayable, R.string.live_errors_otherChannel)
        compose.onNodeWithTag(LivePlayerKeys.PANEL).assertIsDisplayed()
    }

    @Test @Config(qualifiers = PHONE)
    fun aChannelWithoutItsSoundSaysSoQuietlyUpright() {
        show(playing.copy(audioOmitted = true))
        // A quiet note under the picture, no error picture: the picture plays.
        compose.onNodeWithTag(LivePlayerKeys.AUDIO_OMITTED, useUnmergedTree = true).assertExists()
        compose.onNode(hasText(s(R.string.live_player_audioOmitted))).assertExists()
        compose.onNodeWithTag(LivePlayerKeys.ERROR).assertDoesNotExist()
    }

    @Test @Config(qualifiers = PHONE_ACROSS)
    fun aChannelWithoutItsSoundSaysSoQuietlyAcross() {
        show(playing.copy(audioOmitted = true))
        compose.onNodeWithTag(LivePlayerKeys.AUDIO_OMITTED, useUnmergedTree = true).assertExists()
        compose.onNodeWithTag(LivePlayerKeys.ERROR).assertDoesNotExist()
    }

    @Test @Config(qualifiers = PHONE)
    fun aTranscodeTheServerCannotRunOffersAnotherChannel() {
        error(LiveError.TranscodeOff, R.string.live_errors_otherChannel)
        compose.onNode(hasText(s(R.string.live_errors_transcodeOff))).assertExists()
        compose.onNode(hasText(s(R.string.live_errors_retry))).assertDoesNotExist()
    }

    /** Stage 1b (`14` 4.8): from a group through the group; the choice offers all, «Meine Sender» and the groups. */
    private val members = CHANNELS.filter { it.id % 2 == 0L }.map { it.copy(groupIds = listOf(1)) }
    private val fromGroup = ui.copy(
        list = LiveZapList.Group(1, "Testgruppe Süd"),
        lists = listOf(LiveZapList.Group(1, "Testgruppe Süd"), LiveZapList.All, LiveZapList.Favorites, LiveZapList.Group(2, "Testgruppe Nord")),
        // Only the channels of the group: the list proves the zap list, not only its name.
        zap = members,
    )

    private fun theListChoiceOffersTheGroups(across: Boolean) {
        show(playing.copy(channel = members[0], list = members), ui = fromGroup)
        if (across) compose.onNode(hasContentDescription(s(R.string.live_player_channelList)) and hasClickAction()).performClick()
        for (channel in members) compose.reveal(compose.onNode(hasContentDescription(watch(channel), substring = true) and hasClickAction())).assertExists()
        compose.onNode(hasContentDescription(watch(CHANNELS[0]), substring = true) and hasClickAction()).assertDoesNotExist()
        compose.reveal(compose.onNode(hasText(s(R.string.live_player_listOf, "Testgruppe Süd")) and hasClickAction())).performClick()
        compose.onNode(hasText(s(R.string.live_player_listChoice)) and isHeading()).assertIsDisplayed()
        compose.assertEveryControlLabelledAndTappableWhenScrolled()
        for (name in listOf(s(R.string.live_channels_allChannels), s(R.string.live_channels_myChannels), "Testgruppe Nord")) {
            compose.reveal(compose.onNode(hasText(name) and hasClickAction())).assertExists()
        }
        compose.reveal(compose.onNode(hasText("Testgruppe Nord") and hasClickAction())).performClick()
        compose.onNode(hasText(s(R.string.live_player_listChoice)) and isHeading()).assertDoesNotExist()
        assertEquals(listOf("list:${LiveZapList.Group(2, "Testgruppe Nord")}"), events.calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun theListChoiceOffersTheGroupsUprightPhone() = theListChoiceOffersTheGroups(across = false)

    @Test @Config(qualifiers = TABLET_UPRIGHT)
    fun theListChoiceOffersTheGroupsUprightTablet() = theListChoiceOffersTheGroups(across = false)

    @Test @Config(qualifiers = PHONE_ACROSS)
    fun theListChoiceOffersTheGroupsAcrossPhone() = theListChoiceOffersTheGroups(across = true)

    @Test @Config(qualifiers = TABLET)
    fun theListChoiceOffersTheGroupsAcrossTablet() = theListChoiceOffersTheGroups(across = true)

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun theListChoiceOffersTheGroupsUprightPhoneLargeFont() = theListChoiceOffersTheGroups(across = false)

    @Test @Config(qualifiers = PHONE)
    fun theListSaysTheEntryOfGroupItCameFrom() {
        // A group without its name on the way here: «Liste: Gruppe», never «Liste: ».
        show(ui = ui.copy(list = LiveZapList.Group(1, ""), lists = listOf(LiveZapList.Group(1, ""), LiveZapList.All)))
        compose.reveal(compose.onNode(hasText(s(R.string.live_player_listOf, s(R.string.live_channels_group))) and hasClickAction())).assertExists()
    }

    @Test @Config(qualifiers = PHONE)
    fun aFilteredListSaysItsEntryOfGroup() {
        // «Meine Sender» with a country: «Liste: Meine Sender», not «Gefilterte Liste».
        show(ui = ui.copy(list = LiveZapList.Filtered(LiveQuery(country = "CH", favorites = true)), lists = listOf(LiveZapList.Filtered(LiveQuery(country = "CH", favorites = true)), LiveZapList.All)))
        compose.reveal(compose.onNode(hasText(s(R.string.live_player_listOf, s(R.string.live_channels_myChannels))) and hasClickAction())).assertExists()
    }

    @Test @Config(qualifiers = PHONE)
    fun aChannelNoLongerOffered() {
        show(LiveState(), ui.copy(missing = true))
        compose.onNode(hasText(s(R.string.live_errors_gone))).assertExists()
        compose.assertEveryControlLabelledAndTappable()
        compose.onNode(hasContentDescription(s(R.string.live_player_back)) and hasClickAction()).performClick()
        assertEquals(listOf("back"), events.calls)
    }

    /**
     * Stage 3 (`14` 4.12 «Ersatzquelle aktiv», mockup `handy` `hp-info-h`): no error picture, the
     * small sign «Ersatzquelle» beside the name in the card under the picture; every control stays
     * labelled and reachable, back leaves. Without the notice (a server before 1.50.0) no sign.
     */
    private fun aFallbackSourceIsASignInTheCard() {
        var state by mutableStateOf(playing)
        compose.setContent { SlouchcatTheme { LivePlayerScreen(state, ui, null, events, now = { 0 }, screenReader = true) } }
        fallbackSigns().assertCountEquals(0)
        state = playing.copy(fallback = true)
        compose.waitForIdle()
        compose.onNode(hasTestTag(LivePlayerKeys.INFO) and hasAnyDescendant(hasText(s(R.string.live_player_fallbackBadge))), useUnmergedTree = true).assertIsDisplayed()
        compose.onNodeWithTag(LivePlayerKeys.ERROR).assertDoesNotExist()
        compose.assertEveryControlLabelledAndTappable()
        // Back to the main source: the sign goes.
        state = playing
        compose.waitForIdle()
        fallbackSigns().assertCountEquals(0)
        compose.onNode(hasContentDescription(s(R.string.live_player_back)) and hasClickAction()).performClick()
        assertEquals(listOf("back"), events.calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun aFallbackSourceIsASignInTheCardUprightPhone() = aFallbackSourceIsASignInTheCard()

    @Test @Config(qualifiers = TABLET_UPRIGHT)
    fun aFallbackSourceIsASignInTheCardUprightTablet() = aFallbackSourceIsASignInTheCard()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun aFallbackSourceIsASignInTheCardUprightPhoneLargeFont() = aFallbackSourceIsASignInTheCard()

    /**
     * Across the picture stands alone: the banner shows again with the sign when the stream goes to a
     * fallback source; the bar of the controls stays as it was.
     */
    private fun aFallbackSourceShowsTheBannerAgainAcross() {
        var state by mutableStateOf(playing)
        compose.setContent { SlouchcatTheme { LivePlayerScreen(state, ui, null, events, now = { 0 }, screenReader = true) } }
        compose.mainClock.advanceTimeBy(LiveRules.BANNER_MS + 500)
        compose.onNodeWithTag(LivePlayerKeys.BANNER).assertDoesNotExist()
        fallbackSigns().assertCountEquals(0)
        state = playing.copy(fallback = true)
        compose.waitForIdle()
        compose.onNodeWithTag(LivePlayerKeys.BANNER).assertIsDisplayed()
        compose.onNode(hasTestTag(LivePlayerKeys.BANNER) and hasAnyDescendant(hasTestTag(LivePlayerKeys.FALLBACK)), useUnmergedTree = true).assertIsDisplayed()
        // The banner is a polite live region: the sign is silent there, the snackbar says it once.
        compose.onNode(hasTestTag(LivePlayerKeys.BANNER) and hasText(s(R.string.live_player_fallbackBadge), substring = true)).assertDoesNotExist()
        // The bar of the controls stays as in the mockup (`hp-top`): no sign there.
        compose.onNode(hasTestTag(LivePlayerKeys.CONTROLS) and hasAnyDescendant(hasTestTag(LivePlayerKeys.FALLBACK)), useUnmergedTree = true).assertDoesNotExist()
        fallbackSigns().assertCountEquals(1)
        compose.onNodeWithTag(LivePlayerKeys.ERROR).assertDoesNotExist()
        compose.assertEveryControlLabelledAndTappable()
        compose.onNode(hasContentDescription(s(R.string.live_player_back)) and hasClickAction()).performClick()
        assertEquals(listOf("back"), events.calls)
    }

    @Test @Config(qualifiers = PHONE_ACROSS)
    fun aFallbackSourceShowsTheBannerAgainAcrossPhone() = aFallbackSourceShowsTheBannerAgainAcross()

    @Test @Config(qualifiers = TABLET)
    fun aFallbackSourceShowsTheBannerAgainAcrossTablet() = aFallbackSourceShowsTheBannerAgainAcross()

    @Test @Config(qualifiers = PHONE_ACROSS, fontScale = 2f)
    fun aFallbackSourceShowsTheBannerAgainAcrossPhoneLargeFont() = aFallbackSourceShowsTheBannerAgainAcross()

    /** «Server ausgelastet» (`14` 4.12): the sentence without its cause and only «Erneut versuchen». */
    private fun aBusyServerOffersRetry() {
        error(LiveError.Busy, R.string.live_errors_retry)
        compose.onNode(hasText(s(R.string.live_errors_busy))).assertIsDisplayed()
        compose.onNode(hasText(s(R.string.live_errors_otherChannel))).assertDoesNotExist()
        compose.onNode(hasContentDescription(s(R.string.live_player_back)) and hasClickAction()).performClick()
        assertEquals(listOf("retry", "back"), events.calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun aBusyServerOffersRetryPhone() = aBusyServerOffersRetry()

    @Test @Config(qualifiers = TABLET)
    fun aBusyServerOffersRetryTablet() = aBusyServerOffersRetry()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun aBusyServerOffersRetryPhoneLargeFont() = aBusyServerOffersRetry()

    /**
     * Stage 3 (`05` 6, `zapUiOpen`): across the controls with ◂ ▸ and the channel list from the right
     * say they are open, and closed again once the controls hide.
     */
    @Test @Config(qualifiers = PHONE_ACROSS)
    fun theControlsAndTheListAcrossSayWhenTheyAreOpen() {
        compose.setContent { SlouchcatTheme { LivePlayerScreen(playing, ui, null, events, now = { 0 }, screenReader = false) } }
        assertEquals(listOf(true), events.zapUi)
        compose.mainClock.advanceTimeBy(CONTROLS_HIDE_MS + 500)
        compose.onNodeWithTag(LivePlayerKeys.CONTROLS).assertDoesNotExist()
        assertEquals(listOf(true, false), events.zapUi)
        compose.onNode(hasContentDescription(s(R.string.app_player_showControls)) and hasClickAction()).performClick()
        compose.onNode(hasContentDescription(s(R.string.live_player_channelList)) and hasClickAction()).performClick()
        compose.onNodeWithTag(LivePlayerKeys.PANEL).assertIsDisplayed()
        compose.onNode(hasContentDescription(s(R.string.common_close)) and hasClickAction()).performClick()
        compose.onNodeWithTag(LivePlayerKeys.PANEL).assertDoesNotExist()
        compose.mainClock.advanceTimeBy(CONTROLS_HIDE_MS + 500)
        assertEquals(listOf(true, false, true, false), events.zapUi)
    }

    /** Upright the sheet «Programm» switches channels too: open, it says so; closed, no more. */
    @Test @Config(qualifiers = PHONE)
    fun theGuideSheetUprightSaysWhenItIsOpen() {
        compose.setContent {
            SlouchcatTheme {
                LivePlayerScreen(playing, ui, null, events, now = { 0 }, screenReader = false, initialControls = false, guide = { close ->
                    SlouchcatButton(s(R.string.common_close), onClick = close, modifier = Modifier.testTag("guide-close"))
                })
            }
        }
        assertEquals(listOf(false), events.zapUi)
        compose.reveal(compose.onNode(hasText(s(R.string.live_player_guide)) and hasClickAction())).performClick()
        compose.onNodeWithTag("guide-close").assertIsDisplayed()
        assertEquals(listOf(false, true), events.zapUi)
        compose.onNodeWithTag("guide-close").performClick()
        compose.onNodeWithTag("guide-close").assertDoesNotExist()
        assertEquals(listOf(false, true, false), events.zapUi)
    }

    /** The short messages of the player in words; the switch to a fallback source in the words of `14` 4.12. */
    @Test @Config(qualifiers = PHONE)
    fun theMessagesOfThePlayerInWords() {
        val resources = ApplicationProvider.getApplicationContext<Context>().resources
        assertEquals(s(R.string.live_player_fallback), resources.livePlayerText(LiveMessage.SourceSwitched))
        assertEquals(s(R.string.live_player_retuned), resources.livePlayerText(LiveMessage.Retuned))
        assertEquals(s(R.string.live_player_wrapped, "1 ${CHANNELS[0].name}"), resources.livePlayerText(LiveMessage.Wrapped(CHANNELS[0], toStart = true)))
    }
}
