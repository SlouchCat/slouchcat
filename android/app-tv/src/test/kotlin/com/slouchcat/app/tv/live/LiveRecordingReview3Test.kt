package com.slouchcat.app.tv.live

import androidx.activity.ComponentActivity
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isRoot
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.text.TextLayoutResult
import com.slouchcat.app.tv.testing.Dpad
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveProfileRecordings
import com.slouchcat.core.api.generated.models.LiveRecordingBrief
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.browse.live.LiveDeleteQuestion
import com.slouchcat.core.browse.live.LiveGapSummary
import com.slouchcat.core.browse.live.LiveRecordButton
import com.slouchcat.core.browse.live.LiveRecordingDetail
import com.slouchcat.core.browse.live.LiveRecordingOrigin
import com.slouchcat.core.browse.live.playOffer
import com.slouchcat.core.browse.testing.brief
import com.slouchcat.core.browse.testing.testChannel
import com.slouchcat.core.browse.testing.testRecording
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.data.LiveZapList
import com.slouchcat.core.player.LiveState
import com.slouchcat.core.strings.R
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/**
 * The re-check of the design review of P18 (round 3, `review-5-design-tv.md` «Nachprüfung»): the
 * three choices of LD-06 for a running recording and the third start of LS-09 shown whole in German
 * and English on 960 and 1280 dp, «Geplant» never with the light ground of the focus, the list
 * separator of the language in a spoken line. Each test failed before its fix.
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class LiveRecordingReview3Test {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val remote = Dpad(compose)

    private fun s(id: Int, vararg args: Any) = compose.activity.getString(id, *args)

    private val now = System.currentTimeMillis()
    private val minute = 60_000L

    /** [label] inside the element [tag]: drawn without cut (no visual overflow) and inside the screen. */
    private fun assertWhole(tag: String, label: String) {
        val text = compose.onNode(hasText(label) and hasAnyAncestor(hasTestTag(tag)), useUnmergedTree = true)
        val layout = mutableListOf<TextLayoutResult>()
        text.fetchSemanticsNode().config[SemanticsActions.GetTextLayoutResult].action?.invoke(layout)
        assertFalse("«$label» is cut", layout.single().hasVisualOverflow)
        val root = compose.onNode(isRoot()).getBoundsInRoot()
        val bounds = compose.onNodeWithTag(tag).getBoundsInRoot()
        assertTrue("«$label» leaves the screen: $bounds", bounds.left >= root.left && bounds.right <= root.right && bounds.bottom <= root.bottom)
        assertTrue("«$label» has no room", bounds.right - bounds.left > (bounds.bottom - bounds.top))
    }

    // ---- NEU-1: LD-06 of a running recording, its three choices whole ------------------------------

    private fun stopDialog() {
        val events = object : DeleteDialogEvents {
            override fun onDelete() = Unit
            override fun onDismiss() = Unit
        }
        remote.show { DeleteDialog(LiveDeleteQuestion(listOf("w"), 1_000_000_000, "Testsendung Läuft", running = true, appointment = false), events) }
        // The focus stays on recording on.
        remote.assertFocused(s(R.string.live_recordings_stop_continue))
        assertWhole(RecordingDialogKeys.CANCEL, s(R.string.live_recordings_stop_continue))
        assertWhole(RecordingDialogKeys.STOP_ONLY, s(R.string.live_recordings_stop_keep))
        assertWhole(RecordingDialogKeys.STOP_DELETE, s(R.string.live_recordings_delete_stopAndDelete))
    }

    @Test
    @Config(sdk = [34], qualifiers = "de-w960dp-h540dp-land-television-xhdpi")
    fun neu1StopChoicesWholeGerman960() = stopDialog()

    @Test
    @Config(sdk = [34], qualifiers = "de-w1280dp-h720dp-land-television-mdpi")
    fun neu1StopChoicesWholeGerman1280() = stopDialog()

    @Test
    @Config(sdk = [34], qualifiers = "en-w960dp-h540dp-land-television-xhdpi")
    fun neu1StopChoicesWholeEnglish960() = stopDialog()

    @Test
    @Config(sdk = [34], qualifiers = "en-w1280dp-h720dp-land-television-mdpi")
    fun neu1StopChoicesWholeEnglish1280() = stopDialog()

    // ---- NEU-2: «Ab Aufnahmebeginn (mit Vorlauf)» on LS-09 whole -----------------------------------------

    private fun thirdStart() {
        val r = testRecording("a", start = now - 200 * minute, title = "Testsendung Alpha")
        val detail = LiveRecordingDetail(r, LiveGapSummary.of(r.gaps, now), emptyList(), emptyList(), r.playOffer(), LiveRecordingOrigin(r.kind, r.createdAt))
        val events = object : LiveRecordingEvents {
            override fun onTab(tab: LiveTab) = Unit
            override fun onPlay(from: String) = Unit
            override fun onRetention() = Unit
            override fun onStop() = Unit
            override fun onDelete() = Unit
            override fun onBack() = Unit
            override fun onRetry() = Unit
        }
        remote.show { LiveRecordingScreen(Loadable.Ready(detail), events, now = now) }
        assertWhole(RecordingKeys.FROM_PRE_ROLL, s(R.string.live_rec_player_fromPreRoll))
    }

    @Test
    @Config(sdk = [34], qualifiers = "de-w960dp-h540dp-land-television-xhdpi")
    fun neu2ThirdStartWholeGerman() = thirdStart()

    @Test
    @Config(sdk = [34], qualifiers = "en-w960dp-h540dp-land-television-xhdpi")
    fun neu2ThirdStartWholeEnglish() = thirdStart()

    // ---- NEU-3: «Geplant» never looks like the focus ------------------------------------------------------------

    private fun luminance(color: Int): Double {
        fun channel(v: Int): Double = (v / 255.0).let { if (it <= 0.03928) it / 12.92 else Math.pow((it + 0.055) / 1.055, 2.4) }
        return 0.2126 * channel(android.graphics.Color.red(color)) + 0.7152 * channel(android.graphics.Color.green(color)) + 0.0722 * channel(android.graphics.Color.blue(color))
    }

    private fun ratio(a: Int, b: Int): Double {
        val (x, y) = luminance(a) to luminance(b)
        return (maxOf(x, y) + 0.05) / (minOf(x, y) + 0.05)
    }

    private fun ground(node: SemanticsNodeInteraction): Pair<Int, IntArray> {
        val bitmap = node.captureToImage().asAndroidBitmap()
        val pixels = IntArray(bitmap.width * bitmap.height).also { bitmap.getPixels(it, 0, bitmap.width, 0, 0, bitmap.width, bitmap.height) }
        return pixels.toList().groupingBy { it }.eachCount().maxBy { it.value }.key to pixels
    }

    @Test
    @Config(sdk = [34], qualifiers = "en-w960dp-h540dp-land-television-xhdpi")
    fun neu3PlannedIsNotTheFocus() {
        val channels = (1L..3L).map { testChannel(it) }
        val state = LiveState(channel = channels[0], list = channels, since = 0, picture = true, playing = true)
        val ui = LivePlayerUi(list = LiveZapList.All, lists = listOf(LiveZapList.All), zap = channels, all = channels)
        val planned = testRecording("p", state = LiveRecordingState.SCHEDULED, start = now + 30 * minute).brief()
        val events = object : LivePlayerEvents {
            override fun onZap(direction: Int) = Unit
            override fun onSelect(channel: LiveChannel) = Unit
            override fun onLast() = Unit
            override fun onRetry() = Unit
            override fun onCycleList() = Unit
            override fun onBack() = Unit
            override fun onHome() = Unit
        }
        val bright = androidx.compose.ui.graphics.Color.White
        remote.show { LivePlayerScreen(state, ui, null, events, autoHide = false, record = LiveRecordButton.Planned(planned), surface = { Box(Modifier.fillMaxSize().background(bright)) }) }
        remote.ok()
        // The focus is on «Senderliste», right beside «Geplant».
        remote.assertFocused(s(R.string.live_player_channelList))
        val (focusGround, _) = ground(compose.onNodeWithTag(LivePlayerKeys.LIST))
        val (plannedGround, pixels) = ground(compose.onNodeWithTag(LivePlayerKeys.RECORD))
        assertTrue("«Geplant» against the focus ${"%.2f".format(ratio(plannedGround, focusGround))}:1", ratio(plannedGround, focusGround) >= 3.0)
        // Its words ≥ 4.5:1 on its ground.
        assertTrue("words ${"%.2f".format(pixels.maxOf { ratio(it, plannedGround) })}:1", pixels.maxOf { ratio(it, plannedGround) } >= 4.5)
    }

    // ---- N6: the spoken line of a profile with the list separator of the language ----------------------------

    @Test
    @Config(sdk = [34], qualifiers = "ja-w960dp-h540dp-land-television-xhdpi")
    fun n6TheProfileLineUsesTheSeparatorOfTheLanguage() {
        val events = object : LiveProfileRecordingsEvents {
            override fun onTab(tab: LiveTab) = Unit
            override fun onOpenProfile(profileId: Long) = Unit
            override fun onOpen(row: LiveRecordingBrief) = Unit
            override fun onPlay(row: LiveRecordingBrief) = Unit
            override fun onDelete(row: LiveRecordingBrief, owner: String) = Unit
            override fun onRetry() = Unit
            override fun onBack() = Unit
        }
        remote.show { LiveProfileRecordingsScreen(Loadable.Ready(listOf(LiveProfileRecordings(9, "Mia", 1, 1_000_000_000))), emptyMap(), null, canPlay = true, events = events, now = now) }
        val said = compose.onNodeWithTag(RecordingKeys.profile(9)).fetchSemanticsNode().config[SemanticsProperties.ContentDescription].joinToString()
        assertTrue("«$said»", said.startsWith("Mia" + s(R.string.format_listSeparator)))
    }
}
