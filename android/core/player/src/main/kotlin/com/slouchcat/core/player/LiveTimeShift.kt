package com.slouchcat.core.player

import android.content.Context
import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.booleanPreferencesKey
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.preferencesDataStore
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.LiveDecision
import com.slouchcat.core.api.generated.models.LiveHeartbeat
import com.slouchcat.core.api.generated.models.LiveSession
import com.slouchcat.core.api.generated.models.LiveSessionActions
import com.slouchcat.core.api.generated.models.LiveSessionState
import com.slouchcat.core.api.generated.models.LiveTimeshift
import com.slouchcat.core.api.generated.models.LiveTimeshiftMinutes
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.launch
import kotlin.math.abs

/*
 * The personal time shift of the apps (concept 28 stage 4: `10`, `14` 4.6 to 4.8 and 5.10, `16`
 * Matrix F; contract 1.51.0): pause, back, forward and «Zurück zu Live» in the viewer's own session
 * buffer. The server decides whether there is one (rule 12): without `timeshift.enabled` and
 * `actions.pause` nothing here does anything, and a server before 1.51.0 names no `timeshift` at all,
 * so the player stays as it was. On the original path a jump is a seek of Media3 inside the list; a
 * transcoded session lists only what its transcode made, so a jump outside it is `seekLiveSession`
 * and the list is loaded again (`05` 4.5, W-1). The web player does the same (`timeShift.ts`).
 */

/** The window of the live list Media3 plays, in Unix ms (`Window.windowStartTimeMs`, `16` Matrix F). */
data class LiveWindow(val startMs: Long, val endMs: Long, val positionMs: Long)

/**
 * What the time shift needs of the engine beyond [PlayerEngine]; [Media3Engine] has it. An engine
 * without it (a test of stage 1a) offers no time shift: the controller never asks.
 */
interface LiveTimeline {
    /** The window of the loaded live list with its program date-time; `null` before one or without. */
    fun liveWindow(): LiveWindow?

    /** Plays from [dateMs] when the loaded list holds it; `false` else (nothing happens). */
    fun seekToDate(dateMs: Long): Boolean

    /** Plays at the live edge: Media3's default position of the window. */
    fun seekToLiveEdge()

    /**
     * With [on], Media3's «behind the live window» is told on [windowLeft] (with the number of the
     * load) instead of going on at the live edge: the controller goes on at the window's start
     * (`10` 3.3, `05` 5.3). Without it the live edge, as in stage 1a.
     */
    fun setTimeShift(on: Boolean)

    val windowLeft: Flow<Long>
}

/** Where playback stands in the session buffer; Unix ms. */
data class LivePosition(
    /** The rewind limit: the own tuning, later the end of the longest time shift or the cap. */
    val startMs: Long,
    /** What would play now without any pause or jump. */
    val liveMs: Long,
    val positionMs: Long,
    /** Milliseconds behind live; 0 at live. */
    val behindMs: Long,
    /** The limit is no longer the own tuning: the longest time shift or the cap moved it («ab 18:41 (höchstens 2 Std.)»). */
    val moved: Boolean,
) {
    val atLive: Boolean get() = behindMs == 0L
}

/** Why the player offers no time shift although the server knows it (`14` 4.7). */
enum class LiveShiftRefusal {
    /** Without the right «Timeshift»: «Anhalten und Zurückspulen sind für dieses Profil nicht freigegeben.» */
    NoRight,

    /** Switched off, no room, the location missing, the buffer ended: «Zurückspulen ist gerade nicht möglich.» */
    Unavailable,
}

/** The time shift of the tune as the player draws it; changes come through [LiveController.state]. */
data class LiveShift(
    /** The session has its own buffer and the server lets the player pause and seek. */
    val enabled: Boolean = false,
    /** Why there is none; `null` with one, and on a server before 1.51.0 (no time shift there at all). */
    val refusal: LiveShiftRefusal? = null,
    /** The longest time shift of the server in minutes («höchstens 2 Std.»); `null` when not named. */
    val maxMinutes: Int? = null,
    /** The viewer paused (the buffer keeps recording). */
    val paused: Boolean = false,
    /** A jump the server still has to answer (a transcoded session): its target. */
    val seekingMs: Long? = null,
)

/** A hint of the time shift (a toast of the app, `14` 4.7). */
sealed interface LiveShiftMessage {
    /**
     * The cap over all buffers shortened this one (heartbeat notice `timeshift_shortened`):
     * «Der Zeitversatz wurde gekürzt: zurück bis 19:52.» with the new limit [atMs], once per limit.
     */
    data class Shortened(val atMs: Long) : LiveShiftMessage

    /** The position fell out of the window: «Die älteste Minute ist weggefallen. Weiter ab 18:41.» */
    data class OldestGone(val atMs: Long) : LiveShiftMessage

    /** The buffer ended or a jump failed, live plays on: «Zurückspulen ist gerade nicht möglich.» */
    data object Unavailable : LiveShiftMessage

    /** The session ended while paused; playing on tuned in anew: «Die Wiedergabe war zu lange angehalten …». */
    data object PausedTooLong : LiveShiftMessage

    /** Pause or a jump without a buffer: the sentence of [refusal] (`14` 4.7). */
    data class Refused(val refusal: LiveShiftRefusal) : LiveShiftMessage
}

/** Where a jump ended. */
enum class LiveSeekEnd { Start, Inside, Live }

/** The fixed values of the time shift in the apps (`14` 4.6 to 4.8, `10` 3 and 6; the web player has the same). */
object LiveShiftRules {
    /** Closer to live than this is live; a jump this close goes to the live edge. */
    const val LIVE_SNAP_MS = 3_000L

    /** Into the window, so its first segment certainly holds the position. */
    const val WINDOW_INSET_MS = 100L

    /** The window moves in pieces of about a minute (`10` 3.1): the limit moved by this is no longer the tuning. */
    const val MOVED_MS = 30_000L

    /** A distance to live that differs less than this is the same one (no 12:30, 12:29, 12:30). */
    const val STEADY_MS = 900L

    /** Jumps of a transcoded session closer together than this are one. */
    const val JUMP_SETTLE_MS = 500L

    /** The server takes two jumps in ten seconds; without `Retry-After` the next one waits this long. */
    const val JUMP_RETRY_MS = 5_000L

    /** A transcode ends after 60 s without a request (`10` 6): past this a paused one goes on with a jump. */
    const val CONVERSION_PAUSE_MS = 30_000L

    /** The question before a switch from this far behind live, or paused (E-28-38 (B)). */
    const val ASK_BEHIND_MS = 60_000L

    /** The same choice once more within this switches (`14` 4.8). */
    const val PRESS_AGAIN_MS = 3_000L

    /** Whether the session has its own buffer and the player may pause and seek. */
    fun canShift(session: LiveSession?): Boolean = session?.timeshift?.enabled == true && session.actions?.pause == true

    /**
     * Why [session] offers no time shift; `null` when it does and when the server names none (an
     * older server: nothing changes there, `16`, W-5).
     */
    fun refusal(session: LiveSession?): LiveShiftRefusal? {
        val shift = session?.timeshift ?: return null
        if (canShift(session)) return null
        return if (!shift.enabled && shift.reason == LiveTimeshift.Reason.NO_RIGHT) LiveShiftRefusal.NoRight else LiveShiftRefusal.Unavailable
    }

    /** The shift of a new answer of the server, paused or not. */
    fun shiftOf(session: LiveSession?, paused: Boolean = false): LiveShift = LiveShift(
        enabled = canShift(session),
        refusal = refusal(session),
        maxMinutes = session?.timeshift?.maxMinutes?.takeIf { it != LiveTimeshiftMinutes.UNKNOWN_DEFAULT_OPEN_API }?.value,
        paused = paused && canShift(session),
    )
}

/**
 * The time shift of one [LiveController]: the position from Media3's window and the clock, pause,
 * jumps, «Live», the window of the heartbeat and its notices, the end of a buffer. Lives on the
 * controller's thread (the main thread in the app, the test's scheduler in a test).
 */
internal class LiveTimeShift(private val host: Host) {
    interface Host {
        val scope: CoroutineScope
        val timeline: LiveTimeline?
        val engine: PlayerEngine
        fun now(): Long
        fun state(): LiveState
        fun update(change: (LiveState) -> LiveState)
        fun message(message: LiveShiftMessage)

        /** `seekLiveSession` of the current session. */
        suspend fun seek(positionDateTime: Long): ApiResult<LiveSession>

        /** Plays a new answer of the session (a jump): its list is loaded again at its start position. */
        fun accept(session: LiveSession)

        /** Loads the list of the session again at the live edge ([atStart]: at the window's start). */
        fun reload(atStart: Boolean)

        /** Asks the server about the session now. */
        fun beat()

        /** Opens a new session for the channel: the old one ended while paused. */
        fun reopen()
    }

    /** Live was at `date` when the clock read `at`; from there it moves on with the clock. */
    private var anchorDate = 0L
    private var anchorAt = 0L
    private var anchored = false
    private var steadyBehind = 0L

    /** The rewind limit of the own tuning. */
    private var tunedAt: Long? = null
    private var pausedAt = 0L

    /** A heartbeat of this tune named the window: from now on none means no buffer. */
    private var windowSeen = false
    private var toldWindow: Long? = null

    /** The session ended while paused (longest time shift + 15 minutes); resuming tunes in anew. */
    var expired = false
        private set

    /** The window left the paused position behind; said when playback goes on. */
    private var leftWindow = false
    private var jumpTimer: Job? = null

    /** A jump of a transcoded session waits for its answer. */
    private var jumping = false

    /** The jump's target has not reached the server yet. */
    private var jumpOpen = false

    /** The jump goes to live: where it lands is live. */
    private var jumpToLive = false

    val enabled: Boolean get() = host.state().shift.enabled

    private val converted: Boolean
        get() = host.state().session?.decision?.path.let { it != null && it != LiveDecision.Path.ORIGINAL }

    /** A new tune or a new answer: a new buffer, at live. */
    fun reset() {
        cancelJump()
        anchored = false
        tunedAt = null
        windowSeen = false
        toldWindow = null
        expired = false
        leftWindow = false
        jumpToLive = false
        host.update { it.copy(shift = it.shift.copy(paused = false, seekingMs = null)) }
    }

    /** Where playback is; `null` without a buffer or before the first picture. */
    fun position(): LivePosition? {
        val state = host.state()
        val session = state.session
        if (!state.shift.enabled || session == null || !state.picture && state.shift.seekingMs == null) return null
        val window = host.timeline?.liveWindow()
        val at = state.shift.seekingMs ?: window?.positionMs ?: return null
        val now = host.now()
        if (!anchored || at > anchorDate + (now - anchorAt)) {
            anchorDate = at
            anchorAt = now
            anchored = true
        }
        val live = anchorDate + (now - anchorAt)
        // A transcoded session lists only what its transcode made: only the server knows its limit.
        val listed = if (converted) null else window?.startMs
        val limits = listOfNotNull(session.timeshift?.windowStart, listed)
        val start = minOf(live, limits.maxOrNull() ?: at)
        val tuned = tunedAt ?: (session.timeshift?.windowStart ?: start).also { tunedAt = it }
        val moved = start - tuned >= LiveShiftRules.MOVED_MS
        val position = maxOf(start, at)
        val paused = state.shift.paused
        if (live - position < LiveShiftRules.LIVE_SNAP_MS && !paused) return LivePosition(start, live, live, 0, moved)
        // While it plays the distance is constant; the clocks of Media3 and of the app differ by a
        // hair, which must not turn 12:30 into 12:29 and back (a screen reader would say each turn).
        if (paused || abs(live - position - steadyBehind) >= LiveShiftRules.STEADY_MS) steadyBehind = live - position
        return LivePosition(start, live, position, steadyBehind, moved)
    }

    /** Whether playback goes on from the buffer although the source is gone (paused or behind live). */
    val playsFromBuffer: Boolean get() = host.state().shift.paused || (position()?.behindMs ?: 0) > 0

    /** Whether a switch away asks first (LD-10): paused, or at least a minute behind live. */
    fun shifted(): Boolean = enabled && (host.state().shift.paused || (position()?.behindMs ?: 0) >= LiveShiftRules.ASK_BEHIND_MS)

    /** The pause key, the button: pause or play on. `false` when the player offers no time shift. */
    fun toggle(): Boolean {
        if (!enabled) return false
        if (host.state().shift.paused) resume() else pause()
        return true
    }

    private fun pause() {
        position()
        pausedAt = host.now()
        // At once, not with Media3's event a moment later: a second press would pause again.
        host.update { it.copy(wantsToPlay = false, shift = it.shift.copy(paused = true)) }
        host.engine.pause()
    }

    /** Plays on; the wish is known at once, so a list loaded right after it plays as well. */
    private fun play() {
        host.update { it.copy(wantsToPlay = true) }
        host.engine.play()
    }

    /** Media3 stopped wanting to play (a headphone, the media session) while the page is in front. */
    fun onPausedOutside() {
        val state = host.state()
        if (!enabled || state.shift.paused || state.error != null) return
        position()
        pausedAt = host.now()
        host.update { it.copy(shift = it.shift.copy(paused = true)) }
    }

    /** Media3 wants to play again (its own key): play on as [toggle] does. */
    fun onPlayOutside() {
        if (host.state().shift.paused) resume()
    }

    private fun resume() {
        val at = position()
        host.update { it.copy(shift = it.shift.copy(paused = false)) }
        if (expired) {
            reset()
            host.message(LiveShiftMessage.PausedTooLong)
            host.reopen()
            return
        }
        val raw = host.timeline?.liveWindow()?.positionMs ?: Long.MAX_VALUE
        val left = leftWindow || at != null && raw < at.startMs
        leftWindow = false
        if (at != null && left) host.message(LiveShiftMessage.OldestGone(at.startMs))
        play()
        if (at != null && converted && host.now() - pausedAt >= LiveShiftRules.CONVERSION_PAUSE_MS) {
            jump(at.positionMs, 0)
            return
        }
        if (at != null && left) go(at.startMs)
    }

    /** Back (negative) or forward by [seconds]; where it ended, `null` without a position. */
    fun seekBy(seconds: Int): LiveSeekEnd? {
        val at = position() ?: return null
        return seekTo(at.positionMs + seconds * MS_PER_S)
    }

    fun seekTo(dateMs: Long): LiveSeekEnd? {
        val at = position() ?: return null
        if (dateMs >= at.liveMs - LiveShiftRules.LIVE_SNAP_MS) {
            toLive()
            return LiveSeekEnd.Live
        }
        go(maxOf(dateMs, at.startMs))
        return if (dateMs <= at.startMs) LiveSeekEnd.Start else LiveSeekEnd.Inside
    }

    private fun go(dateMs: Long) {
        leftWindow = false
        val start = position()?.startMs ?: dateMs
        val target = maxOf(dateMs, start + LiveShiftRules.WINDOW_INSET_MS)
        if (!jumpOpen && !jumping && host.timeline?.seekToDate(target) == true) {
            host.update { it.copy(shift = it.shift.copy(seekingMs = null)) }
            return
        }
        jump(target)
    }

    /** «Zurück zu Live»: the live edge, and playback goes on. */
    fun toLive() {
        if (expired) {
            resume()
            return
        }
        val at = position() ?: return
        val paused = host.state().shift.paused
        if (at.atLive && !paused) return
        leftWindow = false
        host.update { it.copy(shift = it.shift.copy(paused = false)) }
        if (converted) {
            play()
            jump(at.liveMs, 0)
            jumpToLive = true
            return
        }
        cancelJump()
        host.update { it.copy(shift = it.shift.copy(seekingMs = null)) }
        host.timeline?.seekToLiveEdge()
        // Live is wherever the player lands: its distance to the edge of the list is its own.
        anchored = false
        if (paused) play()
    }

    private fun jump(dateMs: Long, settle: Long = LiveShiftRules.JUMP_SETTLE_MS) {
        jumpOpen = true
        jumpToLive = false
        host.update { it.copy(shift = it.shift.copy(seekingMs = dateMs)) }
        if (jumping) return
        schedule(settle)
    }

    private fun schedule(waitMs: Long) {
        jumpTimer?.cancel()
        jumpTimer = host.scope.launch {
            if (waitMs > 0) delay(waitMs)
            send()
        }
    }

    private fun cancelJump() {
        jumpTimer?.cancel()
        jumpTimer = null
        jumpOpen = false
    }

    private suspend fun send() {
        val before = host.state()
        val date = before.shift.seekingMs ?: return
        if (!before.shift.enabled) return
        val tune = before.session?.tune
        fun current() = host.state().session?.tune == tune && host.state().error == null
        jumping = true
        jumpOpen = false
        val answer = try {
            host.seek(date)
        } finally {
            jumping = false
        }
        if (!current()) return
        when (answer) {
            is ApiResult.Ok -> if (!jumpOpen) host.accept(answer.value)
            is ApiResult.Failed -> when (answer.status) {
                HTTP_TOO_MANY -> {
                    jumpOpen = true
                    schedule(answer.retryAfterSeconds?.let { it * MS_PER_S } ?: LiveShiftRules.JUMP_RETRY_MS)
                    return
                }
                HTTP_GONE -> {
                    stopSeeking()
                    host.beat()
                    return
                }
                else -> {
                    stopSeeking()
                    host.message(LiveShiftMessage.Unavailable)
                    return
                }
            }
            // No right, no buffer or no session any more: the heartbeat knows which.
            ApiResult.NotFound -> {
                stopSeeking()
                end()
                host.beat()
                return
            }
            else -> {
                stopSeeking()
                host.message(LiveShiftMessage.Unavailable)
                return
            }
        }
        if (jumpOpen && current()) send()
    }

    private fun stopSeeking() {
        cancelJump()
        host.update { it.copy(shift = it.shift.copy(seekingMs = null)) }
    }

    /** A picture of a loaded list: a jump has landed. */
    fun landed() {
        if (jumping || jumpOpen || host.state().shift.seekingMs == null) return
        if (jumpToLive) anchored = false
        jumpToLive = false
        host.update { it.copy(shift = it.shift.copy(seekingMs = null)) }
    }

    /** Media3 fell behind the window: the list is loaded again at its start (`10` 3.3), said now or at «Weiter». */
    fun onWindowLeft() {
        if (!enabled) return
        val start = position()?.startMs
        if (host.state().shift.paused) leftWindow = true else start?.let { host.message(LiveShiftMessage.OldestGone(it)) }
        host.reload(atStart = true)
    }

    /** The session is gone while paused: nothing is tuned in before the viewer plays on. */
    fun expire(): Boolean {
        if (!enabled || !host.state().shift.paused) return false
        expired = true
        return true
    }

    /** The window of the heartbeat and its notices; a notice the player does not know is ignored. */
    fun onBeat(beat: LiveHeartbeat) {
        val state = host.state()
        val session = state.session ?: return
        val shift = session.timeshift ?: return
        val windowStart = beat.windowStart
        val notices = beat.notices.orEmpty()
        if (windowStart == null) {
            // The buffer ended (write error, the right «Timeshift» taken away): the notice says so,
            // and so does its window, which every heartbeat of a buffer names.
            val told = notices.contains(LiveHeartbeat.Notices.TIMESHIFT_UNAVAILABLE)
            val playing = beat.state != LiveSessionState.STARTING && beat.state != LiveSessionState.START_FAILED
            if (enabled && (told || windowSeen && playing)) end()
            return
        }
        windowSeen = true
        if (notices.contains(LiveHeartbeat.Notices.TIMESHIFT_SHORTENED) && enabled && toldWindow != windowStart) {
            toldWindow = windowStart
            host.message(LiveShiftMessage.Shortened(windowStart))
        }
        if (shift.enabled && shift.windowStart == windowStart) return
        val reopened = !shift.enabled
        if (reopened) {
            // The location is in order again: a new buffer from now on (`10` 10.3).
            anchored = false
            tunedAt = null
            host.timeline?.setTimeShift(true)
        }
        val updated = session.copy(
            timeshift = shift.copy(enabled = true, reason = null, windowStart = windowStart),
            actions = if (shift.enabled) session.actions else (session.actions ?: LiveSessionActions()).copy(pause = true),
        )
        host.update { it.copy(session = updated, shift = LiveShiftRules.shiftOf(updated, it.shift.paused).copy(seekingMs = it.shift.seekingMs)) }
    }

    /** The buffer is gone: the session plays on live, from the edge if it was not there. */
    private fun end() {
        val session = host.state().session ?: return
        val shift = session.timeshift ?: return
        val away = playsFromBuffer
        reset()
        val updated = session.copy(
            timeshift = LiveTimeshift(enabled = false, reason = LiveTimeshift.Reason.DISABLED, maxMinutes = shift.maxMinutes),
            actions = (session.actions ?: LiveSessionActions()).copy(pause = false),
        )
        host.update { it.copy(session = updated, shift = LiveShiftRules.shiftOf(updated)) }
        host.message(LiveShiftMessage.Unavailable)
        host.timeline?.setTimeShift(false)
        if (away) {
            play()
            host.reload(atStart = false)
        }
    }

    fun close() {
        cancelJump()
    }

    private companion object {
        const val MS_PER_S = 1_000L
        const val HTTP_GONE = 410
        const val HTTP_TOO_MANY = 429
    }
}

/**
 * LD-10 «Senderwechsel bei Zeitversatz» (`14` 4.8 and 5.10, E-28-38 (B)): from a paused position or
 * one at least a minute behind live a switch asks first. A key that switches (channel ±, ↑/↓, a
 * number) asks with a hint and switches with a second press of the same choice within
 * [LiveShiftRules.PRESS_AGAIN_MS]; a choice from a list asks with a dialog. Only a new press counts
 * (the rule of the held key): the press that asks is spent, its repeats do nothing until a new press,
 * also after the switch; without a question a held key zaps on. Pure: the time comes from [clock].
 */
class LiveSwitchGuard(private val clock: () -> Long) {
    /** What a press of a switch key does. */
    sealed interface Verdict {
        /** Switch now. */
        data object Switch : Verdict

        /** Ask: the hint with «Nochmals drücken zum Wechseln», nothing switches yet. */
        data object Ask : Verdict

        /** A repeat of a spent press: nothing. */
        data object Ignore : Verdict
    }

    private var pendingId: Long? = null
    private var pendingUntil = 0L

    /** The last new press asked or answered: its repeats are spent. */
    private var spent = false

    /** The channel a press asked for, while a second press may switch to it. */
    val pending: Long? get() = pendingId?.takeIf { clock() < pendingUntil }

    /**
     * A press of a switch key towards [channelId]; [repeat]: the key is held (Android `repeatCount >
     * 0`); [ask]: the position is shifted and the device still asks ([LiveTimeShift.shifted]).
     */
    fun press(channelId: Long, repeat: Boolean, ask: Boolean): Verdict {
        if (repeat && spent) return Verdict.Ignore
        if (!ask) {
            spent = false
            pendingId = null
            return Verdict.Switch
        }
        // Held without a question first: the first repeat that meets one asks, and is spent.
        val now = clock()
        if (!repeat && pendingId == channelId && now < pendingUntil) {
            pendingId = null
            spent = true
            return Verdict.Switch
        }
        pendingId = channelId
        pendingUntil = now + LiveShiftRules.PRESS_AGAIN_MS
        spent = true
        return Verdict.Ask
    }

    /** The question is gone (a switch by other means, «Bleiben»). */
    fun clear() {
        pendingId = null
    }
}

/**
 * «Nicht mehr fragen» of LD-10, only on this device (W-11), never on the server; the switch «Vor dem
 * Senderwechsel mit Zeitversatz fragen» of the playback settings turns it on and off again (seventh
 * addendum to question 37, point 5; `14` 4.8).
 */
interface LiveAskStore {
    /** Whether the player asks before a switch away from a shifted position. */
    val ask: Flow<Boolean>

    /** The switch of the settings: on asks again, off as «Nicht mehr fragen». */
    suspend fun setAsk(ask: Boolean)

    /** «Nicht mehr fragen» in the question of the player. */
    suspend fun stopAsking() = setAsk(false)
}

/** [LiveAskStore] in memory (tests, previews). */
class MemoryLiveAskStore(ask: Boolean = true) : LiveAskStore {
    private val state = MutableStateFlow(ask)
    override val ask: Flow<Boolean> = state

    override suspend fun setAsk(ask: Boolean) {
        state.value = ask
    }
}

private val Context.livePreferences: DataStore<Preferences> by preferencesDataStore(name = "live")

/** [LiveAskStore] in a DataStore of the app. */
class DataStoreLiveAskStore(context: Context) : LiveAskStore {
    private val store = context.applicationContext.livePreferences

    override val ask: Flow<Boolean> = store.data.map { it[ASK_BEFORE_SWITCH] ?: true }

    override suspend fun setAsk(ask: Boolean) {
        store.edit { it[ASK_BEFORE_SWITCH] = ask }
    }

    private companion object {
        val ASK_BEFORE_SWITCH = booleanPreferencesKey("ask_before_switch")
    }
}
