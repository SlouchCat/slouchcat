package com.slouchcat.app.tv.live

import android.view.KeyEvent
import androidx.activity.ComponentActivity
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.requestFocus
import com.slouchcat.app.tv.testing.Pages
import com.slouchcat.app.tv.testing.TV
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveRecordingKind
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRights
import com.slouchcat.core.api.generated.models.LiveRuleKind
import com.slouchcat.core.browse.testing.FakeHome
import com.slouchcat.core.browse.testing.FakeLive
import com.slouchcat.core.browse.testing.FakeLiveRecordings
import com.slouchcat.core.browse.testing.FakeLiveRules
import com.slouchcat.core.browse.testing.sessionInfo
import com.slouchcat.core.browse.testing.testProgramme
import com.slouchcat.core.browse.testing.testRecording
import com.slouchcat.core.browse.testing.testRule
import com.slouchcat.core.media.data.LiveRepository
import com.slouchcat.core.media.data.LiveRuleEnd
import com.slouchcat.core.player.testing.FakeEngine
import com.slouchcat.core.player.testing.FakeLiveServer
import com.slouchcat.core.player.testing.FakeRecordingServer
import com.slouchcat.core.strings.R
import okhttp3.HttpUrl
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

/**
 * The series and recurring recordings in the real shell of the TV app (concept 28 stage 6, `14`
 * 3.6, 3.11, 5.2, 5.6; AK-L-297 automatic part, TV part of AK-L-196): «Serie aufnehmen» in the
 * details of a programme plans the series (LD-02); LS-11 shows the tab «Serien», its rule ends
 * (LD-06), and an appointment of a rule is left out without coming back. The server is a fake.
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = TV)
class LiveRuleFlowTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val pages = Pages(compose)
    private val remote = pages.remote
    private val live = FakeLive()
    private val recordings = FakeLiveRecordings()
    private val rules = FakeLiveRules(recordings = recordings)
    private val engine = FakeEngine { System.currentTimeMillis() }

    private fun s(id: Int, vararg args: Any) = pages.s(id, *args)

    private fun until(done: () -> Boolean) {
        repeat(WAIT_STEPS) {
            if (done()) return
            ShadowLooper.idleMainLooper(STEP_MS, TimeUnit.MILLISECONDS)
            remote.settle()
        }
        assertTrue("did not happen: ${rules.calls} ${recordings.calls}", done())
    }

    /** The programmes of the fake to come offer «Aufnehmen» and «Serie aufnehmen» (the server's decision, Z-19). */
    private val series = object : LiveRepository by live {
        override suspend fun programme(server: HttpUrl, ref: String): ApiResult<LiveProgramme> =
            when (val answer = live.programme(server, ref)) {
                is ApiResult.Ok -> {
                    val future = answer.value.state != LiveProgramme.State.PAST
                    ApiResult.Ok(answer.value.copy(actions = answer.value.actions.copy(record = future, recordSeries = future)))
                }
                else -> answer
            }
    }

    private fun features() = com.slouchcat.app.tv.shell.features.filterNot { it is LiveTvFeature } + LiveTvFeature(
        repository = { series },
        server = { FakeLiveServer() },
        engine = { _, _ -> engine },
        rights = { { ApiResult.Ok(sessionInfo().copy(live = LiveRights(tv = true, recordings = true))) } },
        recordings = { recordings },
        rules = { rules },
        recordingServer = { FakeRecordingServer() },
        capabilities = { _, _ -> { null } },
    )

    private fun dvr() {
        compose.runOnUiThread { pages.graph.remoteKeys.dispatch(KeyEvent(KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_DVR)) }
        remote.settle()
    }

    /** Moves the focus with [key] until it is on [label] (at most [steps] presses). */
    private fun walk(label: String, steps: Int = 8, key: () -> Unit) {
        repeat(steps) { if (!remote.focusedLabel().contains(label)) key() }
        remote.assertFocused(label)
    }

    @Test
    fun theDetailsOfAProgrammeRecordItsSeries() {
        val now = System.currentTimeMillis()
        val half = 30 * 60_000L
        live.guideKnown = true
        live.now = now
        recordings.now = now
        rules.now = now
        val from = (now / half) * half
        live.programmes = (1L..4L).associateWith { id -> (0..3).map { testProgramme(id, from + it * half, 30, "Testserie $id-$it") } }.toMutableMap()
        val chosen = live.programmes.getValue(1L)[1]
        rules.titles[chosen.ref] = "Testserie 1-1"
        pages.show({ it.copy(home = FakeHome()) }, features = features())
        pages.waitFor(s(R.string.live_nav_title))
        pages.openRail(s(R.string.live_nav_title))
        pages.waitFor(s(R.string.live_home_now))
        remote.up()
        walk(s(R.string.live_tabs_guide)) { remote.right() }
        remote.ok()
        until { live.calls.any { it.startsWith("guide:") } }
        remote.settle()
        remote.right()
        remote.assertFocused("Testserie 1-1")
        // OK opens the details (LS-06); «Serie aufnehmen» among its buttons.
        remote.ok()
        until { live.calls.any { it == "programme:${chosen.ref}" } }
        pages.waitFor(s(R.string.live_rules_series_title))
        walk(s(R.string.live_rules_series_title)) { remote.down() }
        remote.ok()
        // LD-02 with the server's preview.
        until { rules.count("preview:series") > 0 }
        pages.waitFor(s(R.string.live_rules_series_sameTitle, "Testserie 1-1"))
        remote.assertFocused(s(R.string.live_rules_series_channels))
        walk(s(R.string.live_rules_series_submit), steps = 30) { remote.down() }
        remote.ok()
        until { rules.creates.isNotEmpty() }
        assertEquals(LiveRuleKind.SERIES, rules.creates.single().kind)
        assertEquals(chosen.ref, rules.creates.single().programmeRef)
        pages.waitFor(s(R.string.live_rules_series_saved, "Testserie 1-1"))
    }

    @Test
    fun ls11EndsASeriesAndLeavesOutAnAppointment() {
        val now = System.currentTimeMillis()
        recordings.now = now
        rules.now = now
        rules.rules += testRule("s1", name = "Testserie Beta", scheduled = 2)
        recordings.rows += testRecording("a-1", state = LiveRecordingState.SCHEDULED, kind = LiveRecordingKind.RULE, start = now + 120 * 60_000L, title = "Testserie Beta", ruleId = "s1", ruleKind = LiveRuleKind.SERIES, ruleName = "Testserie Beta")
        recordings.rows += testRecording("a-2", state = LiveRecordingState.SCHEDULED, kind = LiveRecordingKind.RULE, start = now + 1560 * 60_000L, title = "Testserie Beta", ruleId = "s1", ruleKind = LiveRuleKind.SERIES, ruleName = "Testserie Beta")
        pages.show({ it.copy(home = FakeHome()) }, features = features())
        pages.waitFor(s(R.string.live_nav_title))
        pages.openRail(s(R.string.live_nav_title))
        pages.waitFor(s(R.string.live_home_allChannels))
        dvr()
        pages.waitFor(s(R.string.live_recordings_title))
        // «Geplant» on LS-08, then LS-11 with its tabs.
        compose.onNodeWithTag(RecordingKeys.SCHEDULED).requestFocus()
        remote.settle()
        remote.ok()
        until { rules.count("list:series") > 0 }
        pages.waitFor(s(R.string.live_rules_tab_series))
        // The first appointment: «Nicht aufnehmen» asks to leave out only it or to end the rule.
        remote.assertFocused("Testserie Beta")
        remote.ok()
        walk(s(R.string.live_recordings_delete_notRecord)) { remote.down() }
        remote.ok()
        pages.waitFor(s(R.string.live_rules_skip_what))
        remote.assertFocused(s(R.string.live_recordings_delete_keep))
        remote.right()
        remote.assertFocused(s(R.string.live_recordings_delete_notRecord))
        remote.ok()
        until { rules.count("skip:a-1") == 1 }
        pages.waitFor(s(R.string.live_rules_skip_done))
        until { recordings.rows.none { it.id == "a-1" } }
        // The tab «Serien»: the rule, its menu, «Serienaufnahme beenden» (LD-06), «Beenden».
        compose.onNodeWithTag(RuleKeys.tab(LiveScheduledTab.Series)).requestFocus()
        remote.settle()
        remote.assertFocused(s(R.string.live_rules_tab_series))
        remote.ok()
        until { rules.calls.count { it == "list:series:" } > 1 }
        pages.waitFor("Testserie Beta")
        remote.down()
        remote.assertFocused("Testserie Beta")
        remote.ok()
        until { rules.count("get:s1") > 0 }
        walk(s(R.string.live_rules_end_title_series)) { remote.down() }
        remote.ok()
        pages.waitFor(s(R.string.live_rules_end_question_series, "Testserie Beta"))
        remote.assertFocused(s(R.string.live_recordings_delete_keep))
        remote.right()
        remote.assertFocused(s(R.string.live_rules_end_confirm))
        remote.ok()
        until { rules.ends.isNotEmpty() }
        assertEquals("s1" to LiveRuleEnd.Keep, rules.ends.single())
        pages.waitFor(s(R.string.live_rules_end_done_series, "Testserie Beta"))
        // The appointments went with the rule (Z-8).
        assertTrue(recordings.rows.none { it.ruleId == "s1" })
    }

    @Test
    fun ls11OpensTheProgrammeOfAnAppointmentOrSaysItIsGone() {
        val now = System.currentTimeMillis()
        val half = 30 * 60_000L
        live.guideKnown = true
        live.now = now
        recordings.now = now
        val from = (now / half) * half
        live.programmes = mutableMapOf(1L to (0..3).map { testProgramme(1, from + it * half, 30, "Testsendung $it") })
        val shown = live.programmes.getValue(1L)[2]
        recordings.rows += testRecording("a-1", state = LiveRecordingState.SCHEDULED, start = shown.start, title = shown.title, programmeRef = shown.ref)
        recordings.rows += testRecording("a-2", state = LiveRecordingState.SCHEDULED, start = shown.start + 26 * 60 * 60_000L, title = "Testsendung Weg", programmeRef = "1-0-gone")
        pages.show({ it.copy(home = FakeHome()) }, features = features())
        pages.waitFor(s(R.string.live_nav_title))
        pages.openRail(s(R.string.live_nav_title))
        pages.waitFor(s(R.string.live_home_now))
        dvr()
        pages.waitFor(s(R.string.live_recordings_title))
        compose.onNodeWithTag(RecordingKeys.SCHEDULED).requestFocus()
        remote.settle()
        remote.ok()
        pages.waitFor(shown.title)
        remote.assertFocused(shown.title)
        // «Zur Sendung»: LS-06 of its programme over the page.
        remote.ok()
        walk(s(R.string.live_recordings_scheduled_toProgramme)) { remote.down() }
        remote.ok()
        until { live.calls.any { it == "programme:${shown.ref}" } }
        pages.waitFor(s(R.string.live_programme_channelProgramme))
        remote.back()
        remote.assertFocused(shown.title)
        // A programme no longer in the guide says so (404).
        remote.down()
        remote.assertFocused("Testsendung Weg")
        remote.ok()
        walk(s(R.string.live_recordings_scheduled_toProgramme)) { remote.down() }
        remote.ok()
        until { live.calls.any { it == "programme:1-0-gone" } }
        pages.waitFor(s(R.string.live_programme_gone))
    }

    @Test
    fun ls09KeepsOneEpisodeOfASeries() {
        val now = System.currentTimeMillis()
        recordings.now = now
        recordings.rows += testRecording(
            "e-1", kind = LiveRecordingKind.RULE, start = now - 300 * 60_000L, title = "Testserie Beta", ruleId = "s1", ruleKind = LiveRuleKind.SERIES, ruleName = "Testserie Beta",
            retention = com.slouchcat.core.api.generated.models.LiveRecordingRetention(mode = com.slouchcat.core.api.generated.models.LiveRecordingRetention.Mode.KEEP_LAST, keepLast = 10),
        )
        pages.show({ it.copy(home = FakeHome()) }, features = features())
        pages.waitFor(s(R.string.live_nav_title))
        pages.openRail(s(R.string.live_nav_title))
        pages.waitFor(s(R.string.live_home_allChannels))
        dvr()
        pages.waitFor(s(R.string.live_recordings_title))
        compose.onNodeWithTag(RecordingKeys.card(RecordingKeys.ROW_NEW, "e-1")).requestFocus()
        remote.settle()
        remote.ok()
        until { recordings.count("get:e-1") > 0 }
        pages.waitFor(s(R.string.live_recordings_detail_retentionAction))
        compose.onNodeWithTag(RecordingKeys.RETENTION).requestFocus()
        remote.settle()
        remote.ok()
        // LD-11 with «Diese Folge immer behalten (zählt nicht zu den 10)»: on, then «Speichern».
        pages.waitFor(s(R.string.live_recordings_retention_title))
        remote.down()
        remote.ok()
        walk(s(R.string.common_save), steps = 4) { remote.down() }
        remote.ok()
        until { recordings.updates.isNotEmpty() }
        assertEquals(true, recordings.updates.single().second.keep)
    }

    private companion object {
        const val WAIT_STEPS = 60
        const val STEP_MS = 100L
    }
}
