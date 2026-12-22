package com.slouchcat.app.tv.livetv

import androidx.lifecycle.SavedStateHandle
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * M-1 of the code review of the correction round of 7c: the guide asked for by «Aufnahmen» opens
 * once per request, also across a process death (the saved values of the page come back in a new
 * [SavedStateHandle]).
 */
class LiveTvGuideRequestTest {
    /** The values a process death keeps: a new handle from the saved ones. */
    private fun SavedStateHandle.afterDeath() = SavedStateHandle(keys().associateWith { get<Any?>(it) })

    @Test
    fun aNewPageWithTheGuideOpensItOnceAlsoAfterAProcessDeath() {
        val handle = SavedStateHandle()
        val request = LiveTvGuideRequest(handle, withGuide = true)
        assertTrue(request.pending.value)
        assertTrue(request.take())
        assertFalse(request.pending.value)
        assertFalse(request.take())
        // The page comes back after a process death with the same route: no second guide.
        val again = LiveTvGuideRequest(handle.afterDeath(), withGuide = true)
        assertFalse(again.pending.value)
        assertFalse(again.take())
    }

    @Test
    fun aDeathBeforeTheGuideOpenedKeepsTheRequest() {
        val handle = SavedStateHandle()
        LiveTvGuideRequest(handle, withGuide = true)
        val again = LiveTvGuideRequest(handle.afterDeath(), withGuide = true)
        assertTrue(again.take())
        assertFalse(again.take())
    }

    @Test
    fun aPageInTheStackOpensItOncePerAsk() {
        val handle = SavedStateHandle()
        val request = LiveTvGuideRequest(handle, withGuide = false)
        assertFalse(request.pending.value)
        assertFalse(request.take())
        LiveTvGuideRequest.ask(handle)
        assertTrue(request.pending.value)
        assertTrue(request.take())
        assertFalse(request.take())
        assertFalse(LiveTvGuideRequest(handle.afterDeath(), withGuide = false).take())
        // Asked again (another way from «Aufnahmen»): it opens again, once.
        LiveTvGuideRequest.ask(handle)
        assertTrue(request.take())
        assertFalse(request.take())
    }
}
