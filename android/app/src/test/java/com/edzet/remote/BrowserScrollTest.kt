package com.edzet.remote

import org.junit.Assert.assertEquals
import org.junit.Test

class BrowserScrollTest {
    @Test fun slowDragAtHighZoomPreservesMovementAtBothEdges() {
        val view = BrowserViewport()
        view.fit(400, 400, 400, 400)
        view.scale(4f, 0f, 0f)
        assertEquals(0, view.drag(0f, 1200f, 400))
        assertEquals(3, (1..12).sumOf { view.drag(0f, 1f, 400) })
        assertEquals(0, view.drag(0f, -1200f, 400))
        assertEquals(-3, (1..12).sumOf { view.drag(0f, -1f, 400) })
    }

    @Test fun scroll2DUsesCssDimensionsAndNormalizedTouchOrigin() {
        val view = BrowserViewport()
        // Bitmap is 1200x1800 (3x DPR), CSS viewport is 400x600, view is 400x600 -> 1:1 finger-to-CSS mapping!
        view.fit(400, 600, 1200, 1800)
        val delta = view.drag2D(dx = 25f, dy = 80f, touchX = 100f, touchY = 300f, cssWidth = 400, cssHeight = 600)!!
        assertEquals(0.25f, delta.u, 0.001f)
        assertEquals(0.5f, delta.v, 0.001f)
        assertEquals(25, delta.dx)
        assertEquals(80, delta.dy)
    }
}
