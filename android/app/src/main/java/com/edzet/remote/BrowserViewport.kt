package com.edzet.remote

import kotlin.math.min
import kotlin.math.roundToInt

/** Bitmap pixels may differ from the desktop's CSS viewport. */
internal class BrowserViewport {
    private var width = 0f
    private var height = 0f
    private var fitWidth = 0f
    private var fitHeight = 0f
    private var zoom = 1f
    private var scrollRemainder = 0f
    var left = 0f
        private set
    var top = 0f
        private set
    val pageWidth get() = fitWidth * zoom
    val pageHeight get() = fitHeight * zoom

    fun fit(w: Int, h: Int, imageWidth: Int, imageHeight: Int) {
        width = w.toFloat()
        height = h.toFloat()
        val ratio = min(width / imageWidth, height / imageHeight)
        fitWidth = imageWidth * ratio
        fitHeight = imageHeight * ratio
        zoom = 1f
        scrollRemainder = 0f
        position(0f, 0f)
    }

    private fun position(x: Float, y: Float) {
        fun bound(offset: Float, space: Float) = if (space >= 0) space / 2 else offset.coerceIn(space, 0f)
        left = bound(x, width - pageWidth)
        top = bound(y, height - pageHeight)
    }

    fun scale(factor: Float, x: Float, y: Float) {
        scrollRemainder = 0f
        val old = zoom
        zoom = (zoom * factor).coerceIn(1f, 6f)
        position(x + (left - x) * zoom / old, y + (top - y) * zoom / old)
    }

    fun tap(x: Float, y: Float): String? {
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
        val delta = (top - target) * cssHeight / pageHeight + scrollRemainder
        val pixels = delta.roundToInt()
        scrollRemainder = delta - pixels
        return pixels
    }
}

internal data class BrowserCommand(val kind: String, val value: String = "")

// Keep at most one unsent action. Never replay a tap after navigation.
internal class BrowserInput {
    var pending: BrowserCommand? = null
        private set

    fun offer(command: BrowserCommand) {
        val previous = pending
        pending = when {
            previous == null -> command
            previous.kind != "scroll" -> previous
            command.kind == "scroll" -> {
                val pixels = (previous.value.toInt() + command.value.toInt()).coerceIn(-4096, 4096)
                if (pixels == 0) null else BrowserCommand("scroll", pixels.toString())
            }
            command.kind == "tap" -> previous
            else -> command
        }
    }

    fun take() = pending.also { pending = null }
}
