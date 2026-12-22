package com.slouchcat.app.tv.livetv

import androidx.activity.ComponentActivity
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.requestFocus
import com.slouchcat.app.tv.audio.AudioFeature
import com.slouchcat.app.tv.player.PlayerFeature
import com.slouchcat.app.tv.recordings.RecordingMenuKeys
import com.slouchcat.app.tv.recordings.RecordingsPageKeys
import com.slouchcat.app.tv.testing.FakeAuth
import com.slouchcat.app.tv.testing.Pages
import com.slouchcat.app.tv.testing.TV
import com.slouchcat.app.tv.testing.TestAudio
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveChannelList
import com.slouchcat.core.api.generated.models.LiveGuide
import com.slouchcat.core.api.generated.models.LiveGuideChannel
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveRecordingMark
import com.slouchcat.core.api.generated.models.LiveRecordingRuleMark
import com.slouchcat.core.browse.testing.FakeHome
import com.slouchcat.core.browse.testing.FakeRadio
import com.slouchcat.core.browse.testing.FakeRecordings
import com.slouchcat.core.browse.testing.recordingRule
import com.slouchcat.core.browse.testing.sessionInfo
import com.slouchcat.core.player.LiveGuideSource
import com.slouchcat.core.player.testing.FakeLiveTvPlayer
import com.slouchcat.core.strings.R
import java.time.Instant
import java.time.ZoneId
import java.time.ZoneOffset
import java.util.concurrent.TimeUnit
import kotlin.coroutines.EmptyCoroutineContext
import kotlinx.coroutines.CompletableDeferred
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
 * The programme guide with recordings (concept 32, package 7 step C3; 14.4, E-M19; rule 8): OK
 * opens the choice with «Schauen» first, the focus returns to the cell after it; «Aufnahmen» on top
 * with Up from the first row; the key Record opens «Aufnehmen» or says why not; the marks with edge,
 * shape and word only where all words fit (a 30-minute episode with two marks shows the shapes, its
 * announcement the words), the legend says its three words; a planned episode is called off without
 * a question. The guide without recordings keeps its own test ([LiveTvGuideScreenTest]).
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = TV)
class LiveTvGuideRecordingsTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val pages = Pages(compose)
    private val remote = pages.remote
    private val audio = TestAudio()
    private val player = FakeLiveTvPlayer()
    private var now = Instant.parse("2026-12-11T19:47:00Z")

    /** The clock from the first order on, where it goes on while the server answers. */
    private var afterFirstOrder: Instant? = null

    /** How often the list of channels and the guide were asked. */
    private var lists = 0
    private var guides = 0

    /** The guide does not answer (any more). */
    private var refused = false

    /** Holds the guide's answer back. */
    private var gate: CompletableDeferred<Unit>? = null

    private fun at(text: String) = Instant.parse(text).atOffset(ZoneOffset.UTC)

    private fun channel(id: Long, name: String, number: Int) =
        LiveChannel(id = id, name = name, number = number, scarce = false, favorite = false, groupIds = emptyList())

    private val channels = listOf(channel(3, "Das Erste", 1), channel(5, "ZDF", 2))

    private val programmes: MutableMap<Long, List<LiveProgramme>> = mutableMapOf(
        3L to listOf(
            LiveProgramme(at("2026-12-11T19:30:00Z"), at("2026-12-11T20:00:00Z"), "Tagesschau"),
            // 90 minutes with one mark: the word fits.
            LiveProgramme(at("2026-12-11T20:00:00Z"), at("2026-12-11T21:30:00Z"), "Krimi", recording = LiveRecordingMark("rec-k", LiveRecordingMark.State.LiveRecordingMarkStatePlanned, canEdit = true)),
        ),
        5L to listOf(
            LiveProgramme(at("2026-12-11T19:30:00Z"), at("2026-12-11T20:00:00Z"), "heute"),
            // 30 minutes with two marks: only the shapes, the words in the announcement.
            LiveProgramme(
                at("2026-12-11T20:00:00Z"),
                at("2026-12-11T20:30:00Z"),
                "Serie",
                recording = LiveRecordingMark("rec-s", LiveRecordingMark.State.LiveRecordingMarkStatePlanned, canEdit = true),
                seriesRule = LiveRecordingRuleMark("r1", canEdit = true),
            ),
        ),
    )

    private val live = LiveTvFeature(
        player = { _, _ -> player },
        channels = { LiveChannels { lists++; ApiResult.Ok(LiveChannelList(channels, emptyList())) } },
        codecs = { _, _ -> null },
        last = { LastLiveChannel.None },
        background = EmptyCoroutineContext,
        guide = { LiveGuideSource { _, _ -> guides++; gate?.await(); if (refused) ApiResult.Offline else ApiResult.Ok(LiveGuide(channels.map { LiveGuideChannel(it.id, programmes[it.id].orEmpty()) })) } },
        wallClock = { afterFirstOrder?.takeIf { orders().isNotEmpty() } ?: now },
        zone = { ZoneId.of("Europe/Zurich") },
    )

    private val recordings = FakeRecordings(ruleList = mutableListOf(recordingRule("r1", seriesKey = "s1")))

    /** What was ordered, in its order. */
    private fun orders() = recordings.calls.filter { it.startsWith("create") }

    /** The server's answer to a programme that has begun (or is gone) by its own clock. */
    private fun refuseTheProgramme() {
        recordings.nextFailures["create"] = ApiResult.Failed(409, "programme_changed")
    }

    private fun s(id: Int, vararg args: Any) = pages.s(id, *args)

    private fun idle(ms: Long) {
        compose.mainClock.advanceTimeBy(ms)
        ShadowLooper.idleMainLooper(ms, TimeUnit.MILLISECONDS)
        remote.settle()
    }

    private fun exists(tag: String) = compose.onAllNodes(hasTestTag(tag), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()

    private fun focused(tag: String) = compose.onAllNodes(hasTestTag(tag)).fetchSemanticsNodes().singleOrNull()?.config?.getOrElse(SemanticsProperties.Focused) { false } == true

    private fun gridFocused() = compose.onNode(hasTestTag(LiveTvGuideKeys.GRID)).fetchSemanticsNode().config.getOrElse(SemanticsProperties.Focused) { false }

    /** The page «Fernsehen», then the picture (OK on the first line), then the guide over it. */
    private fun openGuide() {
        val auth = FakeAuth().apply { info = ApiResult.Ok(sessionInfo().copy(liveTv = true)) }
        val features = com.slouchcat.app.tv.shell.features.filterNot { it is AudioFeature || it is LiveTvFeature || it is PlayerFeature } + audio.feature + live
        pages.show({ it.copy(home = FakeHome(), radio = FakeRadio(), recordings = recordings) }, features = features, auth = auth)
        pages.waitFor(s(R.string.nav_liveTv))
        pages.openRail(s(R.string.nav_liveTv))
        idle(FRAME)
        remote.ok()
        idle(FRAME)
        player.picture()
        idle(FRAME)
        remote.press(Key.Guide)
        idle(FRAME)
        compose.waitUntil(5_000) {
            ShadowLooper.idleMainLooper()
            compose.onAllNodes(hasTestTag(LiveTvGuideKeys.GRID)).fetchSemanticsNodes().isNotEmpty()
        }
        idle(FRAME)
        assertTrue(gridFocused())
    }

    @Test
    fun okOpensTheChoiceWithWatchFirstAndTheFocusReturnsToTheCell() {
        openGuide()
        remote.right()
        remote.assertFocused("Krimi")
        remote.ok()
        idle(FRAME)
        assertTrue(exists(GuideChoiceKeys.MENU))
        remote.assertFocused(s(R.string.liveTv_recordings_choice_watch))
        // A planned recording the profile may change: «Aufnahme absagen», no «Aufnehmen».
        assertTrue(exists(GuideChoiceKeys.CANCEL))
        assertTrue(!exists(GuideChoiceKeys.RECORD))
        remote.assertEveryControlReachable(hasAnyAncestor(hasTestTag(GuideChoiceKeys.MENU)))
        remote.back()
        idle(FRAME)
        assertTrue(!exists(GuideChoiceKeys.MENU))
        assertTrue(gridFocused())
        remote.assertFocused("Krimi")
        // «Schauen» watches the channel of the cell.
        remote.down()
        remote.ok()
        idle(FRAME)
        remote.ok()
        idle(FRAME)
        assertTrue(!exists(LiveTvGuideKeys.GUIDE))
        assertTrue(player.opens.last().contains("/live/channels/5/"))
    }

    /** Step C4: «Aufnahme öffnen» after «Schauen» opens the details; the guide is closed behind them. */
    @Test
    fun theChoiceOfAMarkOpensTheRecording() {
        recordings.singles["rec-k"] = com.slouchcat.core.browse.testing.liveRecording(1, com.slouchcat.core.api.generated.models.LiveRecordingState.LiveRecordingStatePlanned).copy(id = "rec-k")
        openGuide()
        remote.right()
        remote.assertFocused("Krimi")
        remote.ok()
        idle(FRAME)
        remote.down()
        remote.assertFocused(s(R.string.liveTv_recordings_choice_open))
        remote.ok()
        idle(FRAME)
        assertTrue(exists(com.slouchcat.app.tv.recordings.RecordingDetailKeys.PAGE))
        assertTrue(!exists(LiveTvGuideKeys.GUIDE))
        assertTrue(recordings.calls.toString(), recordings.calls.contains("recording rec-k"))
    }

    /** H-7 of the review of C4 to C6: «Aufnahme öffnen» from the guide over the picture closes the guide; back is the picture. */
    @Test
    fun backFromTheRecordingOpenedInTheGuideIsThePictureWithoutTheGuide() {
        recordings.singles["rec-k"] = com.slouchcat.core.browse.testing.liveRecording(1, com.slouchcat.core.api.generated.models.LiveRecordingState.LiveRecordingStatePlanned).copy(id = "rec-k")
        openGuide()
        remote.right()
        remote.ok()
        idle(FRAME)
        remote.down()
        remote.assertFocused(s(R.string.liveTv_recordings_choice_open))
        remote.ok()
        idle(FRAME)
        assertTrue(exists(com.slouchcat.app.tv.recordings.RecordingDetailKeys.PAGE))
        remote.back()
        idle(FRAME)
        assertTrue(exists(LiveTvKeys.PICTURE))
        assertTrue(!exists(LiveTvGuideKeys.GUIDE))
    }

    /** H-6 of the review of C4 to C6: the button in the list's head takes the sign of the line's button. */
    @Test
    fun theRecordButtonsSignFollowsTheMark() {
        assertEquals(com.slouchcat.core.design.SlouchcatIcon.Record.vector, recordIcon(null))
        assertEquals(com.slouchcat.core.design.SlouchcatIcon.Close.vector, recordIcon(LiveRecordingMark("a", LiveRecordingMark.State.LiveRecordingMarkStateRecording, canEdit = true)))
        assertEquals(com.slouchcat.core.design.SlouchcatIcon.Info.vector, recordIcon(LiveRecordingMark("b", LiveRecordingMark.State.LiveRecordingMarkStatePlanned, canEdit = false)))
    }

    @Test
    fun aRunningProgrammeWithoutMarkOffersRecordAndTheRecordMenuReturnsToTheGrid() {
        openGuide()
        remote.assertFocused("Tagesschau")
        remote.ok()
        idle(FRAME)
        compose.onNode(hasTestTag(GuideChoiceKeys.RECORD)).assertExistsAndFocus()
        remote.ok()
        idle(FRAME)
        assertTrue(exists(RecordingMenuKeys.RECORD))
        assertTrue(!exists(GuideChoiceKeys.MENU))
        remote.back()
        idle(FRAME)
        assertTrue(!exists(RecordingMenuKeys.RECORD))
        assertTrue(gridFocused())
    }

    @Test
    fun theRecordKeyOpensRecordOrSaysWhyNot() {
        openGuide()
        remote.press(Key.MediaRecord)
        idle(FRAME)
        assertTrue(exists(RecordingMenuKeys.RECORD))
        remote.assertFocused(s(R.string.liveTv_recordings_dialog_submit))
        remote.ok()
        idle(FRAME)
        assertTrue(recordings.calls.toString(), recordings.calls.any { it == "create 3 instant=true" })
        assertTrue(gridFocused())
        // A planned programme: a toast, no menu.
        remote.right()
        remote.press(Key.MediaRecord)
        idle(FRAME)
        assertTrue(!exists(RecordingMenuKeys.RECORD))
        pages.waitFor(s(R.string.liveTv_recordings_choice_alreadyPlanned))
    }

    /**
     * C-1 of the review of the guide: an order without a programme records from now on, so an empty
     * cell at a later time offers no recording; the key Record says that there are no programme data.
     */
    @Test
    fun anEmptyCellAtALaterTimeNeverRecords() {
        openGuide()
        // Behind «Krimi» (22:30) nothing is known.
        remote.right(2)
        remote.press(Key.MediaRecord)
        idle(FRAME)
        assertTrue(!exists(RecordingMenuKeys.RECORD))
        pages.waitFor(s(R.string.liveTv_noGuide))
        remote.ok()
        idle(FRAME)
        remote.assertFocused(s(R.string.liveTv_recordings_choice_watch))
        assertTrue(!exists(GuideChoiceKeys.RECORD))
        remote.back()
        idle(FRAME)
        assertTrue(gridFocused())
        assertTrue(recordings.calls.toString(), recordings.calls.none { it.startsWith("create") })
    }

    /**
     * L-4 of the review of the TV's guide: the programme ends while the focus is on «Aufnehmen» of the
     * choice. The entry stays, so the focus does; it says that the programme is over and orders nothing.
     */
    @Test
    fun aProgrammeThatEndedUnderTheChoiceKeepsTheFocusAndSaysSo() {
        openGuide()
        remote.down()
        remote.assertFocused("heute")
        remote.ok()
        idle(FRAME)
        remote.down()
        assertTrue(focused(GuideChoiceKeys.RECORD))
        now = Instant.parse("2026-12-11T20:00:30Z")
        idle(TICK_MS)
        assertTrue(focused(GuideChoiceKeys.RECORD))
        remote.ok()
        idle(FRAME)
        assertTrue(!exists(RecordingMenuKeys.RECORD))
        assertTrue(recordings.calls.toString(), recordings.calls.none { it.startsWith("create") })
        pages.waitFor(s(R.string.liveTv_recordings_choice_ended))
        assertTrue(gridFocused())
    }

    /** L-5 of the same review: the choice of a cell on its way follows what comes: its title and «Aufnehmen», and the focus stays. */
    @Test
    fun theChoiceOfACellOnItsWayFollowsTheAnswer() {
        val hold = CompletableDeferred<Unit>()
        gate = hold
        openGuide()
        remote.assertFocused(s(R.string.common_loading))
        remote.ok()
        idle(FRAME)
        assertTrue(!exists(GuideChoiceKeys.RECORD))
        gate = null
        hold.complete(Unit)
        idle(FRAME)
        assertTrue(exists(GuideChoiceKeys.RECORD))
        assertTrue(focused(GuideChoiceKeys.WATCH))
        remote.down()
        remote.ok()
        idle(FRAME)
        remote.assertFocused(s(R.string.liveTv_recordings_dialog_submit))
        remote.ok()
        idle(FRAME)
        assertTrue(recordings.calls.toString(), recordings.calls.contains("create 3 instant=true"))
        pages.waitFor(s(R.string.liveTv_recordings_done_started, "Tagesschau"))
    }

    /** L-5: a cell on its way that fails under the choice offers «Nochmals», and it stays offered once the data came. */
    @Test
    fun theChoiceOfACellOnItsWayOffersRetryOnceItFailed() {
        openGuide()
        val hold = CompletableDeferred<Unit>()
        gate = hold
        refused = true
        remote.up()
        remote.right(2)
        remote.ok()
        idle(FRAME)
        remote.down()
        remote.ok()
        idle(FRAME)
        assertTrue(!exists(GuideChoiceKeys.RETRY))
        hold.complete(Unit)
        idle(FRAME)
        assertTrue(exists(GuideChoiceKeys.RETRY))
        remote.down()
        assertTrue(focused(GuideChoiceKeys.RETRY))
    }

    /** R-2 of the same review: the programme ends under the open «Aufnehmen»; an order from now on would record the one that follows. */
    @Test
    fun aProgrammeThatEndedUnderTheOpenMenuIsNotOrdered() {
        openGuide()
        remote.press(Key.MediaRecord)
        idle(FRAME)
        remote.assertFocused(s(R.string.liveTv_recordings_dialog_submit))
        now = Instant.parse("2026-12-11T20:00:00Z")
        remote.ok()
        idle(FRAME)
        assertTrue(recordings.calls.toString(), recordings.calls.none { it.startsWith("create") })
        pages.waitFor(s(R.string.liveTv_recordings_choice_ended))
        assertTrue(!exists(RecordingMenuKeys.RECORD))
        assertTrue(gridFocused())
    }

    /**
     * M-1 of the review of the TV's guide: the programme «Magazin» (22:30 to 23:00 of channel 5) is
     * still to come when «Aufnehmen» opens; [ordered]: the clock when it is sent, with or without the series.
     */
    private fun orderMagazin(series: Boolean, ordered: String) {
        programmes[5L] = programmes[5L].orEmpty() + LiveProgramme(at("2026-12-11T20:30:00Z"), at("2026-12-11T21:00:00Z"), "Magazin")
        openGuide()
        remote.down()
        remote.right(2)
        remote.assertFocused("Magazin")
        remote.press(Key.MediaRecord)
        idle(FRAME)
        if (series) {
            remote.up()
            remote.ok()
            idle(FRAME)
            remote.down()
        }
        compose.onNode(hasTestTag(RecordingMenuKeys.SUBMIT)).assertExistsAndFocus()
        now = Instant.parse(ordered)
        remote.ok()
        idle(FRAME)
        idle(FRAME)
    }

    /** The device's clock is ahead: «from now» would record the programme before. The server takes the programme by its start. */
    @Test
    fun aProgrammeTheServerStillPlansIsNeverRecordedFromNow() {
        orderMagazin(series = false, ordered = "2026-12-11T20:31:00Z")
        assertEquals(listOf("create 5 instant=false"), orders())
        pages.waitFor(s(R.string.liveTv_recordings_done_planned, "Magazin"))
    }

    @Test
    fun aSeriesWhoseProgrammeTheServerStillPlansIsNeverRecordedFromNow() {
        orderMagazin(series = true, ordered = "2026-12-11T20:31:00Z")
        assertEquals(listOf("createRule 5", "create 5 instant=false"), orders())
        pages.waitFor(s(R.string.liveTv_recordings_done_rule, "Magazin"))
    }

    @Test
    fun aProgrammeThatBeganUnderTheMenuIsRecordedFromNow() {
        refuseTheProgramme()
        orderMagazin(series = false, ordered = "2026-12-11T20:31:00Z")
        assertEquals(listOf("create 5 instant=false", "create 5 instant=true"), orders())
        pages.waitFor(s(R.string.liveTv_recordings_done_started, "Magazin"))
    }

    @Test
    fun aSeriesWhoseProgrammeBeganUnderTheMenuRecordsTheRunningEpisodeToo() {
        refuseTheProgramme()
        orderMagazin(series = true, ordered = "2026-12-11T20:31:00Z")
        assertEquals(listOf("createRule 5", "create 5 instant=false", "create 5 instant=true"), orders())
        pages.waitFor(s(R.string.liveTv_recordings_done_series))
    }

    @Test
    fun aProgrammeThatIsOverWhenTheServerRefusedIsNotRecordedFromNow() {
        refuseTheProgramme()
        afterFirstOrder = Instant.parse("2026-12-11T21:00:00Z")
        orderMagazin(series = false, ordered = "2026-12-11T20:59:59Z")
        assertEquals(listOf("create 5 instant=false"), orders())
        pages.waitFor(s(R.string.liveTv_recordings_choice_ended))
    }

    @Test
    fun aSeriesWhoseProgrammeIsOverWhenTheServerRefusedKeepsTheRuleOnly() {
        refuseTheProgramme()
        afterFirstOrder = Instant.parse("2026-12-11T21:00:00Z")
        orderMagazin(series = true, ordered = "2026-12-11T20:59:59Z")
        assertEquals(listOf("createRule 5", "create 5 instant=false"), orders())
        pages.waitFor(s(R.string.liveTv_recordings_done_seriesHalf, s(R.string.liveTv_recordings_choice_ended)))
    }

    /**
     * «Tagesschau» runs when «Aufnehmen» opens; [series] or once. Every order from now names the
     * programme by its start: the server records that one while it runs and no other.
     */
    private fun orderTagesschau(series: Boolean) {
        openGuide()
        remote.assertFocused("Tagesschau")
        remote.press(Key.MediaRecord)
        idle(FRAME)
        if (series) {
            compose.onNode(hasTestTag(RecordingMenuKeys.SERIES)).requestFocus()
            remote.settle()
            remote.ok()
            idle(FRAME)
            compose.onNode(hasTestTag(RecordingMenuKeys.SUBMIT)).requestFocus()
            remote.settle()
        }
        compose.onNode(hasTestTag(RecordingMenuKeys.SUBMIT)).assertExistsAndFocus()
        remote.ok()
        idle(FRAME)
        idle(FRAME)
    }

    private fun instantOrders() = recordings.asked.filter { it.instant == true }

    @Test
    fun theRunningProgrammeIsOrderedFromNowByItsStart() {
        orderTagesschau(series = false)
        assertEquals(listOf("create 3 instant=true"), orders())
        assertEquals(listOf(at("2026-12-11T19:30:00Z")), instantOrders().map { it.programmeStart })
        pages.waitFor(s(R.string.liveTv_recordings_done_started, "Tagesschau"))
    }

    @Test
    fun theRunningEpisodeOfASeriesIsOrderedFromNowByItsStart() {
        orderTagesschau(series = true)
        assertEquals(listOf("createRule 3", "create 3 instant=true"), orders())
        assertEquals(listOf(at("2026-12-11T19:30:00Z")), instantOrders().map { it.programmeStart })
        pages.waitFor(s(R.string.liveTv_recordings_done_series))
    }

    /** The server no longer runs that programme (it moved, or the clock is ahead): nothing more is ordered, the guide and the list are read again. */
    @Test
    fun aRunningProgrammeTheServerRefusesOrdersNothingMore() {
        refuseTheProgramme()
        val read = lists to guides
        orderTagesschau(series = false)
        assertEquals(listOf("create 3 instant=true"), orders())
        assertEquals(listOf(at("2026-12-11T19:30:00Z")), instantOrders().map { it.programmeStart })
        pages.waitFor(s(R.string.errors_code_programme_changed))
        assertTrue("the list again", lists > read.first)
        assertTrue("the guide again", guides > read.second)
    }

    @Test
    fun theRunningEpisodeTheServerRefusesKeepsTheRule() {
        refuseTheProgramme()
        val read = lists to guides
        orderTagesschau(series = true)
        assertEquals(listOf("createRule 3", "create 3 instant=true"), orders())
        assertEquals(listOf(at("2026-12-11T19:30:00Z")), instantOrders().map { it.programmeStart })
        pages.waitFor(s(R.string.liveTv_recordings_done_seriesHalf, s(R.string.errors_code_programme_changed)))
        assertTrue("the list again", lists > read.first)
        assertTrue("the guide again", guides > read.second)
    }

    /** After the server refused the programme by its start, the second order from now names it too. */
    @Test
    fun theOrderFromNowAfterARefusalNamesTheProgramme() {
        refuseTheProgramme()
        orderMagazin(series = false, ordered = "2026-12-11T20:31:00Z")
        assertEquals(listOf(at("2026-12-11T20:30:00Z")), instantOrders().map { it.programmeStart })
    }

    @Test
    fun aSeriesWhoseProgrammeIsStillToComeOrdersTheRuleOnly() {
        orderMagazin(series = true, ordered = "2026-12-11T20:29:00Z")
        assertEquals(listOf("createRule 5"), recordings.calls.filter { it.startsWith("create") })
    }

    @Test
    fun aSeriesWhoseProgrammeEndedUnderTheMenuIsNotOrdered() {
        orderMagazin(series = true, ordered = "2026-12-11T21:00:00Z")
        assertTrue(recordings.calls.toString(), recordings.calls.none { it.startsWith("create") })
        pages.waitFor(s(R.string.liveTv_recordings_choice_ended))
    }

    @Test
    fun upFromTheFirstRowReachesAufnahmenAndDownReturns() {
        openGuide()
        // The day bar (E-M25) lies between the grid and «Aufnahmen».
        remote.up(2)
        remote.assertFocused(s(R.string.nav_liveTvRecordings))
        // The arrows stay on the button; Down goes back over the days into the grid.
        remote.left()
        remote.up()
        remote.assertFocused(s(R.string.nav_liveTvRecordings))
        remote.down(2)
        assertTrue(gridFocused())
        remote.up(2)
        remote.ok()
        idle(FRAME)
        assertTrue(exists(RecordingsPageKeys.PAGE))
    }

    /** N-3 of the web's review: a message while the guide is open is seen, above it. */
    @Test
    fun aMessageLiesAboveTheOpenGuide() {
        openGuide()
        remote.right()
        remote.press(Key.MediaRecord)
        val said = s(R.string.liveTv_recordings_choice_alreadyPlanned)
        pages.waitFor(said)
        assertTrue(exists(LiveTvGuideKeys.GUIDE))
        compose.mainClock.advanceTimeBy(300)
        val toast = compose.onNode(androidx.compose.ui.test.hasText(said)).fetchSemanticsNode().boundsInRoot
        val picture = compose.onRoot().captureToImage().asAndroidBitmap()
        // Its light ground, left of the words: what the screen shows there is the message, not the guide.
        val ground = androidx.compose.ui.graphics.Color(picture.getPixel(toast.left.toInt() + 12, toast.center.y.toInt()))
        assertEquals(com.slouchcat.core.design.SlouchcatTokens.Tv.Color.Toast, ground)
    }

    /** Where a cell did not load, its choice offers «Nochmals» after «Schauen», also far from the button below the last channel. */
    @Test
    fun theChoiceOfACellThatDidNotLoadOffersRetry() {
        openGuide()
        refused = true
        remote.up()
        remote.right()
        remote.ok()
        idle(FRAME)
        remote.down()
        assertTrue(gridFocused())
        remote.ok()
        idle(FRAME)
        remote.assertFocused(s(R.string.liveTv_recordings_choice_watch))
        assertTrue(!exists(GuideChoiceKeys.RECORD))
        remote.down()
        remote.assertFocused(s(R.string.liveTv_retry))
        refused = false
        remote.ok()
        idle(FRAME)
        assertTrue(!exists(GuideChoiceKeys.MENU))
        assertTrue(gridFocused())
        assertTrue(!exists(LiveTvGuideKeys.FAILED))
        remote.assertFocused(s(R.string.liveTv_noGuide))
    }

    @Test
    fun marksShowTheirWordsOnlyWhereAllFitAndAreAlwaysAnnounced() {
        openGuide()
        val krimi = at("2026-12-11T20:00:00Z").toInstant()
        assertTrue(exists(LiveTvGuideKeys.marks(3, krimi)))
        assertTrue(exists(LiveTvGuideKeys.markWord(3, krimi)))
        // The 30-minute episode with two marks: edge and shapes, no word.
        assertTrue(exists(LiveTvGuideKeys.marks(5, krimi)))
        assertTrue(!exists(LiveTvGuideKeys.markWord(5, krimi)))
        // A cell without marks has no marks row.
        assertTrue(!exists(LiveTvGuideKeys.marks(3, at("2026-12-11T19:30:00Z").toInstant())))
        remote.down()
        remote.right()
        remote.assertFocused("Serie")
        remote.assertFocused(s(R.string.liveTv_recordings_mark_planned))
        remote.assertFocused(s(R.string.liveTv_recordings_mark_series))
        val legend = compose.onNode(hasTestTag(LiveTvGuideKeys.LEGEND)).fetchSemanticsNode().config[SemanticsProperties.ContentDescription].joinToString()
        listOf(R.string.liveTv_recordings_mark_running, R.string.liveTv_recordings_mark_planned, R.string.liveTv_recordings_mark_series).forEach { assertTrue(legend, s(it) in legend) }
    }

    @Test
    fun aPlannedEpisodeIsCalledOffWithoutAQuestion() {
        openGuide()
        remote.down()
        remote.right()
        remote.ok()
        idle(FRAME)
        assertTrue(exists(GuideChoiceKeys.RULE))
        compose.onNode(hasTestTag(GuideChoiceKeys.CANCEL)).assertExistsAndFocus()
        remote.ok()
        idle(FRAME)
        assertTrue(recordings.calls.toString(), recordings.calls.contains("stop rec-s"))
        pages.waitFor(s(R.string.liveTv_recordings_done_cancelledRule))
        assertTrue(gridFocused())
    }

    private fun androidx.compose.ui.test.SemanticsNodeInteraction.assertExistsAndFocus() {
        assertExists()
        requestFocus()
        remote.settle()
    }

    /** H-14 of the review of 7c: the second width (rule 8): the marks with their words where they fit, «Aufnahmen» on top, Back closes. */
    @Test
    @Config(qualifiers = WIDE_TV)
    fun theSecondWidth() {
        openGuide()
        val krimi = at("2026-12-11T20:00:00Z").toInstant()
        assertTrue(exists(LiveTvGuideKeys.markWord(3, krimi)))
        // The wider half hour of the episode with two marks: its shapes in any case (the words where they fit).
        assertTrue(exists(LiveTvGuideKeys.marks(5, krimi)))
        remote.up(2)
        remote.assertFocused(s(R.string.nav_liveTvRecordings))
        remote.down(2)
        assertTrue(gridFocused())
        remote.back()
        idle(FRAME)
        assertTrue(!exists(LiveTvGuideKeys.GUIDE))
    }

    private companion object {
        const val FRAME = 100L
        const val TICK_MS = 16_000L

        /** The second width (rule 8): a TV that reports 1280 × 720 dp. */
        const val WIDE_TV = "w1280dp-h720dp-land-television-xhdpi"
    }
}
