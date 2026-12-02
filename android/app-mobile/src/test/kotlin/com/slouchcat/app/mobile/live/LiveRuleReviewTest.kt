package com.slouchcat.app.mobile.live

import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import com.slouchcat.core.api.generated.models.LiveProfileRecordings
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveProgrammeAllOfActions
import com.slouchcat.core.api.generated.models.LiveRecordingBrief
import com.slouchcat.core.api.generated.models.LiveRecordingPageCounts
import com.slouchcat.core.api.generated.models.LiveRecordingSeries
import com.slouchcat.core.api.generated.models.LiveRule
import com.slouchcat.core.api.generated.models.LiveRuleOwnedByOtherProfile
import com.slouchcat.core.browse.live.LiveClock
import com.slouchcat.core.browse.live.LiveDeleteQuestion
import com.slouchcat.core.browse.live.LiveProfileOpen
import com.slouchcat.core.browse.live.LiveRecordingFilter
import com.slouchcat.core.browse.live.LiveRecordingsUi
import com.slouchcat.core.browse.live.LiveRuleDetail
import com.slouchcat.core.browse.live.deleteQuestion
import com.slouchcat.core.browse.testing.brief
import com.slouchcat.core.browse.testing.readOnlyRuleActions
import com.slouchcat.core.browse.testing.testChannel
import com.slouchcat.core.browse.testing.testRecording
import com.slouchcat.core.browse.testing.testRule
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.Paged
import com.slouchcat.core.media.data.LiveRecordingSort
import com.slouchcat.core.strings.R
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import java.time.ZoneId

private const val REVIEW_NOW = 1_796_000_000_000L
private const val REVIEW_MIN = 60_000L
private val REVIEW_ZONE: ZoneId = ZoneId.of("Europe/Zurich")

/**
 * The design review of the phone app of stage 6 (`review-6-design-phone.md`, rule 8): the names of
 * the buttons of a rule begin with their visible word (M3), four round actions of LS-06 stand two
 * per row on a phone (M4), the stack of LS-08 shows what its neighbours show (M5), the facts of an
 * opened rule stand flush (N2), LS-14 names the rules before «Planungen ändert nur … selbst.» (N6).
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveRuleReviewTest {
    @get:Rule
    val compose = createComposeRule()

    private fun show(content: @androidx.compose.runtime.Composable () -> Unit) {
        compose.setContent { SlouchcatTheme { ProvideLiveClock(LiveClock(now = { REVIEW_NOW }, zone = { REVIEW_ZONE })) { content() } } }
    }

    private val noRules = object : LiveRulesEvents {
        override fun onTab(tab: LiveTab) = Unit
        override fun onScheduledTab(tab: ScheduledTab) = Unit
        override fun onNew() = Unit
        override fun onToggle(rule: LiveRule) = Unit
        override fun onEdit(rule: LiveRule) = Unit
        override fun onEnd(rule: LiveRule) = Unit
        override fun onClear(rule: LiveRule) = Unit
        override fun onMore() = Unit
        override fun onRetry() = Unit
        override fun onGuide() = Unit
    }

    /** M3: each button of an opened rule: its name begins with the word it shows (German: there the words differ). */
    @Test @Config(qualifiers = "de-$PHONE")
    fun theNamesOfTheButtonsBeginWithTheirWord() {
        val rule = testRule("s1", name = "Testserie s1")
        show { LiveRulesScreen(com.slouchcat.core.api.generated.models.LiveRuleKind.SERIES, Paged(Loadable.Ready(listOf(rule)), total = 1), mapOf("s1" to Loadable.Ready(LiveRuleDetail(rule))), 1, 0, noRules, guide = true) }
        for (tag in listOf(LiveRuleKeys.edit("s1"), LiveRuleKeys.end("s1"), LiveRuleKeys.episodes("s1"))) {
            val node = compose.reach(hasTestTag(tag)).fetchSemanticsNode()
            val name = node.config.getOrNull(SemanticsProperties.ContentDescription).orEmpty().joinToString()
            val shown = node.config.getOrNull(SemanticsProperties.Text).orEmpty().joinToString { it.text }
            assertTrue("«$name» begins with «$shown»", shown.isNotEmpty() && name.startsWith(shown))
            assertTrue("«$name» names the rule", name.contains("Testserie s1"))
        }
    }

    private fun programme() = LiveProgramme(
        ref = "1-1-aa",
        title = "Testserie Beta",
        start = REVIEW_NOW + 60 * REVIEW_MIN,
        stop = REVIEW_NOW + 105 * REVIEW_MIN,
        channel = testChannel(1),
        state = LiveProgramme.State.UPCOMING,
        actions = LiveProgrammeAllOfActions(watch = false, remind = true, record = true, recordSeries = true),
    )

    private fun showProgramme() = show {
        LiveProgrammeScreen(Loadable.Ready(programme()), lead = null, busy = false, server = null, events = object : LiveProgrammeEvents {
            override fun onBack() = Unit
            override fun onMenu(ref: String) = Unit
            override fun onGuide() = Unit
            override fun onWatch(channel: com.slouchcat.core.api.generated.models.LiveChannel) = Unit
            override fun onDetails(ref: String) = Unit
            override fun onChannelProgramme(channel: com.slouchcat.core.api.generated.models.LiveChannel) = Unit
            override fun onRemind(lead: com.slouchcat.core.api.generated.models.LiveReminderLead) = Unit
            override fun onForget() = Unit
            override fun onRetry() = Unit
        })
    }

    /** M4: Erinnern, Aufnehmen, Serie aufnehmen, Senderprogramm: two per row on a phone. */
    @Test @Config(qualifiers = PHONE)
    fun fourRoundActionsStandTwoPerRowOnAPhone() {
        showProgramme()
        val record = compose.reach(hasTestTag(ProgrammeKeys.RECORD)).fetchSemanticsNode().boundsInRoot
        val series = compose.reach(hasTestTag(LiveRuleKeys.SERIES_ACTION)).fetchSemanticsNode().boundsInRoot
        assertTrue("series $series below record $record", series.top >= record.bottom)
    }

    /** M4: a tablet keeps them in one row. */
    @Test @Config(qualifiers = TABLET)
    fun fourRoundActionsStandInOneRowOnATablet() {
        showProgramme()
        val record = compose.reach(hasTestTag(ProgrammeKeys.RECORD)).fetchSemanticsNode().boundsInRoot
        val series = compose.reach(hasTestTag(LiveRuleKeys.SERIES_ACTION)).fetchSemanticsNode().boundsInRoot
        assertEquals(record.top, series.top, 1f)
    }

    private val recordings = object : LiveRecordingsEvents {
        override fun onTab(tab: LiveTab) = Unit
        override fun onOpen(row: LiveRecordingBrief) = Unit
        override fun onPlay(row: LiveRecordingBrief) = Unit
        override fun onScheduled() = Unit
        override fun onNew() = Unit
        override fun onProfiles() = Unit
        override fun onFilter(filter: LiveRecordingFilter) = Unit
        override fun onSort(sort: LiveRecordingSort) = Unit
        override fun onChoose() = Unit
        override fun onToggle(id: String) = Unit
        override fun chosenQuestion(): LiveDeleteQuestion = deleteQuestion(emptyList())
        override fun onDelete(question: LiveDeleteQuestion) = Unit
        override fun onStop(row: LiveRecordingBrief) = Unit
        override fun onMore() = Unit
        override fun onMoreFailed() = Unit
        override fun onRetry() = Unit
        override fun onGuide() = Unit
    }

    private fun stack(series: LiveRecordingSeries) {
        val ui = LiveRecordingsUi(counts = LiveRecordingPageCounts(all = 2, recording = 0, completed = 2, incomplete = 0, failed = 0), series = listOf(series))
        val row = testRecording("e1", start = REVIEW_NOW - 1440 * REVIEW_MIN, kind = com.slouchcat.core.api.generated.models.LiveRecordingKind.RULE, title = "Testserie s1", ruleId = "s1").brief()
        show { LiveRecordingsScreen(ui, Paged(Loadable.Empty, total = 0), Paged(Loadable.Ready(listOf(row)), total = 1), Paged(Loadable.Empty, total = 0), null, recordings, guide = true, onSeries = {}) }
    }

    /** M5: size, «letzte …», the chips «Serie», «Neu», «Unvollständig», «Behalte die letzten 10 Folgen». */
    @Test @Config(qualifiers = PHONE)
    fun theStackShowsWhatItsNeighboursShow() {
        stack(LiveRecordingSeries(ruleId = "s1", title = "Testserie s1", count = 2, bytes = 3_000_000_000, latestStart = REVIEW_NOW - 1440 * REVIEW_MIN, newCount = 1, incompleteCount = 1, keepLast = 10, channelId = 1, channelName = "Testsender 1"))
        compose.assertControlsThroughTheList()
        val card = compose.reach(hasTestTag(LiveRuleKeys.stack("s1")))
        val said = card.fetchSemanticsNode().config.getOrNull(SemanticsProperties.ContentDescription).orEmpty().joinToString()
        for (word in listOf(s(R.string.live_rules_kind_series), pluralOf(R.plurals.live_recordings_series_newCount, 1), s(R.string.live_recordings_state_incomplete), pluralOf(R.plurals.live_recordings_retention_keepLast, 10))) {
            assertTrue("«$word» in «$said»", said.contains(word))
        }
        assertTrue(said, said.contains(s(R.string.live_recordings_series_size, "").trim()))
        assertTrue(said, said.contains(s(R.string.live_recordings_series_latest, "").trim()))
    }

    /** M5: without the new fields (a server of early 1.53.0) the stack keeps «Serie» and «Alle Folgen behalten». */
    @Test @Config(qualifiers = PHONE)
    fun aBareStackSaysWhatItKnows() {
        stack(LiveRecordingSeries(ruleId = "s1", title = "Testserie s1", count = 2))
        val said = compose.reach(hasTestTag(LiveRuleKeys.stack("s1"))).fetchSemanticsNode().config.getOrNull(SemanticsProperties.ContentDescription).orEmpty().joinToString()
        assertTrue(said, said.contains(s(R.string.live_recordings_series_keepAll)))
        assertTrue(said, !said.contains(pluralOf(R.plurals.live_recordings_series_newCount, 1)))
    }

    /** N2: the values of the facts of an opened rule begin at one line (at a large font the labels differ most). */
    // Real text widths: the default graphics of Robolectric measure no text.
    @Test @Config(qualifiers = PHONE, fontScale = 2f) @org.robolectric.annotation.GraphicsMode(org.robolectric.annotation.GraphicsMode.Mode.NATIVE)
    fun theFactsStandFlush() {
        val rule = testRule("s1", keepLast = 10)
        show { LiveRulesScreen(com.slouchcat.core.api.generated.models.LiveRuleKind.SERIES, Paged(Loadable.Ready(listOf(rule)), total = 1), mapOf("s1" to Loadable.Ready(LiveRuleDetail(rule))), 1, 0, noRules, guide = true) }
        // «Vor- und Nachlauf» is longer than «Aufbewahren»: the values still begin at one line.
        val values = listOf(s(R.string.live_recordings_scheduled_padding, "2", "10"), s(R.string.live_recordings_retention_untilDeleted), pluralOf(R.plurals.live_rules_keep_last, 10))
        // The texts themselves (the row merges label and value for a screen reader).
        compose.reach(hasText(values[2], substring = true))
        val lefts = values.map { compose.onNode(hasText(it), useUnmergedTree = true).fetchSemanticsNode().boundsInRoot.left }
        assertEquals(lefts[0], lefts[1], 1f)
        assertEquals(lefts[0], lefts[2], 1f)
    }

    /** N6: LS-14 names the rules of the profile before «Planungen ändert nur … selbst.». */
    @Test @Config(qualifiers = PHONE)
    fun theRulesStandBeforeTheSentenceOfTheProfile() {
        val rule = testRule("k1", name = "Testserie k1", actions = readOnlyRuleActions(), owner = LiveRuleOwnedByOtherProfile(profileId = 5, profileName = "Testkind"))
        show {
            LiveProfileRecordingsScreen(
                state = Loadable.Ready(listOf(LiveProfileRecordings(profileId = 5, name = "Testkind", count = 0, bytes = 0, scheduled = 0, rules = 1))),
                open = mapOf(5L to LiveProfileOpen(recordings = Loadable.Empty, scheduled = Loadable.Empty, rules = Loadable.Ready(listOf(rule)))),
                usage = null,
                canPlay = true,
                server = null,
                events = object : LiveProfileRecordingsEvents {
                    override fun onBack() = Unit
                    override fun onOpen(profileId: Long) = Unit
                    override fun onPlay(row: LiveRecordingBrief) = Unit
                    override fun onDelete(row: LiveRecordingBrief) = Unit
                    override fun onRetry() = Unit
                },
                rules = ProfileRules(emptyMap()) {},
            )
        }
        val card = compose.reach(hasTestTag(LiveRuleKeys.rule("k1"))).fetchSemanticsNode().boundsInRoot
        val sentence = compose.reach(hasText(s(R.string.live_recordings_profiles_readOnly, "Testkind"))).fetchSemanticsNode().boundsInRoot
        assertTrue("rules $card before the sentence $sentence", card.bottom <= sentence.top)
    }
}
