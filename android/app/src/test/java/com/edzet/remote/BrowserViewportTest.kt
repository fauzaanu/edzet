package com.edzet.remote

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class BrowserViewportTest {
    @Test fun letterboxingAndPinchKeepDesktopCoordinates() {
        val view = BrowserViewport()
        view.fit(400, 600, 1600, 800)
        assertNull(view.tap(20f, 100f))
        assertEquals("0.0,0.0", view.tap(0f, 200f))
        assertEquals("1.0,1.0", view.tap(400f, 400f))
        view.scale(4f, 100f, 300f)
        assertEquals("0.25,0.5", view.tap(100f, 300f))
        assertEquals(0, view.drag(100f, 100f, 800))
        assertEquals("0.25,0.5", view.tap(0f, 200f))
        assertEquals(60, view.drag(0f, 60f, 800))
        assertEquals(-50, view.drag(0f, -250f, 800))
        view.scale(.01f, 0f, 0f)
        assertEquals("0.5,0.5", view.tap(200f, 300f))
    }

    @Test fun scrollIsSignedDesktopPixels() {
        val view = BrowserViewport()
        view.fit(320, 500, 640, 480)
        assertEquals(120, view.drag(0f, 60f, 480))
        assertEquals(-120, view.drag(0f, -60f, 480))
        assertEquals(0, view.drag(50f, 0f, 480))
    }

    @Test fun coalesceScrollAndAvoidReplayingStaleTaps() {
        val input = BrowserInput()
        fun scroll(delta: Int) = input.offer(BrowserCommand("scroll", delta.toString()))
        scroll(60)
        scroll(-60)
        assertNull(input.take())
        scroll(3000)
        scroll(3000)
        input.offer(BrowserCommand("tap", "0.1,0.2"))
        assertEquals(BrowserCommand("scroll", "4096"), input.take())
        scroll(-100)
        input.offer(BrowserCommand("back"))
        input.offer(BrowserCommand("tap", "0.5,0.5"))
        assertEquals(BrowserCommand("back"), input.take())
        assertNull(input.take())
    }
}
