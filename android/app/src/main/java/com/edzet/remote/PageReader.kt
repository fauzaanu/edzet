package com.edzet.remote

import android.content.Context
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Paint
import android.graphics.RectF
import android.graphics.pdf.PdfRenderer
import android.os.Build
import android.os.ParcelFileDescriptor
import android.util.LruCache
import android.view.GestureDetector
import android.view.MotionEvent
import android.view.ScaleGestureDetector
import android.view.View
import android.widget.OverScroller
import java.util.concurrent.Executors
import kotlin.math.sqrt

// Only the worker touches the renderer. Keep one render in flight and
// prioritize the current viewport again after each page or gesture.
internal class PageReader(context: Context, descriptor: ParcelFileDescriptor, private val failed: () -> Unit) :
    View(context) {
    private val worker = Executors.newSingleThreadExecutor()
    private lateinit var pdf: PdfRenderer
    private val pages = mutableListOf<RectF>()
    private val ink = Paint(Paint.FILTER_BITMAP_FLAG)
    private val cache = object : LruCache<Int, Bitmap>(32 shl 20) {
        override fun sizeOf(key: Int, value: Bitmap) = value.byteCount
    }
    private val gap = resources.displayMetrics.density * 8
    private var zoom = 1f
    private var xOffset = 0f
    private var yOffset = 0f
    private var rendering = false
    private var closed = false
    private val fling = OverScroller(context)
    private val maxX get() = width * (zoom - 1)
    private val maxY get() = maxOf(0f, (pages.lastOrNull()?.bottom ?: 0f) * zoom + gap - height)

    init {
        if (Build.VERSION.SDK_INT >= 29) isForceDarkAllowed = false
        worker.execute {
            try {
                pdf = PdfRenderer(descriptor)
                require(pdf.pageCount in 1..500)
                val ratios = List(pdf.pageCount) { index ->
                    pdf.openPage(index).use { page ->
                        (page.height.toFloat() / page.width).also { require(it in 0.1f..10f) }
                    }
                }
                post {
                    if (!closed) {
                        ratios.forEach { pages.add(RectF(0f, 0f, 1f, it)) }
                        layoutPages()
                    }
                }
            } catch (_: Exception) {
                if (!::pdf.isInitialized) descriptor.close()
                post { if (!closed) failed() }
            }
        }
    }

    private fun layoutPages() {
        if (width <= gap * 2) return
        var top = gap
        for (page in pages) {
            val height = (width - 2 * gap) * page.height() / page.width()
            page.set(gap, top, width - gap, top + height)
            top = page.bottom + gap
        }
        move(xOffset, yOffset)
    }

    override fun onSizeChanged(w: Int, h: Int, oldw: Int, oldh: Int) = layoutPages()

    override fun onDraw(canvas: Canvas) {
        canvas.translate(-xOffset, -yOffset)
        canvas.scale(zoom, zoom)
        var requested = false
        for ((i, rect) in pages.withIndex()) {
            if (rect.bottom * zoom < yOffset) continue
            if (rect.top * zoom > yOffset + height) break
            val bitmap = cache.get(i)
            if (bitmap != null) canvas.drawBitmap(bitmap, null, rect, ink)
            val scale = minOf(zoom, sqrt(3_000_000f / (rect.width() * rect.height())))
            val w = (rect.width() * scale).toInt().coerceAtLeast(1)
            val h = (rect.height() * scale).toInt().coerceAtLeast(1)
            if (!requested && !rendering && !closed && !pinch.isInProgress &&
                (bitmap == null || bitmap.width < w)) {
                requested = true
                render(i, w, h)
            }
        }
    }

    private fun render(index: Int, w: Int, h: Int) {
        rendering = true
        worker.execute {
            val image = runCatching {
                pdf.openPage(index).use { page ->
                    Bitmap.createBitmap(w, h, Bitmap.Config.ARGB_8888).also {
                        it.eraseColor(Color.WHITE)
                        page.render(it, null, null, PdfRenderer.Page.RENDER_MODE_FOR_DISPLAY)
                    }
                }
            }.getOrNull()
            post {
                if (closed) return@post
                rendering = false
                if (image == null) return@post failed()
                cache.put(index, image)
                contentDescription = "Document, ${pages.size} pages"
                invalidate()
            }
        }
    }

    private fun move(x: Float, y: Float) {
        xOffset = x.coerceIn(0f, maxX)
        yOffset = y.coerceIn(0f, maxY)
        invalidate()
    }

    private fun scale(value: Float, x: Float, y: Float) {
        val next = value.coerceIn(1f, 4f)
        val factor = next / zoom
        zoom = next
        move((xOffset + x) * factor - x, (yOffset + y) * factor - y)
    }

    private val pinch = ScaleGestureDetector(context, object : ScaleGestureDetector.SimpleOnScaleGestureListener() {
        override fun onScale(d: ScaleGestureDetector): Boolean {
            scale(zoom * d.scaleFactor, d.focusX, d.focusY)
            return true
        }
        override fun onScaleEnd(d: ScaleGestureDetector) = invalidate()
    }).apply { isQuickScaleEnabled = false }

    private val gestures = GestureDetector(context, object : GestureDetector.SimpleOnGestureListener() {
        override fun onDown(e: MotionEvent): Boolean {
            fling.forceFinished(true)
            return true
        }
        override fun onDoubleTap(e: MotionEvent): Boolean {
            scale(if (zoom > 1f) 1f else 2f, e.x, e.y)
            return true
        }
        override fun onScroll(e: MotionEvent?, end: MotionEvent, dx: Float, dy: Float): Boolean {
            if (!pinch.isInProgress) move(xOffset + dx, yOffset + dy)
            return true
        }
        override fun onFling(e: MotionEvent?, end: MotionEvent, vx: Float, vy: Float): Boolean {
            fling.fling(xOffset.toInt(), yOffset.toInt(), -vx.toInt(), -vy.toInt(), 0, maxX.toInt(), 0, maxY.toInt())
            postInvalidateOnAnimation()
            return true
        }
    })

    override fun computeScroll() {
        if (fling.computeScrollOffset()) move(fling.currX.toFloat(), fling.currY.toFloat())
    }

    override fun onTouchEvent(event: MotionEvent): Boolean {
        pinch.onTouchEvent(event)
        gestures.onTouchEvent(event)
        return true
    }

    override fun onDetachedFromWindow() {
        closed = true
        cache.evictAll()
        worker.execute { if (::pdf.isInitialized) pdf.close() }
        worker.shutdown()
        super.onDetachedFromWindow()
    }
}
