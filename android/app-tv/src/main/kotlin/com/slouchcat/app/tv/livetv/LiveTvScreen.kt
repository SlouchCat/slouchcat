package com.slouchcat.app.tv.livetv

import androidx.activity.compose.BackHandler
import androidx.annotation.StringRes
import androidx.compose.foundation.background
import androidx.compose.foundation.focusable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.tv.material3.Text
import com.slouchcat.app.tv.ui.BadgeTone
import com.slouchcat.app.tv.ui.TvBadge
import com.slouchcat.app.tv.ui.TvBusy
import com.slouchcat.app.tv.ui.TvButton
import com.slouchcat.app.tv.ui.TvButtonKind
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.app.tv.ui.TvIcon
import com.slouchcat.app.tv.ui.TvType
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.player.LiveTvController
import com.slouchcat.core.player.LiveTvError
import com.slouchcat.core.strings.R
import kotlinx.coroutines.delay

/** What the live TV screen asks of its page. */
interface LiveTvEvents {
    /** «Nochmals». */
    fun onRetry()

    /** Out of the full screen (the request ends with the page). */
    fun onBack()
}

/** Test tags of the live TV screen. */
object LiveTvKeys {
    const val PICTURE = "livetv-picture"
    const val OVERLAY = "livetv-overlay"
}

/**
 * «Fernsehen» in full screen (concept 31, 11.5; plan E.2): the picture of the first channel, its
 * name and «LIVE» for [OVERLAY_MS] from the first picture (OK shows them again), «Sender wird
 * geladen» after a second without picture, and a message with «Nochmals» where another attempt can
 * help. Back closes the overlay first, then leaves. Up, Down, digits, Play/Pause and Guide do
 * nothing in package 1. [surface] draws the player's picture behind everything.
 */
@Composable
fun LiveTvScreen(ui: LiveTvUi, events: LiveTvEvents, surface: @Composable () -> Unit) {
    val c = SlouchcatTheme.colors
    val channel = (ui.list as? ChannelList.Ready)?.channel
    val message = message(ui)
    Box(Modifier.fillMaxSize().background(c.bg)) {
        if (ui.list == ChannelList.Loading) ListLoading()
        if (channel != null && message == null) {
            surface()
            Picture(channel.name, ui.live.playing, ui.live.loading)
        }
        if (message != null) Message(message, events)
    }
}

/** The picture as the one control of the page: OK shows the name again, Back closes it first. */
@Composable
private fun Picture(name: String, playing: Boolean, loading: Boolean) {
    var overlay by remember { mutableStateOf(false) }
    var asked by remember { mutableIntStateOf(0) }
    LaunchedEffect(playing, asked) {
        if (!playing) return@LaunchedEffect
        overlay = true
        delay(OVERLAY_MS)
        overlay = false
    }
    BackHandler(enabled = overlay) { overlay = false }
    val focus = remember { FocusRequester() }
    val live = stringResource(R.string.liveTv_live)
    Box(
        Modifier.fillMaxSize()
            .testTag(LiveTvKeys.PICTURE)
            .focusRequester(focus)
            .onKeyEvent { event ->
                // OK shows the name again; every other key does nothing in package 1.
                if (event.type == KeyEventType.KeyDown && event.key in OK_KEYS) {
                    asked++
                    true
                } else {
                    false
                }
            }
            .focusable()
            .semantics {
                contentDescription = name
                onClick {
                    asked++
                    true
                }
            },
    ) {
        if (loading && !playing) TvBusy(stringResource(R.string.liveTv_loading), Modifier.align(Alignment.Center))
        if (overlay) {
            Row(
                Modifier.align(Alignment.BottomStart).fillMaxWidth().padding(horizontal = TvDimens.safeX, vertical = TvDimens.safeY).testTag(LiveTvKeys.OVERLAY),
                horizontalArrangement = Arrangement.spacedBy(TvDimens.l),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                TvBadge(live, tone = BadgeTone.Accent)
                Text(name, style = TvType.h2, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
        }
    }
    // The rail that had the focus is gone with the full screen: the picture takes it, once laid out.
    LaunchedEffect(playing) {
        withFrameNanos { }
        runCatching { focus.requestFocus() }
    }
}

/**
 * The channel list is on its way: the page holds the focus (Back leaves as always) and shows
 * «Sender wird geladen» after the same second as a picture that does not come.
 */
@Composable
private fun ListLoading() {
    var hint by remember { mutableStateOf(false) }
    val focus = remember { FocusRequester() }
    val title = stringResource(R.string.liveTv_title)
    Box(Modifier.fillMaxSize().focusRequester(focus).focusable().semantics { contentDescription = title }) {
        if (hint) TvBusy(stringResource(R.string.liveTv_loading), Modifier.align(Alignment.Center))
    }
    LaunchedEffect(Unit) {
        withFrameNanos { }
        runCatching { focus.requestFocus() }
    }
    LaunchedEffect(Unit) {
        delay(LiveTvController.LOADING_HINT_MS)
        hint = true
    }
}

/** A message: what happened, «Nochmals» where it helps, «Zurück». */
private data class Notice(@StringRes val title: Int, @StringRes val body: Int?, val retry: Boolean)

private fun message(ui: LiveTvUi): Notice? = when (ui.list) {
    ChannelList.Loading -> null
    ChannelList.NoChannel -> Notice(R.string.liveTv_noChannel, null, retry = false)
    ChannelList.NotAllowed -> Notice(R.string.liveTv_notAllowed, null, retry = false)
    ChannelList.Failed -> Notice(R.string.liveTv_disturbed, null, retry = true)
    is ChannelList.Ready -> when (val error = ui.live.error) {
        null -> null
        LiveTvError.Disturbed -> Notice(R.string.liveTv_disturbed, null, error.offersRetry)
        LiveTvError.NoSignal -> Notice(R.string.liveTv_noSignal, null, error.offersRetry)
        LiveTvError.NotPlayable -> Notice(R.string.liveTv_notPlayable, null, error.offersRetry)
        LiveTvError.SlotsBusy -> Notice(R.string.liveTv_slotsBusy, null, error.offersRetry)
        LiveTvError.ConversionsBusy -> Notice(R.string.liveTv_conversionsBusy, null, error.offersRetry)
        // The test mode opens no reception (rule 13): the app's own text for it.
        LiveTvError.Sandbox -> Notice(R.string.errors_code_sandbox, null, retry = false)
        LiveTvError.NotAllowed -> Notice(R.string.liveTv_notAllowed, null, retry = false)
        LiveTvError.WatchLimit -> Notice(R.string.player_watchLimit_title, R.string.player_watchLimit_bodyUnknown, retry = false)
        LiveTvError.StreamLimit -> Notice(R.string.player_streamLimit_title, R.string.player_streamLimit_bodyUnknown, retry = false)
        // The app returns to the sign-in or asks for an update (session events): nothing to offer here.
        LiveTvError.SignedOut, LiveTvError.AppTooOld -> Notice(R.string.liveTv_disturbed, null, retry = false)
    }
}

@Composable
private fun Message(notice: Notice, events: LiveTvEvents) {
    val c = SlouchcatTheme.colors
    val first = remember { FocusRequester() }
    Box(Modifier.fillMaxSize().padding(horizontal = TvDimens.safeX, vertical = TvDimens.safeY), contentAlignment = Alignment.Center) {
        Column(Modifier.widthIn(max = TvDimens.Dialog.Width), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(TvDimens.l)) {
            TvIcon(SlouchcatIcon.Tv, TvDimens.Menu.Icon, tint = c.warn)
            Text(stringResource(notice.title), style = TvType.h2, modifier = Modifier.semantics { heading() })
            notice.body?.let { Text(stringResource(it), style = TvType.body, color = c.tx2) }
            Row(Modifier.padding(top = TvDimens.l), horizontalArrangement = Arrangement.spacedBy(TvDimens.l)) {
                if (notice.retry) {
                    TvButton(stringResource(R.string.liveTv_retry), onClick = events::onRetry, icon = SlouchcatIcon.Refresh.vector, kind = TvButtonKind.Primary, modifier = Modifier.focusRequester(first))
                }
                TvButton(stringResource(R.string.common_back), onClick = events::onBack, icon = SlouchcatIcon.Back.vector, modifier = if (notice.retry) Modifier else Modifier.focusRequester(first))
            }
        }
    }
    LaunchedEffect(notice) { runCatching { first.requestFocus() } }
}

private val OK_KEYS = setOf(Key.DirectionCenter, Key.Enter, Key.NumPadEnter)

/** The name and «LIVE» stay this long from the first picture (plan E.2). */
const val OVERLAY_MS = 4_000L
