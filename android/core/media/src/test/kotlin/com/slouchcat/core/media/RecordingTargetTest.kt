package com.slouchcat.core.media

import com.slouchcat.core.api.generated.models.Notification
import org.junit.Assert.assertEquals
import org.junit.Test
import java.time.OffsetDateTime

/** An inbox entry about a recording leads to it (concept 32, 15; package 7 step A). */
class RecordingTargetTest {
    @Test
    fun anEntryAboutARecordingLeadsToIt() {
        val entry = Notification(
            id = 3,
            kind = Notification.Kind.RECORDING_FAILED,
            createdAt = OffsetDateTime.parse("2026-12-20T20:00:00Z"),
            recordingId = ulid(4),
        )
        assertEquals(NotificationTarget.Recording(ulid(4)), entry.target())
        assertEquals(NotificationTarget.None, entry.copy(recordingId = null).target())
    }
}
