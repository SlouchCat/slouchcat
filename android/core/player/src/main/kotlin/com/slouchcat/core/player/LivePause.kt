package com.slouchcat.core.player

import com.slouchcat.core.api.ApiCaller
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.SlouchcatApi
import com.slouchcat.core.api.generated.apis.LiveApi
import com.slouchcat.core.api.generated.models.LivePause
import com.slouchcat.core.api.generated.models.LivePauseRequest
import kotlinx.serialization.json.JsonPrimitive
import okhttp3.Call
import okhttp3.HttpUrl

/** What the device asks of the pause of its player on the server (`setLivePause`, concept 31, 12). */
enum class LivePauseWish(val wire: LivePauseRequest.State) {
    /** Pause, or the sign of life of a pause (every [LiveTvController.PAUSE_BEAT_MS]). */
    Paused(LivePauseRequest.State.PAUSED),

    /** Play the pause behind live. */
    Playing(LivePauseRequest.State.PLAYING),

    /** Leave the pause: the server deletes its store and ends the stream. */
    Live(LivePauseRequest.State.LIVE),
}

/** Why the server stopped writing a pause (`LivePause.end`): what it holds still plays. */
enum class LivePauseEnd { Full, Source }

/** Why the server refused a pause (409 `live_pause_unavailable`, `reason`); the picture stays live. */
enum class LivePauseRefusal { Off, Full, Unusable, Limit }

/** Where the pause of the player stands on the server (`LivePause.state`). */
enum class LivePauseState { Live, Paused, Behind }

/** The answer of the server to a [LivePauseWish]. */
sealed interface LivePauseAnswer {
    /** 200 `LivePause`. */
    data class Held(val state: LivePauseState, val behindMs: Long, val end: LivePauseEnd? = null) : LivePauseAnswer

    /** 409 `live_pause_unavailable` with its reason. */
    data class Refused(val reason: LivePauseRefusal) : LivePauseAnswer

    /** 404: no running stream of this player on the channel, or no right (the server decides). */
    data object Gone : LivePauseAnswer

    /** No answer, or another failure (a lost session went to the app's session events). */
    data object Failed : LivePauseAnswer
}

/** `setLivePause` for the player [playerId] (`X-Slouchcat-Player`) on [channelId]. */
fun interface LivePauseCalls {
    suspend fun set(channelId: Long, playerId: String, wish: LivePauseWish): LivePauseAnswer

    companion object {
        /** No server: every pause is refused as switched off. */
        val None = LivePauseCalls { _, _, _ -> LivePauseAnswer.Refused(LivePauseRefusal.Off) }
    }
}

/** [LivePauseCalls] over the generated client of the own server. */
class ApiLivePauseCalls(private val api: ApiCaller, private val http: Call.Factory, private val server: () -> HttpUrl?) : LivePauseCalls {
    override suspend fun set(channelId: Long, playerId: String, wish: LivePauseWish): LivePauseAnswer {
        val base = server() ?: return LivePauseAnswer.Failed
        val answer = api.call("livetv") { SlouchcatApi.create(::LiveApi, base, http).setLivePause(channelId, LivePauseRequest(wish.wire), playerId) }
        return answer(answer)
    }

    internal companion object {
        fun answer(result: ApiResult<LivePause>): LivePauseAnswer = when (result) {
            is ApiResult.Ok -> held(result.value)
            ApiResult.NotFound -> LivePauseAnswer.Gone
            is ApiResult.Failed -> refusal(result)?.let(LivePauseAnswer::Refused) ?: LivePauseAnswer.Failed
            else -> LivePauseAnswer.Failed
        }

        fun held(pause: LivePause): LivePauseAnswer.Held = LivePauseAnswer.Held(
            state = when (pause.state) {
                LivePause.State.PAUSED -> LivePauseState.Paused
                LivePause.State.BEHIND -> LivePauseState.Behind
                else -> LivePauseState.Live
            },
            behindMs = pause.behindSeconds * 1_000L,
            end = when (pause.end) {
                LivePause.End.LivePauseEndFull -> LivePauseEnd.Full
                null -> null
                // `source`, or a reason a newer server names: it stopped writing.
                else -> LivePauseEnd.Source
            },
        )

        /** The reason of 409 `live_pause_unavailable`; an unknown reason reads as switched off. */
        private fun refusal(failed: ApiResult.Failed): LivePauseRefusal? {
            if (failed.status != HTTP_CONFLICT || failed.code != UNAVAILABLE) return null
            return when ((failed.problem?.get("reason") as? JsonPrimitive)?.takeIf { it.isString }?.content) {
                "full" -> LivePauseRefusal.Full
                "unusable" -> LivePauseRefusal.Unusable
                "limit" -> LivePauseRefusal.Limit
                else -> LivePauseRefusal.Off
            }
        }

        private const val HTTP_CONFLICT = 409
        private const val UNAVAILABLE = "live_pause_unavailable"
    }
}
