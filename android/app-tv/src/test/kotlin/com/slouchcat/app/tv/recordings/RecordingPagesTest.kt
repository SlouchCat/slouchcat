package com.slouchcat.app.tv.recordings

import android.view.KeyEvent
import androidx.activity.ComponentActivity
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performKeyPress
import androidx.compose.ui.test.requestFocus
import com.slouchcat.app.tv.audio.AudioFeature
import com.slouchcat.app.tv.livetv.LastLiveChannel
import com.slouchcat.app.tv.livetv.LiveChannels
import com.slouchcat.app.tv.livetv.LiveTvFeature
import com.slouchcat.app.tv.player.PlayerFeature
import com.slouchcat.app.tv.testing.FakeAuth
import com.slouchcat.app.tv.testing.Pages
import com.slouchcat.app.tv.testing.TV
import com.slouchcat.app.tv.testing.TestAudio
import com.slouchcat.app.tv.testing.label
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannelList
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingReason
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRecordingView
import com.slouchcat.core.browse.testing.FakeHome
import com.slouchcat.core.browse.testing.FakeRadio
import com.slouchcat.core.browse.testing.FakeRecordings
import com.slouchcat.core.browse.testing.liveRecording
import com.slouchcat.core.browse.testing.recordingRule
import com.slouchcat.core.browse.testing.sessionInfo
import com.slouchcat.core.player.testing.FakeLiveTvPlayer
import com.slouchcat.core.strings.R
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper
import java.util.concurrent.TimeUnit
import kotlin.coroutines.EmptyCoroutineContext

/**
 * The details of a recording, the page of a series and the menus of cards and episodes on the TV
 * (concept 32, package 7 step C4; E-M6, E-M21; rule 8): OK on a finished card opens its page, a rule
 * its series; the menu key and OK held open the menu with «Aufnahme öffnen» first; every action of
 * a menu is a button on the page; deleting asks and hands the focus on; back on a list reads it
 * again; a recording that is not there says so with a way back; every control reachable, named,
 * the focus visible, Back one level.
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = TV)
class RecordingPagesTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val pages = Pages(compose)
    private val remote = pages.remote
    private val audio = TestAudio()

    private val live = LiveTvFeature(
        player = { _, _ -> FakeLiveTvPlayer() },
        channels = { LiveChannels { ApiResult.Ok(LiveChannelList(emptyList(), emptyList())) } },
        codecs = { _, _ -> null },
        last = { LastLiveChannel.None },
        background = EmptyCoroutineContext,
    )

    private fun s(id: Int, vararg args: Any) = pages.s(id, *args)

    private fun open(recordings: FakeRecordings) {
        val auth = FakeAuth().apply { info = ApiResult.Ok(sessionInfo().copy(liveTv = true)) }
        val features = com.slouchcat.app.tv.shell.features.filterNot { it is AudioFeature || it is LiveTvFeature || it is PlayerFeature } + audio.feature + live
        pages.show({ it.copy(home = FakeHome(), radio = FakeRadio(), recordings = recordings) }, features = features, auth = auth)
        pages.waitFor(s(R.string.app_radio_title))
        idle(FRAME)
        pages.openRail(s(R.string.nav_liveTvRecordings))
        idle(FRAME)
        compose.onNode(hasTestTag(RecordingsPageKeys.PAGE)).assertExists()
    }

    private fun idle(ms: Long) {
        compose.mainClock.advanceTimeBy(ms)
        ShadowLooper.idleMainLooper(ms, TimeUnit.MILLISECONDS)
        remote.settle()
    }

    private fun exists(tag: String) = compose.onAllNodes(hasTestTag(tag), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()

    private fun focused(tag: String) = compose.onAllNodes(hasTestTag(tag)).fetchSemanticsNodes().any { it.config.getOrElse(SemanticsProperties.Focused) { false } }

    private fun focusCard(id: String) {
        compose.onNode(hasTestTag(RecordingTileKeys.fallback(id))).requestFocus()
        remote.settle()
    }

    /** OK held as a device sends it: a first press, a repeat of it, the release. */
    private fun holdOk() {
        for ((action, repeat) in listOf(KeyEvent.ACTION_DOWN to 0, KeyEvent.ACTION_DOWN to 1, KeyEvent.ACTION_UP to 0)) {
            compose.onRoot().performKeyPress(androidx.compose.ui.input.key.KeyEvent(KeyEvent(0L, HOLD_MS * repeat, action, KeyEvent.KEYCODE_DPAD_CENTER, repeat)))
        }
        remote.settle()
        idle(FRAME)
    }

    private fun library(vararg list: LiveRecording, rules: Boolean = false) = FakeRecordings(
        views = mutableMapOf(LiveRecordingView.LiveRecordingViewLibrary to list.toMutableList()),
        ruleList = if (rules) mutableListOf(recordingRule("r1", seriesKey = "s1")) else mutableListOf(),
    ).apply { list.forEach { singles[it.id] = it } }

    private fun assertControlsOf(tag: String) {
        val inside = androidx.compose.ui.test.hasAnyAncestor(hasTestTag(tag))
        remote.assertEveryControlReachable(inside)
        compose.onAllNodes(hasClickAction() and inside).fetchSemanticsNodes().forEach { node -> assertTrue("unlabelled control", label(node).isNotBlank()) }
    }

    @Test
    fun aFinishedCardOpensItsDetailsWithEveryActionAsAButtonAndBackReadsTheListAgain() {
        val recordings = library(liveRecording(4), liveRecording(5))
        open(recordings)
        focusCard("rec-4")
        remote.ok()
        idle(FRAME)
        assertTrue(exists(RecordingDetailKeys.PAGE))
        // No player here (C7): «Zuordnung korrigieren» first, then «Löschen» and the information.
        assertTrue(remote.focusedLabel(), focused(RecordingDetailKeys.MATCH))
        assertTrue(exists(RecordingDetailKeys.DELETE))
        assertTrue(exists(RecordingDetailKeys.INFO))
        assertControlsOf(RecordingDetailKeys.PAGE)
        compose.onNode(hasTestTag(RecordingDetailKeys.DELETE)).requestFocus()
        remote.settle()
        remote.assertFocusVisible(compose.onNode(hasTestTag(RecordingDetailKeys.DELETE)), compose.onNode(hasTestTag(RecordingDetailKeys.INFO)))
        val reads = recordings.calls.count { it.startsWith("list library") }
        remote.back()
        idle(FRAME)
        assertTrue(exists(RecordingsPageKeys.PAGE))
        assertTrue(recordings.calls.toString(), recordings.calls.count { it.startsWith("list library") } > reads)
        assertTrue(remote.focusedLabel(), focused(RecordingTileKeys.fallback("rec-4")))
    }

    @Test
    fun deletingOnTheDetailsAsksAndBackOnTheListTheNeighbourHasTheFocus() {
        val recordings = library(liveRecording(4), liveRecording(5))
        open(recordings)
        focusCard("rec-4")
        remote.ok()
        idle(FRAME)
        // «Löschen» sits right of «Zuordnung korrigieren» (C7).
        assertTrue(remote.focusedLabel(), focused(RecordingDetailKeys.MATCH))
        remote.right()
        assertTrue(remote.focusedLabel(), focused(RecordingDetailKeys.DELETE))
        remote.ok()
        idle(FRAME)
        remote.assertFocused(s(R.string.common_cancel))
        compose.onNode(hasTestTag(RecordingMenuKeys.CONFIRM)).requestFocus()
        remote.settle()
        remote.ok()
        idle(FRAME)
        assertTrue(recordings.calls.toString(), recordings.calls.contains("delete rec-4"))
        pages.waitFor(s(R.string.liveTv_recordings_done_deleted))
        idle(FRAME)
        assertTrue(exists(RecordingsPageKeys.PAGE))
        assertTrue(!exists(RecordingTileKeys.fallback("rec-4")))
        assertTrue(remote.focusedLabel(), focused(RecordingTileKeys.fallback("rec-5")))
    }

    @Test
    fun theMenuKeyAndOkHeldOpenTheMenuOfACardWithOpenFirst() {
        open(library(liveRecording(4), liveRecording(5)))
        assertTrue(exists(RecordingsPageKeys.HINT))
        focusCard("rec-4")
        remote.press(Key.Menu)
        idle(FRAME)
        assertTrue(focused(RecordingMenuKeys.OPEN))
        remote.back()
        idle(FRAME)
        assertTrue(remote.focusedLabel(), focused(RecordingTileKeys.fallback("rec-4")))
        // Held: the menu opens and the release chooses nothing.
        holdOk()
        assertTrue(!exists(RecordingDetailKeys.PAGE))
        assertTrue(remote.focusedLabel(), focused(RecordingMenuKeys.OPEN))
        // «Zuordnung korrigieren» between them, as in the menu of an episode (N-6 of the code review of 7c).
        remote.down()
        assertTrue(remote.focusedLabel(), focused(RecordingMenuKeys.MATCH))
        remote.down()
        assertTrue(remote.focusedLabel(), focused(RecordingMenuKeys.DELETE))
        remote.up(2)
        // A fresh OK on «Aufnahme öffnen» opens the details.
        remote.ok()
        idle(FRAME)
        assertTrue(exists(RecordingDetailKeys.PAGE))
    }

    @Test
    fun aRuleOpensItsSeriesWhereAnEpisodeHasItsMenuAndItsPage() {
        val recordings = library(liveRecording(7, seriesKey = "s1"), liveRecording(8, seriesKey = "s1"), rules = true)
        open(recordings)
        focusCard("r1")
        remote.ok()
        idle(FRAME)
        assertTrue(exists(RecordingSeriesKeys.PAGE))
        assertTrue(exists(RecordingSeriesKeys.HINT))
        assertTrue(remote.focusedLabel(), focused(RecordingSeriesKeys.episode("rec-7")))
        assertControlsOf(RecordingSeriesKeys.PAGE)
        remote.assertFocusVisible(compose.onNode(hasTestTag(RecordingSeriesKeys.episode("rec-7"))), compose.onNode(hasTestTag(RecordingSeriesKeys.episode("rec-8"))))
        compose.onNode(hasTestTag(RecordingSeriesKeys.episode("rec-7"))).requestFocus()
        remote.settle()
        // The menu of the episode: «Aufnahme öffnen» first, «Zuordnung korrigieren» (C7), «Löschen» for this episode only.
        remote.press(Key.Menu)
        idle(FRAME)
        assertTrue(focused(RecordingSeriesKeys.MENU_OPEN))
        pages.waitFor(s(R.string.liveTv_recordings_episodeMenu_scope))
        remote.down()
        assertTrue(remote.focusedLabel(), focused(RecordingSeriesKeys.MENU_MATCH))
        remote.down()
        assertTrue(remote.focusedLabel(), focused(RecordingSeriesKeys.MENU_DELETE))
        remote.ok()
        idle(FRAME)
        remote.assertFocused(s(R.string.common_cancel))
        compose.onNode(hasTestTag(RecordingMenuKeys.CONFIRM)).requestFocus()
        remote.settle()
        remote.ok()
        idle(FRAME)
        assertTrue(recordings.calls.toString(), recordings.calls.contains("delete rec-7"))
        pages.waitFor(s(R.string.liveTv_recordings_done_deleted))
        idle(FRAME)
        assertTrue(!exists(RecordingSeriesKeys.episode("rec-7")))
        assertTrue(remote.focusedLabel(), focused(RecordingSeriesKeys.episode("rec-8")))
        // OK opens the page of the episode; «Alle Folgen der Serie» returns to the series, no second copy.
        remote.ok()
        idle(FRAME)
        assertTrue(exists(RecordingDetailKeys.PAGE))
        compose.onNode(hasTestTag(RecordingDetailKeys.SERIES)).requestFocus()
        remote.settle()
        remote.ok()
        idle(FRAME)
        assertTrue(exists(RecordingSeriesKeys.PAGE))
        remote.back()
        idle(FRAME)
        assertTrue(exists(RecordingsPageKeys.PAGE))
    }

    @Test
    fun theMenuOfAnEpisodeOpenedByHoldingChoosesNothing() {
        open(library(liveRecording(7, seriesKey = "s1"), rules = true))
        focusCard("r1")
        remote.ok()
        idle(FRAME)
        assertTrue(focused(RecordingSeriesKeys.episode("rec-7")))
        holdOk()
        assertTrue(exists(RecordingSeriesKeys.MENU))
        assertTrue(!exists(RecordingDetailKeys.PAGE))
        assertTrue(remote.focusedLabel(), focused(RecordingSeriesKeys.MENU_OPEN))
    }

    @Test
    fun theMenuOfARuleOpensItsSeries() {
        open(library(liveRecording(7, seriesKey = "s1"), rules = true))
        focusCard("r1")
        remote.press(Key.Menu)
        idle(FRAME)
        assertTrue(focused(RecordingMenuKeys.SERIES_OPEN))
        remote.down()
        assertTrue(remote.focusedLabel(), focused(RecordingMenuKeys.DELETE_RULE))
        remote.up()
        remote.ok()
        idle(FRAME)
        assertTrue(exists(RecordingSeriesKeys.PAGE))
    }

    /** W-3 of the design review of 7c: a rule without episodes is an entry with the start focus and the rule's menu. */
    @Test
    fun aRuleWithoutEpisodesHasItsEntryWithTheStartFocusAndItsMenu() {
        val recordings = FakeRecordings(ruleList = mutableListOf(recordingRule("r1", seriesKey = "s1")))
        open(recordings)
        focusCard("r1")
        remote.ok()
        idle(FRAME)
        assertTrue(exists(RecordingSeriesKeys.PAGE))
        pages.waitFor(s(R.string.liveTv_recordings_series_empty))
        assertTrue(remote.focusedLabel(), focused(RecordingSeriesKeys.RULE))
        assertTrue(exists(RecordingSeriesKeys.HINT))
        assertControlsOf(RecordingSeriesKeys.PAGE)
        // OK opens the menu of the rule (the rule has no page of its own); Back returns to the entry.
        remote.ok()
        idle(FRAME)
        assertTrue(remote.focusedLabel(), focused(RecordingMenuKeys.DELETE_RULE))
        remote.back()
        idle(FRAME)
        assertTrue(remote.focusedLabel(), focused(RecordingSeriesKeys.RULE))
        // The menu key: «Serienregel löschen» asks first, then deletes the rule and leaves the page.
        remote.press(Key.Menu)
        idle(FRAME)
        assertTrue(remote.focusedLabel(), focused(RecordingMenuKeys.DELETE_RULE))
        remote.ok()
        idle(FRAME)
        remote.assertFocused(s(R.string.common_cancel))
        compose.onNode(hasTestTag(RecordingMenuKeys.CONFIRM)).requestFocus()
        remote.settle()
        remote.ok()
        idle(FRAME)
        assertTrue(recordings.calls.toString(), recordings.calls.contains("deleteRule r1"))
        pages.waitFor(s(R.string.liveTv_recordings_done_ruleDeleted))
        idle(FRAME)
        assertTrue(!exists(RecordingSeriesKeys.PAGE))
        assertTrue(exists(RecordingsPageKeys.PAGE))
    }

    /** W-3: without `canEdit` the menu of the rule says what it is and offers no deleting; OK held opens it and chooses nothing. */
    @Test
    fun aRuleWithoutEpisodesThatTheProfileMayNotChangeHasAMenuWithoutDelete() {
        open(FakeRecordings(ruleList = mutableListOf(recordingRule("r1", seriesKey = "s1", canEdit = false))))
        focusCard("r1")
        remote.ok()
        idle(FRAME)
        pages.waitFor(s(R.string.liveTv_recordings_series_empty))
        assertTrue(remote.focusedLabel(), focused(RecordingSeriesKeys.RULE))
        holdOk()
        assertTrue(!exists(RecordingMenuKeys.DELETE_RULE))
        remote.assertFocused(s(R.string.common_close))
    }

    /**
     * H-10 and H-1 of the design review of 7c: the details of a failed recording say why, those of an
     * incomplete one why and how many minutes are missing; the block «Aufnahmeinformationen» a
     * screen reader lands on has the heading as its name.
     */
    @Test
    fun theDetailsOfAFailedAndAnIncompleteRecordingSayWhyAndWhatIsMissing() {
        val failed = liveRecording(7, LiveRecordingState.LiveRecordingStateFailed).copy(reason = LiveRecordingReason.LiveRecordingReasonSourceFailed)
        val incomplete = liveRecording(8, LiveRecordingState.LiveRecordingStateIncomplete).copy(reason = LiveRecordingReason.LiveRecordingReasonGap, missingSeconds = 300)
        open(library(failed, incomplete))
        focusCard("rec-7")
        remote.ok()
        idle(FRAME)
        assertTrue(exists(RecordingDetailKeys.PAGE))
        pages.waitFor(s(R.string.liveTv_recordings_reason_source_failed))
        val info = compose.onNode(hasTestTag(RecordingDetailKeys.INFO)).fetchSemanticsNode()
        assertEquals(s(R.string.liveTv_recordings_detail_info), info.config.getOrElse(SemanticsProperties.ContentDescription) { emptyList() }.joinToString())
        compose.onNode(hasTestTag(RecordingDetailKeys.INFO)).requestFocus()
        remote.settle()
        remote.assertFocused(s(R.string.liveTv_recordings_detail_info))
        remote.back()
        idle(FRAME)
        focusCard("rec-8")
        remote.ok()
        idle(FRAME)
        pages.waitFor(s(R.string.liveTv_recordings_reason_gap))
        val minutes = compose.activity.resources.getQuantityString(R.plurals.liveTv_recordings_detail_missingNote, 5).replace("%1\$d", "5").replace("%1\$s", "5")
        pages.waitFor(minutes)
    }

    /** H-7 of the design review of 7c: the place of the picture of an episode has the ground of a card, also while it shows none. */
    @Test
    fun theLineOfAnEpisodeWithoutAPictureHasTheGroundOfACard() {
        open(library(liveRecording(7, seriesKey = "s1"), liveRecording(8, seriesKey = "s1"), rules = true))
        focusCard("r1")
        remote.ok()
        idle(FRAME)
        assertTrue(focused(RecordingSeriesKeys.episode("rec-7")))
        // The line without the focus: its place of the picture against the free ground of the line itself.
        val line = compose.onNode(hasTestTag(RecordingSeriesKeys.episode("rec-8")))
        val bounds = line.fetchSemanticsNode().boundsInRoot
        val image = line.captureToImage().asAndroidBitmap()
        val scale = compose.density.density
        val y = (bounds.height / 2).toInt()
        val place = image.getPixel(((TvDimens.Menu.ItemPad + TvDimens.xs).value * scale).toInt(), y)
        val free = image.getPixel((TvDimens.xs.value * scale).toInt(), y)
        assertTrue("the place of the picture ${Integer.toHexString(place)} is the free ground ${Integer.toHexString(free)}", place != free)
    }

    /**
     * H-d of the design review of 7c: without a channel logo the box of the rule's line and of the
     * episode lines shows the app's sign «Fernsehen», not an empty dark box.
     */
    @Test
    fun withoutALogoTheBoxesOfTheSeriesShowTheSignOfTv() {
        // No channel any more, so no logo to load.
        open(FakeRecordings(ruleList = mutableListOf(recordingRule("r1", seriesKey = "s1").copy(channelId = null))))
        focusCard("r1")
        remote.ok()
        idle(FRAME)
        pages.waitFor(s(R.string.liveTv_recordings_series_empty))
        assertTrue(compose.onAllNodes(hasTestTag(com.slouchcat.app.tv.livetv.LiveTvProgrammeKeys.LOGO_SIGN) and hasAnyAncestor(hasTestTag(RecordingSeriesKeys.RULE)), useUnmergedTree = true).fetchSemanticsNodes().size == 1)
    }

    @Test
    fun withoutALogoOrPictureTheEpisodeLinesShowTheSignOfTv() {
        open(library(liveRecording(7, seriesKey = "s1").copy(channelId = null), liveRecording(8, seriesKey = "s1").copy(channelId = null), rules = true))
        focusCard("r1")
        remote.ok()
        idle(FRAME)
        for (id in listOf("rec-7", "rec-8")) {
            assertTrue(id, compose.onAllNodes(hasTestTag(com.slouchcat.app.tv.livetv.LiveTvProgrammeKeys.LOGO_SIGN) and hasAnyAncestor(hasTestTag(RecordingSeriesKeys.episode(id))), useUnmergedTree = true).fetchSemanticsNodes().size == 1)
        }
    }

    /** N-6 of the code review of 7c: the menu of a finished card offers «Zuordnung korrigieren» as the menu of an episode does, only with `canEdit`. */
    @Test
    fun theMenuOfAFinishedCardCorrectsTheMatchOnlyWithTheRight() {
        open(library(liveRecording(7), liveRecording(8, canEdit = false)))
        focusCard("rec-7")
        remote.press(Key.Menu)
        idle(FRAME)
        assertTrue(exists(RecordingMenuKeys.MATCH))
        compose.onNode(hasTestTag(RecordingMenuKeys.MATCH)).requestFocus()
        remote.settle()
        remote.assertFocused(s(R.string.liveTv_recordings_match_button))
        remote.ok()
        idle(FRAME)
        assertTrue(exists(RecordingMatchKeys.PAGE))
        remote.back()
        idle(FRAME)
        focusCard("rec-8")
        remote.press(Key.Menu)
        idle(FRAME)
        assertTrue(!exists(RecordingMenuKeys.MATCH))
    }

    @Test
    fun aRecordingThatIsNotThereSaysSoWithAWayBack() {
        val recordings = library(liveRecording(4))
        recordings.singles.clear()
        open(recordings)
        focusCard("rec-4")
        remote.ok()
        idle(FRAME)
        pages.waitFor(s(R.string.liveTv_recordings_detail_notFound))
        assertTrue(focused(RecordingDetailKeys.BACK))
        remote.ok()
        idle(FRAME)
        assertTrue(exists(RecordingsPageKeys.PAGE))
    }

    @Test
    fun withoutTheRightToChangeTheDetailsSaySoAndTheFocusIsOnTheInformation() {
        open(library(liveRecording(4, canEdit = false)))
        focusCard("rec-4")
        remote.ok()
        idle(FRAME)
        assertTrue(exists(RecordingDetailKeys.NOT_YOURS))
        assertTrue(!exists(RecordingDetailKeys.DELETE))
        assertTrue(remote.focusedLabel(), focused(RecordingDetailKeys.INFO))
    }

    @Test
    fun aRunningOneEndsAfterTheQuestionAPlannedOneIsRemovedWithout() {
        val running = liveRecording(1, LiveRecordingState.LiveRecordingStateRecording)
        val planned = liveRecording(2, LiveRecordingState.LiveRecordingStatePlanned)
        val recordings = FakeRecordings(
            views = mutableMapOf(
                LiveRecordingView.LiveRecordingViewRunning to mutableListOf(running),
                LiveRecordingView.LiveRecordingViewUpcoming to mutableListOf(planned),
            ),
        ).apply {
            singles[running.id] = running
            singles[planned.id] = planned
        }
        open(recordings)
        // OK on a running card opens its menu; «Aufnahme öffnen» leads to the details.
        focusCard("rec-1")
        remote.ok()
        idle(FRAME)
        assertTrue(focused(RecordingMenuKeys.OPEN))
        remote.ok()
        idle(FRAME)
        assertTrue(focused(RecordingDetailKeys.STOP))
        remote.ok()
        idle(FRAME)
        remote.assertFocused(s(R.string.common_cancel))
        compose.onNode(hasTestTag(RecordingMenuKeys.CONFIRM)).requestFocus()
        remote.settle()
        remote.ok()
        idle(FRAME)
        assertTrue(recordings.calls.toString(), recordings.calls.contains("stop rec-1"))
        pages.waitFor(s(R.string.liveTv_recordings_done_stopped))
        remote.back()
        idle(FRAME)
        focusCard("rec-2")
        remote.ok()
        idle(FRAME)
        remote.ok()
        idle(FRAME)
        assertTrue(focused(RecordingDetailKeys.REMOVE))
        remote.ok()
        idle(FRAME)
        assertTrue(recordings.calls.toString(), recordings.calls.contains("stop rec-2"))
        assertEquals(1, recordings.calls.count { it == "stop rec-2" })
    }

    /** H-4 of the review of C4 to C6: the button goes with the state; the focus stays on the page, on its first button. */
    @Test
    fun afterEndingOrRemovingTheFocusStaysOnThePage() {
        val running = liveRecording(1, LiveRecordingState.LiveRecordingStateRecording)
        val planned = liveRecording(2, LiveRecordingState.LiveRecordingStatePlanned)
        val recordings = FakeRecordings(
            views = mutableMapOf(
                LiveRecordingView.LiveRecordingViewRunning to mutableListOf(running),
                LiveRecordingView.LiveRecordingViewUpcoming to mutableListOf(planned),
            ),
        ).apply {
            singles[running.id] = running
            singles[planned.id] = planned
        }
        open(recordings)
        focusCard("rec-1")
        remote.ok()
        idle(FRAME)
        remote.ok()
        idle(FRAME)
        assertTrue(focused(RecordingDetailKeys.STOP))
        remote.ok()
        idle(FRAME)
        compose.onNode(hasTestTag(RecordingMenuKeys.CONFIRM)).requestFocus()
        remote.settle()
        // The server ends it: the next reading says «completed».
        recordings.singles[running.id] = running.copy(state = LiveRecordingState.LiveRecordingStateCompleted)
        remote.ok()
        idle(FRAME)
        pages.waitFor(s(R.string.liveTv_recordings_done_stopped))
        assertTrue(!exists(RecordingDetailKeys.STOP))
        assertTrue(remote.focusedLabel(), focused(RecordingDetailKeys.MATCH))
        remote.back()
        idle(FRAME)
        focusCard("rec-2")
        remote.ok()
        idle(FRAME)
        remote.ok()
        idle(FRAME)
        assertTrue(focused(RecordingDetailKeys.REMOVE))
        recordings.singles[planned.id] = planned.copy(state = LiveRecordingState.LiveRecordingStateCancelled)
        remote.ok()
        idle(FRAME)
        assertTrue(!exists(RecordingDetailKeys.REMOVE))
        // A cancelled one is ended: its first button is the correction.
        assertTrue(remote.focusedLabel(), focused(RecordingDetailKeys.MATCH))
    }

    /** H-5 of the review of C4 to C6: the question of a list's menu says for an episode that the others stay (E-M6). */
    @Test
    fun theDeleteQuestionOfAnEpisodeSaysTheOtherEpisodesStay() {
        remote.show { DeleteQuestion(liveRecording(7, seriesKey = "s1"), onConfirm = {}, onDismiss = {}) }
        pages.waitFor(s(R.string.liveTv_recordings_delete_episodeNote))
        remote.assertFocused(s(R.string.common_cancel))
    }

    /** The second width (rule 8): the details and the series reach every control at 1280 × 720 dp. */
    @Test
    @Config(qualifiers = WIDE_TV)
    fun atTheSecondWidthEveryControlOfDetailsAndSeriesIsReachable() {
        open(library(liveRecording(7, seriesKey = "s1"), liveRecording(8, seriesKey = "s1"), rules = true))
        focusCard("r1")
        remote.ok()
        idle(FRAME)
        assertControlsOf(RecordingSeriesKeys.PAGE)
        remote.ok()
        idle(FRAME)
        assertTrue(exists(RecordingDetailKeys.PAGE))
        assertControlsOf(RecordingDetailKeys.PAGE)
    }

    private companion object {
        const val FRAME = 100L
        const val HOLD_MS = 1_000L

        /** The second width (rule 8): a TV that reports 1280 × 720 dp. */
        const val WIDE_TV = "w1280dp-h720dp-land-television-xhdpi"
    }
}
