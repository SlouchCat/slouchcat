package com.slouchcat.core.player

import androidx.annotation.OptIn
import androidx.media3.common.util.UnstableApi
import androidx.media3.extractor.ts.DefaultTsPayloadReaderFactory
import java.time.Duration

/**
 * The settings of the live TV player (concept 31, 11.2 and 5.7), in one place so a test can read
 * them. They are settings of the code, not measured values: the concept asks to confirm them on the
 * finished piece.
 */
@OptIn(UnstableApi::class)
object LiveTvBuffering {
    /** Play starts once this much is buffered; the server's burst fills it in one go (11.2). */
    const val START_MS = 300

    /** After a dropout the player waits for this much before it plays on (11.2). */
    const val AFTER_REBUFFER_MS = 1_000

    /**
     * The upper bound of the buffer (11.2: «rund 10 s»). The lower bound is the same, so the player
     * reads the long request without pause: a pause would hold the server's writes back until it
     * drops the viewer as too slow (5.4).
     */
    const val MAX_BUFFER_MS = 10_000

    /**
     * The buffer the rule «Abstand zu Live halten» (11.1) keeps: the start buffer after a dropout
     * (plan A.3 no. 11).
     */
    const val TARGET_BUFFER_MS = AFTER_REBUFFER_MS.toLong()

    /**
     * The TS reader takes I-frames without IDR as an entry point (11.2): without it Media3 does not
     * start channels that seldom or never send an IDR frame.
     */
    const val TS_FLAGS = DefaultTsPayloadReaderFactory.FLAG_ALLOW_NON_IDR_KEYFRAMES

    /** The player keeps its decoders for the whole time in full screen (11.2). */
    const val FOREGROUND_MODE = true

    /**
     * How long the device waits for the next bytes of the stream (5.7: «Lesefrist der Geräte 15 s»);
     * the server sends a sign of life every second.
     */
    val READ_TIMEOUT: Duration = Duration.ofSeconds(15)

    /** The request has no end: no limit for the whole call. */
    val CALL_TIMEOUT: Duration = Duration.ZERO
}
