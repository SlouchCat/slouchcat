package com.slouchcat.app.mobile.live

import android.content.res.Resources
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.layout.onPlaced
import androidx.compose.ui.layout.positionInParent
import androidx.compose.runtime.getValue
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.slouchcat.app.mobile.media.MediaImage
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.browse.live.LiveChannelStatus
import com.slouchcat.core.browse.live.LiveListMessage
import com.slouchcat.core.browse.live.blocks
import com.slouchcat.core.browse.live.progressAt
import com.slouchcat.core.browse.live.status
import com.slouchcat.core.design.SlouchcatChip
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatIconButton
import com.slouchcat.core.design.SlouchcatIconImage
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatTokens
import com.slouchcat.core.design.SlouchcatType
import com.slouchcat.core.design.gutter
import com.slouchcat.core.media.ImageSet
import com.slouchcat.core.media.ImageSource
import com.slouchcat.core.player.ServerPaths
import com.slouchcat.core.media.data.LiveZapList
import com.slouchcat.core.strings.R
import okhttp3.HttpUrl
import java.util.Locale

/*
 * What the Live-TV pages of the phone app share (concept 28 `14` 3.1 to 3.3, mockup
 * `handy/js/live-core.js` and `channels.js`): the chip row of the area, the logo of a channel (no
 * frame, `14` 0 Grundsatz 7; initials while the server has none), the two-line channel row with its
 * heart, the card of LS-01, the texts of the short messages.
 */

/**
 * The tabs of the area (`14` 1.1): Start and Sender; since stage 2 Programm and Erinnerungen on a
 * server with the programme guide (Aufnahmen come with stage 5).
 */
enum class LiveTab { Start, Channels, Guide, Recordings, Reminders }

/**
 * Whether the chip row shows «Aufnahmen» (stage 5): the server says the profile has the right
 * «Aufnahmen» (`SessionInfo.live.recordings`); `LiveTvFeature` provides it around the pages of the
 * area, a page in a test without it shows no such tab.
 */
val LocalLiveRecordingsTab = androidx.compose.runtime.staticCompositionLocalOf { false }

/** The logo of [channel] on its own server; empty without a stored logo (the initials stand in). */
fun channelLogo(server: HttpUrl?, channel: LiveChannel): ImageSet {
    if (channel.logo.hash == null) return ImageSet.NONE
    val url = server?.let { ServerPaths.absolute(it, channel.logo.url) } ?: return ImageSet.NONE
    return ImageSet(listOf(ImageSource(url, LOGO_WIDTH)))
}

/** «12 SRF 1», or the name alone without a number. */
@Composable
fun channelTitle(channel: LiveChannel): String =
    channel.number?.let { stringResource(R.string.live_player_title, it.toString(), channel.name) } ?: channel.name

/** What a tap on [channel] does, said by the screen reader («12 SRF 1 einschalten»). */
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
private fun statusText(status: LiveChannelStatus): String = stringResource(
    when (status) {
        LiveChannelStatus.Disturbed -> R.string.live_channels_unavailable
        // Both wait for the administrator, the same for every profile (`14` 18, Z-7b).
        LiveChannelStatus.NotPermitted, LiveChannelStatus.SourceOff -> R.string.live_channels_notPermittedText
    },
)

/** The status of a channel as a screen reader says it: «Noch nicht freigegeben · Gilt für alle Profile. …». */
@Composable
fun statusLine(status: LiveChannelStatus): String = statusWord(status) + stringResource(R.string.format_separator) + statusText(status)

/**
 * The second line of a channel as a screen reader says it: «Gestört · Gerade nicht erreichbar» or
 * «Noch nicht freigegeben · Gilt für alle Profile. …» ([LiveChannelStatus]); since stage 2 what runs
 * now («Tagesschau, 20:00–20:15»), else «Keine Programmdaten».
 */
@Composable
fun channelLine(channel: LiveChannel): String {
    val now = channel.now
    val status = channel.status
    return when {
        status != null -> statusLine(status)
        now != null -> listOf(now.title, programmeRange(now)).joinToString(", ")
        else -> stringResource(R.string.live_epg_none)
    }
}

/** Up to two initials of a name («Testsender Nord» → «TN»). */
fun initials(name: String): String =
    name.split(' ', '-', '.').filter { it.isNotBlank() }.take(2).joinToString("") { it.take(1).uppercase(Locale.ROOT) }.ifEmpty { "?" }

/** The name of a country code in the app's language («Schweiz»); the code when Android does not know it. */
@Composable
fun liveCountryName(code: String): String {
    val locale = LocalConfiguration.current.locales[0]
    return runCatching { Locale.Builder().setRegion(code).build().getDisplayCountry(locale) }.getOrNull()?.ifBlank { null } ?: code
}

/** The name of a language code in the app's language («Deutsch»); the code when Android does not know it. */
@Composable
fun liveLanguageName(code: String): String {
    val locale = LocalConfiguration.current.locales[0]
    return runCatching { Locale.forLanguageTag(code).getDisplayLanguage(locale) }.getOrNull()
        ?.ifBlank { null }
        ?.replaceFirstChar { if (it.isLowerCase()) it.titlecase(locale) else it.toString() }
        ?: code
}

/** The text of a short message of the live pages (a snackbar). */
fun Resources.liveListText(message: LiveListMessage): String? = when (message) {
    is LiveListMessage.Added -> getString(R.string.live_channels_favorite_added, message.name)
    is LiveListMessage.Removed -> getString(R.string.live_channels_favorite_removed, message.name)
    LiveListMessage.RecentCleared -> getString(R.string.live_home_recentCleared)
    is LiveListMessage.Moved -> getString(R.string.live_favorites_position, message.count, message.name, message.position.toString())
    LiveListMessage.OrderKept -> null
    LiveListMessage.Failed -> getString(R.string.live_channels_favorite_failed)
}

/**
 * The chip row of the area under the bar (`14` 1.1 Handy-App: `SlouchcatChip` row, scrolls
 * sideways): Start and Sender; [guide] (a server with the programme guide) adds Programm and
 * Erinnerungen, [recordings] (stage 5, the right «Aufnahmen») adds Aufnahmen. The chosen tab is
 * marked and says so.
 */
@Composable
fun LiveTabs(tab: LiveTab?, onTab: (LiveTab) -> Unit, modifier: Modifier = Modifier, guide: Boolean = false, recordings: Boolean = LocalLiveRecordingsTab.current) {
    val label = stringResource(R.string.live_tabs_label)
    val scroll = rememberScrollState()
    // Where the chosen tab lies in the row; the row scrolls so it is wholly in view (review M4:
    // «Aufnahmen» lay beyond the edge at 360 dp).
    var chosen by remember { androidx.compose.runtime.mutableStateOf<IntRange?>(null) }
    val edge = with(androidx.compose.ui.platform.LocalDensity.current) { gutter().roundToPx() }
    androidx.compose.runtime.LaunchedEffect(chosen, scroll.viewportSize) {
        val range = chosen ?: return@LaunchedEffect
        val view = scroll.viewportSize
        if (view <= 0) return@LaunchedEffect
        when {
            range.last + edge > scroll.value + view -> scroll.scrollTo(range.last + edge - view)
            range.first - edge < scroll.value -> scroll.scrollTo((range.first - edge).coerceAtLeast(0))
        }
    }
    Row(
        modifier
            .fillMaxWidth()
            .horizontalScroll(scroll)
            .padding(horizontal = gutter())
            .semantics { contentDescription = label },
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        // With their icons (as on the TV): the tabs never look like the day or filter chips of a page.
        val tabs = listOf(Triple(LiveTab.Start, R.string.live_tabs_start, SlouchcatIcon.Home), Triple(LiveTab.Channels, R.string.live_tabs_channels, SlouchcatIcon.List)) +
            (if (guide) listOf(Triple(LiveTab.Guide, R.string.live_tabs_guide, SlouchcatIcon.Grid)) else emptyList()) +
            // Stage 5: «Aufnahmen» only with the right (`14` 0 Grundsatz 1), between Programm and Erinnerungen as in the mockup.
            (if (recordings) listOf(Triple(LiveTab.Recordings, R.string.live_tabs_recordings, SlouchcatIcon.Film)) else emptyList()) +
            (if (guide) listOf(Triple(LiveTab.Reminders, R.string.live_tabs_reminders, SlouchcatIcon.Bell)) else emptyList())
        for ((value, text, icon) in tabs) {
            SlouchcatChip(
                stringResource(text),
                selected = value == tab,
                onClick = { onTab(value) },
                icon = icon,
                modifier = Modifier
                    .heightIn(min = 48.dp)
                    .then(
                        if (value == tab) {
                            Modifier.onPlaced { placed ->
                                val x = placed.positionInParent().x.toInt()
                                chosen = x..(x + placed.size.width)
                            }
                        } else {
                            Modifier
                        },
                    )
                    .semantics { selected = value == tab },
            )
        }
    }
}

/**
 * Whether the pictures of [channel] (its logo, the picture of its programme) show dimmed: every
 * source of the channel is turned off (contract 1.54.0, `14` 18, Z-7b). Its texts stay as strong.
 */
fun dimsPicture(channel: LiveChannel): Boolean = channel.status == LiveChannelStatus.SourceOff

/**
 * Dims what this draws by the scrim of the tokens, as the web's `StationLogo` (`--sc-color-scrim-medium`):
 * the picture of a channel whose sources are off ([dimsPicture]).
 */
fun Modifier.dimmed(on: Boolean): Modifier =
    if (on) drawWithContent {
        drawContent()
        drawRect(SlouchcatTokens.Color.Scrim.Medium)
    } else {
        this
    }

/**
 * The logo of a channel on a quiet plate, without a frame; its initials while the server has none.
 * Dimmed with its plate while the channel's sources are off ([dimsPicture]).
 */
@Composable
fun ChannelLogo(channel: LiveChannel, server: HttpUrl?, modifier: Modifier = Modifier, width: Dp = 48.dp) {
    val c = SlouchcatTheme.colors
    val logo = channelLogo(server, channel)
    Box(
        modifier
            .size(width = width, height = width * LOGO_RATIO)
            .clip(RoundedCornerShape(6.dp))
            .background(c.s3)
            .dimmed(dimsPicture(channel))
            .clearAndSetSemantics {},
        contentAlignment = Alignment.Center,
    ) {
        if (logo.isEmpty) {
            Text(initials(channel.name), style = SlouchcatType.badge, color = c.tx2, maxLines = 1)
        } else {
            MediaImage(logo, initials(channel.name), Modifier.fillMaxSize().padding(3.dp), contentScale = ContentScale.Fit, surface = false)
        }
    }
}

/** The number of a channel in its column (`.lh-no`), empty space when it has none. */
@Composable
private fun ChannelNumber(channel: LiveChannel) {
    Text(
        channel.number?.toString().orEmpty(),
        style = SlouchcatType.label,
        color = SlouchcatTheme.colors.tx2,
        maxLines = 1,
        modifier = Modifier.widthIn(min = 28.dp),
    )
}

/**
 * A channel of a list (`ChannelRow`, mockup `lh02Row` on the phone, two lines): number, logo, name,
 * below it the line of the channel; the heart at the end. A tap on the row switches it on;
 * [current]: the chosen channel (marked); [playing]: it plays («Läuft gerade»), not after a failed
 * start. [onFavorite] `null`: no heart.
 */
@Composable
fun ChannelRow(
    channel: LiveChannel,
    server: HttpUrl?,
    onWatch: () -> Unit,
    modifier: Modifier = Modifier,
    onFavorite: (() -> Unit)? = null,
    busy: Boolean = false,
    current: Boolean = false,
    playing: Boolean = current,
    /** Since stage 2 (`14` LS-02 «Menü ⋯»): the sheet of the channel. */
    onMenu: (() -> Unit)? = null,
) {
    val c = SlouchcatTheme.colors
    val line = channelLine(channel)
    val watch = watchLabel(channel)
    val label = listOfNotNull(
        watch,
        stringResource(R.string.live_player_current).takeIf { playing },
        line,
    ).joinToString(", ")
    Row(
        modifier
            .fillMaxWidth()
            .background(if (current) c.s2 else c.bg)
            .padding(end = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Row(
            Modifier
                .weight(1f)
                .heightIn(min = 64.dp)
                // What a tap does, not the whole label again.
                .clickable(role = Role.Button, onClickLabel = watch, onClick = onWatch)
                .semantics(mergeDescendants = true) {
                    contentDescription = label
                    if (current) selected = true
                }
                .padding(start = gutter(), top = 10.dp, bottom = 10.dp, end = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            ChannelNumber(channel)
            ChannelLogo(channel, server)
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(channel.name, style = SlouchcatType.rowTitle, color = c.tx, maxLines = 1, overflow = TextOverflow.Ellipsis)
                ChannelStateLine(channel)
            }
            if (playing) SlouchcatIconImage(SlouchcatIcon.Play, contentDescription = null, size = 16.dp, tint = c.tx)
        }
        if (onFavorite != null) {
            val heart = stringResource(if (channel.favorite) R.string.live_channels_favorite_remove else R.string.live_channels_favorite_add, channel.name)
            SlouchcatIconButton(
                if (channel.favorite) SlouchcatIcon.HeartOn else SlouchcatIcon.Heart,
                heart,
                onClick = onFavorite,
                tint = if (channel.favorite) c.accent else c.tx2,
                enabled = !busy,
                modifier = Modifier.semantics { selected = channel.favorite },
            )
        }
        if (onMenu != null) {
            SlouchcatIconButton(SlouchcatIcon.Dots, stringResource(R.string.live_guide_actions, channel.name), onClick = onMenu, tint = c.tx2, modifier = Modifier.testTag(LiveChannelsKeys.menu(channel.id)))
        }
    }
}

/**
 * The line under a channel name, the same on card, row, banner and info card (`14` 3.2): a
 * disturbed channel shows the sign and the word «Gestört», then «Gerade nicht erreichbar», all in
 * the warning colour; a channel without its confirmation or with its sources off the calm line of
 * [BlockedLine]; since stage 2 what runs now (title, «20:10–22:00», the progress, `14` 4.2 Handy:
 * «Danach» is left out); else «Keine Programmdaten» (muted).
 */
@Composable
fun ChannelStateLine(channel: LiveChannel, now: Long = rememberNow()) {
    val c = SlouchcatTheme.colors
    val running = channel.now
    val status = channel.status
    if (status != null) {
        StatusLine(status)
        return
    }
    if (running != null) {
        Column(verticalArrangement = Arrangement.spacedBy(3.dp)) {
            Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                Text(running.title, style = SlouchcatType.caption, color = c.tx, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false))
                Text(programmeRange(running), style = SlouchcatType.caption, color = c.tx2, maxLines = 1)
            }
            running.progressAt(now)?.let { ProgrammeProgress(it, Modifier.widthIn(max = 220.dp)) }
        }
        return
    }
    Text(stringResource(R.string.live_epg_none), style = SlouchcatType.caption, color = c.tx3, maxLines = 1, overflow = TextOverflow.Ellipsis)
}

/**
 * A status as a line: an outage in the warning colour on one line, a missing confirmation or a source
 * turned off as [BlockedLine].
 */
@Composable
fun StatusLine(status: LiveChannelStatus) {
    if (status.blocks) {
        BlockedLine(status)
        return
    }
    val c = SlouchcatTheme.colors
    Row(horizontalArrangement = Arrangement.spacedBy(4.dp), verticalAlignment = Alignment.CenterVertically) {
        SlouchcatIconImage(SlouchcatIcon.Alert, contentDescription = null, size = 14.dp, tint = c.warn)
        Text(stringResource(R.string.live_channels_disturbed), style = SlouchcatType.label, color = c.warn, maxLines = 1)
        Text(
            stringResource(R.string.format_separator).trim() + " " + stringResource(R.string.live_channels_unavailable),
            style = SlouchcatType.caption,
            color = c.warn,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

/** [BlockedLine] of a missing confirmation, with its lock. */
@Composable
fun NotPermittedLine(modifier: Modifier = Modifier) = BlockedLine(LiveChannelStatus.NotPermitted, modifier)

/**
 * The calm line of a status that [blocks]: «Noch nicht freigegeben · Gilt für alle Profile. …» with
 * a lock (contract 1.50.0), or «Ausgeschaltet · Gilt für alle Profile. …» with the sign of a switch
 * (contract 1.54.0, `14` 18, as the web's `ChannelStatus`). No outage, so never the warning colour.
 * One running text that keeps all its words (on a card or with a large font over several lines), the
 * sign beside the first line; no line starts with the dot.
 */
@Composable
fun BlockedLine(status: LiveChannelStatus, modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    Row(modifier, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
        Box(Modifier.height(with(LocalDensity.current) { SlouchcatType.caption.lineHeight.toDp() }), contentAlignment = Alignment.Center) {
            StatusSign(status)
        }
        val word = statusWord(status)
        val rest = stringResource(R.string.format_separator).replaceFirst(' ', NO_BREAK_SPACE) + statusText(status)
        Text(
            buildAnnotatedString {
                withStyle(SpanStyle(color = c.tx, fontWeight = FontWeight.SemiBold)) { append(word) }
                append(rest)
            },
            style = SlouchcatType.caption,
            color = c.tx2,
        )
    }
}

/**
 * Only the sign and the word of a status, in a row among many, whose label says the whole line
 * ([statusLine]). The web shows that line in such a row and keeps the short sign for the column of
 * its guide; here it would take most of every row.
 */
@Composable
fun StatusMark(status: LiveChannelStatus, modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    Row(modifier, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
        Box(Modifier.height(with(LocalDensity.current) { SlouchcatType.label.lineHeight.toDp() }), contentAlignment = Alignment.Center) {
            StatusSign(status)
        }
        Text(statusWord(status), style = SlouchcatType.label, color = if (status == LiveChannelStatus.Disturbed) c.warn else c.tx)
    }
}

/** The signs of the live area's own set (`slouchcatIcon`, the paths of the web's `Icon`). */
object LiveStatusIcons {
    /** The sign of a switch, the web's `power`: a channel whose sources are off. */
    val Power: androidx.compose.ui.graphics.vector.ImageVector by lazy {
        com.slouchcat.core.design.slouchcatIcon("power", """<path d="M12 3v8M6.3 6.3a8 8 0 1 0 11.4 0" fill="none"/>""")
    }
}

/**
 * The sign of a status, as large as its text (also with a large font): the warning, the quiet lock,
 * or for a source turned off the quiet sign of a switch where the lock stands (as the web; the narrow
 * column of the grid shows only the sign, never the dimming alone). Silent.
 */
@Composable
fun StatusSign(status: LiveChannelStatus, modifier: Modifier = Modifier, size: TextUnit = 14.sp) {
    val c = SlouchcatTheme.colors
    val dp = with(LocalDensity.current) { size.toDp() }
    when (status) {
        LiveChannelStatus.Disturbed -> SlouchcatIconImage(SlouchcatIcon.Alert, contentDescription = null, modifier = modifier, size = dp, tint = c.warn)
        LiveChannelStatus.NotPermitted -> SlouchcatIconImage(SlouchcatIcon.Lock, contentDescription = null, modifier = modifier, size = dp, tint = c.tx2)
        LiveChannelStatus.SourceOff -> SlouchcatIconImage(LiveStatusIcons.Power, contentDescription = null, modifier = modifier, size = dp, tint = c.tx2)
    }
}

/**
 * The card of a channel in a row of LS-01 (`hpChCard`): number, logo and name at the top, the line
 * of the channel below; a heart on a favourite. A tap switches it on.
 */
@Composable
fun ChannelCard(channel: LiveChannel, server: HttpUrl?, onWatch: () -> Unit, modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    val shape = RoundedCornerShape(14.dp)
    val line = channelLine(channel)
    val watch = watchLabel(channel)
    val label = "$watch, $line"
    Column(
        modifier
            .width(CARD_WIDTH)
            .heightIn(min = 88.dp)
            .clip(shape)
            .background(c.s1)
            .border(BorderStroke(1.dp, c.line), shape)
            .clickable(role = Role.Button, onClickLabel = watch, onClick = onWatch)
            .semantics(mergeDescendants = true) { contentDescription = label }
            .padding(12.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
            channel.number?.let { Text(it.toString(), style = SlouchcatType.label, color = c.tx2, maxLines = 1) }
            ChannelLogo(channel, server, width = 40.dp)
            Text(channel.name, style = SlouchcatType.rowTitle, color = c.tx, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
            if (channel.favorite) SlouchcatIconImage(SlouchcatIcon.HeartOn, contentDescription = null, size = 16.dp, tint = c.accent)
        }
        ChannelStateLine(channel)
    }
}

/** A shortcut of LS-01 («Alle Sender», «Meine Sender»; `LinkCard` of the mockup as a 2 × 2 grid on the phone). */
@Composable
fun LiveShortcut(title: String, hint: String, icon: SlouchcatIcon, onClick: () -> Unit, modifier: Modifier = Modifier) =
    LiveShortcut(title, hint, icon.vector, onClick, modifier)

/** [LiveShortcut] with an icon of the live area's own set (the record symbol, stage 5). */
@Composable
fun LiveShortcut(title: String, hint: String, icon: androidx.compose.ui.graphics.vector.ImageVector, onClick: () -> Unit, modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    val shape = RoundedCornerShape(14.dp)
    Column(
        modifier
            .heightIn(min = 96.dp)
            .clip(shape)
            .background(c.s1)
            .border(BorderStroke(1.dp, c.line), shape)
            .clickable(role = Role.Button, onClick = onClick)
            .semantics(mergeDescendants = true) {}
            .padding(14.dp),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        SlouchcatIconImage(icon, contentDescription = null, size = 24.dp, tint = c.tx2, modifier = if (icon === RecordingIcons.Record) Modifier.testTag(RECORD_ICON) else Modifier)
        Text(title, style = SlouchcatType.rowTitle, color = c.tx, maxLines = 2, overflow = TextOverflow.Ellipsis)
        Text(hint, style = SlouchcatType.caption, color = c.tx3, maxLines = 2, overflow = TextOverflow.Ellipsis)
    }
}

/** Before the dot between a status and what it means: the dot stays with the word before it, as on the web. */
private const val NO_BREAK_SPACE = '\u00A0'

/** The width of a card of LS-01 (`.hp-cc`). */
val CARD_WIDTH = 220.dp

/** Height to width of a logo plate (the mockup's 44 × 28). */
private const val LOGO_RATIO = 0.64f

/** The size of the logo the app asks for (`w256`, the server's size of a channel logo). */
private const val LOGO_WIDTH = 256

/**
 * The name of a zap list or an entry of the facet «Gruppe»: «Alle Sender», «Meine Sender», a group
 * by its name («Gruppe» when the way here did not carry it); a filtered list by the entry of
 * «Gruppe» it holds, else «Gefilterte Liste».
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
        else -> stringResource(R.string.live_player_listFiltered)
    }
}
