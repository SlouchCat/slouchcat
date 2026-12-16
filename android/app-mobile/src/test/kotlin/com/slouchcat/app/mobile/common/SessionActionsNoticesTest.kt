package com.slouchcat.app.mobile.common

import com.slouchcat.core.strings.R
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config

/**
 * N7: the notices of the shell keep a text and its format arguments as one value. A notice that
 * follows before the shell showed the one before neither takes its arguments away (a text with
 * «{{name}}» and no argument would throw) nor is lost when the first one is consumed.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class SessionActionsNoticesTest {
    @Test
    fun aNoticeKeepsItsArgumentsWhenAnotherFollowsBeforeItIsShown() {
        val resources = RuntimeEnvironment.getApplication().resources
        val notices = ShellNotices()
        notices.show(R.string.liveTv_favoriteFailed, "Sport")
        // The shell picked it up; another one comes before it is shown.
        val seen = notices.pending.value!!
        notices.show(R.string.app_downloads_backOnline)
        assertTrue(seen.text(resources).contains("Sport"))
        notices.consume(seen)
        assertEquals(ShellNotice(R.string.app_downloads_backOnline), notices.pending.value)
        notices.consume(notices.pending.value!!)
        assertEquals(null, notices.pending.value)
    }
}
