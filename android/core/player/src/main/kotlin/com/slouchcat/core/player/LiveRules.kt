package com.slouchcat.core.player

import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.PlaybackCapabilities

/**
 * The fixed values of live TV in the apps (concept 28 `05` 5.3, `14` 4.8 and 4.11, `16` Matrix F).
 * None of them is measured on a device yet (M-4, M-7; plan stage 1a R-5): they are the defaults of
 * the concept and stay constants with their source, so a test reads them value by value (AK-L-088).
 */
object LiveRules {
    /**
     * The load control of Media3 1.11.1 is its default: start after 1000 ms, after a stall 2000 ms,
     * buffer up to 50 s (`05` 5.3, Nachprüfung Nr. 16). The apps set **no** own `LoadControl`; a
     * smaller start buffer (500 ms) comes only when M-4 shows it is needed.
     */
    const val MEDIA3_START_BUFFER_MS = 1_000
    const val MEDIA3_REBUFFER_MS = 2_000
    const val MEDIA3_MAX_BUFFER_MS = 50_000

    /** `LiveConfiguration`: no catching up by playing faster, no falling behind by playing slower (`05` 5.3). */
    const val MEDIA3_MIN_SPEED = 1.0f
    const val MEDIA3_MAX_SPEED = 1.0f

    /** The heartbeat when the server names none (`LiveSession.heartbeatSeconds` is always 10). */
    const val HEARTBEAT_S = 10

    /**
     * While the session starts, the client asks the heartbeat for «live» this often: the playlist
     * loads only once an answer reports it (`createLiveSession`). The server takes 0.5 heartbeats a
     * second with a burst of 3 (`server/internal/live/session.go`).
     */
    const val STARTING_POLL_MS = 2_000L

    /** In the background the player pauses; after this the app ends the session (`05` 5.3, `14` 4.5). */
    const val BACKGROUND_END_MS = 30_000L

    /** The calm loading sign comes only after this (no flicker on a fast start, `14` 4.11). */
    const val SPINNER_MS = 500L

    /** «Dauert länger als üblich …» and the reason of the server after this (`14` 4.11). */
    const val SLOW_MS = 3_000L

    /** The banner of the channel after a switch and on Info (`14` 4.10). */
    const val BANNER_MS = 5_000L

    /** A number entry switches after this without a further digit (`14` 4.8, proposal of the concept). */
    const val NUMBER_COMMIT_MS = 2_000L

    /** «Kein Sender mit Nummer …» stays this long. */
    const val NUMBER_ERROR_MS = 2_000L

    /** At most this many digits (`14` 6.7). */
    const val NUMBER_DIGITS = 4

    /**
     * Tunes the client sends: one a second with a burst of five, as the server takes them per profile
     * (`04` 14.4, `session.go` tunePerSecond, tuneBurst). Faster presses show the banner of the chosen
     * channel at once and tune only the last (`14` 4.8).
     */
    const val TUNES_PER_SECOND = 1.0
    const val TUNE_BURST = 5

    /** Engine failures of one tune the controller answers by loading the playlist again. */
    const val RELOADS_PER_TUNE = 3

    /** Video codecs Media3 reads in TS segments (H.264, H.265, H.262; `16` Matrix C). */
    val TS_VIDEO = listOf("h264", "hevc", "mpeg2video")

    /** Audio codecs Media3 reads in TS segments (ADTS and LATM AAC, MPEG audio, AC-3, E-AC-3, DTS; `16` Matrix D). */
    val TS_AUDIO = listOf("aac", "aac_latm", "mp3", "mp2", "ac3", "eac3", "dts")

    /** Subtitles Media3 reads in TS: DVB subtitles (`16` Matrix E; teletext has no reader in Media3). */
    val TS_SUBTITLES = listOf("dvb_subtitle")

    /** The MIME type of a decoder of MPEG-1/2 Layer II (Media3 `MimeTypes.AUDIO_MPEG_L2`). */
    const val MP2_MIME = "audio/mpeg-L2"

    /**
     * What the player plays **in TS segments** (T-14: a capability of its own for live TV, never the
     * one of the file playback): the video codecs of [TS_VIDEO] the device decodes, the audio of
     * [CapabilityRules.build] that Media3 reads in TS plus AAC-LATM (the AAC decoder plays it) and MP2
     * (only with a Layer II decoder: an assumption until M-7), DVB subtitles, interlaced video shown by
     * the decoder (`interlacedOk`), HLS through Media3 (`mse`), the container `ts`. [setting] and
     * [narrowing] act as for a file.
     */
    fun capabilities(facts: DeviceFacts, setting: AudioSetting = AudioSetting.Auto, narrowing: Narrowing = Narrowing()): PlaybackCapabilities {
        val base = CapabilityRules.build(facts, setting, narrowing)
        val video = base.video.filter { it in TS_VIDEO }
        val reported = base.audio.toSet()
        val mp2 = facts.decoders.any { it.mime.equals(MP2_MIME, ignoreCase = true) } && setting !is AudioSetting.Manual
        val audio = TS_AUDIO.filter { codec ->
            when (codec) {
                "aac_latm" -> "aac" in reported
                "mp2" -> mp2
                else -> codec in reported
            }
        } - narrowing.audio
        return base.copy(
            video = video,
            audio = audio,
            containers = listOf("ts"),
            selectsTracks = null,
            subtitles = TS_SUBTITLES,
            interlacedOk = true,
            hdr = base.hdr == true && "hevc" in video,
        )
    }

    /**
     * The next channel of [list] after [currentId] in [direction] (+1 next, -1 previous), as a ring:
     * past the end it starts again («Wieder am Anfang», [ZapStep.wrapped]). A current channel not in
     * the list starts at its beginning. `null` for an empty list.
     */
    fun step(list: List<LiveChannel>, currentId: Long?, direction: Int): ZapStep? {
        if (list.isEmpty()) return null
        val index = list.indexOfFirst { it.id == currentId }
        if (index < 0) return ZapStep(if (direction >= 0) list.first() else list.last(), wrapped = false)
        val next = index + direction.coerceIn(-1, 1)
        return when {
            next >= list.size -> ZapStep(list.first(), wrapped = true)
            next < 0 -> ZapStep(list.last(), wrapped = true)
            else -> ZapStep(list[next], wrapped = false)
        }
    }

    /** The loading picture of a switch after [elapsedMs] without a picture (`14` 4.11). */
    fun loading(elapsedMs: Long): LiveLoading = when {
        elapsedMs < SPINNER_MS -> LiveLoading.Quiet
        elapsedMs < SLOW_MS -> LiveLoading.Spinner
        else -> LiveLoading.Slow
    }
}

/** One step of the zap ring; [wrapped]: it went past the end or the beginning of the list. */
data class ZapStep(val channel: LiveChannel, val wrapped: Boolean)

/** What a switch shows while no picture is there. */
enum class LiveLoading {
    /** Black only, the banner of the new channel (the first half second). */
    Quiet,

    /** The calm loading sign «… wird geladen». */
    Spinner,

    /** «Dauert länger als üblich …» with the reason of the server. */
    Slow,
}

/**
 * The digits typed for a channel number (`14` 6.7 `ChannelNumberEntry`, TV): up to
 * [LiveRules.NUMBER_DIGITS] digits. [complete]: no longer number of [numbers] begins with them, so
 * the switch comes at once; else after [LiveRules.NUMBER_COMMIT_MS] or with OK.
 */
data class NumberEntry(val digits: String = "") {
    val active: Boolean get() = digits.isNotEmpty()

    val number: Int? get() = digits.toIntOrNull()

    /** [digit] added; past the maximum the entry starts again with it. */
    fun add(digit: Int): NumberEntry {
        val d = digit.coerceIn(0, 9).toString()
        return NumberEntry(if (digits.length >= LiveRules.NUMBER_DIGITS) d else digits + d)
    }

    fun complete(numbers: Collection<Int>): Boolean {
        if (digits.length >= LiveRules.NUMBER_DIGITS) return true
        val typed = number ?: return false
        return numbers.none { it != typed && it.toString().startsWith(digits) }
    }

    /** The channel whose number is the entry so far (the preview «12 · 3sat»), `null` when none. */
    fun match(channels: List<LiveChannel>): LiveChannel? = number?.let { n -> channels.firstOrNull { it.number == n } }
}

/**
 * The tunes the client may send (a token bucket: [perSecond], [burst]), so fast presses never meet
 * the server's 429. [waitMs] says how long until the next one may go; [take] spends one.
 */
class TuneBucket(
    private val clock: () -> Long,
    private val perSecond: Double = LiveRules.TUNES_PER_SECOND,
    private val burst: Int = LiveRules.TUNE_BURST,
) {
    private var tokens = burst.toDouble()
    private var at = Long.MIN_VALUE

    private fun refill() {
        val now = clock()
        if (at != Long.MIN_VALUE) tokens = minOf(burst.toDouble(), tokens + (now - at) * perSecond / 1000.0)
        at = now
    }

    fun waitMs(): Long {
        refill()
        return if (tokens >= 1.0) 0 else kotlin.math.ceil((1.0 - tokens) * 1000.0 / perSecond).toLong()
    }

    fun take() {
        refill()
        tokens = (tokens - 1.0).coerceAtLeast(0.0)
    }
}
