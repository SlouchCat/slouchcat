package com.slouchcat.app.tv.livetv

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.focusGroup
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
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
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.paneTitle
import androidx.compose.ui.semantics.semantics
import androidx.tv.material3.Text
import com.slouchcat.app.tv.ui.TvButton
import com.slouchcat.app.tv.ui.TvButtonKind
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.app.tv.ui.TvMenuItem
import com.slouchcat.app.tv.ui.TvType
import com.slouchcat.core.api.generated.models.LiveChannel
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

    fun row(channelId: Long) = "livetv-row-$channelId"

    fun group(name: String?) = "livetv-group-${name ?: "*"}"
}

/**
 * «Senderliste» over the picture (concept 31, 11.5; packages 3 and 6): the group choice in a row
 * («Alle», the groups of the server), below it the channels of the chosen group with number, logo,
 * name, the programme now with its progress and the one next, and «Hier nicht abspielbar» where the
 * server says so (B.14). No preview while browsing: every preview
 * would be a reception. The chosen group is the ring of up and down in full screen. Keys: Up and
 * Down move by line, Channel +/− by page, Left goes to the group choice, Right and Info open the programme guide at
 * the line, Guide as well, OK watches the channel, digits jump to the number, Back closes the list. The focus stays inside.
 */
@Composable
fun ChannelListPanel(ui: LiveTvUi, clock: LiveTvClock, logo: (LiveChannel) -> Any?, events: LiveTvEvents, onGuide: (channelId: Long?) -> Unit, onClose: () -> Unit) {
    val c = SlouchcatTheme.colors
    val ready = ui.list as? ChannelList.Ready ?: return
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
                            onGuide(shown.getOrNull(focused)?.id ?: ui.channel?.id)
                            true
                        }
                        digit != null -> {
                            // Jump to the number: the first channel at or after it.
                            typed = (typed + digit).takeLast(LiveTvZapping.MAX_DIGITS)
                            val number = typed.toInt()
                            focusRow(shown.indexOfFirst { it.number >= number }.takeIf { it >= 0 } ?: shown.lastIndex)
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
            Row(
                Modifier.horizontalScroll(rememberScrollState()).testTag(LiveTvListKeys.GROUPS),
                horizontalArrangement = Arrangement.spacedBy(TvDimens.s),
            ) {
                for (group in listOf<String?>(null) + ready.groups) {
                    val selected = group == ui.group
                    TvButton(
                        group ?: stringResource(R.string.liveTv_all),
                        onClick = { events.onGroup(group) },
                        small = true,
                        kind = if (selected) TvButtonKind.Primary else TvButtonKind.Standard,
                        modifier = Modifier.testTag(LiveTvListKeys.group(group)).then(if (selected) Modifier.focusRequester(chosen) else Modifier),
                    )
                }
            }
            if (shown.isEmpty()) Text(stringResource(R.string.liveTv_emptyGroup), style = TvType.body, color = c.tx2)
            LazyColumn(
                Modifier.onFocusChanged { inRows = it.hasFocus },
                state = list,
                verticalArrangement = Arrangement.spacedBy(TvDimens.Menu.ListGap),
            ) {
                itemsIndexed(shown, key = { _, channel -> channel.id }) { index, channel ->
                    val number = stringResource(R.string.liveTv_number, channel.number)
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
                        modifier = Modifier
                            .testTag(LiveTvListKeys.row(channel.id))
                            .focusRequester(rows.getOrPut(channel.id) { FocusRequester() })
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
