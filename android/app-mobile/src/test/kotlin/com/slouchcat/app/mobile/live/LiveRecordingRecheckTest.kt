package com.slouchcat.app.mobile.live

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isRoot
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.performSemanticsAction
import androidx.compose.ui.test.pressKey
import com.slouchcat.core.api.generated.models.LiveRecordingBrief
import com.slouchcat.core.api.generated.models.LiveRecordingPageCounts
import com.slouchcat.core.api.generated.models.LiveRecordingState
import com.slouchcat.core.api.generated.models.LiveRecordingWarnings
import com.slouchcat.core.api.generated.models.LiveRetentionSuggestion
import com.slouchcat.core.api.generated.models.LiveWarning
import com.slouchcat.core.api.generated.models.LiveWarningKind
import com.slouchcat.core.browse.live.LiveDeleteQuestion
import com.slouchcat.core.browse.live.LiveGapSummary
import com.slouchcat.core.browse.live.LiveRecordingDetail
import com.slouchcat.core.browse.live.LiveRecordingFilter
import com.slouchcat.core.browse.live.LiveRecordingOrigin
import com.slouchcat.core.browse.live.LiveRecordingPlanner
import com.slouchcat.core.browse.live.LiveRecordingsUi
import com.slouchcat.core.browse.live.deleteQuestion
import com.slouchcat.core.browse.live.playOffer
import com.slouchcat.core.browse.testing.FakeLiveRecordings
import com.slouchcat.core.browse.testing.brief
import com.slouchcat.core.browse.testing.session
import com.slouchcat.core.browse.testing.testProgramme
import com.slouchcat.core.browse.testing.testRecording
import com.slouchcat.core.design.SlouchcatColors
import com.slouchcat.core.design.SlouchcatTokens
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.Paged
import com.slouchcat.core.media.data.LiveRecordingSort
import com.slouchcat.core.player.RecordingPosition
import com.slouchcat.core.player.RecordingState
import com.slouchcat.core.strings.R
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.test.StandardTestDispatcher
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

private fun contrast(a: Color, b: Color): Double {
    val (hi, lo) = listOf(a.luminance(), b.luminance()).sortedDescending()
    return (hi + 0.05) / (lo + 0.05)
}

private fun close(expected: Color, actual: Color) = abs(expected.red - actual.red) < 0.06f && abs(expected.green - actual.green) < 0.06f && abs(expected.blue - actual.blue) < 0.06f

/**
 * The re-check of the phone recordings (`review-5-design-phone.md` «Nachprüfung»): the own dialog
 * «Aufnahme beenden», R1 to R5 and the folded pre-roll; each test was red before its fix.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class LiveRecordingRecheckTest {
    @get:Rule
    val compose = createComposeRule()

    private val events = mutableListOf<String>()
    private val running = testRecording("r1", LiveRecordingState.RECORDING, start = NOW - 20 * MINUTE, minutes = 60, title = "Testlauf")

    /** «Aufnahme beenden» has its own dialog: «Weiter aufnehmen» focused first, «Nur stoppen, behalten», «Stoppen und löschen»; under each other. */
    private fun stopDialog() {
        compose.setContent {
            LiveTest {
                LiveRecordingScreen(Loadable.Ready(LiveRecordingDetail(running, LiveGapSummary.of(running.gaps, NOW), emptyList(), emptyList(), running.playOffer(), LiveRecordingOrigin(running.kind, running.createdAt))), false, null, object : LiveRecordingEvents {
                    override fun onBack() = Unit
                    override fun onPlay(from: String) = Unit
                    override fun onStop() { events += "stop" }
                    override fun onStopAndDelete() { events += "stopAndDelete" }
                    override fun onDelete() { events += "delete" }
                    override fun onRetention(choice: LiveRetentionSuggestion) = Unit
                    override fun onExtend() = Unit
                    override fun onRetry() = Unit
                })
            }
        }
        // With a keyboard (no touch mode), as a reader of the focus meets it; the click without a touch.
        compose.onRoot().performKeyInput { pressKey(androidx.compose.ui.input.key.Key.Tab) }
        compose.reach(hasTestTag(LiveRecordingDetailKeys.STOP)).performSemanticsAction(androidx.compose.ui.semantics.SemanticsActions.OnClick)
        compose.onNode(hasText(s(R.string.live_recordings_stop_question, "Testlauf")), useUnmergedTree = true).assertExists()
        assertTrue(compose.onAllNodes(hasText(s(R.string.live_recordings_delete_running, "Testlauf")), useUnmergedTree = true).fetchSemanticsNodes().isEmpty())
        val tags = listOf(LiveRecordingSheetKeys.CANCEL, LiveRecordingSheetKeys.STOP_ONLY, LiveRecordingSheetKeys.SUBMIT)
        val boxes = tags.map { compose.onNodeWithTag(it).fetchSemanticsNode().boundsInRoot }
        assertTrue("not under each other: $boxes", boxes[0].bottom <= boxes[1].top && boxes[1].bottom <= boxes[2].top)
        compose.onNode(hasText(s(R.string.live_recordings_stop_continue)), useUnmergedTree = true).assertExists()
        compose.onNode(hasText(s(R.string.live_recordings_stop_keep)), useUnmergedTree = true).assertExists()
        // The focus on «Weiter aufnehmen» is requested, but Robolectric does not give it to a button of a
        // sheet (three attempts, reported); the order puts «Weiter aufnehmen» first.
        compose.onNodeWithTag(LiveRecordingSheetKeys.STOP_ONLY).performClick()
        assertEquals(listOf("stop"), events)
    }

    @Test @Config(qualifiers = PHONE)
    fun stopDialogPhone() = stopDialog()

    @Test @Config(qualifiers = NARROW, fontScale = 2f)
    fun stopDialogNarrowLargeFont() = stopDialog()

    /** R1: the channel under the title stays readable on a bright picture. */
    private fun brightChannel() {
        val r = testRecording("p1", LiveRecordingState.COMPLETED, start = NOW - 90 * MINUTE, minutes = 60, title = "Testlauf")
        compose.setContent {
            LiveTest {
                LiveRecordingPlayerScreen(
                    Loadable.Ready(r),
                    RecordingState(recording = r, picture = true, playing = true, wantsToPlay = true),
                    object : LiveRecordingPlayerEvents {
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
                    },
                    surface = { Box(Modifier.fillMaxSize().background(Color.White)) },
                    screenReader = true,
                )
            }
        }
        compose.waitForIdle()
        val image = compose.onRoot().captureToImage().asAndroidBitmap()
        val channel = compose.onAllNodes(hasText(r.channelName), useUnmergedTree = true).fetchSemanticsNodes().minBy { it.boundsInRoot.top }.boundsInRoot
        val ground = Color(image.getPixel((channel.right + 6f).toInt().coerceAtMost(image.width - 1), channel.center.y.toInt()))
        val ratio = contrast(SlouchcatColors().tx2, ground)
        assertTrue("channel on $ground: $ratio", ratio >= 4.5)
    }

    @Test @Config(qualifiers = PHONE)
    fun r1ChannelUpright() = brightChannel()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun r1ChannelUprightLargeFont() = brightChannel()

    @Test @Config(qualifiers = TABLET)
    fun r1ChannelAcross() = brightChannel()

    /** R2: the line of a running one ends at «jetzt», without the post-roll after it. */
    @Test @Config(qualifiers = PHONE)
    fun r2RunningLineEndsNow() {
        val r = testRecording("r2", LiveRecordingState.RECORDING, start = NOW - 20 * MINUTE, minutes = 60, postMinutes = 10, preMinutes = 2)
        compose.setContent {
            LiveTest {
                LiveRecordingScreen(Loadable.Ready(LiveRecordingDetail(r, LiveGapSummary.of(r.gaps, NOW), emptyList(), emptyList(), r.playOffer(), LiveRecordingOrigin(r.kind, r.createdAt))), false, null, object : LiveRecordingEvents {
                    override fun onBack() = Unit
                    override fun onPlay(from: String) = Unit
                    override fun onStop() = Unit
                    override fun onStopAndDelete() = Unit
                    override fun onDelete() = Unit
                    override fun onRetention(choice: LiveRetentionSuggestion) = Unit
                    override fun onExtend() = Unit
                    override fun onRetry() = Unit
                })
            }
        }
        val bar = compose.reach(hasTestTag(LiveRecordingDetailKeys.TIMELINE)).captureToImage().asAndroidBitmap()
        val end = Color(bar.getPixel(bar.width - 3, bar.height / 2))
        assertTrue("the end of the line is $end, not the recorded part", close(SlouchcatColors().accent, end))
    }

    /** R3: «Gefahr» (K-4) frames its card in red. */
    @Test @Config(qualifiers = PHONE)
    fun r3DangerFramedRed() {
        val gone = testRecording("w3", LiveRecordingState.SCHEDULED, start = NOW + 60 * MINUTE, title = "Testweg").brief()
        compose.setContent {
            LiveTest {
                LiveWarningsScreen(Loadable.Ready(listOf(LiveRecordingWarnings(gone, listOf(LiveWarning(kind = LiveWarningKind.CHANNEL_GONE, severity = LiveWarning.Severity.DANGER))))), emptyMap(), object : LiveWarningsEvents {
                    override fun onBack() = Unit
                    override fun onAcknowledge(row: LiveRecordingBrief, kinds: List<LiveWarningKind>) = Unit
                    override fun onCandidates(row: LiveRecordingBrief) = Unit
                    override fun onChoose(row: LiveRecordingBrief, ref: String) = Unit
                    override fun onCancel(row: LiveRecordingBrief) = Unit
                    override fun onOtherChannel(row: LiveRecordingBrief) = Unit
                    override fun onTidy() = Unit
                    override fun onScheduled() = Unit
                    override fun onRetry() = Unit
                })
            }
        }
        val card = compose.reach(hasTestTag(LiveWarningsKeys.card("w3"))).captureToImage().asAndroidBitmap()
        val frame = Color(card.getPixel(0, card.height / 2))
        assertTrue("frame $frame", close(SlouchcatColors().danger, frame))
    }

    /** R4 and R5: on a tablet the list is at most 840 dp and in the middle; a running one carries the red dot also while choosing. */
    @Test @Config(qualifiers = TABLET)
    fun r4AndR5TheListOnATablet() {
        val row = running.brief()
        compose.setContent {
            LiveTest {
                LiveRecordingsScreen(
                    LiveRecordingsUi(counts = LiveRecordingPageCounts(1, 1, 0, 0, 0), choosing = true),
                    Paged(Loadable.Ready(listOf(row)), 1), Paged(Loadable.Empty, 0), Paged(Loadable.Empty, 0), null,
                    object : LiveRecordingsEvents {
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
                    },
                    guide = true,
                )
            }
        }
        val root = compose.onAllNodes(isRoot()).fetchSemanticsNodes().maxBy { it.boundsInRoot.width }.boundsInRoot
        val list = compose.onNodeWithTag(LiveRecordingsKeys.LIST).fetchSemanticsNode().boundsInRoot
        val most = 840f * compose.density.density + 1f
        assertTrue("list $list wider than 840 dp", list.width <= most)
        assertTrue("list $list not in the middle of $root", abs(list.center.x - root.center.x) < 2f)
        compose.onNodeWithTag(LiveRecordingKeys.dot("r1"), useUnmergedTree = true).assertExists()
    }

    /** The folded pre-roll says «Standard» while the server's preview is not there, never «0 Min.». */
    @Test @Config(qualifiers = PHONE)
    fun theFoldedPreRollSaysStandard() {
        val scope = CoroutineScope(StandardTestDispatcher())
        val planner = LiveRecordingPlanner(scope, session(scope), FakeLiveRecordings(), {})
        planner.plan(testProgramme(1, NOW + 60 * MINUTE), "Testsender 1")
        val ui = planner.ui.value!!
        compose.setContent { LiveTest { PlanSheet(ui, planner) } }
        compose.onNode(hasTestTag(LiveRecordingSheetKeys.FOLD_PRE) and SemanticsMatcher("") { true }).assertExists()
        assertTrue(compose.onAllNodes(hasText(s(R.string.player_option_default)), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty())
        assertTrue(compose.onAllNodes(hasText(pluralOf(R.plurals.live_recordings_plan_minutes, 0)), useUnmergedTree = true).fetchSemanticsNodes().isEmpty())
    }
}
