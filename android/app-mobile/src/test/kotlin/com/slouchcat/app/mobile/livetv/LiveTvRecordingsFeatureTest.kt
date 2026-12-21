package com.slouchcat.app.mobile.livetv

import android.content.Context
import androidx.activity.ComponentActivity
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performSemanticsAction
import androidx.compose.ui.test.performClick
import androidx.test.core.app.ApplicationProvider
import com.slouchcat.app.mobile.AppGraph
import com.slouchcat.app.mobile.browse.LiveTvRoute
import com.slouchcat.app.mobile.item.DetailStartFeature
import com.slouchcat.app.mobile.navigation.SlouchcatNavHost
import com.slouchcat.app.mobile.recordings.RecordSheetKeys
import com.slouchcat.app.mobile.recordings.RecordingSheetKeys
import com.slouchcat.app.mobile.recordings.RecordingsAreaKeys
import com.slouchcat.app.mobile.shell.AppLink
import com.slouchcat.app.mobile.testing.FakeAuth
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannelList
import com.slouchcat.core.api.generated.models.LiveProgrammeBrief
import com.slouchcat.core.api.generated.models.LiveRecordingMark
import com.slouchcat.core.browse.testing.EMAIL
import com.slouchcat.core.browse.testing.FakeAccounts
import com.slouchcat.core.browse.testing.FakeLibraries
import com.slouchcat.core.browse.testing.FakeRecordings
import com.slouchcat.core.browse.testing.FakeServers
import com.slouchcat.core.browse.testing.FakeTokens
import com.slouchcat.core.browse.testing.HTTPS_SERVER
import com.slouchcat.core.browse.testing.PRIMARY
import com.slouchcat.core.browse.testing.sessionInfo
import com.slouchcat.core.player.testing.FakeLiveTvPlayer
import com.slouchcat.core.session.AuthRepository
import com.slouchcat.core.session.StoredCredentials
import okhttp3.HttpUrl
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import java.time.OffsetDateTime
import kotlin.coroutines.EmptyCoroutineContext

/**
 * The recordings of «Fernsehen» through the real NavHost (concept 32, 14.2, 14.5, E-M4, E-M9,
 * L-2): with a folder the short line and the button «Aufnehmen»; the sheet orders an instant
 * recording, the list reads its marks again; a running recording the profile may change ends after
 * the question; without a folder nothing of it. Also the gap of the review of part 1: Back on a
 * phone quer closes the picture first, the next Back leaves.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveTvRecordingsFeatureTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private val context = ApplicationProvider.getApplicationContext<Context>()
    private val player = FakeLiveTvPlayer()
    private val recordings = FakeRecordings()
    private var lists = 0

    /** What the page's clock is ahead of the real one. */
    private var later = java.time.Duration.ZERO

    /** The same from the first order on, where the clock goes on while the server answers. */
    private var afterFirstOrder: java.time.Duration? = null

    /** What was ordered, in its order. */
    private fun orders() = recordings.calls.filter { it.startsWith("create") }

    /** The server's answer to a programme that has begun (or is gone) by its own clock. */
    private fun refuseTheProgramme() {
        recordings.nextFailures["create"] = ApiResult.Failed(409, "programme_changed")
    }

    private val now = OffsetDateTime.now()

    /** Channel 3 records now for this profile; channel 7 shows a programme without a mark. */
    private val channels = listOf(
        CHANNELS[0].copy(now = LiveProgrammeBrief("Tagesschau", now.minusMinutes(10), now.plusMinutes(20), recording = LiveRecordingMark("rec-1", LiveRecordingMark.State.LiveRecordingMarkStateRecording, canEdit = true))),
        CHANNELS[1],
        CHANNELS[2].copy(now = LiveProgrammeBrief("Nachrichten", now.minusMinutes(5), now.plusMinutes(25))),
    )

    private val guideAsked = mutableListOf<java.time.Instant>()

    /** The guide's answer: on every channel a programme that runs now, then one of two hours. */
    private val guide = com.slouchcat.core.player.LiveGuideSource { from, _ ->
        guideAsked += from
        ApiResult.Ok(
            com.slouchcat.core.api.generated.models.LiveGuide(
                channels.map {
                    com.slouchcat.core.api.generated.models.LiveGuideChannel(
                        it.id,
                        listOf(
                            com.slouchcat.core.api.generated.models.LiveProgramme(now.minusMinutes(5), now.plusMinutes(25), "Magazin"),
                            com.slouchcat.core.api.generated.models.LiveProgramme(now.plusMinutes(25), now.plusMinutes(145), "Film"),
                        ),
                    )
                },
            ),
        )
    }

    private fun graph(): AppGraph {
        val auth = object : AuthRepository by FakeAuth() {
            override suspend fun session(server: HttpUrl) = ApiResult.Ok(sessionInfo().copy(liveTv = true))
        }
        return AppGraph(
            context,
            features = listOf(
                DetailStartFeature,
                LiveTvFeature(
                    player = { _, _ -> player },
                    channels = {
                        LiveChannels {
                            lists++
                            ApiResult.Ok(LiveChannelList(channels = channels, groups = groupsOf(channels)))
                        }
                    },
                    codecs = { _, _ -> "h264,aac" },
                    last = { LastLiveChannel.None },
                    background = EmptyCoroutineContext,
                    wallClock = { java.time.Instant.now().plus(afterFirstOrder?.takeIf { orders().isNotEmpty() } ?: later) },
                    recordings = { recordings },
                    guide = { guide },
                ),
            ),
            serverStore = FakeServers(HTTPS_SERVER),
            tokenStore = FakeTokens(StoredCredentials("token", "device-1")),
            accountStore = FakeAccounts(EMAIL, PRIMARY),
            librariesRepository = FakeLibraries(),
            authRepository = auth,
        )
    }

    private fun waitFor(matcher: SemanticsMatcher) {
        compose.waitForIdle()
        compose.onAllNodes(matcher).fetchSemanticsNodes().also { assertTrue("not shown: $matcher", it.isNotEmpty()) }
    }

    private fun exists(tag: String) = compose.onAllNodes(hasTestTag(tag), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()

    private fun back() = compose.activityRule.scenario.onActivity { it.onBackPressedDispatcher.onBackPressed() }

    private fun open() {
        val graph = graph()
        compose.setContent { SlouchcatNavHost(graph) }
        waitFor(hasText("start page"))
        graph.links.request(AppLink("start", listOf(LiveTvRoute)))
        waitFor(hasTestTag(LiveTvListKeys.row(3)))
    }

    @Test @Config(qualifiers = PHONE)
    fun theButtonOrdersAnInstantRecordingAndTheListReadsItsMarksAgain() {
        open()
        waitFor(hasTestTag(RecordingsAreaKeys.SUMMARY))
        val before = lists
        compose.onNodeWithTag(LiveTvListKeys.record(7)).performClick()
        waitFor(hasTestTag(RecordSheetKeys.SUBMIT))
        compose.onNodeWithTag(RecordSheetKeys.SUBMIT).performClick()
        compose.waitForIdle()
        assertTrue(recordings.calls.toString(), recordings.calls.contains("create 7 instant=true"))
        // The programme that runs, by its start: the server records that one and no other.
        assertEquals(listOf(channels[2].now?.start), instantOrders().map { it.programmeStart })
        assertTrue("the marks are read again", lists > before)
        assertFalse("the sheet closed", exists(RecordSheetKeys.SUBMIT))
        // Nothing plays: ordering does not start the channel.
        assertTrue(player.opens.isEmpty())
    }

    /**
     * R-2 of the review of the guide: the sheet of a running programme stays open beyond its end. An
     * order from now on would record what follows, so nothing is ordered and the message says it is over.
     */
    private fun checkOrderAfterTheEnd(series: Boolean) {
        open()
        waitFor(hasTestTag(RecordingsAreaKeys.SUMMARY))
        compose.onNodeWithTag(LiveTvListKeys.record(7)).performClick()
        waitFor(hasTestTag(RecordSheetKeys.SUBMIT))
        if (series) compose.onNodeWithTag(RecordSheetKeys.SERIES).performClick()
        later = java.time.Duration.ofMinutes(26)
        compose.onNodeWithTag(RecordSheetKeys.SUBMIT).performClick()
        compose.waitForIdle()
        assertFalse(recordings.calls.toString(), recordings.calls.any { it.startsWith("create") })
        assertFalse("the sheet closed", exists(RecordSheetKeys.SUBMIT))
        waitFor(hasText(s(com.slouchcat.core.strings.R.string.liveTv_recordings_choice_ended)))
    }

    @Test @Config(qualifiers = PHONE)
    fun aProgrammeThatEndedUnderTheSheetIsNotOrdered() = checkOrderAfterTheEnd(series = false)

    @Test @Config(qualifiers = PHONE)
    fun theSeriesOfAProgrammeThatEndedUnderTheSheetIsNotOrdered() = checkOrderAfterTheEnd(series = true)

    /**
     * M-1 of the review of the TV's guide: «Film» (in 25 minutes, 120 long) begins under the open
     * sheet by the device's clock. The server decides whether it has: it is asked for the programme
     * by its start first, and only what it refuses is recorded from now.
     */
    private fun orderFilmAfterItsStart(series: Boolean) {
        open()
        waitFor(hasTestTag(RecordingsAreaKeys.SUMMARY))
        compose.onNode(barItem(com.slouchcat.core.strings.R.string.liveTv_programme)).performClick()
        waitFor(hasTestTag(LiveTvGuideKeys.GUIDE))
        compose.onAllNodes(hasText("Film", substring = true) or androidx.compose.ui.test.hasContentDescription("Film", substring = true)).onFirst().performClick()
        compose.waitForIdle()
        compose.onNodeWithTag(LiveTvGuideKeys.RECORD).performClick()
        waitFor(hasTestTag(RecordSheetKeys.SUBMIT))
        if (series) compose.onNodeWithTag(RecordSheetKeys.SERIES).performScrollTo().performClick()
        later = java.time.Duration.ofMinutes(26)
        compose.onNodeWithTag(RecordSheetKeys.SUBMIT).performScrollTo().performClick()
        compose.waitForIdle()
    }

    /** The device's clock is ahead: «from now» would record the programme before. */
    @Test @Config(qualifiers = PHONE)
    fun aProgrammeTheServerStillPlansIsNeverRecordedFromNow() {
        orderFilmAfterItsStart(series = false)
        assertEquals(listOf("create 3 instant=false"), orders())
        waitFor(hasText(context.getString(com.slouchcat.core.strings.R.string.liveTv_recordings_done_planned, "Film")))
    }

    @Test @Config(qualifiers = PHONE)
    fun aSeriesWhoseProgrammeTheServerStillPlansIsNeverRecordedFromNow() {
        orderFilmAfterItsStart(series = true)
        assertEquals(listOf("createRule 3", "create 3 instant=false"), orders())
        waitFor(hasText(context.getString(com.slouchcat.core.strings.R.string.liveTv_recordings_done_rule, "Film")))
    }

    @Test @Config(qualifiers = PHONE)
    fun aProgrammeThatBeganUnderTheSheetIsRecordedFromNow() {
        refuseTheProgramme()
        orderFilmAfterItsStart(series = false)
        assertEquals(listOf("create 3 instant=false", "create 3 instant=true"), orders())
        waitFor(hasText(context.getString(com.slouchcat.core.strings.R.string.liveTv_recordings_done_started, "Film")))
    }

    @Test @Config(qualifiers = PHONE)
    fun aSeriesWhoseProgrammeBeganUnderTheSheetRecordsTheRunningEpisodeToo() {
        refuseTheProgramme()
        orderFilmAfterItsStart(series = true)
        assertEquals(listOf("createRule 3", "create 3 instant=false", "create 3 instant=true"), orders())
        waitFor(hasText(s(com.slouchcat.core.strings.R.string.liveTv_recordings_done_series)))
    }

    @Test @Config(qualifiers = PHONE)
    fun aProgrammeThatIsOverWhenTheServerRefusedIsNotRecordedFromNow() {
        refuseTheProgramme()
        afterFirstOrder = java.time.Duration.ofMinutes(146)
        orderFilmAfterItsStart(series = false)
        assertEquals(listOf("create 3 instant=false"), orders())
        waitFor(hasText(s(com.slouchcat.core.strings.R.string.liveTv_recordings_choice_ended)))
    }

    @Test @Config(qualifiers = PHONE)
    fun aSeriesWhoseProgrammeIsOverWhenTheServerRefusedKeepsTheRuleOnly() {
        refuseTheProgramme()
        afterFirstOrder = java.time.Duration.ofMinutes(146)
        orderFilmAfterItsStart(series = true)
        assertEquals(listOf("createRule 3", "create 3 instant=false"), orders())
        waitFor(hasText(context.getString(com.slouchcat.core.strings.R.string.liveTv_recordings_done_seriesHalf, s(com.slouchcat.core.strings.R.string.liveTv_recordings_choice_ended))))
    }

    private fun instantOrders() = recordings.asked.filter { it.instant == true }

    /** «Magazin» runs in the open guide; the server refuses it from now (it moved, or the clock is ahead). */
    private fun refuseTheRunningOne(series: Boolean) {
        refuseTheProgramme()
        open()
        waitFor(hasTestTag(RecordingsAreaKeys.SUMMARY))
        compose.onNode(barItem(com.slouchcat.core.strings.R.string.liveTv_programme)).performClick()
        waitFor(hasTestTag(LiveTvGuideKeys.GUIDE))
        compose.onAllNodes(hasText("Magazin", substring = true) or androidx.compose.ui.test.hasContentDescription("Magazin", substring = true)).onFirst().performClick()
        compose.waitForIdle()
        compose.onNodeWithTag(LiveTvGuideKeys.RECORD).performClick()
        waitFor(hasTestTag(RecordSheetKeys.SUBMIT))
        if (series) compose.onNodeWithTag(RecordSheetKeys.SERIES).performScrollTo().performClick()
        val lists0 = lists
        val guide0 = guideAsked.size
        compose.onNodeWithTag(RecordSheetKeys.SUBMIT).performScrollTo().performClick()
        compose.waitForIdle()
        assertEquals(listOf(now.minusMinutes(5)), instantOrders().map { it.programmeStart })
        assertTrue("the list again", lists > lists0)
        assertTrue("the guide again", guideAsked.size > guide0)
    }

    /** «Aufnehmen» in the frame of the live picture (B5) orders the programme that runs, by its start. */
    @Test @Config(qualifiers = PHONE)
    fun theButtonInThePictureOrdersTheRunningProgrammeByItsStart() {
        open()
        waitFor(hasTestTag(RecordingsAreaKeys.SUMMARY))
        compose.onNodeWithTag(LiveTvListKeys.row(7)).performClick()
        waitFor(hasTestTag(LiveTvKeys.PICTURE))
        player.picture()
        compose.waitForIdle()
        compose.onNodeWithTag(LiveTvKeys.RECORD).performClick()
        waitFor(hasTestTag(RecordSheetKeys.SUBMIT))
        compose.onNodeWithTag(RecordSheetKeys.SUBMIT).performScrollTo().performClick()
        compose.waitForIdle()
        assertEquals(listOf("create 7 instant=true"), orders())
        assertEquals(listOf(channels[2].now?.start), instantOrders().map { it.programmeStart })
        waitFor(hasText(context.getString(com.slouchcat.core.strings.R.string.liveTv_recordings_done_started, "Nachrichten")))
    }

    /** A-2: refused from the list with the guide closed: nothing more, the list again, and the guide loads anew when it opens. */
    @Test @Config(qualifiers = PHONE)
    fun aRunningProgrammeTheServerRefusesFromTheListOrdersNothingMore() {
        refuseTheProgramme()
        open()
        waitFor(hasTestTag(RecordingsAreaKeys.SUMMARY))
        compose.onNodeWithTag(LiveTvListKeys.record(7)).performClick()
        waitFor(hasTestTag(RecordSheetKeys.SUBMIT))
        val lists0 = lists
        compose.onNodeWithTag(RecordSheetKeys.SUBMIT).performScrollTo().performClick()
        compose.waitForIdle()
        assertEquals(listOf("create 7 instant=true"), orders())
        assertEquals(listOf(channels[2].now?.start), instantOrders().map { it.programmeStart })
        waitFor(hasText(s(com.slouchcat.core.strings.R.string.errors_code_programme_changed)))
        assertTrue("the list again", lists > lists0)
        val guide0 = guideAsked.size
        // The message may lie over the bar: its action, not a touch.
        compose.onNode(barItem(com.slouchcat.core.strings.R.string.liveTv_programme)).performSemanticsAction(androidx.compose.ui.semantics.SemanticsActions.OnClick)
        waitFor(hasTestTag(LiveTvGuideKeys.GUIDE))
        assertTrue("the guide asks the server", guideAsked.size > guide0)
    }

    @Test @Config(qualifiers = PHONE)
    fun aRunningProgrammeTheServerRefusesOrdersNothingMore() {
        refuseTheRunningOne(series = false)
        assertEquals(listOf("create 3 instant=true"), orders())
        waitFor(hasText(s(com.slouchcat.core.strings.R.string.errors_code_programme_changed)))
    }

    @Test @Config(qualifiers = PHONE)
    fun theRunningEpisodeTheServerRefusesKeepsTheRule() {
        refuseTheRunningOne(series = true)
        assertEquals(listOf("createRule 3", "create 3 instant=true"), orders())
        waitFor(hasText(context.getString(com.slouchcat.core.strings.R.string.liveTv_recordings_done_seriesHalf, s(com.slouchcat.core.strings.R.string.errors_code_programme_changed))))
    }

    @Test @Config(qualifiers = PHONE)
    fun theOrderFromNowAfterARefusalNamesTheProgramme() {
        refuseTheProgramme()
        orderFilmAfterItsStart(series = false)
        assertEquals(listOf(now.plusMinutes(25)), instantOrders().map { it.programmeStart })
    }

    @Test @Config(qualifiers = PHONE)
    fun aRunningRecordingEndsAfterTheQuestion() {
        open()
        waitFor(hasTestTag(RecordingsAreaKeys.SUMMARY))
        compose.onNodeWithTag(LiveTvListKeys.record(3)).performClick()
        waitFor(hasTestTag(RecordingSheetKeys.CONFIRM))
        assertFalse(recordings.calls.any { it.startsWith("stop") })
        compose.onNodeWithTag(RecordingSheetKeys.CONFIRM).performClick()
        compose.waitForIdle()
        assertTrue(recordings.calls.toString(), recordings.calls.contains("stop rec-1"))
    }

    /** E-M9 and L-2: without a recording folder (404) the page stays as before. */
    @Test @Config(qualifiers = PHONE)
    fun withoutAFolderNothingOfTheRecordingsShows() {
        recordings.storageAnswer = ApiResult.NotFound
        open()
        compose.waitForIdle()
        assertTrue(recordings.calls.contains("storage"))
        assertFalse(exists(RecordingsAreaKeys.SUMMARY))
        assertFalse(exists(LiveTvListKeys.record(7)))
        assertFalse(exists(RecordingsAreaKeys.AREA))
    }

    /** Review of part 1, gap: on a phone quer Back closes the picture first, the next one leaves. */
    @Test @Config(qualifiers = "w915dp-h412dp-land")
    fun backOnAPhoneQuerClosesThePictureFirst() {
        open()
        compose.onNodeWithTag(LiveTvListKeys.row(3)).performClick()
        waitFor(hasTestTag(LiveTvKeys.PICTURE))
        back()
        waitFor(hasTestTag(LiveTvListKeys.row(3)))
        compose.waitForIdle()
        assertFalse(exists(LiveTvKeys.PICTURE))
        assertEquals(1, player.stops)
        back()
        waitFor(hasText("start page"))
        compose.waitForIdle()
        assertTrue(player.released)
    }

    private fun barItem(word: Int) = androidx.compose.ui.test.hasAnyAncestor(hasTestTag(LiveTvKeys.BAR)) and
        (androidx.compose.ui.test.hasContentDescription(s(word)) or hasText(s(word))) and androidx.compose.ui.test.hasClickAction()

    /** 14.8: the targets of the bar replace each other; Back from each leaves «Fernsehen». */
    @Test @Config(qualifiers = PHONE)
    fun theTargetsDoNotStackAndBackLeaves() {
        open()
        waitFor(hasTestTag(RecordingsAreaKeys.SUMMARY))
        compose.onNode(barItem(com.slouchcat.core.strings.R.string.liveTv_recordings_title)).performClick()
        waitFor(hasTestTag(com.slouchcat.app.mobile.recordings.RecordingsPageKeys.LIST))
        assertFalse(exists(LiveTvListKeys.LIST))
        compose.onNode(barItem(com.slouchcat.core.strings.R.string.liveTv_title)).performClick()
        waitFor(hasTestTag(LiveTvListKeys.row(3)))
        compose.onNode(barItem(com.slouchcat.core.strings.R.string.liveTv_recordings_title)).performClick()
        waitFor(hasTestTag(com.slouchcat.app.mobile.recordings.RecordingsPageKeys.LIST))
        back()
        waitFor(hasText("start page"))
        compose.waitForIdle()
        assertFalse(exists(com.slouchcat.app.mobile.recordings.RecordingsPageKeys.LIST))
        assertFalse(exists(LiveTvListKeys.LIST))
    }

    /**
     * B4: a card of «Fertig» opens the details; Back returns to «Aufnahmen». A target of the bar from
     * the details replaces them and the page below: Back from «Fernsehen» then leaves.
     */
    @Test @Config(qualifiers = PHONE)
    fun aCardOpensTheDetailsAndTheBarReplacesThem() {
        val done = com.slouchcat.core.browse.testing.liveRecording(9)
        recordings.views[com.slouchcat.core.api.generated.models.LiveRecordingView.LiveRecordingViewLibrary] = mutableListOf(done)
        recordings.singles[done.id] = done
        open()
        waitFor(hasTestTag(RecordingsAreaKeys.SUMMARY))
        compose.onNode(barItem(com.slouchcat.core.strings.R.string.liveTv_recordings_title)).performClick()
        waitFor(hasTestTag(com.slouchcat.app.mobile.recordings.RecordingKeys.card(done.id)))
        compose.onNodeWithTag(com.slouchcat.app.mobile.recordings.RecordingKeys.card(done.id)).performClick()
        waitFor(hasTestTag(com.slouchcat.app.mobile.recordings.RecordingDetailKeys.INFO))
        assertTrue(recordings.calls.toString(), recordings.calls.contains("recording ${done.id}"))
        back()
        waitFor(hasTestTag(com.slouchcat.app.mobile.recordings.RecordingsPageKeys.LIST))
        compose.onNodeWithTag(com.slouchcat.app.mobile.recordings.RecordingKeys.card(done.id)).performClick()
        waitFor(hasTestTag(com.slouchcat.app.mobile.recordings.RecordingDetailKeys.INFO))
        compose.onNode(barItem(com.slouchcat.core.strings.R.string.liveTv_title)).performClick()
        waitFor(hasTestTag(LiveTvListKeys.row(3)))
        assertFalse(exists(com.slouchcat.app.mobile.recordings.RecordingDetailKeys.INFO))
        back()
        waitFor(hasText("start page"))
        compose.waitForIdle()
        assertFalse(exists(com.slouchcat.app.mobile.recordings.RecordingsPageKeys.LIST))
        assertFalse(exists(LiveTvListKeys.LIST))
    }

    /** B4: the card of a running recording in the area of «Fernsehen» opens its details above it; Back returns. */
    @Test @Config(qualifiers = PHONE)
    fun aRunningCardOpensItsDetails() {
        val running = com.slouchcat.core.browse.testing.liveRecording(1, com.slouchcat.core.api.generated.models.LiveRecordingState.LiveRecordingStateRecording, canEdit = false)
        recordings.singles["rec-1"] = running
        recordings.views[com.slouchcat.core.api.generated.models.LiveRecordingView.LiveRecordingViewRunning] = mutableListOf(running)
        open()
        waitFor(hasTestTag(RecordingsAreaKeys.SUMMARY))
        waitFor(hasTestTag(com.slouchcat.app.mobile.recordings.RecordingKeys.running("rec-1")))
        compose.onNodeWithTag(com.slouchcat.app.mobile.recordings.RecordingKeys.running("rec-1")).performClick()
        waitFor(hasTestTag(com.slouchcat.app.mobile.recordings.RecordingDetailKeys.INFO))
        back()
        waitFor(hasTestTag(LiveTvListKeys.row(3)))
    }

    /** «Programm» of the page «Aufnahmen» opens «Fernsehen» with the guide; Back closes the guide, the next one leaves. */
    @Test @Config(qualifiers = PHONE)
    fun theProgrammeTargetOpensTheGuide() {
        open()
        waitFor(hasTestTag(RecordingsAreaKeys.SUMMARY))
        compose.onNode(barItem(com.slouchcat.core.strings.R.string.liveTv_recordings_title)).performClick()
        waitFor(hasTestTag(com.slouchcat.app.mobile.recordings.RecordingsPageKeys.LIST))
        compose.onNode(barItem(com.slouchcat.core.strings.R.string.liveTv_programme)).performClick()
        waitFor(hasTestTag(LiveTvGuideKeys.GUIDE))
        assertFalse(exists(com.slouchcat.app.mobile.recordings.RecordingsPageKeys.LIST))
    }

    /**
     * N-3 of the web's design review: a message must be seen while the guide is open. The quota
     * refuses an order from the guide: the guide stays, the message stands over it, clear of the
     * system's navigation bar of [navigation] pixels where it shows; the order that works reads the marks of the guide again.
     */
    private fun checkTheMessageOverTheGuide(navigation: Int) {
        compose.runOnUiThread {
            val window = compose.activity.window
            androidx.core.view.WindowCompat.setDecorFitsSystemWindows(window, false)
            val insets = androidx.core.view.WindowInsetsCompat.Builder()
                .setInsets(androidx.core.view.WindowInsetsCompat.Type.navigationBars(), androidx.core.graphics.Insets.of(0, 0, 0, navigation))
                .build()
            androidx.core.view.ViewCompat.dispatchApplyWindowInsets(window.decorView, insets)
        }
        recordings.failures["create"] = ApiResult.Failed(409, "recording_quota_reached")
        fun order() {
            compose.onNodeWithTag(LiveTvGuideKeys.RECORD).performClick()
            waitFor(hasTestTag(RecordSheetKeys.SUBMIT))
            compose.onNodeWithTag(RecordSheetKeys.SUBMIT).performScrollTo().performClick()
            compose.waitForIdle()
        }
        order()
        val message = compose.onNode(hasText(s(com.slouchcat.core.strings.R.string.errors_code_recording_quota_reached)))
        message.assertIsDisplayed()
        compose.onNodeWithTag(LiveTvGuideKeys.GUIDE).assertIsDisplayed()
        val bottom = message.fetchSemanticsNode().boundsInRoot.bottom
        val root = compose.onAllNodes(androidx.compose.ui.test.isRoot()).fetchSemanticsNodes().maxOf { it.boundsInRoot.bottom }
        assertTrue("the message ends at $bottom, the bar starts at ${root - navigation}", bottom <= root - navigation)
        recordings.failures.clear()
        guideAsked.clear()
        order()
        assertTrue("the marks of the guide are read again", guideAsked.isNotEmpty())
    }

    @Test @Config(qualifiers = PHONE)
    fun aMessageShowsOverTheGuideOfThePage() {
        open()
        waitFor(hasTestTag(RecordingsAreaKeys.SUMMARY))
        compose.onNode(barItem(com.slouchcat.core.strings.R.string.liveTv_programme)).performClick()
        waitFor(hasTestTag(LiveTvGuideKeys.GUIDE))
        checkTheMessageOverTheGuide(navigation = 48)
    }

    /** The same over the live picture, quer: the page fills the screen without the frame of the app and hides the system's bars. */
    @Test @Config(qualifiers = "w915dp-h412dp-land")
    fun aMessageShowsOverTheGuideOverThePicture() {
        open()
        waitFor(hasTestTag(RecordingsAreaKeys.SUMMARY))
        compose.onNodeWithTag(LiveTvListKeys.row(7)).performClick()
        waitFor(hasTestTag(LiveTvKeys.PICTURE))
        compose.onAllNodes(androidx.compose.ui.test.hasContentDescription(s(com.slouchcat.core.strings.R.string.liveTv_guide)) or hasText(s(com.slouchcat.core.strings.R.string.liveTv_guide))).onFirst().performClick()
        waitFor(hasTestTag(LiveTvGuideKeys.GUIDE))
        checkTheMessageOverTheGuide(navigation = 0)
    }

    /** E-M23: a group chosen in the guide is the group of the list below it, too. */
    @Test @Config(qualifiers = PHONE)
    fun aGroupChosenInTheGuideIsTheGroupOfTheList() {
        open()
        waitFor(hasTestTag(RecordingsAreaKeys.SUMMARY))
        compose.onNode(barItem(com.slouchcat.core.strings.R.string.liveTv_programme)).performClick()
        waitFor(hasTestTag(LiveTvGuideKeys.row(3)))
        val news = LiveTvGroup.Named(NEWS.id, NEWS.name)
        compose.onNodeWithTag(LiveTvGuideKeys.group(news)).performClick()
        compose.waitForIdle()
        assertTrue(exists(LiveTvGuideKeys.row(7)))
        assertFalse(exists(LiveTvGuideKeys.row(3)))
        back()
        compose.waitForIdle()
        assertFalse(exists(LiveTvGuideKeys.GUIDE))
        compose.onNodeWithTag(LiveTvListKeys.group(news)).assertIsSelected()
        assertFalse(exists(LiveTvListKeys.row(3)))
    }

    /** E-M11: «Serie aufnehmen» at a running programme sets the rule and records the running episode. */
    @Test @Config(qualifiers = PHONE)
    fun theSeriesOfARunningProgrammeRecordsTheEpisodeToo() {
        open()
        waitFor(hasTestTag(RecordingsAreaKeys.SUMMARY))
        compose.onNodeWithTag(LiveTvListKeys.record(7)).performClick()
        waitFor(hasTestTag(RecordSheetKeys.SERIES))
        compose.onNodeWithTag(RecordSheetKeys.SERIES).performClick()
        compose.onNodeWithTag(RecordSheetKeys.SUBMIT).performClick()
        compose.waitForIdle()
        val rule = recordings.calls.indexOf("createRule 7")
        assertTrue(recordings.calls.toString(), rule >= 0 && recordings.calls.indexOf("create 7 instant=true") > rule)
    }

    /** H-b of the review of 7b: «Programm» from «Aufnahmen» shows the guide with «Programm» chosen in the bar; one Back leaves «Fernsehen». */
    @Test @Config(qualifiers = PHONE)
    fun theProgrammeTargetIsChosenAndOneBackLeaves() {
        open()
        waitFor(hasTestTag(RecordingsAreaKeys.SUMMARY))
        compose.onNode(barItem(com.slouchcat.core.strings.R.string.liveTv_recordings_title)).performClick()
        waitFor(hasTestTag(com.slouchcat.app.mobile.recordings.RecordingsPageKeys.LIST))
        compose.onNode(barItem(com.slouchcat.core.strings.R.string.liveTv_programme)).performClick()
        waitFor(hasTestTag(LiveTvGuideKeys.GUIDE))
        compose.onNode(barItem(com.slouchcat.core.strings.R.string.liveTv_programme)).assertIsSelected()
        back()
        waitFor(hasText("start page"))
        assertFalse(exists(LiveTvGuideKeys.GUIDE))
        assertFalse(exists(LiveTvListKeys.ROWS))
    }
}
