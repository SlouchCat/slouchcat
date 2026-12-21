package com.slouchcat.app.mobile.livetv

import com.slouchcat.app.mobile.browse.LiveTvRoute
import com.slouchcat.app.mobile.browse.RecordingsRoute
import com.slouchcat.app.mobile.push.PushChannel
import com.slouchcat.app.mobile.shell.AppLink
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** The address of the notifications about recordings (concept 32, 15; package 7 step A, L-3). */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class RecordingsAddressTest {
    @Test
    fun theRecordingsAddressOpensTheRecordingsUnderStart() {
        val feature = LiveTvFeature()
        // B6: the push messages about recordings open the page «Aufnahmen».
        assertEquals(AppLink("start", listOf(RecordingsRoute())), feature.link("/tv/recordings"))
        assertEquals(AppLink("start", listOf(LiveTvRoute)), feature.link("tv"))
        assertNull(feature.link("/tv/recordings/01J00000000000000000000001"))
        assertNull(feature.link("/items/1"))
    }

    @Test
    fun aPushAboutARecordingGoesToTheGeneralChannel() {
        assertEquals(PushChannel.General, PushChannel.of("/tv/recordings"))
    }
}
