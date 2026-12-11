package com.slouchcat.core.player

import android.content.Context
import android.net.ConnectivityManager
import android.net.Uri
import android.os.Handler
import android.os.Looper
import android.os.storage.StorageManager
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
import androidx.media3.datasource.BaseDataSource
import androidx.media3.datasource.DataSource
import androidx.media3.datasource.DataSpec
import androidx.media3.datasource.HttpDataSource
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
import java.io.File
import java.io.IOException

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
     * How far the picture is behind live, in milliseconds: 0 at the live edge, else what the pause
     * store holds before the play position (12.1).
     */
    val behindMs: Long

    /**
     * Pause (12.1): the picture stands and the reception goes on into the pause store, which keeps
     * from now on; returns how it keeps this pause. Then [LiveTvEvent.Paused].
     */
    fun pauseLive(): LivePauseInfo

    /** Plays on from where the picture stands, behind live while the store holds the pause. */
    fun resumeLive()

    /**
     * Asks for [url] again behind live: what the store keeps stays and plays first; the new
     * connection is the next piece of the player's list (12.1, «Nahtstelle»). Its events carry
     * [load].
     */
    fun reconnect(url: String, load: Long, headers: Map<String, String> = emptyMap())

    /**
     * Nothing more is received (the attempts are over, a refusal) while the store holds a pause:
     * what is kept plays to its end, then [LiveTvEvent.Drained].
     */
    fun endReception()

    fun setSpeed(speed: Float)

    /** The sound tracks the stream carries, in its order (21.6: the choice of the audio track). */
    val audio: StateFlow<List<LiveAudioTrack>>

    /**
     * Plays the sound track at [index] of [audio]. Its language stays the wish of this player, so
     * the same language plays again after a new request or on the next channel where it exists.
     */
    fun selectAudio(index: Int)

    /** Ends the request and discards the pause store; the player stays usable for the next [open]. */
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

    /** The body of the request ended (a new generation, a slow viewer, the end of the reception). */
    data object Ended : LiveTvEvent

    /** The first bytes of the request arrived in the pause store. */
    data object Receiving : LiveTvEvent

    /** The pause store is full: the reception ended, the store keeps what it has (12.2). */
    data object PauseFull : LiveTvEvent

    /**
     * Everything the pause store kept is played and nothing more comes ([LiveTvPlayer.endReception],
     * [PauseFull]): the player's list is at its end.
     */
    data object Drained : LiveTvEvent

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
 * through the pause store's own reader ([LivePauseReader]) over the shared OkHttp client of the app
 * (its headers and the bearer token only to the own server) with the read timeout of the devices;
 * the player reads the pieces of [store] as the items of its list (12.1). Nothing retries a failed
 * request itself: the one way back is [LiveTvController] asking again (5.7).
 *
 * [store] defaults to a store under the app's cache folder (internal, never part of a backup); the
 * engine releases it with [release].
 */
@OptIn(UnstableApi::class)
class LiveTvEngine(
    context: Context,
    http: OkHttpClient,
    private val store: LivePauseStore = LivePauseStore(File(context.applicationContext.cacheDir, LivePauseStore.DIR), AndroidLivePauseSpace(context)),
) : LiveTvPlayer {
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
    private val reader = LivePauseReader(liveHttp(http), store)
    private var connection: LiveConnection? = null
    private val sources = ProgressiveMediaSource.Factory(LivePauseDataSource.Factory(store), liveExtractors()).setLoadErrorHandlingPolicy(NO_RETRY)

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
                        // The list ran out: the store holds nothing more and nothing comes.
                        Player.STATE_ENDED -> emit(LiveTvEvent.Drained)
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

    override val behindMs: Long get() = if (store.info == null) 0 else store.lagMs() + player.totalBufferedDuration

    override fun open(url: String, load: Long, headers: Map<String, String>) {
        cancelConnection()
        player.stop()
        store.reset()
        current = load
        speedFixed = false
        // The decoders stay while the screen is in front: a new request does not wait for them (11.2).
        player.setForegroundMode(true)
        player.playbackParameters = PlaybackParameters.DEFAULT
        val piece = store.begin()
        player.setMediaSource(sources.createMediaSource(item(piece)))
        store.listed(piece)
        player.playWhenReady = true
        player.prepare()
        connect(url, load, headers, piece)
    }

    override fun reconnect(url: String, load: Long, headers: Map<String, String>) {
        cancelConnection()
        current = load
        val piece = store.begin()
        player.addMediaSource(sources.createMediaSource(item(piece)))
        store.listed(piece)
        connect(url, load, headers, piece)
    }

    override fun pauseLive(): LivePauseInfo {
        val info = store.keep()
        player.playWhenReady = false
        return info
    }

    override fun resumeLive() {
        player.playWhenReady = true
    }

    override fun endReception() {
        cancelConnection()
        store.endReception()
    }

    /** The reader's outcomes come to the main thread, with the number of their request. */
    private fun connect(url: String, load: Long, headers: Map<String, String>, piece: Int) {
        connection = reader.start(
            url,
            headers,
            piece,
            onData = { main.post { signals.tryEmit(LiveTvSignal(load, LiveTvEvent.Receiving)) } },
        ) { outcome -> main.post { signals.tryEmit(LiveTvSignal(load, event(outcome))) } }
    }

    private fun cancelConnection() {
        connection?.cancel()
        connection = null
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
        cancelConnection()
        current = PlayerEngine.NO_LOAD
        player.stop()
        player.clearMediaItems()
        store.reset()
        lastTracks = Tracks.EMPTY
        tracks.value = emptyList()
    }

    override fun background() {
        player.setForegroundMode(false)
    }

    override fun release() {
        stop()
        store.close()
        player.release()
    }

    internal companion object {
        /** The address of [piece] of the pause store in the player's list. */
        fun item(piece: Int): MediaItem = MediaItem.Builder()
            .setUri(Uri.Builder().scheme(LivePauseDataSource.SCHEME).authority(LivePauseDataSource.PIECE).appendPath(piece.toString()).build())
            .setMimeType(MimeTypes.VIDEO_MP2T)
            .build()

        /** What the reader's [outcome] means for [LiveTvController]. */
        fun event(outcome: LiveReadOutcome): LiveTvEvent = when (outcome) {
            LiveReadOutcome.Ended -> LiveTvEvent.Ended
            LiveReadOutcome.Full -> LiveTvEvent.PauseFull
            is LiveReadOutcome.Failed -> LiveTvEvent.Failed(
                if (outcome.httpStatus == null) EngineFailure.Network else EngineFailure.Refused,
                outcome.httpStatus,
                outcome.code,
                outcome.channels,
            )
        }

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

/**
 * The player reads one piece of the pause store (12.1): `livepause://piece/<n>`. A read waits for
 * the next bytes; the end of the piece is the end of its item in the list. The piece is read once,
 * from its start: it cannot seek.
 */
@OptIn(UnstableApi::class)
internal class LivePauseDataSource(private val store: LivePauseStore) : BaseDataSource(/* isNetwork = */ false) {
    private var uri: Uri? = null
    private var piece = 0

    override fun open(dataSpec: DataSpec): Long {
        piece = dataSpec.uri.lastPathSegment?.toIntOrNull()?.takeIf { dataSpec.uri.scheme == SCHEME } ?: throw IOException("not a pause piece")
        if (dataSpec.position != 0L) throw IOException("a pause piece cannot seek")
        transferInitializing(dataSpec)
        uri = dataSpec.uri
        transferStarted(dataSpec)
        return C.LENGTH_UNSET.toLong()
    }

    override fun read(buffer: ByteArray, offset: Int, length: Int): Int {
        val n = store.read(piece, buffer, offset, length)
        if (n == LivePauseStore.END) return C.RESULT_END_OF_INPUT
        bytesTransferred(n)
        return n
    }

    override fun getUri(): Uri? = uri

    override fun close() {
        if (uri == null) return
        uri = null
        transferEnded()
    }

    class Factory(private val store: LivePauseStore) : DataSource.Factory {
        override fun createDataSource(): DataSource = LivePauseDataSource(store)
    }

    companion object {
        const val SCHEME = "livepause"
        const val PIECE = "piece"
    }
}

/**
 * [LivePauseSpace] of the device: the free bytes of the cache's volume, the cache quota the system
 * grants the app minus what the cache uses, and whether the active network is metered. A quota the
 * system does not tell leaves the bound to the free space.
 */
internal class AndroidLivePauseSpace(context: Context) : LivePauseSpace {
    private val app = context.applicationContext

    override fun freeBytes(): Long = app.cacheDir.usableSpace

    override fun cacheQuotaFreeBytes(): Long = runCatching {
        val storage = app.getSystemService(StorageManager::class.java)
        val uuid = storage.getUuidForPath(app.cacheDir)
        storage.getCacheQuotaBytes(uuid) - storage.getCacheSizeBytes(uuid)
    }.getOrDefault(Long.MAX_VALUE)

    override fun metered(): Boolean =
        runCatching { app.getSystemService(ConnectivityManager::class.java).isActiveNetworkMetered }.getOrDefault(false)
}
