package com.slouchcat.app.mobile.live

import kotlinx.serialization.Serializable
import kotlin.reflect.KClass

/*
 * The routes of the recordings in the phone app (concept 28 stage 5, `14` 2: `live/recordings`,
 * `live/recording/{id}`, the player, `live/scheduled`, `live/scheduled/warnings`,
 * `live/recordings/profiles`). Only `LiveTvFeature` registers them; an entry leads there only while
 * the server says the profile has the right «Aufnahmen» (LS-14: «Aufnahmen meiner Profile»).
 */

/** LS-08 «Meine Aufnahmen» (`14` 3.8); [sort] a `LiveRecordingSort` by name («Aufnahmen aufräumen» of LS-12: by size). */
@Serializable
data class LiveRecordingsRoute(val sort: String? = null)

/** LS-09 «Aufnahme-Detail» (`14` 3.9) of the recording [id]. */
@Serializable
data class LiveRecordingRoute(val id: String)

/**
 * LS-10 «Aufnahme-Player» (`14` 3.10) of the recording [id]; [from] where it starts: [START] the
 * programme's start (after the pre-roll), [RESUME] the own position, [BEGINNING] the beginning of
 * the recording (with the pre-roll).
 */
@Serializable
data class LiveRecordingPlayRoute(val id: String, val from: String = START) {
    companion object {
        const val START = "start"
        const val RESUME = "resume"
        /** «Ab Aufnahmebeginn (mit Vorlauf)», as the web names it (`from=pre`). */
        const val BEGINNING = "pre"
    }
}

/** LS-11 «Geplant» (`14` 3.11), tab «Termine» only in stage 5. */
@Serializable
data object LiveScheduledRoute

/** LS-12 «Konflikte und Warnungen» (`14` 3.12). */
@Serializable
data object LiveWarningsRoute

/** LS-14 «Aufnahmen meiner Profile» (`14` 3.14), the primary profile only. */
@Serializable
data object LiveProfileRecordingsRoute

/** The pages of the recordings: the media entry «Live-TV» is marked on each (LS-14 too, when reached from there). */
val LIVE_RECORDING_ROUTES: Set<KClass<*>> = setOf(
    LiveRecordingsRoute::class,
    LiveRecordingRoute::class,
    LiveRecordingPlayRoute::class,
    LiveScheduledRoute::class,
    LiveWarningsRoute::class,
    LiveProfileRecordingsRoute::class,
)
