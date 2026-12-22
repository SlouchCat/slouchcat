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
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.SemanticsPropertyKey
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.slouchcat.app.mobile.livetv.LiveLogo
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatType

/** Test tag of the fallback card. */
internal const val RECORDING_FALLBACK_TAG = "recording-fallback"

/** The title the fallback card draws, for tests only: no service reads this key. */
internal val FallbackTitle = SemanticsPropertyKey<String>("RecordingFallbackTitle")

/** Test tag of the content of the fallback card (logo and texts). */
internal const val RECORDING_FALLBACK_CONTENT_TAG = "recording-fallback-content"

/**
 * The fallback card of a recording without a picture (concept 32 E-M8, 14.4; mockup «Sportkarte»):
 * no photo and no frame from the video (rule 3), but the channel's logo on top, an [overline] (the
 * programme's subtitle, else the channel), the [title] and a [line] with date and length, on the
 * gradient `s3` to `s1` the app draws for a missing cover. Decorative for the screen reader: the
 * card around it names the recording. Drawn in the cover box of a [com.slouchcat.app.mobile.media.MediaCard]
 * (its `image`) or on its own. [topInset] keeps the logo below the card's state word on the cover
 * (W4 of the design review of 7b).
 */
@Composable
internal fun RecordingFallback(logo: String?, overline: String, title: String, line: String, modifier: Modifier = Modifier, topInset: Dp = 0.dp) {
    val c = SlouchcatTheme.colors
    Box(
        modifier
            .fillMaxSize()
            .background(Brush.verticalGradient(listOf(c.s3, c.s1)))
            .padding(10.dp)
            .testTag(RECORDING_FALLBACK_TAG),
    ) {
        // Decorative: each text is silent (the logo has no description), the card names the recording.
        Column(Modifier.fillMaxSize().padding(top = topInset).testTag(RECORDING_FALLBACK_CONTENT_TAG), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            LiveLogo(logo, LOGO, maxWidth = LOGO * 2)
            Spacer(Modifier.weight(1f))
            Text(overline, style = SlouchcatType.caption, color = c.tx2, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.clearAndSetSemantics {})
            Text(title, style = SlouchcatType.strong, color = c.tx, maxLines = 3, overflow = TextOverflow.Ellipsis, modifier = Modifier.clearAndSetSemantics { this[FallbackTitle] = title })
            Text(line, style = SlouchcatType.caption, color = c.tx3, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.clearAndSetSemantics {})
        }
    }
}

private val LOGO = 28.dp

/**
 * The room the state word of a [com.slouchcat.app.mobile.media.MediaCard] takes at the top of the
 * cover, less the card's own padding of 10 dp: its offset (6 dp), its padding (2 dp twice), two
 * lines of its text at the font of the device (the word may wrap, B2), and 4 dp of air.
 */
@Composable
internal fun fallbackTagInset(): Dp = with(LocalDensity.current) { 6.dp + 4.dp + SlouchcatType.badge.lineHeight.toDp() * 2 + 4.dp - 10.dp }
