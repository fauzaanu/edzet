package com.edzet.remote

import kotlin.math.abs
import kotlin.math.min
import kotlin.math.roundToInt

/** Bitmap pixels may differ from the desktop's CSS viewport. */
internal class BrowserViewport {
    private var width = 0f
    private var height = 0f
    private var fitWidth = 0f
    private var fitHeight = 0f
    private var zoom = 1f
    private var scrollRemainderX = 0f
    private var scrollRemainderY = 0f
    var left = 0f
        private set
    var top = 0f
        private set
    val pageWidth get() = fitWidth * zoom
    val pageHeight get() = fitHeight * zoom
    val currentZoom get() = zoom

    data class ScrollDelta(val u: Float, val v: Float, val dx: Int, val dy: Int)

    fun fit(w: Int, h: Int, imageWidth: Int, imageHeight: Int) {
        if (w <= 0 || h <= 0 || imageWidth <= 0 || imageHeight <= 0) return
        width = w.toFloat()
        height = h.toFloat()
        val ratio = min(width / imageWidth, height / imageHeight)
        fitWidth = imageWidth * ratio
        fitHeight = imageHeight * ratio
        zoom = 1f
        scrollRemainderX = 0f
        scrollRemainderY = 0f
        position(0f, 0f)
    }

    /**
     * Preserves pinch-zoom & pan across dynamic resolution scaling (same aspect ratio).
     * Only resets zoom when aspect ratio changes meaningfully (> 0.02).
     */
    fun updateFrameSize(w: Int, h: Int, imageWidth: Int, imageHeight: Int): Boolean {
        if (w <= 0 || h <= 0 || imageWidth <= 0 || imageHeight <= 0) return false
        if (fitWidth <= 0f || fitHeight <= 0f || width <= 0f || height <= 0f) {
            fit(w, h, imageWidth, imageHeight)
            return true
        }
        val oldAspect = fitWidth / fitHeight
        val newAspect = imageWidth.toFloat() / imageHeight.toFloat()
        if (abs(oldAspect - newAspect) > 0.02f) {
            fit(w, h, imageWidth, imageHeight)
            return true
        }
        preserveZoomForBounds(w, h, imageWidth, imageHeight)
        return false
    }

    /**
     * Preserves zoom and center anchor across transient view size changes (e.g. IME or bar toggle).
     */
    fun resizeView(w: Int, h: Int) {
        if (w <= 0 || h <= 0 || fitWidth <= 0f || fitHeight <= 0f) return
        val aspect = fitWidth / fitHeight
        preserveZoomForBounds(w, h, (aspect * 1000f).roundToInt().coerceAtLeast(1), 1000)
    }

    private fun preserveZoomForBounds(w: Int, h: Int, imageWidth: Int, imageHeight: Int) {
        val centerU = if (pageWidth > 0f) (width / 2f - left) / pageWidth else 0.5f
        val centerV = if (pageHeight > 0f) (height / 2f - top) / pageHeight else 0.5f
        width = w.toFloat()
        height = h.toFloat()
        val ratio = min(width / imageWidth, height / imageHeight)
        fitWidth = imageWidth * ratio
        fitHeight = imageHeight * ratio
        position(width / 2f - centerU * pageWidth, height / 2f - centerV * pageHeight)
    }

    private fun position(x: Float, y: Float) {
        fun bound(offset: Float, space: Float) = if (space >= 0) space / 2 else offset.coerceIn(space, 0f)
        left = bound(x, width - pageWidth)
        top = bound(y, height - pageHeight)
    }

    fun scale(factor: Float, x: Float, y: Float) {
        scrollRemainderX = 0f
        scrollRemainderY = 0f
        val old = zoom
        zoom = (zoom * factor).coerceIn(1f, 6f)
        position(x + (left - x) * zoom / old, y + (top - y) * zoom / old)
    }

    fun toggleDoubleTapZoom(x: Float, y: Float, targetZoom: Float = 2.25f): Float {
        val target = if (zoom > 1.05f) 1f else targetZoom.coerceIn(1f, 6f)
        scale(target / zoom, x, y)
        return zoom
    }

    fun tap(x: Float, y: Float): String? {
        if (pageWidth <= 0f || pageHeight <= 0f) return null
        val u = (x - left) / pageWidth
        val v = (y - top) / pageHeight
        return if (u in 0f..1f && v in 0f..1f) "$u,$v" else null
    }

    // Consume a drag locally first. Only movement past an edge scrolls the desktop.
    fun drag(dx: Float, dy: Float, cssHeight: Int): Int {
        if (pageHeight <= 0) return 0
        val target = top - dy
        position(left - dx, target)
        // At high zoom, several motion events may add up to a single CSS pixel.
        if (top == target) return 0
        val delta = (top - target) * cssHeight / pageHeight + scrollRemainderY
        val pixels = delta.roundToInt()
        scrollRemainderY = delta - pixels
        return pixels
    }

    /**
     * 2D drag with touch-point normalized coordinates and CSS width/height mapping
     * for accurate nested panel / horizontal carousel scrolling.
     */
    fun drag2D(dx: Float, dy: Float, touchX: Float, touchY: Float, cssWidth: Int, cssHeight: Int): ScrollDelta? {
        if (pageWidth <= 0f || pageHeight <= 0f || cssWidth <= 0 || cssHeight <= 0) return null
        val targetX = left - dx
        val targetY = top - dy
        position(targetX, targetY)

        var pixelsX = 0
        if (left != targetX) {
            val deltaX = (left - targetX) * cssWidth / pageWidth + scrollRemainderX
            pixelsX = deltaX.roundToInt().coerceIn(-4096, 4096)
            scrollRemainderX = deltaX - pixelsX
        }
        var pixelsY = 0
        if (top != targetY) {
            val deltaY = (top - targetY) * cssHeight / pageHeight + scrollRemainderY
            pixelsY = deltaY.roundToInt().coerceIn(-4096, 4096)
            scrollRemainderY = deltaY - pixelsY
        }
        if (pixelsX == 0 && pixelsY == 0) return null
        val u = ((touchX - left) / pageWidth).coerceIn(0f, 1f)
        val v = ((touchY - top) / pageHeight).coerceIn(0f, 1f)
        return ScrollDelta(u, v, pixelsX, pixelsY)
    }
}

internal data class BrowserCommand(
    val kind: String,
    val value: String = "",
    val extra: Map<String, Any> = emptyMap(),
)

// Keep at most one unsent action. Never replay a tap after navigation.
internal class BrowserInput {
    var pending: BrowserCommand? = null
        private set

    fun offer(command: BrowserCommand): Boolean {
        val previous = pending
        pending = when {
            previous == null -> command
            previous.kind != "scroll" -> return false
            command.kind == "scroll" -> coalesceScroll(previous, command)
            command.kind == "tap" -> return false
            else -> command
        }
        return true
    }

    private fun coalesceScroll(previous: BrowserCommand, next: BrowserCommand): BrowserCommand? {
        val prevParts = previous.value.split(',')
        val nextParts = next.value.split(',')
        if (prevParts.size == 4 && nextParts.size == 4) {
            val u = nextParts[0]
            val v = nextParts[1]
            val dx = (prevParts[2].toInt() + nextParts[2].toInt()).coerceIn(-4096, 4096)
            val dy = (prevParts[3].toInt() + nextParts[3].toInt()).coerceIn(-4096, 4096)
            return if (dx == 0 && dy == 0) null else BrowserCommand("scroll", "$u,$v,$dx,$dy")
        }
        if (prevParts.size == 1 && nextParts.size == 1) {
            val pixels = (previous.value.toInt() + next.value.toInt()).coerceIn(-4096, 4096)
            return if (pixels == 0) null else BrowserCommand("scroll", pixels.toString())
        }
        return next
    }

    fun take() = pending.also { pending = null }
}

internal class BrowserHistory {
    var canBack = true
        private set
    var canForward = true
        private set
    fun applyFrame(json: org.json.JSONObject) {
        canBack = json.optBoolean("canBack", canBack)
        canForward = json.optBoolean("canForward", canForward)
    }
    fun permits(action: String) = when (action) {
        "Back" -> canBack
        "Forward" -> canForward
        else -> true
    }
}
