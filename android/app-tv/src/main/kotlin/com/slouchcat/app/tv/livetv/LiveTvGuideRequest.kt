package com.slouchcat.app.tv.livetv

import androidx.lifecycle.SavedStateHandle
import com.slouchcat.app.tv.browse.LiveTvRoute
import kotlinx.coroutines.flow.StateFlow

/**
 * The guide asked for on the page «Fernsehen» by «Programmführer» of the page «Aufnahmen» (W-7 of
 * the design review of 7c, M-1 of the code review of its correction round): a new page opened with
 * [LiveTvRoute.guide], or the page already in the stack that «Aufnahmen» went back to ([ask]). The
 * guide opens once per request; the request lives in the page's [handle], so neither a return to
 * the page nor a process death opens it a second time, and a death before it opened does not lose it.
 */
internal class LiveTvGuideRequest(private val handle: SavedStateHandle, withGuide: Boolean) {
    init {
        if (withGuide && !handle.contains(KEY)) handle[KEY] = true
    }

    /** Whether the guide waits to open. */
    val pending: StateFlow<Boolean> = handle.getStateFlow(KEY, false)

    /** `true` once for a request: the guide opens now. */
    fun take(): Boolean {
        if (handle.get<Boolean>(KEY) != true) return false
        handle[KEY] = false
        return true
    }

    companion object {
        private const val KEY = "livetv-guide-request"

        /** The page of [handle] is to open its guide (it is in the stack and comes to the front). */
        fun ask(handle: SavedStateHandle) {
            handle[KEY] = true
        }
    }
}
