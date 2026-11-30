package com.slouchcat.core.browse.live

import com.slouchcat.core.api.generated.models.LiveChannel
import com.slouchcat.core.api.generated.models.LiveChannelState

/** Why a channel does not play, as both apps show it in lists, cards, the guide and the player. */
enum class LiveChannelStatus {
    /** An outage: «Gestört · Gerade nicht erreichbar» in the warning colour (concept 28 `14` 3.2). */
    Disturbed,

    /**
     * A missing confirmation, not an outage (contract 1.50.0): a lock without the warning colour,
     * «Noch nicht freigegeben» and who can change it. Never an address, a host or the source's name.
     */
    NotPermitted,
}

/**
 * The [LiveChannelStatus] of a channel. Every other state says nothing, also one a newer server adds
 * (`docs/dev/VERTRAEGLICHKEIT.md`): it reads as `UNKNOWN_DEFAULT_OPEN_API`, the same as `unknown`.
 */
val LiveChannel.status: LiveChannelStatus?
    get() = when (state) {
        LiveChannelState.DISTURBED -> LiveChannelStatus.Disturbed
        LiveChannelState.NOT_PERMITTED -> LiveChannelStatus.NotPermitted
        LiveChannelState.OK, LiveChannelState.UNKNOWN, LiveChannelState.UNKNOWN_DEFAULT_OPEN_API -> null
    }

/** The channel waits for the confirmation of the administrator: nothing «runs» there for a viewer. */
val LiveChannel.notPermitted: Boolean get() = status == LiveChannelStatus.NotPermitted

/**
 * What a programme at [time] shows of its channel's [status]: an outage only where it runs now (it
 * may be over by a later one), a missing confirmation also where it is to come; nothing where it
 * is past.
 */
fun LiveChannel.statusAt(time: ProgrammeTime): LiveChannelStatus? = when (time) {
    ProgrammeTime.Running -> status
    ProgrammeTime.Future -> status.takeIf { it == LiveChannelStatus.NotPermitted }
    ProgrammeTime.Past -> null
}
