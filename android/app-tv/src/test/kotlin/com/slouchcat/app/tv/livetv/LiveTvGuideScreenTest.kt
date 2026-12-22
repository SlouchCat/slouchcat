package com.slouchcat.app.tv.livetv

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.setValue
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.unit.dp
import androidx.compose.ui.platform.testTag
import coil3.ImageLoader
import coil3.fetch.Fetcher
import coil3.fetch.ImageFetchResult
import coil3.decode.DataSource
import coil3.asImage
import com.slouchcat.app.tv.audio.AudioFeature
import com.slouchcat.app.tv.player.PlayerFeature
import com.slouchcat.app.tv.testing.FakeAuth
import com.slouchcat.app.tv.testing.Pages
import com.slouchcat.app.tv.testing.TV
import com.slouchcat.app.tv.testing.TestAudio
import com.slouchcat.app.tv.testing.label
import com.slouchcat.app.tv.ui.LocalTvImageLoader
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.app.tv.ui.TvTheme
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveChannelList
import com.slouchcat.core.api.generated.models.LiveGuide
import com.slouchcat.core.api.generated.models.LiveGuideChannel
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveProgrammeBrief
import com.slouchcat.core.browse.testing.FakeHome
import com.slouchcat.core.browse.testing.FakeRadio
import com.slouchcat.core.browse.testing.sessionInfo
import com.slouchcat.core.player.LiveGuideSource
import com.slouchcat.core.player.LiveGuideTimes
import com.slouchcat.core.player.LiveLogoRatios
import com.slouchcat.core.player.testing.FakeLiveTvPlayer
import com.slouchcat.core.strings.R
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper
import kotlinx.coroutines.CompletableDeferred
import java.io.IOException
import java.time.Instant
import java.time.ZoneId
import java.time.ZoneOffset
import java.util.concurrent.TimeUnit
import kotlin.coroutines.EmptyCoroutineContext

/**
 * Now and next, logos and the programme guide on the TV (concept 31, 11.5 and 13; package 6;
 * rule 8, K31-F-50): the overlay and the list with «Jetzt», its times and progress, «Danach»; the
 * guide from full screen with the Guide key and from the list with Right, its keys, OK watches the
 * channel, Back leads to where it was opened; every control reachable and labelled at two widths;
 * «Keine Programmdaten». The clock is fixed: 20:47 in Zurich.
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = TV)
@OptIn(ExperimentalTestApi::class)
class LiveTvGuideScreenTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val pages = Pages(compose)
    private val remote = pages.remote
    private val audio = TestAudio()
    private val player = FakeLiveTvPlayer()
    private val now = Instant.parse("2026-12-11T19:47:00Z")
    private val zurich = ZoneId.of("Europe/Zurich")

    private fun at(text: String) = Instant.parse(text).atOffset(ZoneOffset.UTC)

    private fun brief(title: String, start: String, end: String) = LiveProgrammeBrief(title, at(start), at(end))

    private fun channel(id: Long, name: String, number: Int, now: LiveProgrammeBrief? = null, next: LiveProgrammeBrief? = null) =
        LiveChannel(id = id, name = name, number = number, scarce = false, favorite = false, groupIds = emptyList(), now = now, next = next)

    private val channels = listOf(
        channel(3, "Das Erste", 1, brief("Tagesschau", "2026-12-11T19:30:00Z", "2026-12-11T20:00:00Z"), brief("Krimi", "2026-12-11T20:00:00Z", "2026-12-11T21:30:00Z")),
        channel(5, "ZDF", 2, brief("heute-show", "2026-12-11T19:30:00Z", "2026-12-11T20:30:00Z")),
        channel(9, "Phoenix", 4),
    )

    private var programmes: Map<Long, List<LiveProgramme>> = mapOf(
        3L to listOf(
            LiveProgramme(at("2026-12-11T19:30:00Z"), at("2026-12-11T20:00:00Z"), "Tagesschau", description = "Nachrichten des Tages"),
            LiveProgramme(at("2026-12-11T20:00:00Z"), at("2026-12-11T21:30:00Z"), "Krimi", subtitle = "Folge 3"),
        ),
        5L to listOf(LiveProgramme(at("2026-12-11T19:30:00Z"), at("2026-12-11T20:30:00Z"), "heute-show")),
    )

    private val asked = mutableListOf<Instant>()

    private val live = LiveTvFeature(
        player = { _, _ -> player },
        channels = { LiveChannels { ApiResult.Ok(LiveChannelList(channels, emptyList())) } },
        codecs = { _, _ -> null },
        last = { LastLiveChannel.None },
        background = EmptyCoroutineContext,
        guide = {
            LiveGuideSource { from, _ ->
                asked += from
                ApiResult.Ok(LiveGuide(channels.map { LiveGuideChannel(it.id, programmes[it.id].orEmpty()) }))
            }
        },
        wallClock = { now },
        zone = { zurich },
    )

    private fun s(id: Int, vararg args: Any) = pages.s(id, *args)

    /** A profile without a recording folder (concept 32, E-M9): the TV as before, no area, no record button. */
    private val noRecordings = com.slouchcat.core.browse.testing.FakeRecordings(
        storageAnswer = com.slouchcat.core.api.ApiResult.Ok(
            com.slouchcat.core.browse.testing.recordingStorage(com.slouchcat.core.api.generated.models.LiveRecordingFolderState.LiveRecordingFolderStateUnset),
        ),
    )

    /** A time as the device shows it: on the clock of Zurich, in the language of the device. */
    private fun time(utc: String) = LiveGuideTimes.time(Instant.parse(utc), zurich, pages.context.resources.configuration.locales[0])

    private fun idle(ms: Long) {
        compose.mainClock.advanceTimeBy(ms)
        ShadowLooper.idleMainLooper(ms, TimeUnit.MILLISECONDS)
        remote.settle()
    }

    private fun openTv() {
        val auth = FakeAuth().apply { info = ApiResult.Ok(sessionInfo().copy(liveTv = true)) }
        val features = com.slouchcat.app.tv.shell.features.filterNot { it is AudioFeature || it is LiveTvFeature || it is PlayerFeature } + audio.feature + live
        pages.show({ it.copy(home = FakeHome(), radio = FakeRadio(), recordings = noRecordings) }, features = features, auth = auth)
        pages.waitFor(s(R.string.nav_liveTv))
        pages.openRail(s(R.string.nav_liveTv))
        idle(FRAME)
        // The page «Fernsehen» (E-M2, E-M17): OK on its start line opens the live picture.
        compose.onNode(hasTestTag(LiveTvPageKeys.PAGE)).assertExists()
        remote.ok()
        idle(FRAME)
        player.picture()
        idle(FRAME)
    }

    private fun guide() = compose.onAllNodes(hasTestTag(LiveTvGuideKeys.GUIDE)).fetchSemanticsNodes()

    private fun panel() = compose.onAllNodes(hasTestTag(LiveTvListKeys.PANEL)).fetchSemanticsNodes()

    private val inGuide = hasAnyAncestor(hasTestTag(LiveTvGuideKeys.GUIDE))

    private fun openGuide() {
        remote.press(Key.Guide)
        idle(FRAME)
        compose.waitUntil(5_000) {
            ShadowLooper.idleMainLooper()
            compose.onAllNodes(hasTestTag(LiveTvGuideKeys.GRID)).fetchSemanticsNodes().isNotEmpty()
        }
        remote.settle()
    }

    /** N5: from a message the Guide key opens the programme guide and «Senderliste» the list; Back leads to the message again. */
    @Test
    fun aMessageLeadsToTheGuideAndTheListAndBack() {
        openTv()
        player.fail(415, "live_not_playable")
        idle(FRAME)
        pages.waitFor(s(R.string.liveTv_notPlayable))
        remote.assertFocused(s(R.string.common_back))
        // Up and Down go on to another channel from this message: the buttons are walked with Left and Right.
        remote.assertEveryControlReachable(directions = listOf(Key.DirectionLeft, Key.DirectionRight))
        // The list from the message, at the channel shown; Back: the message again.
        remote.left()
        remote.assertFocused(s(R.string.liveTv_channelList))
        remote.ok()
        idle(FRAME)
        assertTrue(panel().isNotEmpty())
        remote.assertFocused("Das Erste")
        remote.back()
        idle(FRAME)
        assertTrue(panel().isEmpty())
        remote.assertFocused(s(R.string.common_back))
        // The guide with its key; Back: the message again.
        openGuide()
        assertTrue(guide().isNotEmpty())
        remote.back()
        idle(FRAME)
        assertTrue(guide().isEmpty())
        pages.waitFor(s(R.string.liveTv_notPlayable))
        remote.assertFocused(s(R.string.common_back))
        // Back leads out.
        remote.back()
        idle(FRAME)
        compose.onNode(hasTestTag(LiveTvKeys.PICTURE)).assertDoesNotExist()
        assertTrue(compose.onAllNodes(hasText(s(R.string.liveTv_notPlayable))).fetchSemanticsNodes().isEmpty())
    }

    @Test
    fun theOverlayShowsNowWithItsTimesAndProgressAndNext() {
        openTv()
        val overlay = hasAnyAncestor(hasTestTag(LiveTvKeys.OVERLAY))
        pages.waitFor(s(R.string.liveTv_now) + s(R.string.format_separator) + "Tagesschau")
        // The frame of the video player: start and end below the course, the end also as «Endet um» beside the time.
        compose.onNode(hasText(time("2026-12-11T19:30:00Z")) and overlay, useUnmergedTree = true).assertIsDisplayed()
        compose.onNode(hasText(time("2026-12-11T20:00:00Z")) and overlay, useUnmergedTree = true).assertIsDisplayed()
        compose.onNode(hasText(s(R.string.tv_player_endsAt, time("2026-12-11T20:00:00Z"))) and overlay, useUnmergedTree = true).assertIsDisplayed()
        compose.onNode(hasTestTag(LiveTvProgrammeKeys.PROGRESS) and overlay, useUnmergedTree = true).assertIsDisplayed()
        compose.onNode(hasTestTag(LiveTvProgrammeKeys.NEXT) and overlay, useUnmergedTree = true).assertIsDisplayed()
        pages.waitFor(s(R.string.liveTv_next) + s(R.string.format_separator) + time("2026-12-11T20:00:00Z") + s(R.string.format_separator) + "Krimi")
        // A channel without programme data says so; without a logo it is number and name, no image.
        remote.press(Key.Four)
        idle(FRAME)
        player.picture()
        idle(FRAME)
        pages.waitFor("Phoenix")
        compose.onNode(hasTestTag(LiveTvProgrammeKeys.NO_GUIDE) and overlay, useUnmergedTree = true).assertIsDisplayed()
        assertTrue(compose.onAllNodes(hasTestTag(LiveTvProgrammeKeys.LOGO), useUnmergedTree = true).fetchSemanticsNodes().isEmpty())
        // Now and next come with the list: the guide was never asked for.
        assertTrue(asked.isEmpty())
    }

    @Test
    fun theListShowsNowAndNextAndRightOpensTheGuideAtTheLine() {
        openTv()
        remote.ok()
        idle(FRAME)
        val inPanel = hasAnyAncestor(hasTestTag(LiveTvListKeys.PANEL))
        compose.onNode(hasText(s(R.string.liveTv_now) + s(R.string.format_separator) + "heute-show") and inPanel, useUnmergedTree = true).assertExists()
        remote.down()
        remote.assertFocused("ZDF")
        remote.right()
        idle(FRAME)
        pages.waitFor("heute-show")
        assertTrue(guide().isNotEmpty())
        remote.assertFocused("ZDF")
        remote.assertFocused("heute-show")
        // Back leads to the list again, at the channel shown.
        remote.back()
        idle(FRAME)
        assertTrue(guide().isEmpty())
        assertTrue(panel().isNotEmpty())
        remote.assertFocused("Das Erste")
        assertEquals(1, player.opens.size)
    }

    @Test
    fun theKeysOfTheGuideAndOkWatchesTheChannel() {
        openTv()
        openGuide()
        // The guide opens at the channel shown on what runs now, with its description on top.
        remote.assertFocused("Das Erste")
        remote.assertFocused("Tagesschau")
        pages.waitFor("Nachrichten des Tages")
        compose.onNode(hasTestTag(LiveTvGuideKeys.NOW), useUnmergedTree = true).assertExists()
        remote.right()
        remote.assertFocused("Krimi")
        pages.waitFor("Folge 3")
        remote.left()
        remote.assertFocused("Tagesschau")
        // Down keeps the time: ZDF at 20:47 is the heute-show; then a channel without data.
        remote.down()
        remote.assertFocused("heute-show")
        remote.down()
        remote.assertFocused("Phoenix")
        remote.assertFocused(s(R.string.liveTv_noGuide))
        // The arrows never leave the grid.
        remote.down()
        remote.right()
        remote.assertFocused("Phoenix")
        // Digits jump to the number.
        remote.press(Key.Two)
        remote.assertFocused("ZDF")
        // OK on any cell: watch this channel, in full screen.
        val opened = player.opens.size
        remote.ok()
        idle(FRAME)
        assertTrue(guide().isEmpty())
        assertEquals(opened + 1, player.opens.size)
        assertTrue(player.opens.last().contains("/live/channels/5/"))
        compose.onNode(hasTestTag(LiveTvKeys.PICTURE)).assertExists()
    }

    @Test
    fun everyControlOfTheGuideIsReachableAndLabelledAndBackLeadsOut() {
        openTv()
        openGuide()
        remote.assertEveryControlReachable(inGuide)
        compose.onAllNodes(hasClickAction() and inGuide).fetchSemanticsNodes().forEach { node ->
            assertTrue("unlabelled control", label(node).isNotBlank())
        }
        // The Guide key closes it as well; Back in full screen closes the overlay, then leaves.
        remote.press(Key.Guide)
        idle(FRAME)
        assertTrue(guide().isEmpty())
        remote.assertFocused("Das Erste")
        openGuide()
        remote.back()
        idle(FRAME)
        assertTrue(guide().isEmpty())
        compose.onNode(hasTestTag(LiveTvKeys.PICTURE)).assertExists()
        assertEquals(1, player.opens.size)
        idle(OVERLAY_MS)
        remote.back()
        idle(FRAME)
        compose.onNode(hasTestTag(LiveTvKeys.PICTURE)).assertDoesNotExist()
    }

    @Test
    @Config(qualifiers = WIDE_TV)
    fun theGuideHoldsAtASecondWidth() {
        openTv()
        openGuide()
        compose.onNode(hasTestTag(LiveTvGuideKeys.GRID)).assertIsDisplayed()
        compose.onNode(hasTestTag(LiveTvGuideKeys.row(9))).assertIsDisplayed()
        remote.assertFocused("Tagesschau")
        remote.assertEveryControlReachable(inGuide)
        remote.back()
        idle(FRAME)
        assertTrue(guide().isEmpty())
    }

    @Test
    fun withoutProgrammeDataTheGuideSaysSoAndBackLeadsOut() {
        programmes = emptyMap()
        openTv()
        remote.press(Key.Guide)
        idle(FRAME)
        pages.waitFor(s(R.string.liveTv_noGuide))
        remote.assertFocused(s(R.string.common_back))
        remote.assertEveryControlReachable(inGuide)
        remote.ok()
        idle(FRAME)
        assertTrue(guide().isEmpty())
        compose.onNode(hasTestTag(LiveTvKeys.PICTURE)).assertExists()
    }

    private companion object {
        const val FRAME = 100L

        /** The second width (rule 8): a TV that reports 1280 × 720 dp. */
        const val WIDE_TV = "w1280dp-h720dp-land-television-xhdpi"
    }
}

/** A logo that does not load leaves nothing on the screen, never a broken image. */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = TV)
class LiveTvGuideLogoTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    /** The proportions are kept per process: every test starts from logos never seen. */
    @org.junit.Before
    fun forgetLogos() = LiveLogoRatios.shared.clear()

    private data class Broken(val id: Long)

    /** A loader whose fetcher fails once [gate] opens. */
    private fun brokenLogos(gate: CompletableDeferred<Unit>) = ImageLoader.Builder(compose.activity)
        .components {
            add(
                Fetcher.Factory<Broken> { _, _, _ ->
                    Fetcher {
                        gate.await()
                        throw IOException("gone")
                    }
                },
                Broken::class,
            )
        }
        .build()

    /** In the frame the logo is [height] high and as wide as its proportion, up to the maximum; elsewhere square (16 December 2026). */
    @Test
    fun theFrameLogoKeepsItsProportion() {
        val loader = shapedLogos(compose.activity)
        compose.setContent {
            TvTheme {
                CompositionLocalProvider(LocalTvImageLoader provides loader) {
                    androidx.compose.foundation.layout.Column {
                        LiveLogo(ShapedLogo(300, 200), 72.dp, androidx.compose.ui.Modifier.testTag("wide"), maxWidth = 180.dp)
                        LiveLogo(ShapedLogo(600, 100), 72.dp, androidx.compose.ui.Modifier.testTag("very-wide"), maxWidth = 180.dp)
                        LiveLogo(ShapedLogo(600, 100), 72.dp, androidx.compose.ui.Modifier.testTag("square"))
                    }
                }
            }
        }
        fun size(tag: String) = with(compose.density) {
            compose.onNode(hasTestTag(tag), useUnmergedTree = true).fetchSemanticsNode().size.let { androidx.compose.ui.unit.DpSize(it.width.toDp(), it.height.toDp()) }
        }
        // Each logo loads on its own: wait until both wide ones have their proportion (the square one keeps its size).
        compose.waitUntil(5_000) {
            ShadowLooper.idleMainLooper()
            size("wide").width > 72.dp + 1.dp && size("very-wide").width > 72.dp + 1.dp
        }
        // 3:2 takes one and a half times its height; 6:1 stops at the maximum; without a maximum it stays square.
        assertEquals(72.dp * 1.5f, size("wide").width.value.let { androidx.compose.ui.unit.Dp(Math.round(it).toFloat()) })
        assertEquals(androidx.compose.ui.unit.DpSize(180.dp, 72.dp), size("very-wide").let { androidx.compose.ui.unit.DpSize(androidx.compose.ui.unit.Dp(Math.round(it.width.value).toFloat()), androidx.compose.ui.unit.Dp(Math.round(it.height.value).toFloat())) })
        assertEquals(androidx.compose.ui.unit.DpSize(72.dp, 72.dp), size("square").let { androidx.compose.ui.unit.DpSize(androidx.compose.ui.unit.Dp(Math.round(it.width.value).toFloat()), androidx.compose.ui.unit.Dp(Math.round(it.height.value).toFloat())) })
    }

    @Test
    fun aLogoThatFailsDisappearsAndNoneDrawsNothing() {
        val gate = CompletableDeferred<Unit>()
        val loader = brokenLogos(gate)
        compose.setContent {
            TvTheme {
                CompositionLocalProvider(LocalTvImageLoader provides loader) {
                    LiveLogo(Broken(7), TvDimens.Menu.IconBox)
                    LiveLogo(null, TvDimens.Menu.IconBox)
                }
            }
        }
        // While it loads, one logo is there (the one without an address never is) …
        assertEquals(1, compose.onAllNodes(hasTestTag(LiveTvProgrammeKeys.LOGO), useUnmergedTree = true).fetchSemanticsNodes().size)
        gate.complete(Unit)
        // … and when it fails, it is gone.
        compose.waitUntil(5_000) {
            ShadowLooper.idleMainLooper()
            compose.onAllNodes(hasTestTag(LiveTvProgrammeKeys.LOGO), useUnmergedTree = true).fetchSemanticsNodes().isEmpty()
        }
    }

    /** With a sign of its own (the boxes of the recorded series) a logo that does not load leaves that in its place. */
    @Test
    fun aLogoThatFailsLeavesItsSign() {
        val gate = CompletableDeferred<Unit>()
        val loader = brokenLogos(gate)
        fun count(tag: String) = compose.onAllNodes(hasTestTag(tag), useUnmergedTree = true).fetchSemanticsNodes().size
        compose.setContent {
            TvTheme {
                CompositionLocalProvider(LocalTvImageLoader provides loader) {
                    LiveLogo(Broken(7), TvDimens.Menu.IconBox, sign = com.slouchcat.core.design.SlouchcatIcon.Tv.vector)
                }
            }
        }
        // On its way it is the logo's place, without the sign …
        assertEquals(1, count(LiveTvProgrammeKeys.LOGO))
        assertEquals(0, count(LiveTvProgrammeKeys.LOGO_SIGN))
        gate.complete(Unit)
        compose.waitUntil(5_000) {
            ShadowLooper.idleMainLooper()
            count(LiveTvProgrammeKeys.LOGO) == 0
        }
        // … and the sign's once it failed.
        assertEquals(1, count(LiveTvProgrammeKeys.LOGO_SIGN))
    }

    /** N3: a logo seen once comes back on a change of channel with its width at once, also while it loads again. */
    @Test
    fun aLogoSeenOnceComesBackWithItsWidthAtOnce() {
        val hold = CompletableDeferred<Unit>()
        val loads = java.util.concurrent.atomic.AtomicInteger()
        val loader = ImageLoader.Builder(compose.activity)
            .memoryCachePolicy(coil3.request.CachePolicy.DISABLED)
            .diskCachePolicy(coil3.request.CachePolicy.DISABLED)
            .components {
                add(
                    Fetcher.Factory<HeldLogo> { data, _, _ ->
                        Fetcher {
                            // The first load of each logo comes; every later one waits.
                            if (loads.getAndIncrement() >= 2) hold.await()
                            ImageFetchResult(
                                android.graphics.Bitmap.createBitmap(data.width, data.height, android.graphics.Bitmap.Config.ARGB_8888).asImage(),
                                isSampled = false,
                                dataSource = DataSource.MEMORY,
                            )
                        }
                    },
                    HeldLogo::class,
                )
            }
            .build()
        val wide = HeldLogo(300, 200, "wide-tv")
        val square = HeldLogo(100, 100, "square-tv")
        var model by androidx.compose.runtime.mutableStateOf(wide)
        compose.setContent {
            TvTheme {
                CompositionLocalProvider(LocalTvImageLoader provides loader) {
                    LiveLogo(model, 72.dp, androidx.compose.ui.Modifier.testTag("logo"), maxWidth = 180.dp)
                }
            }
        }
        fun width() = with(compose.density) { Math.round(compose.onNode(hasTestTag("logo"), useUnmergedTree = true).fetchSemanticsNode().size.width.toDp().value) }
        compose.waitUntil(5_000) {
            ShadowLooper.idleMainLooper()
            width() > 72
        }
        model = square
        compose.waitUntil(5_000) {
            ShadowLooper.idleMainLooper()
            loads.get() >= 2
        }
        compose.waitForIdle()
        // Back to the wide logo: its load waits, its width is there.
        model = wide
        // Its load has started and waits (on the loader's own thread).
        compose.waitUntil(5_000) {
            ShadowLooper.idleMainLooper()
            loads.get() >= 3
        }
        assertEquals(Math.round(72 * 1.5f), width())
        hold.complete(Unit)
    }
}

/** A logo of [width] × [height] pixels under its own [key] (a key per test: the proportions are kept per process). */
internal data class HeldLogo(val width: Int, val height: Int, val key: String)

/** A logo of [width] × [height] pixels, made on the spot (no network). */
internal data class ShapedLogo(val width: Int, val height: Int)

/** An image loader that draws [ShapedLogo]s. */
internal fun shapedLogos(context: android.content.Context) = ImageLoader.Builder(context)
    .components {
        add(
            Fetcher.Factory<ShapedLogo> { data, _, _ ->
                Fetcher {
                    ImageFetchResult(
                        android.graphics.Bitmap.createBitmap(data.width, data.height, android.graphics.Bitmap.Config.ARGB_8888).asImage(),
                        isSampled = false,
                        dataSource = DataSource.MEMORY,
                    )
                }
            },
            ShapedLogo::class,
        )
    }
    .build()
