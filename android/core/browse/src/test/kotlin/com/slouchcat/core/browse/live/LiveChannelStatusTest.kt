package com.slouchcat.core.browse.live

import com.slouchcat.core.api.generated.models.LiveChannelState
import com.slouchcat.core.browse.testing.testChannel
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** What both apps say about the state of a channel (contract 1.50.0 `not_permitted`). */
class LiveChannelStatusTest {
    @Test
    fun aMissingConfirmationIsNoOutage() {
        assertEquals(LiveChannelStatus.Disturbed, testChannel(1, state = LiveChannelState.DISTURBED).status)
        assertEquals(LiveChannelStatus.NotPermitted, testChannel(1, state = LiveChannelState.NOT_PERMITTED).status)
    }

    @Test
    fun everyOtherStateSaysNothingAlsoOneOfANewerServer() {
        for (state in LiveChannelState.entries - setOf(LiveChannelState.DISTURBED, LiveChannelState.NOT_PERMITTED)) {
            assertNull(state.value, testChannel(1, state = state).status)
        }
    }
}
