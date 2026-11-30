package com.slouchcat.app.mobile.search

import android.content.Context
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.test.core.app.ApplicationProvider
import com.slouchcat.app.mobile.testing.assertEveryControlLabelledAndTappableWhenScrolled
import com.slouchcat.app.mobile.testing.reveal
import com.slouchcat.core.browse.search.SearchHits
import com.slouchcat.core.browse.search.SearchUiState
import com.slouchcat.core.browse.testing.SERVER_IMAGES
import com.slouchcat.core.browse.testing.itemRef
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.MediaItem
import com.slouchcat.core.strings.R
import androidx.compose.ui.test.performClick
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

private fun text(id: Int, vararg args: Any): String = ApplicationProvider.getApplicationContext<Context>().getString(id, *args)

/**
 * LS-24 (concept 28 stage 2, rule 8): the search of the app shows no programmes, only «Im
 * TV-Programm suchen: «…»» for the query on a server with the guide; it opens the programme search.
 * Without the guide (or the right) there is no link.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LiveGuideLinkTest {
    @get:Rule
    val compose = createComposeRule()

    private val events = mutableListOf<String>()
    private val hits = SearchHits(items = listOf(MediaItem.from(itemRef(1, "Tatort im Test"), SERVER_IMAGES)), total = 1, people = emptyList(), collections = emptyList(), query = "tatort")

    private fun show(state: SearchUiState, guide: Boolean) = compose.setContent {
        SlouchcatTheme {
            SearchScreen(
                state = state,
                images = SERVER_IMAGES,
                libraries = emptyList(),
                onText = {}, onClear = {}, onSubmit = {}, onGenre = {}, onClearGenre = {}, onRetry = {}, onRetryGenres = {}, onMore = {},
                onItem = { null }, onPerson = { null }, onCollection = { null }, onLibrary = { null },
                liveGuide = if (guide) ({ query -> events += "guide:$query" }) else null,
            )
        }
    }

    private fun link(state: SearchUiState) {
        show(state, guide = true)
        compose.assertEveryControlLabelledAndTappableWhenScrolled()
        compose.reveal(compose.onNodeWithTag(SEARCH_LIVE_GUIDE)).assertExists()
        compose.reveal(compose.onNode(hasText(text(R.string.live_search_inGuide, "tatort")) and hasClickAction())).performClick()
        assertEquals(listOf("guide:tatort"), events)
    }

    @Test @Config(qualifiers = "w412dp-h915dp")
    fun withHitsPhone() = link(SearchUiState(text = "tatort", hits = Loadable.Ready(hits)))

    @Test @Config(qualifiers = "w1280dp-h800dp-land")
    fun withHitsTablet() = link(SearchUiState(text = "tatort", hits = Loadable.Ready(hits)))

    @Test @Config(qualifiers = "w412dp-h915dp", fontScale = 2f)
    fun nothingFoundPhoneLargeFont() = link(SearchUiState(text = "tatort", hits = Loadable.Empty))

    @Test @Config(qualifiers = "w412dp-h915dp")
    fun withoutTheGuideNoLink() {
        show(SearchUiState(text = "tatort", hits = Loadable.Ready(hits)), guide = false)
        assertTrue(compose.onAllNodes(hasText(text(R.string.live_search_inGuide, "tatort"))).fetchSemanticsNodes().isEmpty())
    }
}
