package com.slouchcat.app.mobile.testing

import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material3.Text
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.unit.dp
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** H-f of the review of 7b: the lazy-list check lets nothing pass unchecked. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36], qualifiers = "w412dp-h915dp")
class ScrollChecksTest {
    @get:Rule
    val compose = createComposeRule()

    /** A control without a label, cut off at the right of a sideways row, is found. */
    @Test
    fun aControlCutOffSidewaysIsChecked() {
        compose.setContent {
            LazyColumn(Modifier.testTag("list")) {
                item {
                    Row(Modifier.horizontalScroll(rememberScrollState())) {
                        Box(Modifier.size(300.dp).clickable {}) { Text("one") }
                        Box(Modifier.size(300.dp).clickable {}) { Text("two") }
                        Box(Modifier.size(64.dp).clickable {})
                    }
                }
            }
        }
        val failure = runCatching { compose.assertEveryControlLabelledAndTappableInLazyList("list") }.exceptionOrNull()
        if (failure == null) fail("the control without a label passed")
        assertTrue("$failure", failure is AssertionError && failure.message.orEmpty().contains("without a label"))
    }
}
