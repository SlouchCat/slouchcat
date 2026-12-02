package com.slouchcat.app.mobile.live

import android.content.res.Resources
import android.text.format.DateFormat
import android.text.format.DateUtils
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.slouchcat.app.mobile.audio.Choice
import com.slouchcat.app.mobile.media.MediaImage
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveProgrammeCard
import com.slouchcat.core.api.generated.models.LiveImageRef
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveProgrammeBrief
import com.slouchcat.core.api.generated.models.LiveProgrammeFlag
import com.slouchcat.core.api.generated.models.LiveReminderLead
import com.slouchcat.core.browse.live.LiveChannelStatus
import com.slouchcat.core.browse.live.LiveClock
import com.slouchcat.core.browse.live.LiveGuideMessage
import com.slouchcat.core.browse.live.ProgrammeTime
import com.slouchcat.core.browse.live.ReminderFailure
import com.slouchcat.core.browse.live.brief
import com.slouchcat.core.browse.live.minutesLeft
import com.slouchcat.core.browse.live.blocked
import com.slouchcat.core.browse.live.blocks
import com.slouchcat.core.browse.live.progressAt
import com.slouchcat.core.browse.live.statusAt
import com.slouchcat.core.browse.live.timeAt
import com.slouchcat.core.design.ButtonKind
import com.slouchcat.core.design.ListRow
import com.slouchcat.core.design.SectionTitle
import com.slouchcat.core.design.SheetActions
import com.slouchcat.core.design.SheetText
import com.slouchcat.core.design.SheetTitle
import com.slouchcat.core.design.SlouchcatButton
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatIconButton
import com.slouchcat.core.design.SlouchcatSheet
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatTokens
import com.slouchcat.core.design.SlouchcatType
import com.slouchcat.core.design.gutter
import com.slouchcat.core.media.ImageSet
import com.slouchcat.core.media.ImageSource
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.media.data.DEFAULT_REMINDER_LEAD
import com.slouchcat.core.media.data.LIVE_REMINDER_LEADS
import com.slouchcat.core.player.ServerPaths
import com.slouchcat.core.strings.R
import com.slouchcat.core.browse.live.LiveRecordMark
import com.slouchcat.core.browse.live.recordMark
import kotlinx.coroutines.delay
import okhttp3.HttpUrl
import java.time.Instant
import java.time.LocalDate
import java.util.Date

/*
 * What the pages of the programme guide of the phone app share (concept 28 stage 2, `14` 3.5,
 * 3.6, 3.13, 3.15, 4.2, 5.5; mockup `handy/js/pages.js` `hpPR`, `hpProgSheet`, `hpProgCard`, LD-05):
 * the clock of the pages, times and days in the device's format, the row of a programme, the sheet
 * of a programme with the actions the server allows (`actions`, rule 12), the sheet of the
 * reminder. No age rating anywhere (E-28-28 (A)).
 */

/** The clock and the zone of the live pages; tests bring fixed ones. */
val LocalLiveClock = staticCompositionLocalOf { LiveClock() }

/** Gives [clock] to the live pages below. */
@Composable
fun ProvideLiveClock(clock: LiveClock, content: @Composable () -> Unit) = CompositionLocalProvider(LocalLiveClock provides clock, content = content)

/** The time now for a page, again every [LIVE_TICK_MS] (the progress, «noch 12 Min.»). */
@Composable
fun rememberNow(): Long {
    val clock = LocalLiveClock.current
    val now by produceState(clock.now(), clock) {
        while (true) {
            delay(LIVE_TICK_MS)
            value = clock.now()
        }
    }
    return now
}

const val LIVE_TICK_MS = 30_000L

/** A time of day in the device's format («20:15» or «8:15 PM»), in the zone of the live clock. */
@Composable
fun clockText(ms: Long): String {
    val context = LocalContext.current
    val zone = LocalLiveClock.current.zone()
    return remember(ms, context, zone) {
        DateFormat.getTimeFormat(context).apply { timeZone = java.util.TimeZone.getTimeZone(zone) }.format(Date(ms))
    }
}

/** «20:15–21:45»; an unknown end shows the start alone («20:15 · Ende unbekannt»). */
@Composable
fun programmeRange(p: LiveProgrammeBrief): String {
    val stop = p.stop ?: return clockText(p.start) + stringResource(R.string.format_separator) + stringResource(R.string.live_epg_endUnknown)
    return stringResource(R.string.live_epg_range, clockText(p.start), clockText(stop))
}

/** «Heute», «Morgen» or the short date of the device («Mo., 30. Nov.») of [day]. */
@Composable
fun dayName(day: LocalDate): String {
    val clock = LocalLiveClock.current
    val today = clock.today()
    return when (day) {
        today -> stringResource(R.string.live_guide_today)
        today.plusDays(1) -> stringResource(R.string.live_guide_tomorrow)
        else -> {
            val context = LocalContext.current
            val ms = day.atStartOfDay(clock.zone()).toInstant().toEpochMilli() + NOON
            remember(day, context) {
                DateUtils.formatDateTime(
                    context,
                    ms,
                    DateUtils.FORMAT_SHOW_WEEKDAY or DateUtils.FORMAT_ABBREV_WEEKDAY or DateUtils.FORMAT_SHOW_DATE or DateUtils.FORMAT_NO_YEAR or DateUtils.FORMAT_ABBREV_MONTH,
                )
            }
        }
    }
}

/** The day of [ms] in the zone of the live clock. */
@Composable
fun dayOf(ms: Long): LocalDate = Instant.ofEpochMilli(ms).atZone(LocalLiveClock.current.zone()).toLocalDate()

/** «Heute, 20:15–21:45». */
@Composable
fun programmeWhen(p: LiveProgrammeBrief): String = stringResource(R.string.live_epg_when, dayName(dayOf(p.start)), programmeRange(p))

/** «Läuft · noch 64 Min.», «Vorbei», or the day and the length («Morgen · 90 Min.»). */
@Composable
fun programmeState(p: LiveProgrammeBrief, now: Long): String {
    val sep = stringResource(R.string.format_separator)
    return when (p.timeAt(now)) {
        ProgrammeTime.Running -> stringResource(R.string.live_epg_running) + (p.minutesLeft(now)?.let { sep + stringResource(R.string.live_epg_remaining, it.toString()) } ?: "")
        ProgrammeTime.Past -> stringResource(R.string.live_epg_ended)
        ProgrammeTime.Future -> dayName(dayOf(p.start)) + (p.stop?.let { sep + stringResource(R.string.live_epg_duration, ((it - p.start) / MINUTE_MS).toString()) } ?: "")
    }
}

/** «5 Min. vorher (Standard)», «zum Beginn». */
@Composable
fun leadText(lead: LiveReminderLead, standard: Boolean = false): String {
    val plain = if (lead == LiveReminderLead._0) stringResource(R.string.live_reminder_leadStart) else stringResource(R.string.live_reminder_leadMinutes, lead.value.toString())
    return if (standard && lead == DEFAULT_REMINDER_LEAD) stringResource(R.string.live_reminder_leadDefault, plain) else plain
}

/** The image of a programme through the own server (never the foreign host, `09` 9); empty without one. */
fun programmeImage(server: HttpUrl?, image: LiveImageRef?): ImageSet {
    if (image?.hash == null) return ImageSet.NONE
    val url = server?.let { ServerPaths.absolute(it, image.url) } ?: return ImageSet.NONE
    return ImageSet(listOf(ImageSource(url, PROGRAMME_IMAGE_WIDTH)))
}

/** The thin progress of a running programme (`ProgressBar` thin of `14` 4.2). */
@Composable
fun ProgrammeProgress(share: Float, modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    Box(modifier.fillMaxWidth().height(3.dp).clip(RoundedCornerShape(2.dp)).background(c.s3)) {
        Box(Modifier.fillMaxWidth(share.coerceIn(0.02f, 1f)).height(3.dp).background(c.accent))
    }
}

/** The text of a short message of the programme guide (a snackbar). */
fun Resources.liveGuideText(message: LiveGuideMessage): String = getString(
    when (message) {
        LiveGuideMessage.ReminderSaved -> R.string.live_reminder_saved
        LiveGuideMessage.ReminderRemoved -> R.string.live_reminder_removed
        LiveGuideMessage.NoEarlier -> R.string.live_guide_noEarlier
        LiveGuideMessage.NoLater -> R.string.live_guide_noLater
        is LiveGuideMessage.ReminderFailed -> when (message.why) {
            ReminderFailure.Past -> R.string.live_reminder_past
            ReminderFailure.NoEpg -> R.string.live_reminder_noEpg
            ReminderFailure.Limit -> R.string.live_reminder_limit
            ReminderFailure.Gone -> R.string.live_programme_gone
            ReminderFailure.Failed -> R.string.live_reminder_failed
        }
    },
)

/**
 * A row of a programme (`hp-pr`): start and end in a column, the channel (not on the channel's own
 * programme, [channel] `null`), title and episode title, the progress of a running one, «Neu» and
 * the genres; a past one on a quieter ground («Vorbei», text ≥ 8:1). A tap opens the details, a long
 * press and the button ⋯ the sheet of the programme ([onMenu]); a running one has «Einschalten»
 * ([onWatch]). [note]: a word after the title («Zeit geändert»).
 *
 * The status of [of] ([statusAt]: an outage only of what runs, a missing confirmation or a source
 * turned off also of what is to come): the sign and the word, the label says the whole line. Without
 * its confirmation or with its sources off the times stay, but nothing «runs». On the channel's own programme what is on by the clock stays marked all
 * the same (`14` 3.15), by «Jetzt» and the ground of the web's row of what is on.
 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
fun ProgrammeRow(
    programme: LiveProgrammeBrief,
    channel: LiveChannel?,
    server: HttpUrl?,
    onOpen: () -> Unit,
    modifier: Modifier = Modifier,
    onMenu: (() -> Unit)? = null,
    onWatch: (() -> Unit)? = null,
    genres: List<String> = emptyList(),
    note: String? = null,
    now: Long = rememberNow(),
    /** Whose status the row says, also where it does not name the channel: its head may be scrolled away. */
    of: LiveChannel? = channel,
) {
    val c = SlouchcatTheme.colors
    val time = programme.timeAt(now)
    val blocked = of?.blocked == true
    val runs = time == ProgrammeTime.Running && !blocked
    val onWithoutRunning = time == ProgrammeTime.Running && blocked && channel == null
    val status = of?.statusAt(time)
    val range = programmeRange(programme)
    val sep = stringResource(R.string.format_separator)
    val said = listOfNotNull(
        channel?.name,
        programme.title,
        programme.subtitle,
        range,
        note,
        programmeState(programme, now).takeIf { runs || time == ProgrammeTime.Past },
        stringResource(R.string.live_epg_now).takeIf { onWithoutRunning },
        status?.let { statusLine(it) },
    ).joinToString(", ")
    val menuLabel = stringResource(R.string.live_guide_actions, programme.title)
    Row(
        modifier
            .fillMaxWidth()
            .background(
                when {
                    time == ProgrammeTime.Past -> c.s1
                    onWithoutRunning -> SlouchcatTokens.Color.Live.Cell.Current
                    else -> c.bg
                },
            )
            .padding(end = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Row(
            Modifier
                .weight(1f)
                .heightIn(min = 64.dp)
                .combinedClickable(
                    role = Role.Button,
                    onClickLabel = stringResource(R.string.live_programme_details, programme.title),
                    onLongClickLabel = if (onMenu != null) menuLabel else null,
                    onLongClick = onMenu,
                    onClick = onOpen,
                )
                .semantics(mergeDescendants = true) { contentDescription = said }
                .padding(start = gutter(), top = 10.dp, bottom = 10.dp, end = 8.dp),
            horizontalArrangement = Arrangement.spacedBy(12.dp),
            verticalAlignment = Alignment.Top,
        ) {
            Column(Modifier.widthIn(min = ROW_TIME_WIDTH)) {
                Text(clockText(programme.start), style = SlouchcatType.label, color = c.tx, maxLines = 1)
                programme.stop?.let { Text(clockText(it), style = SlouchcatType.caption, color = c.tx2, maxLines = 1) }
            }
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                if (channel != null) {
                    Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                        ChannelLogo(channel, server, width = 28.dp)
                        Text(listOfNotNull(channel.number?.toString(), channel.name).joinToString(" "), style = SlouchcatType.caption, color = c.tx2, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                }
                Text(programme.title, style = SlouchcatType.rowTitle, color = c.tx, maxLines = 2, overflow = TextOverflow.Ellipsis)
                val second = listOfNotNull(programme.subtitle, note).joinToString(sep)
                if (second.isNotEmpty()) Text(second, style = SlouchcatType.caption, color = c.tx2, maxLines = 2, overflow = TextOverflow.Ellipsis)
                if (onWithoutRunning) Text(stringResource(R.string.live_epg_now), style = SlouchcatType.label, color = c.tx)
                if (status != null) StatusMark(status)
                if (runs) programme.progressAt(now)?.let { ProgrammeProgress(it, Modifier.padding(top = 4.dp)) }
                val meta = listOfNotNull(
                    stringResource(R.string.live_epg_ended).takeIf { time == ProgrammeTime.Past },
                    stringResource(R.string.live_epg_new).takeIf { programme.flags.orEmpty().contains(LiveProgrammeFlag.NEW) },
                ) + genres
                if (meta.isNotEmpty()) Text(meta.joinToString(sep), style = SlouchcatType.caption, color = c.tx2, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
        }
        if (onWatch != null && time == ProgrammeTime.Running) {
            SlouchcatIconButton(SlouchcatIcon.Play, stringResource(R.string.live_programme_watchLabel, programme.title, of?.name.orEmpty()), onClick = onWatch)
        }
        if (onMenu != null) SlouchcatIconButton(SlouchcatIcon.Dots, menuLabel, onClick = onMenu, tint = c.tx2)
    }
}

/**
 * A card of «Jetzt im Fernsehen» and «Gleich im Fernsehen» (`hpProgCard`): the picture of the
 * programme (through the server) or the logo of the channel on a calm plate, number and name,
 * title, «20:10–22:00» with the progress, or «ab 21:45».
 */
@Composable
fun ProgrammeCard(card: LiveProgrammeCard, server: HttpUrl?, onClick: () -> Unit, modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    val now = rememberNow()
    val shape = RoundedCornerShape(14.dp)
    val p = card.brief()
    val time = p.timeAt(now)
    val running = time == ProgrammeTime.Running
    val sep = stringResource(R.string.format_separator)
    val status = card.channel.statusAt(time)
    val line = listOfNotNull(
        listOfNotNull(card.channel.number?.toString(), card.channel.name).joinToString(" "),
        if (running) programmeRange(p) else stringResource(R.string.live_epg_from, clockText(p.start)),
        stringResource(R.string.live_channels_unavailable).takeIf { status == LiveChannelStatus.Disturbed },
    ).joinToString(sep)
    val blocking = status?.takeIf { it.blocks }
    val said = listOfNotNull(card.title, line, blocking?.let { statusLine(it) }, if (running) watchLabel(card.channel) else stringResource(R.string.live_programme_details, card.title)).joinToString(", ")
    Column(
        modifier
            .width(CARD_WIDTH)
            .clip(shape)
            .background(c.s1)
            .border(BorderStroke(1.dp, c.line), shape)
            .clickable(role = Role.Button, onClick = onClick)
            .semantics(mergeDescendants = true) { contentDescription = said },
    ) {
        Box(Modifier.fillMaxWidth().aspectRatio(16f / 9f).background(c.s2), contentAlignment = Alignment.Center) {
            val image = programmeImage(server, card.image)
            // The picture of a channel whose sources are off dims as its logo does (`14` 18).
            if (!image.isEmpty) MediaImage(image, card.title, Modifier.fillMaxSize().dimmed(dimsPicture(card.channel))) else ChannelLogo(card.channel, server, width = 72.dp)
            // Nothing «runs» on a channel that waits for its confirmation or whose sources are off: its times stay, below.
            if (running && blocking == null) p.progressAt(now)?.let { ProgrammeProgress(it, Modifier.align(Alignment.BottomStart).padding(8.dp)) }
        }
        Column(Modifier.padding(horizontal = 12.dp, vertical = 10.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(card.title, style = SlouchcatType.rowTitle, color = c.tx, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Text(line, style = SlouchcatType.caption, color = c.tx2, maxLines = 1, overflow = TextOverflow.Ellipsis)
            // Below: the end of the line above is the first thing to be cut off.
            if (blocking != null) BlockedLine(blocking)
        }
    }
}

/** What the sheet of a programme and the details can be asked to do. */
interface ProgrammeActions {
    fun onWatch(channel: LiveChannel)
    fun onDetails(ref: String)
    fun onChannelProgramme(channel: LiveChannel)
    fun onRemind(lead: LiveReminderLead)
    fun onForget()
    fun onRetry()

    /**
     * Stage 5: «Aufnehmen» (LD-01), «Aufnahme geplant» (LD-01 to change it), «Nimmt auf» and «Deine
     * Aufnahme ansehen» (LS-09) of [programme], as [LiveProgramme.recordMark] names it.
     */
    fun onRecord(programme: LiveProgramme, mark: LiveRecordMark) = Unit
}

/** The words of the record action of a programme; `null` when it offers none (no right, an older server). */
@Composable
fun recordMarkText(mark: LiveRecordMark): String? = when (mark) {
    LiveRecordMark.None -> null
    LiveRecordMark.Record -> stringResource(R.string.live_rec_record)
    is LiveRecordMark.Planned -> stringResource(R.string.live_rec_scheduled)
    is LiveRecordMark.Recording -> stringResource(R.string.live_rec_recording)
    is LiveRecordMark.Recorded -> stringResource(R.string.live_rec_watchMine)
}

/**
 * The sheet of a programme (mockup `hpProgSheet`, `14` 4.2 «langes Drücken»): title, channel and
 * time; «Einschalten» while it runs (`actions.watch`), «Details» ([details] `false` on the details
 * themselves), «Erinnern» or «Erinnerung ändern» (`actions.remind` or a reminder there, LD-05 in
 * the same sheet), «Senderprogramm»; «Schliessen». The programme as the server resolves it now; gone
 * from the data, the sheet says so.
 */
@Composable
fun ProgrammeSheet(
    state: Loadable<LiveProgramme>,
    lead: LiveReminderLead?,
    busy: Boolean,
    actions: ProgrammeActions,
    onClose: () -> Unit,
    details: Boolean = true,
    /** After «Erinnern», «Speichern» or «Erinnerung entfernen»: the sheet goes, the answer follows as a message. */
    onDone: () -> Unit = onClose,
) {
    var reminding by rememberSaveable { mutableStateOf(false) }
    val programme = (state as? Loadable.Ready)?.value
    if (reminding && programme != null) {
        ReminderSheet(
            programme = programme,
            lead = lead,
            onSave = {
                reminding = false
                actions.onRemind(it)
                onDone()
            },
            onRemove = {
                reminding = false
                actions.onForget()
                onDone()
            },
            onClose = { reminding = false },
        )
        return
    }
    val title = programme?.title ?: stringResource(R.string.live_programme_channelProgramme)
    SlouchcatSheet(title, onDismiss = onClose) {
        SheetTitle(title)
        when {
            programme != null -> {
                val p = programme.brief()
                SheetText(listOf(programme.channel.name, programmeWhen(p)).joinToString(stringResource(R.string.format_separator)))
                // The grid has room for the sign alone: here the words (an outage only of what runs).
                programme.channel.statusAt(p.timeAt(rememberNow()))?.let { Box(Modifier.padding(horizontal = gutter()).padding(bottom = 8.dp).testTag(ProgrammeKeys.STATUS)) { StatusLine(it) } }
                if (programme.actions.watch) {
                    ListRow(stringResource(R.string.live_reminder_switchOn), icon = SlouchcatIcon.Play, subtitle = programme.channel.name, onClick = {
                        onClose()
                        actions.onWatch(programme.channel)
                    }, modifier = Modifier.testTag(ProgrammeKeys.WATCH))
                }
                if (details) {
                    ListRow(stringResource(R.string.live_programme_open), icon = SlouchcatIcon.Info, subtitle = programme.subtitle, onClick = {
                        onClose()
                        actions.onDetails(programme.ref)
                    }, modifier = Modifier.testTag(ProgrammeKeys.DETAILS))
                }
                val reminded = programme.mine?.reminderId != null
                if (programme.actions.remind || reminded) {
                    ListRow(
                        stringResource(if (reminded) R.string.live_reminder_edit else R.string.live_reminder_set),
                        icon = SlouchcatIcon.Bell,
                        subtitle = lead?.let { leadText(it) },
                        onClick = { if (!busy) reminding = true },
                        modifier = Modifier.testTag(ProgrammeKeys.REMIND),
                    )
                }
                // Stage 5: the record action as the server names it (LS-04 «Aufnehmen» in the sheet of a programme).
                val mark = programme.recordMark()
                recordMarkText(mark)?.let { text ->
                    IconListRow(RecordingIcons.Record, text, onClick = {
                        onClose()
                        actions.onRecord(programme, mark)
                    }, modifier = Modifier.testTag(ProgrammeKeys.RECORD))
                }
                ListRow(stringResource(R.string.live_programme_channelProgramme), icon = SlouchcatIcon.List, subtitle = programme.channel.name, onClick = {
                    onClose()
                    actions.onChannelProgramme(programme.channel)
                }, modifier = Modifier.testTag(ProgrammeKeys.CHANNEL))
            }
            state is Loadable.Failed -> SheetText(stringResource(R.string.live_programme_gone))
            else -> com.slouchcat.app.mobile.common.LoadableContent(state, onRetry = actions::onRetry) {}
        }
        SheetActions {
            SlouchcatButton(stringResource(R.string.common_close), onClick = onClose, kind = ButtonKind.Ghost, modifier = Modifier.weight(1f).testTag(ProgrammeKeys.CLOSE))
        }
    }
}

/**
 * LD-05 «Erinnerung» (`14` 5.5, mockup LD-05): «Erinnern an ‹Titel›», the time and the channel, the
 * lead as a choice (zum Beginn · 5 (Standard) · 15 · 30 Min. vorher) with «Erinnerung um 20:10», the
 * way it comes; «Abbrechen», «Erinnern» or «Speichern», «Erinnerung entfernen» for one that is there.
 * [lead]: the lead of the reminder there, `null` for a new one.
 */
@Composable
fun ReminderSheet(programme: LiveProgramme, lead: LiveReminderLead?, onSave: (LiveReminderLead) -> Unit, onRemove: () -> Unit, onClose: () -> Unit) {
    val reminded = programme.mine?.reminderId != null
    var chosen by rememberSaveable { mutableIntStateOf(LIVE_REMINDER_LEADS.indexOf(lead ?: DEFAULT_REMINDER_LEAD).coerceAtLeast(0)) }
    val current = LIVE_REMINDER_LEADS[chosen]
    val title = stringResource(R.string.live_reminder_dialogTitle, programme.title)
    SlouchcatSheet(title, onDismiss = onClose) {
        SheetTitle(title)
        SheetText(listOf(programmeWhen(programme.brief()), programme.channel.name).joinToString(stringResource(R.string.format_separator)))
        val group = stringResource(R.string.live_reminder_lead)
        SectionTitle(group)
        Column(Modifier.fillMaxWidth().selectableGroup().semantics { contentDescription = group }) {
            LIVE_REMINDER_LEADS.forEachIndexed { index, option ->
                Box(Modifier.testTag(ProgrammeKeys.lead(option))) {
                    Choice(leadText(option, standard = true), selected = index == chosen) { chosen = index }
                }
            }
        }
        Column(Modifier.padding(top = 8.dp, bottom = 4.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            SheetText(stringResource(R.string.live_reminder_at, clockText(programme.start - current.value * MINUTE_MS)))
            SheetText(stringResource(R.string.live_reminder_way))
        }
        SheetActions {
            SlouchcatButton(stringResource(R.string.common_cancel), onClick = onClose, kind = ButtonKind.Ghost, modifier = Modifier.weight(1f).testTag(ProgrammeKeys.CANCEL))
            SlouchcatButton(
                stringResource(if (reminded) R.string.common_save else R.string.live_reminder_set),
                onClick = { onSave(current) },
                leadingIcon = SlouchcatIcon.Bell,
                modifier = Modifier.weight(1f).testTag(ProgrammeKeys.SAVE),
            )
        }
        if (reminded) {
            Box(Modifier.padding(horizontal = gutter())) {
                SlouchcatButton(stringResource(R.string.live_reminder_remove), onClick = onRemove, kind = ButtonKind.Danger, leadingIcon = SlouchcatIcon.Trash, block = true, modifier = Modifier.testTag(ProgrammeKeys.REMOVE))
            }
        }
    }
}

/** Test tags of the programme sheet, the details and the reminder sheet. */
object ProgrammeKeys {
    const val STATUS = "programme-status"
    const val WATCH = "programme-watch"
    const val DETAILS = "programme-details"
    const val REMIND = "programme-remind"
    const val CHANNEL = "programme-channel"
    const val RECORD = "programme-record"
    const val CLOSE = "programme-close"
    const val CANCEL = "reminder-cancel"
    const val SAVE = "reminder-save"
    const val REMOVE = "reminder-remove"

    fun lead(lead: LiveReminderLead) = "reminder-lead-${lead.value}"
}

internal const val MINUTE_MS = 60_000L

/** Noon of a day, so a date formats as that day in every zone of the device. */
private const val NOON = 12 * 60 * MINUTE_MS

/** The width of a programme image the app asks for. */
private const val PROGRAMME_IMAGE_WIDTH = 640

/** The width of the column of start and end in a programme row. */
private val ROW_TIME_WIDTH = 52.dp
