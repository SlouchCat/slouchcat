package com.slouchcat.app.tv.live

import android.view.ViewGroup
import androidx.activity.ComponentActivity
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.hasText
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
import com.slouchcat.core.browse.testing.FakeLive
import com.slouchcat.core.browse.testing.HTTP_SERVER
import com.slouchcat.core.browse.testing.testChannel
import com.slouchcat.core.player.LiveController
import com.slouchcat.core.player.testing.FakeLiveEngine
import com.slouchcat.core.player.testing.FakeLiveServer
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
        remote.left(8)
        remote.assertFocused(s(R.string.live_player_previousChannel))
        // Vorheriger Sender, −10 s, Weiter, +10 s, Nächster Sender, then the sign.
        remote.right(5)
        // Its name is what it shows: the distance once.
        assertEquals(pill, remote.focusedLabel())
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
    }

    /**
     * Seventh addendum to question 37, point 4 (Z-4a): OK on the paused pill goes back to live and plays
     * on, behind live and at the live edge («Pausiert · −0:00»), with the remote alone.
     */
    @Test
    fun okOnThePausedPillGoesBackToLive() = okOnThePausedPill(190_000L, "3:10")

    @Test
    fun okOnThePausedPillAtTheEdgeGoesOnToo() = okOnThePausedPill(0L, "0:00")

    private fun okOnThePausedPill(behind: Long, shown: String) {
        val events = Events().apply { position = at(behind) }
        remote.show { LivePlayerScreen(playing.copy(shift = shift.copy(paused = true)), ui, null, events, autoHide = false, now = { 0L }) }
        remote.ok()
        compose.onNodeWithTag(LivePlayerKeys.CONTROLS).assertIsDisplayed()
        val pill = s(R.string.live_player_pausedPill, shown)
        compose.onNode(hasTestTag(LivePlayerKeys.TO_LIVE) and hasText(pill)).assertIsDisplayed()
        // The pill sits right of the buttons: → until it has the focus.
        repeat(CONTROL_ROW) { if (remote.focusedLabel() != pill) remote.right() }
        assertEquals(pill, remote.focusedLabel())
        events.calls.clear()
        remote.ok()
        assertEquals(listOf("live"), events.calls)
        // Back closes the controls, then leaves: no trap.
        remote.back()
        compose.onNodeWithTag(LivePlayerKeys.CONTROLS).assertDoesNotExist()
        assertTrue(backLeaves())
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

    // ---- design review stage 4 (review-4-design-apps.md) -------------------------------------------

    /** H2: ◂ and ▸ of the controls ask from a shifted position like every switch (LD-10), in the page model. */
    @Test
    fun theChannelButtonsOfTheControlsAskFirst() {
        val server = FakeLiveServer().apply { timeshift = FakeLiveServer.buffer(0) }
        val engine = FakeLiveEngine { System.currentTimeMillis() }
        val vm = LivePlayerViewModel(LiveWatchRoute(2), FakeLive(), { HTTP_SERVER.address }) { scope ->
            LiveController(scope, scope, server, engine, capabilities = { null })
        }
        val events = object : LivePlayerEvents {
            override fun onZap(direction: Int) = vm.zap(direction)
            override fun onSelect(channel: LiveChannel) = vm.select(channel)
            override fun onLast() = vm.last()
            override fun onRetry() = vm.retry()
            override fun onCycleList() = vm.cycleList()
            override fun onBack() = Unit
            override fun onHome() = Unit
            override fun onPick(channel: LiveChannel) = vm.pick(channel)
            override fun onAnswer(switch: Boolean, askAgain: Boolean) = vm.answer(switch, askAgain)
            override fun onTogglePause() = vm.togglePause()
            override fun position(): LivePosition? = vm.position()
            override fun shifted(): Boolean = vm.shifted()
        }
        remote.show {
            val state by vm.state.collectAsState()
            val ui by vm.ui.collectAsState()
            LivePlayerScreen(state, ui, null, events, autoHide = false)
        }
        remote.settle()
        compose.runOnUiThread { engine.ready() }
        remote.settle()
        assertTrue(vm.state.value.shift.enabled)
        // Paused, then OK on «Vorheriger Sender» in the controls.
        remote.ok()
        compose.runOnUiThread { vm.togglePause() }
        remote.settle()
        remote.left(2)
        remote.assertFocused(s(R.string.live_player_previousChannel))
        remote.ok()
        compose.onNodeWithTag(LivePlayerKeys.QUESTION).assertIsDisplayed()
        assertEquals(0, server.count("tune:"))
        // «Bleiben»: no switch; ▸ asks again, «Wechseln» switches to the next channel.
        remote.back()
        assertEquals(0, server.count("tune:"))
        compose.onNodeWithTag(LivePlayerKeys.QUESTION).assertDoesNotExist()
        // The focus is back on the button that asked (`14` 5: back to the trigger).
        remote.assertFocused(s(R.string.live_player_previousChannel))
        // Vorheriger Sender, −10 s, Weiter, +10 s, Nächster Sender.
        remote.right(4)
        remote.assertFocused(s(R.string.live_player_nextChannel))
        remote.ok()
        compose.onNodeWithTag(LivePlayerKeys.QUESTION).assertIsDisplayed()
        assertEquals(0, server.count("tune:"))
        remote.right()
        remote.ok()
        assertEquals(1, server.count("tune:"))
        compose.runOnUiThread { vm.end() }
    }

    /** M1: the controls lie on a fixed dark ground: texts ≥ 4.5:1, track and controls ≥ 3:1 on a bright picture. */
    @Test
    fun theBarIsReadableOnABrightPicture() {
        val events = Events().apply { position = at(15 * MINUTE) }
        remote.show {
            val bright = com.slouchcat.core.design.SlouchcatTheme.colors.tx
            LivePlayerScreen(playing.copy(shift = shift.copy(paused = true)), ui, null, events, autoHide = false, now = { 0L }, surface = { androidx.compose.foundation.layout.Box(androidx.compose.ui.Modifier.fillMaxSize().background(bright)) })
        }
        remote.ok()
        for (text in listOf(s(R.string.live_player_since, "").trim(), s(R.string.live_player_liveEdge, "").trim())) {
            val node = compose.onNode(hasText(text, substring = true), useUnmergedTree = true)
            assertTrue("«$text» ${contrastIn(node)}", contrastIn(node) >= 4.5)
        }
        val pill = compose.onNodeWithTag(LivePlayerKeys.TO_LIVE)
        assertTrue("pill ${contrastIn(pill)}", contrastIn(pill) >= 4.5)
        for (tag in listOf(LivePlayerKeys.BACK10, LivePlayerKeys.PAUSE, LivePlayerKeys.FORWARD10, LivePlayerKeys.NEXT)) {
            val button = contrastIn(compose.onNodeWithTag(tag))
            assertTrue("$tag $button", button >= 3.0)
        }
        // The track: the part to come and the part played against the ground above it.
        val bar = compose.onNodeWithTag(LivePlayerKeys.SEEK).captureToImage().asAndroidBitmap()
        val ground = bar.getPixel(bar.width / 2, 0)
        val middle = bar.height / 2
        val toCome = bar.getPixel(bar.width * 9 / 10, middle)
        val played = bar.getPixel(bar.width / 4, middle)
        assertTrue("track ${ratio(toCome, ground)}", ratio(toCome, ground) >= 3.0)
        assertTrue("played ${ratio(played, ground)}", ratio(played, ground) >= 3.0)
    }

    /** M2: −10 and +10 carry their number, like the sound player's 15 and 30. */
    @Test
    fun theJumpButtonsShowTheirSeconds() {
        remote.show { LivePlayerScreen(playing, ui, null, Events().apply { position = at(0) }, autoHide = false, now = { 0L }) }
        remote.ok()
        for (tag in listOf(LivePlayerKeys.BACK10, LivePlayerKeys.FORWARD10)) {
            compose.onNode(hasTestTag(LivePlayerKeys.JUMP_SECONDS) and hasAnyAncestor(hasTestTag(tag)), useUnmergedTree = true).assertIsDisplayed()
        }
    }

    /** N2: the stub before the limit is hatched like a gap of the guide. */
    @Test
    fun theStubIsHatched() {
        val now = com.slouchcat.core.api.generated.models.LiveProgrammeBrief(ref = "p1", title = "Testsendung", start = START - 10 * MINUTE, stop = START + 40 * MINUTE)
        val channel = channels[1].copy(now = now)
        remote.show { LivePlayerScreen(playing.copy(channel = channel), ui.copy(nowNext = channel), null, Events().apply { position = at(0) }, autoHide = false, now = { 0L }) }
        remote.ok()
        val stub = compose.onNodeWithTag(LivePlayerKeys.STUB, useUnmergedTree = true).captureToImage().asAndroidBitmap()
        val row = (0 until stub.width).map { luminance(stub.getPixel(it, stub.height / 2)) }
        assertTrue("stripes ${row.max()} / ${row.min()}", (row.max() + 0.05) / (row.min() + 0.05) >= 1.5)
    }

    /** N3: the hint of LD-10 never lies over the banner «Jetzt». */
    @Test
    fun theHintOfASwitchKeyHidesTheBanner() {
        val events = Events().apply {
            position = at(12 * MINUTE)
            shifted = true
        }
        remote.show { LivePlayerScreen(playing, ui, null, events, autoHide = false, now = { 0L }, toasts = TvToasts()) }
        compose.onNodeWithTag(LivePlayerKeys.BANNER).assertIsDisplayed()
        remote.up()
        compose.onNodeWithTag(LivePlayerKeys.BANNER).assertDoesNotExist()
    }

    /** N4: OK on the bar pauses or plays on, and the bar names that action. */
    @Test
    fun theActionOfTheBarSaysWhatItDoes() {
        var state by mutableStateOf(playing)
        remote.show { LivePlayerScreen(state, ui, null, Events().apply { position = at(0) }, autoHide = false, now = { 0L }) }
        remote.ok()
        fun action() = compose.onNodeWithTag(LivePlayerKeys.SEEK).fetchSemanticsNode().config[androidx.compose.ui.semantics.SemanticsActions.OnClick].label
        assertEquals(s(R.string.player_pause), action())
        state = playing.copy(shift = shift.copy(paused = true))
        remote.settle()
        assertEquals(s(R.string.player_play), action())
    }

    /** N5: ⏪ and ⏩ spool like the video player: growing steps, the controls show, one jump when the presses stop. */
    @Test
    fun theSpoolKeysOfTheRemoteGrowAndShowTheBar() {
        val events = Events().apply { position = at(0) }
        val keys = TvRemoteKeys()
        remote.show { LivePlayerScreen(playing, ui, null, events, autoHide = false, now = { 0L }, remoteKeys = keys) }
        keys.dispatch(android.view.KeyEvent(android.view.KeyEvent.ACTION_DOWN, android.view.KeyEvent.KEYCODE_MEDIA_REWIND))
        keys.dispatch(android.view.KeyEvent(android.view.KeyEvent.ACTION_DOWN, android.view.KeyEvent.KEYCODE_MEDIA_REWIND))
        keys.dispatch(android.view.KeyEvent(android.view.KeyEvent.ACTION_DOWN, android.view.KeyEvent.KEYCODE_MEDIA_REWIND))
        remote.settle()
        compose.onNodeWithTag(LivePlayerKeys.CONTROLS).assertIsDisplayed()
        assertTrue(events.calls.none { it.startsWith("seekBy") })
        repeat(3) { remote.settle() }
        // 10 s, 10 s, 20 s (`Scrub`).
        assertEquals(listOf("seekTo:${START + 30 * MINUTE - 40_000}"), events.calls)
    }

    private fun luminance(color: Int): Double {
        fun channel(v: Int): Double = (v / 255.0).let { if (it <= 0.03928) it / 12.92 else Math.pow((it + 0.055) / 1.055, 2.4) }
        return 0.2126 * channel(android.graphics.Color.red(color)) + 0.7152 * channel(android.graphics.Color.green(color)) + 0.0722 * channel(android.graphics.Color.blue(color))
    }

    private fun ratio(a: Int, b: Int): Double {
        val (x, y) = luminance(a) to luminance(b)
        return (maxOf(x, y) + 0.05) / (minOf(x, y) + 0.05)
    }

    /** The contrast of the strongest pixel of [node] against its most frequent one (its ground). */
    private fun contrastIn(node: androidx.compose.ui.test.SemanticsNodeInteraction): Double {
        val bitmap = node.captureToImage().asAndroidBitmap()
        val pixels = IntArray(bitmap.width * bitmap.height).also { bitmap.getPixels(it, 0, bitmap.width, 0, 0, bitmap.width, bitmap.height) }
        val ground = pixels.toList().groupingBy { it }.eachCount().maxBy { it.value }.key
        return pixels.maxOf { ratio(it, ground) }
    }

    private companion object {
        const val MINUTE = 60_000L

        /** More than the buttons of the control row. */
        const val CONTROL_ROW = 8

        /** The rewind limit, Unix ms: 30 November 2026, 19:00 UTC. */
        const val START = 1_796_065_200_000L
    }
}
