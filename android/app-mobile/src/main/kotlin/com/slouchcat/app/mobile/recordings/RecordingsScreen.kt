package com.slouchcat.app.mobile.recordings

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.dp
import com.slouchcat.app.mobile.common.LoadableContent
import com.slouchcat.app.mobile.livetv.LiveTvBarFrame
import com.slouchcat.app.mobile.livetv.LiveTvTarget
import com.slouchcat.app.mobile.media.CountTab
import com.slouchcat.app.mobile.media.CountTabs
import com.slouchcat.app.mobile.media.MediaEmpty
import com.slouchcat.app.mobile.media.PagingFooter
import com.slouchcat.core.api.generated.models.LiveRecording
import com.slouchcat.core.browse.recordings.RecordingsTab
import com.slouchcat.core.browse.recordings.RecordingsUiState
import com.slouchcat.core.design.BarNavigation
import com.slouchcat.core.design.SlouchcatChip
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatIconButton
import com.slouchcat.core.design.SlouchcatTextField
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatType
import com.slouchcat.core.design.TopBar
import com.slouchcat.core.design.gutter
import com.slouchcat.core.design.isWideLayout
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.MoreState
import com.slouchcat.core.media.Paged
import com.slouchcat.core.media.ServerImages
import com.slouchcat.core.media.data.RecordingFilter
import com.slouchcat.core.strings.R

/** What the page «Aufnahmen» asks of its feature besides the changes of [RecordingEvents]. */
internal interface RecordingsPageEvents {
    fun onBack()
    fun onRetry()
    fun onTab(tab: RecordingsTab)
    fun onFilter(filter: RecordingFilter)
    fun onText(text: String)
    fun onSubmit()
    fun onMore(tab: RecordingsTab)

    /** A target of the bar of «Fernsehen» (the targets do not stack). */
    fun onTarget(target: LiveTvTarget)
}

/** Test tags of the page «Aufnahmen». */
internal object RecordingsPageKeys {
    const val LIST = "recordings-page-list"
    const val SEARCH = "recordings-page-search"
    const val SEARCH_CLEAR = "recordings-page-search-clear"

    fun tab(tab: RecordingsTab) = "recordings-tab-${tab.name.lowercase()}"

    fun filter(filter: RecordingFilter) = "recordings-filter-${filter.name.lowercase()}"
}

/** The word of a filter of «Fertig» (E-M3). */
private fun filterWord(filter: RecordingFilter): Int = when (filter) {
    RecordingFilter.All -> R.string.liveTv_recordings_page_media_all
    RecordingFilter.Movies -> R.string.liveTv_recordings_page_media_movie
    RecordingFilter.Shows -> R.string.liveTv_recordings_page_media_show
    RecordingFilter.Programmes -> R.string.liveTv_recordings_page_media_programme
}

private fun tabWord(tab: RecordingsTab): Int = when (tab) {
    RecordingsTab.Library -> R.string.liveTv_recordings_tabs_library
    RecordingsTab.Running -> R.string.liveTv_recordings_tabs_running
    RecordingsTab.Upcoming -> R.string.liveTv_recordings_tabs_upcoming
    RecordingsTab.Rules -> R.string.liveTv_recordings_tabs_rules
}

/**
 * The page «Aufnahmen» on the phone (concept 32, 14.4 and 14.8; mockup `#handy/aufnahmen`): the
 * title with «Programmführer», the storage of the account, the tabs «Fertig», «Läuft gerade»,
 * «Geplant» and «Serienregeln» with the numbers of the server; «Fertig» with the filter and the
 * search (at least two characters, else the hint), the recordings as cards (the fallback card
 * without a poster); running ones as cards, planned ones as lines with «…», the rules with
 * «Serienregel löschen». Every change only where the server says `canEdit`, each after a question.
 * Paged; loading, empty and failed in place. The bar of «Fernsehen» with «Aufnahmen» chosen.
 */
@Composable
internal fun RecordingsScreen(state: RecordingsUiState, images: ServerImages?, page: RecordingsPageEvents, events: RecordingEvents, onSheet: (RecordingSheet) -> Unit) {
    val c = SlouchcatTheme.colors
    // Without recordings (no folder, no TV right: 404) no bar with targets the profile may not reach (H-14).
    val reachable = state.storage != Loadable.Failed(LoadError.NotFound)
    LiveTvBarFrame(LiveTvTarget.Recordings, recordings = true, onSelect = page::onTarget, Modifier.background(c.bg), bar = reachable) {
        Column(Modifier.fillMaxSize().windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.Horizontal))) {
            TopBar(stringResource(R.string.liveTv_recordings_title), navigation = BarNavigation.Back, navigationLabel = stringResource(R.string.common_back), onNavigation = page::onBack) {
                if (reachable) SlouchcatIconButton(SlouchcatIcon.Grid, stringResource(R.string.liveTv_guide), onClick = { page.onTarget(LiveTvTarget.Programme) })
            }
            val storage = state.storage
            if (storage !is Loadable.Ready) {
                LoadableContent(storage, page::onRetry, Modifier.padding(horizontal = gutter(), vertical = 16.dp)) {}
                return@Column
            }
            // «Fertig»: cards two in a row, four from the wide layout on.
            val columns = if (isWideLayout()) WIDE_COLUMNS else PHONE_COLUMNS
            LazyColumn(Modifier.weight(1f).testTag(RecordingsPageKeys.LIST), contentPadding = PaddingValues(bottom = 24.dp)) {
                item(key = "head") {
                    Column(Modifier.padding(horizontal = gutter()), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                        Text(stringResource(R.string.liveTv_recordings_overview), style = SlouchcatType.body, color = c.tx2)
                        RecordingStorage(storage.value)
                    }
                }
                item(key = "tabs") {
                    CountTabs(
                        RecordingsTab.entries.map { tab -> CountTab(tab, stringResource(tabWord(tab)), state.count(tab), tag = RecordingsPageKeys.tab(tab)) },
                        selected = state.tab,
                        onSelect = page::onTab,
                        modifier = Modifier.padding(top = 12.dp),
                    )
                }
                when (state.tab) {
                    RecordingsTab.Library -> library(state, images, page, events, onSheet, columns)
                    RecordingsTab.Running -> paged(state.running, RecordingsTab.Running, page, R.string.liveTv_recordings_empty_running_title, null) { recording ->
                        RunningCard(recording, events, onStop = { onSheet(RecordingSheet.Stop(recording)) }, Modifier.padding(horizontal = gutter(), vertical = 5.dp))
                    }
                    RecordingsTab.Upcoming -> paged(state.upcoming.ordered(), RecordingsTab.Upcoming, page, R.string.liveTv_recordings_empty_upcoming_title, null) { recording ->
                        PlannedRow(recording, images, onMenu = { onSheet(RecordingSheet.Planned(recording)) }, Modifier.padding(horizontal = gutter(), vertical = 4.dp))
                    }
                    RecordingsTab.Rules -> item(key = "rules") {
                        LoadableContent(state.rules, page::onRetry, Modifier.padding(horizontal = gutter(), vertical = 8.dp), empty = { Empty(R.string.liveTv_recordings_empty_rules_title, R.string.liveTv_recordings_empty_rules_body) }) { rules ->
                            if (rules.isEmpty()) {
                                Empty(R.string.liveTv_recordings_empty_rules_title, R.string.liveTv_recordings_empty_rules_body)
                            } else {
                                Column(Modifier.padding(top = 8.dp)) {
                                    rules.forEach { rule -> RuleRow(rule, images, events, onDelete = { onSheet(RecordingSheet.DeleteRule(rule)) }, Modifier.padding(horizontal = gutter(), vertical = 4.dp)) }
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun Empty(title: Int, body: Int?) {
    MediaEmpty(stringResource(title), Modifier.padding(horizontal = gutter(), vertical = 8.dp), body = body?.let { stringResource(it) }, icon = SlouchcatIcon.Record)
}

/** «Fertig» (E-M3): the filter, the search, the cards [columns] in a row, paged. */
private fun LazyListScope.library(state: RecordingsUiState, images: ServerImages?, page: RecordingsPageEvents, events: RecordingEvents, onSheet: (RecordingSheet) -> Unit, columns: Int) {
    item(key = "filters") {
        val label = stringResource(R.string.liveTv_recordings_page_filters)
        LazyRow(
            Modifier.semantics { contentDescription = label },
            contentPadding = PaddingValues(horizontal = gutter(), vertical = 8.dp),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            items(RecordingFilter.entries, key = { it.name }) { filter ->
                SlouchcatChip(stringResource(filterWord(filter)), selected = state.filter == filter, onClick = { page.onFilter(filter) }, modifier = Modifier.testTag(RecordingsPageKeys.filter(filter)))
            }
        }
    }
    item(key = "search") {
        SlouchcatTextField(
            value = state.text,
            onValueChange = page::onText,
            label = stringResource(R.string.liveTv_recordings_page_search),
            modifier = Modifier.padding(horizontal = gutter(), vertical = 4.dp).testTag(RecordingsPageKeys.SEARCH),
            error = if (state.tooShort) stringResource(R.string.liveTv_recordings_page_searchHint) else null,
            keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
            keyboardActions = KeyboardActions(onSearch = { page.onSubmit() }),
            trailing = {
                Row {
                    // «Löschen» like the other search fields of the app (H9 of the design review of 7b); an empty text shows all again.
                    if (state.text.isNotEmpty()) {
                        SlouchcatIconButton(SlouchcatIcon.Close, stringResource(R.string.app_search_clear), onClick = { page.onText("") }, tint = SlouchcatTheme.colors.tx2, modifier = Modifier.testTag(RecordingsPageKeys.SEARCH_CLEAR))
                    }
                    SlouchcatIconButton(SlouchcatIcon.Search, stringResource(R.string.liveTv_recordings_page_search), onClick = page::onSubmit)
                }
            },
        )
    }
    val filtered = state.query != null || state.filter != RecordingFilter.All
    val empty = if (filtered) R.string.liveTv_recordings_emptyFilter else R.string.liveTv_recordings_empty_library_title
    val emptyBody = if (filtered) null else R.string.liveTv_recordings_empty_library_body
    paged(state.library, RecordingsTab.Library, page, empty, emptyBody, columns = columns) { recording ->
        val open = events.open
        RecordingCard(
            recording,
            images,
            onClick = when {
                open != null -> ({ open(recording) })
                hasActions(recording, events) -> ({ onSheet(RecordingSheet.Actions(recording)) })
                else -> null
            },
        )
    }
}

/**
 * A paged tab: loading, failed, empty with its sentence, or the entries ([columns] above 0: cards
 * in rows of that many), then the foot that loads the next page when it comes into view.
 */
private fun LazyListScope.paged(
    paged: Paged<LiveRecording>,
    tab: RecordingsTab,
    page: RecordingsPageEvents,
    empty: Int,
    emptyBody: Int?,
    columns: Int = 0,
    entry: @Composable (LiveRecording) -> Unit,
) {
    val list = (paged.items as? Loadable.Ready)?.value
    if (list == null || list.isEmpty()) {
        item(key = "state-$tab") {
            LoadableContent(paged.items, page::onRetry, Modifier.padding(horizontal = gutter(), vertical = 8.dp), empty = { Empty(empty, emptyBody) }) { Empty(empty, emptyBody) }
        }
        return
    }
    if (columns > 0) {
        // One lazy entry per row of the grid (H-l of the review of 7b), keyed by its first card.
        items(list.chunked(columns), key = { row -> "grid-${tab.name}-${row.first().id}" }) { row ->
            Row(Modifier.fillMaxWidth().padding(horizontal = gutter(), vertical = 7.dp), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                row.forEach { recording -> Column(Modifier.weight(1f)) { entry(recording) } }
                repeat(columns - row.size) { Spacer(Modifier.weight(1f)) }
            }
        }
    } else {
        items(list, key = { "${tab.name}-${it.id}" }) { entry(it) }
    }
    item(key = "foot-$tab") {
        LaunchedEffect(list.size, paged.more) {
            if (paged.hasMore && paged.more == MoreState.Idle) page.onMore(tab)
        }
        PagingFooter(paged.more, onRetry = { page.onMore(tab) }, Modifier.padding(horizontal = gutter()))
    }
}

/** The planned ones with the waiting ones first (7.1). */
private fun Paged<LiveRecording>.ordered(): Paged<LiveRecording> = (items as? Loadable.Ready)?.let { copy(items = Loadable.Ready(plannedOrder(it.value))) } ?: this

private const val PHONE_COLUMNS = 2
private const val WIDE_COLUMNS = 4
