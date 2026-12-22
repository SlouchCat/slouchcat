package com.slouchcat.app.mobile.notifications

import com.slouchcat.core.api.generated.models.EventType
import com.slouchcat.core.strings.R
import org.junit.Assert.assertEquals
import org.junit.Test

/** H-13 of the review of 7b: «Wünsche: Freigabe nötig» only for its own kind; a kind a newer server sends has a neutral name. */
class EventNameTest {
    @Test
    fun everyKindHasItsOwnNameAndAnUnknownOneANeutralOne() {
        assertEquals(R.string.settings_notifications_events_wish_review, eventNameRes(EventType.WISH_REVIEW))
        assertEquals(R.string.settings_notifications_events_recording_failed, eventNameRes(EventType.RECORDING_FAILED))
        assertEquals(R.string.settings_notifications_events_other, eventNameRes(EventType.UNKNOWN_DEFAULT_OPEN_API))
    }
}
