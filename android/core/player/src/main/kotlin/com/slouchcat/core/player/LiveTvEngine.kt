package com.slouchcat.core.player

import android.content.Context
import android.os.Handler
import android.os.Looper
import androidx.annotation.OptIn
import androidx.media3.common.AudioAttributes
import androidx.media3.common.C
import androidx.media3.common.MediaItem
import androidx.media3.common.MimeTypes
import androidx.media3.common.PlaybackException
import androidx.media3.common.Format
import androidx.media3.common.PlaybackParameters
import androidx.media3.common.Player
import androidx.media3.common.TrackSelectionOverride
import androidx.media3.common.Tracks
import androidx.media3.common.util.UnstableApi
import androidx.media3.common.util.Util
import androidx.media3.datasource.DataSource
import androidx.media3.datasource.DataSpec
import androidx.media3.datasource.HttpDataSource
import androidx.media3.datasource.TransferListener
import androidx.media3.datasource.okhttp.OkHttpDataSource
import androidx.media3.exoplayer.DefaultLoadControl
import androidx.media3.exoplayer.ExoPlaybackException
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.analytics.AnalyticsListener
import androidx.media3.exoplayer.audio.AudioSink
import androidx.media3.exoplayer.source.ProgressiveMediaSource
import androidx.media3.exoplayer.upstream.DefaultLoadErrorHandlingPolicy
import androidx.media3.exoplayer.upstream.LoadErrorHandlingPolicy
import androidx.media3.extractor.DefaultExtractorsFactory
import androidx.media3.extractor.ExtractorsFactory
import androidx.media3.extractor.ts.TsExtractor
import com.slouchcat.core.api.SlouchcatApi
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.longOrNull
import okhttp3.OkHttpClient

/**
 * The player of the live TV screen (concept 31, 11.2; the seam of the tests of [LiveTvController]):
 * one long request of MPEG-TS at a time. Every call comes from the main thread.
 */
interface LiveTvPlayer {
    /** What happens in the player, each with the number of the request it belongs to (see [open]). */
    val events: Flow<LiveTvSignal>

    /** How much is buffered ahead of the play position, in milliseconds. */
    val aheadMs: Long

    /** The sound goes unchanged to the output (passthrough to an amplifier): the speed cannot change. */
    val speedFixed: Boolean

    /**
     * Opens the stream at [url] with the request [headers] and plays it from its start (the server
     * starts at an entry point). Its events carry [load]; what [stop] causes carries
     * [PlayerEngine.NO_LOAD]. The speed is 1. The player holds its decoders from here until
     * [background] (11.2).
     */
    fun open(url: String, load: Long, headers: Map<String, String> = emptyMap())

    /**
     * Pause (12): the picture stands; the server holds the stream (`setLivePause`), the open request
     * carries only its null packets meanwhile. Then [LiveTvEvent.Paused].
     */
    fun pauseLive()

    /** Plays on from where the picture stands. */
    fun resumeLive()

    fun setSpeed(speed: Float)

    /** The sound tracks the stream carries, in its order (21.6: the choice of the audio track). */
    val audio: StateFlow<List<LiveAudioTrack>>

    /**
     * Plays the sound track at [index] of [audio]. Its language stays the wish of this player, so
     * the same language plays again after a new request or on the next channel where it exists.
     */
    fun selectAudio(index: Int)

    /** Ends the request; the player stays usable for the next [open]. */
    fun stop()

    /**
     * The app left the screen (Home, standby, another input): the player gives its decoders back
     * until the next [open]. Called after [stop].
     */
    fun background()

    fun release()
}

/** A sound track of the stream: its language as Media3 read it (`deu` becomes `de`), its title, channels. */
data class LiveAudioTrack(
    val language: String?,
    val label: String?,
    val channels: Int = 0,
    val selected: Boolean = false,
)

/** One [LiveTvEvent] of the request numbered [load]. */
data class LiveTvSignal(val load: Long, val event: LiveTvEvent)

sealed interface LiveTvEvent {
    /** The first picture of a request is on the surface. */
    data object FirstFrame : LiveTvEvent

    /** The player waits for data (start, dropout) or plays again (`false`). */
    data class Buffering(val buffering: Boolean) : LiveTvEvent

    /**
     * The player does not play although it could (`playWhenReady` off, or the playback is
     * suppressed: another app took the audio focus), or it plays again (`false`). It belongs to the
     * player, not to one request.
     */
    data class Paused(val paused: Boolean) : LiveTvEvent

    /**
     * The body of the request ended (a new generation, a slow viewer, the end of the reception; the
     * end of a pause: «Live», or its store played out).
     */
    data object Ended : LiveTvEvent

    /**
     * The server answered the request: it starts [behindSeconds] behind live (`X-Slouchcat-Live-Behind`;
     * 0 live, more when it continues a pause of the player, 12).
     */
    data class Answered(val behindSeconds: Long) : LiveTvEvent

    /**
     * The request or the player failed. [httpStatus] and [code] (the `code` of the server's problem
     * answer) when the server refused the request; [channels]: the ids of its `channels` (409
     * `live_slots_busy`: the channels that run without a new slot, contract 1.59.0).
     */
    data class Failed(
        val failure: EngineFailure,
        val httpStatus: Int? = null,
        val code: String? = null,
        val channels: List<Long> = emptyList(),
    ) : LiveTvEvent
}

/**
 * [LiveTvPlayer] with an ExoPlayer of its own for the time in full screen (plan E.2; [Media3Engine]
 * stays as it is). The type is always MPEG-TS and fixed: the player does not probe. The request goes
 * through the shared OkHttp client of the app (its headers and the bearer token only to the own
 * server) with the read timeout of the devices ([LiveTvBuffering.READ_TIMEOUT]). A pause is a pause
 * of the player only (12): the server sends one null packet per second on the open request, so a
 * read never waits longer than that. Media3 does not retry a failed request itself: the one way back
 * is [LiveTvController] asking again (5.7).
 */
@OptIn(UnstableApi::class)
class LiveTvEngine(context: Context, http: OkHttpClient) : LiveTvPlayer {
    private val signals = MutableSharedFlow<LiveTvSignal>(extraBufferCapacity = 64)
    override val events: Flow<LiveTvSignal> = signals.asSharedFlow()

    private var current = PlayerEngine.NO_LOAD

    private fun emit(event: LiveTvEvent) {
        signals.tryEmit(LiveTvSignal(current, event))
    }

    override var speedFixed: Boolean = false
        private set

    private val tracks = MutableStateFlow<List<LiveAudioTrack>>(emptyList())
    override val audio: StateFlow<List<LiveAudioTrack>> = tracks.asStateFlow()
    private var lastTracks: Tracks = Tracks.EMPTY

    private val main = Handler(Looper.getMainLooper())
    private val http = liveHttp(http)

    /** The Media3 player, for the surface of the screen. */
    val player: ExoPlayer = ExoPlayer.Builder(context.applicationContext, SlouchcatRenderersFactory(context.applicationContext))
        .setLoadControl(liveLoadControl())
        .setAudioAttributes(
            AudioAttributes.Builder().setUsage(C.USAGE_MEDIA).setContentType(C.AUDIO_CONTENT_TYPE_MOVIE).build(),
            /* handleAudioFocus = */ true,
        )
        .build()

    init {
        Media3Logs.install()
        player.addListener(
            object : Player.Listener {
                override fun onRenderedFirstFrame() {
                    emit(LiveTvEvent.FirstFrame)
                }

                override fun onTracksChanged(tracks: Tracks) {
                    lastTracks = tracks
                    this@LiveTvEngine.tracks.value = audioGroups(tracks).map { group ->
                        val format = group.getTrackFormat(0)
                        LiveAudioTrack(format.language, format.label, format.channelCount.takeIf { it != Format.NO_VALUE } ?: 0, group.isSelected)
                    }
                }

                override fun onPlaybackStateChanged(playbackState: Int) {
                    when (playbackState) {
                        Player.STATE_BUFFERING -> emit(LiveTvEvent.Buffering(true))
                        Player.STATE_READY -> emit(LiveTvEvent.Buffering(false))
                        Player.STATE_ENDED -> emit(LiveTvEvent.Ended)
                        else -> Unit
                    }
                }

                override fun onPlayWhenReadyChanged(playWhenReady: Boolean, reason: Int) {
                    emitPaused()
                }

                override fun onPlaybackSuppressionReasonChanged(playbackSuppressionReason: Int) {
                    emitPaused()
                }

                override fun onPlayerError(error: PlaybackException) {
                    emit(failure(error))
                }
            },
        )
        player.addAnalyticsListener(
            object : AnalyticsListener {
                override fun onAudioTrackInitialized(eventTime: AnalyticsListener.EventTime, audioTrackConfig: AudioSink.AudioTrackConfig) {
                    // Encoded sound (AC-3, E-AC-3, DTS) goes as it is to the output: Media3 plays it at speed 1.
                    speedFixed = !Util.isEncodingLinearPcm(audioTrackConfig.encoding)
                }
            },
        )
    }

    private fun emitPaused() {
        emit(LiveTvEvent.Paused(!player.playWhenReady || player.playbackSuppressionReason != Player.PLAYBACK_SUPPRESSION_REASON_NONE))
    }

    override val aheadMs: Long get() = player.totalBufferedDuration

    override fun open(url: String, load: Long, headers: Map<String, String>) {
        current = load
        speedFixed = false
        // The decoders stay while the screen is in front: a new request does not wait for them (11.2).
        player.setForegroundMode(true)
        player.playbackParameters = PlaybackParameters.DEFAULT
        val source = OkHttpDataSource.Factory(http).setDefaultRequestProperties(headers).setTransferListener(answered(load))
        val item = MediaItem.Builder().setUri(url).setMimeType(MimeTypes.VIDEO_MP2T).build()
        player.setMediaSource(ProgressiveMediaSource.Factory(source, liveExtractors()).setLoadErrorHandlingPolicy(NO_RETRY).createMediaSource(item))
        player.playWhenReady = true
        player.prepare()
    }

    /** Once the server answered request [load]: how far behind live it starts, on the main thread. */
    private fun answered(load: Long) = object : TransferListener {
        override fun onTransferInitializing(source: DataSource, dataSpec: DataSpec, isNetwork: Boolean) = Unit

        override fun onTransferStart(source: DataSource, dataSpec: DataSpec, isNetwork: Boolean) {
            val behind = behindSeconds(source.responseHeaders)
            main.post { signals.tryEmit(LiveTvSignal(load, LiveTvEvent.Answered(behind))) }
        }

        override fun onBytesTransferred(source: DataSource, dataSpec: DataSpec, isNetwork: Boolean, bytesTransferred: Int) = Unit

        override fun onTransferEnd(source: DataSource, dataSpec: DataSpec, isNetwork: Boolean) = Unit
    }

    override fun pauseLive() {
        player.playWhenReady = false
    }

    override fun resumeLive() {
        player.playWhenReady = true
    }

    override fun setSpeed(speed: Float) {
        player.playbackParameters = PlaybackParameters(speed)
    }

    override fun selectAudio(index: Int) {
        val group = audioGroups(lastTracks).getOrNull(index) ?: return
        val language = group.getTrackFormat(0).language
        val params = player.trackSelectionParameters.buildUpon().setOverrideForType(TrackSelectionOverride(group.mediaTrackGroup, 0))
        if (language != null) params.setPreferredAudioLanguage(language)
        player.trackSelectionParameters = params.build()
    }

    private fun audioGroups(tracks: Tracks): List<Tracks.Group> = tracks.groups.filter { it.type == C.TRACK_TYPE_AUDIO }

    override fun stop() {
        current = PlayerEngine.NO_LOAD
        player.stop()
        player.clearMediaItems()
        lastTracks = Tracks.EMPTY
        tracks.value = emptyList()
    }

    override fun background() {
        player.setForegroundMode(false)
    }

    override fun release() {
        stop()
        player.release()
    }

    internal companion object {
        /** `X-Slouchcat-Live-Behind` of an answer (whole seconds; missing or unreadable: 0, live). */
        fun behindSeconds(headers: Map<String, List<String>>): Long =
            headers.entries.firstOrNull { it.key.equals(BEHIND_HEADER, ignoreCase = true) }?.value?.firstOrNull()?.trim()?.toLongOrNull()?.coerceAtLeast(0) ?: 0

        const val BEHIND_HEADER = "X-Slouchcat-Live-Behind"

        /** What [error] means for [LiveTvController]: the kind, and the status and `code` of a refusal. */
        fun failure(error: PlaybackException): LiveTvEvent.Failed {
            val refusal = generateSequence(error.cause) { it.cause }.filterIsInstance<HttpDataSource.InvalidResponseCodeException>().firstOrNull()
            val rendererMime = (error as? ExoPlaybackException)?.rendererFormat?.sampleMimeType
            val failure = when (error.errorCode) {
                PlaybackException.ERROR_CODE_IO_BAD_HTTP_STATUS -> EngineFailure.Refused
                PlaybackException.ERROR_CODE_IO_NETWORK_CONNECTION_FAILED,
                PlaybackException.ERROR_CODE_IO_NETWORK_CONNECTION_TIMEOUT,
                PlaybackException.ERROR_CODE_IO_UNSPECIFIED,
                PlaybackException.ERROR_CODE_TIMEOUT,
                -> EngineFailure.Network
                PlaybackException.ERROR_CODE_DECODER_INIT_FAILED,
                PlaybackException.ERROR_CODE_DECODER_QUERY_FAILED,
                PlaybackException.ERROR_CODE_DECODING_FAILED,
                PlaybackException.ERROR_CODE_DECODING_FORMAT_EXCEEDS_CAPABILITIES,
                PlaybackException.ERROR_CODE_DECODING_FORMAT_UNSUPPORTED,
                -> if (MimeTypes.isAudio(rendererMime)) EngineFailure.AudioDecoder else EngineFailure.VideoDecoder
                PlaybackException.ERROR_CODE_PARSING_CONTAINER_UNSUPPORTED,
                PlaybackException.ERROR_CODE_PARSING_CONTAINER_MALFORMED,
                -> EngineFailure.Container
                else -> EngineFailure.Other
            }
            val body = refusal?.responseBody
            return LiveTvEvent.Failed(failure, refusal?.responseCode, body?.let(::problemCode), body?.let(::problemChannels).orEmpty())
        }

        /** No retry inside Media3: [LiveTvController] owns the one bounded sequence of attempts. */
        val NO_RETRY: LoadErrorHandlingPolicy = object : DefaultLoadErrorHandlingPolicy() {
            override fun getRetryDelayMsFor(loadErrorInfo: LoadErrorHandlingPolicy.LoadErrorInfo): Long = C.TIME_UNSET
        }

        /**
         * The shared client with the read timeout of the devices and no limit for the whole call
         * (5.7). OkHttp does not try a failed connection again itself: one attempt of
         * [LiveTvController] is one connect. What remains is the shared client's
         * `SlouchcatHttp.NetworkChangeRetry`: a GET whose connection a network change broke goes
         * once more, in the new network.
         */
        fun liveHttp(shared: OkHttpClient): OkHttpClient = shared.newBuilder()
            .readTimeout(LiveTvBuffering.READ_TIMEOUT)
            .callTimeout(LiveTvBuffering.CALL_TIMEOUT)
            .retryOnConnectionFailure(false)
            .build()

        /** Only the TS reader, with [LiveTvBuffering.TS_FLAGS]: the type is fixed, nothing is probed. */
        fun liveExtractors(): ExtractorsFactory {
            val defaults = DefaultExtractorsFactory().setTsExtractorFlags(LiveTvBuffering.TS_FLAGS)
            return ExtractorsFactory {
                defaults.createExtractors().filter { it.underlyingImplementation is TsExtractor }.toTypedArray()
            }
        }

        /** Start 300 ms, after a dropout 1000 ms, at most about 10 s, read without pause (11.2). */
        fun liveLoadControl(): DefaultLoadControl = DefaultLoadControl.Builder()
            .setBufferDurationsMs(
                LiveTvBuffering.MAX_BUFFER_MS,
                LiveTvBuffering.MAX_BUFFER_MS,
                LiveTvBuffering.START_MS,
                LiveTvBuffering.AFTER_REBUFFER_MS,
            )
            .build()

        /** The server's RFC 9457 problem answer, if the body is one. */
        private fun problem(body: ByteArray): JsonObject? =
            runCatching { SlouchcatApi.json.parseToJsonElement(body.decodeToString()) as? JsonObject }.getOrNull()

        /** The `code` of the server's problem answer, if the body is one. */
        fun problemCode(body: ByteArray): String? =
            (problem(body)?.get("code") as? JsonPrimitive)?.takeIf { it.isString }?.content

        /** The ids of the top-level `channels` of the server's problem answer (`LiveChannelRef[]`). */
        fun problemChannels(body: ByteArray): List<Long> =
            (problem(body)?.get("channels") as? JsonArray).orEmpty().mapNotNull { ((it as? JsonObject)?.get("id") as? JsonPrimitive)?.longOrNull }
    }
}
