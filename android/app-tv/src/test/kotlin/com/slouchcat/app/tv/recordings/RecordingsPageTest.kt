package com.slouchcat.app.tv.recordings

import androidx.activity.ComponentActivity
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.requestFocus
import com.slouchcat.app.tv.audio.AudioFeature
import com.slouchcat.app.tv.livetv.LastLiveChannel
import com.slouchcat.app.tv.livetv.LiveChannels
import com.slouchcat.app.tv.livetv.LiveTvFeature
import com.slouchcat.app.tv.player.PlayerFeature
import com.slouchcat.app.tv.shell.ShellTags
import com.slouchcat.app.tv.testing.FakeAuth
import com.slouchcat.app.tv.testing.Pages
import com.slouchcat.app.tv.testing.TV
import com.slouchcat.app.tv.testing.TestAudio
import com.slouchcat.app.tv.testing.label
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannelList
import com.slouchcat.core.api.generated.models.LiveRecordingFolderState
import com.slouchcat.core.api.generated.models.LiveRecordingLevel
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRecordingView
import com.slouchcat.core.browse.testing.FakeHome
import com.slouchcat.core.browse.testing.FakeRadio
import com.slouchcat.core.browse.testing.FakeRecordings
import com.slouchcat.core.browse.testing.liveRecording
import com.slouchcat.core.browse.testing.recordingRule
import com.slouchcat.core.browse.testing.recordingStorage
import com.slouchcat.core.browse.testing.sessionInfo
import com.slouchcat.core.player.testing.FakeLiveTvPlayer
import com.slouchcat.core.strings.R
import java.util.concurrent.TimeUnit
import kotlin.coroutines.EmptyCoroutineContext
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper

/**
 * The page «Aufnahmen» of the TV (concept 32, package 7 step C2; E-M15; rule 8): the rail entry
 * after «Fernsehen» only with recordings, asked once per epoch (L-2); the rows «Läuft gerade»,
 * «Geplant», «Serienregeln», «Fertig» with its chips; the states empty, error with «Erneut
 * versuchen», a row that did not load, quota reached, folder unavailable; a deleted card hands the
 * focus on; every control reachable, named, the focus visible, Back leaves.
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = TV)
class RecordingsPageTest {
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

    private fun show(recordings: FakeRecordings, liveTv: Boolean = true) {
        val auth = FakeAuth().apply { info = ApiResult.Ok(sessionInfo().copy(liveTv = liveTv)) }
        val features = com.slouchcat.app.tv.shell.features.filterNot { it is AudioFeature || it is LiveTvFeature || it is PlayerFeature } + audio.feature + live
        pages.show({ it.copy(home = FakeHome(), radio = FakeRadio(), recordings = recordings) }, features = features, auth = auth)
        pages.waitFor(s(R.string.app_radio_title))
        idle(FRAME)
    }

    private fun open(recordings: FakeRecordings) {
        show(recordings)
        pages.openRail(s(R.string.nav_liveTvRecordings))
        idle(FRAME)
        compose.onNode(hasTestTag(RecordingsPageKeys.PAGE)).assertExists()
    }

    private fun idle(ms: Long) {
        compose.mainClock.advanceTimeBy(ms)
        ShadowLooper.idleMainLooper(ms, TimeUnit.MILLISECONDS)
        remote.settle()
    }

    private fun entry(key: String) = compose.onAllNodes(hasTestTag(ShellTags.entry(key))).fetchSemanticsNodes()

    private fun exists(tag: String) = compose.onAllNodes(hasTestTag(tag), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()

    /** The place of the card [key] in the lazy row [rowKey], also when it lies outside the window; -1 when the row does not have it. */
    private fun indexInRow(rowKey: String, key: String): Int = compose.onAllNodes(hasAnyAncestor(hasTestTag(RecordingsPageKeys.row(rowKey))), useUnmergedTree = true)
        .fetchSemanticsNodes().firstNotNullOf { it.config.getOrNull(SemanticsProperties.IndexForKey) }(key)

    private fun focused(tag: String) = compose.onNode(hasTestTag(tag)).fetchSemanticsNode().config.getOrElse(SemanticsProperties.Focused) { false }

    private fun full() = FakeRecordings(
        views = mutableMapOf(
            LiveRecordingView.LiveRecordingViewRunning to mutableListOf(liveRecording(1, LiveRecordingState.LiveRecordingStateRecording)),
            LiveRecordingView.LiveRecordingViewUpcoming to mutableListOf(liveRecording(2, LiveRecordingState.LiveRecordingStatePlanned), liveRecording(3, LiveRecordingState.LiveRecordingStateWaiting)),
            LiveRecordingView.LiveRecordingViewLibrary to mutableListOf(liveRecording(4), liveRecording(5), liveRecording(6)),
        ),
        ruleList = mutableListOf(recordingRule("r1", seriesKey = "s1")),
    )

    @Test
    fun theEntryFollowsFernsehenOnlyWithRecordingsAndAsksOncePerEpoch() {
        val recordings = full()
        show(recordings)
        val tv = entry(LiveTvFeature.LIVE_TV).single().boundsInRoot.top
        val rec = entry(LiveTvFeature.RECORDINGS).single().boundsInRoot.top
        val radio = entry(AudioFeature.RADIO).single().boundsInRoot.top
        assertTrue("TV $tv, recordings $rec, radio $radio", tv < rec && rec < radio)
        assertEquals(1, recordings.calls.count { it == "storage" })
    }

    @Test
    fun withoutAFolderOrTheRightThereIsNoEntry() {
        show(FakeRecordings(storageAnswer = ApiResult.Ok(recordingStorage(LiveRecordingFolderState.LiveRecordingFolderStateUnset))))
        assertTrue(entry(LiveTvFeature.LIVE_TV).isNotEmpty())
        assertTrue(entry(LiveTvFeature.RECORDINGS).isEmpty())
    }

    @Test
    fun withoutTheRightToRecordThereIsNoEntry() {
        show(FakeRecordings(storageAnswer = ApiResult.NotFound))
        assertTrue(entry(LiveTvFeature.RECORDINGS).isEmpty())
    }

    @Test
    fun withoutTvThereIsNoEntryAndNoQuestion() {
        val recordings = full()
        show(recordings, liveTv = false)
        assertTrue(entry(LiveTvFeature.RECORDINGS).isEmpty())
        assertTrue(recordings.calls.none { it == "storage" })
    }

    @Test
    fun theRowsStartAtTheFirstCardAndEveryControlIsReachable() {
        open(full())
        listOf(RecordingsPageKeys.RUNNING, RecordingsPageKeys.UPCOMING, RecordingsPageKeys.RULES, RecordingsPageKeys.LIBRARY).forEach {
            assertTrue(it, exists(RecordingsPageKeys.row(it)))
        }
        // The fallback card of a recording without poster; the waiting one before the planned one.
        assertTrue(focused(RecordingTileKeys.fallback("rec-1")))
        val waiting = compose.onNode(hasTestTag(RecordingTileKeys.fallback("rec-3"))).fetchSemanticsNode().boundsInRoot.left
        val planned = compose.onNode(hasTestTag(RecordingTileKeys.fallback("rec-2"))).fetchSemanticsNode().boundsInRoot.left
        assertTrue("waiting $waiting before planned $planned", waiting < planned)
        // W-7 of the design review of 7c: «Programmführer» in the head is one of the controls.
        assertTrue(exists(RecordingsPageKeys.GUIDE))
        remote.assertEveryControlReachable(pages.page)
        compose.onAllNodes(hasClickAction() and pages.page).fetchSemanticsNodes().forEach { node -> assertTrue("unlabelled control", label(node).isNotBlank()) }
        remote.assertFocusVisible(compose.onNode(hasTestTag(RecordingTileKeys.fallback("rec-4"))), compose.onNode(hasTestTag(RecordingTileKeys.fallback("rec-5"))))
        remote.back()
        idle(FRAME)
        assertTrue(!exists(RecordingsPageKeys.PAGE))
    }

    @Test
    fun theChipsChooseTheKindOfFinishedRecordings() {
        val recordings = full()
        open(recordings)
        compose.onNode(hasTestTag(RecordingsPageKeys.filter(com.slouchcat.core.media.data.RecordingFilter.Movies))).requestFocus()
        remote.settle()
        remote.ok()
        idle(FRAME)
        assertTrue(recordings.calls.toString(), recordings.calls.any { it.startsWith("list library") && "m=movie" in it })
        // Nothing of that kind: the sentence of the filter, the chip keeps the focus.
        pages.waitFor(s(R.string.liveTv_recordings_emptyFilter))
        assertTrue(focused(RecordingsPageKeys.filter(com.slouchcat.core.media.data.RecordingFilter.Movies)))
    }

    /**
     * K-4 and H-f of the design review of 7c: a page without any recording starts on the way to the
     * guide below its sentence; the hint of the menus and the chips fall away (nothing has a menu,
     * nothing to filter).
     */
    @Test
    fun anEmptyPageSaysSoAndTheFocusIsOnTheWayToTheGuide() {
        open(FakeRecordings())
        pages.waitFor(s(R.string.liveTv_recordings_empty_library_title))
        assertTrue(!exists(RecordingsPageKeys.row(RecordingsPageKeys.RUNNING)))
        // W-7: the way to the guide in the head and below the sentence.
        assertTrue(exists(RecordingsPageKeys.GUIDE))
        assertTrue(exists(RecordingsPageKeys.EMPTY_GUIDE))
        assertTrue(remote.focusedLabel(), focused(RecordingsPageKeys.EMPTY_GUIDE))
        assertTrue(!exists(RecordingsPageKeys.HINT))
        for (filter in com.slouchcat.core.media.data.RecordingFilter.entries) assertTrue(!exists(RecordingsPageKeys.filter(filter)))
        remote.assertEveryControlReachable(pages.page)
    }

    /** L-4 of the review of the correction round: the way to the guide waits until «Läuft» is read too; with a recording there it never comes. */
    @Test
    fun theWayToTheGuideWaitsForEveryRow() {
        val recordings = FakeRecordings()
        recordings.listQueue.addLast(Triple(LiveRecordingView.LiveRecordingViewRunning, SLOW_MS, ApiResult.Ok(com.slouchcat.core.api.generated.models.LiveRecordingList(listOf(liveRecording(1, LiveRecordingState.LiveRecordingStateRecording)), 1))))
        open(recordings)
        pages.waitFor(s(R.string.liveTv_recordings_empty_library_title))
        assertTrue(!exists(RecordingsPageKeys.EMPTY_GUIDE))
        idle(SLOW_MS)
        idle(FRAME)
        assertTrue(exists(RecordingsPageKeys.row(RecordingsPageKeys.RUNNING)))
        assertTrue(!exists(RecordingsPageKeys.EMPTY_GUIDE))
        // A recording: the hint of the menus and the chips are there, the focus on its card.
        assertTrue(exists(RecordingsPageKeys.HINT))
        assertTrue(exists(RecordingsPageKeys.filter(com.slouchcat.core.media.data.RecordingFilter.All)))
        assertTrue(remote.focusedLabel(), focused(RecordingTileKeys.fallback("rec-1")))
    }

    /** N-4 of the closing review of 7c: while every row loads there is no chip yet; the guide in the head holds the focus, then the start of the read page takes it. */
    @Test
    fun whileEveryRowLoadsTheFocusIsOnTheGuideInTheHead() {
        val recordings = FakeRecordings()
        for (view in listOf(LiveRecordingView.LiveRecordingViewRunning, LiveRecordingView.LiveRecordingViewUpcoming, LiveRecordingView.LiveRecordingViewLibrary)) {
            recordings.listQueue.addLast(Triple(view, SLOW_MS, ApiResult.Ok(com.slouchcat.core.api.generated.models.LiveRecordingList(emptyList(), 0))))
        }
        open(recordings)
        assertTrue(!exists(RecordingsPageKeys.filter(com.slouchcat.core.media.data.RecordingFilter.All)))
        assertTrue(remote.focusedLabel(), focused(RecordingsPageKeys.GUIDE))
        idle(SLOW_MS)
        idle(FRAME)
        pages.waitFor(s(R.string.liveTv_recordings_empty_library_title))
        assertTrue(remote.focusedLabel(), focused(RecordingsPageKeys.EMPTY_GUIDE))
    }

    /** N-1 of the closing review of 7c: only «Fertig» did not load (no rules): the focus is on its «Erneut versuchen». */
    @Test
    fun onlyTheFinishedRowFailedFocusesItsRetry() {
        val recordings = FakeRecordings()
        recordings.failingViews += LiveRecordingView.LiveRecordingViewLibrary
        open(recordings)
        pages.waitFor(s(R.string.liveTv_recordings_area_failed, s(R.string.liveTv_recordings_tabs_library)))
        idle(FRAME)
        assertTrue(remote.focusedLabel(), focused(RecordingsPageKeys.retry(RecordingsPageKeys.LIBRARY)))
    }

    /** N-1 of the closing review of 7c: only the rules did not load: the focus is on their «Erneut versuchen». */
    @Test
    fun onlyTheRulesFailedFocusesTheirRetry() {
        val recordings = FakeRecordings().apply { failures["rules"] = ApiResult.Offline }
        open(recordings)
        pages.waitFor(s(R.string.liveTv_recordings_area_failed, s(R.string.liveTv_recordings_tabs_rules)))
        idle(FRAME)
        assertTrue(remote.focusedLabel(), focused(RecordingsPageKeys.retry(RecordingsPageKeys.RULES)))
    }

    @Test
    fun aFailedPageOffersRetryWithTheFocus() {
        val recordings = full()
        // The rail asks first and is told yes; the page is not answered.
        recordings.storageQueue += 0L to ApiResult.Ok(recordingStorage())
        recordings.storageQueue += 0L to ApiResult.Offline
        open(recordings)
        pages.waitFor(s(R.string.tv_liveTv_recordingsFailed))
        assertTrue(focused(RecordingsPageKeys.RETRY))
        remote.assertEveryControlReachable(pages.page)
        remote.ok()
        idle(FRAME)
        assertTrue(exists(RecordingsPageKeys.row(RecordingsPageKeys.RUNNING)))
        assertTrue(remote.focusedLabel(), focused(RecordingsPageKeys.filter(com.slouchcat.core.media.data.RecordingFilter.All)))
    }

    @Test
    fun aRowThatDidNotLoadSaysSoWithRetry() {
        val recordings = full()
        recordings.failingViews += LiveRecordingView.LiveRecordingViewRunning
        open(recordings)
        pages.waitFor(s(R.string.liveTv_recordings_area_failed, s(R.string.liveTv_recordings_tabs_running)))
        assertTrue(exists(RecordingsPageKeys.retry(RecordingsPageKeys.RUNNING)))
        recordings.failingViews.clear()
        compose.onNode(hasTestTag(RecordingsPageKeys.retry(RecordingsPageKeys.RUNNING))).requestFocus()
        remote.settle()
        remote.ok()
        idle(FRAME)
        assertTrue(exists(RecordingsPageKeys.row(RecordingsPageKeys.RUNNING)))
    }

    @Test
    fun theQuotaAndAnUnavailableFolderAreSaid() {
        val recordings = full().apply { storageAnswer = ApiResult.Ok(recordingStorage().copy(level = LiveRecordingLevel.LiveRecordingLevelReached)) }
        open(recordings)
        pages.waitFor(s(R.string.liveTv_recordings_storage_reached))
        remote.back()
        idle(FRAME)
        recordings.storageAnswer = ApiResult.Ok(recordingStorage(LiveRecordingFolderState.LiveRecordingFolderStateUnavailable))
        pages.openRail(s(R.string.nav_liveTvRecordings))
        idle(FRAME)
        pages.waitFor(s(R.string.liveTv_recordings_storage_unavailable_title))
    }

    @Test
    fun aDeletedCardHandsTheFocusToItsNeighbour() {
        val recordings = full()
        open(recordings)
        compose.onNode(hasTestTag(RecordingTileKeys.fallback("rec-4"))).requestFocus()
        remote.settle()
        remote.right()
        assertTrue(remote.focusedLabel(), focused(RecordingTileKeys.fallback("rec-5")))
        // OK opens the details of a finished one (step C4); its menu comes with the menu key, «Aufnahme öffnen» first.
        remote.press(androidx.compose.ui.input.key.Key.Menu)
        idle(FRAME)
        remote.assertFocused(s(R.string.liveTv_recordings_choice_open))
        // «Zuordnung korrigieren» comes before «Löschen» (N-6 of the code review of 7c).
        remote.down()
        remote.assertFocused(s(R.string.liveTv_recordings_match_button))
        remote.down()
        remote.assertFocused(s(R.string.liveTv_recordings_delete_button))
        remote.ok()
        idle(FRAME)
        // The question: «Abbrechen» first; the confirmation deletes.
        remote.assertFocused(s(R.string.common_cancel))
        compose.onNode(hasTestTag(RecordingMenuKeys.CONFIRM)).requestFocus()
        remote.settle()
        remote.ok()
        idle(FRAME)
        assertTrue(recordings.calls.toString(), recordings.calls.contains("delete rec-5"))
        pages.waitFor(s(R.string.liveTv_recordings_done_deleted))
        assertTrue(!exists(RecordingTileKeys.fallback("rec-5")))
        assertTrue(remote.focusedLabel(), focused(RecordingTileKeys.fallback("rec-6")))
    }

    /** H-9 of the review of 7c: «Erneut versuchen» of a row reads only that list again, and the focus goes to its first card. */
    @Test
    fun theRetryOfARowReadsOnlyThatListAndFocusesItsFirstCard() {
        val recordings = full()
        recordings.failingViews += LiveRecordingView.LiveRecordingViewRunning
        open(recordings)
        pages.waitFor(s(R.string.liveTv_recordings_area_failed, s(R.string.liveTv_recordings_tabs_running)))
        recordings.failingViews.clear()
        compose.onNode(hasTestTag(RecordingsPageKeys.retry(RecordingsPageKeys.RUNNING))).requestFocus()
        remote.settle()
        recordings.calls.clear()
        remote.ok()
        idle(FRAME)
        assertEquals(listOf("list running"), recordings.calls.map { it.substringBefore(" c=") })
        assertTrue(remote.focusedLabel(), focused(RecordingTileKeys.fallback("rec-1")))
    }

    /** H-14: the end of a row coming into view loads the next page of its list. */
    @Test
    fun theEndOfARowLoadsItsNextPage() {
        val recordings = FakeRecordings(
            views = mutableMapOf(LiveRecordingView.LiveRecordingViewLibrary to (1..12).map { liveRecording(it) }.toMutableList()),
            pageSize = 6,
        )
        open(recordings)
        pages.waitFor(s(R.string.liveTv_recordings_tabs_library))
        assertEquals(-1, indexInRow(RecordingsPageKeys.LIBRARY, "rec-7"))
        val focusCard = { id: Int -> compose.onNode(hasTestTag(RecordingTileKeys.fallback("rec-$id"))).requestFocus(); remote.settle() }
        focusCard(1)
        repeat(5) { remote.right() }
        idle(FRAME)
        assertEquals(2, recordings.calls.count { it.startsWith("list library") })
        assertEquals(6, indexInRow(RecordingsPageKeys.LIBRARY, "rec-7"))
        remote.right()
        assertTrue(remote.focusedLabel(), focused(RecordingTileKeys.fallback("rec-7")))
    }

    /** H-14: the second width (rule 8). */
    @Test
    @Config(qualifiers = WIDE_TV)
    fun theSecondWidth() {
        open(full())
        assertTrue(focused(RecordingTileKeys.fallback("rec-1")))
        remote.assertEveryControlReachable(pages.page)
        remote.assertFocusVisible(compose.onNode(hasTestTag(RecordingTileKeys.fallback("rec-4"))), compose.onNode(hasTestTag(RecordingTileKeys.fallback("rec-5"))))
    }

    /** H-12 of the review of 7c: the announcement of a card is joined in the list format of the language, not with a fixed comma. */
    @Test
    @Config(qualifiers = "ja-$TV")
    fun theAnnouncementOfACardFollowsTheLanguage() {
        open(full())
        val said = compose.onNode(hasTestTag(RecordingTileKeys.fallback("rec-4"))).fetchSemanticsNode().let(::label)
        assertTrue(said, "、" in said)
        assertTrue(said, ", " !in said)
    }

    private companion object {
        const val FRAME = 100L

        /** A list that answers late. */
        const val SLOW_MS = 2_000L

        /** The second width (rule 8): a TV that reports 1280 × 720 dp. */
        const val WIDE_TV = "w1280dp-h720dp-land-television-xhdpi"
    }
}
