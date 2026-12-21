package com.slouchcat.app.tv.livetv

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.focusGroup
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.paneTitle
import androidx.compose.ui.semantics.semantics
import androidx.tv.material3.Text
import com.slouchcat.app.tv.ui.TvButton
import com.slouchcat.app.tv.ui.TvButtonKind
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.app.tv.ui.TvIcon
import com.slouchcat.app.tv.ui.TvMenuItem
import com.slouchcat.app.tv.ui.TvType
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.browse.recordings.rowMark
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.player.LiveNowNext
import com.slouchcat.core.player.LiveTvZapping
import com.slouchcat.core.strings.R
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/** Test tags of the channel list. */
object LiveTvListKeys {
    const val PANEL = "livetv-list"
    const val GROUPS = "livetv-groups"

    const val AUDIO = "livetv-list-audio"

    /** «Aufnehmen» in the head of the list over the picture (concept 32, E-M20). */
    const val RECORD = "livetv-list-record"

    fun row(channelId: Long) = "livetv-row-$channelId"

    fun star(channelId: Long) = "livetv-star-$channelId"

    fun group(choice: LiveTvGroup) = "livetv-group-" + when (choice) {
        LiveTvGroup.All -> "*"
        LiveTvGroup.Favorites -> "+"
        is LiveTvGroup.Named -> choice.id.toString()
    }
}

/**
 * «Senderliste» over the picture (concept 31, 11.5; packages 3, 6 and 8): the group choice in a row
 * («Favoriten» while the profile has one, «Alle», the groups of the server), below it the channels of the chosen group with number, logo,
 * name, the programme now with its progress and the one next, and «Hier nicht abspielbar» where the
 * server says so (B.14). No preview while browsing: every preview
 * would be a reception. The chosen group is the ring of up and down in full screen. Keys: Up and
 * Down move by line, Channel +/− by page, Left goes to the group choice, Right and Info open the programme guide at
 * the line, Guide as well, OK watches the channel, OK held sets or takes away the star of the line
 * (a screen reader names it as an action), digits jump to the number, Back closes the list. The
 * star shows at the end of the line. When the stream carries more than one sound track, «Tonspur»
 * above the groups opens their menu ([onAudio]); with recordings «Aufnehmen» beside it acts for the
 * channel that plays ([recordings], concept 32 E-M20). The focus stays inside.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun ChannelListPanel(
    ui: LiveTvUi,
    clock: LiveTvClock,
    logo: (LiveChannel) -> Any?,
    events: LiveTvEvents,
    onGuide: (channelId: Long?) -> Unit,
    onAudio: () -> Unit,
    onClose: () -> Unit,
    recordings: PictureRecordings? = null,
) {
    val c = SlouchcatTheme.colors
    if (ui.list !is ChannelList.Ready) return
    val shown = ui.shown
    val title = stringResource(R.string.liveTv_channelList)
    val separator = stringResource(R.string.format_separator)
    val notPlayable = stringResource(R.string.liveTv_notPlayableHere)
    val list = rememberLazyListState()
    val rows = remember { mutableMapOf<Long, FocusRequester>() }
    val chosen = remember { FocusRequester() }
    val scope = rememberCoroutineScope()
    var inRows by remember { mutableStateOf(false) }
    var focused by remember { mutableIntStateOf(0) }
    var typed by remember { mutableStateOf("") }
    BackHandler(onBack = onClose)

    fun focusRow(index: Int) {
        if (shown.isEmpty()) return
        val target = index.coerceIn(0, shown.lastIndex)
        scope.launch {
            list.scrollToItem(target)
            withFrameNanos { }
            rows[shown[target].id]?.let { runCatching { it.requestFocus() } }
        }
    }

    Box(Modifier.fillMaxSize()) {
        Column(
            Modifier
                .align(Alignment.CenterStart)
                .width(TvDimens.Menu.Width + TvDimens.safeX)
                .fillMaxHeight()
                .background(c.elev)
                .border(BorderStroke(TvDimens.borderThin, c.line))
                .testTag(LiveTvListKeys.PANEL)
                .semantics { paneTitle = title }
                .focusProperties { onExit = { cancelFocusChange() } }
                .focusGroup()
                .onKeyEvent { event ->
                    if (event.type != KeyEventType.KeyDown) return@onKeyEvent false
                    val digit = DIGITS[event.key]
                    when {
                        event.key == Key.Guide -> {
                            if (event.nativeKeyEvent.repeatCount == 0) onGuide(shown.getOrNull(focused)?.id ?: ui.channel?.id)
                            true
                        }
                        digit != null -> {
                            // Jump to the number: the channel with the smallest number at or after it
                            // (a group of the server keeps its own order, not the numbers).
                            typed = (typed + digit).takeLast(LiveTvZapping.MAX_DIGITS)
                            val number = typed.toInt()
                            focusRow(shown.indices.filter { shown[it].number >= number }.minByOrNull { shown[it].number } ?: shown.lastIndex)
                            true
                        }
                        !inRows -> false
                        event.key == Key.DirectionLeft -> {
                            runCatching { chosen.requestFocus() }
                            true
                        }
                        // Right and Info: the programme guide at this channel (11.5).
                        event.key == Key.DirectionRight || event.key == Key.Info -> {
                            onGuide(shown.getOrNull(focused)?.id)
                            true
                        }
                        event.key == Key.ChannelUp -> {
                            focusRow(focused - PAGE)
                            true
                        }
                        event.key == Key.ChannelDown -> {
                            focusRow(focused + PAGE)
                            true
                        }
                        else -> false
                    }
                }
                .padding(start = TvDimens.safeX, end = TvDimens.Menu.PadStart, top = TvDimens.safeY, bottom = TvDimens.safeY),
            verticalArrangement = Arrangement.spacedBy(TvDimens.Menu.TitleGap),
        ) {
            Text(title, style = TvType.h2, modifier = Modifier.semantics { heading() })
            // The buttons of the head in a row of their own below the title, as in the mockup: the
            // sentence of «Aufnehmen» names the channel and does not fit beside it (W-5 of the
            // design review of 7c); two that do not fit side by side stand one below the other.
            val playing = ui.channel
            val record = playing?.let { recordings?.action?.invoke(it) }
            if (ui.audio.size > 1 || recordings != null && playing != null && record != null) FlowRow(
                horizontalArrangement = Arrangement.spacedBy(TvDimens.s),
                verticalArrangement = Arrangement.spacedBy(TvDimens.s),
            ) {
                if (ui.audio.size > 1) {
                    TvButton(
                        stringResource(R.string.liveTv_audioTrack),
                        onClick = onAudio,
                        icon = SlouchcatIcon.Audio.vector,
                        kind = TvButtonKind.Ghost,
                        small = true,
                        modifier = Modifier.testTag(LiveTvListKeys.AUDIO),
                    )
                }
                if (recordings != null && playing != null && record != null) {
                    // It names the channel that plays: the list shows others.
                    TvButton(
                        recordings.label(playing),
                        onClick = record,
                        // The sign as on the line (H-6 of the review of C4 to C6).
                        icon = recordIcon(rowMark(playing.now)),
                        kind = TvButtonKind.Ghost,
                        small = true,
                        modifier = Modifier.testTag(LiveTvListKeys.RECORD),
                    )
                }
            }
            Row(
                Modifier.horizontalScroll(rememberScrollState()).testTag(LiveTvListKeys.GROUPS),
                horizontalArrangement = Arrangement.spacedBy(TvDimens.s),
            ) {
                for (group in ui.groups) {
                    val selected = group == ui.group
                    TvButton(
                        when (group) {
                            LiveTvGroup.All -> stringResource(R.string.liveTv_all)
                            LiveTvGroup.Favorites -> stringResource(R.string.liveTv_favorites)
                            is LiveTvGroup.Named -> group.name
                        },
                        onClick = { events.onGroup(group) },
                        small = true,
                        kind = if (selected) TvButtonKind.Primary else TvButtonKind.Standard,
                        modifier = Modifier.testTag(LiveTvListKeys.group(group)).then(if (selected) Modifier.focusRequester(chosen) else Modifier),
                    )
                }
            }
            if (shown.isEmpty()) {
                Text(stringResource(if (ui.group == LiveTvGroup.Favorites) R.string.liveTv_noFavorites else R.string.liveTv_emptyGroup), style = TvType.body, color = c.tx2)
            }
            LazyColumn(
                Modifier.onFocusChanged { inRows = it.hasFocus },
                state = list,
                verticalArrangement = Arrangement.spacedBy(TvDimens.Menu.ListGap),
            ) {
                itemsIndexed(shown, key = { _, channel -> channel.id }) { index, channel ->
                    val number = stringResource(R.string.liveTv_number, channel.number)
                    val star = stringResource(if (channel.favorite) R.string.liveTv_removeFavorite else R.string.liveTv_addFavorite)
                    val requester = remember(channel.id) { rows.getOrPut(channel.id) { FocusRequester() } }
                    TvMenuItem(
                        channel.name,
                        onClick = {
                            events.onPlay(channel.id)
                            onClose()
                        },
                        subtitle = if (channel.unplayable != null) number + separator + notPlayable else number,
                        chevron = false,
                        selected = channel.id == ui.live.channelId,
                        leading = { LiveLogo(logo(channel), TvDimens.Menu.IconBox) },
                        below = { focused ->
                            NowAndNext(LiveNowNext.of(channel, clock.now), clock, TvDimens.Card.Wide, noGuide = false, tint = if (focused) c.bg else null)
                        },
                        trailing = { focused ->
                            if (channel.favorite) {
                                Box(Modifier.testTag(LiveTvListKeys.star(channel.id))) { TvIcon(SlouchcatIcon.Star, TvDimens.Menu.Icon, tint = if (focused) c.bg else c.accent) }
                            }
                        },
                        onLongClick = { events.onFavorite(channel.id) },
                        modifier = Modifier
                            .semantics {
                                customActions = listOf(CustomAccessibilityAction(star) { events.onFavorite(channel.id); true })
                            }
                            .testTag(LiveTvListKeys.row(channel.id))
                            .focusRequester(requester)
                            .onFocusChanged { if (it.isFocused) focused = index },
                    )
                }
            }
        }
    }
    // The list opens at the channel shown, the group choice when the group is empty.
    LaunchedEffect(Unit) {
        val index = shown.indexOfFirst { it.id == ui.channel?.id }
        if (shown.isEmpty()) {
            withFrameNanos { }
            runCatching { chosen.requestFocus() }
        } else {
            focusRow(index.coerceAtLeast(0))
        }
    }
    // A number typed in the list counts on for this long.
    LaunchedEffect(typed) {
        if (typed.isEmpty()) return@LaunchedEffect
        delay(LiveTvZapping.DIGIT_WAIT_MS)
        typed = ""
    }
}

/** Channel +/− in the list: this many lines. */
private const val PAGE = 8
