package com.slouchcat.core.player

import android.content.Context
import android.net.Uri
import android.os.Handler
import android.os.Process
import androidx.media3.common.AudioAttributes
import androidx.media3.common.C
import androidx.media3.common.Format
import androidx.media3.common.MediaItem
import androidx.media3.common.MediaMetadata
import androidx.media3.common.MimeTypes
import androidx.media3.common.PlaybackException
import androidx.media3.common.PlaybackParameters
import androidx.media3.common.Player
import androidx.media3.common.Timeline
import androidx.media3.common.TrackSelectionOverride
import androidx.media3.common.Tracks
import androidx.media3.common.VideoSize
import androidx.annotation.OptIn
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.DefaultDataSource
import androidx.media3.datasource.HttpDataSource
import androidx.media3.datasource.okhttp.OkHttpDataSource
import androidx.media3.exoplayer.DefaultRenderersFactory
import androidx.media3.exoplayer.ExoPlaybackException
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.Renderer
import androidx.media3.exoplayer.audio.AudioRendererEventListener
import androidx.media3.exoplayer.audio.AudioSink
import androidx.media3.exoplayer.audio.MediaCodecAudioRenderer
import androidx.media3.exoplayer.mediacodec.MediaCodecInfo
import androidx.media3.exoplayer.mediacodec.MediaCodecSelector
import androidx.media3.exoplayer.source.DefaultMediaSourceFactory
import androidx.media3.session.MediaSession
import com.google.common.util.concurrent.Futures
import com.google.common.util.concurrent.ListenableFuture
import com.slouchcat.core.api.log.Log
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.asSharedFlow
import okhttp3.Call
import java.util.concurrent.atomic.AtomicInteger

/**
 * [PlayerEngine] with Media3's ExoPlayer over the shared OkHttp client of the app (concept 27 5.2:
 * the same headers and the gate «Server weist sich aus» for every media request). Direct play and
 * HLS (fMP4, remux and transcode) go through one [DefaultMediaSourceFactory]; a WebVTT file of the
 * server comes as a side-loaded subtitle.
 *
 * The [MediaSession] makes headphone and Bluetooth buttons work while the page is in front; the
 * player pauses when a headphone is unplugged and takes the audio focus. Stage 7 lifts [player]
 * into a `MediaSessionService` for sound in the background (then without [withSession]).
 */
@OptIn(UnstableApi::class)
class Media3Engine(
    context: Context,
    http: Call.Factory,
    withSession: Boolean = true,
    /** What it plays: video (stage 5), spoken audio or music (stage 7: audio focus, wake lock, jumps). */
    private val kind: EngineKind = EngineKind.Video,
) : PlayerEngine, LiveTimeline {
    private val signals = MutableSharedFlow<EngineSignal>(extraBufferCapacity = 64)
    override val events: Flow<EngineSignal> = signals.asSharedFlow()

    /** The number of the current load; [stop] sets [PlayerEngine.NO_LOAD], so its own events belong to no load. */
    private var current = PlayerEngine.NO_LOAD

    private fun emit(event: EngineEvent) {
        signals.tryEmit(EngineSignal(current, event))
    }

    /** The Media3 player: for the surface of a page and the media session of stage 7. */
    val player: ExoPlayer = ExoPlayer.Builder(context.applicationContext, SlouchcatRenderersFactory(context.applicationContext))
        // Files of the device (the offline player's local playlist, stage 6) through the default
        // source; everything over the network through the shared OkHttp client.
        .setMediaSourceFactory(DefaultMediaSourceFactory(DefaultDataSource.Factory(context.applicationContext, OkHttpDataSource.Factory(http))))
        .setAudioAttributes(
            AudioAttributes.Builder().setUsage(C.USAGE_MEDIA).setContentType(kind.contentType).build(),
            /* handleAudioFocus = */ true,
        )
        .setHandleAudioBecomingNoisy(true)
        .apply {
            if (kind != EngineKind.Video) {
                // Sound with the screen off (stage 7): the CPU and the Wi-Fi stay awake while it plays;
                // the jumps of the notification and the headphones are those of the audio player.
                setWakeMode(C.WAKE_MODE_NETWORK)
                setSeekBackIncrementMs(AudioRules.BACK_MS)
                setSeekForwardIncrementMs(AudioRules.FORWARD_MS)
            }
        }
        .build()

    private val session: MediaSession? = if (withSession) {
        MediaSession.Builder(context.applicationContext, player)
            .setId("slouchcat-video-${SESSIONS.incrementAndGet()}")
            .setCallback(TrustedControllers(context.applicationContext.packageName))
            .build()
    } else {
        null
    }

    private var lastTracks: Tracks = Tracks.EMPTY

    init {
        Media3Logs.install()
        player.addListener(
            object : Player.Listener {
                override fun onTracksChanged(tracks: Tracks) {
                    lastTracks = tracks
                    emit(EngineEvent.Tracks(groups(tracks, C.TRACK_TYPE_AUDIO), groups(tracks, C.TRACK_TYPE_TEXT)))
                }

                override fun onRenderedFirstFrame() {
                    emit(EngineEvent.FirstFrame)
                }

                override fun onIsPlayingChanged(isPlaying: Boolean) {
                    emit(EngineEvent.Playing(isPlaying))
                }

                override fun onPlayWhenReadyChanged(playWhenReady: Boolean, reason: Int) {
                    emit(EngineEvent.WantsToPlay(playWhenReady))
                }

                override fun onPlaybackStateChanged(playbackState: Int) {
                    when (playbackState) {
                        Player.STATE_BUFFERING -> emit(EngineEvent.Buffering(true))
                        Player.STATE_READY -> emit(EngineEvent.Buffering(false))
                        Player.STATE_ENDED -> emit(EngineEvent.Ended)
                        else -> Unit
                    }
                }

                override fun onVideoSizeChanged(videoSize: VideoSize) {
                    if (videoSize.width > 0) emit(EngineEvent.VideoSize(videoSize.width, videoSize.height))
                }

                override fun onPlayerError(error: PlaybackException) {
                    // Live TV: the playlist moved on under the position (a pause, a stall). Media3's
                    // documented way: continue at the window's default position (`05` 5.3).
                    if (continuesLive(live, error.errorCode)) {
                        // With a session buffer (stage 4) the controller goes on at the window's start.
                        if (timeShift) {
                            windowLefts.tryEmit(current)
                            return
                        }
                        player.seekToDefaultPosition()
                        player.prepare()
                        return
                    }
                    emit(failure(error))
                }
            },
        )
    }

    override val positionMs: Long get() = player.currentPosition
    override val durationMs: Long get() = player.duration.takeIf { it != C.TIME_UNSET } ?: 0
    override val bufferedMs: Long get() = player.bufferedPosition

    /** The media plays live TV: «behind the live window» continues instead of failing. */
    private var live = false

    /** Live TV with a session buffer: «behind the live window» goes to [windowLeft] (stage 4). */
    private var timeShift = false
    private val windowLefts = MutableSharedFlow<Long>(extraBufferCapacity = 8)
    override val windowLeft: Flow<Long> = windowLefts.asSharedFlow()

    override fun setTimeShift(on: Boolean) {
        timeShift = on
    }

    /** The current window of a live item with its program date-time (`16` Matrix F); `null` else. */
    override fun liveWindow(): LiveWindow? {
        if (!live || !player.isCurrentMediaItemLive) return null
        val timeline = player.currentTimeline
        if (timeline.isEmpty) return null
        val window = timeline.getWindow(player.currentMediaItemIndex, Timeline.Window())
        val start = window.windowStartTimeMs
        val duration = window.durationMs
        if (start == C.TIME_UNSET || duration == C.TIME_UNSET) return null
        return LiveWindow(startMs = start, endMs = start + duration, positionMs = start + player.currentPosition)
    }

    override fun seekToDate(dateMs: Long): Boolean {
        val window = liveWindow() ?: return false
        if (dateMs < window.startMs || dateMs > window.endMs) return false
        player.seekTo(dateMs - window.startMs)
        return true
    }

    override fun seekToLiveEdge() = player.seekToDefaultPosition()

    override fun load(media: EngineMedia, startMs: Long, play: Boolean, load: Long) {
        current = load
        live = media.live
        val item = mediaItemOf(media)
        // A new start chooses its tracks again (the server's choice comes with the next Tracks).
        player.trackSelectionParameters = player.trackSelectionParameters.buildUpon()
            .clearOverrides()
            .setTrackTypeDisabled(C.TRACK_TYPE_TEXT, false)
            .build()
        wakeModeFor(kind, media.url)?.let(player::setWakeMode)
        if (startMs == PlayerEngine.LIVE_EDGE) player.setMediaItem(item, /* resetPosition = */ true) else player.setMediaItem(item, startMs.coerceAtLeast(0))
        player.playWhenReady = play
        player.prepare()
    }

    override fun play() {
        if (player.playbackState == Player.STATE_IDLE) player.prepare()
        player.play()
    }

    override fun pause() = player.pause()

    override fun seekTo(positionMs: Long) = player.seekTo(positionMs)

    override fun setSpeed(speed: Float) {
        player.playbackParameters = PlaybackParameters(speed)
    }

    override fun selectAudio(index: Int) {
        val group = typeGroups(lastTracks, C.TRACK_TYPE_AUDIO).getOrNull(index) ?: return
        player.trackSelectionParameters = player.trackSelectionParameters.buildUpon()
            .setOverrideForType(TrackSelectionOverride(group.mediaTrackGroup, 0))
            .build()
    }

    override fun selectText(index: Int?) {
        val group = index?.let { typeGroups(lastTracks, C.TRACK_TYPE_TEXT).getOrNull(it) }
        val params = player.trackSelectionParameters.buildUpon()
        if (group == null) {
            params.clearOverridesOfType(C.TRACK_TYPE_TEXT).setTrackTypeDisabled(C.TRACK_TYPE_TEXT, true)
        } else {
            params.setTrackTypeDisabled(C.TRACK_TYPE_TEXT, false).setOverrideForType(TrackSelectionOverride(group.mediaTrackGroup, 0))
        }
        player.trackSelectionParameters = params.build()
    }

    override fun stop() {
        current = PlayerEngine.NO_LOAD
        player.stop()
        player.clearMediaItems()
        lastTracks = Tracks.EMPTY
    }

    override fun release() {
        session?.release()
        player.release()
    }

    private fun typeGroups(tracks: Tracks, type: Int): List<Tracks.Group> = tracks.groups.filter { it.type == type }

    private fun groups(tracks: Tracks, type: Int): List<EngineTrack> = typeGroups(tracks, type).map { group ->
        val format = group.getTrackFormat(0)
        EngineTrack(
            language = format.language,
            label = format.label,
            mime = format.sampleMimeType,
            channels = format.channelCount.takeIf { it != Format.NO_VALUE } ?: 0,
            supported = group.isTrackSupported(0),
            selected = group.isSelected,
            sideloaded = format.id?.contains(SIDELOADED) == true,
        )
    }

    private fun failure(error: PlaybackException): EngineEvent.Failed {
        val status = generateSequence(error.cause) { it.cause }.filterIsInstance<HttpDataSource.InvalidResponseCodeException>().firstOrNull()?.responseCode
        val rendererMime = (error as? ExoPlaybackException)?.rendererFormat?.sampleMimeType
        val failure = when (error.errorCode) {
            PlaybackException.ERROR_CODE_IO_NETWORK_CONNECTION_FAILED,
            PlaybackException.ERROR_CODE_IO_NETWORK_CONNECTION_TIMEOUT,
            PlaybackException.ERROR_CODE_IO_UNSPECIFIED,
            PlaybackException.ERROR_CODE_TIMEOUT,
            -> EngineFailure.Network
            PlaybackException.ERROR_CODE_IO_BAD_HTTP_STATUS -> EngineFailure.Refused
            PlaybackException.ERROR_CODE_DECODER_INIT_FAILED,
            PlaybackException.ERROR_CODE_DECODER_QUERY_FAILED,
            PlaybackException.ERROR_CODE_DECODING_FAILED,
            PlaybackException.ERROR_CODE_DECODING_FORMAT_EXCEEDS_CAPABILITIES,
            PlaybackException.ERROR_CODE_DECODING_FORMAT_UNSUPPORTED,
            -> if (MimeTypes.isAudio(rendererMime)) EngineFailure.AudioDecoder else EngineFailure.VideoDecoder
            PlaybackException.ERROR_CODE_AUDIO_TRACK_INIT_FAILED,
            PlaybackException.ERROR_CODE_AUDIO_TRACK_WRITE_FAILED,
            -> EngineFailure.AudioDecoder
            PlaybackException.ERROR_CODE_PARSING_CONTAINER_UNSUPPORTED,
            PlaybackException.ERROR_CODE_PARSING_CONTAINER_MALFORMED,
            -> EngineFailure.Container
            else -> EngineFailure.Other
        }
        return EngineEvent.Failed(failure, status)
    }

    /**
     * The title and subtitle of the media session while it plays (the station's current song of
     * the web radio), without loading again.
     */
    /**
     * The cover of the notification and the lock screen as bytes (JPEG or PNG), not as an address
     * (security review stage 7 L-1); `null` removes it. Without loading again.
     */
    fun updateArtwork(data: ByteArray?) {
        val item = player.currentMediaItem ?: return
        val metadata = item.mediaMetadata.buildUpon().setArtworkData(data, MediaMetadata.PICTURE_TYPE_FRONT_COVER).build()
        if (metadata == item.mediaMetadata) return
        player.replaceMediaItem(player.currentMediaItemIndex, item.buildUpon().setMediaMetadata(metadata).build())
    }

    fun updateMetadata(title: String?, subtitle: String?) {
        val item = player.currentMediaItem ?: return
        val metadata = item.mediaMetadata.buildUpon().setTitle(title).setSubtitle(subtitle).setArtist(subtitle).build()
        if (metadata == item.mediaMetadata) return
        player.replaceMediaItem(player.currentMediaItemIndex, item.buildUpon().setMediaMetadata(metadata).build())
    }

    private companion object {
        val SESSIONS = AtomicInteger()
    }
}

/** What a [Media3Engine] plays: the audio attributes and the wake lock follow from it. */
enum class EngineKind(val contentType: Int) {
    Video(C.AUDIO_CONTENT_TYPE_MOVIE),

    /** Audiobooks and podcasts: a transient loss of the audio focus pauses instead of ducking. */
    Speech(C.AUDIO_CONTENT_TYPE_SPEECH),

    /** The web radio. */
    Music(C.AUDIO_CONTENT_TYPE_MUSIC),
}

/**
 * Who may control the player's [MediaSession] (security review stage 7 L-1):
 * - this app (by its UID, not the package name a connection claims) and the system's media
 *   notification: the player commands without setting or changing the media ([COMMANDS]);
 * - the trusted controllers of the system ([MediaSession.ControllerInfo.isTrusted]: the system UI,
 *   Bluetooth and headphone buttons, and also every app the user gave access to notifications):
 *   only play, pause, the jumps and stop ([TRUSTED_COMMANDS]); they see what plays (title, author,
 *   the cover as a picture, no address);
 * - every other app: turned away.
 * Stream addresses come only from the controller of the app.
 */
@OptIn(UnstableApi::class)
class TrustedControllers(private val ownPackage: String) : MediaSession.Callback {
    override fun onConnect(session: MediaSession, controller: MediaSession.ControllerInfo): MediaSession.ConnectionResult {
        val commands = when (level(Process.myUid(), controller.uid, session.isMediaNotificationController(controller), controller.isTrusted)) {
            Level.Own -> COMMANDS
            Level.Trusted -> TRUSTED_COMMANDS
            Level.None -> return MediaSession.ConnectionResult.reject()
        }
        return MediaSession.ConnectionResult.AcceptedResultBuilder(session).setAvailablePlayerCommands(commands).build()
    }

    override fun onAddMediaItems(
        mediaSession: MediaSession,
        controller: MediaSession.ControllerInfo,
        mediaItems: MutableList<MediaItem>,
    ): ListenableFuture<MutableList<MediaItem>> = Futures.immediateFailedFuture(UnsupportedOperationException("no media from controllers"))

    /** What a controller may do. */
    enum class Level { Own, Trusted, None }

    companion object {
        fun accepts(ownPackage: String, packageName: String, notification: Boolean, trusted: Boolean): Boolean =
            packageName == ownPackage || notification || trusted

        /** The level of a controller: by UID (this app), the media notification, the system's trust. */
        fun level(ownUid: Int, uid: Int, notification: Boolean, trusted: Boolean): Level = when {
            uid == ownUid || notification -> Level.Own
            trusted -> Level.Trusted
            else -> Level.None
        }

        /** Play, pause, the jumps and stop: what the system's controls need. */
        val TRUSTED_COMMANDS: Player.Commands = Player.Commands.Builder()
            .addAll(
                Player.COMMAND_PLAY_PAUSE,
                Player.COMMAND_SEEK_BACK,
                Player.COMMAND_SEEK_FORWARD,
                Player.COMMAND_STOP,
                Player.COMMAND_GET_CURRENT_MEDIA_ITEM,
                Player.COMMAND_GET_METADATA,
                Player.COMMAND_GET_TIMELINE,
            )
            .build()

        /** Play, pause, seek and the like; no command that sets or changes the media items. */
        val COMMANDS: Player.Commands = MediaSession.ConnectionResult.DEFAULT_PLAYER_COMMANDS.buildUpon()
            .remove(Player.COMMAND_SET_MEDIA_ITEM)
            .remove(Player.COMMAND_CHANGE_MEDIA_ITEMS)
            .build()
    }
}

/**
 * Media3 writes its own messages straight to logcat; a parser error may quote a line of a playlist
 * with the stream token `st`. They go through the app's [Log] instead, which scrubs it (rule 10);
 * debug and info lines are dropped.
 */
@OptIn(UnstableApi::class)
object Media3Logs : androidx.media3.common.util.Log.Logger {
    @Volatile
    private var installed = false

    fun install() {
        if (installed) return
        installed = true
        androidx.media3.common.util.Log.setLogger(this)
    }

    override fun d(tag: String, message: String, throwable: Throwable?) = Unit

    override fun i(tag: String, message: String, throwable: Throwable?) = Unit

    override fun w(tag: String, message: String, throwable: Throwable?) = Log.w("media3/$tag", message, error = throwable)

    override fun e(tag: String, message: String, throwable: Throwable?) = Log.e("media3/$tag", message, error = throwable)
}

/**
 * Media3 1.11.1 leaves the input buffer of FLAC at the decoder's default (32 KiB); 5.1 FLAC frames
 * are larger (concept 26 stage 0: «Buffer too small»). This factory raises it for FLAC.
 */
@OptIn(UnstableApi::class)
class SlouchcatRenderersFactory(context: Context) : DefaultRenderersFactory(context) {
    override fun buildAudioRenderers(
        context: Context,
        extensionRendererMode: Int,
        mediaCodecSelector: MediaCodecSelector,
        enableDecoderFallback: Boolean,
        audioSink: AudioSink,
        eventHandler: Handler,
        eventListener: AudioRendererEventListener,
        out: ArrayList<Renderer>,
    ) {
        out += object : MediaCodecAudioRenderer(context, codecAdapterFactory, mediaCodecSelector, enableDecoderFallback, eventHandler, eventListener, audioSink) {
            override fun getCodecMaxInputSize(codecInfo: MediaCodecInfo, format: Format, streamFormats: Array<out Format>): Int {
                val base = super.getCodecMaxInputSize(codecInfo, format, streamFormats)
                return if (format.sampleMimeType == MimeTypes.AUDIO_FLAC) maxOf(base, FLAC_MAX_INPUT) else base
            }
        }
    }

    private companion object {
        /** FLAC frame upper bound for 8 channels, 24 bit, 4608 samples (uncompressed worst case). */
        const val FLAC_MAX_INPUT = 8 * 3 * 4608 + 1024
    }
}

/**
 * What keeps the device awake while sound plays (code review stage 7 L-2): a file of a download only
 * the CPU, a stream also the Wi-Fi; `null` for video, which never plays in the background.
 */
internal fun wakeModeFor(kind: EngineKind, url: String): Int? = when {
    kind == EngineKind.Video -> null
    url.startsWith("file:") -> C.WAKE_MODE_LOCAL
    else -> C.WAKE_MODE_NETWORK
}

/** Media3's live values of a live TV item (`05` 5.3): speed 1.0, never faster or slower. */
@OptIn(UnstableApi::class)
internal fun liveConfiguration(): MediaItem.LiveConfiguration = MediaItem.LiveConfiguration.Builder()
    .setMinPlaybackSpeed(LiveRules.MEDIA3_MIN_SPEED)
    .setMaxPlaybackSpeed(LiveRules.MEDIA3_MAX_SPEED)
    .build()

/** Whether an error of a live item continues at the live window's default position instead of failing. */
internal fun continuesLive(live: Boolean, errorCode: Int): Boolean = live && errorCode == PlaybackException.ERROR_CODE_BEHIND_LIVE_WINDOW

/** The id of the WebVTT file of the server beside the stream. */
private const val SIDELOADED = "slouchcat-subtitle"

/** The media item of [media] (internal for the test of the live values, AK-L-088). */
@OptIn(UnstableApi::class)
internal fun mediaItemOf(media: EngineMedia): MediaItem =
    MediaItem.Builder()
        .setUri(media.url)
        .setMimeType(if (media.hls) MimeTypes.APPLICATION_M3U8 else null)
        .setMediaMetadata(
            MediaMetadata.Builder()
                .setTitle(media.title)
                .setSubtitle(media.subtitle)
                .setArtist(media.subtitle)
                // No artwork address: the metadata reach every controller of the session, the
                // address names the home server and the profile (security review L-1). The app
                // hands the picture itself with [Media3Engine.updateArtwork].
                .build(),
        )
        .setSubtitleConfigurations(
            listOfNotNull(
                media.subtitleUrl?.let {
                    MediaItem.SubtitleConfiguration.Builder(Uri.parse(it))
                        .setId(SIDELOADED)
                        .setMimeType(MimeTypes.TEXT_VTT)
                        .setLanguage(media.subtitleLanguage)
                        .build()
                },
            ),
        )
        .apply { if (media.live) setLiveConfiguration(liveConfiguration()) }
        .build()
