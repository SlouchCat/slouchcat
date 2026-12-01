package com.slouchcat.app.mobile.profilesettings

import android.content.Context
import androidx.compose.material3.SnackbarHostState
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.test.core.app.ApplicationProvider
import com.slouchcat.app.mobile.testing.assertEveryControlLabelledAndTappableWhenScrolled
import com.slouchcat.app.mobile.testing.reveal
import com.slouchcat.core.api.generated.models.Accent
import com.slouchcat.core.api.generated.models.Language
import com.slouchcat.core.api.generated.models.Profile
import com.slouchcat.core.api.generated.models.ProfileLiveUsage
import com.slouchcat.core.browse.profilesettings.PinKind
import com.slouchcat.core.browse.profilesettings.ProfileEditor
import com.slouchcat.core.browse.profilesettings.ProfileSettingsUiState
import com.slouchcat.core.browse.testing.profile
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.strings.R
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * The question before a profile is deleted, with live TV stage 5 (concept 28 `14` LS-21, `03`
 * DR-04, rule 8): «Auch seine 3 Aufnahmen (4.2 GB) werden gelöscht; laufende Aufnahmen enden
 * vorher.» when the profile has recordings, nothing about them when it has none or the server is
 * older (no answer); at two widths every control labelled.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class ProfileDeleteRecordingsTest {
    @get:Rule
    val compose = createComposeRule()

    private val context = ApplicationProvider.getApplicationContext<Context>()

    private val events = object : ProfileSettingsEvents {
        override fun onBack() = Unit
        override fun onRetry() = Unit
        override fun onSwitchProfile() = Unit
        override fun onAdvice() = Unit
        override fun onAdd() = Unit
        override fun onEdit(profile: Profile) = Unit
        override fun onDismiss() = Unit
        override fun onName(name: String) = Unit
        override fun onAccent(accent: Accent) = Unit
        override fun onRating(age: Int) = Unit
        override fun onToggleLanguages() = Unit
        override fun onLanguage(language: Language) = Unit
        override fun onAllLibraries(all: Boolean) = Unit
        override fun onLibrary(id: Long, on: Boolean) = Unit
        override fun onWatchLimit(text: String) = Unit
        override fun onCanRequest(on: Boolean) = Unit
        override fun onPinForm(kind: PinKind?) = Unit
        override fun onPinFirst(digits: String) = Unit
        override fun onPinSecond(digits: String) = Unit
        override fun onPinApply() = Unit
        override fun onPinRemove(kind: PinKind) = Unit
        override fun onDeleteAsk(ask: Boolean) = Unit
        override fun onDelete() = Unit
        override fun onSave() = Unit
    }

    private fun show(usage: ProfileLiveUsage?) {
        val state = ProfileSettingsUiState(
            profiles = Loadable.Ready(listOf(profile(1, "Marco", primary = true), profile(3, "Kinder", rating = 6))),
            editor = ProfileEditor(id = 3, name = "Kinder", rating = 6, confirmDelete = true),
        )
        compose.setContent { SlouchcatTheme { ProfileSettingsScreen(state, SnackbarHostState(), events, deleteUsage = usage) } }
    }

    private fun withRecordings() {
        show(ProfileLiveUsage(recordings = 3, bytes = 4_200_000_000))
        compose.assertEveryControlLabelledAndTappableWhenScrolled()
        val text = context.resources.getQuantityString(R.plurals.profiles_settings_delete_recordings, 3, 3, "4.2\u00a0GB")
        compose.reveal(compose.onNodeWithTag(PROFILE_DELETE_RECORDINGS, useUnmergedTree = true)).assertExists()
        assertEquals(1, compose.onAllNodes(androidx.compose.ui.test.hasText(text), useUnmergedTree = true).fetchSemanticsNodes().size)
    }

    @Test @Config(qualifiers = "w412dp-h915dp")
    fun withRecordingsPhone() = withRecordings()

    @Test @Config(qualifiers = "w1280dp-h800dp-land")
    fun withRecordingsTablet() = withRecordings()

    @Test @Config(qualifiers = "w412dp-h915dp")
    fun withoutRecordingsNothingIsSaid() {
        show(ProfileLiveUsage(recordings = 0, bytes = 0))
        compose.waitForIdle()
        assertTrue(compose.onAllNodes(androidx.compose.ui.test.hasTestTag(PROFILE_DELETE_RECORDINGS), useUnmergedTree = true).fetchSemanticsNodes().isEmpty())
    }
}
