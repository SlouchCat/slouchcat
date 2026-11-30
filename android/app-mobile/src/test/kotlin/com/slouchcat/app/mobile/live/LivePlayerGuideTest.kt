package com.slouchcat.app.mobile.live

import androidx.compose.ui.test.assert
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import com.slouchcat.app.mobile.testing.assertEveryControlLabelledAndTappable
import com.slouchcat.app.mobile.testing.assertEveryControlLabelledAndTappableWhenScrolled
import com.slouchcat.app.mobile.testing.reveal
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveGuideRow
import com.slouchcat.core.browse.live.LiveGuideUi
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.data.LiveZapList
import com.slouchcat.core.player.LiveState
import com.slouchcat.core.strings.R
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * LS-07 of the phone app with the programme guide (concept 28 stage 2, `14` 4.5, 4.9, rule 8):
 * under the picture «Jetzt» with title and time and «Danach», «Details» (leaves the player) and
 * «Programm» (a sheet from below with «Jetzt und danach»; a channel switches in the player).
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LivePlayerGuideTest {
    @get:Rule
    val compose = createComposeRule()

    private val calls = mutableListOf<String>()
    private val events = object : LivePlayerEvents {
        override fun onZap(direction: Int) { calls += "zap:$direction" }
        override fun onSelect(channel: LiveChannel) { calls += "select:${channel.id}" }
        override fun onRetry() { calls += "retry" }
        override fun onChooseList(list: LiveZapList) { calls += "list:$list" }
        override fun onBack() { calls += "back" }
        override fun onHome() { calls += "home" }
        override fun onDetails(ref: String) { calls += "details:$ref" }
    }
    private val channel = CHANNELS[1]
    private val withNow = channel.copy(now = running(channel), next = following(channel), hasEpg = true)
    private val playing = LiveState(channel = channel, list = CHANNELS, since = 0, picture = true, playing = true)
    private val ui = LivePlayerUi(list = LiveZapList.All, lists = listOf(LiveZapList.All), zap = CHANNELS, loading = false, nowNext = withNow)

    private fun show(ui: LivePlayerUi = this.ui, guide: Boolean = true) = compose.setContent {
        LiveTest {
            LivePlayerScreen(
                playing,
                ui,
                null,
                events,
                screenReader = true,
                guide = if (!guide) null else { close -> GuideSheetStandIn(close) },
            )
        }
    }

    @androidx.compose.runtime.Composable
    private fun GuideSheetStandIn(close: () -> Unit) {
        val rows = listOf(LiveGuideRow(CHANNELS[0], listOf(running(CHANNELS[0]), following(CHANNELS[0]))))
        val from = NOW - 41 * 60_000L
        LiveGuideSheet(
            LiveGuideUi(from = from, to = from + 360 * 60_000L, rows = Loadable.Ready(rows), total = 1),
            null,
            object : LiveGuideEvents {
                override fun onTab(tab: LiveTab) = Unit
                override fun onAt(at: Long?) = Unit
                override fun onShift(minutes: Int) = Unit
                override fun onList(list: LiveZapList) = Unit
                override fun onNearEnd() = Unit
                override fun onWatch(channel: LiveChannel) {
                    calls += "sheet-watch:${channel.id}"
                    close()
                }
                override fun onOpen(ref: String) { calls += "sheet-open:$ref" }
                override fun onMenu(ref: String) { calls += "sheet-menu:$ref" }
                override fun onSearch() = Unit
                override fun onRetry() = Unit
            },
            onClose = close,
        )
    }

    private fun card() {
        show()
        compose.onNodeWithTag(LivePlayerKeys.INFO).assertIsDisplayed()
        // Under the picture «Jetzt» and «Danach»; the controls on the picture name what runs too.
        compose.onNodeWithTag(LivePlayerKeys.INFO).assert(androidx.compose.ui.test.hasAnyDescendant(hasText(running(channel).title)))
        compose.onNodeWithTag(LivePlayerKeys.INFO).assert(androidx.compose.ui.test.hasAnyDescendant(hasText(following(channel).title)))
        compose.onNodeWithTag(LivePlayerKeys.CONTROLS).assert(androidx.compose.ui.test.hasAnyDescendant(hasText(running(channel).title)))
        compose.assertEveryControlLabelledAndTappable()
        compose.reveal(compose.onNode(hasText(s(R.string.live_programme_open)) and hasClickAction())).performClick()
        compose.reveal(compose.onNode(hasText(s(R.string.live_player_guide)) and hasClickAction())).performClick()
        compose.onNode(hasText(s(R.string.live_player_guide)) and androidx.compose.ui.test.isHeading()).assertExists()
        compose.assertEveryControlLabelledAndTappableWhenScrolled()
        compose.onNodeWithTag(LiveGuideKeys.head(CHANNELS[0].id)).performClick()
        assertEquals(listOf("details:${running(channel).ref}", "sheet-watch:1"), calls)
        // The sheet closed with the switch.
        assertTrue(compose.onAllNodes(androidx.compose.ui.test.hasTestTag(LiveGuideKeys.head(CHANNELS[0].id))).fetchSemanticsNodes().isEmpty())
    }

    @Test @Config(qualifiers = PHONE)
    fun cardPhone() = card()

    @Test @Config(qualifiers = "w800dp-h1280dp")
    fun cardTablet() = card()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun cardPhoneLargeFont() = card()

    /** A server before 1.49.0: no «Programm», no «Details», «Keine Programmdaten» as in stage 1. */
    @Test @Config(qualifiers = PHONE)
    fun anOlderServerKeepsTheCardOfStageOne() {
        show(ui.copy(nowNext = null), guide = false)
        compose.onNodeWithTag(LivePlayerKeys.INFO).assert(androidx.compose.ui.test.hasAnyDescendant(hasText(s(R.string.live_epg_none))))
        assertTrue(compose.onAllNodes(hasText(s(R.string.live_player_guide))).fetchSemanticsNodes().isEmpty())
        assertTrue(compose.onAllNodes(hasText(s(R.string.live_programme_open))).fetchSemanticsNodes().isEmpty())
    }
}
