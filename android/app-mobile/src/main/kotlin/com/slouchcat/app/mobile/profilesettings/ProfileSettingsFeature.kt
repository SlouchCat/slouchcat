package com.slouchcat.app.mobile.profilesettings

import androidx.compose.material3.SnackbarHostState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import androidx.navigation.NavGraphBuilder
import androidx.navigation.compose.composable
import com.slouchcat.app.mobile.AppGraph
import com.slouchcat.app.mobile.browse.ProfilesSettingsRoute
import com.slouchcat.app.mobile.media.ShowMessages
import com.slouchcat.app.mobile.shell.AppScope
import com.slouchcat.app.mobile.shell.Feature
import com.slouchcat.app.mobile.shell.MoreEntry
import com.slouchcat.app.mobile.shell.MoreSection
import com.slouchcat.core.api.generated.models.Accent
import com.slouchcat.core.api.generated.models.Language
import com.slouchcat.core.api.generated.models.Profile
import com.slouchcat.core.api.map
import com.slouchcat.core.browse.profilesettings.PinKind
import com.slouchcat.core.browse.profilesettings.ProfileMessage
import com.slouchcat.core.browse.profilesettings.ProfileSettingsViewModel
import com.slouchcat.core.browse.profilesettings.contentChanged
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.media.data.ProfileSettingsRepository
import com.slouchcat.core.session.ActiveProfile
import com.slouchcat.core.session.SessionState
import com.slouchcat.core.strings.R
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.ProfileLiveUsage
import com.slouchcat.core.media.data.ApiLiveRecordingRepository
import com.slouchcat.core.media.data.LiveRecordingRepository

/**
 * «Profile verwalten» of stage 4 (mockup `/settings/profiles`): the first row of «Einstellungen»
 * in «Mehr» and the page. The profile choice links here with `opener(ProfilesSettingsRoute)`.
 * [repository]: tests bring a fake.
 */
class ProfileSettingsFeature(
    /** Live TV stage 5: number and size of a profile's recordings for the delete question (first: callers pass [repository] as the trailing lambda). */
    private val liveRecordings: (AppGraph) -> LiveRecordingRepository = { ApiLiveRecordingRepository(it.api, it.http) },
    private val repository: (AppGraph) -> ProfileSettingsRepository = { it.media.profiles },
) : Feature {
    override val more = listOf(
        MoreEntry("profiles", MoreSection.Settings, 10, R.string.app_profiles_manage_title, SlouchcatIcon.Users, ProfilesSettingsRoute, subtitle = { subtitle(it) }),
    )

    @Composable
    private fun subtitle(graph: AppGraph): String {
        val session by graph.session.state.collectAsStateWithLifecycle()
        val canManage = (session as? SessionState.Ready)?.profile?.isPrimary == true
        // One request per session, not per drawing; the page sets it again after its changes (code review L-5).
        val profiles = graph.media.profilesCount
        LaunchedEffect(graph) {
            if (profiles.count.value == null) graph.session.server?.let { server -> profiles.refresh { graph.auth.profiles(server).map { it.size } } }
        }
        val count by profiles.count.collectAsStateWithLifecycle()
        return profilesSubtitle(count, canManage)
    }

    override fun NavGraphBuilder.register(app: AppScope) {
        val graph = app.graph
        val navigator = app.navigator
        composable<ProfilesSettingsRoute> {
            val vm = viewModel {
                ProfileSettingsViewModel(graph.session, repository(graph), graph.media.profilesCount, requestRight = true) { before, saved, partly -> activeChanged(graph, before, saved, partly) }
            }
            val state by vm.state.collectAsStateWithLifecycle()
            val snackbar = remember { SnackbarHostState() }
            ShowMessages(vm.messages, snackbar) { message ->
                when (message) {
                    is ProfileMessage.Added -> getString(R.string.app_profiles_manage_added, message.name)
                    ProfileMessage.Saved -> getString(R.string.app_profiles_manage_saved)
                    is ProfileMessage.Deleted -> getString(R.string.app_profiles_manage_deleted, message.name)
                    ProfileMessage.Partly -> getString(R.string.app_profiles_manage_partly)
                }
            }
            val events = remember(vm) { events(vm, onBack = navigator::back, onSwitchProfile = navigator::toProfiles) }
            // Live TV stage 5: the recordings of the profile the sheet asks to delete (`14` LS-21, DR-04);
            // a server before 1.52.0 answers 404 and nothing is said.
            val asked = state.editor?.takeIf { it.confirmDelete }?.id
            val usage by produceState<ProfileLiveUsage?>(null, asked) {
                value = null
                val server = graph.session.server
                if (asked != null && server != null) value = (liveRecordings(graph).profileUsage(server, asked) as? ApiResult.Ok)?.value
            }
            ProfileSettingsScreen(state, snackbar, events, deleteUsage = usage)
        }
    }

    /**
     * The profile in use was saved: its name and colour in the session, its libraries in the media
     * choice. When what it may see changed (rating, libraries, language), a new epoch: every page
     * reads again (code review m-2); the notice outlives it.
     */
    private suspend fun activeChanged(graph: AppGraph, before: Profile?, saved: Profile, partly: Boolean) {
        val now = (graph.session.state.value as? SessionState.Ready)?.profile ?: return
        val content = contentChanged(before, saved)
        // A PIN that did not take must not read as «Gespeichert» (code review m-2 of part a).
        if (content) graph.notices.show(if (partly) R.string.app_profiles_manage_partly else R.string.app_profiles_manage_saved)
        graph.session.profileUpdated(ActiveProfile(saved.id, saved.name, saved.isPrimary, saved.accent?.value, saved.image ?: now.image), contentChanged = content)
        if (!content) graph.librariesSource.reload()
    }
}

/** The events of the page, bound to its ViewModel and the navigation. */
internal fun events(vm: ProfileSettingsViewModel, onBack: () -> Unit, onSwitchProfile: () -> Unit) = object : ProfileSettingsEvents {
    override fun onBack() = onBack()
    override fun onRetry() = vm.retry()
    override fun onSwitchProfile() = onSwitchProfile()
    override fun onAdvice() = vm.onAdvice()
    override fun onAdd() = vm.onAdd()
    override fun onEdit(profile: Profile) = vm.onEdit(profile)
    override fun onDismiss() = vm.onDismiss()
    override fun onName(name: String) = vm.onName(name)
    override fun onAccent(accent: Accent) = vm.onAccent(accent)
    override fun onRating(age: Int) = vm.onRating(age)
    override fun onToggleLanguages() = vm.onToggleLanguages()
    override fun onLanguage(language: Language) = vm.onLanguage(language)
    override fun onAllLibraries(all: Boolean) = vm.onAllLibraries(all)
    override fun onLibrary(id: Long, on: Boolean) = vm.onLibrary(id, on)
    override fun onWatchLimit(text: String) = vm.onWatchLimit(text)
    override fun onCanRequest(on: Boolean) = vm.onCanRequest(on)
    override fun onPinForm(kind: PinKind?) = vm.onPinForm(kind)
    override fun onPinFirst(digits: String) = vm.onPinFirst(digits)
    override fun onPinSecond(digits: String) = vm.onPinSecond(digits)
    override fun onPinApply() {
        vm.onPinApply()
    }
    override fun onPinRemove(kind: PinKind) = vm.onPinRemove(kind)
    override fun onDeleteAsk(ask: Boolean) = vm.onDeleteAsk(ask)
    override fun onDelete() = vm.onDelete()
    override fun onSave() = vm.onSave()
}
