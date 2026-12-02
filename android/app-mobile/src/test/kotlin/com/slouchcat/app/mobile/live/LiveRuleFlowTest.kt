package com.slouchcat.app.mobile.live

import android.content.Context
import androidx.activity.ComponentActivity
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isHeading
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.test.core.app.ApplicationProvider
import com.slouchcat.app.mobile.AppGraph
import com.slouchcat.app.mobile.navigation.SlouchcatNavHost
import com.slouchcat.app.mobile.testing.reveal
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveRecordingKind
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRights
import com.slouchcat.core.api.generated.models.LiveRuleKind
import com.slouchcat.core.browse.testing.EMAIL
import com.slouchcat.core.browse.testing.FakeAccounts
import com.slouchcat.core.browse.testing.FakeLibraries
import com.slouchcat.core.browse.testing.FakeLive
import com.slouchcat.core.browse.testing.FakeLiveRecordings
import com.slouchcat.core.browse.testing.FakeLiveRules
import com.slouchcat.core.browse.testing.FakeServers
import com.slouchcat.core.browse.testing.FakeTokens
import com.slouchcat.core.browse.testing.HTTPS_SERVER
import com.slouchcat.core.browse.testing.PRIMARY
import com.slouchcat.core.browse.testing.sessionInfo
import com.slouchcat.core.browse.testing.testProgramme
import com.slouchcat.core.browse.testing.testRecording
import com.slouchcat.core.browse.testing.testRule
import com.slouchcat.core.media.data.LiveRepository
import com.slouchcat.core.media.data.LiveRuleEnd
import com.slouchcat.core.player.testing.FakeEngine
import com.slouchcat.core.player.testing.FakeLiveServer
import com.slouchcat.core.player.testing.FakeRecordingServer
import com.slouchcat.core.session.StoredCredentials
import com.slouchcat.core.strings.R
import okhttp3.HttpUrl
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper
import java.util.concurrent.TimeUnit

/**
 * The series and recurring recordings in the real shell of the phone app (concept 28 stage 6,
 * `14` 3.6, 3.11, 5.2, 5.3, 5.6; rule 8, AK-L-296, AK-L-292): LS-11 with the chips «Termine ·
 * Serien · Wiederkehrend», «Ändern» of a series (LD-02), «Beenden» with its recordings (LD-06),
 * «Abbrechen» of an appointment of a rule leaves it out, «Neue Aufnahme» of the recurring tab and
 * LD-03 «Wiederholen»; LS-06 «Serie aufnehmen» and the link of LD-01; Back leaves LS-11 at once,
 * then the area and the app. On a server before 1.53.0 (the rules answer 404) LS-11 has no chips.
 * The server is a fake.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveRuleFlowTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private val context = ApplicationProvider.getApplicationContext<Context>()
    private val now = System.currentTimeMillis()
    private val programme = testProgramme(1, now + 30 * 60_000L, 45, "Testserie Beta")
    private val live = FakeLive().apply {
        guideKnown = true
        this.now = this@LiveRuleFlowTest.now
        programmes = mutableMapOf(1L to listOf(programme))
    }

    /** The guide with the offers of stage 6 (`actions.record`, `actions.recordSeries`). */
    private val offering = object : LiveRepository by live {
        override suspend fun programme(server: HttpUrl, ref: String): ApiResult<LiveProgramme> = when (val answer = live.programme(server, ref)) {
            is ApiResult.Ok -> ApiResult.Ok(answer.value.copy(actions = answer.value.actions.copy(record = true, recordSeries = seriesOffered)))
            else -> answer
        }
    }
    private var seriesOffered = true
    private val recordings = FakeLiveRecordings(
        rows = mutableListOf(
            testRecording("r1", start = now - 2 * DAY, title = "Testfilm"),
            testRecording("u1", LiveRecordingState.SCHEDULED, kind = LiveRecordingKind.RULE, start = now + DAY, title = "Testserie s1", ruleId = "s1", ruleKind = LiveRuleKind.SERIES, ruleName = "Testserie s1"),
        ),
        now = now,
    )
    private val rules = FakeLiveRules(
        rules = mutableListOf(testRule("s1", recordings = 2), testRule("w1", kind = LiveRuleKind.RECURRING)),
        recordings = recordings,
        now = now,
    ).apply { titles[programme.ref] = programme.title }

    private val feature = LiveTvFeature(
        repository = { offering },
        server = { FakeLiveServer() },
        engine = { _, _ -> FakeEngine { 0 } },
        rights = { { ApiResult.Ok(sessionInfo().copy(live = LiveRights(tv = true, recordings = true, profileRecordings = true))) } },
        capabilities = { _, _ -> { null } },
        recordings = { recordings },
        recordingServer = { FakeRecordingServer() },
        rules = { rules },
    )

    private val graph by lazy {
        AppGraph(
            context,
            features = listOf(LiveTestHome, feature),
            serverStore = FakeServers(HTTPS_SERVER),
            tokenStore = FakeTokens(StoredCredentials("token", "device-1")),
            accountStore = FakeAccounts(EMAIL, PRIMARY),
            librariesRepository = FakeLibraries(ApiResult.Ok(emptyList())),
        )
    }

    private fun waitFor(matcher: SemanticsMatcher) =
        compose.waitUntil(10_000) { compose.onAllNodes(matcher).fetchSemanticsNodes().isNotEmpty() }

    private fun until(done: () -> Boolean) {
        repeat(50) {
            if (done()) return
            ShadowLooper.idleMainLooper(100, TimeUnit.MILLISECONDS)
            compose.waitForIdle()
        }
        assertTrue("did not happen: ${rules.calls} ${recordings.calls}", done())
    }

    private fun back() = compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }

    private fun tap(tag: String) {
        waitFor(hasTestTag(tag))
        compose.reach(hasTestTag(tag)).performClick()
    }

    /** The text field inside the field tagged [tag]. */
    private fun field(tag: String) = compose.reach(hasSetTextAction() and hasAnyAncestor(hasTestTag(tag)))

    private fun openLiveTv() {
        compose.setContent { SlouchcatNavHost(graph) }
        waitFor(hasText("home page"))
        val entry = hasText(s(R.string.live_nav_title)) and hasClickAction()
        val menu = hasContentDescription(s(R.string.app_shell_menuOpen)) and hasClickAction()
        compose.waitUntil(10_000) { compose.onAllNodes(menu).fetchSemanticsNodes().isNotEmpty() || compose.onAllNodes(entry).fetchSemanticsNodes().isNotEmpty() }
        if (compose.onAllNodes(entry).fetchSemanticsNodes().none { it.boundsInRoot.right > 0f }) compose.onAllNodes(menu).onFirst().performClick()
        waitFor(entry)
        compose.onAllNodes(entry).onFirst().performClick()
        waitFor(hasText(s(R.string.live_home_title)) and isHeading())
    }

    /** The start page, the tab «Aufnahmen», «Geplant»: LS-11 «Termine». */
    private fun openScheduled() {
        openLiveTv()
        val tab = hasText(s(R.string.live_tabs_recordings)) and hasClickAction()
        waitFor(tab)
        compose.onNode(tab).performClick()
        waitFor(hasText(s(R.string.live_recordings_title)) and isHeading())
        tap(LiveRecordingsKeys.SCHEDULED)
        waitFor(hasTestTag(LiveScheduledKeys.row("u1")))
    }

    private fun backOutOfScheduled() {
        // One Back leaves LS-11, whichever tab was chosen; then the area, then the app.
        back()
        waitFor(hasText(s(R.string.live_recordings_title)) and isHeading())
        back()
        waitFor(hasText("home page"))
        back()
        compose.waitForIdle()
        assertTrue(compose.activity.isFinishing)
    }

    private fun changeASeries() {
        openScheduled()
        tap(LiveRuleKeys.tab(ScheduledTab.Series))
        waitFor(hasTestTag(LiveRuleKeys.rule("s1")))
        tap(LiveRuleKeys.edit("s1"))
        waitFor(hasText(s(R.string.live_rules_series_changeTitle)) and isHeading())
        // «Behalten» is closed until opened (review M1).
        assertTrue(compose.onAllNodes(hasTestTag(LiveRuleSheetKeys.keep(2))).fetchSemanticsNodes().isEmpty())
        tap(LiveRuleSheetKeys.FOLD_KEEP)
        tap(LiveRuleSheetKeys.keep(2))
        tap(LiveRuleSheetKeys.SUBMIT)
        until { rules.updates.isNotEmpty() }
        assertEquals(2, rules.updates.single().second.keepLast)
        waitFor(hasText(s(R.string.live_rules_series_changed, "Testserie s1")))
        backOutOfScheduled()
    }

    @Test @Config(qualifiers = PHONE)
    fun changeASeriesAndBackOutPhone() = changeASeries()

    @Test @Config(qualifiers = TABLET)
    fun changeASeriesAndBackOutTablet() = changeASeries()

    @Test @Config(qualifiers = PHONE)
    fun endARuleWithItsRecordings() {
        openScheduled()
        tap(LiveRuleKeys.tab(ScheduledTab.Series))
        tap(LiveRuleKeys.end("s1"))
        waitFor(hasText(s(R.string.live_rules_end_question_series, "Testserie s1")))
        tap(LiveRuleSheetKeys.DELETE_RECORDINGS)
        tap(LiveRuleSheetKeys.SUBMIT)
        until { rules.ends.isNotEmpty() }
        assertEquals("s1" to LiveRuleEnd.Delete, rules.ends.single())
    }

    @Test @Config(qualifiers = PHONE)
    fun anAppointmentOfARuleIsLeftOut() {
        openScheduled()
        tap(LiveScheduledKeys.cancel("u1"))
        waitFor(hasText(s(R.string.live_rules_skip_one)))
        tap(LiveRuleSheetKeys.SUBMIT)
        until { rules.calls.any { it.startsWith("skip:u1") } }
        // Not the delete of stage 5: the appointment does not come back (Z-7).
        assertTrue(recordings.calls.toString(), recordings.calls.none { it.startsWith("delete:u1") })
    }

    @Test @Config(qualifiers = PHONE)
    fun aNewRecurringRecording() {
        openScheduled()
        tap(LiveRuleKeys.tab(ScheduledTab.Recurring))
        waitFor(hasTestTag(LiveRuleKeys.rule("w1")))
        tap(LiveRuleKeys.NEW)
        waitFor(hasTestTag(LiveRuleSheetKeys.DURATION))
        tap(LiveRuleSheetKeys.CHANNEL)
        tap(LiveRuleSheetKeys.channel(2))
        field(LiveRuleSheetKeys.BEGIN).performTextInput("21:00")
        field(LiveRuleSheetKeys.DURATION).performTextInput("30")
        tap(LiveRuleSheetKeys.SUBMIT)
        until { rules.creates.isNotEmpty() }
        val created = rules.creates.single()
        assertEquals(LiveRuleKind.RECURRING, created.kind)
        assertEquals("21:00", created.startLocal)
        assertEquals(30, created.durationMinutes)
        assertEquals(2L, created.channelId)
    }

    @Test @Config(qualifiers = PHONE)
    fun onceBecomesRecurring() {
        openScheduled()
        tap(LiveScheduledKeys.NEW)
        waitFor(hasText(s(R.string.live_recordings_manual_intro)))
        tap(LiveRuleSheetKeys.repeat(com.slouchcat.core.browse.live.LiveRepeat.Workdays))
        // LD-03 «wiederkehrend»: the duration instead of the end, «Mo–Fr» chosen.
        waitFor(hasTestTag(LiveRuleSheetKeys.DURATION))
        assertTrue(compose.onAllNodes(hasText(s(R.string.live_recordings_manual_intro))).fetchSemanticsNodes().isEmpty())
    }

    /** The start page, «Gleich im Fernsehen», the programme: LS-06. */
    private fun openProgramme() {
        openLiveTv()
        val card = hasContentDescription("Testserie Beta", substring = true) and hasClickAction()
        waitFor(card)
        compose.reveal(compose.onAllNodes(card).onFirst()).performClick()
        waitFor(hasText(s(R.string.live_programme_open)) and isHeading())
    }

    private fun recordTheSeries() {
        openProgramme()
        tap(LiveRuleKeys.SERIES_ACTION)
        waitFor(hasText(s(R.string.live_rules_series_title)) and isHeading())
        tap(LiveRuleSheetKeys.SUBMIT)
        until { rules.creates.isNotEmpty() }
        assertEquals(programme.ref, rules.creates.single().programmeRef)
        assertEquals(LiveRuleKind.SERIES, rules.creates.single().kind)
        back()
        waitFor(hasText(s(R.string.live_home_title)) and isHeading())
        back()
        waitFor(hasText("home page"))
    }

    @Test @Config(qualifiers = PHONE)
    fun recordTheSeriesOfAProgrammePhone() = recordTheSeries()

    @Test @Config(qualifiers = TABLET)
    fun recordTheSeriesOfAProgrammeTablet() = recordTheSeries()

    @Test @Config(qualifiers = PHONE)
    fun theLinkOfPlanningLeadsToTheSeries() {
        openProgramme()
        tap(ProgrammeKeys.RECORD)
        waitFor(hasText(s(R.string.live_recordings_plan_title)) and isHeading())
        tap(LiveRuleKeys.SERIES_LINK)
        waitFor(hasText(s(R.string.live_rules_series_title)) and isHeading())
    }

    @Test @Config(qualifiers = PHONE)
    fun aServerBefore153HasNoRules() {
        rules.refuse = ApiResult.NotFound
        seriesOffered = false
        openScheduled()
        compose.waitForIdle()
        assertTrue(compose.onAllNodes(hasTestTag(LiveRuleKeys.TABS)).fetchSemanticsNodes().isEmpty())
        back()
        back()
        openProgrammeFromHere()
        assertTrue(compose.onAllNodes(hasTestTag(LiveRuleKeys.SERIES_ACTION)).fetchSemanticsNodes().isEmpty())
    }

    /** LS-06 from the start page shown now. */
    private fun openProgrammeFromHere() {
        val entry = hasText(s(R.string.live_nav_title)) and hasClickAction()
        if (compose.onAllNodes(hasText(s(R.string.live_home_title)) and isHeading()).fetchSemanticsNodes().isEmpty()) {
            val menu = hasContentDescription(s(R.string.app_shell_menuOpen)) and hasClickAction()
            if (compose.onAllNodes(entry).fetchSemanticsNodes().none { it.boundsInRoot.right > 0f }) compose.onAllNodes(menu).onFirst().performClick()
            waitFor(entry)
            compose.onAllNodes(entry).onFirst().performClick()
        }
        val card = hasContentDescription("Testserie Beta", substring = true) and hasClickAction()
        waitFor(card)
        compose.reveal(compose.onAllNodes(card).onFirst()).performClick()
        waitFor(hasTestTag(ProgrammeKeys.RECORD))
    }

    // ---- Design review of stage 6 (review-6-design-phone.md) ---------------------------------------

    private fun none(matcher: SemanticsMatcher) = assertTrue(compose.onAllNodes(matcher, useUnmergedTree = true).fetchSemanticsNodes().isEmpty())

    private fun role(tag: String) = compose.onNode(hasTestTag(tag), useUnmergedTree = true).fetchSemanticsNode().config.getOrNull(androidx.compose.ui.semantics.SemanticsProperties.Role)

    /** M1, M2, N8: LD-02 closed until opened; the filters a fold (a button with its state), the preview without the title of the series. */
    @Test @Config(qualifiers = PHONE)
    fun theSeriesDialogIsClosedUntilOpened() {
        openProgramme()
        tap(LiveRuleKeys.SERIES_ACTION)
        waitFor(hasText(s(R.string.live_rules_series_title)) and isHeading())
        for (fold in listOf(LiveRuleSheetKeys.FOLD_KEEP, LiveRuleSheetKeys.FOLD_PRE, LiveRuleSheetKeys.FOLD_POST, LiveRuleSheetKeys.FOLD_RETENTION, LiveRuleSheetKeys.FILTERS)) waitFor(hasTestTag(fold))
        none(hasTestTag(LiveRuleSheetKeys.keep(2)))
        none(hasTestTag(LiveRuleSheetKeys.pre(5)))
        none(hasTestTag(LiveRuleSheetKeys.retention(com.slouchcat.core.api.generated.models.LiveRetentionSuggestion._30)))
        none(hasTestTag(LiveRuleSheetKeys.WINDOW_ANY))
        assertEquals(androidx.compose.ui.semantics.Role.Button, role(LiveRuleSheetKeys.FILTERS))
        tap(LiveRuleSheetKeys.FILTERS)
        waitFor(hasTestTag(LiveRuleSheetKeys.WINDOW_ANY))
        tap(LiveRuleSheetKeys.FOLD_PRE)
        tap(LiveRuleSheetKeys.pre(5))
        // A choice closes its fold.
        none(hasTestTag(LiveRuleSheetKeys.pre(5)))
        // «Demnächst»: when and where, not again the title of the series.
        val row = hasText(s(R.string.live_rules_preview_title), ignoreCase = true)
        waitFor(row)
        compose.waitUntil(10_000) { compose.onAllNodes(hasText("Testsender 1", substring = true), useUnmergedTree = true).fetchSemanticsNodes().any { n -> n.config.getOrNull(androidx.compose.ui.semantics.SemanticsProperties.Text).orEmpty().any { it.text.contains(", ") } } }
        val rows = compose.onAllNodes(hasText("Testsender 1", substring = true), useUnmergedTree = true).fetchSemanticsNodes()
            .flatMap { it.config.getOrNull(androidx.compose.ui.semantics.SemanticsProperties.Text).orEmpty().map { t -> t.text } }
        // The rows of times (the page below names its programme without the title too).
        val times = rows.filter { "–" in it }
        assertTrue(rows.toString(), times.size >= 2 && times.none { it.contains("Testserie Beta") })
    }

    /** M1, M2: LD-03 «wiederkehrend» closed until opened; the channels of its choice are actions, not options. */
    @Test @Config(qualifiers = PHONE)
    fun theRecurringDialogIsClosedUntilOpened() {
        openScheduled()
        tap(LiveRuleKeys.tab(ScheduledTab.Recurring))
        tap(LiveRuleKeys.NEW)
        waitFor(hasTestTag(LiveRuleSheetKeys.FOLD_PRE))
        none(hasTestTag(LiveRuleSheetKeys.pre(5)))
        none(hasTestTag(LiveRuleSheetKeys.keep(2)))
        tap(LiveRuleSheetKeys.CHANNEL)
        waitFor(hasTestTag(LiveRuleSheetKeys.channel(2)))
        assertEquals(androidx.compose.ui.semantics.Role.Button, role(LiveRuleSheetKeys.channel(2)))
    }

    /** N7: at a large font the beginning and the duration stand under each other. */
    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun theFieldsOfTheRecurringDialogStackAtALargeFont() {
        openScheduled()
        tap(LiveRuleKeys.tab(ScheduledTab.Recurring))
        tap(LiveRuleKeys.NEW)
        waitFor(hasTestTag(LiveRuleSheetKeys.DURATION))
        val begin = compose.reach(hasTestTag(LiveRuleSheetKeys.BEGIN)).fetchSemanticsNode().boundsInRoot
        val duration = compose.reach(hasTestTag(LiveRuleSheetKeys.DURATION)).fetchSemanticsNode().boundsInRoot
        assertTrue("$duration under $begin", duration.top > begin.top && duration.left == begin.left)
    }

    /** Re-check (3): at 360 dp and a normal font the beginning and the duration stand side by side. */
    @Test @Config(qualifiers = "w360dp-h800dp")
    fun theFieldsOfTheRecurringDialogStandSideBySideOnAPhone() {
        openScheduled()
        tap(LiveRuleKeys.tab(ScheduledTab.Recurring))
        tap(LiveRuleKeys.NEW)
        waitFor(hasTestTag(LiveRuleSheetKeys.DURATION))
        val begin = compose.reach(hasTestTag(LiveRuleSheetKeys.BEGIN)).fetchSemanticsNode().boundsInRoot
        val duration = compose.reach(hasTestTag(LiveRuleSheetKeys.DURATION)).fetchSemanticsNode().boundsInRoot
        assertTrue("$duration beside $begin", duration.left >= begin.right)
    }

    /** Re-check (3): LD-03 «einmal» arranges its times as «wiederkehrend»: under each other at a large font. */
    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun theTimesOfOnceStackAtALargeFont() {
        openScheduled()
        tap(LiveScheduledKeys.NEW)
        waitFor(hasTestTag(LiveRecordingSheetKeys.END))
        val begin = compose.reach(hasTestTag(LiveRecordingSheetKeys.BEGIN)).fetchSemanticsNode().boundsInRoot
        val end = compose.reach(hasTestTag(LiveRecordingSheetKeys.END)).fetchSemanticsNode().boundsInRoot
        assertTrue("$end under $begin", end.top > begin.top && end.left == begin.left)
    }

    /** N1: LD-06 of an appointment names a fixed date, never «Morgen». */
    @Test @Config(qualifiers = PHONE)
    fun leavingOutNamesAFixedDate() {
        openScheduled()
        tap(LiveScheduledKeys.cancel("u1"))
        waitFor(hasText(s(R.string.live_rules_skip_one)))
        val question = compose.onAllNodes(hasText("Testserie s1", substring = true) and hasText(s(R.string.live_recordings_delete_appointment, "Testserie s1", "").substringBefore("Testserie s1"), substring = true), useUnmergedTree = true).fetchSemanticsNodes()
        assertTrue("the question is shown", question.isNotEmpty())
        val text = question.flatMap { it.config.getOrNull(androidx.compose.ui.semantics.SemanticsProperties.Text).orEmpty().map { t -> t.text } }.joinToString()
        assertTrue(text, !text.contains(s(R.string.live_guide_tomorrow)))
    }

    private companion object {
        const val DAY = 24 * 60 * 60_000L
    }
}
