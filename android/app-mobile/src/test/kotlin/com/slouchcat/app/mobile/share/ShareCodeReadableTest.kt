package com.slouchcat.app.mobile.share

import androidx.activity.ComponentActivity
import androidx.compose.material3.SnackbarHostState
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import com.google.zxing.BinaryBitmap
import com.google.zxing.RGBLuminanceSource
import com.google.zxing.common.HybridBinarizer
import com.google.zxing.qrcode.QRCodeReader
import com.slouchcat.core.api.crypto.Base64Url
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.session.ServerCode
import com.slouchcat.core.strings.R
import okhttp3.HttpUrl.Companion.toHttpUrl
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/** The code as drawn (native graphics), read back by a QR reader: the picture carries the server code. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36], qualifiers = "w412dp-h915dp-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class ShareCodeReadableTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    @Test
    fun aReaderFindsTheServerInThePicture() {
        val address = "https://media.example.test".toHttpUrl()
        val key = Base64Url.encode(ByteArray(32) { (it * 7).toByte() })
        val shared = SharedAddress(address, ServerCode.encode(address, key))
        compose.setContent {
            SlouchcatTheme {
                ShareServerScreen(ShareServerUiState(Loadable.Ready(SharedServer(shared, null, true))), SnackbarHostState(), {}, {}, {}, {})
            }
        }
        val label = compose.activity.getString(R.string.app_share_codeLabel, shared.text)
        val picture = compose.onNodeWithContentDescription(label).captureToImage().asAndroidBitmap()
        val pixels = IntArray(picture.width * picture.height).also { picture.getPixels(it, 0, picture.width, 0, 0, picture.width, picture.height) }
        val text = QRCodeReader().decode(BinaryBitmap(HybridBinarizer(RGBLuminanceSource(picture.width, picture.height, pixels)))).text
        assertEquals(ServerCode.Read.Ok(address, key), ServerCode.read(text))
    }
}
