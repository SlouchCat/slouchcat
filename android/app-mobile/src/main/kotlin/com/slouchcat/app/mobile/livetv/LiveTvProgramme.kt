package com.slouchcat.app.mobile.livetv

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.isSpecified
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.progressBarRangeInfo
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import coil3.compose.AsyncImage
import coil3.compose.AsyncImagePainter
import com.slouchcat.app.mobile.media.LocalMediaImageLoader
import com.slouchcat.app.mobile.media.ProgressBar
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatType
import com.slouchcat.core.player.LiveGuideTimes
import com.slouchcat.core.player.LiveLogoRatios
import com.slouchcat.core.player.LiveNowNext
import com.slouchcat.core.strings.R
import java.time.Instant
import java.time.ZoneId

/** The clock of the device as the live screens read it: the moment and the zone (11.5: times in the device's zone). */
@Immutable
data class LiveTvClock(val now: Instant, val zone: ZoneId)

/** Test tags of now and next. */
object LiveTvProgrammeKeys {
    const val NOW = "livetv-now"
    const val NEXT = "livetv-next"
    const val PROGRESS = "livetv-progress"
    const val NO_GUIDE = "livetv-no-guide"
    const val LOGO = "livetv-logo"
}

/**
 * The logo of a channel from the server's cache (`getLiveChannelLogo`) through the app's image
 * loader, square in [size]. With a [maxWidth] beyond [size] it is [size] high and as wide as its
 * own proportion asks, up to [maxWidth] (square until it has loaded the first time; a logo seen
 * before starts with its proportion, [LiveLogoRatios]). No logo ([model] `null`) or
 * one that does not load leaves nothing: the number and the name beside it are the channel then,
 * never a broken image. Decorative: the line around it names the channel.
 */
@Composable
fun LiveLogo(model: Any?, size: Dp, modifier: Modifier = Modifier, maxWidth: Dp = size) {
    model ?: return
    var failed by remember(model) { mutableStateOf(false) }
    if (failed) return
    // The proportion of the loaded picture: a wide logo takes the width it needs, up to maxWidth.
    // A logo seen before starts with its proportion, so a change of channel does not move the line.
    var ratio by remember(model) { mutableFloatStateOf(LiveLogoRatios.shared.get(model) ?: 1f) }
    val box = if (maxWidth > size) Modifier.height(size).width((size * ratio).coerceAtMost(maxWidth)) else Modifier.size(size)
    val loaded: (AsyncImagePainter.State.Success) -> Unit = { state ->
        val intrinsic = state.painter.intrinsicSize
        if (intrinsic.isSpecified && intrinsic.width > 0f && intrinsic.height > 0f) {
            ratio = intrinsic.width / intrinsic.height
            LiveLogoRatios.shared.put(model, ratio)
        }
    }
    val image = modifier.then(box).clip(RoundedCornerShape(6.dp)).testTag(LiveTvProgrammeKeys.LOGO)
    val loader = LocalMediaImageLoader.current
    if (loader != null) {
        AsyncImage(model = model, contentDescription = null, imageLoader = loader, contentScale = ContentScale.Fit, onSuccess = loaded, onError = { failed = true }, modifier = image)
    } else {
        AsyncImage(model = model, contentDescription = null, contentScale = ContentScale.Fit, onSuccess = loaded, onError = { failed = true }, modifier = image)
    }
}

/**
 * «Jetzt» with its times and progress, «Danach» with its start (11.5, 13.4), or «Keine
 * Programmdaten» when [noGuide] is given. [tint]: the text colour over a picture. Texts wrap
 * instead of being cut at a large font, up to [lines] lines each.
 */
@Composable
fun NowAndNext(info: LiveNowNext, clock: LiveTvClock, modifier: Modifier = Modifier, noGuide: Boolean = true, tint: Color? = null, lines: Int = 2) {
    val c = SlouchcatTheme.colors
    val locale = LocalConfiguration.current.locales[0]
    val separator = stringResource(R.string.format_separator)
    if (info.empty) {
        if (noGuide) Text(stringResource(R.string.liveTv_noGuide), style = SlouchcatType.caption, color = tint ?: c.tx3, modifier = modifier.testTag(LiveTvProgrammeKeys.NO_GUIDE))
        return
    }
    fun time(at: Instant) = LiveGuideTimes.time(at, clock.zone, locale)
    Column(modifier, verticalArrangement = Arrangement.spacedBy(3.dp)) {
        info.now?.let { now ->
            val times = stringResource(R.string.liveTv_times, time(now.start.toInstant()), time(now.end.toInstant()))
            Text(
                stringResource(R.string.liveTv_now) + separator + now.title + separator + times,
                style = SlouchcatType.label,
                color = tint ?: c.tx,
                maxLines = lines,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.testTag(LiveTvProgrammeKeys.NOW),
            )
            val progress = info.progress ?: 0f
            val label = stringResource(R.string.liveTv_progress, now.title)
            ProgressBar(
                progress,
                Modifier.testTag(LiveTvProgrammeKeys.PROGRESS).semantics {
                    contentDescription = label
                    progressBarRangeInfo = ProgressBarRangeInfo(progress, 0f..1f)
                },
            )
        }
        info.next?.let { next ->
            Text(
                stringResource(R.string.liveTv_next) + separator + time(next.start.toInstant()) + separator + next.title,
                style = SlouchcatType.caption,
                color = tint ?: c.tx2,
                maxLines = lines,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.testTag(LiveTvProgrammeKeys.NEXT),
            )
        }
    }
}
