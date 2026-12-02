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

    /**
     * Every stream of the channel belongs to a source the administrator turned off (contract 1.54.0,
     * `14` 18): dimmed, the word «Ausgeschaltet» and who can change it, without a lock and without the
     * warning colour. Never the name of the source.
     */
    SourceOff,
}

/**
 * Whether nothing «runs» on a channel with this status for a viewer: no «Läuft», no progress, and the
 * status holds for every programme that is not over (`14` 16 and 18). An outage only holds for now.
 */
val LiveChannelStatus.blocks: Boolean
    get() = when (this) {
        LiveChannelStatus.Disturbed -> false
        LiveChannelStatus.NotPermitted, LiveChannelStatus.SourceOff -> true
    }

/**
 * The [LiveChannelStatus] of a channel. Every other state says nothing, also one a newer server adds
 * (`docs/dev/VERTRAEGLICHKEIT.md`): it reads as `UNKNOWN_DEFAULT_OPEN_API`, the same as `unknown`.
 */
val LiveChannel.status: LiveChannelStatus?
    get() = when (state) {
        LiveChannelState.DISTURBED -> LiveChannelStatus.Disturbed
        LiveChannelState.NOT_PERMITTED -> LiveChannelStatus.NotPermitted
        LiveChannelState.SOURCE_OFF -> LiveChannelStatus.SourceOff
        LiveChannelState.OK, LiveChannelState.UNKNOWN, LiveChannelState.UNKNOWN_DEFAULT_OPEN_API -> null
    }

/** The channel waits for the confirmation of the administrator. */
val LiveChannel.notPermitted: Boolean get() = status == LiveChannelStatus.NotPermitted

/**
 * Nothing «runs» on the channel for a viewer ([LiveChannelStatus.blocks]): it waits for the
 * confirmation of the administrator, or its source is turned off. Switching on stays possible.
 */
val LiveChannel.blocked: Boolean get() = status?.blocks == true

/**
 * What a programme at [time] shows of its channel's [status]: an outage only where it runs now (it
 * may be over by a later one), a status that [blocks] also where it is to come; nothing where it is
 * past.
 */
fun LiveChannel.statusAt(time: ProgrammeTime): LiveChannelStatus? = when (time) {
    ProgrammeTime.Running -> status
    ProgrammeTime.Future -> status?.takeIf { it.blocks }
    ProgrammeTime.Past -> null
}
