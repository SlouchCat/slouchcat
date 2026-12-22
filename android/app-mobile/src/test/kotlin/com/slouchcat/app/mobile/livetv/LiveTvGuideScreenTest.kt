package com.slouchcat.app.mobile.livetv

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.setValue
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipeLeft
import androidx.compose.ui.test.swipeUp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.platform.testTag
import coil3.ImageLoader
import coil3.fetch.Fetcher
import coil3.fetch.ImageFetchResult
import coil3.decode.DataSource
import coil3.asImage
import com.slouchcat.app.mobile.media.LocalMediaImageLoader
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveGuide
import com.slouchcat.core.api.generated.models.LiveGuideChannel
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveProgrammeBrief
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.player.LiveGuideData
import com.slouchcat.core.player.LiveGuideAxis
import com.slouchcat.core.player.LiveGuideTimes
import com.slouchcat.core.player.LiveGuideView
import com.slouchcat.core.player.LiveGuideWindows
import com.slouchcat.core.player.LiveLogoRatios
import com.slouchcat.core.strings.R
import kotlinx.coroutines.CompletableDeferred
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper
import java.io.IOException
import java.time.Duration
import java.time.Instant
import java.time.ZoneOffset

/**
 * «Programmführer» on the phone (concept 31, 11.5 and 13; package 6; rule 8, K31-F-50): rows are
 * channels, columns half hours on the device's clock, the line «jetzt», the description of the
 * chosen programme; a tap on a cell chooses, «Frühere/Spätere Sendung» and «Diesen Sender
 * schauen» are buttons; one finger scrolls both ways; every control and every cell is labelled;
 * the bar and the system's Back close it; hochkant and quer, 200 % font; «Keine Programmdaten»,
 * «Keine Angabe», no answer. The clock is fixed: 20:47 in Zurich.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveTvGuideScreenTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private val events = RecordedGuide()
    private val seen = mutableListOf<Instant>()
    private val now = CLOCK.now
    private val zone = CLOCK.zone

    private fun at(text: String) = Instant.parse(text).atOffset(ZoneOffset.UTC)

    private fun channel(id: Long, name: String, number: Int) = LiveChannel(id = id, name = name, number = number, scarce = false, favorite = false, groupIds = emptyList())

    /** Twelve channels, more than a screen holds; channel 9 has no programme data. */
    private val channels = listOf(channel(3, "Das Erste", 1), channel(5, "ZDF", 2), channel(9, "Phoenix", 4)) +
        (10L..18L).map { channel(it, "Sender $it", it.toInt()) }

    private val programmes: Map<Long, List<LiveProgramme>> = mapOf(
        3L to listOf(
            LiveProgramme(at("2026-12-11T19:30:00Z"), at("2026-12-11T20:00:00Z"), "Tagesschau", description = "Nachrichten des Tages"),
            LiveProgramme(at("2026-12-11T20:00:00Z"), at("2026-12-11T21:30:00Z"), "Krimi", subtitle = "Folge 3"),
        ),
        5L to listOf(
            LiveProgramme(at("2026-12-11T19:30:00Z"), at("2026-12-11T20:30:00Z"), "heute-show"),
            LiveProgramme(at("2026-12-11T21:00:00Z"), at("2026-12-11T22:00:00Z"), "heute-journal"),
        ),
    ) + (10L..18L).associateWith { listOf(LiveProgramme(at("2026-12-11T19:30:00Z"), at("2026-12-11T21:00:00Z"), "Film $it")) }

    private fun ready(row: Int = 0, time: Instant = now): LiveTvGuideUi {
        val from = LiveGuideTimes.slotStart(now, zone)
        val until = from.plus(Duration.ofHours(6))
        val data = LiveGuideData(from, from).plus(LiveGuide(channels.map { LiveGuideChannel(it.id, programmes[it.id].orEmpty()) }), until)
        val axis = LiveGuideAxis(from, data.until, data.until.minusMillis(1))
        val rows = data.rows(channels)
        val view = LiveGuideView(axis, now, zone, row = row, time = time)
        val (earlier, later) = listOf(-1, 1).map { view.canStep(rows, it, LiveGuideWindows(from), emptySet()) }
        return LiveTvGuideUi(GuideState.Ready(rows), axis, now, zone, row, time, earlier = earlier, later = later)
    }

    private fun show(ui: LiveTvGuideUi) = compose.setContent {
        SlouchcatTheme {
            LiveTvGuide(ui, logo = { null }, events = object : LiveTvGuideEvents by events {
                override fun onSeen(from: Instant, until: Instant, place: Long, moving: Boolean) {
                    seen += until
                }
            })
        }
    }

    private fun s(id: Int, vararg args: Any) = com.slouchcat.app.mobile.livetv.s(id, *args)

    private fun time(utc: String) = LiveGuideTimes.time(Instant.parse(utc), zone, compose.activity.resources.configuration.locales[0])

    private fun back() = compose.activityRule.scenario.onActivity { it.onBackPressedDispatcher.onBackPressed() }

    /**
     * Rule 8 for the guide: every control has a label; the buttons are 48 dp both ways. A cell of
     * the grid is as wide as its programme lasts (a short one may be narrower, «Frühere/Spätere
     * Sendung» reach it with a button), so cells are checked for their height only.
     */
    private fun assertControls() {
        val nodes = compose.onAllNodes(hasClickAction()).fetchSemanticsNodes()
        assertTrue(nodes.isNotEmpty())
        val minimum = with(compose.density) { 48.dp.toPx() } - 0.5f
        for (node in nodes) {
            val config = node.config
            val label = (config.getOrNull(SemanticsProperties.ContentDescription).orEmpty() + config.getOrNull(SemanticsProperties.Text).orEmpty().map { it.text }).filter { it.isNotBlank() }
            assertTrue("control without a label: $config", label.isNotEmpty())
            val bounds = node.touchBoundsInRoot
            if (bounds.width <= 0f || bounds.height <= 0f) continue
            val cell = config.getOrNull(SemanticsProperties.TestTag).orEmpty().startsWith("livetv-guide-cell")
            if (!cell) assertTrue("«${label.first()}» is ${bounds.width} px wide", bounds.width >= minimum)
            assertTrue("«${label.first()}» is ${bounds.height} px high", bounds.height >= minimum)
        }
    }

    private fun guide() {
        show(ready())
        compose.onNodeWithTag(LiveTvGuideKeys.GUIDE).assertIsDisplayed()
        // The chosen programme on top: channel, title, times, description.
        compose.onNodeWithText(s(R.string.liveTv_number, 1) + s(R.string.format_separator) + "Das Erste").assertExists()
        compose.onNodeWithTag(LiveTvGuideKeys.DESCRIPTION).assertIsDisplayed()
        compose.onNode(hasText("Nachrichten des Tages")).assertExists()
        compose.onNode(hasText(s(R.string.liveTv_times, time("2026-12-11T19:30:00Z"), time("2026-12-11T20:00:00Z")))).assertExists()
        // The half hours of the device's clock, the line «jetzt».
        compose.onNodeWithText(time("2026-12-11T19:30:00Z")).assertExists()
        compose.onNodeWithTag(LiveTvGuideKeys.NOW, useUnmergedTree = true).assertExists()
        compose.onNodeWithTag(LiveTvGuideKeys.cell(3, 0)).assertIsSelected()
        assertControls()
        compose.onNodeWithContentDescription(s(R.string.liveTv_guideEarlier)).assertIsNotEnabled()
        compose.onNodeWithContentDescription(s(R.string.liveTv_guideLater)).performClick()
        compose.onNodeWithTag(LiveTvGuideKeys.cell(3, 0)).performClick()
        compose.onNodeWithText(s(R.string.liveTv_watchChannel)).performClick()
        compose.onNodeWithContentDescription(s(R.string.liveTv_guideClose)).performClick()
        back()
        assertEquals(listOf("step:1", "choose:0:2026-12-11T19:30:00Z", "watch:3", "close", "close"), events.calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun guidePhone() = guide()

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun guidePhoneLargeFont() = guide()

    @Test @Config(qualifiers = TABLET)
    fun guideTablet() = guide()

    @Test @Config(qualifiers = "w915dp-h412dp-land", fontScale = 2f)
    fun guideOnATurnedPhoneAtLargeFont() = guide()

    /** Every cell tells a screen reader channel, programme and times; a gap says «Keine Angabe». */
    @Test @Config(qualifiers = PHONE)
    fun everyCellIsLabelled() {
        show(ready())
        val separator = s(R.string.format_separator)
        val krimi = listOf(s(R.string.liveTv_number, 1), "Das Erste", "Krimi", s(R.string.liveTv_times, time("2026-12-11T20:00:00Z"), time("2026-12-11T21:30:00Z"))).joinToString(separator)
        compose.onNodeWithTag(LiveTvGuideKeys.cell(3, 1)).assertExists()
        assertTrue(compose.onAllNodes(hasContentDescription(krimi)).fetchSemanticsNodes().isNotEmpty())
        compose.onNode(hasTestTag(LiveTvGuideKeys.cell(5, 1)) and hasContentDescription(s(R.string.liveTv_noInfo), substring = true)).assertExists()
        // Behind the last programme (item 2 of the third addendum) and in a row without any: no data.
        compose.onNode(hasTestTag(LiveTvGuideKeys.cell(5, 3)) and hasContentDescription(s(R.string.liveTv_noGuide), substring = true)).assertExists()
        compose.onNode(hasTestTag(LiveTvGuideKeys.cell(9, 0)) and hasContentDescription(s(R.string.liveTv_noGuide), substring = true)).assertExists()
    }

    /** One finger: sideways through the time (the right edge is reported, so the next piece loads), up through the channels. */
    @Test @Config(qualifiers = PHONE)
    fun oneFingerScrollsBothWays() {
        show(ready())
        compose.waitForIdle()
        val first = seen.last()
        compose.onNodeWithTag(LiveTvGuideKeys.row(3)).performTouchInput { swipeLeft() }
        compose.waitForIdle()
        assertTrue("the edge moved on: $first → ${seen.last()}", seen.last() > first)
        assertTrue(compose.onAllNodes(hasTestTag(LiveTvGuideKeys.row(18))).fetchSemanticsNodes().isEmpty())
        repeat(3) { compose.onNodeWithTag(LiveTvGuideKeys.GRID).performTouchInput { swipeUp() } }
        compose.waitForIdle()
        compose.onNodeWithTag(LiveTvGuideKeys.row(18)).assertExists()
    }

    /** A later programme: its title, times and subtitle on top, its cell marked. */
    @Test @Config(qualifiers = PHONE)
    fun theChosenProgrammeIsShownWithItsSubtitle() {
        show(ready(time = Instant.parse("2026-12-11T20:10:00Z")))
        compose.onNodeWithText("Krimi").assertExists()
        compose.onNode(hasText(s(R.string.liveTv_times, time("2026-12-11T20:00:00Z"), time("2026-12-11T21:30:00Z")) + s(R.string.format_separator) + "Folge 3")).assertExists()
        compose.onNodeWithTag(LiveTvGuideKeys.cell(3, 1)).assertIsSelected()
    }

    private fun message(state: GuideState, text: Int, retry: Boolean) {
        show(ready().copy(state = state))
        compose.onNodeWithText(s(text)).assertIsDisplayed()
        assertEquals(retry, compose.onAllNodes(hasText(s(R.string.liveTv_retry))).fetchSemanticsNodes().isNotEmpty())
        assertControls()
        if (retry) compose.onNodeWithText(s(R.string.liveTv_retry)).performClick()
        back()
        assertEquals(if (retry) listOf("retry", "close") else listOf("close"), events.calls)
    }

    @Test @Config(qualifiers = PHONE)
    fun noProgrammeDataSaysSo() = message(GuideState.NoData, R.string.liveTv_noGuide, retry = false)

    @Test @Config(qualifiers = TABLET)
    fun aProfileWithoutTheRightGetsItsMessage() = message(GuideState.NotAllowed, R.string.liveTv_notAllowed, retry = false)

    @Test @Config(qualifiers = PHONE, fontScale = 2f)
    fun noAnswerOffersRetry() = message(GuideState.Failed, R.string.errors_code_unknown, retry = true)
}

/** A logo that does not load leaves nothing on the screen, never a broken image; no logo draws nothing. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36], qualifiers = PHONE)
class LiveTvLogoTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    /** The proportions are kept per process: every test starts from logos never seen. */
    @org.junit.Before
    fun forgetLogos() = LiveLogoRatios.shared.clear()

    private data class Broken(val id: Long)

    /** In the frame the logo is [height] high and as wide as its proportion, up to the maximum; elsewhere square (16 December 2026). */
    @Test
    fun theFrameLogoKeepsItsProportion() {
        val loader = shapedLogos(compose.activity)
        compose.setContent {
            SlouchcatTheme {
                CompositionLocalProvider(LocalMediaImageLoader provides loader) {
                    androidx.compose.foundation.layout.Column {
                        LiveLogo(ShapedLogo(300, 200), 48.dp, androidx.compose.ui.Modifier.testTag("wide"), maxWidth = 96.dp)
                        LiveLogo(ShapedLogo(600, 100), 48.dp, androidx.compose.ui.Modifier.testTag("very-wide"), maxWidth = 96.dp)
                        LiveLogo(ShapedLogo(600, 100), 48.dp, androidx.compose.ui.Modifier.testTag("square"))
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
            size("wide").width > 48.dp + 1.dp && size("very-wide").width > 48.dp + 1.dp
        }
        // 3:2 takes one and a half times its height; 6:1 stops at the maximum; without a maximum it stays square.
        assertEquals(48.dp * 1.5f, size("wide").width.value.let { androidx.compose.ui.unit.Dp(Math.round(it).toFloat()) })
        assertEquals(androidx.compose.ui.unit.DpSize(96.dp, 48.dp), size("very-wide").let { androidx.compose.ui.unit.DpSize(androidx.compose.ui.unit.Dp(Math.round(it.width.value).toFloat()), androidx.compose.ui.unit.Dp(Math.round(it.height.value).toFloat())) })
        assertEquals(androidx.compose.ui.unit.DpSize(48.dp, 48.dp), size("square").let { androidx.compose.ui.unit.DpSize(androidx.compose.ui.unit.Dp(Math.round(it.width.value).toFloat()), androidx.compose.ui.unit.Dp(Math.round(it.height.value).toFloat())) })
    }

    @Test
    fun aLogoThatFailsDisappearsAndNoneDrawsNothing() {
        val gate = CompletableDeferred<Unit>()
        val loader = ImageLoader.Builder(compose.activity)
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
        compose.setContent {
            SlouchcatTheme {
                CompositionLocalProvider(LocalMediaImageLoader provides loader) {
                    LiveLogo(Broken(7), 40.dp)
                    LiveLogo(null, 40.dp)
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
        val wide = HeldLogo(300, 200, "wide-phone")
        val square = HeldLogo(100, 100, "square-phone")
        var model by androidx.compose.runtime.mutableStateOf(wide)
        compose.setContent {
            SlouchcatTheme {
                CompositionLocalProvider(LocalMediaImageLoader provides loader) {
                    LiveLogo(model, 48.dp, androidx.compose.ui.Modifier.testTag("logo"), maxWidth = 96.dp)
                }
            }
        }
        fun width() = with(compose.density) { Math.round(compose.onNode(hasTestTag("logo"), useUnmergedTree = true).fetchSemanticsNode().size.width.toDp().value) }
        compose.waitUntil(5_000) {
            ShadowLooper.idleMainLooper()
            width() > 48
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
        assertEquals(Math.round(48 * 1.5f), width())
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
