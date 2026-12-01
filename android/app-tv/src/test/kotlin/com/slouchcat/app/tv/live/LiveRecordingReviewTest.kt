package com.slouchcat.app.tv.live

import android.graphics.Bitmap
import android.view.KeyEvent
import androidx.activity.ComponentActivity
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.getValue
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.unit.dp
import androidx.test.core.app.ApplicationProvider
import com.slouchcat.app.tv.testing.Dpad
import com.slouchcat.app.tv.testing.TV
import com.slouchcat.app.tv.ui.TvRemoteKeys
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveGuideRow
import com.slouchcat.core.api.generated.models.LiveProfileRecordings
import com.slouchcat.core.api.generated.models.LiveProgrammeBrief
import com.slouchcat.core.api.generated.models.LiveRecordingBrief
import com.slouchcat.core.api.generated.models.LiveRecordingGap
import com.slouchcat.core.api.generated.models.LiveRecordingPreview
import com.slouchcat.core.api.generated.models.LiveRecordingPreviewDefaults
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRetentionSuggestion
import com.slouchcat.core.api.generated.models.LiveWarning
import com.slouchcat.core.api.generated.models.LiveWarningKind
import com.slouchcat.core.browse.live.LiveDeleteQuestion
import com.slouchcat.core.browse.live.LiveGapSummary
import com.slouchcat.core.browse.live.LiveGuideUi
import com.slouchcat.core.browse.live.LiveInstantUi
import com.slouchcat.core.browse.live.LiveInstantUntil
import com.slouchcat.core.browse.live.LivePlanTarget
import com.slouchcat.core.browse.live.LivePlanUi
import com.slouchcat.core.browse.live.LiveProfileOpen
import com.slouchcat.core.browse.live.LiveRecordButton
import com.slouchcat.core.browse.live.LiveRecordingDetail
import com.slouchcat.core.browse.live.LiveRecordingOrigin
import com.slouchcat.core.browse.live.LiveRecordingsUi
import com.slouchcat.core.browse.live.LiveScheduledDay
import com.slouchcat.core.browse.live.LiveScheduledUi
import com.slouchcat.core.browse.live.playOffer
import com.slouchcat.core.browse.testing.brief
import com.slouchcat.core.browse.testing.runningActions
import com.slouchcat.core.browse.testing.testChannel
import com.slouchcat.core.browse.testing.testProgramme
import com.slouchcat.core.browse.testing.testRecording
import com.slouchcat.core.design.SlouchcatTokens
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.Paged
import com.slouchcat.core.media.data.LiveZapList
import com.slouchcat.core.player.LiveState
import com.slouchcat.core.player.RecordingPosition
import com.slouchcat.core.player.RecordingState
import com.slouchcat.core.strings.R
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import java.time.Instant
import java.time.ZoneId

/**
 * The findings of the design review of P18 (round 2, `review-5-design-tv.md`): each with a test that
 * failed before its fix. Focus seen in pixels, layouts by their bounds, contrast measured on the
 * drawn picture (WCAG: text ≥ 4.5:1, signs and lines ≥ 3:1).
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = TV)
class LiveRecordingReviewTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val remote = Dpad(compose)
    private val context = ApplicationProvider.getApplicationContext<android.content.Context>()

    private fun s(id: Int, vararg args: Any) = context.getString(id, *args)

    private val now = System.currentTimeMillis()
    private val minute = 60_000L

    // ---- pixels ------------------------------------------------------------------------------------

    private fun luminance(color: Int): Double {
        fun channel(v: Int): Double = (v / 255.0).let { if (it <= 0.03928) it / 12.92 else Math.pow((it + 0.055) / 1.055, 2.4) }
        return 0.2126 * channel(android.graphics.Color.red(color)) + 0.7152 * channel(android.graphics.Color.green(color)) + 0.0722 * channel(android.graphics.Color.blue(color))
    }

    private fun ratio(a: Int, b: Int): Double {
        val (x, y) = luminance(a) to luminance(b)
        return (maxOf(x, y) + 0.05) / (minOf(x, y) + 0.05)
    }

    private fun pixels(node: SemanticsNodeInteraction): Pair<Bitmap, IntArray> {
        val bitmap = node.captureToImage().asAndroidBitmap()
        return bitmap to IntArray(bitmap.width * bitmap.height).also { bitmap.getPixels(it, 0, bitmap.width, 0, 0, bitmap.width, bitmap.height) }
    }

    /** The most frequent colour of [node] (its ground) and the strongest contrast of any pixel against it. */
    private fun groundAndContrast(node: SemanticsNodeInteraction): Pair<Int, Double> {
        val (_, all) = pixels(node)
        val ground = all.toList().groupingBy { it }.eachCount().maxBy { it.value }.key
        return ground to all.maxOf { ratio(it, ground) }
    }

    // ---- H1, N8, N11: the line of LS-10 shows its focus, is named «Wiedergabeposition», ↓ leads to «Anhalten» ----

    private class PlayerEvents : RecordingPlayerEvents {
        val calls = mutableListOf<String>()
        override fun onTogglePause() { calls += "pause" }
        override fun onSeekTo(positionMs: Long) { calls += "seek:$positionMs" }
        override fun onSeekBy(seconds: Int) { calls += "by:$seconds" }
        override fun onToEdge() { calls += "edge" }
        override fun onAudio(index: Int) = Unit
        override fun onText(index: Int?) = Unit
        override fun onRetry() = Unit
        override fun onBack() = Unit
        override fun position() = RecordingPosition(positionMs = 1_800_000, durationMs = 6_120_000, dateMs = null)
    }

    @Test
    fun h1TheLineOfTheRecordingPlayerShowsItsFocus() {
        val recording = testRecording("r", start = now - 200 * minute, minutes = 90, title = "Testsendung Alpha")
        remote.show { LiveRecordingPlayerScreen(RecordingState(recording = recording, picture = true, playing = true, wantsToPlay = true), RecordingPlayerUi(recording), PlayerEvents(), autoHide = false) }
        remote.ok()
        val line = compose.onNodeWithTag(RecordingPlayerKeys.LINE)
        // N8: its name is the seek bar's, not the third start of LS-09.
        remote.assertFocused(s(R.string.player_seek))
        // The knob with its ring shows only while the line has the focus, and the pixels differ.
        compose.onNodeWithTag(RecordingPlayerKeys.KNOB, useUnmergedTree = true).assertIsDisplayed()
        remote.assertFocusVisible(line, compose.onNode(androidx.compose.ui.test.hasClickAction() and hasAnyAncestor(hasTestTag(RecordingPlayerKeys.PAUSE))))
        // N11: ↓ from the line to «Anhalten», the first button.
        remote.down()
        remote.assertFocused(s(R.string.player_pause))
        compose.onNodeWithTag(RecordingPlayerKeys.KNOB, useUnmergedTree = true).assertDoesNotExist()
        // N6: the time in the words of the player («30:00 von 1:42:00»).
        compose.onNodeWithText(s(R.string.player_time, "30:00", "1:42:00"), substring = true).assertIsDisplayed()
    }

    // ---- H2: a long value of a field keeps the label and its chevrons ----------------------------------

    @Test
    fun h2ALongValueWrapsAndTheLabelStays() {
        val channel = testChannel(2)
        val programme = testProgramme(2, now - 20 * minute, 60, "Testsendung Jetzt")
        val events = object : InstantDialogEvents {
            override fun onUntil(until: LiveInstantUntil) = Unit
            override fun onRetention(choice: LiveRetentionSuggestion) = Unit
            override fun onRecord() = Unit
            override fun onClose() = Unit
            override fun onMine() = Unit
        }
        remote.show { InstantDialog(LiveInstantUi(channel, programme, shifted = true, until = LiveInstantUntil.ProgrammeEnd, programmeEndAt = now + 50 * minute, stoppedEndAt = now + 240 * minute), events, now = now) }
        val field = hasAnyAncestor(hasTestTag(RecordingDialogKeys.UNTIL))
        val label = compose.onNode(hasTestTag(FIELD_LABEL) and field, useUnmergedTree = true)
        val value = compose.onNode(hasTestTag(FIELD_VALUE) and field, useUnmergedTree = true)
        val next = compose.onNode(hasTestTag(FIELD_NEXT) and field, useUnmergedTree = true)
        val labelBounds = label.getBoundsInRoot()
        assertTrue("label ${labelBounds.right - labelBounds.left}", labelBounds.right - labelBounds.left >= 60.dp)
        // The whole value, without «…».
        val layout = mutableListOf<TextLayoutResult>()
        value.fetchSemanticsNode().config[SemanticsActions.GetTextLayoutResult].action?.invoke(layout)
        assertFalse("the value is cut", layout.single().hasVisualOverflow)
        // The chevron after it stays inside the field.
        next.assertIsDisplayed()
        val fieldBounds = compose.onNodeWithTag(RecordingDialogKeys.UNTIL).getBoundsInRoot()
        assertTrue(next.getBoundsInRoot().right <= fieldBounds.right)
    }

    // ---- H3: the ● of the player after `14` 4.10 and 6.12, ≥ 4.5:1 on a bright picture also without a buffer ----

    private class LiveEvents : LivePlayerEvents {
        override fun onZap(direction: Int) = Unit
        override fun onSelect(channel: LiveChannel) = Unit
        override fun onLast() = Unit
        override fun onRetry() = Unit
        override fun onCycleList() = Unit
        override fun onBack() = Unit
        override fun onHome() = Unit
    }

    @Test
    fun h3TheRecordButtonHasItsThreeLooksAndReadsOnABrightPicture() {
        val channels = (1L..3L).map { testChannel(it) }
        val state = LiveState(channel = channels[0], list = channels, since = 0, picture = true, playing = true)
        val ui = LivePlayerUi(list = LiveZapList.All, lists = listOf(LiveZapList.All), zap = channels, all = channels)
        val writing = testRecording("w", state = LiveRecordingState.RECORDING, start = now - 2 * minute, actions = runningActions()).brief()
        val planned = testRecording("p", state = LiveRecordingState.SCHEDULED, start = now + 30 * minute).brief()
        var record by androidx.compose.runtime.mutableStateOf<LiveRecordButton>(LiveRecordButton.Record)
        val white = androidx.compose.ui.graphics.Color.White
        remote.show { LivePlayerScreen(state, ui, null, LiveEvents(), autoHide = false, record = record, surface = { Box(Modifier.fillMaxSize().background(white)) }) }
        remote.ok()
        val button = compose.onNodeWithTag(LivePlayerKeys.RECORD)
        val grounds = mutableMapOf<String, Int>()
        for ((name, look) in listOf("record" to LiveRecordButton.Record, "planned" to LiveRecordButton.Planned(planned), "recording" to LiveRecordButton.Recording(writing))) {
            record = look
            remote.settle()
            val (ground, contrast) = groundAndContrast(button)
            grounds[name] = ground
            assertTrue("$name: ${"%.2f".format(contrast)}:1", contrast >= 4.5)
        }
        // «Geplant» filled light, «Nimmt auf» filled in `live.record`: never the same look.
        assertNotEquals(grounds["planned"], grounds["recording"])
        assertEquals(SlouchcatTokens.Color.Live.Record.Base.toArgb(), grounds["recording"])
    }

    // ---- M1: the third start of LS-09 «Ab Aufnahmebeginn (mit Vorlauf)» ---------------------------------

    private class DetailEvents : LiveRecordingEvents {
        val calls = mutableListOf<String>()
        override fun onTab(tab: LiveTab) = Unit
        override fun onPlay(from: String) { calls += "play:$from" }
        override fun onRetention() = Unit
        override fun onStop() = Unit
        override fun onDelete() = Unit
        override fun onBack() = Unit
        override fun onRetry() = Unit
    }

    private fun detail(recording: com.slouchcat.core.api.generated.models.LiveRecording) = LiveRecordingDetail(
        recording,
        LiveGapSummary.of(recording.gaps, now),
        recording.gaps.filter { it.reason != LiveRecordingGap.Reason.SOURCE_SWITCHED },
        emptyList(),
        recording.playOffer(),
        LiveRecordingOrigin(recording.kind, recording.createdAt),
    )

    @Test
    fun m1TheThirdStartIsReachable() {
        val events = DetailEvents()
        remote.show { LiveRecordingScreen(Loadable.Ready(detail(testRecording("a", start = now - 200 * minute, title = "Testsendung Alpha"))), events, now = now) }
        remote.assertFocused(s(R.string.live_recordings_detail_play))
        remote.down()
        remote.assertFocused(s(R.string.live_rec_player_fromPreRoll))
        remote.ok()
        assertEquals("play:${LiveRecordingPlayRoute.FULL}", events.calls.last())
    }

    // ---- M2: «Aufnahme beenden» is its own question -------------------------------------------------------

    @Test
    fun m2StoppingARunningRecordingAsksAsItself() {
        val calls = mutableListOf<String>()
        val events = object : DeleteDialogEvents {
            override fun onDelete() { calls += "delete" }
            override fun onDismiss() { calls += "dismiss" }
            override fun onStopOnly() { calls += "stop" }
            override fun onStopAndDelete() { calls += "stopDelete" }
        }
        remote.show { DeleteDialog(LiveDeleteQuestion(listOf("w"), 1_000_000_000, "Testsendung Läuft", running = true, appointment = false), events) }
        compose.onNodeWithText(s(R.string.live_recordings_detail_stop)).assertIsDisplayed()
        compose.onNodeWithText(s(R.string.live_recordings_delete_title)).assertDoesNotExist()
        compose.onNodeWithText(s(R.string.live_recordings_delete_final)).assertDoesNotExist()
        compose.onNodeWithText(s(R.string.live_recordings_stop_question, "Testsendung Läuft")).assertIsDisplayed()
        remote.assertFocused(s(R.string.live_recordings_stop_continue))
        // One below the other (round 3, NEU-1).
        remote.down()
        remote.assertFocused(s(R.string.live_recordings_stop_keep))
        remote.ok()
        assertEquals(listOf("stop"), calls)
    }

    // ---- N1: RECORD in the grid opens LD-01 at once, a past programme says why not -------------------

    @Test
    fun n1RecordInTheGridPlansAtOnce() {
        val half = 30 * minute
        val from = (now / half) * half
        val channels = (1L..3L).map { testChannel(it) }
        val rows = channels.map { c -> LiveGuideRow(channel = c, programmes = (-1..2).map { testProgramme(c.id, from + it * half, 30, "Sendung ${c.id}/$it") }) }
        val guide = LiveGuideUi(from = from - half, to = from + 3 * half, rows = Loadable.Ready(rows), total = rows.size)
        val keys = TvRemoteKeys()
        val planned = mutableListOf<String>()
        var past = 0
        val opened = mutableListOf<String>()
        val events = object : LiveGuideEvents {
            override fun onTab(tab: LiveTab) = Unit
            override fun onShift(minutes: Int) = Unit
            override fun onNow() = Unit
            override fun onDay(day: java.time.LocalDate) = Unit
            override fun onTime(time: java.time.LocalTime) = Unit
            override fun onList(list: LiveZapList) = Unit
            override fun onNearEnd() = Unit
            override fun onWatch(channel: LiveChannel) = Unit
            override fun onChannelProgramme(channel: LiveChannel) = Unit
            override fun onSearch() = Unit
            override fun onRetry() = Unit
        }
        remote.show {
            LiveGuideScreen(guide, null, events, details = { ref, _ -> androidx.compose.runtime.LaunchedEffect(ref) { opened += ref } }, remoteKeys = keys, now = now,
                onRecord = { p: LiveProgrammeBrief, _: LiveChannel -> planned += p.title }, onRecordPast = { past++ })
        }
        fun record() {
            compose.runOnUiThread { keys.dispatch(KeyEvent(KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_MEDIA_RECORD)) }
            remote.settle()
        }
        remote.right()
        record()
        assertEquals(1, planned.size)
        assertTrue("no details on the way: $opened", opened.isEmpty())
        // Back to the programme that is over: not planned, said why.
        remote.left(2)
        record()
        assertEquals(1, planned.size)
        assertEquals(1, past)
    }

    // ---- N3, N4: the hatched gap and the dot of a running recording ------------------------------------

    @Test
    fun n3TheStripesOfAGapStandOutFromTheLine() {
        val start = now - 200 * minute
        val recording = testRecording("g", state = LiveRecordingState.INCOMPLETE, start = start, minutes = 90, gaps = listOf(LiveRecordingGap(start + 30 * minute, LiveRecordingGap.Reason.SOURCE_UNREACHABLE, start + 50 * minute)))
        remote.show { LiveRecordingScreen(Loadable.Ready(detail(recording)), DetailEvents(), now = now) }
        val (bitmap, _) = pixels(compose.onNodeWithTag(RecordingKeys.TIMELINE))
        val y = bitmap.height / 2
        val row = (0 until bitmap.width).map { bitmap.getPixel(it, y) }
        val track = row.groupingBy { it }.eachCount().maxBy { it.value }.key
        // Inside the gap (a third of the way through the programme, after the pre-roll) the stripes against the line.
        val gap = row.subList((bitmap.width * 0.35).toInt(), (bitmap.width * 0.45).toInt())
        val ground = gap.groupingBy { it }.eachCount().maxBy { it.value }.key
        val stripe = gap.maxBy { ratio(it, ground) }
        // The stripes against the ground of the gap and against the line they touch at its edges (WCAG 1.4.11).
        assertTrue("stripes on the gap ${"%.2f".format(ratio(stripe, ground))}:1", ratio(stripe, ground) >= 3.0)
        assertTrue("stripes against the line ${"%.2f".format(ratio(stripe, track))}:1", ratio(stripe, track) >= 3.0)
    }

    @Test
    fun n4ARunningRecordingHasTheRedDot() {
        val recording = testRecording("w", state = LiveRecordingState.RECORDING, start = now - 10 * minute, title = "Testsendung Läuft")
        remote.show { LiveRecordingScreen(Loadable.Ready(detail(recording)), DetailEvents(), now = now) }
        val (_, all) = pixels(compose.onNodeWithTag(RecordingKeys.RUNNING_NOTE))
        val red = SlouchcatTokens.Color.Live.Record.Base.toArgb()
        assertTrue("no dot in live.record", all.any { it == red })
    }

    // ---- N5: the rows of LS-11 are centred in their height --------------------------------------------------

    @Test
    fun n5TheAppointmentsAreCentredInTheirRow() {
        val row = testRecording("s", state = LiveRecordingState.SCHEDULED, start = now + 90 * minute, title = "Testsendung Termin").brief()
        val day = Instant.ofEpochMilli(row.start).atZone(ZoneId.systemDefault()).toLocalDate()
        val events = object : LiveScheduledEvents {
            override fun onTab(tab: LiveTab) = Unit
            override fun onNew() = Unit
            override fun onWarnings() = Unit
            override fun onChange(row: LiveRecordingBrief) = Unit
            override fun onCancel(row: LiveRecordingBrief) = Unit
            override fun onGuide() = Unit
            override fun onNearEnd() = Unit
            override fun onRetry() = Unit
        }
        remote.show { LiveScheduledScreen(LiveScheduledUi(Loadable.Ready(listOf(LiveScheduledDay(day, listOf(row)))), 1), events, now = now) }
        val outer = compose.onNodeWithTag(RecordingKeys.scheduled("s")).getBoundsInRoot()
        val inner = compose.onNodeWithTag(RecordingKeys.scheduledTime("s"), useUnmergedTree = true).getBoundsInRoot()
        val outerMid = (outer.top + outer.bottom) / 2
        val innerMid = (inner.top + inner.bottom) / 2
        assertTrue("row ${outerMid} content ${innerMid}", (outerMid - innerMid).value.let { kotlin.math.abs(it) } <= 2f)
    }

    // ---- N6: the kind of a warning in a dialog is its own line, no colon --------------------------------

    @Test
    fun n6TheWarningOfADialogIsNotGluedToItsKind() {
        val programme = testProgramme(3, now + 60 * minute, 90, "Testsendung Plan")
        val preview = LiveRecordingPreview(now + 58 * minute, now + 160 * minute, listOf(LiveWarning(LiveWarningKind.OVERLAP, LiveWarning.Severity.INFO)), LiveRecordingPreviewDefaults(2, 10, LiveRetentionSuggestion._0))
        remote.show { PlanDialog(LivePlanUi(LivePlanTarget.Programme(programme, "Testsender 3"), preview = preview), emptyList(), NoPlanEvents, now = now) }
        compose.onNode(hasText(s(R.string.live_recordings_warningKind_overlap)), useUnmergedTree = true).assertIsDisplayed()
    }

    private object NoPlanEvents : PlanDialogEvents {
        override fun onPre(minutes: Int?) = Unit
        override fun onPost(minutes: Int?) = Unit
        override fun onRetention(choice: LiveRetentionSuggestion) = Unit
        override fun onManual(channelId: Long?, start: Long?, end: Long?, name: String?) = Unit
        override fun onSave() = Unit
        override fun onClose() = Unit
    }

    // ---- N7: LS-14 with the avatar, no «bis du löschst» for another profile's recording ----------------

    @Test
    fun n7TheProfilesHaveTheirAvatarAndNoWrongPerson() {
        val kid = testRecording("kid", start = now - 100 * minute, title = "Testsendung Kind").brief()
        val events = object : LiveProfileRecordingsEvents {
            override fun onTab(tab: LiveTab) = Unit
            override fun onOpenProfile(profileId: Long) = Unit
            override fun onOpen(row: LiveRecordingBrief) = Unit
            override fun onPlay(row: LiveRecordingBrief) = Unit
            override fun onDelete(row: LiveRecordingBrief, owner: String) = Unit
            override fun onRetry() = Unit
            override fun onBack() = Unit
        }
        remote.show { LiveProfileRecordingsScreen(Loadable.Ready(listOf(LiveProfileRecordings(9, "Mia", 1, 1_000_000_000))), mapOf(9L to LiveProfileOpen(Loadable.Ready(listOf(kid)), null)), null, canPlay = true, events = events, now = now) }
        compose.onNodeWithTag(RecordingKeys.avatar(9), useUnmergedTree = true).assertIsDisplayed()
        compose.onNodeWithText(s(R.string.live_recordings_retention_unlimited), substring = true).assertDoesNotExist()
        compose.onNodeWithText(s(R.string.live_recordings_retention_unlimitedOther), substring = true).assertIsDisplayed()
    }

    // ---- N9: OK on the last value keeps it --------------------------------------------------------------------

    @Test
    fun n9OkOnTheLastValueStaysThere() {
        var saved: LiveRetentionSuggestion? = null
        remote.show { RetentionDialog("Testsendung", LiveRetentionSuggestion._90, onSave = { saved = it }, onDismiss = {}) }
        remote.ok()
        remote.down()
        remote.right()
        remote.ok()
        assertEquals(LiveRetentionSuggestion._90, saved)
    }

    // ---- N10: LD-03 shows its summary and its buttons without scrolling ---------------------------------

    @Test
    fun n10TheManualRecordingFitsTheScreen() {
        val ui = LivePlanUi(LivePlanTarget.Manual(), pre = 0, post = 0, retention = LiveRetentionSuggestion._0, channelId = 2, start = now + 60 * minute, end = now + 120 * minute)
        remote.show { PlanDialog(ui, listOf(testChannel(2)), NoPlanEvents, now = now) }
        val screen = compose.onNodeWithTag(RecordingDialogKeys.CHANNEL).getBoundsInRoot()
        assertTrue(screen.top >= 0.dp)
        val save = compose.onNodeWithTag(RecordingDialogKeys.SAVE).getBoundsInRoot()
        val root = compose.onRootBounds()
        assertTrue("save at ${save.bottom} of ${root}", save.bottom <= root)
        compose.onNodeWithTag(RecordingDialogKeys.SAVE).assertIsDisplayed()
    }

    private fun androidx.compose.ui.test.junit4.AndroidComposeTestRule<*, *>.onRootBounds() = onNode(androidx.compose.ui.test.isRoot()).getBoundsInRoot().bottom

    // ---- N12: «Zum Programm», and «Neu» with the unwatched ones that have gaps -----------------------------

    @Test
    fun n12NewHasTheUnwatchedWithGaps() {
        val incomplete = testRecording("inc", state = LiveRecordingState.INCOMPLETE, start = now - 300 * minute, title = "Testsendung Lücke").brief()
        val events = object : LiveRecordingsEvents {
            override fun onTab(tab: LiveTab) = Unit
            override fun onOpen(row: LiveRecordingBrief) = Unit
            override fun onScheduled() = Unit
            override fun onNew() = Unit
            override fun onProfiles() = Unit
            override fun onGuide() = Unit
            override fun onNearEnd(row: String) = Unit
            override fun onRetry() = Unit
        }
        remote.show { LiveRecordingsScreen(LiveRecordingsUi(), Paged(Loadable.Empty), Paged(Loadable.Ready(listOf(incomplete)), 1), Paged(Loadable.Empty), null, events, now = now) }
        compose.onNodeWithTag(RecordingKeys.card(RecordingKeys.ROW_NEW, "inc")).assertIsDisplayed()
    }
}
