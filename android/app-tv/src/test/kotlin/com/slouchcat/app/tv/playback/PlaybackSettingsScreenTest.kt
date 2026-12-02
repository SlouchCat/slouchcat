package com.slouchcat.app.tv.playback

import android.content.Context
import androidx.activity.ComponentActivity
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsOff
import androidx.compose.ui.test.assertIsOn
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.test.core.app.ApplicationProvider
import com.slouchcat.app.tv.testing.Dpad
import com.slouchcat.app.tv.testing.EMULATOR_TV
import com.slouchcat.app.tv.testing.FakePrefs
import com.slouchcat.app.tv.testing.TV
import com.slouchcat.core.api.generated.models.SubtitleMode
import com.slouchcat.core.player.AudioSetting
import com.slouchcat.core.player.DeviceSettings
import com.slouchcat.core.player.MemoryLiveAskStore
import com.slouchcat.core.player.MemoryDeviceSettingsStore
import com.slouchcat.core.player.QualityChoice
import com.slouchcat.core.strings.R
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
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
 * «Einstellungen › Wiedergabe» with the remote (mockup `/settings/playback`): the start focus on
 * «Qualität», every row reached, a menu chooses and closes, the switches, the sound: automatic,
 * always stereo, formats and channels by hand, prefilled with what the TV found; with the right
 * «Live-TV» the switch «Vor dem Senderwechsel mit Zeitversatz fragen» (seventh addendum to question
 * 37, point 5).
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = TV)
class PlaybackSettingsScreenTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val remote = Dpad(compose)
    private val context: Context = ApplicationProvider.getApplicationContext()
    private val store = MemoryDeviceSettingsStore(DeviceSettings(qualityMobile = QualityChoice.Auto, qualityWifi = QualityChoice.Auto))
    private val prefs = FakePrefs()
    private fun s(id: Int, vararg args: Any) = context.getString(id, *args)
    private val menu = hasAnyAncestor(SemanticsMatcher.keyIsDefined(SemanticsProperties.PaneTitle))
    private val soundbar = EMULATOR_TV.copy(passthrough = setOf("ac3", "eac3"))

    private val ask = MemoryLiveAskStore(ask = false)

    private fun show(liveTv: Boolean = false) {
        val vm = PlaybackSettingsViewModel(store, prefs, ask) { soundbar }
        remote.show {
            val state by vm.state.collectAsState()
            PlaybackSettingsScreen(state, events(vm), profileName = "Primary", liveTv = liveTv)
        }
        remote.settle()
    }

    private fun asks() = runBlocking { ask.ask.first() }

    private fun backLeaves(): Boolean = !compose.activity.onBackPressedDispatcher.hasEnabledCallbacks()

    @Test
    fun withLiveTvTheSwitchAsksAgainOnThisDevice() {
        show(liveTv = true)
        remote.assertEveryControlReachable()
        compose.onNode(hasText(s(R.string.settings_playback_live_title))).assertExists()
        compose.onNode(hasText(s(R.string.settings_playback_live_thisDevice))).assertExists()
        val switch = s(R.string.settings_playback_live_askBeforeSwitch)
        // Down to the last row; «Nicht mehr fragen» was chosen in the player, so it is off.
        repeat(ROWS) { if (!remote.focusedLabel().contains(switch)) remote.down() }
        remote.assertFocused(switch)
        remote.assertFocused(s(R.string.settings_playback_live_thisDevice))
        val node = compose.onNodeWithTag(PlaybackKeys.ASK_BEFORE_SWITCH)
        node.assertIsOff()
        // The focus is visible: the row looks different from itself without it.
        remote.assertFocusVisible(node, compose.onNode(hasText(s(R.string.tv_playback_soundManual)) and hasClickAction()))
        remote.ok()
        assertTrue(asks())
        node.assertIsOn()
        remote.ok()
        assertFalse(asks())
        // The note of the page stays in sight above the section (review N2).
        compose.onNodeWithTag(PlaybackKeys.DEVICE_NOTE).assertIsDisplayed()
        // Off and in focus, frame and knob stand out from the light row (≥ 3:1, WCAG 1.4.11).
        assertTrue(contrastOfFocusedSwitch() >= 3.0)
        // Back leaves the page: nothing holds it.
        assertTrue(backLeaves())
    }

    /** Every switch of the page, off and in focus: frame and knob ≥ 3:1 against the light row (review M1). */
    @Test
    fun everySwitchOffInFocusStandsOut() {
        runBlocking { store.update { it.copy(autoplayNext = false, offerSkipIntro = false) } }
        show(liveTv = true)
        for (title in listOf(s(R.string.app_playback_autoplay), s(R.string.app_playback_skipIntro), s(R.string.settings_playback_live_askBeforeSwitch))) {
            repeat(ROWS) { if (!remote.focusedLabel().contains(title)) remote.down() }
            remote.assertFocused(title)
            val contrast = contrastOfFocusedSwitch()
            assertTrue("$title: $contrast", contrast >= 3.0)
        }
    }

    /** The contrast between the darkest and the lightest pixel of the focused switch's track. */
    private fun contrastOfFocusedSwitch(): Double {
        val track = compose.onNode(hasTestTag(PlaybackKeys.SWITCH_TRACK) and hasAnyAncestor(androidx.compose.ui.test.isFocused()), useUnmergedTree = true)
        val bitmap = track.captureToImage().asAndroidBitmap()
        val pixels = IntArray(bitmap.width * bitmap.height).also { bitmap.getPixels(it, 0, bitmap.width, 0, 0, bitmap.width, bitmap.height) }
        fun channel(v: Int): Double = (v / 255.0).let { if (it <= 0.03928) it / 12.92 else Math.pow((it + 0.055) / 1.055, 2.4) }
        fun luminance(p: Int) = 0.2126 * channel(p shr 16 and 0xFF) + 0.7152 * channel(p shr 8 and 0xFF) + 0.0722 * channel(p and 0xFF)
        val l = pixels.map(::luminance)
        return (l.max() + 0.05) / (l.min() + 0.05)
    }

    @Test
    fun withoutLiveTvNoSection() {
        show()
        compose.onNode(hasText(s(R.string.settings_playback_live_title))).assertDoesNotExist()
        compose.onNode(hasTestTag(PlaybackKeys.ASK_BEFORE_SWITCH)).assertDoesNotExist()
    }

    private fun device() = runBlocking { store.settings.first() }

    @Test
    fun everyRowIsReachedAndTheQualityIsChosenInAMenu() {
        show()
        remote.assertFocused(s(R.string.app_playback_quality))
        remote.assertEveryControlReachable()
        remote.ok()
        remote.assertFocused(s(R.string.app_playback_choice_auto))
        remote.down(2)
        remote.ok()
        remote.settle()
        assertEquals(QualityChoice.Medium, device().qualityWifi)
        assertEquals(QualityChoice.Medium, device().qualityMobile)
        remote.assertFocused(s(R.string.app_playback_quality))
    }

    @Test
    fun theSubtitlesOfTheProfileGoToTheServer() {
        show()
        remote.down(2)
        remote.assertFocused(s(R.string.settings_playback_subtitleMode_label))
        remote.ok()
        remote.assertFocused(s(R.string.settings_playback_subtitleMode_forced))
        remote.assertEveryControlReachable(menu)
        remote.down()
        remote.ok()
        remote.settle()
        assertEquals(SubtitleMode.FOREIGN, prefs.saved.single().subtitleMode)
    }

    @Test
    fun theSoundAutomaticAlwaysStereoOrByHand() {
        show()
        // What the TV found: Dolby Digital and Dolby Digital Plus, 5.1.
        compose.onNode(hasText(s(R.string.tv_playback_detected, "Dolby Digital, Dolby Digital Plus", "5.1"))).assertExists()
        // With the remote: down (or up) to the row, OK.
        fun press(text: String) {
            repeat(ROWS) { if (!remote.focusedLabel().contains(text)) remote.down() }
            repeat(ROWS) { if (!remote.focusedLabel().contains(text)) remote.up() }
            remote.assertFocused(text)
            remote.ok()
            remote.settle()
        }
        press(s(R.string.tv_playback_soundStereo))
        assertEquals(AudioSetting.Stereo, device().audio)
        compose.onNode(hasText(s(R.string.tv_playback_passedStereo))).assertExists()
        // By hand: filled with the decoders and what passed through, then DTS on, 7.1.
        press(s(R.string.tv_playback_soundManual))
        assertEquals(AudioSetting.Manual(setOf("aac", "flac", "opus", "ac3", "eac3"), 6), device().audio)
        press("DTS")
        assertTrue("dts" in (device().audio as AudioSetting.Manual).formats)
        press(s(R.string.tv_playback_channels))
        remote.down()
        remote.ok()
        remote.settle()
        assertEquals(8, (device().audio as AudioSetting.Manual).channels)
        press(s(R.string.tv_playback_soundAuto))
        assertEquals(AudioSetting.Auto, device().audio)
    }

    private companion object {
        const val ROWS = 16
    }
}
