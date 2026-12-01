package com.slouchcat.app.mobile.live

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.ComposeContentTestRule
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.text.TextLayoutResult
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveDayEntry
import com.slouchcat.core.api.generated.models.LiveDayProgramme
import com.slouchcat.core.api.generated.models.LiveProfileRecordings
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveProgrammeAllOfActions
import com.slouchcat.core.api.generated.models.LiveRecordingBrief
import com.slouchcat.core.api.generated.models.LiveRecordingGap
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveReminderLead
import com.slouchcat.core.api.generated.models.LiveRetentionSuggestion
import com.slouchcat.core.api.generated.models.LiveWarningKind
import com.slouchcat.core.browse.live.LiveDayUi
import com.slouchcat.core.browse.live.LiveGapSummary
import com.slouchcat.core.browse.live.LiveProfileOpen
import com.slouchcat.core.browse.live.LiveRecordButton
import com.slouchcat.core.browse.live.LiveRecordMark
import com.slouchcat.core.browse.live.LiveRecordingDetail
import com.slouchcat.core.browse.live.LiveRecordingOrigin
import com.slouchcat.core.browse.live.LiveScheduledDay
import com.slouchcat.core.browse.live.LiveScheduledUi
import com.slouchcat.core.browse.live.deleteQuestion
import com.slouchcat.core.browse.live.playOffer
import com.slouchcat.core.browse.testing.brief
import com.slouchcat.core.browse.testing.testChannel
import com.slouchcat.core.browse.testing.testRecording
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatTokens
import com.slouchcat.core.media.Loadable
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
import org.robolectric.annotation.GraphicsMode
import kotlin.math.abs

private const val NARROW = "w360dp-h800dp"
private const val MINUTE = 60_000L

/** The lines a text node was laid out in. */
private fun ComposeContentTestRule.lines(matcher: SemanticsMatcher): Int {
    val node = onNode(matcher, useUnmergedTree = true).fetchSemanticsNode()
    val results = mutableListOf<TextLayoutResult>()
    node.config[SemanticsActions.GetTextLayoutResult].action?.invoke(results)
    return results.single().lineCount
}

private fun ComposeContentTestRule.bounds(matcher: SemanticsMatcher): Rect = onNode(matcher, useUnmergedTree = true).fetchSemanticsNode().boundsInRoot

/** WCAG contrast of two colours. */
private fun contrast(a: Color, b: Color): Double {
    val (hi, lo) = listOf(a.luminance(), b.luminance()).sortedDescending()
    return (hi + 0.05) / (lo + 0.05)
}

/**
 * The findings of the independent design review of stage 5 on the phone
 * (`review-5-design-phone.md`, H1, H2, M1 to M9 and the low ones that are testable), each a test
 * that was red before its fix.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class LiveRecordingReviewTest {
    @get:Rule
    val compose = createComposeRule()

    private val events = mutableListOf<String>()
    private val running = testRecording("r1", LiveRecordingState.RECORDING, start = NOW - 29 * MINUTE, title = "Testlauf mit einem langen Titel").brief()

    private fun deleteSheet(row: LiveRecordingBrief) = compose.setContent {
        LiveTest {
            DeleteSheet(deleteQuestion(listOf(row)), onDelete = { events += "delete" }, onClose = { events += "close" }, onStopOnly = { events += "stopOnly" }, onStopAndDelete = { events += "stopAndDelete" })
        }
    }

    /** H1: the three answers of a running one under each other at full width, every word whole. */
    private fun threeAnswers() {
        deleteSheet(running)
        val root = compose.onAllNodes(androidx.compose.ui.test.isRoot()).fetchSemanticsNodes().maxBy { it.boundsInRoot.width }.boundsInRoot
        val tags = listOf(LiveRecordingSheetKeys.CANCEL, LiveRecordingSheetKeys.STOP_ONLY, LiveRecordingSheetKeys.SUBMIT)
        val boxes = tags.map { compose.onNodeWithTag(it).fetchSemanticsNode().boundsInRoot }
        boxes.forEach { assertTrue("$it is not as wide as the sheet ($root)", it.width >= root.width * 0.8f) }
        assertTrue("not under each other: $boxes", boxes[0].bottom <= boxes[1].top && boxes[1].bottom <= boxes[2].top)
        for (text in listOf(R.string.common_cancel, R.string.live_recordings_delete_stopOnly, R.string.live_recordings_delete_stopAndDelete)) {
            assertEquals("«${s(text)}» broke", 1, compose.lines(hasText(s(text))))
        }
    }

    @Test @Config(qualifiers = NARROW)
    fun h1ThreeAnswersNarrow() = threeAnswers()

    @Test @Config(qualifiers = NARROW, fontScale = 2f)
    fun h1ThreeAnswersNarrowLargeFont() = threeAnswers()

    /** N1: two answers at 200 % stand under each other too. */
    @Test @Config(qualifiers = NARROW, fontScale = 2f)
    fun n1TwoAnswersLargeFont() {
        deleteSheet(testRecording("r2", start = NOW - 1440 * MINUTE).brief())
        val a = compose.onNodeWithTag(LiveRecordingSheetKeys.CANCEL).fetchSemanticsNode().boundsInRoot
        val b = compose.onNodeWithTag(LiveRecordingSheetKeys.SUBMIT).fetchSemanticsNode().boundsInRoot
        assertTrue("side by side: $a $b", a.bottom <= b.top)
        assertEquals(1, compose.lines(hasText(s(R.string.live_recordings_delete_confirm))))
    }

    /** H2: «Zeit aufnehmen» under the words of the gap, no column of letters at 200 %. */
    @Test @Config(qualifiers = NARROW, fontScale = 2f)
    fun h2RecordTimeUnderTheGap() {
        val channel = CHANNELS[0]
        val from = NOW + 59 * MINUTE
        val entries = listOf(LiveDayEntry(programme = running(channel)), LiveDayEntry(gapFrom = from, gapTo = from + 120 * MINUTE))
        compose.setContent {
            LiveTest {
                LiveDayScreen(LiveDayUi((0L until 7L).map { TODAY.plusDays(it) }, TODAY, Loadable.Ready(LiveDayProgramme(channel, TODAY, ZONE.id, true, entries)), channel), null, object : LiveDayEvents {
                    override fun onBack() = Unit
                    override fun onDay(day: java.time.LocalDate) = Unit
                    override fun onWatch(channel: LiveChannel) = Unit
                    override fun onFavorite() = Unit
                    override fun onOpen(ref: String) = Unit
                    override fun onMenu(ref: String) = Unit
                    override fun onRetry() = Unit
                }, recordTime = true)
            }
        }
        val button = compose.reach(hasTestTag(LiveDayKeys.recordTime(from))).fetchSemanticsNode().boundsInRoot
        val words = compose.bounds(hasText(s(R.string.live_epg_none)) and SemanticsMatcher("in the gap") { it.boundsInRoot.top >= button.top - 400f && it.boundsInRoot.bottom <= button.bottom })
        assertTrue("the button is not under the words: $words $button", button.top >= words.bottom)
        assertTrue("a column of letters", compose.lines(hasText(s(R.string.live_epg_none)) and SemanticsMatcher("in the gap") { it.boundsInRoot.bottom <= button.top }) <= 2)
        assertEquals(1, compose.lines(hasText(s(R.string.live_rec_recordTime))))
    }

    /** M1: over a bright picture the title and the times keep 4.5:1. */
    private fun brightPicture() {
        val r = testRecording("p1", LiveRecordingState.COMPLETED, start = NOW - 90 * MINUTE, minutes = 60, title = "Testlauf")
        compose.setContent {
            LiveTest {
                LiveRecordingPlayerScreen(
                    Loadable.Ready(r),
                    RecordingState(recording = r, picture = true, playing = true, wantsToPlay = true),
                    playerEvents,
                    surface = { Box(Modifier.fillMaxSize().background(Color.White)) },
                    screenReader = true,
                )
            }
        }
        compose.waitUntil(5_000) { compose.onAllNodes(hasTestTag(LiveRecordingPlayerKeys.SEEK)).fetchSemanticsNodes().isNotEmpty() }
        val image = compose.onRoot().captureToImage().asAndroidBitmap()
        val title = compose.bounds(hasText("Testlauf") and SemanticsMatcher("in the controls") { it.boundsInRoot.top < 200f })
        val text = com.slouchcat.core.design.SlouchcatColors().tx
        // Beside the title, on the ground the text stands on.
        val x = (title.right + 8f).toInt().coerceAtMost(image.width - 1)
        val y = title.center.y.toInt()
        val ground = Color(image.getPixel(x, y))
        assertTrue("title on ${ground}: ${contrast(text, ground)}", contrast(text, ground) >= 4.5)
    }

    @Test @Config(qualifiers = PHONE)
    fun m1BrightPictureUpright() = brightPicture()

    @Test @Config(qualifiers = TABLET)
    fun m1BrightPictureAcross() {
        brightPicture()
        // Across the times stand on the picture too.
        val image = compose.onRoot().captureToImage().asAndroidBitmap()
        val seek = compose.onNodeWithTag(LiveRecordingPlayerKeys.SEEK).fetchSemanticsNode().boundsInRoot
        val ground = Color(image.getPixel(seek.center.x.toInt(), (seek.bottom + 4f).toInt()))
        assertTrue("times on $ground", contrast(com.slouchcat.core.design.SlouchcatColors().tx, ground) >= 4.5)
    }

    private val playerEvents = object : LiveRecordingPlayerEvents {
        override fun onBack() = Unit
        override fun onTogglePause() = Unit
        override fun onSeekBy(seconds: Int) = Unit
        override fun onSeekTo(positionMs: Long) = Unit
        override fun onToEdge() = Unit
        override fun onAudio(index: Int) = Unit
        override fun onText(index: Int?) = Unit
        override fun onDetails() = Unit
        override fun onRetry() = Unit
        override fun position() = RecordingPosition(5 * MINUTE, 70 * MINUTE, null)
    }

    /** M3 and N9: the ● filled as the web («Nimmt auf» red with dark text, «Geplant» light), «Nimmt auf · 0:29». */
    @Test @Config(qualifiers = PHONE)
    fun m3TheRecordButtonIsFilled() {
        val planned = testRecording("a1", LiveRecordingState.SCHEDULED, start = NOW + 60 * MINUTE).brief()
        compose.setContent {
            LiveTest {
                androidx.compose.foundation.layout.Column {
                    RecordButton(LiveRecordButton.Record, NOW, {}, {}, {}, Modifier.testTag("b-record"))
                    RecordButton(LiveRecordButton.Planned(planned), NOW, {}, {}, {}, Modifier.testTag("b-planned"))
                    RecordButton(LiveRecordButton.Recording(running), NOW, {}, {}, {}, Modifier.testTag("b-recording"))
                }
            }
        }
        val c = com.slouchcat.core.design.SlouchcatColors()
        fun fillOf(tag: String): Color {
            val image = compose.onNodeWithTag(tag, useUnmergedTree = true).captureToImage().asAndroidBitmap()
            return Color(image.getPixel((6 * compose.density.density).toInt(), image.height / 2))
        }
        assertClose(SlouchcatTokens.Color.Live.Record.Base, fillOf("b-recording"))
        assertClose(c.tx, fillOf("b-planned"))
        assertClose(c.bg, fillOf("b-record"))
        compose.onNode(hasText(s(R.string.live_rec_runningFor, "0:29")), useUnmergedTree = true).assertExists()
    }

    private fun assertClose(expected: Color, actual: Color) {
        assertTrue("$actual is not $expected", abs(expected.red - actual.red) < 0.06f && abs(expected.green - actual.green) < 0.06f && abs(expected.blue - actual.blue) < 0.06f)
    }

    /** M4: the chosen tab «Aufnahmen» is scrolled into view at 360 dp. */
    @Test @Config(qualifiers = NARROW, fontScale = 2f)
    fun m4TheChosenTabIsInView() {
        compose.setContent { LiveTest { LiveTabs(LiveTab.Recordings, {}, guide = true, recordings = true) } }
        compose.waitForIdle()
        val root = compose.onRoot().fetchSemanticsNode().boundsInRoot
        // Where the chip lies, not clipped by the row (bounds in root are cut at the edge).
        val node = compose.onNode(hasText(s(R.string.live_tabs_recordings)) and hasClickAction()).fetchSemanticsNode()
        val left = node.positionInRoot.x
        val right = left + node.size.width
        assertTrue("$left..$right outside $root", left >= root.left - 0.5f && right <= root.right + 0.5f)
    }

    /** M5 and N10: the names of «Ändern» and «Abbrechen» begin with their word; a dot says the state. */
    @Test @Config(qualifiers = PHONE)
    fun m5NamesBeginWithTheWord() {
        val row = testRecording("a1", LiveRecordingState.SCHEDULED, start = NOW + 60 * MINUTE, title = "Testplan").brief()
        compose.setContent {
            LiveTest {
                LiveScheduledScreen(LiveScheduledUi(days = Loadable.Ready(listOf(LiveScheduledDay(TODAY, listOf(row)))), total = 1), object : LiveScheduledEvents {
                    override fun onTab(tab: LiveTab) = Unit
                    override fun onChange(row: LiveRecordingBrief) = Unit
                    override fun onCancel(row: LiveRecordingBrief) = Unit
                    override fun onNew() = Unit
                    override fun onWarnings() = Unit
                    override fun onMore() = Unit
                    override fun onRetry() = Unit
                    override fun onGuide() = Unit
                }, guide = true)
            }
        }
        val change = compose.reach(hasTestTag(LiveScheduledKeys.change("a1"))).fetchSemanticsNode().config[SemanticsProperties.ContentDescription].single()
        val cancel = compose.reach(hasTestTag(LiveScheduledKeys.cancel("a1"))).fetchSemanticsNode().config[SemanticsProperties.ContentDescription].single()
        assertTrue(change, change.startsWith(s(R.string.live_recordings_scheduled_edit)))
        assertTrue(cancel, cancel.startsWith(s(R.string.live_recordings_scheduled_cancel)))
        compose.onNodeWithTag(LiveScheduledKeys.dot("a1"), useUnmergedTree = true).assertExists()
    }

    /** M6: a row of LS-14 opens the recording; the head carries the avatar. */
    @Test @Config(qualifiers = PHONE)
    fun m6ProfileRowsOpenTheRecording() {
        val row = testRecording("k1", start = NOW - 1440 * MINUTE, title = "Testkinderfilm").brief()
        compose.setContent {
            LiveTest {
                LiveProfileRecordingsScreen(
                    Loadable.Ready(listOf(LiveProfileRecordings(profileId = 5, name = "Testkind", count = 1, bytes = 1_000_000_000))),
                    mapOf(5L to LiveProfileOpen(Loadable.Ready(listOf(row)), null)),
                    null,
                    canPlay = true,
                    server = null,
                    events = object : LiveProfileRecordingsEvents {
                        override fun onBack() = Unit
                        override fun onOpen(profileId: Long) = Unit
                        override fun onPlay(row: LiveRecordingBrief) = Unit
                        override fun onDelete(row: LiveRecordingBrief) = Unit
                        override fun onRetry() = Unit
                        override fun onOpenRecording(row: LiveRecordingBrief) { events += "open:${row.id}" }
                    },
                )
            }
        }
        compose.onNodeWithTag(LiveProfileRecordingsKeys.avatar(5), useUnmergedTree = true).assertExists()
        compose.reach(hasText("Testkinderfilm", substring = true) and hasClickAction()).performClick()
        assertEquals(listOf("open:k1"), events)
    }

    /** M7: a screen reader hears the badges and the retention of a row. */
    @Test @Config(qualifiers = PHONE)
    fun m7TheRowSaysItsBadges() {
        val row = testRecording("r3", LiveRecordingState.INCOMPLETE, start = NOW - 1440 * MINUTE, title = "Testkrimi").brief()
        compose.setContent { LiveTest { RecordingRow(row, null, onOpen = {}) } }
        val said = compose.onNode(hasText("Testkrimi", substring = true) and hasClickAction()).fetchSemanticsNode().config[SemanticsProperties.ContentDescription].single()
        assertTrue(said, said.contains(s(R.string.live_recordings_state_incomplete)))
        assertTrue(said, said.contains(s(R.string.live_recordings_retention_unlimited)))
    }

    /** M8 and M9: LS-09 offers «Ab Aufnahmebeginn (mit Vorlauf)»; «Aufnehmen» of LS-06 carries the record symbol. */
    @Test @Config(qualifiers = PHONE)
    fun m8TheThirdStart() {
        val r = testRecording("r9", start = NOW - 1440 * MINUTE, preMinutes = 2)
        val detail = LiveRecordingDetail(r, LiveGapSummary.of(r.gaps, NOW), emptyList(), emptyList(), r.playOffer(), LiveRecordingOrigin(r.kind, r.createdAt))
        compose.setContent {
            LiveTest {
                LiveRecordingScreen(Loadable.Ready(detail), false, null, object : LiveRecordingEvents {
                    override fun onBack() = Unit
                    override fun onPlay(from: String) { events += "play:$from" }
                    override fun onStop() = Unit
                    override fun onStopAndDelete() = Unit
                    override fun onDelete() = Unit
                    override fun onRetention(choice: LiveRetentionSuggestion) = Unit
                    override fun onExtend() = Unit
                    override fun onRetry() = Unit
                })
            }
        }
        compose.reach(hasTestTag(LiveRecordingDetailKeys.FROM_PRE_ROLL)).performClick()
        assertEquals(listOf("play:pre"), events)
    }

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun m9AndN2TheRecordActionOfTheDetails() {
        val p = LiveProgramme(
            ref = "1-1-aa", title = "Testsendung", start = NOW + 60 * MINUTE, stop = NOW + 90 * MINUTE, channel = testChannel(1),
            state = LiveProgramme.State.UPCOMING, actions = LiveProgrammeAllOfActions(watch = false, remind = true, record = true),
        )
        compose.setContent {
            LiveTest {
                LiveProgrammeScreen(Loadable.Ready(p), lead = null, busy = false, server = null, events = object : LiveProgrammeEvents {
                    override fun onBack() = Unit
                    override fun onMenu(ref: String) = Unit
                    override fun onGuide() = Unit
                    override fun onWatch(channel: LiveChannel) = Unit
                    override fun onDetails(ref: String) = Unit
                    override fun onChannelProgramme(channel: LiveChannel) = Unit
                    override fun onRemind(lead: LiveReminderLead) = Unit
                    override fun onForget() = Unit
                    override fun onRetry() = Unit
                    override fun onRecord(programme: LiveProgramme, mark: LiveRecordMark) = Unit
                })
            }
        }
        compose.reach(hasTestTag(ProgrammeKeys.RECORD))
        compose.onNodeWithTag(RECORD_ICON, useUnmergedTree = true).assertExists()
        // N2: «Aufnehmen» whole at 200 %.
        assertEquals(1, compose.lines(hasText(s(R.string.live_rec_record))))
    }

    /** N5: LS-10 names the gaps as LS-09 does. */
    @Test @Config(qualifiers = PHONE)
    fun n5ThePlayerNamesTheGaps() {
        val r = testRecording("p1", LiveRecordingState.INCOMPLETE, start = NOW - 90 * MINUTE, minutes = 60, title = "Testlauf",
            gaps = listOf(LiveRecordingGap(from = NOW - 80 * MINUTE, reason = LiveRecordingGap.Reason.SOURCE_UNREACHABLE, to = NOW - 78 * MINUTE)))
        compose.setContent { LiveTest { LiveRecordingPlayerScreen(Loadable.Ready(r), RecordingState(recording = r, picture = true), playerEvents, screenReader = true) } }
        val gaps = androidx.test.core.app.ApplicationProvider.getApplicationContext<android.content.Context>().resources.getQuantityString(R.plurals.live_recordings_gaps, 1, "1", "2")
        compose.reach(hasText(s(R.string.live_recordings_detail_incomplete, gaps), substring = true)).assertExists()
    }

    /** N6: the menu of «Nimmt auf» has actions, not choices. */
    @Test @Config(qualifiers = PHONE)
    fun n6TheMenuHasActions() {
        compose.setContent { LiveTest { RecordingMenuSheet(LiveRecordButton.Recording(running), {}, {}, {}, {}, {}) } }
        val node = compose.onNode(hasText(s(R.string.live_rec_toMine)) and hasClickAction()).fetchSemanticsNode()
        assertEquals(Role.Button, node.config.getOrNull(SemanticsProperties.Role))
    }
}

