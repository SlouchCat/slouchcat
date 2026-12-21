package com.slouchcat.app.mobile.livetv

import com.slouchcat.core.browse.recordings.rowMark
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveRecordingMark
import kotlinx.coroutines.launch
import com.slouchcat.core.design.Badge
import com.slouchcat.core.design.BadgeTone
import com.slouchcat.core.design.SlouchcatChip
import com.slouchcat.core.design.SlouchcatDimens
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatIconButton
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatType
import com.slouchcat.core.design.gutter
import com.slouchcat.core.player.LiveNowNext
import com.slouchcat.core.strings.R

/** Test tags of the channel list. */
object LiveTvListKeys {
    const val LIST = "livetv-list"
    const val GROUPS = "livetv-groups"
    const val LAST_WATCHED = "livetv-last-watched"

    fun row(channelId: Long) = "livetv-row-$channelId"

    fun group(choice: LiveTvGroup) = "livetv-group-" + when (choice) {
        LiveTvGroup.Favorites -> "favorites"
        LiveTvGroup.All -> "*"
        is LiveTvGroup.Named -> choice.id.toString()
    }

    fun star(channelId: Long) = "livetv-star-$channelId"

    /** The lazy list of the channels (and, with recordings, the area below them). */
    const val ROWS = "livetv-rows"

    fun record(channelId: Long) = "livetv-record-$channelId"

    fun recording(channelId: Long) = "livetv-recording-$channelId"
}

/**
 * «Senderliste» (concept 31, 11.5; packages 3, 6 and 8): the group choice in a row of chips
 * («Favoriten» while the profile has a star, «Alle», the groups of the server; none when «Alle» is
 * all there is), below it the channels of the chosen group with the star,
 * number, logo, name, now and next, «Hier nicht abspielbar» where the server says so (B.14), the channel shown
 * marked. A tap on a line watches its channel ([onChosen]
 * follows: the panel over the picture closes). No preview while browsing: every preview would be a
 * reception. The chosen group is the ring of the swipes. Hochkant it stands below the picture, quer
 * in the panel over it ([LiveTvScreen]).
 */
@Composable
fun LiveTvChannelList(
    ui: LiveTvUi,
    events: LiveTvEvents,
    clock: LiveTvClock,
    logo: (LiveChannel) -> Any?,
    modifier: Modifier = Modifier,
    onChosen: () -> Unit = {},
    summary: (@Composable (toArea: () -> Unit) -> Unit)? = null,
    area: (LazyListScope.() -> Unit)? = null,
    rowAction: (@Composable (LiveChannel) -> Unit)? = null,
    marks: Boolean = rowAction != null,
) {
    val ready = ui.list as? ChannelList.Ready ?: return
    val shown = ui.shown
    val rows = rememberLazyListState()
    val scope = rememberCoroutineScope()
    Column(modifier.testTag(LiveTvListKeys.LIST)) {
        // E-M13: the short line above the list leads to the area below it.
        summary?.invoke { scope.launch { rows.animateScrollToItem(shown.size) } }
        val groups = ui.groups
        // «Alle» alone is no choice.
        if (groups.size > 1) {
            LazyRow(
                Modifier.testTag(LiveTvListKeys.GROUPS),
                contentPadding = PaddingValues(horizontal = gutter(), vertical = 8.dp),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                items(groups, key = { LiveTvListKeys.group(it) }) { group ->
                    SlouchcatChip(
                        groupName(group),
                        selected = group == ui.group,
                        onClick = { events.onGroup(group) },
                        modifier = Modifier.heightIn(min = SlouchcatDimens.touch).testTag(LiveTvListKeys.group(group)),
                    )
                }
            }
        }
        if (shown.isEmpty()) {
            Text(
                emptyGroupText(ui.group),
                style = SlouchcatType.body,
                color = SlouchcatTheme.colors.tx2,
                modifier = Modifier.padding(horizontal = gutter(), vertical = 16.dp),
            )
        }
        LazyColumn(Modifier.testTag(LiveTvListKeys.ROWS), state = rows, contentPadding = PaddingValues(bottom = 24.dp)) {
            items(shown, key = { it.id }) { channel ->
                ChannelRow(channel, current = channel.id == ui.shownChannel?.id, lastWatched = channel.id == ui.remembered, clock, logo, onStar = { events.onFavorite(channel.id) }, action = rowAction, marks = marks) {
                    events.onPlay(channel.id)
                    onChosen()
                }
            }
            area?.invoke(this)
        }
    }
    // The list opens at the channel shown, else at the one watched last (E-M2), once; a group of its own
    // opens at its first channel. A change of channel does not move the list (H-1 of the review).
    var scrolledFor by rememberSaveable { mutableStateOf<String?>(null) }
    val groupKey = LiveTvListKeys.group(ui.group)
    LaunchedEffect(groupKey, ui.remembered != null || ui.shownChannel != null) {
        val target = ui.shownChannel?.id ?: ui.remembered ?: return@LaunchedEffect
        if (scrolledFor == groupKey) return@LaunchedEffect
        scrolledFor = groupKey
        val index = shown.indexOfFirst { it.id == target }
        if (index > 0) rows.scrollToItem(index)
    }
}

/**
 * A line: the number, the logo, the name, «Hier nicht abspielbar» where it applies, now with its
 * times and progress and next (nothing where the server has no data), the star as a button of its
 * own (K31-F-52: no long press needed); the channel shown framed in the accent.
 */
@Composable
private fun ChannelRow(channel: LiveChannel, current: Boolean, lastWatched: Boolean, clock: LiveTvClock, logo: (LiveChannel) -> Any?, onStar: () -> Unit, action: (@Composable (LiveChannel) -> Unit)?, marks: Boolean, onClick: () -> Unit) {
    val c = SlouchcatTheme.colors
    val shape = RoundedCornerShape(12.dp)
    Row(
        Modifier
            .fillMaxWidth()
            .padding(horizontal = gutter(), vertical = 2.dp)
            .clip(shape)
            .then(if (current) Modifier.background(c.s1).border(BorderStroke(1.dp, c.accent), shape) else Modifier)
            .clickable(role = Role.Button, onClickLabel = stringResource(R.string.liveTv_watchChannel), onClick = onClick)
            .semantics { selected = current }
            .testTag(LiveTvListKeys.row(channel.id))
            .defaultMinSize(minHeight = SlouchcatDimens.touch + 8.dp)
            .padding(start = 12.dp, end = 2.dp, top = 8.dp, bottom = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        Text(
            channel.number.toString(),
            style = SlouchcatType.label,
            color = if (current) c.accent else c.tx3,
            maxLines = 1,
            modifier = Modifier.widthIn(min = 32.dp),
        )
        LiveLogo(logo(channel), LOGO_SIZE)
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(channel.name, style = SlouchcatType.rowTitle, color = c.tx, maxLines = 2, overflow = TextOverflow.Ellipsis)
            // Marked with a word, never by colour alone (E-M2: marked, not started).
            if (lastWatched && !current) Badge(stringResource(R.string.liveTv_lastWatched), tone = LAST_WATCHED_TONE, icon = SlouchcatIcon.Clock, modifier = Modifier.testTag(LiveTvListKeys.LAST_WATCHED))
            // Concept 32, 14.2: the account records this channel now or waits to, said with a word and a sign (web `RecordingNote`).
            // The marks of recordings only where the profile has recordings (H10 of the design review of 7b, with H-15).
            when (rowMark(channel.now)?.state?.takeIf { marks }) {
                LiveRecordingMark.State.LiveRecordingMarkStateRecording ->
                    Badge(stringResource(R.string.liveTv_recordings_state_recording), tone = BadgeTone.Accent, icon = SlouchcatIcon.Record, modifier = Modifier.testTag(LiveTvListKeys.recording(channel.id)))
                LiveRecordingMark.State.LiveRecordingMarkStateWaiting ->
                    Badge(stringResource(R.string.liveTv_recordings_state_waiting), icon = SlouchcatIcon.Clock, modifier = Modifier.testTag(LiveTvListKeys.recording(channel.id)))
                else -> Unit
            }
            if (channel.unplayable != null) Text(stringResource(R.string.liveTv_notPlayableHere), style = SlouchcatType.caption, color = c.tx3)
            NowAndNext(LiveNowNext.of(channel, clock.now), clock, noGuide = false)
        }
        SlouchcatIconButton(
            SlouchcatIcon.Star,
            stringResource(if (channel.favorite) R.string.liveTv_removeFavorite else R.string.liveTv_addFavorite),
            onClick = onStar,
            tint = if (channel.favorite) c.accent else c.tx3,
            modifier = Modifier.testTag(LiveTvListKeys.star(channel.id)),
        )
        // E-M4: the star first, then «Aufnehmen».
        action?.invoke(channel)
    }
}

private val LOGO_SIZE = 40.dp

/** «Zuletzt gesehen» is neutral with its clock, not in the accent of «Aufnahme läuft» (H1 of the design review of 7b). */
internal val LAST_WATCHED_TONE = BadgeTone.Neutral

/** The name of a group on its chip, in the list and in the guide. */
@Composable
internal fun groupName(group: LiveTvGroup): String = when (group) {
    LiveTvGroup.Favorites -> stringResource(R.string.liveTv_favorites)
    LiveTvGroup.All -> stringResource(R.string.liveTv_all)
    is LiveTvGroup.Named -> group.name
}

/** What stands in place of the channels of a [group] without any. */
@Composable
internal fun emptyGroupText(group: LiveTvGroup): String =
    stringResource(if (group == LiveTvGroup.Favorites) R.string.liveTv_noFavorites else R.string.liveTv_emptyGroup)
