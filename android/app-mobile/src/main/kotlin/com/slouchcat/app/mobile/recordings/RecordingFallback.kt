package com.slouchcat.app.mobile.recordings

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.slouchcat.app.mobile.livetv.LiveLogo
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatType

/** Test tag of the fallback card. */
internal const val RECORDING_FALLBACK_TAG = "recording-fallback"

/**
 * The fallback card of a recording without a picture (concept 32 E-M8, 14.4; mockup «Sportkarte»):
 * no photo and no frame from the video (rule 3), but the channel's logo on top, an [overline] (the
 * programme's subtitle, else the channel), the [title] and a [line] with date and length, on the
 * gradient `s3` to `s1` the app draws for a missing cover. Decorative for the screen reader: the
 * card around it names the recording. Drawn in the cover box of a [com.slouchcat.app.mobile.media.MediaCard]
 * (its `image`) or on its own.
 */
@Composable
internal fun RecordingFallback(logo: String?, overline: String, title: String, line: String, modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    Box(
        modifier
            .fillMaxSize()
            .background(Brush.verticalGradient(listOf(c.s3, c.s1)))
            .padding(10.dp)
            .testTag(RECORDING_FALLBACK_TAG)
            .clearAndSetSemantics {},
    ) {
        Column(Modifier.fillMaxSize(), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            LiveLogo(logo, LOGO, maxWidth = LOGO * 2)
            Spacer(Modifier.weight(1f))
            Text(overline, style = SlouchcatType.caption, color = c.tx2, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Text(title, style = SlouchcatType.strong, color = c.tx, maxLines = 3, overflow = TextOverflow.Ellipsis)
            Text(line, style = SlouchcatType.caption, color = c.tx3, maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
    }
}

private val LOGO = 28.dp
