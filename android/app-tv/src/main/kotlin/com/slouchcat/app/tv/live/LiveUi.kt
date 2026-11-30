package com.slouchcat.app.tv.live

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEvent
import androidx.compose.ui.input.key.key
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.tv.material3.Border
import androidx.tv.material3.ClickableSurfaceDefaults
import androidx.tv.material3.Surface
import androidx.tv.material3.Text
import com.slouchcat.app.tv.browse.ControlChip
import com.slouchcat.app.tv.browse.PageHead
import com.slouchcat.app.tv.shell.LocalContentStart
import com.slouchcat.app.tv.ui.CardShape
import com.slouchcat.app.tv.ui.FocusMemory
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.app.tv.ui.TvIcon
import com.slouchcat.app.tv.ui.TvImage
import com.slouchcat.app.tv.ui.TvMotion
import com.slouchcat.app.tv.ui.TvType
import com.slouchcat.app.tv.ui.focusKey
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveChannelState
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatTokens
import com.slouchcat.core.media.data.LiveZapList
import com.slouchcat.core.player.LiveRules
import com.slouchcat.core.player.NumberEntry
import com.slouchcat.core.player.ServerPaths
import com.slouchcat.core.strings.R
import kotlinx.coroutines.delay
import okhttp3.HttpUrl
import java.util.Locale

/*
 * What the live TV pages of the TV app share (concept 28 `14` 3.1 to 3.3, mockup `tv/js/live-core.js`
 * and `channels.js`): the head with the tab row, the logo of a channel (no frame, `14` 0 Grundsatz 7;
 * initials while the server has none), the card of LS-01, the line under a channel name, the
 * number entry (`ChannelNumberEntry`, `14` 6.7).
 */

/** The tabs of the live TV area in stage 1a (`14` 1.1: Programm, Aufnahmen, Erinnerungen come later). */
enum class LiveTab { Start, Channels }

/** The logo of [channel] as an address of its own server, `null` without a stored logo (initials). */
fun channelLogo(server: HttpUrl?, channel: LiveChannel): String? {
    if (channel.logo.hash == null) return null
    return server?.let { ServerPaths.absolute(it, channel.logo.url) }
}

/**
 * The name of a zap list or an entry of the facet «Gruppe»: «Alle Sender», «Meine Sender», a group
 * by its name («Gruppe» when the way here did not carry it); a filtered list by the entry of
 * «Gruppe» it holds, else «Aktive Filter».
 */
@Composable
fun zapListName(list: LiveZapList): String = when (list) {
    LiveZapList.All -> stringResource(R.string.live_channels_allChannels)
    LiveZapList.Favorites -> stringResource(R.string.live_channels_myChannels)
    LiveZapList.Recent -> stringResource(R.string.live_home_recent)
    is LiveZapList.Group -> list.name.ifBlank { stringResource(R.string.live_channels_group) }
    is LiveZapList.Filtered -> when {
        list.query.favorites -> stringResource(R.string.live_channels_myChannels)
        list.query.group != null -> list.groupName?.takeIf { it.isNotBlank() } ?: stringResource(R.string.live_channels_group)
        else -> stringResource(R.string.live_channels_filters_active)
    }
}

/** The key of an entry of «Gruppe» in the tags of the tests and the focus of its choice. */
fun listKey(list: LiveZapList): String = when (list) {
    LiveZapList.Favorites -> "fav"
    is LiveZapList.Group -> "g${list.id}"
    else -> "all"
}

/** «12 SRF 1», or the name alone without a number. */
@Composable
fun channelTitle(channel: LiveChannel): String =
    channel.number?.let { stringResource(R.string.live_player_title, it.toString(), channel.name) } ?: channel.name

/**
 * The second line of a channel without programme data (stage 1a has none), as a screen reader says
 * it: «Gestört · Gerade nicht erreichbar», or «Keine Programmdaten».
 */
@Composable
fun channelLine(channel: LiveChannel): String =
    if (channel.state == LiveChannelState.DISTURBED) {
        stringResource(R.string.live_channels_disturbed) + stringResource(R.string.format_separator) + stringResource(R.string.live_channels_unavailable)
    } else {
        stringResource(R.string.live_epg_none)
    }

/**
 * The head of a live TV page: the title with its icon and count, below it the tab row as chips
 * (`14` 1.1 TV: ↑ from the first content row leads into it, ↓ back).
 */
@Composable
fun LiveHead(title: String, count: String?, tab: LiveTab, focus: FocusMemory, onTab: (LiveTab) -> Unit, modifier: Modifier = Modifier) {
    Column(modifier.padding(start = LocalContentStart.current, end = TvDimens.safeX), verticalArrangement = Arrangement.spacedBy(TvDimens.m)) {
        PageHead(SlouchcatIcon.Tv.vector, title, count)
        Row(
            Modifier.padding(top = TvDimens.xs),
            horizontalArrangement = Arrangement.spacedBy(TvDimens.m),
        ) {
            ControlChip(
                stringResource(R.string.live_tabs_start),
                SlouchcatIcon.Home.vector,
                onClick = { onTab(LiveTab.Start) },
                on = tab == LiveTab.Start,
                modifier = Modifier.focusKey(focus, LiveKeys.TAB_START),
            )
            ControlChip(
                stringResource(R.string.live_tabs_channels),
                SlouchcatIcon.List.vector,
                onClick = { onTab(LiveTab.Channels) },
                on = tab == LiveTab.Channels,
                modifier = Modifier.focusKey(focus, LiveKeys.TAB_CHANNELS),
            )
        }
    }
}

/** The logo of a channel on a quiet plate (no frame); its initials while the server has none. */
@Composable
fun ChannelLogo(channel: LiveChannel, server: HttpUrl?, size: Dp, modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    Box(
        modifier.size(size).clip(RoundedCornerShape(TvDimens.radiusIconBox)).background(c.s2),
        contentAlignment = Alignment.Center,
    ) {
        val logo = channelLogo(server, channel)
        if (logo != null) {
            TvImage(logo, Modifier.fillMaxSize().padding(TvDimens.xs), contentScale = ContentScale.Fit)
        } else {
            Text(initials(channel.name), style = TvType.bodyStrong, color = c.tx2, maxLines = 1)
        }
    }
}

/** Up to two initials of a name («SRF zwei» → «SZ»). */
fun initials(name: String): String =
    name.split(' ', '-', '.').filter { it.isNotBlank() }.take(2).joinToString("") { it.take(1).uppercase(Locale.ROOT) }.ifEmpty { "?" }

/**
 * The card of a channel on LS-01 (`tvpChCard`): the logo large on a plate, the number at the top
 * left, name and line below. OK switches it on.
 */
@Composable
fun ChannelCard(channel: LiveChannel, server: HttpUrl?, onClick: () -> Unit, modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    val corner = RoundedCornerShape(TvDimens.radiusCard)
    val ring = RoundedCornerShape(TvDimens.radiusCard + TvDimens.Card.RingGap)
    val label = channel.number?.let { stringResource(R.string.live_channels_watchNumber, it.toString(), channel.name) }
        ?: stringResource(R.string.live_channels_watch, channel.name)
    val line = channelLine(channel)
    Column(Modifier.width(TvDimens.Card.Wide), verticalArrangement = Arrangement.spacedBy(TvDimens.xs)) {
        Surface(
            onClick = onClick,
            modifier = modifier
                .fillMaxWidth()
                .aspectRatio(CardShape.Wide.ratio)
                .semantics(mergeDescendants = true) { contentDescription = "$label, $line" },
            shape = ClickableSurfaceDefaults.shape(shape = corner),
            colors = ClickableSurfaceDefaults.colors(containerColor = c.s2, focusedContainerColor = c.s2, pressedContainerColor = c.s2),
            scale = ClickableSurfaceDefaults.scale(focusedScale = TvMotion.focusScale),
            border = ClickableSurfaceDefaults.border(
                focusedBorder = Border(BorderStroke(TvDimens.Card.Ring, c.tx), inset = -TvDimens.Card.RingGap, shape = ring),
            ),
        ) {
            Box(Modifier.fillMaxSize().clip(corner), contentAlignment = Alignment.Center) {
                val logo = channelLogo(server, channel)
                if (logo != null) {
                    TvImage(logo, Modifier.fillMaxSize().padding(TvDimens.l), contentScale = ContentScale.Fit)
                } else {
                    Text(initials(channel.name), style = TvType.h1, color = c.tx2, maxLines = 1)
                }
                channel.number?.let { number ->
                    Text(
                        number.toString(),
                        style = TvType.badge,
                        color = c.tx,
                        modifier = Modifier
                            .align(Alignment.TopStart)
                            .padding(TvDimens.s)
                            .background(SlouchcatTokens.Color.Scrim.Solid, RoundedCornerShape(TvDimens.radiusBadge))
                            .padding(horizontal = TvDimens.Badge.Pad, vertical = TvDimens.xs / 2),
                    )
                }
                if (channel.favorite) {
                    Box(
                        Modifier.align(Alignment.TopEnd).padding(TvDimens.s).size(TvDimens.Browse.Icon * 2).clip(CircleShape).background(SlouchcatTokens.Color.Scrim.Solid),
                        contentAlignment = Alignment.Center,
                    ) { TvIcon(SlouchcatIcon.HeartOn, TvDimens.Browse.Icon, tint = c.accent) }
                }
            }
        }
        Text(channel.name, style = TvType.bodyStrong, color = c.tx, maxLines = 1, overflow = TextOverflow.Ellipsis)
        StateLine(channel)
    }
}

/**
 * The line under a channel name, the same on card, row and banner (`14` 3.2): a disturbed channel
 * shows the sign and the word «Gestört», then «Gerade nicht erreichbar», all in the warning colour;
 * else «Keine Programmdaten» (muted, ≥ 8:1). [ink] replaces both colours where the line sits on a
 * light ground (a focused row: the mockup's `.is-f .ltv-now.warn`).
 */
@Composable
fun StateLine(channel: LiveChannel, modifier: Modifier = Modifier, ink: Color? = null) {
    val c = SlouchcatTheme.colors
    if (channel.state != LiveChannelState.DISTURBED) {
        Text(stringResource(R.string.live_epg_none), style = TvType.small, color = ink ?: c.tx2, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = modifier)
        return
    }
    val tone = ink ?: c.warn
    Row(modifier, horizontalArrangement = Arrangement.spacedBy(TvDimens.xs), verticalAlignment = Alignment.CenterVertically) {
        TvIcon(SlouchcatIcon.Alert, TvDimens.Browse.Icon, tint = tone)
        Text(stringResource(R.string.live_channels_disturbed), style = TvType.label, color = tone, maxLines = 1)
        Text(
            stringResource(R.string.format_separator).trim() + " " + stringResource(R.string.live_channels_unavailable),
            style = TvType.small,
            color = tone,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

/**
 * The digits typed for a channel number (`14` 6.7): the box at the top right with the digits and
 * the channel they match so far, or «Kein Sender mit Nummer 812» for 2 s. [onDone] gets the channel
 * when the entry is complete, after [LiveRules.NUMBER_COMMIT_MS] without a further digit, or OK.
 */
class NumberInput(private val channels: () -> List<LiveChannel>, private val onDone: (LiveChannel) -> Unit) {
    var entry by mutableStateOf(NumberEntry())
        private set

    /** The number without a channel, shown for [LiveRules.NUMBER_ERROR_MS]. */
    var missing by mutableStateOf<String?>(null)
        private set

    /** Counts the digits, so the timer starts again with each. */
    var typed by mutableIntStateOf(0)
        private set

    val active: Boolean get() = entry.active

    fun digit(d: Int) {
        missing = null
        entry = entry.add(d)
        typed++
        if (entry.complete(channels().mapNotNull { it.number })) commit()
    }

    /** OK, or the time ran out: switch now. */
    fun commit() {
        val done = entry
        entry = NumberEntry()
        if (!done.active) return
        val channel = done.match(channels())
        if (channel == null) missing = done.digits else onDone(channel)
    }

    fun cancel() {
        entry = NumberEntry()
    }

    internal fun clearMissing() {
        missing = null
    }
}

@Composable
fun rememberNumberInput(channels: () -> List<LiveChannel>, onDone: (LiveChannel) -> Unit): NumberInput {
    val list by rememberUpdatedState(channels)
    val done by rememberUpdatedState(onDone)
    val input = remember { NumberInput({ list() }, { done(it) }) }
    LaunchedEffect(input.typed) {
        if (!input.active) return@LaunchedEffect
        delay(LiveRules.NUMBER_COMMIT_MS)
        input.commit()
    }
    LaunchedEffect(input.missing) {
        if (input.missing == null) return@LaunchedEffect
        delay(LiveRules.NUMBER_ERROR_MS)
        input.clearMissing()
    }
    return input
}

/** The digit of a number key (also of the number pad), `null` for another key. */
fun digitOf(event: KeyEvent): Int? = when (event.key) {
    Key.Zero, Key.NumPad0 -> 0
    Key.One, Key.NumPad1 -> 1
    Key.Two, Key.NumPad2 -> 2
    Key.Three, Key.NumPad3 -> 3
    Key.Four, Key.NumPad4 -> 4
    Key.Five, Key.NumPad5 -> 5
    Key.Six, Key.NumPad6 -> 6
    Key.Seven, Key.NumPad7 -> 7
    Key.Eight, Key.NumPad8 -> 8
    Key.Nine, Key.NumPad9 -> 9
    else -> null
}

/** The box of the number entry at the top right (`#ltv-num`): digits and the matching channel, or the error. */
@Composable
fun NumberBox(input: NumberInput, channels: List<LiveChannel>, server: HttpUrl?, modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    val missing = input.missing
    if (!input.active && missing == null) return
    val match = input.entry.match(channels)
    Row(
        modifier
            .widthIn(max = TvDimens.Menu.Width)
            .background(c.elev, RoundedCornerShape(TvDimens.radiusPanel))
            .padding(horizontal = TvDimens.l, vertical = TvDimens.m)
            .semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite },
        horizontalArrangement = Arrangement.spacedBy(TvDimens.m),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (missing != null) {
            Text(stringResource(R.string.live_player_noChannelNumber, missing), style = TvType.largeStrong, color = c.warn)
        } else {
            Text(input.entry.digits, style = TvType.h1, color = c.tx)
            if (match != null) {
                ChannelLogo(match, server, TvDimens.Browse.HeadIcon)
                Text(match.name, style = TvType.largeStrong, color = c.tx, maxLines = 1, overflow = TextOverflow.Ellipsis)
            } else {
                Text(stringResource(R.string.live_player_numberEntry), style = TvType.body, color = c.tx2)
            }
        }
    }
}

/** The name of a country code in the app's language; the code when Android does not know it. */
@Composable
fun liveCountryName(code: String): String {
    val locale = LocalConfiguration.current.locales[0]
    return runCatching { Locale.Builder().setRegion(code).build().getDisplayCountry(locale) }.getOrNull()?.ifBlank { null } ?: code
}

/** The name of a language code in the app's language; the code when Android does not know it. */
@Composable
fun liveLanguageName(code: String): String {
    val locale = LocalConfiguration.current.locales[0]
    return runCatching { Locale.forLanguageTag(code).getDisplayLanguage(locale) }.getOrNull()?.ifBlank { null }?.replaceFirstChar { it.titlecase(locale) } ?: code
}

/** Focus keys and test tags of the live TV pages. */
object LiveKeys {
    const val TAB_START = "live-tab-start"
    const val TAB_CHANNELS = "live-tab-channels"
    const val WAIT = "live-wait"
    const val RETRY = "live-retry"
    const val CLEAR_RECENT = "live-recent-clear"
    const val ALL_FAVORITES = "live-favorites-all"
    const val LINK_CHANNELS = "live-link-channels"
    const val LINK_FAVORITES = "live-link-favorites"
    const val EMPTY = "live-empty"
    const val SEARCH = "live-search"
    const val SEARCH_APPLY = "live-search-apply"
    const val FILTER = "live-filter"
    const val CLEAR = "live-clear"
    const val ARRANGE = "live-arrange"
    const val NUMBER = "live-number"
    const val GROUP_HEAD = "live-group-head"
    const val RECENT_ROW = "recent"
    const val FAVORITES_ROW = "fav"
    fun row(id: Long) = "live-row-$id"
    fun heart(id: Long) = "live-heart-$id"
    fun filter(name: String) = "live-filter-$name"
    fun option(name: String, value: String?) = "live-option-$name-${value ?: "all"}"
}
