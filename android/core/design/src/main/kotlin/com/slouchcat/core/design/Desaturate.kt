package com.slouchcat.core.design

import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.graphics.ColorMatrix
import androidx.compose.ui.graphics.Paint
import androidx.compose.ui.graphics.drawscope.drawIntoCanvas

/** No colour at all: every pixel keeps its brightness (the web's `filter: grayscale(1)`). */
private val GRAYSCALE = ColorFilter.colorMatrix(ColorMatrix().apply { setToSaturation(0f) })

/**
 * Draws what this holds without colour when [on]: «ausgegraut», as the web greys the logo and the
 * picture of a live channel whose sources are turned off (contract 1.54.0, `source_off`). The apps
 * dim it as well, each by its own token.
 */
fun Modifier.desaturated(on: Boolean = true): Modifier =
    if (!on) {
        this
    } else {
        drawWithContent {
            val paint = Paint().apply { colorFilter = GRAYSCALE }
            drawIntoCanvas { canvas ->
                canvas.saveLayer(Rect(Offset.Zero, size), paint)
                drawContent()
                canvas.restore()
            }
        }
    }
