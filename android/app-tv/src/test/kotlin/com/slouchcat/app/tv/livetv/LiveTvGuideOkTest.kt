package com.slouchcat.app.tv.livetv

import androidx.activity.ComponentActivity
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performKeyInput
import com.slouchcat.app.tv.audio.AudioFeature
import com.slouchcat.app.tv.player.PlayerFeature
import com.slouchcat.app.tv.recordings.RecordingMenuKeys
import com.slouchcat.app.tv.testing.Pages
import com.slouchcat.app.tv.testing.TV
import com.slouchcat.app.tv.testing.TestAudio
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveChannelList
import com.slouchcat.core.api.generated.models.LiveGroup
import com.slouchcat.core.api.generated.models.LiveGuide
import com.slouchcat.core.api.generated.models.LiveGuideChannel
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveRecordingFolderState
import com.slouchcat.app.tv.testing.FakeAuth
import com.slouchcat.core.browse.testing.FakeHome
import com.slouchcat.core.browse.testing.FakeRadio
import com.slouchcat.core.browse.testing.FakeRecordings
import com.slouchcat.core.browse.testing.recordingStorage
import com.slouchcat.core.browse.testing.sessionInfo
import com.slouchcat.core.player.LiveGuideSource
import com.slouchcat.core.player.testing.FakeLiveTvPlayer
import com.slouchcat.core.strings.R
import java.time.Duration
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import java.time.ZoneOffset
import java.util.concurrent.TimeUnit
import kotlin.coroutines.EmptyCoroutineContext
import kotlinx.coroutines.CompletableDeferred
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper

/**
 * OK in the grid of the guide (H-1 of the code review, T-1 and T-2 of the design review), with keys
 * that go down and up as on a real remote: short it acts on its release, so nothing that gets the
 * focus meanwhile takes that release; held it opens the choice of any cell, as the menu key does, also
 * without recordings; «Tag und Gruppe wählen» leads to the day bar from far down, Down back to the
 * same cell. The clock is fixed: Friday, 11 December 2026, 20:47 in Zurich.
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = TV)
@OptIn(ExperimentalTestApi::class)
class LiveTvGuideOkTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val pages = Pages(compose)
    private val remote = pages.remote
    private val audio = TestAudio()
    private val player = FakeLiveTvPlayer()
    private val now = Instant.parse("2026-12-11T19:47:00Z")
    private val today = LocalDate.of(2026, 12, 11)
    private val channels = (1..30).map { LiveChannel(id = it.toLong(), name = "Kanal $it", number = it, scarce = false, favorite = false, groupIds = emptyList()) }
    private val recordings = FakeRecordings()
    private val none = FakeRecordings(storageAnswer = ApiResult.Ok(recordingStorage(LiveRecordingFolderState.LiveRecordingFolderStateUnset)))

    /** What the server answers: the programmes (an hour each), or nothing; the gate holds the answer back. */
    private var refused = false
    private var gate: CompletableDeferred<Unit>? = null

    private val live = LiveTvFeature(
        player = { _, _ -> player },
        channels = { LiveChannels { ApiResult.Ok(LiveChannelList(channels, listOf(LiveGroup(1, "Nachrichten", listOf(3, 4))))) } },
        codecs = { _, _ -> null },
        last = { LastLiveChannel.None },
        background = EmptyCoroutineContext,
        guide = {
            LiveGuideSource { from, hours ->
                gate?.await()
                val first = Instant.parse("2026-12-11T19:00:00Z")
                val until = from.plus(Duration.ofHours(hours.toLong()))
                if (refused) {
                    ApiResult.Offline
                } else {
                    ApiResult.Ok(
                        LiveGuide(
                            channels.map { channel ->
                                val starts = (0 until HOURS).map { it to first.plusSeconds(it * 3600L) }.filter { (_, at) -> at < until && at.plusSeconds(3600) > from }
                                LiveGuideChannel(channel.id, starts.map { (n, at) -> LiveProgramme(at.atOffset(ZoneOffset.UTC), at.plusSeconds(3600).atOffset(ZoneOffset.UTC), "K${channel.id} Folge $n") })
                            },
                            first.plusSeconds((HOURS - 1) * 3600L).atOffset(ZoneOffset.UTC),
                        ),
                    )
                }
            }
        },
        wallClock = { now },
        zone = { ZoneId.of("Europe/Zurich") },
    )

    private fun s(id: Int, vararg args: Any) = pages.s(id, *args)

    private fun idle(ms: Long = FRAME) {
        compose.mainClock.advanceTimeBy(ms)
        ShadowLooper.idleMainLooper(ms, TimeUnit.MILLISECONDS)
        remote.settle()
    }

    private fun exists(tag: String) = compose.onAllNodes(hasTestTag(tag), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()

    private fun assertFocusOn(tag: String) {
        val node = compose.onAllNodes(hasTestTag(tag)).fetchSemanticsNodes().singleOrNull()
        assertTrue("$tag is not there, focus: ${remote.focusedLabel()}", node != null)
        assertTrue("$tag has no focus: ${remote.focusedLabel()}", node!!.config.getOrElse(SemanticsProperties.Focused) { false })
    }

    private fun openGuide(withRecordings: Boolean, overPicture: Boolean) {
        val auth = FakeAuth().apply { info = ApiResult.Ok(sessionInfo().copy(liveTv = true)) }
        val features = com.slouchcat.app.tv.shell.features.filterNot { it is AudioFeature || it is LiveTvFeature || it is PlayerFeature } + audio.feature + live
        pages.show({ it.copy(home = FakeHome(), radio = FakeRadio(), recordings = if (withRecordings) recordings else none) }, features = features, auth = auth)
        pages.waitFor(s(R.string.nav_liveTv))
        pages.openRail(s(R.string.nav_liveTv))
        idle()
        if (overPicture) {
            remote.ok()
            idle()
            player.picture()
            idle()
        }
        remote.press(Key.Guide)
        idle()
        assertFocusOn(LiveTvGuideKeys.GRID)
    }

    /** A key goes down, the frames settle (what opened has the focus by then), [held] for that long, then it goes up. */
    private fun slowPress(key: Key = Key.DirectionCenter, held: Long = 0) {
        compose.onRoot().performKeyInput { keyDown(key) }
        idle()
        idle()
        if (held > 0) {
            compose.onRoot().performKeyInput { advanceEventTime(held) }
            idle()
        }
        compose.onRoot().performKeyInput { keyUp(key) }
        idle()
    }

    private fun shortWithRecordings(overPicture: Boolean) {
        openGuide(withRecordings = true, overPicture)
        // Not the channel that plays: watching that one opens nothing anew.
        remote.down()
        val before = player.opens.size
        slowPress()
        assertTrue("the release chose «Schauen»", exists(GuideChoiceKeys.MENU))
        assertFocusOn(GuideChoiceKeys.WATCH)
        assertEquals(before, player.opens.size)
        // The next press is one of its own: «Aufnehmen» opens its menu, and the release orders nothing.
        remote.down()
        assertFocusOn(GuideChoiceKeys.RECORD)
        slowPress()
        assertTrue(exists(RecordingMenuKeys.RECORD))
        assertTrue(recordings.calls.toString(), recordings.calls.none { it.startsWith("create") })
        remote.back()
        idle()
        assertFocusOn(LiveTvGuideKeys.GRID)
        slowPress()
        slowPress()
        assertTrue(!exists(LiveTvGuideKeys.GUIDE))
        assertEquals(before + 1, player.opens.size)
    }

    @Test
    fun aShortOkOpensTheChoiceAndItsReleaseChoosesNothing() = shortWithRecordings(overPicture = false)

    @Test
    fun aShortOkOpensTheChoiceOverThePictureToo() = shortWithRecordings(overPicture = true)

    private fun heldOpensTheChoice(withRecordings: Boolean, overPicture: Boolean) {
        openGuide(withRecordings, overPicture)
        remote.down()
        val before = player.opens.size
        slowPress(held = HOLD_MS)
        assertTrue(exists(LiveTvGuideKeys.GUIDE))
        assertTrue(exists(GuideChoiceKeys.MENU))
        assertFocusOn(GuideChoiceKeys.WATCH)
        assertEquals(before, player.opens.size)
        assertEquals(withRecordings, exists(GuideChoiceKeys.RECORD))
        remote.assertEveryControlReachable(hasAnyAncestor(hasTestTag(GuideChoiceKeys.MENU)))
        remote.back()
        idle()
        assertFocusOn(LiveTvGuideKeys.GRID)
        // The menu key opens the same choice, and a press in it is one of its own.
        slowPress(Key.Menu)
        assertFocusOn(GuideChoiceKeys.WATCH)
        slowPress()
        assertTrue(!exists(LiveTvGuideKeys.GUIDE))
        assertEquals(before + 1, player.opens.size)
    }

    @Test
    fun okHeldAndTheMenuKeyOpenTheChoice() = heldOpensTheChoice(withRecordings = true, overPicture = false)

    @Test
    fun okHeldAndTheMenuKeyOpenTheChoiceOverThePicture() = heldOpensTheChoice(withRecordings = true, overPicture = true)

    @Test
    fun okHeldAndTheMenuKeyOpenTheChoiceWithoutRecordings() = heldOpensTheChoice(withRecordings = false, overPicture = false)

    @Test
    fun okHeldAndTheMenuKeyOpenTheChoiceWithoutRecordingsOverThePicture() = heldOpensTheChoice(withRecordings = false, overPicture = true)

    /** Without recordings a short OK watches, once, on its release; the line or the picture below takes nothing of it. */
    @Test
    fun withoutRecordingsAShortOkWatches() {
        openGuide(withRecordings = false, overPicture = true)
        remote.down(2)
        slowPress()
        assertTrue(!exists(LiveTvGuideKeys.GUIDE))
        assertTrue(!exists(LiveTvListKeys.PANEL))
        assertEquals(2, player.opens.size)
        assertTrue(player.opens.last().contains("/live/channels/3/"))
    }

    /** «Schauen» of the choice shows the channel in full screen, also when the guide came from the list over the picture. */
    @Test
    fun watchInTheChoiceClosesTheListTheGuideCameFrom() {
        openGuide(withRecordings = true, overPicture = true)
        remote.back()
        idle()
        remote.ok()
        idle()
        assertTrue(exists(LiveTvListKeys.PANEL))
        remote.press(Key.Guide)
        idle()
        remote.down()
        slowPress()
        slowPress()
        assertTrue(!exists(LiveTvGuideKeys.GUIDE))
        assertTrue(!exists(LiveTvListKeys.PANEL))
        assertTrue(player.opens.last().contains("/live/channels/2/"))
    }

    /** T-1: from far down the choice leads to the day bar; Down goes back to the same cell, and a chosen day to that channel. */
    @Test
    fun theChoiceLeadsToTheDaysAndDownBackToTheCell() {
        openGuide(withRecordings = false, overPicture = false)
        remote.press(Key.Two)
        remote.press(Key.Five)
        remote.right()
        remote.assertFocused("K25 Folge 1")
        slowPress(held = HOLD_MS)
        remote.down()
        assertFocusOn(GuideChoiceKeys.DAYS)
        remote.assertFocused(s(R.string.tv_liveTv_guideDays))
        slowPress()
        assertTrue(!exists(GuideChoiceKeys.MENU))
        assertFocusOn(LiveTvGuideKeys.day(today))
        remote.down()
        assertFocusOn(LiveTvGuideKeys.GRID)
        remote.assertFocused("K25 Folge 1")
        // The chips take one press each: the release changes nothing more and the focus stays.
        slowPress(held = HOLD_MS)
        remote.down()
        slowPress()
        remote.right()
        slowPress()
        assertFocusOn(LiveTvGuideKeys.day(today.plusDays(1)))
        remote.down()
        remote.assertFocused("K25 Folge 24")
        // Up from the days are the groups, as from the first channel.
        slowPress(held = HOLD_MS)
        remote.down()
        slowPress()
        remote.up()
        assertFocusOn(LiveTvGuideKeys.group(LiveTvGroup.All))
        remote.right()
        slowPress()
        assertFocusOn(LiveTvGuideKeys.group(LiveTvGroup.Named(1, "")))
        // «Zurück» closes the guide, from there as from the grid.
        remote.back()
        idle()
        assertTrue(!exists(LiveTvGuideKeys.GUIDE))
    }

    /** With recordings «Tag und Gruppe wählen» is the last entry of the same choice. */
    @Test
    fun theDaysAreInTheChoiceWithRecordings() {
        openGuide(withRecordings = true, overPicture = true)
        remote.down(4)
        slowPress()
        remote.down(2)
        assertFocusOn(GuideChoiceKeys.DAYS)
        slowPress()
        assertFocusOn(LiveTvGuideKeys.day(today))
        remote.down()
        remote.assertFocused("K5 Folge 0")
    }

    /** T-2: without recordings OK on a cell that did not load opens the choice with «Nochmals», far from the button below the grid. */
    @Test
    fun withoutRecordingsOkOnAFailedCellOffersRetry() {
        openGuide(withRecordings = false, overPicture = false)
        refused = true
        remote.up()
        remote.right(3)
        slowPress()
        remote.down()
        slowPress()
        assertFocusOn(GuideChoiceKeys.WATCH)
        remote.down()
        assertFocusOn(GuideChoiceKeys.RETRY)
        refused = false
        slowPress()
        assertTrue(!exists(GuideChoiceKeys.MENU))
        assertTrue(!exists(LiveTvGuideKeys.FAILED))
        assertFocusOn(LiveTvGuideKeys.GRID)
        remote.assertFocused("K1 Folge 72")
        assertTrue(player.opens.isEmpty())
    }

    /** T-2: on a cell on its way OK opens the choice as well; nothing failed, so there is no «Nochmals». */
    @Test
    fun withoutRecordingsOkOnACellOnItsWayOpensTheChoice() {
        gate = CompletableDeferred()
        openGuide(withRecordings = false, overPicture = false)
        remote.assertFocused(s(R.string.common_loading))
        slowPress()
        assertFocusOn(GuideChoiceKeys.WATCH)
        assertTrue(!exists(GuideChoiceKeys.RETRY))
        assertTrue(exists(GuideChoiceKeys.DAYS))
        assertTrue(player.opens.isEmpty())
    }

    /** The first answer is still on its way: OK opens the choice of its cell, then the guide fails. */
    private fun failUnderTheChoice(overPicture: Boolean) {
        val hold = CompletableDeferred<Unit>()
        gate = hold
        refused = true
        openGuide(withRecordings = true, overPicture)
        slowPress()
        assertFocusOn(GuideChoiceKeys.WATCH)
        assertTrue(!exists(GuideChoiceKeys.RETRY))
        hold.complete(Unit)
        idle()
        idle()
        // The message below the open choice takes nothing from it, and the choice offers «Nochmals».
        assertFocusOn(GuideChoiceKeys.WATCH)
        assertTrue(exists(GuideChoiceKeys.RETRY))
    }

    /** N-1 of the second code review: the guide that failed under the open choice has the focus after it, and a way on and out. */
    private fun theMessageTakesTheFocus(overPicture: Boolean) {
        failUnderTheChoice(overPicture)
        remote.back()
        idle()
        assertTrue(!exists(GuideChoiceKeys.MENU))
        remote.assertFocused(s(R.string.liveTv_retry))
        remote.right()
        remote.assertFocused(s(R.string.common_back))
        remote.left()
        refused = false
        remote.ok()
        idle()
        assertFocusOn(LiveTvGuideKeys.GRID)
    }

    @Test
    fun aGuideThatFailedUnderTheChoiceHasTheFocusAfterIt() = theMessageTakesTheFocus(overPicture = false)

    @Test
    fun aGuideThatFailedUnderTheChoiceHasTheFocusAfterItOverThePicture() = theMessageTakesTheFocus(overPicture = true)

    /** There are no days to choose in a guide that failed: «Tag und Gruppe wählen» leads to its message as well. */
    @Test
    fun theWayToTheDaysOfAGuideThatFailedLeadsToItsMessage() {
        failUnderTheChoice(overPicture = false)
        remote.down(5)
        assertFocusOn(GuideChoiceKeys.DAYS)
        remote.ok()
        idle()
        remote.assertFocused(s(R.string.liveTv_retry))
    }

    @Test
    fun retryInTheChoiceLoadsAGuideThatFailedUnderIt() {
        failUnderTheChoice(overPicture = false)
        remote.down()
        assertFocusOn(GuideChoiceKeys.RETRY)
        refused = false
        slowPress()
        assertTrue(!exists(GuideChoiceKeys.MENU))
        assertFocusOn(LiveTvGuideKeys.GRID)
        remote.assertFocused("K1 Folge 0")
    }

    /** «Nochmals» below the grid takes one press; its release acts on nothing in the grid. */
    @Test
    fun retryBelowTheGridTakesOnePress() {
        openGuide(withRecordings = true, overPicture = false)
        refused = true
        remote.up()
        remote.right(3)
        slowPress()
        remote.down()
        remote.press(Key.Three)
        remote.press(Key.Zero)
        remote.down()
        assertFocusOn(LiveTvGuideKeys.RETRY)
        refused = false
        slowPress()
        assertFocusOn(LiveTvGuideKeys.GRID)
        assertTrue(!exists(GuideChoiceKeys.MENU))
        remote.assertFocused("K30 Folge 72")
    }

    private companion object {
        const val FRAME = 100L
        const val HOURS = 7 * 24
        const val HOLD_MS = 700L
    }
}
