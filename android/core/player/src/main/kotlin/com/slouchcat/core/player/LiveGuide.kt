package com.slouchcat.core.player

import com.slouchcat.core.api.ApiCaller
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.SlouchcatApi
import com.slouchcat.core.api.generated.apis.LiveApi
import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveGuide
import com.slouchcat.core.api.generated.models.LiveProgramme
import com.slouchcat.core.api.generated.models.LiveProgrammeBrief
import okhttp3.Call
import okhttp3.HttpUrl
import java.net.URLEncoder
import java.time.Duration
import java.time.Instant
import java.time.ZoneId
import java.time.ZoneOffset
import java.time.ZonedDateTime
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle
import java.time.temporal.ChronoUnit
import java.util.Locale

/*
 * Programme data on the device (concept 31, 11.5 and 13; package 6), shared by the TV and the phone
 * app: loading the guide, the half hours of its grid, now and next with progress, the address of a
 * logo. The server stores and answers UTC; the device shows every time in its own zone, so summer
 * and winter time need no special case (K31-F-43). Nothing here fetches programme data on a change
 * of channel (K31-F-44): the list brings now and next, the guide loads only when it opens.
 */

/** `getLiveGuide`: the programmes of the channels the profile may watch, from [from] for [hours] (1 to 24). */
fun interface LiveGuideSource {
    suspend fun load(from: Instant, hours: Int): ApiResult<LiveGuide>
}

class ApiLiveGuide(private val api: ApiCaller, private val http: Call.Factory, private val server: () -> HttpUrl?) : LiveGuideSource {
    override suspend fun load(from: Instant, hours: Int): ApiResult<LiveGuide> {
        val base = server() ?: return ApiResult.SignedOut
        return api.call("livetv") { SlouchcatApi.create(::LiveApi, base, http).getLiveGuide(from.atOffset(ZoneOffset.UTC), hours) }
    }
}

/**
 * The address of the logo of [channel] (`getLiveChannelLogo?v=logoVersion`), loaded by the app's
 * image loader over its one HTTP client (the same headers, the same gate). The version in the
 * address makes the cache hold it until the logo changes. `null`: the channel has no logo and the
 * screen shows number and name only.
 */
fun liveLogoUrl(server: HttpUrl?, channel: LiveChannel): String? {
    val version = channel.logoVersion?.takeIf { it.isNotBlank() } ?: return null
    server ?: return null
    return ServerPaths.absolute(server, "/api/v1/live/channels/${channel.id}/logo?v=" + URLEncoder.encode(version, Charsets.UTF_8.name()))
}

/** What runs on a channel at a moment, and what follows (13.4). */
data class LiveNowNext(
    val now: LiveProgrammeBrief?,
    val next: LiveProgrammeBrief?,
    /** How much of [now] has run, 0..1; `null` without [now]. */
    val progress: Float?,
) {
    /** Neither now nor next: «Keine Programmdaten». */
    val empty: Boolean get() = now == null && next == null

    companion object {
        /**
         * Now and next of [channel] at [at]. A programme that ended while the list is shown gives
         * way: «Danach» becomes «Jetzt», and what follows it is not known until the list loads
         * again at the boundary ([LiveListRefresh]). A programme that has not begun yet is only «Danach».
         */
        fun of(channel: LiveChannel, at: Instant): LiveNowNext = of(channel.now, channel.next, at)

        fun of(now: LiveProgrammeBrief?, next: LiveProgrammeBrief?, at: Instant): LiveNowNext {
            val known = listOfNotNull(now, next).filter { it.end.toInstant() > at }.sortedBy { it.start.toInstant() }
            val running = known.firstOrNull { it.start.toInstant() <= at }
            val following = known.firstOrNull { it !== running && it.start.toInstant() > at }
            return LiveNowNext(running, following, running?.let { progress(it.start.toInstant(), it.end.toInstant(), at) })
        }

        /** The share of [start]..[end] that has run at [at], 0..1. */
        fun progress(start: Instant, end: Instant, at: Instant): Float {
            val length = Duration.between(start, end).toMillis()
            if (length <= 0) return 1f
            return (Duration.between(start, at).toMillis().toFloat() / length).coerceIn(0f, 1f)
        }
    }
}

/** The time grid of the guide: columns of half an hour. How far it reaches says [LiveGuideAxis]. */
object LiveGuideTimes {
    val SLOT: Duration = Duration.ofMinutes(30)

    /** The guide reaches this far ahead when the server does not name how far its data reach (`dataUntil`). */
    const val MAX_HOURS = 24

    /**
     * The half hour that holds [at] on the clock of [zone]: 14:47 is 14:30. A zone with an odd
     * offset (+5:45) still starts at a full or half hour of its own clock.
     */
    fun slotStart(at: Instant, zone: ZoneId): Instant {
        val local = ZonedDateTime.ofInstant(at, zone)
        // Truncating keeps the offset of [at]: in the hour the clock repeats (back to winter time) the right one of the two.
        val hour = local.truncatedTo(ChronoUnit.HOURS)
        return (if (local.minute >= SLOT.toMinutes()) hour.plus(SLOT) else hour).toInstant()
    }

    /**
     * The columns from [from] up to [until], each half an hour of real time. Their labels come
     * from the clock of the device: when it is put back, 02:00 and 02:30 show twice; when it is
     * put forward, 02:00 is missing.
     */
    fun slots(from: Instant, until: Instant): List<Instant> = generateSequence(from) { it.plus(SLOT) }.takeWhile { it < until }.toList()

    /** [start]..[end] cut at the full hours counted from [from]: the pieces of a placeholder ([LiveGuideCellKind.Loading]). */
    fun hours(start: Instant, end: Instant, from: Instant): List<Pair<Instant, Instant>> {
        val hour = Duration.ofHours(1)
        val first = from.plus(hour.multipliedBy(Math.floorDiv(Duration.between(from, start).toMillis(), hour.toMillis())))
        return generateSequence(first) { it.plus(hour) }.takeWhile { it < end }.map { maxOf(it, start) to minOf(it.plus(hour), end) }.toList()
    }

    /**
     * The start of the [visible] columns of a window [from]..[end] that shows the time [cursor]:
     * unchanged while the cursor is in view ([current]); else the column of the cursor second from
     * the left (so what came before stays in sight), never before [from] nor beyond [end].
     */
    fun viewport(current: Instant, cursor: Instant, from: Instant, end: Instant, visible: Int): Instant {
        val shown = SLOT.multipliedBy(visible.toLong())
        val last = maxOf(from, end.minus(shown))
        if (cursor >= current && cursor < current.plus(shown) && current >= from && current <= last) return current
        val column = from.plus(SLOT.multipliedBy(Duration.between(from, cursor).toMillis().coerceAtLeast(0) / SLOT.toMillis()))
        val start = if (cursor < current) column else column.minus(SLOT)
        return start.coerceIn(from, last)
    }

    /** Minutes from [from] to [at] (negative before it): the place on the time axis. */
    fun minutes(from: Instant, at: Instant): Float = Duration.between(from, at).toMillis() / MILLIS_PER_MINUTE

    /** «14:30» or "2:30 PM": a time of the guide on the clock of [zone]. */
    fun time(at: Instant, zone: ZoneId, locale: Locale): String =
        DateTimeFormatter.ofLocalizedTime(FormatStyle.SHORT).withLocale(locale).format(at.atZone(zone))

    /** The day of [at] in [zone] when it is not the day of [today] («12.12.26»), else `null`. */
    fun otherDay(at: Instant, today: Instant, zone: ZoneId, locale: Locale): String? {
        val day = at.atZone(zone).toLocalDate()
        if (day == today.atZone(zone).toLocalDate()) return null
        return DateTimeFormatter.ofLocalizedDate(FormatStyle.SHORT).withLocale(locale).format(day)
    }

    private const val MILLIS_PER_MINUTE = 60_000f
}

/** A cell of a row of the guide: a programme, or what stands in its place ([kind]). */
data class LiveGuideCell(
    val start: Instant,
    val end: Instant,
    val programme: LiveProgramme?,
    val kind: LiveGuideCellKind = if (programme != null) LiveGuideCellKind.Programme else LiveGuideCellKind.Gap,
) {
    fun holds(at: Instant): Boolean = start <= at && at < end

    /**
     * Whether «Aufnehmen» has something to order here at [now] (C-1 of the review of the guide): a
     * programme that has not ended, or an empty cell that holds [now]. An order without a programme
     * records from now on, whatever time the cell stands at, so an empty cell elsewhere has none.
     */
    fun recordable(now: Instant): Boolean = when {
        programme != null -> end > now
        kind == LiveGuideCellKind.Loading -> false
        else -> holds(now)
    }
}

/** A row of the guide: the cells of a channel from the start of the axis to its end ([liveGuideCells]). */
data class LiveGuideRow(val channel: LiveChannel, val cells: List<LiveGuideCell>) {
    /** The channel has no programme in the window: «Keine Programmdaten». */
    val noData: Boolean get() = cells.none { it.programme != null }

    /** The index of the cell that holds [at], else of the last one before it (the first one before all). */
    fun cellAt(at: Instant): Int = cells.indexOfLast { it.start <= at }.coerceAtLeast(0)
}

/**
 * The programmes loaded so far for the window [from] until [until], one stretch without holes: the
 * guide of the TV until it loads by [LiveGuideLoader]. The guide loads in pieces
 * ([plus]); a programme that overlaps two pieces comes twice and is kept once (by its start).
 */
data class LiveGuideData(val from: Instant, val until: Instant, val programmes: Map<Long, List<LiveProgramme>> = emptyMap()) {
    /** No channel has a programme in the window: «Keine Programmdaten». */
    val empty: Boolean get() = programmes.values.all { it.isEmpty() }

    /** The answer of `getLiveGuide` for the piece up to [until]. */
    fun plus(guide: LiveGuide, until: Instant): LiveGuideData {
        val merged = programmes.toMutableMap()
        for (channel in guide.channels) {
            val kept = (merged[channel.id].orEmpty() + channel.programmes).associateBy { it.start.toInstant() }.values
            merged[channel.id] = kept.sortedBy { it.start.toInstant() }
        }
        return copy(until = maxOf(this.until, until), programmes = merged)
    }

    /** The rows of [channels] in their order, each from [from] to [until]. */
    fun rows(channels: List<LiveChannel>): List<LiveGuideRow> =
        LiveGuideRows(channels, if (from < until) listOf(LiveGuidePart(from, until, loaded = true)) else emptyList()) { programmes[it].orEmpty() }
}
