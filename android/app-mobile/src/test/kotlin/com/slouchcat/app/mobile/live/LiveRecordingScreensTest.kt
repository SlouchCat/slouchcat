package com.slouchcat.app.mobile.live

import androidx.compose.material3.SnackbarHostState
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.performSemanticsAction
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.unit.dp
import com.slouchcat.app.mobile.testing.reveal
import com.slouchcat.core.api.generated.models.LiveProfileRecordings
import com.slouchcat.core.api.generated.models.LiveProgrammeBrief
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingAllOfOwnedByOtherProfile
import com.slouchcat.core.api.generated.models.LiveRecordingBrief
import com.slouchcat.core.api.generated.models.LiveRecordingBriefProgress
import com.slouchcat.core.api.generated.models.LiveRecordingGap
import com.slouchcat.core.api.generated.models.LiveRecordingPageCounts
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRecordingUsage
import com.slouchcat.core.api.generated.models.LiveRecordingWarnings
import com.slouchcat.core.api.generated.models.LiveRetentionSuggestion
import com.slouchcat.core.api.generated.models.LiveWarning
import com.slouchcat.core.api.generated.models.LiveWarningKind
import com.slouchcat.core.browse.live.LiveClock
import com.slouchcat.core.browse.live.LiveDeleteQuestion
import com.slouchcat.core.browse.live.LiveGapSummary
import com.slouchcat.core.browse.live.LiveProfileOpen
import com.slouchcat.core.browse.live.LiveRecordingDetail
import com.slouchcat.core.browse.live.LiveRecordingFilter
import com.slouchcat.core.browse.live.LiveRecordingOrigin
import com.slouchcat.core.browse.live.LiveRecordingPlay
import com.slouchcat.core.browse.live.LiveRecordingsUi
import com.slouchcat.core.browse.live.LiveScheduledDay
import com.slouchcat.core.browse.live.LiveScheduledUi
import com.slouchcat.core.browse.live.deleteQuestion
import com.slouchcat.core.browse.live.playOffer
import com.slouchcat.core.browse.testing.brief
import com.slouchcat.core.browse.testing.testProgramme
import com.slouchcat.core.browse.testing.testRecording
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.Paged
import com.slouchcat.core.media.data.LiveRecordingSort
import com.slouchcat.core.player.RecordingPosition
import com.slouchcat.core.player.RecordingState
import com.slouchcat.core.strings.R
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import java.time.LocalDate
import java.time.ZoneId

private const val REC_NOW = 1_796_000_000_000L
private const val REC_MIN = 60_000L
private val REC_ZONE: ZoneId = ZoneId.of("Europe/Zurich")

private fun paged(rows: List<LiveRecordingBrief>) = Paged(if (rows.isEmpty()) Loadable.Empty else Loadable.Ready(rows), total = rows.size)

/**
 * LS-08 «Meine Aufnahmen» of the phone (concept 28 stage 5, `14` 3.8, rule 8, AK-L-296): every
 * control reachable and labelled at two widths and a large font; «Geplant (3)», the storage with
 * «fast voll», «Aufnahmen meiner Profile · Testkind», the filter with its numbers, «Läuft» on top
 * with «Beenden», «Fehlgeschlagen und nicht aufgenommen» closed until opened, «Entfernen» asks
 * LD-06; while choosing, the bar «… ausgewählt» opens LD-06 for the chosen ones.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveRecordingsScreenTest {
    @get:Rule
    val compose = createComposeRule()

    private val events = mutableListOf<String>()
    private val running = testRecording("r1", LiveRecordingState.RECORDING, start = REC_NOW - 20 * REC_MIN, minutes = 60, title = "Testlauf").brief()
    private val done = testRecording("r2", start = REC_NOW - 2 * 1440 * REC_MIN, title = "Testfilm", progress = LiveRecordingBriefProgress(positionMs = 10 * REC_MIN, watched = false)).brief()
    private val gaps = testRecording("r3", LiveRecordingState.INCOMPLETE, start = REC_NOW - 1440 * REC_MIN, title = "Testkrimi").brief()
    private val failed = testRecording(
        "r4",
        LiveRecordingState.FAILED,
        start = REC_NOW - 3 * 1440 * REC_MIN,
        title = "Testshow",
        bytes = null,
        failReason = LiveRecording.FailReason.QUOTA_FULL,
    ).brief()

    private fun recorder(choosing: Boolean) = object : LiveRecordingsEvents {
        override fun onTab(tab: LiveTab) { events += "tab:$tab" }
        override fun onOpen(row: LiveRecordingBrief) { events += "open:${row.id}" }
        override fun onPlay(row: LiveRecordingBrief) { events += "play:${row.id}" }
        override fun onScheduled() { events += "scheduled" }
        override fun onNew() { events += "new" }
        override fun onProfiles() { events += "profiles" }
        override fun onFilter(filter: LiveRecordingFilter) { events += "filter:$filter" }
        override fun onSort(sort: LiveRecordingSort) { events += "sort:$sort" }
        override fun onChoose() { events += "choose" }
        override fun onToggle(id: String) { events += "toggle:$id" }
        override fun chosenQuestion(): LiveDeleteQuestion = deleteQuestion(if (choosing) listOf(done, gaps) else emptyList())
        override fun onDelete(question: LiveDeleteQuestion) { events += "delete:${question.ids.joinToString(",")}" }
        override fun onStop(row: LiveRecordingBrief) { events += "stop:${row.id}" }
        override fun onMore() { events += "more" }
        override fun onMoreFailed() { events += "moreFailed" }
        override fun onRetry() { events += "retry" }
        override fun onGuide() { events += "guide" }
    }

    private fun ui(choosing: Boolean = false) = LiveRecordingsUi(
        counts = LiveRecordingPageCounts(all = 2, recording = 1, completed = 1, incomplete = 1, failed = 1),
        usage = LiveRecordingUsage(quotaBytes = 20_000_000_000, ownBytes = 18_500_000_000, otherProfilesBytes = 500_000_000, freeBytes = 1_000_000_000),
        scheduled = 3,
        profiles = listOf(LiveProfileRecordings(profileId = 5, name = "Testkind", count = 2, bytes = 1_000_000_000, scheduled = 1)),
        choosing = choosing,
        chosen = if (choosing) setOf("r2", "r3") else emptySet(),
    )

    private fun show(choosing: Boolean = false) {
        compose.setContent {
            SlouchcatTheme {
                ProvideLiveClock(LiveClock(now = { REC_NOW }, zone = { REC_ZONE })) {
                    LiveRecordingsScreen(ui(choosing), paged(listOf(running)), paged(listOf(done, gaps)), paged(listOf(failed)), null, recorder(choosing), guide = true, snackbar = SnackbarHostState())
                }
            }
        }
    }

    private fun page() {
        show()
        compose.assertControlsThroughTheList()
        compose.onNode(hasText(s(R.string.live_recordings_scheduledCount, "3")) and hasClickAction()).assertExists()
        compose.onNode(hasText(s(R.string.live_recordings_usage_nearlyTitle), substring = true), useUnmergedTree = true).assertExists()
        compose.reach(hasText(s(R.string.live_recordings_profilesLink))).assertExists()
        compose.reveal(compose.onNode(hasText(s(R.string.live_recordings_filter_failed) + " 1") and hasClickAction())).assertExists()
        compose.reach(hasTestTag(LiveRecordingsKeys.stop("r1"))).performClick()
        // «Aufnahme beenden» asks first (LD-06, review M2): nothing stops before «Nur stoppen».
        assertTrue(events.isEmpty())
        compose.onNodeWithTag(LiveRecordingSheetKeys.STOP_ONLY).performClick()
        // The failed ones are closed: no «Entfernen» until the section opens.
        assertTrue(compose.onAllNodes(hasTestTag(LiveRecordingsKeys.remove("r4"))).fetchSemanticsNodes().isEmpty())
        compose.reach(hasTestTag(LiveRecordingsKeys.FAILED)).performClick()
        compose.reach(hasText(s(R.string.live_recordings_fail_quota_full))).assertExists()
        compose.reach(hasTestTag(LiveRecordingsKeys.remove("r4"))).performClick()
        compose.onNodeWithTag(LiveRecordingSheetKeys.SUBMIT).performClick()
        compose.reach(hasTestTag(LiveRecordingKeys.play("r2"))).performClick()
        assertEquals(listOf("stop:r1", "delete:r4", "play:r2"), events)
    }

    @Test @Config(qualifiers = PHONE)
    fun recordingsPhone() = page()

    @Test @Config(qualifiers = TABLET)
    fun recordingsTablet() = page()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun recordingsPhoneLargeFont() = page()

    @Test @Config(qualifiers = PHONE)
    fun choosingDeletesTheChosenOnesAfterTheQuestion() {
        show(choosing = true)
        compose.assertControlsThroughTheList()
        compose.onNodeWithTag(LiveRecordingsKeys.BULK).assertExists()
        compose.onNodeWithTag(LiveRecordingsKeys.BULK_DELETE).performClick()
        compose.onNodeWithTag(LiveRecordingSheetKeys.SUBMIT).performClick()
        assertEquals(listOf("delete:r2,r3"), events)
    }
}

/**
 * LS-09 «Aufnahme-Detail» of the phone (`14` 3.9, rule 8): «Weiter ab 10:00» and «Von vorne»,
 * «Aufbewahrung» (LD-11), «Löschen» (LD-06), the gaps in words and on the line, the switch to a
 * fallback source; a running one «Aufnahme beenden» and LD-06 with «Nur stoppen»; another
 * profile's recording without the own «Live-TV»: no «Abspielen» and the sentence why.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveRecordingScreenTest {
    @get:Rule
    val compose = createComposeRule()

    private val events = mutableListOf<String>()
    private val recorder = object : LiveRecordingEvents {
        override fun onBack() { events += "back" }
        override fun onPlay(from: String) { events += "play:$from" }
        override fun onStop() { events += "stop" }
        override fun onStopAndDelete() { events += "stopAndDelete" }
        override fun onDelete() { events += "delete" }
        override fun onRetention(choice: LiveRetentionSuggestion) { events += "retention:${choice.value}" }
        override fun onExtend() { events += "extend" }
        override fun onRetry() { events += "retry" }
    }

    private fun detail(r: LiveRecording) = LiveRecordingDetail(
        recording = r,
        gaps = LiveGapSummary.of(r.gaps, REC_NOW),
        lost = r.gaps.filter { it.reason != LiveRecordingGap.Reason.SOURCE_SWITCHED },
        switches = r.gaps.filter { it.reason == LiveRecordingGap.Reason.SOURCE_SWITCHED }.map { it.from },
        play = r.playOffer(),
        origin = LiveRecordingOrigin(r.kind, r.createdAt),
    )

    private fun show(r: LiveRecording, canPlay: Boolean = true) {
        compose.setContent { SlouchcatTheme { ProvideLiveClock(LiveClock(now = { REC_NOW }, zone = { REC_ZONE })) { LiveRecordingScreen(Loadable.Ready(detail(r)), busy = false, server = null, events = recorder, canPlay = canPlay) } } }
    }

    private val start = REC_NOW - 1440 * REC_MIN
    private val incomplete = testRecording(
        "r9",
        LiveRecordingState.INCOMPLETE,
        start = start,
        minutes = 90,
        title = "Testkrimi",
        progress = LiveRecordingBriefProgress(positionMs = 10 * REC_MIN, watched = false),
        gaps = listOf(
            LiveRecordingGap(from = start + 20 * REC_MIN, reason = LiveRecordingGap.Reason.SOURCE_UNREACHABLE, to = start + 23 * REC_MIN),
            LiveRecordingGap(from = start + 40 * REC_MIN, reason = LiveRecordingGap.Reason.SOURCE_SWITCHED, to = start + 40 * REC_MIN),
        ),
    )

    private fun page() {
        show(incomplete)
        compose.assertControlsThroughTheList()
        compose.reach(hasText(s(R.string.live_recordings_detail_switched, clock(start + 40 * REC_MIN)))).assertExists()
        compose.reach(hasText(s(R.string.live_recordings_gapAt, clock(start + 20 * REC_MIN), clock(start + 23 * REC_MIN), s(R.string.live_recordings_gapReason_source_unreachable)))).assertExists()
        compose.reach(hasTestTag(LiveRecordingDetailKeys.TIMELINE)).assertExists()
        compose.reach(hasTestTag(LiveRecordingDetailKeys.PLAY)).performClick()
        compose.reach(hasTestTag(LiveRecordingDetailKeys.FROM_START)).performClick()
        compose.reach(hasTestTag(LiveRecordingDetailKeys.RETENTION)).performClick()
        compose.onNodeWithTag(LiveRecordingSheetKeys.retention(LiveRetentionSuggestion._30)).performClick()
        compose.onNodeWithTag(LiveRecordingSheetKeys.SUBMIT).performClick()
        compose.reach(hasTestTag(LiveRecordingDetailKeys.DELETE)).performClick()
        compose.onNodeWithTag(LiveRecordingSheetKeys.SUBMIT).performClick()
        assertEquals(listOf("play:resume", "play:start", "retention:30", "delete"), events)
    }

    @Test @Config(qualifiers = PHONE)
    fun detailPhone() = page()

    @Test @Config(qualifiers = TABLET)
    fun detailTablet() = page()

    @Test @Config(qualifiers = PHONE)
    fun aRunningOneStopsOrStopsAndDeletes() {
        show(testRecording("r5", LiveRecordingState.RECORDING, start = REC_NOW - 10 * REC_MIN, title = "Testlauf"))
        compose.assertControlsThroughTheList()
        compose.reach(hasTestTag(LiveRecordingDetailKeys.DELETE)).performClick()
        compose.onNodeWithTag(LiveRecordingSheetKeys.STOP_ONLY).performClick()
        compose.reach(hasTestTag(LiveRecordingDetailKeys.STOP)).performClick()
        // «Aufnahme beenden» asks first (LD-06, review M2).
        assertEquals(listOf("stop"), events)
        compose.onNodeWithTag(LiveRecordingSheetKeys.STOP_ONLY).performClick()
        assertEquals(listOf("stop", "stop"), events)
    }

    @Test @Config(qualifiers = PHONE)
    fun anotherProfilesRecordingWithoutTheOwnLiveTvDoesNotPlay() {
        show(testRecording("r6", owner = LiveRecordingAllOfOwnedByOtherProfile(profileId = 5, profileName = "Testkind"), start = start), canPlay = false)
        compose.assertControlsThroughTheList()
        assertTrue(compose.onAllNodes(hasTestTag(LiveRecordingDetailKeys.PLAY)).fetchSemanticsNodes().isEmpty())
        compose.onNode(hasText(s(R.string.live_recordings_profiles_noPlay), substring = true), useUnmergedTree = true).assertExists()
        compose.reach(hasTestTag(LiveRecordingDetailKeys.DELETE)).performClick()
        compose.onNode(hasText(s(R.string.live_recordings_delete_owner, "Testkind")), useUnmergedTree = true).assertExists()
    }
}

/**
 * LS-11 «Geplant» and LS-12 «Konflikte und Warnungen» of the phone (`14` 3.11, 3.12, rule 8):
 * appointments as cards by day with «Ändern» and «Abbrechen» (LD-06 «Nicht aufnehmen»), the
 * notice of the warnings; the warnings with their actions («OK» of a note, «Sendung wählen …»
 * with the candidates, «Anderen Sender wählen», «Aufnahmen aufräumen»).
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveScheduledScreenTest {
    @get:Rule
    val compose = createComposeRule()

    private val events = mutableListOf<String>()
    private val later = testRecording("a1", LiveRecordingState.SCHEDULED, start = REC_NOW + 60 * REC_MIN, title = "Testplan").brief()
    private val soon = testRecording("a2", LiveRecordingState.SCHEDULED, start = REC_NOW + 5 * REC_MIN, title = "Testbald", preMinutes = 0).brief()

    private fun scheduled() {
        val day = LocalDate.ofInstant(java.time.Instant.ofEpochMilli(REC_NOW), REC_ZONE)
        compose.setContent {
            SlouchcatTheme {
                ProvideLiveClock(LiveClock(now = { REC_NOW }, zone = { REC_ZONE })) {
                    LiveScheduledScreen(
                        LiveScheduledUi(days = Loadable.Ready(listOf(LiveScheduledDay(day, listOf(soon, later)))), total = 2, warned = 1),
                        object : LiveScheduledEvents {
                            override fun onTab(tab: LiveTab) { events += "tab:$tab" }
                            override fun onChange(row: LiveRecordingBrief) { events += "change:${row.id}" }
                            override fun onCancel(row: LiveRecordingBrief) { events += "cancel:${row.id}" }
                            override fun onNew() { events += "new" }
                            override fun onWarnings() { events += "warnings" }
                            override fun onMore() { events += "more" }
                            override fun onRetry() { events += "retry" }
                            override fun onGuide() { events += "guide" }
                        },
                        guide = true,
                    )
                }
            }
        }
        compose.assertControlsThroughTheList()
        compose.onNode(hasText(pluralOf(R.plurals.live_recordings_scheduled_warned, 1)), useUnmergedTree = true).assertExists()
        compose.reach(hasTestTag(LiveScheduledKeys.WARNED)).performClick()
        compose.reach(hasTestTag(LiveScheduledKeys.change("a1"))).performClick()
        compose.reach(hasTestTag(LiveScheduledKeys.cancel("a1"))).performClick()
        compose.onNode(hasText(s(R.string.live_recordings_delete_notRecord)) and hasClickAction()).performClick()
        compose.reach(hasTestTag(LiveScheduledKeys.NEW)).performClick()
        assertEquals(listOf("warnings", "change:a1", "cancel:a1", "new"), events)
    }

    @Test @Config(qualifiers = PHONE)
    fun scheduledPhone() = scheduled()

    @Test @Config(qualifiers = TABLET)
    fun scheduledTablet() = scheduled()

    private fun warnings() {
        val unclear = later.copy(id = "w1", matchState = LiveRecordingBrief.MatchState.AMBIGUOUS)
        val overlap = soon.copy(id = "w2")
        val gone = later.copy(id = "w3", title = "Testweg")
        val candidate: LiveProgrammeBrief = testProgramme(1, REC_NOW + 90 * REC_MIN, title = "Testkandidat")
        val list = listOf(
            LiveRecordingWarnings(unclear, listOf(LiveWarning(kind = LiveWarningKind.QUOTA, severity = LiveWarning.Severity.WARNING, freeBytes = 3_100_000_000, neededBytes = 6_400_000_000))),
            LiveRecordingWarnings(overlap, listOf(LiveWarning(kind = LiveWarningKind.OVERLAP, severity = LiveWarning.Severity.INFO))),
            LiveRecordingWarnings(gone, listOf(LiveWarning(kind = LiveWarningKind.CHANNEL_GONE, severity = LiveWarning.Severity.DANGER))),
        )
        compose.setContent {
            SlouchcatTheme {
                ProvideLiveClock(LiveClock(now = { REC_NOW }, zone = { REC_ZONE })) {
                    LiveWarningsScreen(
                        Loadable.Ready(list),
                        mapOf("w1" to listOf(candidate)),
                        object : LiveWarningsEvents {
                            override fun onBack() { events += "back" }
                            override fun onAcknowledge(row: LiveRecordingBrief, kinds: List<LiveWarningKind>) { events += "ok:${row.id}:${kinds.joinToString()}" }
                            override fun onCandidates(row: LiveRecordingBrief) { events += "candidates:${row.id}" }
                            override fun onChoose(row: LiveRecordingBrief, ref: String) { events += "choose:${row.id}:$ref" }
                            override fun onCancel(row: LiveRecordingBrief) { events += "cancel:${row.id}" }
                            override fun onOtherChannel(row: LiveRecordingBrief) { events += "other:${row.id}" }
                            override fun onTidy() { events += "tidy" }
                            override fun onScheduled() { events += "scheduled" }
                            override fun onRetry() { events += "retry" }
                        },
                    )
                }
            }
        }
        compose.assertControlsThroughTheList()
        compose.onNode(hasText(s(R.string.live_recordings_warning_quotaBytes, "3.1\u00a0GB", "6.4\u00a0GB"), substring = true), useUnmergedTree = true).assertExists()
        compose.reach(hasTestTag(LiveWarningsKeys.tidy("w1"))).performClick()
        compose.reach(hasTestTag(LiveWarningsKeys.choose("w1"))).performClick()
        compose.onNodeWithTag(LiveWarningsKeys.candidate(candidate.ref)).performClick()
        compose.reach(hasTestTag(LiveWarningsKeys.ok("w2"))).performClick()
        compose.reach(hasTestTag(LiveWarningsKeys.other("w3"))).performClick()
        assertEquals(listOf("tidy", "candidates:w1", "choose:w1:${candidate.ref}", "ok:w2:overlap", "other:w3"), events)
    }

    @Test @Config(qualifiers = PHONE)
    fun warningsPhone() = warnings()

    @Test @Config(qualifiers = TABLET)
    fun warningsTablet() = warnings()
}

/**
 * LS-14 «Aufnahmen meiner Profile» (`14` 3.14, rule 8, A-12): a closed section per profile with
 * its summary; open, its recordings with «Abspielen» and «Löschen» (LD-06 names the profile), its
 * appointments only to read; without the own «Live-TV» no «Abspielen» and the sentence why.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveProfileRecordingsScreenTest {
    @get:Rule
    val compose = createComposeRule()

    private val events = mutableListOf<String>()
    private val kid = LiveProfileRecordings(profileId = 5, name = "Testkind", count = 1, bytes = 1_000_000_000, scheduled = 1)
    private val row = testRecording("k1", start = REC_NOW - 1440 * REC_MIN, title = "Testkinderfilm").brief()
    private val plan = testRecording("k2", LiveRecordingState.SCHEDULED, start = REC_NOW + 1440 * REC_MIN, title = "Testplan").brief()

    private fun show(canPlay: Boolean, opened: Boolean) {
        val open = if (opened) mapOf(5L to LiveProfileOpen(Loadable.Ready(listOf(row)), if (canPlay) Loadable.Ready(listOf(plan)) else null)) else emptyMap()
        compose.setContent {
            SlouchcatTheme {
                ProvideLiveClock(LiveClock(now = { REC_NOW }, zone = { REC_ZONE })) {
                    LiveProfileRecordingsScreen(
                        Loadable.Ready(listOf(kid)),
                        open,
                        LiveRecordingUsage(quotaBytes = 20_000_000_000, ownBytes = 1_000_000_000, otherProfilesBytes = 1_000_000_000, freeBytes = 18_000_000_000),
                        canPlay,
                        null,
                        object : LiveProfileRecordingsEvents {
                            override fun onBack() { events += "back" }
                            override fun onOpen(profileId: Long) { events += "open:$profileId" }
                            override fun onPlay(row: LiveRecordingBrief) { events += "play:${row.id}" }
                            override fun onDelete(row: LiveRecordingBrief) { events += "delete:${row.id}" }
                            override fun onRetry() { events += "retry" }
                        },
                    )
                }
            }
        }
    }

    private fun page() {
        show(canPlay = true, opened = true)
        compose.assertControlsThroughTheList()
        compose.reach(hasText(s(R.string.live_recordings_profiles_readOnly, "Testkind"))).assertExists()
        compose.reach(hasTestTag(LiveProfileRecordingsKeys.scheduled("k2"))).assertExists()
        compose.reach(hasTestTag(LiveRecordingKeys.play("k1"))).performClick()
        compose.reach(hasTestTag(LiveRecordingKeys.delete("k1"))).performClick()
        compose.onNode(hasText(s(R.string.live_recordings_delete_owner, "Testkind")), useUnmergedTree = true).assertExists()
        compose.onNodeWithTag(LiveRecordingSheetKeys.SUBMIT).performClick()
        compose.reach(hasTestTag(LiveProfileRecordingsKeys.profile(5))).performClick()
        assertEquals(listOf("play:k1", "delete:k1", "open:5"), events)
    }

    @Test @Config(qualifiers = PHONE)
    fun profilesPhone() = page()

    @Test @Config(qualifiers = TABLET)
    fun profilesTablet() = page()

    @Test @Config(qualifiers = PHONE)
    fun withoutTheOwnLiveTvListAndDeleteOnly() {
        show(canPlay = false, opened = true)
        compose.assertControlsThroughTheList()
        compose.onNodeWithTag(LiveProfileRecordingsKeys.NO_PLAY).assertExists()
        assertTrue(compose.onAllNodes(hasTestTag(LiveRecordingKeys.play("k1"))).fetchSemanticsNodes().isEmpty())
        assertTrue(compose.onAllNodes(hasTestTag(LiveProfileRecordingsKeys.scheduled("k2"))).fetchSemanticsNodes().isEmpty())
        compose.reach(hasTestTag(LiveRecordingKeys.delete("k1"))).assertExists()
    }
}

/**
 * LS-10 «Aufnahme-Player» of the phone (`14` 3.10, rule 8): −10 · ❚❚ · +10, the line of the
 * recording as a slider, «Aufnahme läuft · Zum aktuellen Stand» while it grows, «Details» and the
 * tracks; upright and across, every control labelled and 48 dp.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveRecordingPlayerScreenTest {
    @get:Rule
    val compose = createComposeRule()

    private val events = mutableListOf<String>()
    private val recording = testRecording(
        "p1",
        LiveRecordingState.RECORDING,
        start = REC_NOW - 30 * REC_MIN,
        minutes = 60,
        title = "Testlauf",
        gaps = listOf(LiveRecordingGap(from = REC_NOW - 20 * REC_MIN, reason = LiveRecordingGap.Reason.SOURCE_UNREACHABLE, to = REC_NOW - 18 * REC_MIN)),
    )

    private fun page() {
        compose.setContent {
            SlouchcatTheme {
                ProvideLiveClock(LiveClock(now = { REC_NOW }, zone = { REC_ZONE })) {
                    LiveRecordingPlayerScreen(
                        Loadable.Ready(recording),
                        RecordingState(recording = recording, picture = true, playing = true, wantsToPlay = true, growing = true),
                        object : LiveRecordingPlayerEvents {
                            override fun onBack() { events += "back" }
                            override fun onTogglePause() { events += "pause" }
                            override fun onSeekBy(seconds: Int) { events += "by:$seconds" }
                            override fun onSeekTo(positionMs: Long) { events += "to" }
                            override fun onToEdge() { events += "edge" }
                            override fun onAudio(index: Int) { events += "audio:$index" }
                            override fun onText(index: Int?) { events += "text:$index" }
                            override fun onDetails() { events += "details" }
                            override fun onRetry() { events += "retry" }
                            override fun position() = RecordingPosition(positionMs = 5 * REC_MIN, durationMs = 28 * REC_MIN, dateMs = null)
                        },
                        screenReader = true,
                    )
                }
            }
        }
        compose.waitUntil(5_000) { compose.onAllNodes(hasTestTag(LiveRecordingPlayerKeys.EDGE)).fetchSemanticsNodes().isNotEmpty() }
        compose.assertControlsThroughTheList()
        compose.onNodeWithTag(LiveRecordingPlayerKeys.GAP, useUnmergedTree = true).assertExists()
        compose.onNodeWithTag(LiveRecordingPlayerKeys.BACK10).performClick()
        compose.onNodeWithTag(LiveRecordingPlayerKeys.PAUSE).performClick()
        compose.onNodeWithTag(LiveRecordingPlayerKeys.EDGE).performClick()
        compose.onNode(hasContentDescription(s(R.string.common_back)) and hasClickAction()).performClick()
        assertEquals(listOf("by:-10", "pause", "edge", "back"), events)
    }

    @Test @Config(qualifiers = PHONE)
    fun playerPhone() = page()

    @Test @Config(qualifiers = TABLET)
    fun playerAcross() = page()
}

/** A time of day as the pages write it. */
private fun clock(ms: Long): String {
    val format = android.text.format.DateFormat.getTimeFormat(androidx.test.core.app.ApplicationProvider.getApplicationContext())
    format.timeZone = java.util.TimeZone.getTimeZone(REC_ZONE)
    return format.format(java.util.Date(ms))
}

private val pageScroll = androidx.compose.ui.test.SemanticsMatcher.keyIsDefined(androidx.compose.ui.semantics.SemanticsProperties.VerticalScrollAxisRange) and
    androidx.compose.ui.test.SemanticsMatcher.keyIsDefined(androidx.compose.ui.semantics.SemanticsActions.ScrollBy)

/**
 * Rule 8 on a page with a lazy list (the recordings): from the top to the end in steps of half a
 * screen, every control shown whole has a name and a tap target of 48 × 48 dp; a control the list
 * clipped is checked on the next step, where it is whole.
 */
internal fun androidx.compose.ui.test.junit4.ComposeTestRule.assertControlsThroughTheList() {
    val matcher = hasClickAction() or androidx.compose.ui.test.hasSetTextAction()
    var checked = 0
    repeat(MAX_STEPS) {
        waitForIdle()
        for (node in onAllNodes(matcher).fetchSemanticsNodes()) {
            val config = node.config
            val label = buildList {
                config.getOrNull(androidx.compose.ui.semantics.SemanticsProperties.ContentDescription)?.let { addAll(it) }
                config.getOrNull(androidx.compose.ui.semantics.SemanticsProperties.Text)?.let { texts -> addAll(texts.map { it.text }) }
            }.filter { it.isNotBlank() }
            assertTrue("control without a label: $config", label.isNotEmpty())
            val shown = node.boundsInRoot
            // Clipped by the list's edge: it is checked where it is whole.
            if (shown.height < node.size.height - 1f || shown.width < node.size.width - 1f) continue
            val bounds = node.touchBoundsInRoot
            with(density) {
                val minimum = 48.dp.toPx() - 0.5f
                assertTrue("«${label.first()}» is ${bounds.width.toDp()} wide", bounds.width >= minimum)
                assertTrue("«${label.first()}» is ${bounds.height.toDp()} high", bounds.height >= minimum)
            }
            checked++
        }
        val pages = onAllNodes(pageScroll).fetchSemanticsNodes()
        val page = pages.indices.maxByOrNull { pages[it].size.height } ?: return@repeat
        val range = pages[page].config[androidx.compose.ui.semantics.SemanticsProperties.VerticalScrollAxisRange]
        if (range.value() >= range.maxValue() - 1f) {
            assertTrue("no control on the screen", checked > 0)
            onAllNodes(pageScroll)[page].performSemanticsAction(androidx.compose.ui.semantics.SemanticsActions.ScrollBy) { it(0f, -100_000f) }
            waitForIdle()
            return
        }
        onAllNodes(pageScroll)[page].performSemanticsAction(androidx.compose.ui.semantics.SemanticsActions.ScrollBy) { it(0f, pages[page].size.height / 2f) }
    }
    assertTrue("no control on the screen", checked > 0)
}

private const val MAX_STEPS = 40

/**
 * The node of [matcher], brought into view: the page's list scrolls to it (a lazy list composes
 * what it shows only), then it is moved to the middle.
 */
internal fun androidx.compose.ui.test.junit4.ComposeTestRule.reach(matcher: androidx.compose.ui.test.SemanticsMatcher): androidx.compose.ui.test.SemanticsNodeInteraction {
    val pages = onAllNodes(pageScroll).fetchSemanticsNodes()
    val page = pages.indices.maxByOrNull { pages[it].size.height }
    if (page != null && onAllNodes(matcher, useUnmergedTree = true).fetchSemanticsNodes().isEmpty()) {
        runCatching { onAllNodes(pageScroll)[page].performScrollToNode(matcher) }
    }
    val node = if (onAllNodes(matcher).fetchSemanticsNodes().isNotEmpty()) onNode(matcher) else onNode(matcher, useUnmergedTree = true)
    return reveal(node)
}

/**
 * LS-06 «Sendungsdetails» with stage 5 (`14` 3.6, rule 8): «Aufnehmen» when the server offers it
 * (`actions.record`), «Aufnahme geplant» filled for the own appointment; nothing on a server or a
 * profile without recordings.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveProgrammeRecordTest {
    @get:Rule
    val compose = createComposeRule()

    private val marks = mutableListOf<String>()

    private fun programme(record: Boolean?, planned: Boolean) = com.slouchcat.core.api.generated.models.LiveProgramme(
        ref = "1-1-aa",
        title = "Testsendung",
        start = REC_NOW + 60 * REC_MIN,
        stop = REC_NOW + 90 * REC_MIN,
        channel = com.slouchcat.core.browse.testing.testChannel(1),
        state = com.slouchcat.core.api.generated.models.LiveProgramme.State.UPCOMING,
        actions = com.slouchcat.core.api.generated.models.LiveProgrammeAllOfActions(watch = false, remind = true, record = record),
        mine = if (planned) com.slouchcat.core.api.generated.models.LiveProgrammeAllOfMine(recordingId = "x1", recordingState = LiveRecordingState.SCHEDULED) else null,
    )

    private fun show(p: com.slouchcat.core.api.generated.models.LiveProgramme) {
        compose.setContent {
            SlouchcatTheme {
                ProvideLiveClock(LiveClock(now = { REC_NOW }, zone = { REC_ZONE })) {
                    LiveProgrammeScreen(Loadable.Ready(p), lead = null, busy = false, server = null, events = object : LiveProgrammeEvents {
                        override fun onBack() = Unit
                        override fun onMenu(ref: String) = Unit
                        override fun onGuide() = Unit
                        override fun onWatch(channel: com.slouchcat.core.api.generated.models.LiveChannel) = Unit
                        override fun onDetails(ref: String) = Unit
                        override fun onChannelProgramme(channel: com.slouchcat.core.api.generated.models.LiveChannel) = Unit
                        override fun onRemind(lead: com.slouchcat.core.api.generated.models.LiveReminderLead) = Unit
                        override fun onForget() = Unit
                        override fun onRetry() = Unit
                        override fun onRecord(programme: com.slouchcat.core.api.generated.models.LiveProgramme, mark: com.slouchcat.core.browse.live.LiveRecordMark) {
                            marks += mark.toString()
                        }
                    })
                }
            }
        }
    }

    private fun record() {
        show(programme(record = true, planned = false))
        compose.assertControlsThroughTheList()
        compose.reach(hasTestTag(ProgrammeKeys.RECORD)).assertExists()
        compose.onNode(hasText(s(R.string.live_rec_record)) and hasClickAction()).performClick()
        assertEquals(listOf("Record"), marks)
    }

    @Test @Config(qualifiers = PHONE)
    fun recordPhone() = record()

    @Test @Config(qualifiers = TABLET)
    fun recordTablet() = record()

    @Test @Config(qualifiers = PHONE)
    fun theOwnAppointmentIsPlanned() {
        show(programme(record = false, planned = true))
        compose.onNode(hasText(s(R.string.live_rec_scheduled)) and hasClickAction()).performClick()
        assertEquals(listOf("Planned(recordingId=x1)"), marks)
    }

    @Test @Config(qualifiers = PHONE)
    fun withoutTheOfferThereIsNoButton() {
        show(programme(record = null, planned = false))
        compose.waitForIdle()
        assertTrue(compose.onAllNodes(hasTestTag(ProgrammeKeys.RECORD)).fetchSemanticsNodes().isEmpty())
    }
}
