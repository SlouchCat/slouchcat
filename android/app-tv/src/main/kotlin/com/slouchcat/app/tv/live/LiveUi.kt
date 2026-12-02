package com.slouchcat.app.tv.live

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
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
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.runtime.produceState
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.Dp
import androidx.tv.material3.Border
import androidx.tv.material3.ClickableSurfaceDefaults
import androidx.tv.material3.Surface
import androidx.tv.material3.Text
import com.slouchcat.app.tv.browse.ControlChip
import com.slouchcat.app.tv.browse.PageHead
import com.slouchcat.app.tv.browse.ProgressBar
import com.slouchcat.app.tv.shell.LocalContentStart
import com.slouchcat.app.tv.ui.CardShape
import com.slouchcat.app.tv.ui.FocusMemory
import com.slouchcat.app.tv.ui.NoteTone
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.app.tv.ui.TvIcon
import com.slouchcat.app.tv.ui.TvImage
import com.slouchcat.app.tv.ui.TvNote
import com.slouchcat.app.tv.ui.TvMotion
import com.slouchcat.app.tv.ui.TvType
import com.slouchcat.app.tv.ui.focusKey
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveProgrammeBrief
import com.slouchcat.core.browse.live.LiveChannelStatus
import com.slouchcat.core.browse.live.ProgrammeTime
import com.slouchcat.core.browse.live.blocks
import com.slouchcat.core.browse.live.minutesLeft
import com.slouchcat.core.browse.live.progressAt
import com.slouchcat.core.browse.live.status
import com.slouchcat.core.browse.live.timeAt
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatTokens
import com.slouchcat.core.design.desaturated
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

/**
 * The tabs of the live TV area (`14` 1.1): since stage 2 Programm and Erinnerungen (on a server with
 * the guide), since stage 5 Aufnahmen (only with the right «Aufnahmen», [LocalLiveRecordingTab]).
 */
enum class LiveTab { Start, Channels, Guide, Recordings, Reminders }

/**
 * Whether the tab «Aufnahmen» shows (stage 5): the effective right «Aufnahmen» of the profile, as
 * the server says it (`SessionInfo.live.recordings`, rule 12). `false` on a server before 1.52.0.
 * The feature provides it around every live page.
 */
val LocalLiveRecordingTab = androidx.compose.runtime.staticCompositionLocalOf { false }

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

/** What OK on [channel] does, as its label says it («12 SRF 1 einschalten»). */
@Composable
fun watchLabel(channel: LiveChannel): String =
    channel.number?.let { stringResource(R.string.live_channels_watchNumber, it.toString(), channel.name) }
        ?: stringResource(R.string.live_channels_watch, channel.name)

/** The word of a status: «Gestört», «Noch nicht freigegeben», «Ausgeschaltet». */
@Composable
fun statusWord(status: LiveChannelStatus): String = stringResource(
    when (status) {
        LiveChannelStatus.Disturbed -> R.string.live_channels_disturbed
        LiveChannelStatus.NotPermitted -> R.string.live_channels_notPermitted
        LiveChannelStatus.SourceOff -> R.string.live_channels_sourceOff
    },
)

/** What a status means: «Gerade nicht erreichbar», «Gilt für alle Profile. …». */
@Composable
fun statusText(status: LiveChannelStatus): String = stringResource(
    when (status) {
        LiveChannelStatus.Disturbed -> R.string.live_channels_unavailable
        // Both wait for the administrator, the same for every profile (`14` 18, Z-7b).
        LiveChannelStatus.NotPermitted, LiveChannelStatus.SourceOff -> R.string.live_channels_notPermittedText
    },
)

/** The status of a channel as a screen reader says it: the word, then what it means. */
@Composable
fun statusLine(status: LiveChannelStatus): String = statusWord(status) + stringResource(R.string.format_separator) + statusText(status)

/** A status in a few words, where a line has no room for both: «Gerade nicht erreichbar», «Noch nicht freigegeben», «Ausgeschaltet». */
@Composable
fun statusShort(status: LiveChannelStatus): String = when (status) {
    LiveChannelStatus.Disturbed -> statusText(status)
    LiveChannelStatus.NotPermitted, LiveChannelStatus.SourceOff -> statusWord(status)
}

/**
 * The sign of a status: a warning for an outage, a lock for a missing confirmation, the sign of a
 * switch («Power», as web and phone) for a source turned off, which also shows dimmed (`14` 18).
 */
val LiveChannelStatus.icon: SlouchcatIcon
    get() = when (this) {
        LiveChannelStatus.Disturbed -> SlouchcatIcon.Alert
        LiveChannelStatus.NotPermitted -> SlouchcatIcon.Lock
        LiveChannelStatus.SourceOff -> SlouchcatIcon.Power
    }

/**
 * The logo and the picture of [channel] without colour (`grayscale(1)`) while its sources are turned
 * off (`14` 18, Z-7b, Marco: «ausgegraut»); [OffScrim] lays the scrim over the whole plate, as the
 * web's `StationLogo` and the phone.
 */
fun Modifier.greyedWhileOff(channel: LiveChannel): Modifier = desaturated(channel.status == LiveChannelStatus.SourceOff)

/**
 * The scrim of the tokens (`--sc-color-scrim-medium`) over the whole plate of a logo or a picture
 * while [channel]'s sources are turned off; place it after the picture and before the badges that
 * stay readable (number, heart, name).
 */
@Composable
fun BoxScope.OffScrim(channel: LiveChannel) {
    if (channel.status == LiveChannelStatus.SourceOff) Box(Modifier.matchParentSize().background(SlouchcatTokens.Color.Scrim.Medium))
}

/**
 * The second line of a channel as a screen reader says it: «Gestört · Gerade nicht erreichbar» or
 * «Noch nicht freigegeben · Gilt für alle Profile. …» ([LiveChannelStatus]),
 * since stage 2 what runs now («Jetzt: Testsendung, 20:10–22:00»), or «Keine Programmdaten».
 */
@Composable
fun channelLine(channel: LiveChannel): String {
    val running = channel.now
    val status = channel.status
    return when {
        status != null -> statusLine(status)
        running != null -> stringResource(R.string.live_epg_now) + ": " + running.title + ", " + programmeRange(running)
        else -> stringResource(R.string.live_epg_none)
    }
}

/**
 * The head of a live TV page: the title with its icon and count, below it the tab row as chips
 * (`14` 1.1 TV: ↑ from the first content row leads into it, ↓ back).
 */
@Composable
fun LiveHead(title: String, count: String?, tab: LiveTab, focus: FocusMemory, onTab: (LiveTab) -> Unit, modifier: Modifier = Modifier, guide: Boolean = false) {
    // The tab row first, at the same place on every page (the guide has it without a title), then the title (mockup `livePage`).
    Column(modifier.padding(start = LocalContentStart.current, end = TvDimens.safeX), verticalArrangement = Arrangement.spacedBy(TvDimens.m)) {
        LiveTabRow(tab, focus, onTab, Modifier.padding(top = TvDimens.xs), guide)
        PageHead(SlouchcatIcon.Tv.vector, title, count)
    }
}

/** The tab row alone (LS-04, which needs the height for its rows). */
@Composable
fun LiveTabs(tab: LiveTab, focus: FocusMemory, onTab: (LiveTab) -> Unit, modifier: Modifier = Modifier, guide: Boolean = false) =
    LiveTabRow(tab, focus, onTab, modifier.padding(start = LocalContentStart.current, end = TvDimens.safeX, top = TvDimens.xs), guide)

@Composable
private fun LiveTabRow(tab: LiveTab, focus: FocusMemory, onTab: (LiveTab) -> Unit, modifier: Modifier, guide: Boolean) {
    run {
        Row(
            modifier,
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
            // Only on a server with the programme guide (contract 1.49.0, `docs/dev/VERTRAEGLICHKEIT.md`).
            if (guide) {
                ControlChip(
                    stringResource(R.string.live_tabs_guide),
                    SlouchcatIcon.Grid.vector,
                    onClick = { onTab(LiveTab.Guide) },
                    on = tab == LiveTab.Guide,
                    modifier = Modifier.focusKey(focus, LiveKeys.TAB_GUIDE).testTag(LiveKeys.TAB_GUIDE),
                )
            }
            if (LocalLiveRecordingTab.current) {
                ControlChip(
                    stringResource(R.string.live_tabs_recordings),
                    SlouchcatIcon.Film.vector,
                    onClick = { onTab(LiveTab.Recordings) },
                    on = tab == LiveTab.Recordings,
                    modifier = Modifier.focusKey(focus, LiveKeys.TAB_RECORDINGS).testTag(LiveKeys.TAB_RECORDINGS),
                )
            }
            if (guide) {
                ControlChip(
                    stringResource(R.string.live_tabs_reminders),
                    SlouchcatIcon.Bell.vector,
                    onClick = { onTab(LiveTab.Reminders) },
                    on = tab == LiveTab.Reminders,
                    modifier = Modifier.focusKey(focus, LiveKeys.TAB_REMINDERS).testTag(LiveKeys.TAB_REMINDERS),
                )
            }
        }
    }
}

/**
 * The logo of a channel on a quiet plate (no frame); its initials while the server has none. Dimmed
 * ([greyedWhileOff], [OffScrim] over the whole plate) while the channel's sources are turned off.
 */
@Composable
fun ChannelLogo(channel: LiveChannel, server: HttpUrl?, size: Dp, modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    Box(
        modifier.size(size).clip(RoundedCornerShape(TvDimens.radiusIconBox)).background(c.s2),
        contentAlignment = Alignment.Center,
    ) {
        val logo = channelLogo(server, channel)
        val dim = Modifier.greyedWhileOff(channel)
        if (logo != null) {
            TvImage(logo, Modifier.fillMaxSize().padding(TvDimens.xs).then(dim), contentScale = ContentScale.Fit)
        } else {
            Text(initials(channel.name), style = TvType.bodyStrong, color = c.tx2, maxLines = 1, modifier = dim)
        }
        OffScrim(channel)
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
                val dim = Modifier.greyedWhileOff(channel)
                if (logo != null) {
                    TvImage(logo, Modifier.fillMaxSize().padding(TvDimens.l).then(dim), contentScale = ContentScale.Fit)
                } else {
                    Text(initials(channel.name), style = TvType.h1, color = c.tx2, maxLines = 1, modifier = dim)
                }
                OffScrim(channel)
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
 * a channel without its confirmation or with its source turned off the calm line of [BlockedLine]; else «Keine
 * Programmdaten» (muted, ≥ 8:1). [ink] replaces the colours where the line sits on a light ground
 * (a focused row: the mockup's `.is-f .ltv-now.warn`).
 */
@Composable
fun StateLine(channel: LiveChannel, modifier: Modifier = Modifier, ink: Color? = null) {
    val c = SlouchcatTheme.colors
    val status = channel.status
    if (status?.blocks == true) {
        BlockedLine(status, modifier, ink)
        return
    }
    if (status == null) {
        val running = channel.now
        if (running == null) {
            Text(stringResource(R.string.live_epg_none), style = TvType.small, color = ink ?: c.tx2, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = modifier)
        } else {
            // Since stage 2: what runs now, its time and how far it is (`14` 6.1).
            val now = rememberNow()
            Row(modifier, horizontalArrangement = Arrangement.spacedBy(TvDimens.s), verticalAlignment = Alignment.CenterVertically) {
                Text(running.title, style = TvType.small.copy(fontWeight = androidx.compose.ui.text.font.FontWeight.SemiBold), color = ink ?: c.tx, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false))
                Text(programmeRange(running), style = TvType.small, color = ink ?: c.tx2, maxLines = 1)
                running.progressAt(now)?.let { ProgressBar(it, TvDimens.Card.Progress * PROGRESS_WIDTH) }
            }
        }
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
 * «Noch nicht freigegeben · Gilt für alle Profile. …» with a lock (contract 1.50.0): a missing
 * confirmation, no outage, so never the warning colour. One running text that keeps all its words
 * (on a card over several lines), the lock beside the first line; no line starts with the dot.
 * [ink] as in [StateLine].
 */
@Composable
fun NotPermittedLine(modifier: Modifier = Modifier, ink: Color? = null) = BlockedLine(LiveChannelStatus.NotPermitted, modifier, ink)

/**
 * The calm line of a status that [blocks]: «Noch nicht freigegeben · …» with the lock of
 * [NotPermittedLine], or «Ausgeschaltet · Gilt für alle Profile. …» with the sign of a switch
 * (contract 1.54.0, `14` 18). Never the warning colour. [ink] as in [StateLine].
 */
@Composable
fun BlockedLine(status: LiveChannelStatus, modifier: Modifier = Modifier, ink: Color? = null) {
    val c = SlouchcatTheme.colors
    Row(modifier, horizontalArrangement = Arrangement.spacedBy(TvDimens.xs)) {
        Box(Modifier.height(with(LocalDensity.current) { TvType.small.lineHeight.toDp() }), contentAlignment = Alignment.Center) {
            TvIcon(status.icon, TvDimens.Browse.Icon, tint = ink ?: c.tx2)
        }
        Text(blockedText(status, ink), style = TvType.small, color = ink ?: c.tx2)
    }
}

/**
 * The words of a status that [blocks], as one running text: the word strong («Ausgeschaltet»), then
 * «· Gilt für alle Profile. …»; the dot never begins a line. [ink] as in [StateLine].
 */
@Composable
fun blockedText(status: LiveChannelStatus, ink: Color? = null): AnnotatedString {
    val c = SlouchcatTheme.colors
    val word = statusWord(status)
    val rest = stringResource(R.string.format_separator).replaceFirst(' ', NO_BREAK_SPACE) + statusText(status)
    return buildAnnotatedString {
        withStyle(SpanStyle(color = ink ?: c.tx, fontWeight = FontWeight.SemiBold)) { append(word) }
        append(rest)
    }
}

/**
 * Only the sign and the word of a status, in a row among many, whose label says the whole line
 * ([statusLine]). The web shows that line in such a row and keeps the short sign for the column of
 * its guide; here the column of the title has no room for it. [ink] as in [StateLine].
 */
@Composable
fun StatusMark(status: LiveChannelStatus, modifier: Modifier = Modifier, ink: Color? = null) {
    val c = SlouchcatTheme.colors
    val disturbed = status == LiveChannelStatus.Disturbed
    Row(modifier, horizontalArrangement = Arrangement.spacedBy(TvDimens.xs)) {
        Box(Modifier.height(with(LocalDensity.current) { TvType.label.lineHeight.toDp() }), contentAlignment = Alignment.Center) {
            TvIcon(status.icon, TvDimens.Browse.Icon, tint = ink ?: if (disturbed) c.warn else c.tx2)
        }
        Text(statusWord(status), style = TvType.label, color = ink ?: if (disturbed) c.warn else c.tx)
    }
}

/**
 * The note of a channel that does not play, in its preview, on its day page and in the details of a
 * programme ([status] for the time of that programme, [statusAt]); without a status nothing.
 */
@Composable
fun StatusNote(channel: LiveChannel, modifier: Modifier = Modifier, status: LiveChannelStatus? = channel.status) {
    when (status) {
        LiveChannelStatus.Disturbed -> TvNote(stringResource(R.string.live_errors_unreachable, channel.name), modifier, tone = NoteTone.Warn, small = true)
        LiveChannelStatus.NotPermitted -> TvNote(stringResource(R.string.live_errors_notPermitted), modifier, icon = status.icon.vector, small = true, iconSize = TvDimens.Browse.Icon)
        // No lock: nothing to confirm, the administrator turned the source off.
        LiveChannelStatus.SourceOff -> TvNote(blockedText(status), modifier, icon = status.icon.vector, small = true, iconSize = TvDimens.Browse.Icon)
        null -> Unit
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

/** The width of the progress of a running programme in a line, in heights of the bar. */
const val PROGRESS_WIDTH = 16

/** The time now for a page, again every [LIVE_TICK_MS] (the line «jetzt», the progress, «noch 12 Min.»). */
@Composable
fun rememberNow(clock: () -> Long = System::currentTimeMillis, tickMs: Long = LIVE_TICK_MS): Long {
    val now by produceState(clock()) {
        while (true) {
            delay(tickMs)
            value = clock()
        }
    }
    return now
}

const val LIVE_TICK_MS = 30_000L

/** A time of day in the device's format («20:15» or «8:15 PM»). */
@Composable
fun clockText(ms: Long): String {
    val context = LocalContext.current
    return remember(ms, context) { android.text.format.DateFormat.getTimeFormat(context).format(java.util.Date(ms)) }
}

/** «20:15–21:45»; an unknown end shows the start alone («20:15 · Ende unbekannt»). */
@Composable
fun programmeRange(p: LiveProgrammeBrief): String {
    val stop = p.stop ?: return clockText(p.start) + stringResource(R.string.format_separator) + stringResource(R.string.live_epg_endUnknown)
    return stringResource(R.string.live_epg_range, clockText(p.start), clockText(stop))
}

/** «Heute», «Morgen» or the short date of the device («Mo., 30. Nov.»). */
@Composable
fun dayText(ms: Long, today: java.time.LocalDate = java.time.LocalDate.now()): String {
    val day = java.time.Instant.ofEpochMilli(ms).atZone(java.time.ZoneId.systemDefault()).toLocalDate()
    return when (day) {
        today -> stringResource(R.string.live_guide_today)
        today.plusDays(1) -> stringResource(R.string.live_guide_tomorrow)
        else -> {
            val context = LocalContext.current
            remember(ms, context) {
                android.text.format.DateUtils.formatDateTime(
                    context,
                    ms,
                    android.text.format.DateUtils.FORMAT_SHOW_WEEKDAY or android.text.format.DateUtils.FORMAT_ABBREV_WEEKDAY or
                        android.text.format.DateUtils.FORMAT_SHOW_DATE or android.text.format.DateUtils.FORMAT_NO_YEAR or android.text.format.DateUtils.FORMAT_ABBREV_MONTH,
                )
            }
        }
    }
}

/** «Heute, 20:15–21:45». */
@Composable
fun programmeWhen(p: LiveProgrammeBrief): String = stringResource(R.string.live_epg_when, dayText(p.start), programmeRange(p))

/** «Läuft · noch 64 Min.», «Vorbei», or the day and the length («Morgen · 90 Min.»). */
@Composable
fun programmeState(p: LiveProgrammeBrief, now: Long): String {
    val sep = stringResource(R.string.format_separator)
    return when (p.timeAt(now)) {
        ProgrammeTime.Running -> stringResource(R.string.live_epg_running) + (p.minutesLeft(now)?.let { sep + stringResource(R.string.live_epg_remaining, it.toString()) } ?: "")
        ProgrammeTime.Past -> stringResource(R.string.live_epg_ended)
        ProgrammeTime.Future -> dayText(p.start) + (p.stop?.let { sep + stringResource(R.string.live_epg_duration, ((it - p.start) / MINUTE_MS).toString()) } ?: "")
    }
}

private const val MINUTE_MS = 60_000L

/** Before the dot between a status and what it means: the dot stays with the word before it, as on the web. */
private const val NO_BREAK_SPACE = '\u00A0'

/** Focus keys and test tags of the live TV pages. */
object LiveKeys {
    const val TAB_START = "live-tab-start"
    const val TAB_CHANNELS = "live-tab-channels"
    const val TAB_GUIDE = "live-tab-guide"
    const val TAB_REMINDERS = "live-tab-reminders"
    const val TAB_RECORDINGS = "live-tab-recordings"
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
    const val NOW_ROW = "now"
    const val SOON_ROW = "soon"
    const val GENRE_ROW = "genre"
    const val LINK_GUIDE = "live-link-guide"
    const val LINK_REMINDERS = "live-link-reminders"
    const val LINK_RECORDINGS = "live-link-recordings"
    const val LINK_SCHEDULED = "live-link-scheduled"
    fun genre(name: String) = "live-genre-$name"
    const val RECENT_ROW = "recent"
    const val FAVORITES_ROW = "fav"
    fun row(id: Long) = "live-row-$id"
    fun heart(id: Long) = "live-heart-$id"
    fun filter(name: String) = "live-filter-$name"
    fun option(name: String, value: String?) = "live-option-$name-${value ?: "all"}"
}
