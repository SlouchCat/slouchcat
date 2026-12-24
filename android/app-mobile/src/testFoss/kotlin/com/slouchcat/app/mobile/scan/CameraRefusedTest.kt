package com.slouchcat.app.mobile.scan

import android.content.Context
import androidx.activity.ComponentActivity
import androidx.activity.compose.LocalActivityResultRegistryOwner
import androidx.activity.result.ActivityResultRegistry
import androidx.activity.result.ActivityResultRegistryOwner
import androidx.activity.result.contract.ActivityResultContract
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.core.app.ActivityOptionsCompat
import androidx.test.core.app.ApplicationProvider
import com.slouchcat.app.mobile.testing.assertEveryControlLabelledAndTappable
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.strings.R
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

private fun s(id: Int): String = ApplicationProvider.getApplicationContext<Context>().getString(id)

/** The camera refused: the page shows why and the way to the settings, and nothing to aim at. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class CameraRefusedTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    /** Answers the question for the permission with no. */
    private val refusing = object : ActivityResultRegistryOwner {
        override val activityResultRegistry = object : ActivityResultRegistry() {
            override fun <I, O> onLaunch(requestCode: Int, contract: ActivityResultContract<I, O>, input: I, options: ActivityOptionsCompat?) {
                dispatchResult(requestCode, false)
            }
        }
    }

    private fun refused() {
        compose.setContent {
            CompositionLocalProvider(LocalActivityResultRegistryOwner provides refusing) {
                SlouchcatTheme { ScanPage(flavorScanner(), loading = false, aim = "Aim here", actions = ScanActions(), insets = WindowInsets(0)) }
            }
        }
        compose.onNodeWithText(s(R.string.app_tv_scan_denied)).assertIsDisplayed()
        compose.onNodeWithText(s(R.string.app_tv_scan_settings)).assertIsDisplayed()
        compose.onNodeWithContentDescription(s(R.string.app_tv_scan_close)).assertIsDisplayed()
        compose.onNodeWithText("Aim here").assertDoesNotExist()
        compose.assertEveryControlLabelledAndTappable()
    }

    @Test @Config(qualifiers = "w412dp-h915dp")
    fun refusedPhone() = refused()

    @Test @Config(qualifiers = "w1280dp-h800dp-land")
    fun refusedTablet() = refused()
}
