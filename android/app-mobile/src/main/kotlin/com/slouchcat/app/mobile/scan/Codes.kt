package com.slouchcat.app.mobile.scan

import com.slouchcat.core.pairing.ScannedCode
import com.slouchcat.core.session.RelaySettings
import com.slouchcat.core.session.ServerCode

/** Why the scanner gave no code (code review M-2): each with a message that says what is true. */
enum class ScannerTrouble {
    /** Google's scanner module is still being downloaded: a second try in a moment works. */
    Loading,

    /** No Google Play services, or too old ones (build `play`). */
    NoPlayServices,

    /** No camera the app can use (build `foss`). */
    NoCamera,

    /** Anything else: the scanner did not open. */
    Failed,
}

/** Whether [text] is the code of a TV app, in any version and of any relay. */
fun isTvCode(text: String): Boolean = ScannedCode.read(text, RelaySettings.DEFAULT) != ScannedCode.Read.NotACode

/**
 * What the scanner of both pages ends for (concept 35, 4.2): a code of a server or of a TV in any
 * version, so each page can say that the code belongs to the other one.
 */
fun isSlouchcatCode(text: String): Boolean = ServerCode.read(text) != ServerCode.Read.Foreign || isTvCode(text)
