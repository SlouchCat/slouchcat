package com.slouchcat.app.tv.live

import android.view.ViewGroup
import androidx.activity.ComponentActivity
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.test.core.app.ApplicationProvider
import com.slouchcat.app.tv.testing.Dpad
import com.slouchcat.app.tv.testing.TV
import com.slouchcat.app.tv.ui.TvRemoteKeys
import com.slouchcat.app.tv.ui.TvToasts
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.browse.testing.testChannel
import com.slouchcat.core.media.data.LiveZapList
import com.slouchcat.core.player.LivePosition
import com.slouchcat.core.player.LiveShift
import com.slouchcat.core.player.LiveShiftRefusal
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
 * The D-pad test of the time shift of LS-07 on the TV (concept 28 stage 4: `14` 4.6 to 4.8, 4.13,
 * 5.10; rule 8, AK-L-297 automatic part, TV part of AK-L-192): OK shows the controls with the focus
 * on «Anhalten», the bar «Zeitversatz» above them spools with ←/→ and pauses with OK, −10 s, +10 s
 * and «Zurück zu Live» are reachable and labelled, the pause key pauses and shows the controls; from
 * a shifted position a switch key asks with a hint and switches on a second new press, a held key
 * confirms nothing, a channel of the list asks with a dialog whose «Bleiben» has the focus; without
 * a buffer none of the time-shift controls shows. At two widths.
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = TV)
class LivePlayerTimeShiftTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val remote = Dpad(compose)
    private val context = ApplicationProvider.getApplicationContext<android.content.Context>()

    private fun s(id: Int, vararg args: Any) = context.getString(id, *args)

    private val channels = (1L..6L).map { testChannel(it) }

    private class Events : LivePlayerEvents {
        val calls = mutableListOf<String>()
        var position: LivePosition? = null
        var shifted = false
        override fun onZap(direction: Int) { calls += "zap:$direction" }
        override fun onSelect(channel: LiveChannel) { calls += "select:${channel.id}" }
        override fun onLast() { calls += "last" }
        override fun onRetry() { calls += "retry" }
        override fun onCycleList() { calls += "list" }
        override fun onBack() { calls += "back" }
        override fun onHome() { calls += "home" }
        override fun onPick(channel: LiveChannel) { calls += "pick:${channel.id}" }
        override fun onAnswer(switch: Boolean, askAgain: Boolean) { calls += "answer:$switch:$askAgain" }
        override fun onTogglePause() { calls += "pause" }
        override fun onSeekBy(seconds: Int) { calls += "seekBy:$seconds" }
        override fun onSeekTo(dateMs: Long) { calls += "seekTo:$dateMs" }
        override fun onToLive() { calls += "live" }
        override fun position(): LivePosition? = position
        override fun shifted(): Boolean = shifted
    }

    private val shift = LiveShift(enabled = true, maxMinutes = 60)
    private val playing = LiveState(channel = channels[1], list = channels, since = 0, picture = true, playing = true, shift = shift)
    private val ui = LivePlayerUi(list = LiveZapList.All, lists = listOf(LiveZapList.All), zap = channels, all = channels)

    /** 30 minutes since the tuning; [behind] milliseconds behind live. */
    private fun at(behind: Long) = LivePosition(startMs = START, liveMs = START + 30 * MINUTE, positionMs = START + 30 * MINUTE - behind, behindMs = behind, moved = false)

    private fun backLeaves(): Boolean = !compose.activity.onBackPressedDispatcher.hasEnabledCallbacks()

    /** A key held down: its repeats as Android sends them (`repeatCount` 1, 2, …). */
    private fun hold(code: Int, repeats: Int) {
        compose.runOnUiThread {
            val content = compose.activity.findViewById<ViewGroup>(android.R.id.content).getChildAt(0) as ViewGroup
            val view = content.getChildAt(0)
            for (repeat in 1..repeats) view.dispatchKeyEvent(android.view.KeyEvent(0L, 0L, android.view.KeyEvent.ACTION_DOWN, code, repeat))
        }
        remote.settle()
    }

    @Test
    fun theControlsPauseSpoolAndGoBackToLive() = controlsAtThisWidth()

    @Test
    @Config(qualifiers = "w1280dp-h720dp-land-television-xhdpi")
    fun theControlsWorkAtAWiderScreen() = controlsAtThisWidth()

    private fun controlsAtThisWidth() {
        val events = Events().apply { position = at(0) }
        val keys = TvRemoteKeys()
        var state by mutableStateOf(playing)
        remote.show { LivePlayerScreen(state, ui, null, events, autoHide = false, now = { 0L }, remoteKeys = keys) }
        // OK: the controls with the focus on «Anhalten» (`14` 4.13), the bar above them.
        remote.ok()
        compose.onNodeWithTag(LivePlayerKeys.CONTROLS).assertIsDisplayed()
        compose.onNodeWithTag(LivePlayerKeys.SEEK).assertIsDisplayed()
        remote.assertFocused(s(R.string.player_pause))
        // At live: the pill «LIVE», no «Zurück zu Live».
        compose.onNodeWithTag(LivePlayerKeys.LIVE).assertIsDisplayed()
        compose.onNodeWithTag(LivePlayerKeys.TO_LIVE).assertDoesNotExist()
        remote.assertEveryControlReachable(hasAnyAncestor(hasTestTag(LivePlayerKeys.CONTROLS)))
        // What the walk spooled on the bar is sought once the presses stop.
        repeat(3) { remote.settle() }
        events.calls.clear()
        // −10 s and +10 s beside the pause.
        remote.left()
        remote.assertFocused(s(R.string.player_chrome_back10))
        remote.ok()
        remote.right(2)
        remote.assertFocused(s(R.string.player_chrome_forward10))
        remote.ok()
        remote.left()
        remote.ok()
        assertEquals(listOf("seekBy:-10", "seekBy:10", "pause"), events.calls)
        // ↑ the bar «Zeitversatz»: ← spools back, once the presses stop it seeks (growing steps: 10 s, 10 s).
        events.calls.clear()
        remote.up()
        remote.assertFocused(s(R.string.live_player_seekBar))
        remote.left()
        remote.left()
        remote.settle()
        remote.settle()
        assertEquals(listOf("seekTo:${START + 30 * MINUTE - 20_000}"), events.calls)
        // OK on the bar pauses.
        remote.ok()
        assertEquals("pause", events.calls.last())
        // Paused 3 min 10 s behind live: «Pausiert · −3:10», a button back to live.
        events.position = at(190_000)
        state = playing.copy(shift = shift.copy(paused = true))
        remote.settle()
        remote.down()
        compose.onNodeWithTag(LivePlayerKeys.TO_LIVE).assertIsDisplayed()
        val pill = s(R.string.live_player_pausedPill, "3:10")
        val label = s(R.string.live_player_pausedLabel, pill, spokenOffset(context.resources, 190_000))
        remote.left(8)
        remote.assertFocused(s(R.string.live_player_previousChannel))
        // Vorheriger Sender, −10 s, Weiter, +10 s, Nächster Sender, then the sign.
        remote.right(5)
        remote.assertFocused(label)
        remote.ok()
        assertEquals("live", events.calls.last())
        // Back closes the controls, then leaves.
        remote.back()
        compose.onNodeWithTag(LivePlayerKeys.CONTROLS).assertDoesNotExist()
        assertTrue(backLeaves())
        // The pause key pauses and shows the controls with the focus on «Weiter» (it stays while paused).
        state = playing
        remote.settle()
        keys.dispatch(android.view.KeyEvent(android.view.KeyEvent.ACTION_DOWN, android.view.KeyEvent.KEYCODE_MEDIA_PLAY_PAUSE))
        remote.settle()
        assertEquals("pause", events.calls.last())
        compose.onNodeWithTag(LivePlayerKeys.CONTROLS).assertIsDisplayed()
        remote.assertFocused(s(R.string.player_pause))
        // ⏪ and ⏩ jump 10 s.
        keys.dispatch(android.view.KeyEvent(android.view.KeyEvent.ACTION_DOWN, android.view.KeyEvent.KEYCODE_MEDIA_REWIND))
        keys.dispatch(android.view.KeyEvent(android.view.KeyEvent.ACTION_DOWN, android.view.KeyEvent.KEYCODE_MEDIA_FAST_FORWARD))
        remote.settle()
        assertEquals(listOf("seekBy:-10", "seekBy:10"), events.calls.takeLast(2))
    }

    @Test
    fun aSwitchKeyFromAShiftedPositionAsksAndASecondNewPressSwitches() {
        val events = Events().apply { position = at(12 * MINUTE) }
        val toasts = TvToasts()
        remote.show { LivePlayerScreen(playing, ui, null, events, autoHide = false, now = { 0L }, toasts = toasts) }
        // At live a held ↑ zaps on (no question): the repeats arrive.
        remote.up()
        hold(android.view.KeyEvent.KEYCODE_DPAD_UP, 2)
        assertEquals(listOf("zap:1", "zap:1", "zap:1"), events.calls)
        events.calls.clear()
        // 12 minutes behind live: the first press asks with the hint, nothing switches.
        events.shifted = true
        remote.up()
        assertTrue(events.calls.isEmpty())
        val hint = (toasts.current.value?.second as TvToasts.Message.Plain).text
        assertEquals(switchHint(context.resources, false, 12 * MINUTE), hint)
        assertTrue(hint.contains(s(R.string.live_zap_pressAgain)))
        // Held, it confirms nothing.
        hold(android.view.KeyEvent.KEYCODE_DPAD_UP, 3)
        assertTrue(events.calls.isEmpty())
        // A second new press of the same choice switches; its repeats do nothing after the switch.
        remote.up()
        assertEquals(listOf("zap:1"), events.calls)
        hold(android.view.KeyEvent.KEYCODE_DPAD_UP, 2)
        assertEquals(listOf("zap:1"), events.calls)
        // Another choice asks anew (↓ is the previous channel, not the one asked for).
        remote.down()
        assertEquals(listOf("zap:1"), events.calls)
        remote.down()
        assertEquals(listOf("zap:1", "zap:-1"), events.calls)
        // Kanal + and LAST_CHANNEL follow the same rule.
        remote.press(Key.ChannelUp)
        remote.press(Key.ChannelUp)
        remote.press(Key.LastChannel)
        remote.press(Key.LastChannel)
        assertEquals(listOf("zap:1", "zap:-1", "zap:1", "last"), events.calls)
        // Kanal − asks anew.
        events.calls.clear()
        remote.press(Key.ChannelDown)
        assertTrue(events.calls.isEmpty())
    }

    @Test
    fun aChannelOfTheListAsksWithADialogWhoseStayHasTheFocus() {
        val events = Events().apply {
            position = at(5 * MINUTE)
            shifted = true
        }
        var current by mutableStateOf(ui)
        remote.show { LivePlayerScreen(playing, current, null, events, autoHide = false, now = { 0L }) }
        // A row of the channel list goes to the page model, which asks (LD-10).
        remote.left()
        remote.down()
        remote.ok()
        assertEquals("pick:3", events.calls.last())
        current = ui.copy(question = channels[2])
        remote.settle()
        compose.onNodeWithTag(LivePlayerKeys.QUESTION).assertIsDisplayed()
        remote.assertFocused(s(R.string.live_zap_stay))
        // Back stays.
        remote.back()
        assertEquals("answer:false:true", events.calls.last())
        current = ui
        remote.settle()
        compose.onNodeWithTag(LivePlayerKeys.QUESTION).assertDoesNotExist()
        // «Nicht mehr fragen», then «Wechseln».
        current = ui.copy(question = channels[2])
        remote.settle()
        remote.assertEveryControlReachable(hasAnyAncestor(hasTestTag(LivePlayerKeys.QUESTION)))
        remote.up()
        remote.assertFocused(s(R.string.live_zap_dontAsk))
        remote.ok()
        remote.down()
        remote.right()
        remote.assertFocused(s(R.string.live_zap_switch))
        remote.ok()
        assertEquals("answer:true:false", events.calls.last())
    }

    @Test
    fun withoutABufferNoTimeShiftControlShowsAndTheBannerSaysWhy() {
        val events = Events()
        val keys = TvRemoteKeys()
        val off = playing.copy(shift = LiveShift(refusal = LiveShiftRefusal.Unavailable))
        remote.show { LivePlayerScreen(off, ui, null, events, autoHide = false, now = { 0L }, remoteKeys = keys) }
        compose.onNodeWithTag(LivePlayerKeys.SHIFT_UNAVAILABLE, useUnmergedTree = true).assertIsDisplayed()
        remote.ok()
        remote.assertFocused(s(R.string.live_player_channelList))
        for (tag in listOf(LivePlayerKeys.SEEK, LivePlayerKeys.PAUSE, LivePlayerKeys.BACK10, LivePlayerKeys.FORWARD10, LivePlayerKeys.TO_LIVE)) {
            compose.onNodeWithTag(tag).assertDoesNotExist()
        }
        remote.back()
        // The pause key asks the controller, which says why (no controls open for it).
        keys.dispatch(android.view.KeyEvent(android.view.KeyEvent.ACTION_DOWN, android.view.KeyEvent.KEYCODE_MEDIA_PLAY_PAUSE))
        remote.settle()
        assertEquals("pause", events.calls.last())
        compose.onNodeWithTag(LivePlayerKeys.CONTROLS).assertDoesNotExist()
        assertFalse(off.shift.enabled)
    }

    private companion object {
        const val MINUTE = 60_000L

        /** The rewind limit, Unix ms: 30 November 2026, 19:00 UTC. */
        const val START = 1_796_065_200_000L
    }
}
