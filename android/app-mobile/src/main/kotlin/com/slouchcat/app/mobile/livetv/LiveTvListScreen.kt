package com.slouchcat.app.mobile.livetv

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
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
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
import com.slouchcat.core.design.SlouchcatChip
import com.slouchcat.core.design.SlouchcatDimens
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatType
import com.slouchcat.core.design.gutter
import com.slouchcat.core.player.LiveNowNext
import com.slouchcat.core.strings.R

/** Test tags of the channel list. */
object LiveTvListKeys {
    const val LIST = "livetv-list"
    const val GROUPS = "livetv-groups"

    fun row(channelId: Long) = "livetv-row-$channelId"

    fun group(name: String?) = "livetv-group-${name ?: "*"}"
}

/**
 * «Senderliste» (concept 31, 11.5; packages 3 and 6): the group choice in a row of chips («Alle», the
 * groups of the server; none without groups), below it the channels of the chosen group with
 * number, logo, name, now and next, «Hier nicht abspielbar» where the server says so (B.14), the channel shown
 * marked. A tap on a line watches its channel ([onChosen]
 * follows: the panel over the picture closes). No preview while browsing: every preview would be a
 * reception. The chosen group is the ring of the swipes. Hochkant it stands below the picture, quer
 * in the panel over it ([LiveTvScreen]).
 */
@Composable
fun LiveTvChannelList(ui: LiveTvUi, events: LiveTvEvents, clock: LiveTvClock, logo: (LiveChannel) -> Any?, modifier: Modifier = Modifier, onChosen: () -> Unit = {}) {
    val ready = ui.list as? ChannelList.Ready ?: return
    val shown = ui.shown
    val rows = rememberLazyListState()
    Column(modifier.testTag(LiveTvListKeys.LIST)) {
        if (ready.groups.isNotEmpty()) {
            LazyRow(
                Modifier.testTag(LiveTvListKeys.GROUPS),
                contentPadding = PaddingValues(horizontal = gutter(), vertical = 8.dp),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                items(listOf<String?>(null) + ready.groups, key = { it ?: "" }) { group ->
                    SlouchcatChip(
                        group ?: stringResource(R.string.liveTv_all),
                        selected = group == ui.group,
                        onClick = { events.onGroup(group) },
                        modifier = Modifier.heightIn(min = SlouchcatDimens.touch).testTag(LiveTvListKeys.group(group)),
                    )
                }
            }
        }
        if (shown.isEmpty()) {
            Text(
                stringResource(R.string.liveTv_emptyGroup),
                style = SlouchcatType.body,
                color = SlouchcatTheme.colors.tx2,
                modifier = Modifier.padding(horizontal = gutter(), vertical = 16.dp),
            )
        }
        LazyColumn(state = rows, contentPadding = PaddingValues(bottom = 24.dp)) {
            items(shown, key = { it.id }) { channel ->
                ChannelRow(channel, current = channel.id == ui.channel?.id, clock, logo) {
                    events.onPlay(channel.id)
                    onChosen()
                }
            }
        }
    }
    // The list opens at the channel shown; a group of its own opens at its first channel.
    LaunchedEffect(ui.group) {
        val index = shown.indexOfFirst { it.id == ui.channel?.id }
        if (index > 0) rows.scrollToItem(index)
    }
}

/**
 * A line: the number, the logo, the name, «Hier nicht abspielbar» where it applies, now with its
 * times and progress and next (nothing where the server has no data); the channel shown framed in
 * the accent.
 */
@Composable
private fun ChannelRow(channel: LiveChannel, current: Boolean, clock: LiveTvClock, logo: (LiveChannel) -> Any?, onClick: () -> Unit) {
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
            .padding(horizontal = 12.dp, vertical = 8.dp),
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
            if (channel.unplayable != null) Text(stringResource(R.string.liveTv_notPlayableHere), style = SlouchcatType.caption, color = c.tx3)
            NowAndNext(LiveNowNext.of(channel, clock.now), clock, noGuide = false)
        }
    }
}

private val LOGO_SIZE = 40.dp
