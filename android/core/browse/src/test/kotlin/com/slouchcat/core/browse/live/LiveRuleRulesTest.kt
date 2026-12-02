package com.slouchcat.core.browse.live

import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveProgrammeAllOfActions
import com.slouchcat.core.api.generated.models.LiveProgrammeAllOfMine
import com.slouchcat.core.api.generated.models.LiveRecordingKind
import com.slouchcat.core.api.generated.models.LiveRecordingRetention
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRuleKind
import com.slouchcat.core.api.generated.models.LiveRuleSkipped
import com.slouchcat.core.api.generated.models.LiveRuleState
import com.slouchcat.core.api.generated.models.LiveWarningKind
import com.slouchcat.core.browse.testing.brief
import com.slouchcat.core.browse.testing.fieldRefusal
import com.slouchcat.core.browse.testing.refusal
import com.slouchcat.core.browse.testing.testChannel
import com.slouchcat.core.browse.testing.testRecording
import com.slouchcat.core.strings.R
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.time.LocalTime

/**
 * The rules and words of the series and recurring recordings (concept 28 stage 6): the weekdays
 * in runs, the presets of «Wiederholen», the choices of «Behalten», the end of a recurring
 * recording, the marks of LS-06 and the link of LD-01 from what the server says (rule 12), the
 * refusals, and the words of kinds, origins and reasons, also for values the app does not know.
 */
class LiveRuleRulesTest {
    @Test
    fun weekdaysRunInRangesOfThreeOrMore() {
        assertEquals(emptyList<IntRange>(), liveWeekdayRuns(emptyList()))
        assertEquals(emptyList<IntRange>(), liveWeekdayRuns((1..7).toList()))
        assertEquals(listOf(1..5), liveWeekdayRuns(listOf(5, 4, 3, 2, 1)))
        assertEquals(listOf(6..6, 7..7), liveWeekdayRuns(listOf(6, 7)))
        assertEquals(listOf(1..1, 3..5), liveWeekdayRuns(listOf(1, 3, 4, 5, 9)))
    }

    @Test
    fun repeatPresetsAreOnlyDays() {
        assertEquals(LiveRepeat.Daily, LiveRepeat.of((1..7).toList()))
        assertEquals(LiveRepeat.Workdays, LiveRepeat.of(listOf(5, 4, 3, 2, 1)))
        assertEquals(LiveRepeat.Weekly, LiveRepeat.of(listOf(6, 7)))
        assertEquals(setOf(6), LiveRepeat.Weekly.days(setOf(6)))
        assertEquals(LIVE_WORKDAYS, LiveRepeat.Workdays.days(setOf(6)))
        assertEquals(emptySet<Int>(), LiveRepeat.Once.days(setOf(6)))
    }

    @Test
    fun keepChoicesCarryAStoredNumber() {
        assertEquals(LIVE_KEEP_CHOICES, liveKeepChoices(null))
        assertEquals(LIVE_KEEP_CHOICES, liveKeepChoices(10))
        assertEquals(listOf(1, 2, 3, 4, 5, 10, 20), liveKeepChoices(4))
    }

    @Test
    fun aRecurringRecordingEndsOnTheNextDayOverMidnight() {
        assertEquals(LiveRecurringEnd(LocalTime.of(21, 25), false), LiveRecurringEnd.of(LocalTime.of(21, 0), 25))
        assertEquals(LiveRecurringEnd(LocalTime.of(0, 0), true), LiveRecurringEnd.of(LocalTime.of(23, 0), 60))
        assertEquals(LiveRecurringEnd(LocalTime.of(23, 59), false), LiveRecurringEnd.of(LocalTime.of(23, 0), 59))
    }

    @Test
    fun aWindowOfTwoEqualTimesIsNone() {
        assertFalse(LiveTimeWindow(LocalTime.of(20, 0), LocalTime.of(20, 0)).valid)
        assertTrue(LiveTimeWindow(LocalTime.of(23, 0), LocalTime.of(1, 0)).valid)
    }

    @Test
    fun ls06AndLd01FollowTheActionsOfTheServer() {
        val base = LiveProgramme(
            ref = "1-0-00000000", title = "Testserie Beta", start = 0, channel = testChannel(1), state = LiveProgramme.State.UPCOMING,
            actions = LiveProgrammeAllOfActions(watch = false, remind = true, record = true, recordSeries = true),
        )
        assertEquals(LiveSeriesMark.Record, base.seriesMark())
        assertEquals(LiveSeriesLink.Series, base.seriesLink())
        // Without episode marks the server offers no series button; LD-01 still leads to LD-02 (Z-27).
        val noMarks = base.copy(actions = base.actions.copy(recordSeries = false))
        assertEquals(LiveSeriesMark.None, noMarks.seriesMark())
        assertEquals(LiveSeriesLink.EveryAiring, noMarks.seriesLink())
        // A server before 1.53.0 sends neither.
        val old = base.copy(actions = base.actions.copy(recordSeries = null, record = null))
        assertEquals(LiveSeriesMark.None, old.seriesMark())
        assertNull(old.seriesLink())
        val mine = base.copy(mine = LiveProgrammeAllOfMine(ruleId = "r1"))
        assertEquals(LiveSeriesMark.Planned("r1"), mine.seriesMark())
        assertNull(mine.seriesLink())
    }

    @Test
    fun refusalsOfARuleAreTold() {
        assertEquals(LiveRuleFailure.Exists, LiveRuleFailure.of(refusal(409, "live_conflict", "rule_exists")))
        assertEquals(LiveRuleFailure.Changed, LiveRuleFailure.of(refusal(409, "live_conflict", "changed")))
        assertEquals(LiveRuleFailure.TooManyRules, LiveRuleFailure.of(fieldRefusal("kind", "too_many_rules")))
        assertEquals(LiveRuleFailure.Invalid, LiveRuleFailure.of(fieldRefusal("windowTo", "invalid_value")))
        assertEquals(LiveRuleFailure.NoEpg, LiveRuleFailure.of(refusal(422, "live_no_epg")))
        assertEquals(LiveRuleFailure.ProfileRequired, LiveRuleFailure.of(ApiResult.NotAllowed("profile_required")))
        assertEquals(LiveRuleFailure.NotFound, LiveRuleFailure.of(ApiResult.NotFound))
        assertEquals(R.string.live_rules_refused_exists, liveRuleFailureRes(LiveRuleFailure.Exists))
        assertEquals(R.string.errors_field_too_many_rules, liveRuleFailureRes(LiveRuleFailure.TooManyRules))
        assertNull(liveRuleFailureRes(LiveRuleFailure.Offline))
    }

    @Test
    fun theWordsOfKindsOriginsAndReasons() {
        val single = testRecording("s").brief()
        val series = testRecording("r", kind = LiveRecordingKind.RULE, ruleId = "a", ruleKind = LiveRuleKind.SERIES, ruleName = "Testserie Beta").brief()
        val later = series.copy(ruleKind = LiveRuleKind.UNKNOWN_DEFAULT_OPEN_API)
        assertEquals(R.string.live_recordings_kind_single, liveRowKindRes(single))
        assertEquals(R.string.live_rules_kind_series, liveRowKindRes(series))
        assertEquals(R.string.live_recordings_kind_rule, liveRowKindRes(later))
        assertNull(single.ruleOrigin())
        assertEquals(LiveRuleOriginWords(R.string.live_rules_origin_series, "Testserie Beta"), series.ruleOrigin())
        assertEquals(LiveRuleOriginWords(R.string.live_rules_origin_ended_rule, null), later.copy(ruleId = null, ruleName = null).ruleOrigin())
        assertEquals(LiveRuleOriginWords(R.string.live_rules_origin_ended_recurring, null), series.copy(ruleId = null, ruleKind = LiveRuleKind.RECURRING).ruleOrigin())
        assertTrue(series.fromRule)
        assertFalse(series.copy(ruleId = null).fromRule)
        assertEquals(R.string.live_rules_skipped_by_profile, liveRuleSkipReasonRes(LiveRuleSkipped.Reason.BY_PROFILE))
        assertNull(liveRuleSkipReasonRes(LiveRuleSkipped.Reason.UNKNOWN_DEFAULT_OPEN_API))
        assertNull(liveRuleStateRes(LiveRuleState.ACTIVE))
        assertEquals(R.string.live_rules_state_suspended, liveRuleStateRes(LiveRuleState.SUSPENDED))
        assertEquals(R.string.live_rules_warning_dst_gap, liveRuleWarningRes(LiveWarningKind.DST_GAP))
        assertEquals(R.string.live_recordings_warningKind_quota, liveRuleWarningRes(LiveWarningKind.QUOTA))
        assertEquals(R.string.live_rules_series_exists, liveRuleSavedRes(LiveRuleKind.SERIES, existed = true))
        assertEquals(R.string.live_rules_recurring_saved, liveRuleSavedRes(LiveRuleKind.RECURRING, existed = false))
        assertEquals(R.plurals.live_rules_end_doneDeleted_recurring, liveRuleEndedDeletedRes(LiveRuleKind.RECURRING))
    }

    @Test
    fun keepLastIsCountedOnlyInItsMode() {
        assertEquals(5, LiveRecordingRetention(mode = LiveRecordingRetention.Mode.KEEP_LAST, keepLast = 5).keepLastCount)
        // «behalten» comes before N (Z-12): the number stays in the answer but is not the mode.
        assertNull(LiveRecordingRetention(mode = LiveRecordingRetention.Mode.KEPT, keepLast = 5).keepLastCount)
    }

    @Test
    fun theBriefOfARecordingKeepsItsRule() {
        val whole = testRecording("r", LiveRecordingState.COMPLETED, kind = LiveRecordingKind.RULE, ruleId = "a", ruleKind = LiveRuleKind.RECURRING, ruleName = "Testzeit", programmeRef = "1-1000-0000abcd")
        val brief = whole.toBrief()
        assertEquals("a", brief.ruleId)
        assertEquals(LiveRuleKind.RECURRING, brief.ruleKind)
        assertEquals("Testzeit", brief.ruleName)
        assertEquals(true, brief.episodeReliable)
        // «Zur Sendung» of LS-11 needs the programme of the row (contract 1.53.0).
        assertEquals("1-1000-0000abcd", brief.programmeRef)
    }
}
