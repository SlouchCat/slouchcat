package com.slouchcat.core.browse.live

import com.slouchcat.core.api.generated.models.LiveChannelState
import com.slouchcat.core.browse.testing.testChannel
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** What both apps say about the state of a channel (contract 1.50.0 `not_permitted`, 1.54.0 `source_off`). */
class LiveChannelStatusTest {
    @Test
    fun aMissingConfirmationIsNoOutage() {
        assertEquals(LiveChannelStatus.Disturbed, testChannel(1, state = LiveChannelState.DISTURBED).status)
        assertEquals(LiveChannelStatus.NotPermitted, testChannel(1, state = LiveChannelState.NOT_PERMITTED).status)
        assertEquals(LiveChannelStatus.SourceOff, testChannel(1, state = LiveChannelState.SOURCE_OFF).status)
    }

    @Test
    fun aSourceTurnedOffBlocksLikeAMissingConfirmationButIsNoneOfIt() {
        val off = testChannel(1, state = LiveChannelState.SOURCE_OFF)
        assertEquals(
            listOf(null, LiveChannelStatus.SourceOff, LiveChannelStatus.SourceOff),
            listOf(ProgrammeTime.Past, ProgrammeTime.Running, ProgrammeTime.Future).map(off::statusAt),
        )
        assertTrue(off.blocked)
        assertFalse(off.notPermitted)
        assertTrue(testChannel(1, state = LiveChannelState.NOT_PERMITTED).blocked)
        assertFalse(testChannel(1, state = LiveChannelState.DISTURBED).blocked)
        assertFalse(testChannel(1).blocked)
    }

    @Test
    fun anOutageIsOnlyOfWhatRunsAndAMissingConfirmationAlsoOfWhatIsToCome() {
        val disturbed = testChannel(1, state = LiveChannelState.DISTURBED)
        val refused = testChannel(1, state = LiveChannelState.NOT_PERMITTED)
        assertEquals(listOf(null, LiveChannelStatus.Disturbed, null), listOf(ProgrammeTime.Past, ProgrammeTime.Running, ProgrammeTime.Future).map(disturbed::statusAt))
        assertEquals(
            listOf(null, LiveChannelStatus.NotPermitted, LiveChannelStatus.NotPermitted),
            listOf(ProgrammeTime.Past, ProgrammeTime.Running, ProgrammeTime.Future).map(refused::statusAt),
        )
        assertTrue(refused.notPermitted)
        assertFalse(disturbed.notPermitted)
    }

    @Test
    fun everyOtherStateSaysNothingAlsoOneOfANewerServer() {
        for (state in LiveChannelState.entries - setOf(LiveChannelState.DISTURBED, LiveChannelState.NOT_PERMITTED, LiveChannelState.SOURCE_OFF)) {
            assertNull(state.value, testChannel(1, state = state).status)
        }
    }
}
