package com.slouchcat.app.tv.recordings

import androidx.activity.ComponentActivity
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.performSemanticsAction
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
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannelList
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.api.generated.models.LiveRecordingMatchHit
import com.slouchcat.core.api.generated.models.LiveRecordingMetadata
import com.slouchcat.core.api.generated.models.LiveRecordingProgramme
import com.slouchcat.core.api.generated.models.LiveRecordingView
import com.slouchcat.core.browse.testing.FakeHome
import com.slouchcat.core.browse.testing.FakeRadio
import com.slouchcat.core.browse.testing.FakeRecordings
import com.slouchcat.core.browse.testing.liveRecording
import com.slouchcat.core.browse.testing.recordingRule
import com.slouchcat.core.browse.testing.sessionInfo
import com.slouchcat.core.player.testing.FakeLiveTvPlayer
import com.slouchcat.core.strings.R
import java.util.concurrent.TimeUnit
import kotlin.coroutines.EmptyCoroutineContext
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper

/**
 * «Metadaten korrigieren» as a page of its own on the TV (concept 32, package 7 step C7; E-M6,
 * E-M7; rule 8): offered on the details and in the menu of an episode only with `canEdit`; the
 * keys have the focus, the title is the first search, «Suchen» needs two characters, a failed search
 * says why, no hit says so, the current choice is marked («Programmdaten behalten» without a match),
 * saving goes back to where it came from, which reads again; Back leaves without saving; a recording
 * that is gone says so; every control reachable and named at two widths.
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = TV)
class RecordingMatchPageTest {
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

    private fun selected(tag: String) = compose.onAllNodes(hasTestTag(tag)).fetchSemanticsNodes().any { it.config.getOrElse(SemanticsProperties.Selected) { false } }

    private fun enabled(tag: String) = compose.onAllNodes(hasTestTag(tag)).fetchSemanticsNodes().single().config.contains(SemanticsProperties.Disabled).not()

    private fun focusOn(tag: String) {
        compose.onNode(hasTestTag(tag)).requestFocus()
        remote.settle()
    }

    /** Presses the key [ch] of the page's keyboard. */
    private fun key(ch: Char) {
        compose.onNode(hasContentDescription(ch.toString()) and hasClickAction() and hasAnyAncestor(hasTestTag(RecordingMatchKeys.PAGE))).performSemanticsAction(SemanticsActions.OnClick)
        remote.settle()
    }

    private fun hitLine(year: String, kind: Int) = listOf(year, s(kind)).joinToString(s(R.string.format_separator))

    private fun programme(title: String, season: Int? = null, episode: Int? = null) = LiveRecordingProgramme(
        start = java.time.OffsetDateTime.parse("2026-12-20T20:15:00Z"),
        end = java.time.OffsetDateTime.parse("2026-12-20T21:45:00Z"),
        title = title,
        season = season,
        episode = episode,
    )

    private fun film(n: Int = 4, canEdit: Boolean = true, metadata: LiveRecordingMetadata? = null) =
        liveRecording(n, canEdit = canEdit).copy(programme = programme("Tatort"), metadata = metadata)

    private fun library(vararg list: LiveRecording, rules: Boolean = false) = FakeRecordings(
        views = mutableMapOf(LiveRecordingView.LiveRecordingViewLibrary to list.toMutableList()),
        ruleList = if (rules) mutableListOf(recordingRule("r1", seriesKey = "s1")) else mutableListOf(),
    ).apply {
        list.forEach { singles[it.id] = it }
        hits = HITS
    }

    /** From the card [id] to its details and with «Zuordnung korrigieren» to the correction. */
    private fun openMatch(id: String) {
        focusOn(RecordingTileKeys.fallback(id))
        remote.ok()
        idle(FRAME)
        assertTrue(remote.focusedLabel(), focused(RecordingDetailKeys.MATCH))
        remote.ok()
        idle(FRAME)
        assertTrue(exists(RecordingMatchKeys.PAGE))
    }

    @Test
    fun theDetailsOfferTheCorrectionWhoseKeysHaveTheFocusAndTheTitleIsTheFirstSearch() {
        val recordings = library(film())
        open(recordings)
        openMatch("rec-4")
        // The keys have the focus; the title of the programme data was searched once.
        remote.assertFocused("q")
        assertEquals(listOf("searchMatch rec-4 Tatort null"), recordings.calls.filter { it.startsWith("searchMatch") })
        pages.waitFor("Tatort: Im Schmerz geboren")
        pages.waitFor(s(R.string.liveTv_recordings_match_title))
        // Without a match «Programmdaten behalten» is chosen, its words say so.
        assertTrue(selected(RecordingMatchKeys.KEEP))
        pages.waitFor(s(R.string.liveTv_recordings_match_keepNone))
        pages.waitFor(s(R.string.liveTv_recordings_match_assignedNone))
        pages.waitFor(s(R.string.liveTv_recordings_match_scopeRecording))
        // The hits carry year and kind, no picture.
        pages.waitFor(hitLine("2008", R.string.liveTv_recordings_detail_media_movie))
        assertTrue(enabled(RecordingMatchKeys.SEARCH))
        assertTrue(enabled(RecordingMatchKeys.SAVE))
    }

    @Test
    fun choosingAHitAndSavingGoesBackToTheDetailsWhichReadTheRecordingAgain() {
        val recordings = library(film())
        open(recordings)
        openMatch("rec-4")
        pages.waitFor("Tatort: Im Schmerz geboren")
        focusOn(RecordingMatchKeys.hit(HITS[0]))
        remote.ok()
        assertTrue(selected(RecordingMatchKeys.hit(HITS[0])))
        assertFalse(selected(RecordingMatchKeys.KEEP))
        val reads = recordings.calls.count { it == "recording rec-4" }
        focusOn(RecordingMatchKeys.SAVE)
        remote.ok()
        idle(FRAME)
        assertTrue(recordings.calls.toString(), recordings.calls.contains("setMatch rec-4 movie 101 null null"))
        pages.waitFor(s(R.string.liveTv_recordings_match_done_matched))
        assertTrue(exists(RecordingDetailKeys.PAGE))
        assertFalse(exists(RecordingMatchKeys.PAGE))
        assertTrue(recordings.calls.toString(), recordings.calls.count { it == "recording rec-4" } > reads)
        // The focus is back on the button it left from.
        assertTrue(remote.focusedLabel(), focused(RecordingDetailKeys.MATCH))
    }

    @Test
    fun keepingTheProgrammeDataClearsTheMatchAndAMatchedOneIsChosenFirst() {
        val matched = LiveRecordingMetadata(
            match = LiveRecordingMetadata.Match.LiveRecordingMatchAuto,
            media = LiveRecordingMetadata.Media.LiveRecordingMediaMovie,
            tmdbId = 102,
            title = "Tatort: Borowski",
            year = 2019,
        )
        val recordings = library(film(metadata = matched))
        open(recordings)
        openMatch("rec-4")
        pages.waitFor(hitLine("2019", R.string.liveTv_recordings_detail_media_movie))
        // The current match is the chosen hit; keeping the programme data removes it.
        assertTrue(selected(RecordingMatchKeys.hit(HITS[1])))
        assertFalse(selected(RecordingMatchKeys.KEEP))
        pages.waitFor(s(R.string.liveTv_recordings_match_keepRemoves))
        focusOn(RecordingMatchKeys.KEEP)
        remote.ok()
        assertTrue(selected(RecordingMatchKeys.KEEP))
        focusOn(RecordingMatchKeys.SAVE)
        remote.ok()
        idle(FRAME)
        assertTrue(recordings.calls.toString(), recordings.calls.contains("clearMatch rec-4"))
        pages.waitFor(s(R.string.liveTv_recordings_match_done_unmatched))
        assertTrue(exists(RecordingDetailKeys.PAGE))
    }

    @Test
    fun searchNeedsTwoCharactersAndALockedButtonHandsTheFocusToTheKeys() {
        val recordings = library(film())
        open(recordings)
        openMatch("rec-4")
        pages.waitFor("Tatort: Im Schmerz geboren")
        focusOn(RecordingMatchKeys.SEARCH)
        // Cleared with «Leeren»: «Suchen» locks and the sentence asks for two characters.
        compose.onNode(hasContentDescription(s(R.string.tv_search_clear)) and hasClickAction()).performSemanticsAction(SemanticsActions.OnClick)
        remote.settle()
        idle(FRAME)
        assertFalse(enabled(RecordingMatchKeys.SEARCH))
        key('k')
        assertFalse(enabled(RecordingMatchKeys.SEARCH))
        key('o')
        assertTrue(enabled(RecordingMatchKeys.SEARCH))
        focusOn(RecordingMatchKeys.SEARCH)
        remote.ok()
        idle(FRAME)
        assertEquals("searchMatch rec-4 ko null", recordings.calls.last { it.startsWith("searchMatch") })
        // A keyboard of the TV deletes while «Suchen» has the focus: it locks, the focus goes to the keys.
        assertTrue(focused(RecordingMatchKeys.SEARCH))
        remote.press(Key.Backspace)
        idle(FRAME)
        assertFalse(enabled(RecordingMatchKeys.SEARCH))
        remote.assertFocused("q")
    }

    @Test
    fun aFailedSearchSaysWhyAndNoHitSaysSo() {
        val recordings = library(film()).apply { nextFailures["searchMatch"] = ApiResult.Failed(502, "tmdb_unreachable") }
        open(recordings)
        openMatch("rec-4")
        pages.waitFor(s(R.string.errors_code_tmdb_unreachable))
        assertTrue(exists(RecordingMatchKeys.FAILED))
        // Searched again: nothing found this time.
        recordings.hits = emptyList()
        focusOn(RecordingMatchKeys.SEARCH)
        remote.ok()
        idle(FRAME)
        pages.waitFor(s(R.string.liveTv_recordings_match_none, "Tatort"))
        assertFalse(exists(RecordingMatchKeys.FAILED))
        // «Programmdaten behalten» stays to choose.
        assertTrue(exists(RecordingMatchKeys.KEEP))
    }

    @Test
    fun aRefusedSaveStaysOnThePageWithItsWords() {
        val recordings = library(film()).apply { nextFailures["clearMatch"] = ApiResult.Failed(403, "recording_not_yours") }
        open(recordings)
        openMatch("rec-4")
        pages.waitFor("Tatort: Im Schmerz geboren")
        focusOn(RecordingMatchKeys.SAVE)
        remote.ok()
        idle(FRAME)
        pages.waitFor(s(R.string.errors_code_recording_not_yours))
        assertTrue(exists(RecordingMatchKeys.PAGE))
        assertTrue(remote.focusedLabel(), focused(RecordingMatchKeys.SAVE))
    }

    @Test
    fun backLeavesWithoutSavingAndEveryControlIsReachableAndNamed() {
        val recordings = library(film())
        open(recordings)
        openMatch("rec-4")
        pages.waitFor("Tatort: Im Schmerz geboren")
        assertControlsOf(RecordingMatchKeys.PAGE)
        remote.assertFocusVisible(compose.onNode(hasTestTag(RecordingMatchKeys.KEEP)), compose.onNode(hasTestTag(RecordingMatchKeys.hit(HITS[0]))))
        remote.back()
        idle(FRAME)
        assertTrue(exists(RecordingDetailKeys.PAGE))
        assertFalse(exists(RecordingMatchKeys.PAGE))
        assertTrue(recordings.calls.none { it.startsWith("setMatch") || it.startsWith("clearMatch") })
        assertTrue(remote.focusedLabel(), focused(RecordingDetailKeys.MATCH))
    }

    /** N-9 of the code review of 7c: Back with the device's keyboard open closes it; the page stays, the focus is on its key. */
    @Test
    fun backWithTheDeviceKeyboardOpenClosesItAndStaysOnThePage() {
        val recordings = library(film())
        open(recordings)
        openMatch("rec-4")
        pages.waitFor("Tatort: Im Schmerz geboren")
        remote.up(2)
        repeat(KEYBOARD_STEPS) { if (!remote.focusedLabel().contains(s(R.string.tv_search_deviceKeyboard))) remote.right() }
        remote.assertFocused(s(R.string.tv_search_deviceKeyboard))
        remote.ok()
        idle(FRAME)
        remote.back()
        idle(FRAME)
        assertTrue(exists(RecordingMatchKeys.PAGE))
        remote.assertFocused(s(R.string.tv_search_deviceKeyboard))
        assertTrue(recordings.calls.none { it.startsWith("setMatch") || it.startsWith("clearMatch") })
    }

    /** N-9: the page reached for a recording the profile may no longer change says why, with a way back (rule 12). */
    @Test
    fun thePageOfARecordingThatMayNoLongerBeChangedSaysWhy() {
        val recordings = library(film())
        open(recordings)
        focusOn(RecordingTileKeys.fallback("rec-4"))
        remote.ok()
        idle(FRAME)
        assertTrue(focused(RecordingDetailKeys.MATCH))
        // Meanwhile the server says the profile may not change it.
        recordings.singles["rec-4"] = film(canEdit = false)
        remote.ok()
        idle(FRAME)
        assertTrue(exists(RecordingMatchKeys.PAGE))
        pages.waitFor(s(R.string.liveTv_recordings_detail_notYours))
        assertTrue(remote.focusedLabel(), focused(RecordingDetailKeys.BACK))
        assertFalse(exists(RecordingMatchKeys.SAVE))
        remote.ok()
        idle(FRAME)
        assertFalse(exists(RecordingMatchKeys.PAGE))
        assertTrue(recordings.calls.none { it.startsWith("setMatch") || it.startsWith("clearMatch") })
    }

    /** N-9: OK twice on «Speichern» before the answer saves once. */
    @Test
    fun okTwiceOnSaveSavesOnce() {
        val recordings = library(film())
        open(recordings)
        openMatch("rec-4")
        pages.waitFor("Tatort: Im Schmerz geboren")
        focusOn(RecordingMatchKeys.hit(HITS[0]))
        remote.ok()
        recordings.matchWait = SLOW_ANSWER
        focusOn(RecordingMatchKeys.SAVE)
        remote.ok()
        idle(FRAME)
        // The answer is not there yet: the page stays, a second OK saves nothing more.
        assertTrue(exists(RecordingMatchKeys.PAGE))
        remote.ok()
        idle(SLOW_ANSWER * 2)
        assertEquals(recordings.calls.toString(), 1, recordings.calls.count { it.startsWith("setMatch") })
        assertTrue(exists(RecordingDetailKeys.PAGE))
    }

    /** N-9: saved from the menu of an episode, the page of the series comes back and reads its episodes again. */
    @Test
    fun savedFromTheSeriesTheSeriesReadsAgain() {
        val episode = liveRecording(7, seriesKey = "s1").copy(programme = programme("Tatort"))
        val recordings = library(episode, rules = true)
        open(recordings)
        focusOn(RecordingTileKeys.fallback("r1"))
        remote.ok()
        idle(FRAME)
        assertTrue(exists(RecordingSeriesKeys.PAGE))
        focusOn(RecordingSeriesKeys.episode("rec-7"))
        remote.press(Key.Menu)
        idle(FRAME)
        focusOn(RecordingSeriesKeys.MENU_MATCH)
        remote.ok()
        idle(FRAME)
        assertTrue(exists(RecordingMatchKeys.PAGE))
        pages.waitFor("Tatort: Im Schmerz geboren")
        val reads = recordings.calls.count { it.startsWith("list library") && "s=s1" in it }
        focusOn(RecordingMatchKeys.hit(HITS[0]))
        remote.ok()
        focusOn(RecordingMatchKeys.SAVE)
        remote.ok()
        idle(FRAME)
        assertTrue(exists(RecordingSeriesKeys.PAGE))
        assertTrue(recordings.calls.toString(), recordings.calls.count { it.startsWith("list library") && "s=s1" in it } > reads)
    }

    @Test
    fun withoutTheRightToChangeThereIsNoCorrection() {
        open(library(film(canEdit = false)))
        focusOn(RecordingTileKeys.fallback("rec-4"))
        remote.ok()
        idle(FRAME)
        assertTrue(exists(RecordingDetailKeys.PAGE))
        assertFalse(exists(RecordingDetailKeys.MATCH))
    }

    @Test
    fun aRecordingGoneMeanwhileSaysSoWithAWayBack() {
        val recordings = library(film())
        open(recordings)
        focusOn(RecordingTileKeys.fallback("rec-4"))
        remote.ok()
        idle(FRAME)
        recordings.singles.clear()
        remote.ok()
        idle(FRAME)
        pages.waitFor(s(R.string.liveTv_recordings_detail_notFound))
        assertTrue(remote.focusedLabel(), focused(RecordingDetailKeys.BACK))
        assertTrue(recordings.calls.none { it.startsWith("searchMatch") })
        remote.ok()
        idle(FRAME)
        assertTrue(exists(RecordingDetailKeys.PAGE))
    }

    @Test
    fun theMenuOfAnEpisodeCorrectsThisEpisodeWithItsSeasonAndNumber() {
        val episode = liveRecording(7, seriesKey = "s1").copy(programme = programme("Die Fluglinie", season = 1, episode = 2))
        val recordings = library(episode, liveRecording(8, seriesKey = "s1"), rules = true)
        open(recordings)
        focusOn(RecordingTileKeys.fallback("r1"))
        remote.ok()
        idle(FRAME)
        focusOn(RecordingSeriesKeys.episode("rec-7"))
        remote.press(Key.Menu)
        idle(FRAME)
        assertTrue(focused(RecordingSeriesKeys.MENU_OPEN))
        remote.down()
        assertTrue(remote.focusedLabel(), focused(RecordingSeriesKeys.MENU_MATCH))
        remote.ok()
        idle(FRAME)
        assertTrue(exists(RecordingMatchKeys.PAGE))
        pages.waitFor(s(R.string.liveTv_recordings_match_scopeEpisode))
        assertEquals("searchMatch rec-7 Die Fluglinie null", recordings.calls.last { it.startsWith("searchMatch") })
        pages.waitFor(hitLine("2025", R.string.liveTv_recordings_detail_media_show))
        focusOn(RecordingMatchKeys.hit(HITS[2]))
        remote.ok()
        focusOn(RecordingMatchKeys.SAVE)
        remote.ok()
        idle(FRAME)
        assertTrue(recordings.calls.toString(), recordings.calls.contains("setMatch rec-7 show 103 1 2"))
        // Back on the series, which reads again.
        assertTrue(exists(RecordingSeriesKeys.PAGE))
    }

    /** The second width (rule 8): every control of the correction at 1280 × 720 dp. */
    @Test
    @Config(qualifiers = WIDE_TV)
    fun atTheSecondWidthEveryControlOfTheCorrectionIsReachable() {
        open(library(film()))
        openMatch("rec-4")
        pages.waitFor("Tatort: Im Schmerz geboren")
        assertControlsOf(RecordingMatchKeys.PAGE)
    }

    private fun assertControlsOf(tag: String) {
        val inside = hasAnyAncestor(hasTestTag(tag))
        remote.assertEveryControlReachable(inside, max = 80)
        compose.onAllNodes(hasClickAction() and inside).fetchSemanticsNodes().forEach { node -> assertTrue("unlabelled control", label(node).isNotBlank()) }
    }

    private companion object {
        const val FRAME = 100L

        /** The second width (rule 8): a TV that reports 1280 × 720 dp. */
        const val WIDE_TV = "w1280dp-h720dp-land-television-xhdpi"

        const val KEYBOARD_STEPS = 4
        const val SLOW_ANSWER = 1_000L

        val HITS = listOf(
            LiveRecordingMatchHit(media = LiveRecordingMatchHit.Media.LiveRecordingHitMovie, tmdbId = 101, title = "Tatort: Im Schmerz geboren", year = 2008),
            LiveRecordingMatchHit(media = LiveRecordingMatchHit.Media.LiveRecordingHitMovie, tmdbId = 102, title = "Tatort: Borowski", year = 2019),
            LiveRecordingMatchHit(media = LiveRecordingMatchHit.Media.LiveRecordingHitShow, tmdbId = 103, title = "Die Fluglinie", year = 2025),
        )
    }
}
