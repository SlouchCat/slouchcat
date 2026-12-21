package com.slouchcat.app.tv.livetv

import androidx.compose.foundation.focusGroup
import androidx.compose.foundation.gestures.BringIntoViewSpec
import androidx.compose.foundation.gestures.LocalBringIntoViewSpec
import androidx.compose.foundation.gestures.scrollBy
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.focus.FocusDirection
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.layout.layout
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.offset
import com.slouchcat.app.tv.ui.TvButton
import com.slouchcat.app.tv.ui.TvButtonKind
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.player.LiveGuideAxis
import com.slouchcat.core.player.LiveGuideDays
import com.slouchcat.core.strings.R
import java.time.LocalDate
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.launch

/**
 * A row of chips above the grid, as the way of the focus sees it: [enter] puts the focus on the
 * chosen chip, wherever the row stands. `null` as [chosen]: there is nothing to choose, no way in.
 */
@Stable
internal class GuideBar(private val scope: CoroutineScope) {
    val list = LazyListState()
    val focus = FocusRequester()

    /** The number of the chosen chip in the row, and how wide the row fades out, in pixels. */
    var chosen by mutableIntStateOf(0)
    var fade: Float = 0f

    /** The focus is in the row: it moves the row itself. */
    var focused by mutableStateOf(false)

    /** The chip with the focus. */
    var held: String? = null

    fun enter() {
        scope.launch {
            // The chosen chip may have left the screen: only one that is there takes the focus.
            clear()
            repeat(ENTER_FRAMES) {
                if (runCatching { focus.requestFocus() }.getOrDefault(false)) return@launch
                withFrameNanos { }
            }
        }
    }

    /** Brings the chosen chip into view, clear of the fade at both edges. */
    suspend fun clear() {
        if (list.layoutInfo.visibleItemsInfo.none { it.index == chosen }) list.scrollToItem((chosen - 1).coerceAtLeast(0))
        val info = list.layoutInfo
        val item = info.visibleItemsInfo.firstOrNull { it.index == chosen } ?: return
        val by = clearOfFade((item.offset - info.viewportStartOffset).toFloat(), item.size.toFloat(), (info.viewportEndOffset - info.viewportStartOffset).toFloat(), fade)
        if (by != 0f) list.scrollBy(by)
    }

    private companion object {
        /** So many frames may pass until a chip that just came into view is placed. */
        const val ENTER_FRAMES = 10
    }
}

/** How far a row of [container] scrolls so that a chip of [size] at [offset] stands clear of the [fade] at its edges; its two ends stop it, and nothing fades there. */
internal fun clearOfFade(offset: Float, size: Float, container: Float, fade: Float): Float = when {
    offset < fade -> offset - fade
    offset + size > container - fade -> minOf(offset + size - container + fade, offset - fade)
    else -> 0f
}

@Composable
internal fun rememberGuideBar(): GuideBar {
    val scope = rememberCoroutineScope()
    return remember { GuideBar(scope) }
}

/**
 * The chips of [bar] named [name]: Left and Right go from chip to chip and end at the last one, Up
 * and Down leave the row ([onUp], [onDown]). It fades out where more follows, and a chip with the
 * focus or the choice never stands in the fade. [keys]: the tags of its chips; when the one with the
 * focus goes (a day after midnight, a group the server deleted), the chosen one takes the focus.
 */
@Composable
private fun GuideChips(bar: GuideBar, name: String, keys: List<String>, chosen: Int, tag: String, onUp: () -> Unit, onDown: () -> Unit, content: LazyListScope.() -> Unit) {
    val bg = SlouchcatTheme.colors.bg
    val state = bar.list
    val fade = with(LocalDensity.current) { TvDimens.xxl.toPx() }
    bar.chosen = chosen
    bar.fade = fade
    // The choice moved with the grid below: it stays in sight; with the focus in the row the focus leads.
    LaunchedEffect(chosen, bar.focused) { if (!bar.focused) bar.clear() }
    // Seen while the chips are built: once the row is laid out, the chip and its focus are gone.
    val gone = remember(keys) { bar.held?.let { it !in keys } == true }
    LaunchedEffect(keys) {
        if (!gone) return@LaunchedEffect
        withFrameNanos { }
        bar.enter()
    }
    val spec = remember(fade) {
        object : BringIntoViewSpec {
            override fun calculateScrollDistance(offset: Float, size: Float, containerSize: Float): Float = clearOfFade(offset, size, containerSize, fade)
        }
    }
    CompositionLocalProvider(LocalBringIntoViewSpec provides spec) {
        LazyRow(
            Modifier
                .fillMaxWidth()
                // Room for a chip that grows in focus at either end, outside of the column: the first one stands in line with the rest of the page.
                .layout { measurable, constraints ->
                    val room = TvDimens.xs.roundToPx()
                    val placeable = measurable.measure(constraints.offset(horizontal = room * 2))
                    layout(placeable.width - room * 2, placeable.height) { placeable.place(-room, 0) }
                }
                .testTag(tag)
                .semantics { contentDescription = name }
                .onFocusChanged { bar.focused = it.hasFocus }
                .onPreviewKeyEvent { event ->
                    if (event.key != Key.DirectionUp && event.key != Key.DirectionDown) return@onPreviewKeyEvent false
                    // A key held down leaves the row once: it does not run on through the next one.
                    if (event.type == KeyEventType.KeyDown && event.nativeKeyEvent.repeatCount == 0) if (event.key == Key.DirectionUp) onUp() else onDown()
                    true
                }
                // Past the first and the last chip lie the rail and the picture: no place for the focus of the guide.
                .focusProperties { onExit = { if (requestedFocusDirection != FocusDirection.Enter) cancelFocusChange() } }
                .focusGroup()
                .drawWithContent {
                    drawContent()
                    if (state.canScrollBackward) drawRect(Brush.horizontalGradient(listOf(bg, bg.copy(alpha = 0f)), 0f, fade), size = Size(fade, size.height))
                    if (state.canScrollForward) drawRect(Brush.horizontalGradient(listOf(bg.copy(alpha = 0f), bg), size.width - fade, size.width), Offset(size.width - fade, 0f), Size(fade, size.height))
                },
            state = state,
            contentPadding = PaddingValues(horizontal = TvDimens.xs),
            horizontalArrangement = Arrangement.spacedBy(TvDimens.s),
            content = content,
        )
    }
}

/** What the row [bar] knows of its chip [tag] at [index]: whether it has the focus, and the way in at the chosen one. */
private fun Modifier.chipOf(bar: GuideBar, index: Int, tag: String): Modifier =
    testTag(tag)
        .onFocusChanged { if (it.hasFocus) bar.held = tag else if (bar.held == tag) bar.held = null }
        .then(if (index == bar.chosen) Modifier.focusRequester(bar.focus) else Modifier)

/** A chip of a row as in the channel list: the chosen one in the accent, light with the focus. */
@Composable
private fun GuideChip(text: String, selected: Boolean, bar: GuideBar, index: Int, tag: String, onClick: () -> Unit) = TvButton(
    text,
    onClick = onClick,
    small = true,
    kind = if (selected) TvButtonKind.Primary else TvButtonKind.Standard,
    modifier = Modifier.chipOf(bar, index, tag).semantics { this.selected = selected },
)

/** The groups of the channel list (E-M23). The page leaves the row out while there is only one. */
@Composable
internal fun GuideGroups(bar: GuideBar, groups: List<LiveTvGroup>, group: LiveTvGroup, onGroup: (LiveTvGroup) -> Unit, onUp: () -> Unit, onDown: () -> Unit) {
    val keys = remember(groups) { groups.map(LiveTvGuideKeys::group) }
    GuideChips(bar, stringResource(R.string.liveTv_groups), keys, groups.indexOf(group).coerceAtLeast(0), LiveTvGuideKeys.GROUPS, onUp, onDown) {
        itemsIndexed(groups, key = { index, _ -> keys[index] }) { index, entry ->
            GuideChip(groupName(entry), selected = entry == group, bar, index, keys[index]) { onGroup(entry) }
        }
    }
}

/**
 * «Jetzt», then the days the data reach (E-M25): a day leads to the same time of day, the one at the
 * left edge of the grid is marked. «Jetzt» is an action and never marked: a frame with a clock.
 */
@Composable
internal fun GuideDays(bar: GuideBar, ui: LiveTvGuideUi, onDay: (LocalDate?) -> Unit, onUp: () -> Unit, onDown: () -> Unit) {
    val days = ui.days
    val keys = remember(days) { listOf(LiveTvGuideKeys.DAY_NOW) + days.map(LiveTvGuideKeys::day) }
    GuideChips(bar, stringResource(R.string.liveTv_recordings_planned_day), keys, days.indexOf(ui.day) + 1, LiveTvGuideKeys.DAYS, onUp, onDown) {
        item(key = LiveTvGuideKeys.DAY_NOW) {
            TvButton(
                stringResource(R.string.liveTv_guideNow),
                onClick = { onDay(null) },
                icon = SlouchcatIcon.Clock.vector,
                small = true,
                kind = TvButtonKind.Ghost,
                modifier = Modifier.chipOf(bar, 0, LiveTvGuideKeys.DAY_NOW),
            )
        }
        itemsIndexed(days, key = { _, day -> day.toString() }) { index, day ->
            GuideChip(dayName(day, ui), selected = day == ui.day, bar, index + 1, LiveTvGuideKeys.day(day)) { onDay(day) }
        }
    }
}

/** «Heute», «Morgen», then «Mi 23.12.». */
@Composable
internal fun dayName(day: LocalDate, ui: LiveTvGuideUi): String {
    val today = LiveGuideAxis.dayOf(ui.axis.from, ui.zone)
    return when (day) {
        today -> stringResource(R.string.liveTv_recordings_today)
        today.plusDays(1) -> stringResource(R.string.liveTv_recordings_tomorrow)
        else -> LiveGuideDays.weekdayAndDate(day, LocalConfiguration.current.locales[0])
    }
}
