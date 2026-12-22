package com.slouchcat.app.mobile.share

import android.view.WindowManager
import androidx.activity.compose.LocalActivity
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.slouchcat.app.mobile.common.InsecureNote
import com.slouchcat.app.mobile.common.LoadableContent
import com.slouchcat.app.mobile.common.NumberedStep
import com.slouchcat.app.mobile.common.text
import com.slouchcat.core.design.ButtonKind
import com.slouchcat.core.design.Note
import com.slouchcat.core.design.QrCode
import com.slouchcat.core.design.SlouchcatButton
import com.slouchcat.core.design.SlouchcatChip
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatSnackbarHost
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatType
import com.slouchcat.core.design.TopBar
import com.slouchcat.core.design.gutter
import com.slouchcat.core.media.LoadError
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.strings.R

/**
 * «Server teilen» (concept 35, 4.1; mockup 35 `/share`): the QR code of the server for another
 * phone, its address, the hints that belong to it and the three steps on the other phone.
 */
@Composable
fun ShareServerScreen(
    state: ShareServerUiState,
    snackbar: SnackbarHostState,
    onBack: () -> Unit,
    onRetry: () -> Unit,
    onLocalOnly: (Boolean) -> Unit,
    onCopy: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    BrightWindow()
    Box(modifier.fillMaxSize().background(SlouchcatTheme.colors.bg)) {
        Column(Modifier.fillMaxSize()) {
            TopBar(stringResource(R.string.app_share_title), navigationLabel = stringResource(R.string.common_back), onNavigation = onBack)
            Column(
                Modifier
                    .fillMaxSize()
                    .verticalScroll(rememberScrollState())
                    .padding(horizontal = gutter(), vertical = 8.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                Column(
                    Modifier.widthIn(max = 528.dp).fillMaxWidth().padding(bottom = 24.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.spacedBy(14.dp),
                ) {
                    val failed = state.server as? Loadable.Failed
                    if (failed != null) {
                        Failure(failed.error, onRetry)
                    } else {
                        LoadableContent(state.server, onRetry = onRetry) { server -> Shared(server, state.localOnly, onLocalOnly, onCopy) }
                    }
                }
            }
        }
        SlouchcatSnackbarHost(snackbar, Modifier.align(Alignment.BottomCenter).padding(16.dp))
    }
}

/** No answer, no code: why, and «Nochmals versuchen». */
@Composable
private fun Failure(error: LoadError, onRetry: () -> Unit) {
    val text = if (error == LoadError.Offline) stringResource(R.string.app_share_failed) else error.text()
    Note(text, warning = true, modifier = Modifier.semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite })
    SlouchcatButton(stringResource(R.string.app_share_retry), onClick = onRetry, kind = ButtonKind.Secondary, block = true)
}

@Composable
private fun Shared(server: SharedServer, localOnly: Boolean, onLocalOnly: (Boolean) -> Unit, onCopy: (String) -> Unit) {
    val choice = server.public != null && server.own != null
    val local = choice && localOnly
    val shown = if (local) server.own else server.public ?: server.own
    Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(14.dp)) {
        if (shown == null) {
            Note(stringResource(R.string.app_share_loopback), icon = SlouchcatIcon.Globe)
            return@Column
        }
        if (choice) Choice(local, onLocalOnly)
        if (shown.code != null) {
            // Four modules of light ground around the code, so every scanner finds it (concept 35, 4.1).
            QrCode(
                shown.code,
                stringResource(R.string.app_share_codeLabel, shown.text),
                Modifier.widthIn(max = 320.dp).fillMaxWidth().aspectRatio(1f).clip(RoundedCornerShape(20.dp)),
                quietZone = QUIET_ZONE,
            )
        } else {
            Note(stringResource(if (server.validKey) R.string.app_share_tooLong else R.string.app_share_noKey), warning = true)
        }
        Address(shown.text)
        if (local) {
            Note(stringResource(R.string.app_share_localHint), icon = SlouchcatIcon.Globe)
        } else if (server.public == null) {
            Note(stringResource(R.string.app_share_ownHint), icon = SlouchcatIcon.Globe)
        }
        if (!shown.address.isHttps) InsecureNote()
        SlouchcatButton(
            stringResource(R.string.app_share_copy),
            onClick = { onCopy(shown.text) },
            kind = ButtonKind.Secondary,
            block = true,
            leadingIcon = SlouchcatIcon.Link,
        )
        if (shown.code != null) Steps()
    }
}

/** «Überall» or «Nur hier im Netz» (O-1). */
@Composable
private fun Choice(local: Boolean, onLocalOnly: (Boolean) -> Unit) {
    val question = stringResource(R.string.app_share_choice)
    Row(
        Modifier.fillMaxWidth().height(IntrinsicSize.Max).selectableGroup().semantics { contentDescription = question },
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        val column = Modifier.weight(1f).fillMaxHeight().heightIn(min = 48.dp)
        SlouchcatChip(stringResource(R.string.app_share_everywhere), selected = !local, onClick = { onLocalOnly(false) }, modifier = column, centered = true, icon = SlouchcatIcon.Check.takeIf { !local })
        SlouchcatChip(stringResource(R.string.app_share_localOnly), selected = local, onClick = { onLocalOnly(true) }, modifier = column, centered = true, icon = SlouchcatIcon.Check.takeIf { local })
    }
}

/** `.sh-srv`: the server by its name and the whole address below; both may wrap, never cut. */
@Composable
private fun Address(address: String) {
    val c = SlouchcatTheme.colors
    Column(Modifier.fillMaxWidth().semantics(mergeDescendants = true) {}, horizontalAlignment = Alignment.CenterHorizontally) {
        Text(address.substringAfter("://"), style = SlouchcatType.strong, color = c.tx, textAlign = TextAlign.Center)
        Text(address, style = SlouchcatType.bodySmall, color = c.tx2, textAlign = TextAlign.Center)
    }
}

@Composable
private fun Steps() {
    Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        NumberedStep(1, stringResource(R.string.app_share_step1))
        NumberedStep(2, stringResource(R.string.app_share_step2))
        NumberedStep(3, stringResource(R.string.app_share_step3))
    }
    Text(stringResource(R.string.app_share_noPassword), style = SlouchcatType.caption, color = SlouchcatTheme.colors.tx3, textAlign = TextAlign.Center, modifier = Modifier.fillMaxWidth())
}

/** While the page is open the screen stays on and bright; when it goes, the phone's own setting counts again. */
@Composable
private fun BrightWindow() {
    val window = LocalActivity.current?.window ?: return
    val view = LocalView.current
    DisposableEffect(window, view) {
        val before = window.attributes.screenBrightness
        window.attributes = window.attributes.apply { screenBrightness = WindowManager.LayoutParams.BRIGHTNESS_OVERRIDE_FULL }
        view.keepScreenOn = true
        onDispose {
            window.attributes = window.attributes.apply { screenBrightness = before }
            view.keepScreenOn = false
        }
    }
}

private const val QUIET_ZONE = 4
