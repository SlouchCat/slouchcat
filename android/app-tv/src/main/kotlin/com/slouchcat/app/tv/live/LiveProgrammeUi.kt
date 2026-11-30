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
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.tv.material3.Border
import androidx.tv.material3.ClickableSurfaceDefaults
import androidx.tv.material3.Surface
import androidx.tv.material3.Text
import com.slouchcat.app.tv.browse.IconAction
import com.slouchcat.app.tv.browse.ProgressBar
import com.slouchcat.app.tv.common.LoadableContent
import com.slouchcat.app.tv.ui.CardShape
import com.slouchcat.app.tv.ui.NoteTone
import com.slouchcat.app.tv.ui.TvActions
import com.slouchcat.app.tv.ui.TvButton
import com.slouchcat.app.tv.ui.TvButtonKind
import com.slouchcat.app.tv.ui.TvDialog
import com.slouchcat.app.tv.ui.TvIcon
import com.slouchcat.app.tv.ui.TvImage
import com.slouchcat.app.tv.ui.TvMotion
import com.slouchcat.app.tv.ui.TvNote
import com.slouchcat.app.tv.ui.TvSideMenu
import com.slouchcat.app.tv.ui.TvType
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveChannelState
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveProgrammeBrief
import com.slouchcat.core.api.generated.models.LiveProgrammeCard
import com.slouchcat.core.api.generated.models.LiveProgrammeFlag
import com.slouchcat.core.api.generated.models.LiveReminderLead
import com.slouchcat.core.browse.live.ProgrammeTime
import com.slouchcat.core.browse.live.brief
import com.slouchcat.core.browse.live.progressAt
import com.slouchcat.core.browse.live.timeAt
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatTokens
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.data.DEFAULT_REMINDER_LEAD
import com.slouchcat.core.media.data.LIVE_REMINDER_LEADS
import com.slouchcat.core.player.ServerPaths
import com.slouchcat.core.strings.R
import okhttp3.HttpUrl

/*
 * What the pages of the programme guide of the TV app share (concept 28 stage 2, `14` 3.5, 3.6,
 * 3.13, 3.15, 5.5; mockup `tv/js/pages.js` `tvpProgRow`, `tvProgramMenu`, `pages-3.js` LD-05): the
 * row of a programme, the card of «Jetzt» and «Gleich», the details as a side menu from the right
 * with the buttons the server allows (`actions`, rule 12), the dialog of the reminder.
 */

/** «5 Min. vorher (Standard)», «zum Beginn». */
@Composable
fun leadText(lead: LiveReminderLead, standard: Boolean = false): String {
    val plain = if (lead == LiveReminderLead._0) stringResource(R.string.live_reminder_leadStart) else stringResource(R.string.live_reminder_leadMinutes, lead.value.toString())
    return if (standard && lead == DEFAULT_REMINDER_LEAD) stringResource(R.string.live_reminder_leadDefault, plain) else plain
}

/** The image of a programme through the own server (never the foreign host, `09` 9), `null` without one. */
fun programmeImage(server: HttpUrl?, image: com.slouchcat.core.api.generated.models.LiveImageRef?): String? {
    if (image?.hash == null) return null
    return server?.let { ServerPaths.absolute(it, image.url) }
}

/**
 * A row of a programme (`tvp-prw`): the time with the progress or «Vorbei», the channel (not on
 * the channel's own programme, [channel] `null`), title and episode title; OK opens the details.
 * [end]: the actions after the row (a running one: «Einschalten»).
 */
@Composable
fun ProgrammeRow(
    programme: LiveProgrammeBrief,
    channel: LiveChannel?,
    server: HttpUrl?,
    now: Long,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    note: String? = null,
    /** Around the row and its actions (the page's margins). */
    outer: Modifier = Modifier,
    end: @Composable () -> Unit = {},
) {
    val c = SlouchcatTheme.colors
    val shape = RoundedCornerShape(TvDimens.radiusMenuItem)
    val time = programme.timeAt(now)
    val range = programmeRange(programme)
    var focused by remember { mutableStateOf(false) }
    val said = listOfNotNull(range, channel?.name, programme.title, programme.subtitle, note, programmeState(programme, now).takeIf { time != ProgrammeTime.Future }).joinToString(", ")
    Row(outer.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(TvDimens.l), verticalAlignment = Alignment.CenterVertically) {
        Surface(
            onClick = onClick,
            modifier = modifier
                .weight(1f)
                .heightIn(min = TvDimens.Browse.ProfileRow)
                .onFocusChanged { focused = it.isFocused }
                .semantics(mergeDescendants = true) { contentDescription = said },
            shape = ClickableSurfaceDefaults.shape(shape = shape),
            colors = ClickableSurfaceDefaults.colors(
                // A past programme on a quieter ground; its text stays ≥ 8:1 (`14` 3.15).
                containerColor = if (time == ProgrammeTime.Past) c.bg else c.s1,
                contentColor = c.tx,
                focusedContainerColor = c.tx,
                focusedContentColor = c.bg,
                pressedContainerColor = c.tx,
                pressedContentColor = c.bg,
            ),
            border = ClickableSurfaceDefaults.border(
                border = Border(BorderStroke(TvDimens.borderThin, if (time == ProgrammeTime.Running) c.accent else c.frame), shape = shape),
                focusedBorder = Border(BorderStroke(TvDimens.borderThick, c.tx), shape = shape),
            ),
            scale = ClickableSurfaceDefaults.scale(focusedScale = TvMotion.focusScaleSmall),
        ) {
            Row(
                Modifier.fillMaxWidth().padding(horizontal = TvDimens.m, vertical = TvDimens.s),
                horizontalArrangement = Arrangement.spacedBy(TvDimens.l),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                val ink = if (focused) c.bg else null
                Column(Modifier.width(TvDimens.Card.Wide), verticalArrangement = Arrangement.spacedBy(TvDimens.xs)) {
                    Text(range, style = TvType.bodyStrong, maxLines = 1)
                    when (time) {
                        ProgrammeTime.Running -> programme.progressAt(now)?.let { ProgressBar(it, TvDimens.Card.Progress * PROGRESS_WIDTH) }
                        ProgrammeTime.Past -> Text(stringResource(R.string.live_epg_ended), style = TvType.small, color = ink ?: c.tx2)
                        ProgrammeTime.Future -> Unit
                    }
                }
                if (channel != null) {
                    Row(Modifier.width(TvDimens.Card.Wide), horizontalArrangement = Arrangement.spacedBy(TvDimens.s), verticalAlignment = Alignment.CenterVertically) {
                        ChannelLogo(channel, server, TvDimens.Browse.HeadIcon)
                        Text(channel.name, style = TvType.body, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                }
                Column(Modifier.weight(1f)) {
                    Text(programme.title, style = TvType.largeStrong, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    val second = listOfNotNull(programme.subtitle, note).joinToString(stringResource(R.string.format_separator))
                    if (second.isNotEmpty()) Text(second, style = TvType.small, color = ink ?: c.tx2, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
                if (programme.flags.orEmpty().contains(LiveProgrammeFlag.NEW)) Text(stringResource(R.string.live_epg_new), style = TvType.badge, color = ink ?: c.tx2)
            }
        }
        end()
    }
}

/**
 * A card of «Jetzt im Fernsehen» and «Gleich im Fernsehen» (`tvpCard`): the image of the programme
 * if there is one, else the logo large on a calm plate; number and name, title, «20:10–22:00 · noch
 * 12 Min.» with the progress, or «ab 21:45».
 */
@Composable
fun ProgrammeCard(card: LiveProgrammeCard, server: HttpUrl?, now: Long, onClick: () -> Unit, modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    val corner = RoundedCornerShape(TvDimens.radiusCard)
    val ring = RoundedCornerShape(TvDimens.radiusCard + TvDimens.Card.RingGap)
    val p = card.brief()
    val running = p.timeAt(now) == ProgrammeTime.Running
    val line = if (running) programmeState(p, now) else stringResource(R.string.live_epg_from, clockText(p.start))
    val said = listOf(channelTitle(card.channel), card.title, programmeRange(p), line).joinToString(", ")
    Column(Modifier.width(TvDimens.Card.Wide), verticalArrangement = Arrangement.spacedBy(TvDimens.xs)) {
        Surface(
            onClick = onClick,
            modifier = modifier
                .fillMaxWidth()
                .aspectRatio(CardShape.Wide.ratio)
                .semantics(mergeDescendants = true) { contentDescription = said },
            shape = ClickableSurfaceDefaults.shape(shape = corner),
            colors = ClickableSurfaceDefaults.colors(containerColor = c.s2, focusedContainerColor = c.s2, pressedContainerColor = c.s2),
            scale = ClickableSurfaceDefaults.scale(focusedScale = TvMotion.focusScale),
            border = ClickableSurfaceDefaults.border(
                focusedBorder = Border(BorderStroke(TvDimens.Card.Ring, c.tx), inset = -TvDimens.Card.RingGap, shape = ring),
            ),
        ) {
            Box(Modifier.fillMaxSize().clip(corner), contentAlignment = Alignment.Center) {
                val image = programmeImage(server, card.image)
                if (image != null) {
                    TvImage(image, Modifier.fillMaxSize(), contentScale = ContentScale.Crop)
                } else {
                    val logo = channelLogo(server, card.channel)
                    if (logo != null) TvImage(logo, Modifier.fillMaxSize().padding(TvDimens.l), contentScale = ContentScale.Fit)
                    else Text(initials(card.channel.name), style = TvType.h1, color = c.tx2, maxLines = 1)
                }
                Text(
                    listOfNotNull(card.channel.number?.toString(), card.channel.name).joinToString(" "),
                    style = TvType.badge,
                    color = c.tx,
                    maxLines = 1,
                    modifier = Modifier
                        .align(Alignment.TopStart)
                        .padding(TvDimens.s)
                        .background(SlouchcatTokens.Color.Scrim.Solid, RoundedCornerShape(TvDimens.radiusBadge))
                        .padding(horizontal = TvDimens.Badge.Pad, vertical = TvDimens.xs / 2),
                )
            }
        }
        Text(card.title, style = TvType.bodyStrong, color = c.tx, maxLines = 1, overflow = TextOverflow.Ellipsis)
        if (card.channel.state == LiveChannelState.DISTURBED && running) StateLine(card.channel)
        else Text(line, style = TvType.small, color = c.tx2, maxLines = 1, overflow = TextOverflow.Ellipsis)
        if (running) p.progressAt(now)?.let { ProgressBar(it, TvDimens.Card.Wide) }
    }
}

/** What the details of a programme can be asked to do. */
interface ProgrammeMenuEvents {
    fun onWatch(channel: LiveChannel)
    fun onRemind(lead: LiveReminderLead)
    fun onForget()
    fun onChannelProgramme(channel: LiveChannel)
    fun onRetry()
    fun onDismiss()
}

/**
 * LS-06 «Sendungsdetails» on the TV (`14` 3.6 TV, mockup `tvProgramMenu`): a side menu from the
 * right over the page: channel and time, title and episode title, genres, the state («Läuft · noch
 * 64 Min.», «Vorbei. Slouchcat bietet keine verpassten Sendungen an.»), the description, the facts
 * the data give; the buttons one below the other: «Einschalten» (only while it runs, `actions.watch`),
 * «Erinnern» or «Erinnerung um 20:10» (only with `actions.remind` or a reminder there, LD-05),
 * «Senderprogramm». No age rating (E-28-28 (A)). A programme gone from the data says so. Back
 * closes the menu; the page gives the focus back to where it was.
 */
@Composable
fun ProgrammeMenu(
    state: Loadable<LiveProgramme>,
    lead: LiveReminderLead?,
    busy: Boolean,
    server: HttpUrl?,
    events: ProgrammeMenuEvents,
    now: Long = rememberNow(),
) {
    val c = SlouchcatTheme.colors
    val first = remember { FocusRequester() }
    var dialog by rememberSaveable { mutableStateOf(false) }
    val programme = (state as? Loadable.Ready)?.value
    // The dialog of the reminder takes the place of the menu (both catch the focus); Back from it returns here.
    if (!dialog || programme == null) TvSideMenu(programme?.title ?: stringResource(R.string.live_programme_channelProgramme), onDismiss = events::onDismiss, initialFocus = first) {
        when {
            programme != null -> {
                val p = programme.brief()
                val time = p.timeAt(now)
                Row(horizontalArrangement = Arrangement.spacedBy(TvDimens.m), verticalAlignment = Alignment.CenterVertically) {
                    ChannelLogo(programme.channel, server, TvDimens.Browse.ProfileAvatar)
                    Column {
                        Text(channelTitle(programme.channel), style = TvType.bodyStrong, color = c.tx, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        Text(programmeWhen(p), style = TvType.small, color = c.tx2, maxLines = 1)
                    }
                }
                programme.subtitle?.let { Text(it, style = TvType.large, color = c.tx, modifier = Modifier.padding(top = TvDimens.s)) }
                val genres = programme.genres.orEmpty()
                if (genres.isNotEmpty()) Text(genres.joinToString(stringResource(R.string.format_separator)), style = TvType.small, color = c.tx2, modifier = Modifier.padding(top = TvDimens.xs))
                Text(
                    if (time == ProgrammeTime.Past) stringResource(R.string.live_epg_past) else programmeState(p, now),
                    style = TvType.bodyStrong,
                    color = c.tx,
                    modifier = Modifier.padding(top = TvDimens.s),
                )
                if (time == ProgrammeTime.Running) p.progressAt(now)?.let { ProgressBar(it, TvDimens.Menu.Width / 2, Modifier.padding(top = TvDimens.xs)) }
                if (programme.epgStale == true) {
                    programme.epgAsOf?.let { TvNote(stringResource(R.string.live_epg_asOf, dayText(it) + " " + clockText(it)), small = true, modifier = Modifier.padding(top = TvDimens.s)) }
                }
                if (programme.channel.state == LiveChannelState.DISTURBED && time == ProgrammeTime.Running) {
                    TvNote(stringResource(R.string.live_errors_unreachable, programme.channel.name), tone = NoteTone.Warn, small = true, modifier = Modifier.padding(top = TvDimens.s))
                }
                val reminded = programme.mine?.reminderId != null
                TvActions(vertical = true) {
                    var focusSet = false
                    fun Modifier.firstFocus(): Modifier = if (!focusSet) {
                        focusSet = true
                        focusRequester(first)
                    } else {
                        this
                    }
                    if (programme.actions.watch) {
                        TvButton(stringResource(R.string.live_reminder_switchOn), onClick = { events.onWatch(programme.channel) }, icon = SlouchcatIcon.Play.vector, kind = TvButtonKind.Primary, modifier = Modifier.firstFocus().testTag(ProgrammeKeys.WATCH))
                    }
                    if (programme.actions.remind || reminded) {
                        val at = lead?.let { programme.start - it.value * MINUTE }
                        TvButton(
                            if (reminded && at != null) stringResource(R.string.live_reminder_at, clockText(at)) else if (reminded) stringResource(R.string.live_reminder_edit) else stringResource(R.string.live_reminder_set),
                            onClick = { dialog = true },
                            icon = SlouchcatIcon.Bell.vector,
                            enabled = !busy,
                            modifier = Modifier.firstFocus().testTag(ProgrammeKeys.REMIND),
                        )
                    }
                    TvButton(stringResource(R.string.live_programme_channelProgramme), onClick = { events.onChannelProgramme(programme.channel) }, icon = SlouchcatIcon.List.vector, kind = TvButtonKind.Ghost, modifier = Modifier.firstFocus().testTag(ProgrammeKeys.CHANNEL))
                }
                programme.description?.let { Text(it, style = TvType.body, color = c.tx, modifier = Modifier.padding(top = TvDimens.l)) }
                val facts = listOfNotNull(
                    programme.episode?.let { e ->
                        val season = e.season
                        val number = e.number
                        val text = when {
                            season != null && number != null -> stringResource(R.string.live_programme_seasonEpisode, season.toString(), number.toString())
                            number != null -> stringResource(R.string.live_programme_episodeOnly, number.toString())
                            else -> e.onscreen
                        }
                        text?.let { stringResource(R.string.live_programme_episode) to it }
                    },
                    programme.year?.let { stringResource(R.string.live_programme_year) to it.toString() },
                )
                for ((name, value) in facts) {
                    Row(Modifier.padding(top = TvDimens.s), horizontalArrangement = Arrangement.spacedBy(TvDimens.m)) {
                        Text(name, style = TvType.small, color = c.tx2)
                        Text(value, style = TvType.small, color = c.tx)
                    }
                }
                val more = programme.moreAirings.orEmpty()
                if (more.isNotEmpty()) {
                    Text(stringResource(R.string.live_programme_more), style = TvType.largeStrong, color = c.tx, modifier = Modifier.padding(top = TvDimens.l))
                    for (airing in more.take(MORE)) {
                        Text(listOf(programmeWhen(airing.brief()), airing.channel.name).joinToString(stringResource(R.string.format_separator)), style = TvType.small, color = c.tx2)
                    }
                }
            }
            state is Loadable.Failed && state.error == LoadError.NotFound -> {
                TvNote(stringResource(R.string.live_programme_gone))
                TvActions {
                    TvButton(stringResource(R.string.common_close), onClick = events::onDismiss, icon = SlouchcatIcon.Close.vector, kind = TvButtonKind.Primary, modifier = Modifier.focusRequester(first).testTag(ProgrammeKeys.CLOSE))
                }
            }
            else -> LoadableContent(state, onRetry = events::onRetry, retryModifier = Modifier.focusRequester(first)) {}
        }
    }
    if (dialog && programme != null) {
        ReminderDialog(
            programme = programme,
            current = lead ?: if (programme.mine?.reminderId != null) null else DEFAULT_REMINDER_LEAD,
            reminded = programme.mine?.reminderId != null,
            onSave = { chosen ->
                dialog = false
                events.onRemind(chosen)
            },
            onRemove = {
                dialog = false
                events.onForget()
            },
            onDismiss = { dialog = false },
        )
    }
}

/**
 * LD-05 «Erinnerung» on the TV (`14` 5.5, mockup LD-05): the programme, the lead as one field that
 * ←/→ (or OK) steps through: zum Beginn · 5 (Standard) · 15 · 30 Min. vorher, «um 20:10» below;
 * «Abbrechen», «Erinnern» or «Speichern», «Erinnerung entfernen» for one that is there.
 */
@Composable
fun ReminderDialog(
    programme: LiveProgramme,
    current: LiveReminderLead?,
    reminded: Boolean,
    onSave: (LiveReminderLead) -> Unit,
    onRemove: () -> Unit,
    onDismiss: () -> Unit,
) {
    val c = SlouchcatTheme.colors
    val first = remember { FocusRequester() }
    var index by rememberSaveable { mutableStateOf(LIVE_REMINDER_LEADS.indexOf(current ?: DEFAULT_REMINDER_LEAD).coerceAtLeast(0)) }
    val lead = LIVE_REMINDER_LEADS[index]
    // ← and → step through the leads without wrapping (zum Beginn … 30 Min. vorher).
    fun step(by: Int) {
        index = (index + by).coerceIn(0, LIVE_REMINDER_LEADS.lastIndex)
    }
    TvDialog(stringResource(R.string.live_reminder_dialogTitle, programme.title), onDismiss = onDismiss, initialFocus = first) {
        Text(listOf(programmeWhen(programme.brief()), programme.channel.name).joinToString(stringResource(R.string.format_separator)), style = TvType.body, color = c.tx2)
        val label = stringResource(R.string.live_reminder_lead)
        val value = leadText(lead, standard = true)
        val at = stringResource(R.string.live_reminder_at, clockText(programme.start - lead.value * MINUTE))
        Surface(
            onClick = { step(1) },
            modifier = Modifier
                .padding(top = TvDimens.l)
                .fillMaxWidth()
                .focusRequester(first)
                .testTag(ProgrammeKeys.LEAD)
                .onPreviewKeyEvent { event ->
                    if (event.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
                    when (event.key) {
                        Key.DirectionLeft -> { step(-1); true }
                        Key.DirectionRight -> { step(1); true }
                        else -> false
                    }
                }
                .semantics(mergeDescendants = true) { contentDescription = "$label: $value, $at" },
            shape = ClickableSurfaceDefaults.shape(shape = RoundedCornerShape(TvDimens.radiusMenuItem)),
            colors = ClickableSurfaceDefaults.colors(containerColor = c.s2, contentColor = c.tx, focusedContainerColor = c.tx, focusedContentColor = c.bg, pressedContainerColor = c.tx, pressedContentColor = c.bg),
            scale = ClickableSurfaceDefaults.scale(focusedScale = TvMotion.focusScaleSmall),
        ) {
            Row(Modifier.padding(horizontal = TvDimens.l, vertical = TvDimens.m), horizontalArrangement = Arrangement.spacedBy(TvDimens.m), verticalAlignment = Alignment.CenterVertically) {
                Text(label, style = TvType.body, modifier = Modifier.weight(1f))
                // Chevrons, dimmed at the ends: there is nothing before «zum Beginn» or after 30 minutes.
                TvIcon(SlouchcatIcon.Right, TvDimens.Button.Icon, modifier = Modifier.rotate(HALF_TURN).alpha(if (index == 0) TvMotion.disabled else 1f))
                Text(value, style = TvType.largeStrong)
                TvIcon(SlouchcatIcon.Right, TvDimens.Button.Icon, modifier = Modifier.alpha(if (index == LIVE_REMINDER_LEADS.lastIndex) TvMotion.disabled else 1f))
            }
        }
        Text(at, style = TvType.small, color = c.tx2, modifier = Modifier.padding(top = TvDimens.xs))
        Text(stringResource(R.string.live_reminder_way), style = TvType.small, color = c.tx2, modifier = Modifier.padding(top = TvDimens.m))
        TvActions {
            TvButton(stringResource(R.string.common_cancel), onClick = onDismiss, icon = SlouchcatIcon.Close.vector, kind = TvButtonKind.Ghost, modifier = Modifier.testTag(ProgrammeKeys.CANCEL))
            TvButton(stringResource(if (reminded) R.string.common_save else R.string.live_reminder_set), onClick = { onSave(lead) }, icon = SlouchcatIcon.Bell.vector, kind = TvButtonKind.Primary, modifier = Modifier.testTag(ProgrammeKeys.SAVE))
            if (reminded) TvButton(stringResource(R.string.live_reminder_remove), onClick = onRemove, icon = SlouchcatIcon.Trash.vector, kind = TvButtonKind.Ghost, modifier = Modifier.testTag(ProgrammeKeys.REMOVE))
        }
    }
}

/** The round button «Einschalten» after the row of a running programme. */
@Composable
fun WatchAction(programme: LiveProgrammeBrief, onClick: () -> Unit, modifier: Modifier = Modifier) =
    IconAction(SlouchcatIcon.Play.vector, stringResource(R.string.live_channels_watch, programme.title), onClick = onClick, modifier = modifier)

/** Test tags of the details and the reminder dialog. */
object ProgrammeKeys {
    const val WATCH = "programme-watch"
    const val REMIND = "programme-remind"
    const val CHANNEL = "programme-channel"
    const val CLOSE = "programme-close"
    const val LEAD = "reminder-lead"
    const val CANCEL = "reminder-cancel"
    const val SAVE = "reminder-save"
    const val REMOVE = "reminder-remove"
}

private const val MINUTE = 60_000L
private const val MORE = 4
private const val HALF_TURN = 180f
