package com.slouchcat.core.media

import com.slouchcat.core.api.generated.models.LiveRecordingImageKind
import okhttp3.HttpUrl.Companion.toHttpUrl
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** The images of a recording and the logo of its channel (concept 32 package 7 step A). */
class RecordingImagesTest {
    private val images = ServerImages("https://media.example.test/slouchcat/".toHttpUrl())

    @Test
    fun aRecordingShowsOnlyTheImagesItsMatchHas() {
        val kinds = listOf(LiveRecordingImageKind.LiveRecordingImagePoster, LiveRecordingImageKind.LiveRecordingImageStill)
        val posters = images.recordingPosters(ulid(1), kinds)
        assertEquals(listOf(200, 400, 800), posters.sources.map { it.width })
        assertEquals("https://media.example.test/slouchcat/api/v1/live/recordings/${ulid(1)}/images/poster/w400", posters.pick(300))
        assertEquals("https://media.example.test/slouchcat/api/v1/live/recordings/${ulid(1)}/images/still/w1280", images.recordingStills(ulid(1), kinds).pick(1000))
        // No backdrop in the match, no match at all: no image (the card draws the channel, E-M8).
        assertTrue(images.recordingBackdrops(ulid(1), kinds).isEmpty)
        assertTrue(images.recordingPosters(ulid(1), null).isEmpty)
    }

    @Test
    fun theLogoOfARecordingsChannelComesByItsId() {
        assertEquals("https://media.example.test/slouchcat/api/v1/live/channels/7/logo", images.liveLogo(7))
        assertNull(images.liveLogo(null))
    }
}
