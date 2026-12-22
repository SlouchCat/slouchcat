package com.slouchcat.app.mobile.scan

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.design.SlouchcatIconButton
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatType
import com.slouchcat.core.design.gutter
import com.slouchcat.core.strings.R

/** What the page around a scanner does with its reports ([CodeScanner.Camera]). */
class ScanActions(
    val accepts: (String) -> Boolean = ::isSlouchcatCode,
    val onCode: (String) -> Unit = {},
    val onClosed: () -> Unit = {},
    val onLoading: (Boolean) -> Unit = {},
    val onTrouble: (ScannerTrouble) -> Unit = {},
)

/** Why the scanner gave no code, as both pages say it. */
@Composable
fun ScannerTrouble.text(): String = stringResource(
    when (this) {
        ScannerTrouble.Loading -> R.string.app_tv_problem_loading
        ScannerTrouble.NoPlayServices -> R.string.app_tv_problem_noPlayServices
        ScannerTrouble.NoCamera -> R.string.app_tv_problem_noCamera
        ScannerTrouble.Failed -> R.string.app_tv_problem_scannerFailed
    },
)

/**
 * The scanner (mockup `tvScan`): the camera area with the viewfinder, the close button and the
 * title on top, the hint below. With Google's scanner its own screen lies above all of this.
 * [aim] says what to point at. [insets] is what the controls keep clear of by themselves: nothing on
 * a page in the frame of the shell, which already ends above its bars, the system's bars on an entry
 * page, which fills the whole window. The camera always fills the page.
 */
@Composable
fun ScanPage(scanner: CodeScanner, loading: Boolean, aim: String, actions: ScanActions, insets: WindowInsets, modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    BackHandler(onBack = actions.onClosed)
    Box(modifier.fillMaxSize().background(c.bg)) {
        scanner.Camera(
            accepts = actions.accepts,
            onCode = actions.onCode,
            onClose = actions.onClosed,
            onLoading = actions.onLoading,
            onTrouble = actions.onTrouble,
            modifier = Modifier.fillMaxSize(),
        )
        Viewfinder(Modifier.align(Alignment.Center))
        Box(Modifier.fillMaxSize().windowInsetsPadding(insets)) {
            Row(
                Modifier.fillMaxWidth().padding(start = 4.dp, end = 8.dp).heightIn(min = 60.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                SlouchcatIconButton(SlouchcatIcon.Close, contentDescription = stringResource(R.string.app_tv_scan_close), onClick = actions.onClosed)
                Text(stringResource(R.string.app_tv_scan_title), style = SlouchcatType.barTitle, color = c.tx, modifier = Modifier.semantics { heading() })
            }
            // While Google's scanner module downloads, the page says so (code review M-2).
            Row(
                Modifier.align(Alignment.BottomCenter).fillMaxWidth().padding(horizontal = gutter(), vertical = 32.dp).semantics(mergeDescendants = true) {
                    liveRegion = LiveRegionMode.Polite
                },
                horizontalArrangement = Arrangement.spacedBy(10.dp, Alignment.CenterHorizontally),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                if (loading) CircularProgressIndicator(Modifier.size(20.dp), color = c.tx2, strokeWidth = 2.dp)
                Text(
                    if (loading) stringResource(R.string.app_tv_scan_loading) else aim,
                    style = SlouchcatType.body,
                    color = c.tx,
                    textAlign = TextAlign.Center,
                )
            }
        }
    }
}

/** `.su-vf`: four corners around the place the code should be. */
@Composable
private fun Viewfinder(modifier: Modifier) {
    val c = SlouchcatTheme.colors
    Box(modifier.size(240.dp).border(BorderStroke(3.dp, c.tx), RoundedCornerShape(28.dp)))
}
