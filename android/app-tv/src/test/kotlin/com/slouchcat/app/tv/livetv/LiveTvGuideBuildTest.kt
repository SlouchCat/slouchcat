package com.slouchcat.app.tv.livetv

import androidx.activity.ComponentActivity
import androidx.compose.runtime.Composer
import androidx.compose.runtime.CompositionTracer
import androidx.compose.runtime.InternalComposeTracingApi
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import com.slouchcat.app.tv.audio.AudioFeature
import com.slouchcat.app.tv.player.PlayerFeature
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
import com.slouchcat.core.browse.testing.FakeHome
import com.slouchcat.core.browse.testing.FakeRadio
import com.slouchcat.core.browse.testing.FakeRecordings
import com.slouchcat.core.browse.testing.sessionInfo
import com.slouchcat.core.player.LiveGuideSource
import com.slouchcat.core.player.testing.FakeLiveTvPlayer
import com.slouchcat.core.strings.R
import java.time.Duration
import java.time.Instant
import java.time.ZoneId
import java.time.ZoneOffset
import java.util.concurrent.TimeUnit
import kotlin.coroutines.EmptyCoroutineContext
import org.junit.After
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
 * M-2 of the review of the TV's guide: a key in the guide builds the guide, not what lies below it. The
 * page «Fernsehen» holds a button for every group and a line for every channel in view, the picture
 * its overlay; what Compose builds is counted, not timed. The clock is fixed.
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = TV)
@OptIn(InternalComposeTracingApi::class)
class LiveTvGuideBuildTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val pages = Pages(compose)
    private val remote = pages.remote
    private val audio = TestAudio()
    private val player = FakeLiveTvPlayer()
    private val now = Instant.parse("2026-12-11T19:47:00Z")
    private val channels = (1..40).map { LiveChannel(id = it.toLong(), name = "Kanal $it", number = it, scarce = false, favorite = false, groupIds = emptyList()) }
    private val groups = (1..30).map { LiveGroup(it.toLong(), "Gruppe $it", listOf(it.toLong())) }

    private val live = LiveTvFeature(
        player = { _, _ -> player },
        channels = { LiveChannels { ApiResult.Ok(LiveChannelList(channels, groups)) } },
        codecs = { _, _ -> null },
        last = { LastLiveChannel.None },
        background = EmptyCoroutineContext,
        guide = {
            LiveGuideSource { from, hours ->
                ApiResult.Ok(
                    LiveGuide(
                        channels.map { channel ->
                            LiveGuideChannel(channel.id, (0 until hours).map { from.plus(Duration.ofHours(it.toLong())).atOffset(ZoneOffset.UTC) }.map { LiveProgramme(it, it.plusHours(1), "K${channel.id} ${it.hour}") })
                        },
                    ),
                )
            }
        },
        wallClock = { now },
        zone = { ZoneId.of("Europe/Zurich") },
    )

    /** The composables built since [count] began, by name. */
    private val built = mutableListOf<String>()

    private fun count() {
        built.clear()
        Composer.setTracer(
            object : CompositionTracer {
                override fun traceEventStart(key: Int, dirty1: Int, dirty2: Int, info: String) {
                    built += info.substringBefore(' ')
                }

                override fun traceEventEnd() = Unit

                override fun isTraceInProgress() = true
            },
        )
    }

    private fun times(name: String) = built.count { it.substringAfterLast('.') == name }

    @After
    fun stopCounting() {
        Composer.setTracer(
            object : CompositionTracer {
                override fun traceEventStart(key: Int, dirty1: Int, dirty2: Int, info: String) = Unit

                override fun traceEventEnd() = Unit

                override fun isTraceInProgress() = false
            },
        )
    }

    private fun idle(ms: Long = FRAME) {
        compose.mainClock.advanceTimeBy(ms)
        ShadowLooper.idleMainLooper(ms, TimeUnit.MILLISECONDS)
        remote.settle()
    }

    private fun page() {
        val auth = com.slouchcat.app.tv.testing.FakeAuth().apply { info = ApiResult.Ok(sessionInfo().copy(liveTv = true)) }
        val features = com.slouchcat.app.tv.shell.features.filterNot { it is AudioFeature || it is LiveTvFeature || it is PlayerFeature } + audio.feature + live
        pages.show({ it.copy(home = FakeHome(), radio = FakeRadio(), recordings = FakeRecordings()) }, features = features, auth = auth)
        val name = compose.activity.getString(R.string.nav_liveTv)
        pages.waitFor(name)
        pages.openRail(name)
        idle()
    }

    /** Every key moves the cursor by one cell or row, so the guide is built and the count counts. */
    private fun keys() {
        remote.press(Key.Guide)
        idle()
        assertTrue(compose.onAllNodes(hasTestTag(LiveTvGuideKeys.GRID)).fetchSemanticsNodes().isNotEmpty())
        // The overlay of the picture has gone by itself.
        idle(OVERLAY_GONE_MS)
        count()
        remote.down(3)
        remote.right(3)
        assertTrue("the guide itself: $built", times("GuideCells") >= 6)
    }

    @Test
    fun aKeyInTheGuideDoesNotBuildThePageBelow() {
        page()
        keys()
        assertEquals("LiveTvPage", 0, times("LiveTvPage"))
        assertEquals("Channels", 0, times("Channels"))
        // Nor the row of the groups above the grid.
        assertEquals("GuideGroups", 0, times("GuideGroups"))
    }

    @Test
    fun aKeyInTheGuideDoesNotBuildThePictureBelow() {
        page()
        remote.ok()
        idle()
        player.picture()
        idle()
        keys()
        assertEquals("LiveTvScreen", 0, times("LiveTvScreen"))
        assertEquals("Picture", 0, times("Picture"))
        assertEquals("GuideGroups", 0, times("GuideGroups"))
    }

    private companion object {
        const val FRAME = 100L
        const val OVERLAY_GONE_MS = 6_000L
    }
}
