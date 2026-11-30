package com.slouchcat.app.tv.live

import androidx.activity.ComponentActivity
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.test.assertContentDescriptionEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.performSemanticsAction
import androidx.test.core.app.ApplicationProvider
import com.slouchcat.app.tv.testing.Dpad
import com.slouchcat.app.tv.testing.TV
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveStartingReason
import com.slouchcat.core.browse.testing.testChannel
import com.slouchcat.core.media.data.LiveQuery
import com.slouchcat.core.media.data.LiveZapList
import com.slouchcat.core.player.LiveError
import com.slouchcat.core.player.LiveState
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
 * The D-pad test of LS-07 «Live-Player» of the TV app (concept 28 `14` 4.5, 4.8, 4.11 to 4.13;
 * E-28-57 (A); rule 8, AK-L-297): ↑/↓ switch, ← the channel list, → the banner, OK the controls,
 * Kanal +/−, digits and LAST_CHANNEL; the controls reachable and labelled; the error pictures with
 * the focus on their first button; Back closes what is open and else leaves the player.
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = TV)
class LivePlayerScreenTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val remote = Dpad(compose)
    private val context = ApplicationProvider.getApplicationContext<android.content.Context>()

    private fun s(id: Int, vararg args: Any) = context.getString(id, *args)

    private val channels = (1L..6L).map { testChannel(it) }

    private class Events : LivePlayerEvents {
        val calls = mutableListOf<String>()
        override fun onZap(direction: Int) { calls += "zap:$direction" }
        override fun onSelect(channel: LiveChannel) { calls += "select:${channel.id}" }
        override fun onLast() { calls += "last" }
        override fun onRetry() { calls += "retry" }
        override fun onCycleList() { calls += "list" }
        override fun onBack() { calls += "back" }
        override fun onHome() { calls += "home" }
        val zapUi = mutableListOf<Boolean>()
        override fun onZapUi(open: Boolean) { zapUi += open }
    }

    private var clock = 0L
    private val playing = LiveState(channel = channels[1], list = channels, since = 0, picture = true, playing = true)
    private val ui = LivePlayerUi(list = LiveZapList.All, lists = listOf(LiveZapList.All, LiveZapList.Favorites), zap = channels, all = channels)

    private fun backLeaves(): Boolean = !compose.activity.onBackPressedDispatcher.hasEnabledCallbacks()

    @Test
    fun theSteeringCrossSwitchesOpensTheListAndTheControls() {
        val events = Events()
        remote.show { LivePlayerScreen(playing, ui, null, events, autoHide = false, now = { clock }) }
        // The banner of the channel shows at the switch; nothing else catches Back.
        compose.onNodeWithTag(LivePlayerKeys.BANNER).assertIsDisplayed()
        remote.assertFocused(channels[1].name)
        assertTrue(backLeaves())
        remote.up()
        remote.down()
        remote.press(Key.ChannelUp)
        remote.press(Key.ChannelDown)
        remote.press(Key.LastChannel)
        assertEquals(listOf("zap:1", "zap:-1", "zap:1", "zap:-1", "last"), events.calls)
        // ← the channel list on the left, the current channel focused and marked.
        remote.left()
        compose.onNodeWithTag(LivePlayerKeys.PANEL).assertIsDisplayed()
        remote.assertFocused(s(R.string.live_player_current))
        assertFalse(backLeaves())
        // ↑ and ↓ walk the list and its choice and never leave it (← and → close it, below).
        remote.up(3)
        remote.assertFocused(s(R.string.live_player_listOf, s(R.string.live_channels_allChannels)))
        remote.down(channels.size + 2)
        remote.assertFocused(s(R.string.live_channels_watchNumber, "6", channels[5].name))
        remote.up(3)
        remote.assertFocused(s(R.string.live_channels_watchNumber, "3", channels[2].name))
        remote.ok()
        assertEquals("select:3", events.calls.last())
        compose.onNodeWithTag(LivePlayerKeys.PANEL).assertDoesNotExist()
        // ← and → close the list as well.
        remote.left()
        remote.right()
        compose.onNodeWithTag(LivePlayerKeys.PANEL).assertDoesNotExist()
        // The list's choice at the top cycles the lists.
        remote.left()
        remote.up(2)
        remote.assertFocused(s(R.string.live_player_listOf, s(R.string.live_channels_allChannels)))
        remote.ok()
        assertEquals("list", events.calls.last())
        remote.back()
        assertTrue(backLeaves())
        // OK: the controls with the focus on «Senderliste»; every control reachable, labelled.
        remote.ok()
        compose.onNodeWithTag(LivePlayerKeys.CONTROLS).assertIsDisplayed()
        // «● LIVE»: the word beside the dot, said «Live».
        compose.onNodeWithTag(LivePlayerKeys.LIVE).assertContentDescriptionEquals(s(R.string.live_player_liveLabel))
        remote.assertFocused(s(R.string.live_player_channelList))
        remote.assertEveryControlReachable(hasAnyAncestor(hasTestTag(LivePlayerKeys.CONTROLS)))
        remote.left(3)
        remote.assertFocused(s(R.string.live_player_previousChannel))
        remote.ok()
        assertEquals("zap:-1", events.calls.last())
        remote.back()
        compose.onNodeWithTag(LivePlayerKeys.CONTROLS).assertDoesNotExist()
        assertTrue(backLeaves())
        // → the banner.
        remote.right()
        compose.onNodeWithTag(LivePlayerKeys.BANNER).assertIsDisplayed()
    }

    @Test
    fun theChannelListOfAGroupNamesTheGroupAndCyclesOn() {
        val events = Events()
        // Stage 1b: from a group through the group (`14` 4.8); the choice names it «Liste: Testgruppe Süd».
        val group = LiveZapList.Group(1, "Testgruppe Süd")
        val members = channels.filter { it.id % 2 == 0L }
        var shown by mutableStateOf(ui.copy(list = group, lists = listOf(group, LiveZapList.All, LiveZapList.Favorites), zap = members))
        remote.show { LivePlayerScreen(playing.copy(list = members), shown, null, events, autoHide = false, now = { clock }) }
        remote.left()
        compose.onNodeWithTag(LivePlayerKeys.PANEL).assertIsDisplayed()
        remote.assertFocused(s(R.string.live_player_current))
        // ↓ reaches the last channel of the group and stays in the list (← and → would close it).
        remote.down(members.size + 1)
        remote.assertFocused(s(R.string.live_channels_watchNumber, "6", channels[5].name))
        remote.up(members.size + 1)
        remote.assertFocused(s(R.string.live_player_listOf, "Testgruppe Süd"))
        remote.ok()
        assertEquals("list", events.calls.last())
        // The next list: every channel; the choice keeps the focus.
        shown = shown.copy(list = LiveZapList.All, zap = channels)
        remote.settle()
        remote.assertFocused(s(R.string.live_player_listOf, s(R.string.live_channels_allChannels)))
        // ↓ into the new list: the channel that plays, which the list keeps in view.
        remote.down()
        remote.assertFocused(s(R.string.live_player_current))
        remote.back()
        compose.onNodeWithTag(LivePlayerKeys.PANEL).assertDoesNotExist()
        assertTrue(backLeaves())
    }

    @Test
    fun theListSaysTheEntryOfGroupItCameFrom() {
        // A group without its name on the way here: «Liste: Gruppe», never «Liste: ».
        var shown by mutableStateOf(ui.copy(list = LiveZapList.Group(1, ""), lists = listOf(LiveZapList.Group(1, ""), LiveZapList.All)))
        remote.show { LivePlayerScreen(playing, shown, null, Events(), autoHide = false, now = { clock }) }
        remote.left()
        remote.up(3)
        remote.assertFocused(s(R.string.live_player_listOf, s(R.string.live_channels_group)))
        // A filtered list with «Meine Sender» or a group says that entry, not «Aktive Filter».
        shown = shown.copy(list = LiveZapList.Filtered(LiveQuery(country = "CH", favorites = true)))
        remote.settle()
        remote.assertFocused(s(R.string.live_player_listOf, s(R.string.live_channels_myChannels)))
        shown = shown.copy(list = LiveZapList.Filtered(LiveQuery(country = "CH", group = 1), "Testgruppe Süd"))
        remote.settle()
        remote.assertFocused(s(R.string.live_player_listOf, "Testgruppe Süd"))
    }

    @Test
    fun digitsTuneTheChannelWithThatNumber() {
        val events = Events()
        val many = (1L..12L).map { testChannel(it) }
        remote.show { LivePlayerScreen(playing.copy(list = many), ui.copy(all = many), null, events, autoHide = false, now = { clock }) }
        // «1» could become 10, 11, 12: it waits; «12» is complete.
        remote.press(Key.One)
        compose.onNodeWithTag(LiveKeys.NUMBER).assertIsDisplayed()
        assertFalse(backLeaves())
        remote.press(Key.Two)
        assertEquals("select:12", events.calls.last())
        // OK switches an entry at once; Back cancels it.
        remote.press(Key.One)
        remote.ok()
        assertEquals("select:1", events.calls.last())
        remote.press(Key.One)
        remote.back()
        assertEquals(2, events.calls.count { it.startsWith("select:") })
    }

    @Test
    fun theLoadingPictureComesCalmlyAndSaysWhyItTakesLonger() {
        var state by mutableStateOf(playing.copy(picture = false, since = 0, startingReason = LiveStartingReason.WAITING_PICTURE))
        remote.show { LivePlayerScreen(state, ui, null, Events(), autoHide = false, now = { clock }) }
        compose.onNodeWithTag(LivePlayerKeys.LOADING).assertDoesNotExist()
        clock = 600
        remote.settle()
        compose.onNodeWithText(s(R.string.live_player_loading, channels[1].name), substring = true).assertIsDisplayed()
        clock = 3_100
        remote.settle()
        compose.onNodeWithText(s(R.string.live_player_starting_waiting_picture), substring = true).assertIsDisplayed()
        // A stall of a running picture: the picture stays, «Verbindung wird wiederhergestellt».
        state = playing.copy(reconnecting = true)
        remote.settle()
        compose.onNodeWithText(s(R.string.live_player_reconnecting)).assertIsDisplayed()
    }

    @Test
    fun theErrorPicturesFocusTheirFirstButton() {
        var state by mutableStateOf(playing.copy(picture = false, error = LiveError.Unreachable, retryInSeconds = 20))
        val events = Events()
        remote.show { LivePlayerScreen(state, ui, null, events, autoHide = false, now = { clock }) }
        compose.onNodeWithText(s(R.string.live_errors_unreachable, channels[1].name)).assertIsDisplayed()
        compose.onNodeWithText(s(R.string.live_player_retryIn, "20")).assertIsDisplayed()
        remote.assertFocused(s(R.string.live_errors_retry))
        remote.assertEveryControlReachable(hasAnyAncestor(hasTestTag(LivePlayerKeys.ERROR)))
        remote.ok()
        assertEquals("retry", events.calls.last())
        remote.right()
        remote.assertFocused(s(R.string.live_errors_otherChannel))
        remote.ok()
        compose.onNodeWithTag(LivePlayerKeys.PANEL).assertIsDisplayed()
        remote.back()
        for ((error, first) in listOf(
            LiveError.SourceRefused to R.string.live_errors_otherChannel,
            LiveError.Busy to R.string.live_errors_retry,
            LiveError.Gone to R.string.live_errors_otherChannel,
            LiveError.NotPlayable to R.string.live_errors_otherChannel,
            // «Umwandlung nicht verfügbar» (`14` 4.12): only «Anderer Sender».
            LiveError.TranscodeOff to R.string.live_errors_otherChannel,
            LiveError.StreamLimit to R.string.live_errors_back,
            LiveError.RightRevoked to R.string.live_errors_toStart,
        )) {
            state = playing.copy(picture = false, error = error)
            remote.settle()
            remote.assertFocused(s(first))
            if (error == LiveError.TranscodeOff) {
                compose.onNodeWithText(s(R.string.live_errors_transcodeOff)).assertIsDisplayed()
                compose.onNodeWithText(s(R.string.live_errors_retry)).assertDoesNotExist()
            }
        }
        remote.ok()
        assertEquals("home", events.calls.last())
        // The channel keys still switch in an error picture.
        remote.press(Key.ChannelUp)
        assertEquals("zap:1", events.calls.last())
    }

    @Test
    fun aChannelWithoutItsSoundSaysSoInTheBanner() {
        var state by mutableStateOf(playing)
        remote.show { LivePlayerScreen(state, ui, null, Events(), autoHide = false, now = { clock }) }
        compose.onNodeWithTag(LivePlayerKeys.AUDIO_OMITTED, useUnmergedTree = true).assertDoesNotExist()
        // Known only after the start (a heartbeat): the banner shows the quiet note, no error picture.
        remote.right()
        compose.onNodeWithTag(LivePlayerKeys.BANNER).assertDoesNotExist()
        state = playing.copy(audioOmitted = true)
        remote.settle()
        compose.onNodeWithTag(LivePlayerKeys.BANNER).assertIsDisplayed()
        compose.onNodeWithText(s(R.string.live_player_audioOmitted), useUnmergedTree = true).assertIsDisplayed()
        compose.onNodeWithTag(LivePlayerKeys.ERROR).assertDoesNotExist()
    }

    /**
     * Stage 3 (`14` 4.12 «Ersatzquelle aktiv», mockup `tvpBannerHtml`): no error picture; the banner
     * opens with the sign «Ersatzquelle» beside the name, → shows it again while it lasts, and it goes
     * when the stream is back on its main source.
     */
    @Test
    fun aFallbackSourceIsASignInTheBanner() {
        var state by mutableStateOf(playing)
        remote.show { LivePlayerScreen(state, ui, null, Events(), autoHide = false, now = { clock }) }
        compose.onNodeWithTag(LivePlayerKeys.FALLBACK, useUnmergedTree = true).assertDoesNotExist()
        remote.right()
        compose.onNodeWithTag(LivePlayerKeys.BANNER).assertDoesNotExist()
        state = playing.copy(fallback = true)
        remote.settle()
        compose.onNodeWithTag(LivePlayerKeys.BANNER).assertIsDisplayed()
        compose.onNodeWithTag(LivePlayerKeys.FALLBACK, useUnmergedTree = true).assertIsDisplayed()
        // The banner is a polite live region: the sign is silent there, the toast says it once.
        compose.onNode(hasTestTag(LivePlayerKeys.BANNER) and hasText(s(R.string.live_player_fallbackBadge), substring = true)).assertDoesNotExist()
        compose.onNodeWithTag(LivePlayerKeys.ERROR).assertDoesNotExist()
        // The picture keeps the focus: the keys go on working.
        remote.assertFocused(channels[1].name)
        remote.right()
        compose.onNodeWithTag(LivePlayerKeys.BANNER).assertDoesNotExist()
        remote.right()
        compose.onNodeWithTag(LivePlayerKeys.FALLBACK, useUnmergedTree = true).assertIsDisplayed()
        state = playing
        remote.settle()
        compose.onNodeWithTag(LivePlayerKeys.FALLBACK, useUnmergedTree = true).assertDoesNotExist()
        assertTrue(backLeaves())
    }

    /** Stage 3 (`05` 6, `zapUiOpen`): the channel list, the controls and the guide say they are open, and closed again. */
    @Test
    fun whatSwitchesChannelsSaysWhenItIsOpen() {
        val events = Events()
        remote.show { LivePlayerScreen(playing, ui, null, events, autoHide = false, now = { clock }, guide = { close -> com.slouchcat.app.tv.ui.TvButton(s(R.string.common_close), onClick = close, modifier = androidx.compose.ui.Modifier.testTag("guide-close")) }) }
        assertEquals(listOf(false), events.zapUi)
        remote.left()
        compose.onNodeWithTag(LivePlayerKeys.PANEL).assertIsDisplayed()
        remote.back()
        remote.ok()
        compose.onNodeWithTag(LivePlayerKeys.CONTROLS).assertIsDisplayed()
        remote.back()
        remote.press(Key.Guide)
        compose.onNodeWithTag(LivePlayerKeys.GUIDE_OVERLAY).assertIsDisplayed()
        compose.onNodeWithTag("guide-close").performSemanticsAction(androidx.compose.ui.semantics.SemanticsActions.OnClick)
        remote.settle()
        compose.onNodeWithTag(LivePlayerKeys.GUIDE_OVERLAY).assertDoesNotExist()
        assertEquals(listOf(false, true, false, true, false, true, false), events.zapUi)
        // Nothing open any more: the picture has the focus, Back leaves.
        remote.assertFocused(channels[1].name)
        assertTrue(backLeaves())
    }

    @Test
    @Config(qualifiers = "w1280dp-h720dp-land-television-mdpi")
    fun theControlsOnALargerTv() {
        remote.show { LivePlayerScreen(playing, ui, null, Events(), autoHide = false, now = { clock }) }
        remote.ok()
        remote.assertFocused(s(R.string.live_player_channelList))
        remote.assertEveryControlReachable(hasAnyAncestor(hasTestTag(LivePlayerKeys.CONTROLS)))
    }

    /**
     * Stage 2 (`14` 4.9, 4.10): the banner says what runs now and next; GUIDE and «Programm» open the
     * guide over the picture, Back from it gives the picture the focus again. On a server without the
     * guide ([LivePlayerScreen] `guide` null) neither the key nor the button does anything.
     */
    @Test
    fun theBannerNamesNowAndNextAndGuideOpensTheProgrammeOverThePicture() {
        val start = System.currentTimeMillis() - 10 * 60_000L
        val running = com.slouchcat.core.browse.testing.testProgramme(2, start, 30, "Sendung jetzt")
        val following = com.slouchcat.core.browse.testing.testProgramme(2, start + 30 * 60_000L, 30, "Sendung danach")
        var opened = 0
        remote.show {
            LivePlayerScreen(
                playing,
                ui.copy(nowNext = channels[1].copy(now = running, next = following)),
                null,
                Events(),
                autoHide = false,
                now = { clock },
                guide = { close ->
                    androidx.compose.runtime.LaunchedEffect(Unit) { opened++ }
                    com.slouchcat.app.tv.ui.TvButton(s(R.string.common_close), onClick = close, modifier = androidx.compose.ui.Modifier.testTag("guide-close"))
                },
            )
        }
        compose.onNodeWithText("Sendung jetzt", useUnmergedTree = true).assertIsDisplayed()
        compose.onNodeWithText("Sendung danach", useUnmergedTree = true).assertIsDisplayed()
        remote.press(Key.Guide)
        assertEquals(1, opened)
        compose.onNodeWithTag(LivePlayerKeys.GUIDE_OVERLAY).assertIsDisplayed()
        compose.onNodeWithTag("guide-close").performSemanticsAction(androidx.compose.ui.semantics.SemanticsActions.OnClick)
        remote.settle()
        compose.onNodeWithTag(LivePlayerKeys.GUIDE_OVERLAY).assertDoesNotExist()
        // OK shows the controls with «Programm».
        remote.ok()
        remote.right()
        remote.assertFocused(s(R.string.live_tabs_guide))
        remote.ok()
        assertEquals(2, opened)
    }

    @Test
    fun withoutTheGuideTheKeyDoesNothing() {
        val events = Events()
        remote.show { LivePlayerScreen(playing, ui, null, events, autoHide = false, now = { clock }) }
        remote.press(Key.Guide)
        compose.onNodeWithTag(LivePlayerKeys.GUIDE_OVERLAY).assertDoesNotExist()
        compose.onNodeWithText(s(R.string.live_epg_none), useUnmergedTree = true).assertIsDisplayed()
        remote.ok()
        compose.onNodeWithTag(LivePlayerKeys.GUIDE).assertDoesNotExist()
    }

    /** A reminder notice shows (`14` 3.13): OK on the picture switches to its channel, not the controls. */
    @Test
    fun okWithAReminderNoticeSwitchesToItsChannel() {
        var switched = 0
        var notice by mutableStateOf(true)
        remote.show { LivePlayerScreen(playing, ui, null, Events(), autoHide = false, now = { clock }, onReminder = if (notice) ({ switched++ }) else null) }
        remote.ok()
        assertEquals(1, switched)
        compose.onNodeWithTag(LivePlayerKeys.CONTROLS).assertDoesNotExist()
        notice = false
        remote.settle()
        remote.ok()
        assertEquals(1, switched)
        compose.onNodeWithTag(LivePlayerKeys.CONTROLS).assertIsDisplayed()
    }
}
