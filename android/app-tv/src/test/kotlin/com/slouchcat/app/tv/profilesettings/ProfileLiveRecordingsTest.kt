package com.slouchcat.app.tv.profilesettings

import androidx.activity.ComponentActivity
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import com.slouchcat.app.tv.live.LiveTvFeature
import com.slouchcat.app.tv.testing.Pages
import com.slouchcat.app.tv.testing.TV
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveRights
import com.slouchcat.core.browse.testing.FakeHome
import com.slouchcat.core.browse.testing.FakeLive
import com.slouchcat.core.browse.testing.FakeLiveRecordings
import com.slouchcat.core.browse.testing.sessionInfo
import com.slouchcat.core.browse.testing.testRecording
import com.slouchcat.core.player.testing.FakeEngine
import com.slouchcat.core.player.testing.FakeLiveServer
import com.slouchcat.core.player.testing.FakeRecordingServer
import com.slouchcat.core.strings.R
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper
import java.util.concurrent.TimeUnit

/**
 * The live TV parts of «Profile verwalten» (concept 28 stage 5, `14` LS-21, DR-02, DR-04): the way to
 * «Aufnahmen meiner Profile» for the primary profile with the right, and the recordings named in the
 * question before deleting a profile. The server is a fake.
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [34], qualifiers = TV)
class ProfileLiveRecordingsTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val pages = Pages(compose)
    private val remote = pages.remote
    private val recordings = FakeLiveRecordings()

    private fun s(id: Int, vararg args: Any) = pages.s(id, *args)

    private fun until(done: () -> Boolean) {
        repeat(WAIT_STEPS) {
            if (done()) return
            ShadowLooper.idleMainLooper(STEP_MS, TimeUnit.MILLISECONDS)
            remote.settle()
        }
        assertTrue("did not happen: ${recordings.calls}", done())
    }

    private fun features(profiles: Boolean) = com.slouchcat.app.tv.shell.features.filterNot { it is LiveTvFeature } + LiveTvFeature(
        repository = { FakeLive() },
        server = { FakeLiveServer() },
        engine = { _, _ -> FakeEngine { 0 } },
        rights = { { ApiResult.Ok(sessionInfo().copy(live = LiveRights(tv = true, recordings = true, profileRecordings = profiles))) } },
        recordings = { recordings },
        recordingServer = { FakeRecordingServer() },
        capabilities = { _, _ -> { null } },
    )

    /**
     * «Profile verwalten» (`14` LS-21, DR-02, DR-04): the primary profile reaches «Aufnahmen meiner
     * Profile» there, and the question before deleting a profile names its recordings.
     */
    @Test
    fun theProfilesLeadToTheirRecordingsAndDeletingNamesThem() {
        val repo = com.slouchcat.core.browse.testing.FakeProfileSettings(
            com.slouchcat.core.browse.testing.profile(1, "Primary", primary = true),
            com.slouchcat.core.browse.testing.profile(2, "Kid", rating = 12),
        )
        recordings.profileRows[2L] = mutableListOf(testRecording("kid-1", title = "Testsendung Kind"), testRecording("kid-2", title = "Testsendung Kind 2"))
        recordings.profiles = listOf(com.slouchcat.core.api.generated.models.LiveProfileRecordings(2, "Kid", 2, 2_000_000_000))
        pages.show({ it.copy(home = FakeHome(), profiles = repo) }, features = features(profiles = true))
        pages.openRail(s(R.string.tv_settings_title))
        pages.waitFor(s(R.string.app_profiles_manage_title))
        remote.down()
        remote.ok()
        pages.waitFor(s(R.string.live_recordings_profilesLink))
        // The question before deleting «Kid»: its two recordings go with it.
        remote.down()
        remote.ok()
        repeat(MENU_SEARCH) { if (!remote.focusedLabel().contains(s(R.string.profiles_settings_form_save))) remote.down() }
        remote.right()
        remote.ok()
        until { recordings.count("profileUsage:2") > 0 }
        pages.waitFor(pages.context.resources.getQuantityString(R.plurals.profiles_settings_delete_recordings, 2, 2, "2.0 GB").substringBefore("("))
        remote.back()
        remote.back()
        // Down to «Aufnahmen meiner Profile», OK: LS-14 with «Kid».
        repeat(MENU_SEARCH) { if (!remote.focusedLabel().contains(s(R.string.live_recordings_profilesLink))) remote.down() }
        remote.assertFocused(s(R.string.live_recordings_profilesLink))
        remote.ok()
        until { recordings.count("profiles") > 0 }
        pages.waitFor(s(R.string.live_recordings_profiles_intro))
        remote.assertFocused("Kid")
    }


    @Test
    fun withoutTheRightThereIsNoWayToTheProfilesRecordings() {
        val repo = com.slouchcat.core.browse.testing.FakeProfileSettings(com.slouchcat.core.browse.testing.profile(1, "Primary", primary = true))
        pages.show({ it.copy(home = FakeHome(), profiles = repo) }, features = features(profiles = false))
        pages.openRail(s(R.string.tv_settings_title))
        pages.waitFor(s(R.string.app_profiles_manage_title))
        remote.down()
        remote.ok()
        pages.waitFor(s(R.string.profiles_settings_add))
        compose.onNodeWithTag(LIVE_RECORDINGS).assertDoesNotExist()
    }

    private companion object {
        const val MENU_SEARCH = 12
        const val WAIT_STEPS = 60
        const val STEP_MS = 100L
    }
}
