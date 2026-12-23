package com.slouchcat.app.mobile.setup

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.relocation.BringIntoViewRequester
import androidx.compose.foundation.relocation.bringIntoViewRequester
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.slouchcat.app.mobile.common.EntryLayout
import com.slouchcat.app.mobile.common.KeyCheckSheet
import com.slouchcat.app.mobile.scan.CodeScanner
import com.slouchcat.app.mobile.scan.ScanActions
import com.slouchcat.app.mobile.scan.ScanPage
import com.slouchcat.app.mobile.scan.flavorScanner
import com.slouchcat.app.mobile.scan.text
import com.slouchcat.core.design.ButtonKind
import com.slouchcat.core.design.Note
import com.slouchcat.core.design.SheetActions
import com.slouchcat.core.design.SheetHeadIcon
import com.slouchcat.core.design.SheetText
import com.slouchcat.core.design.SheetTitle
import com.slouchcat.core.design.SlouchcatButton
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatIconImage
import com.slouchcat.core.design.SlouchcatSheet
import com.slouchcat.core.design.SlouchcatTextField
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatType
import com.slouchcat.core.design.Wordmark
import com.slouchcat.core.design.gutter
import com.slouchcat.core.strings.R

/**
 * The page «Serveradresse» (mockup `/setup`, reference photos 02-setup): the backdrop above the
 * form on a phone, beside it from 700 dp. Stateless: it shows [state] and reports what the user does.
 */
@Composable
fun SetupScreen(
    state: SetupUiState,
    onAddressChange: (String) -> Unit,
    onConnect: () -> Unit,
    onConfirmInsecure: () -> Unit,
    onDismissInsecure: () -> Unit,
    onChangeAddress: () -> Unit,
    onNext: () -> Unit,
    modifier: Modifier = Modifier,
    onOwnNetwork: (Boolean) -> Unit = {},
    onAcceptKey: () -> Unit = {},
    onDismissKey: () -> Unit = {},
    scanner: CodeScanner = flavorScanner(),
    onScan: () -> Unit = {},
    scan: ScanActions = ScanActions(),
) {
    if (state.scanning) {
        ScanPage(scanner, state.scannerLoading, stringResource(R.string.app_setup_scan_aim), scan, WindowInsets.safeDrawing, modifier)
        return
    }
    EntryLayout(modifier) { wide ->
        SetupPane(state, onAddressChange, onConnect, onChangeAddress, onNext, onScan, wide = wide)
    }
    val insecure = state.insecureAddress
    if (insecure != null) {
        InsecureSheet(insecure, onConfirm = onConfirmInsecure, onDismiss = onDismissInsecure)
    }
    val change = state.keyChange
    if (change != null) {
        KeyCheckSheet(
            remembered = change.first,
            presented = change.second,
            ownNetwork = state.ownNetwork,
            onOwnNetwork = onOwnNetwork,
            confirmLabel = stringResource(R.string.app_serverKey_accept),
            onConfirm = onAcceptKey,
            onDismiss = onDismissKey,
        )
    }
}

@Composable
private fun SetupPane(
    state: SetupUiState,
    onAddressChange: (String) -> Unit,
    onConnect: () -> Unit,
    onChangeAddress: () -> Unit,
    onNext: () -> Unit,
    onScan: () -> Unit,
    wide: Boolean,
) {
    val c = SlouchcatTheme.colors
    // What a scan or «Verbinden» led to may lie below the visible part (a phone, the large font).
    val result = remember { BringIntoViewRequester() }
    LaunchedEffect(state.scanProblem, state.error, state.found, state.checkingScan) {
        if (state.scanProblem == null && state.error == null && state.found == null && !state.checkingScan) return@LaunchedEffect
        // The result has its place only after the next frame.
        withFrameNanos {}
        result.bringIntoView()
    }
    Column(Modifier.fillMaxWidth()) {
        Wordmark(stringResource(R.string.app_name), wide = wide)
        Text(
            stringResource(R.string.app_setup_tagline),
            style = SlouchcatType.body,
            color = c.tx2,
            modifier = Modifier.padding(top = 10.dp).widthIn(max = 300.dp),
        )
        Spacer(Modifier.height(26.dp))
        Text(
            stringResource(R.string.app_setup_title),
            style = SlouchcatType.pageTitle,
            color = c.tx,
            modifier = Modifier.padding(bottom = 16.dp).semantics { heading() },
        )
        if (state.found == null) ScanEntry(state, onScan, Modifier.announced(result))
        val example = stringResource(R.string.app_setup_addressExample)
        SlouchcatTextField(
            value = state.address,
            onValueChange = onAddressChange,
            label = stringResource(R.string.app_setup_addressLabel),
            placeholder = example,
            hint = stringResource(R.string.app_setup_addressHint),
            error = state.error?.let { errorText(it, example) },
            readOnly = state.found != null,
            keyboardOptions = KeyboardOptions(
                keyboardType = KeyboardType.Uri,
                imeAction = ImeAction.Go,
                autoCorrectEnabled = false,
                capitalization = KeyboardCapitalization.None,
            ),
            keyboardActions = KeyboardActions(onGo = { onConnect() }),
            errorModifier = Modifier.announced(result),
        )
        Spacer(Modifier.height(14.dp))
        val found = state.found
        if (found == null) {
            val connecting = state.busy && !state.checkingScan
            SlouchcatButton(
                text = stringResource(if (connecting) R.string.app_setup_connecting else R.string.app_setup_connect),
                onClick = onConnect,
                kind = ButtonKind.Secondary,
                block = true,
                enabled = !state.checkingScan,
                busy = connecting,
            )
        } else {
            // «Weiter» comes into view with the card.
            Column(Modifier.bringIntoViewRequester(result)) {
                ServerCard(
                    address = found.address,
                    version = found.version,
                    encrypted = found.encrypted,
                    found = true,
                    userCertificate = found.userCertificate,
                    modifier = Modifier.padding(top = 4.dp, bottom = 16.dp).semantics { liveRegion = LiveRegionMode.Polite },
                )
                SlouchcatButton(stringResource(R.string.app_setup_next), onClick = onNext, block = true, trailingIcon = SlouchcatIcon.Right)
            }
            SlouchcatButton(
                stringResource(R.string.app_setup_otherAddress),
                onClick = onChangeAddress,
                kind = ButtonKind.Ghost,
                block = true,
                modifier = Modifier.padding(top = 8.dp),
            )
        }
    }
}

/** A message of the page: a screen reader says it when it appears, and [requester] brings it into view. */
private fun Modifier.announced(requester: BringIntoViewRequester): Modifier =
    bringIntoViewRequester(requester).semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite }

/** «QR-Code scannen» above the field (concept 35, 4.2; mockup 35 `/setup`), with what the last scan led to; [resultModifier] marks that, or the running check of the scanned address. */
@Composable
private fun ScanEntry(state: SetupUiState, onScan: () -> Unit, resultModifier: Modifier) {
    val c = SlouchcatTheme.colors
    state.scanProblem?.let { problem ->
        Note(problemText(problem), warning = true, modifier = resultModifier.padding(bottom = 14.dp))
    }
    val checking = state.checkingScan
    SlouchcatButton(
        stringResource(if (checking) R.string.app_setup_connecting else R.string.app_setup_scan_action),
        onClick = onScan,
        modifier = if (checking) resultModifier else Modifier,
        block = true,
        enabled = !state.busy || checking,
        busy = checking,
        leadingIcon = SlouchcatIcon.Qr,
    )
    Text(
        stringResource(R.string.app_setup_scan_hint),
        style = SlouchcatType.caption,
        color = c.tx3,
        textAlign = TextAlign.Center,
        modifier = Modifier.fillMaxWidth().padding(top = 8.dp),
    )
    Row(Modifier.fillMaxWidth().padding(vertical = 16.dp), horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.CenterVertically) {
        HorizontalDivider(Modifier.weight(1f), color = c.frame)
        // Capped, so the large font wraps the words instead of squeezing the lines away.
        Text(stringResource(R.string.app_setup_scan_or), style = SlouchcatType.bodySmall, color = c.tx2, textAlign = TextAlign.Center, modifier = Modifier.widthIn(max = 240.dp))
        HorizontalDivider(Modifier.weight(1f), color = c.frame)
    }
}

@Composable
private fun problemText(problem: SetupScanProblem): String = when (problem) {
    SetupScanProblem.Unreachable -> stringResource(R.string.app_setup_scan_error_unreachable)
    SetupScanProblem.OtherServer -> stringResource(R.string.app_setup_scan_error_otherServer)
    SetupScanProblem.Newer -> stringResource(R.string.app_setup_scan_error_newer)
    SetupScanProblem.TvCode -> stringResource(R.string.app_setup_scan_error_tvCode)
    SetupScanProblem.Foreign -> stringResource(R.string.app_setup_scan_error_foreign)
    is SetupScanProblem.Scanner -> problem.trouble.text()
}

@Composable
private fun errorText(error: SetupError, example: String): String = when (error) {
    SetupError.Empty -> stringResource(R.string.app_setup_error_empty)
    SetupError.Invalid -> stringResource(R.string.app_setup_error_invalid, example)
    SetupError.Unreachable -> stringResource(R.string.app_setup_error_unreachable)
    SetupError.NotSlouchcat -> stringResource(R.string.app_setup_error_notSlouchcat)
    is SetupError.TooOld -> stringResource(R.string.app_setup_error_tooOld, error.serverVersion, error.required)
    is SetupError.HttpsRequired -> stringResource(R.string.app_tls_httpsRequired, error.address)
}

/** The warning before plain HTTP outside the home network (concept 27, 6; E-18). */
@Composable
private fun InsecureSheet(address: String, onConfirm: () -> Unit, onDismiss: () -> Unit) {
    val c = SlouchcatTheme.colors
    val title = stringResource(R.string.app_setup_insecure_title)
    SlouchcatSheet(title = title, onDismiss = onDismiss) {
        SheetHeadIcon(SlouchcatIcon.Alert, warning = true)
        SheetTitle(title, centered = true)
        SheetText(stringResource(R.string.app_setup_insecure_body), centered = true)
        Row(
            Modifier
                .fillMaxWidth()
                .padding(start = gutter(), end = gutter(), top = 12.dp),
            horizontalArrangement = Arrangement.Center,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            SlouchcatIconImage(SlouchcatIcon.Globe, contentDescription = null, size = 16.dp, tint = c.tx3)
            Text(address, style = SlouchcatType.bodySmall, color = c.tx3, textAlign = TextAlign.Center, modifier = Modifier.padding(start = 6.dp))
        }
        SheetActions {
            SlouchcatButton(stringResource(R.string.app_setup_insecure_cancel), onClick = onDismiss, modifier = Modifier.weight(1f))
            SlouchcatButton(
                stringResource(R.string.app_setup_insecure_confirm),
                onClick = onConfirm,
                kind = ButtonKind.Ghost,
                modifier = Modifier.weight(1f),
            )
        }
    }
}
