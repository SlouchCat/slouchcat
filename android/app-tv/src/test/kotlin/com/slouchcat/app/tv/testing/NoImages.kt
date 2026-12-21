package com.slouchcat.app.tv.testing

import android.content.Context
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.remember
import androidx.compose.ui.platform.LocalContext
import coil3.ImageLoader
import coil3.intercept.Interceptor
import coil3.request.ErrorResult
import com.slouchcat.app.tv.ui.LocalTvImageLoader
import java.io.IOException

/**
 * No picture loads in a test: the app's loader would ask the fake server's address over the real
 * network, and when that fails is a matter of luck. A picture that does not load says so at once
 * instead. A test about pictures provides a loader of its own inside.
 */
@Composable
internal fun WithoutImages(content: @Composable () -> Unit) {
    val context = LocalContext.current
    CompositionLocalProvider(LocalTvImageLoader provides remember(context) { noImages(context) }, content = content)
}

private fun noImages(context: Context): ImageLoader = ImageLoader.Builder(context)
    .components { add(Interceptor { chain -> ErrorResult(null, chain.request, IOException("no pictures in this test")) }) }
    .build()
