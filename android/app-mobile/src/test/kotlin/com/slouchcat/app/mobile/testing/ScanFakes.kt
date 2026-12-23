package com.slouchcat.app.mobile.testing

import androidx.compose.foundation.layout.Box
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.ui.Modifier
import com.slouchcat.app.mobile.scan.CodeScanner
import com.slouchcat.app.mobile.scan.ScannerTrouble

/** A scanner without camera: the test decides what it reads, and whether a [picture] runs. */
internal class TestScanner(override val asksForCamera: Boolean = false, private val picture: Boolean = false) : CodeScanner {
    @Composable
    override fun Camera(
        accepts: (String) -> Boolean,
        onCode: (String) -> Unit,
        onClose: () -> Unit,
        onLoading: (Boolean) -> Unit,
        onAiming: (Boolean) -> Unit,
        onTrouble: (ScannerTrouble) -> Unit,
        modifier: Modifier,
    ) {
        LaunchedEffect(picture) { if (picture) onAiming(true) }
        Box(modifier)
    }
}

/** A code of a TV app of the standard relay. */
internal const val TV_CODE = "https://pair.slouchcat.com/tv#v=1&i=AQEBAQEBAQEBAQEBAQEBAQ&k=AgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgI"
