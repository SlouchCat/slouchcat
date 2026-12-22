package com.slouchcat.app.mobile.media

import android.content.res.Resources
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.collapse
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.expand
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import coil3.compose.AsyncImage
import coil3.compose.AsyncImagePainter
import com.slouchcat.app.mobile.common.LoadableContent
import com.slouchcat.core.design.EmptyState
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatIconButton
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatType
import com.slouchcat.core.design.gutter
import com.slouchcat.core.design.isWideLayout
import com.slouchcat.core.media.ImageSet
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.strings.R
import kotlinx.coroutines.flow.Flow

/*
 * What the detail pages (title, person, the recordings of concept 32) share (code review m-10): the
 * states before the page is there, the round buttons over the picture, the head (picture with its
 * shade, cover, title or logo, facts; building block c of concept 32), the text that opens with
 * «Mehr anzeigen», and the snackbar of a page's messages.
 */

/**
 * The measures of the head of a detail page (mockup `/item/:i`): on the phone the picture is
 * [HERO_PHONE] high and the head begins [HEAD_OVERLAP] above its end; from 700 dp the picture is
 * [HERO_WIDE] high, the columns begin at [WIDE_TOP] and the cover column is [COVER_WIDE] wide.
 */
object DetailSizes {
    val HERO_PHONE = 300.dp
    val HERO_WIDE = 460.dp
    val HEAD_OVERLAP = 92.dp
    val WIDE_TOP = 224.dp
    val COVER_WIDE = 272.dp
}

/**
 * The picture behind the head (`.dt-bg`): the [backdrop], else the [blurred] cover, else the
 * surface; the shade from the page's background (top and bottom), from 700 dp also from the left.
 */
@Composable
fun DetailHero(backdrop: ImageSet, title: String, wide: Boolean, modifier: Modifier = Modifier, blurred: ImageSet = ImageSet.NONE) {
    val c = SlouchcatTheme.colors
    Box(modifier.background(c.s1)) {
        if (!backdrop.isEmpty) {
            MediaImage(backdrop, title, Modifier.fillMaxSize(), placeholder = false)
        } else if (!blurred.isEmpty) {
            BlurredImage(blurred, Modifier.fillMaxSize())
        }
        val bg = c.bg
        Box(
            Modifier.fillMaxSize().background(
                Brush.verticalGradient(
                    0f to bg.copy(alpha = if (wide) 0.4f else 0.45f),
                    (if (wide) 0.22f else 0.28f) to Color.Transparent,
                    (if (wide) 0.5f else 0.62f) to bg.copy(alpha = if (wide) 0f else 0.4f),
                    1f to bg,
                ),
            ),
        )
        if (wide) {
            Box(Modifier.fillMaxSize().background(Brush.horizontalGradient(0f to bg.copy(alpha = 0.88f), 0.42f to bg.copy(alpha = 0.45f), 0.72f to Color.Transparent)))
        }
    }
}

/** The cover in front (`.dt-poster`) at [ratio] with its frame; [content] draws the picture (or a fallback card). */
@Composable
fun DetailCover(ratio: Float, modifier: Modifier = Modifier, content: @Composable BoxScope.() -> Unit) {
    val c = SlouchcatTheme.colors
    val shape = RoundedCornerShape(16.dp)
    Box(modifier.aspectRatio(ratio).clip(shape).border(BorderStroke(1.dp, c.line), shape), content = content)
}

/** The title logo, else the title (`.dt-title`); the logo is said as the title, both are the heading. */
@Composable
fun DetailTitle(title: String, logo: ImageSet, centered: Boolean, wide: Boolean = isWideLayout()) {
    val c = SlouchcatTheme.colors
    var failed by remember(logo) { mutableStateOf(false) }
    val url = logo.pick(if (wide) 880 else 640)
    if (url != null && !failed) {
        val loader = LocalMediaImageLoader.current
        val modifier = Modifier
            .heightIn(max = if (wide) 120.dp else 92.dp)
            .widthIn(max = if (wide) 440.dp else 320.dp)
            .semantics { contentDescription = title; heading() }
        val onState: (AsyncImagePainter.State) -> Unit = { if (it is AsyncImagePainter.State.Error) failed = true }
        val alignment = if (centered) Alignment.Center else Alignment.CenterStart
        if (loader != null) {
            AsyncImage(url, contentDescription = null, imageLoader = loader, contentScale = ContentScale.Fit, alignment = alignment, modifier = modifier, onState = onState)
        } else {
            AsyncImage(url, contentDescription = null, contentScale = ContentScale.Fit, alignment = alignment, modifier = modifier, onState = onState)
        }
    } else {
        Text(
            title,
            style = SlouchcatType.pageTitle.copy(fontSize = if (wide) 40.sp else 28.sp, lineHeight = if (wide) 46.sp else 32.sp, fontWeight = FontWeight.ExtraBold),
            color = c.tx,
            textAlign = if (centered) TextAlign.Center else TextAlign.Start,
            modifier = Modifier.semantics { heading() },
        )
    }
}

/**
 * The line of facts under the title (`.dt-meta`): the [parts] side by side with the separator
 * between them, wrapping; each part gets the line's style.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun DetailFacts(parts: List<@Composable (TextStyle) -> Unit>, centered: Boolean, wide: Boolean = isWideLayout()) {
    if (parts.isEmpty()) return
    val c = SlouchcatTheme.colors
    val separator = stringResource(R.string.format_separator).trim()
    FlowRow(
        horizontalArrangement = Arrangement.spacedBy(8.dp, if (centered) Alignment.CenterHorizontally else Alignment.Start),
        verticalArrangement = Arrangement.spacedBy(4.dp),
        itemVerticalAlignment = Alignment.CenterVertically,
    ) {
        val style = SlouchcatType.bodySmall.copy(fontSize = if (wide) 15.sp else 14.sp)
        parts.forEachIndexed { i, part ->
            if (i > 0) Text(separator, style = style, color = c.tx3)
            part(style)
        }
    }
}

/** A part of [DetailFacts] that is only text. */
fun factText(text: String, centered: Boolean = false): @Composable (TextStyle) -> Unit = { style ->
    Text(text, style = style, color = SlouchcatTheme.colors.tx2, textAlign = if (centered) TextAlign.Center else TextAlign.Start)
}

/**
 * A detail page that is not there yet: the spinner, «not found» as an empty state ([notFoundTitle],
 * [notFoundBody], [icon]), any other error with «Erneut versuchen».
 */
@Composable
fun DetailState(state: Loadable<*>, notFoundTitle: String, notFoundBody: String, icon: SlouchcatIcon, onRetry: () -> Unit) {
    when (state) {
        is Loadable.Failed -> Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(start = gutter(), end = gutter(), top = 88.dp)) {
            if (state.error == LoadError.NotFound) {
                EmptyState(notFoundTitle, body = notFoundBody, icon = icon)
            } else {
                LoadableContent(state, onRetry = onRetry) {}
            }
        }
        is Loadable.Ready -> Unit
        else -> LoadableContent(state, onRetry = onRetry, modifier = Modifier.padding(top = 72.dp)) {}
    }
}

/** A round button over the picture of a detail page (mockup `topBack`): back, the search. */
@Composable
fun RoundIcon(icon: SlouchcatIcon, label: String, onClick: () -> Unit, modifier: Modifier = Modifier) {
    Box(modifier.padding(2.dp).clip(CircleShape).background(SlouchcatTheme.colors.scrim)) {
        SlouchcatIconButton(icon, contentDescription = label, onClick = onClick)
    }
}

/**
 * A long text in [lines] lines with [more]/[less] below it when it is longer (`.dt-ov`, web
 * `Biography`). The screen reader hears «zugeklappt»/«aufgeklappt» and may expand or collapse it
 * (code review L-2).
 */
@Composable
fun ClampedText(
    text: String,
    open: Boolean,
    onToggle: () -> Unit,
    more: String,
    less: String,
    style: TextStyle,
    lines: Int,
    modifier: Modifier = Modifier,
) {
    val c = SlouchcatTheme.colors
    var clamped by remember(text) { mutableStateOf(false) }
    Column(modifier) {
        Text(
            text,
            style = style,
            color = c.tx2,
            maxLines = if (open) Int.MAX_VALUE else lines,
            overflow = TextOverflow.Ellipsis,
            onTextLayout = { if (!open) clamped = it.hasVisualOverflow },
        )
        if (clamped || open) {
            val state = stringResource(if (open) R.string.app_state_expanded else R.string.app_state_collapsed)
            Box(
                Modifier
                    .clip(RoundedCornerShape(8.dp))
                    .clickable(role = Role.Button, onClick = onToggle)
                    .semantics {
                        stateDescription = state
                        if (open) collapse { onToggle(); true } else expand { onToggle(); true }
                    }
                    .heightIn(min = 48.dp)
                    .padding(end = 8.dp),
                contentAlignment = Alignment.CenterStart,
            ) {
                Text(
                    if (open) less else more,
                    style = SlouchcatType.bodySmall.copy(fontSize = 14.5.sp, textDecoration = TextDecoration.Underline),
                    color = c.tx,
                )
            }
        }
    }
}

/** Shows each message of a page's [messages] in [snackbar], its text from [text]. */
@Composable
fun <M> ShowMessages(messages: Flow<M>, snackbar: SnackbarHostState, text: Resources.(M) -> String) {
    val resources = LocalResources.current
    LaunchedEffect(messages) {
        messages.collect { message -> snackbar.showSnackbar(resources.text(message)) }
    }
}

/** The thin bar of how far a title is watched (shared by the details, the episode lines and the guide). */
@Composable
fun ProgressBar(share: Float, modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    Box(modifier.fillMaxWidth().height(4.dp).clip(RoundedCornerShape(2.dp)).background(c.s3)) {
        Box(Modifier.fillMaxWidth(share.coerceAtLeast(0.03f)).height(4.dp).background(c.accent))
    }
}
