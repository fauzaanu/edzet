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
}
