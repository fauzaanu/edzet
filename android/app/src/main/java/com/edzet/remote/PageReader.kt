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
import android.view.accessibility.AccessibilityNodeInfo
import android.widget.OverScroller
import java.util.concurrent.Executors
import kotlin.math.sqrt

// Only the worker touches the renderer. Keep one render in flight and
// prioritize the current viewport again after each page or gesture.
internal class PageReader(context: Context, descriptor: ParcelFileDescriptor,
                          private val ready: () -> Unit = {}, private val failed: () -> Unit) :
    View(context) {
    private val worker = Executors.newSingleThreadExecutor()
    private lateinit var pdf: PdfRenderer
    private val naturalSizes = mutableListOf<Pair<Int, Int>>()
    private val pages = mutableListOf<RectF>()
    private val ink = Paint(Paint.FILTER_BITMAP_FLAG)
    private val cache = object : LruCache<Int, Bitmap>(32 shl 20) {
        override fun sizeOf(key: Int, value: Bitmap) = value.byteCount
    }
    private val density = resources.displayMetrics.density
    private val palette = Palette(context)
    private val gutter = density * 20
    private val bottom = density * 8
    private val label = Paint(Paint.ANTI_ALIAS_FLAG).apply {
        color = palette.muted
        textSize = android.util.TypedValue.applyDimension(android.util.TypedValue.COMPLEX_UNIT_SP,
            12f, resources.displayMetrics)
        typeface = android.graphics.Typeface.create(android.graphics.Typeface.DEFAULT, 500, false)
        textAlign = Paint.Align.CENTER
        fontFeatureSettings = "tnum"
    }
    private val badgeHeight = maxOf(22 * density, label.descent() - label.ascent() + 4 * density)
    private val gap = 24 * density + badgeHeight
    private val badge = RectF()
    private val decoration = Paint(Paint.ANTI_ALIAS_FLAG)
    private var firstRender = true
    private var zoom = 1f
    private var xOffset = 0f
    private var yOffset = 0f
    private var rendering = false
    private var closed = false
    private val fling = OverScroller(context)
    private val maxX get() = width * (zoom - 1)
    private val maxY get() = maxOf(0f, (pages.lastOrNull()?.bottom ?: 0f) * zoom + bottom - height)

    init {
        setBackgroundColor(if (palette.dark) 0xff141518.toInt() else 0xffebedf2.toInt())
        if (Build.VERSION.SDK_INT >= 29) isForceDarkAllowed = false
        worker.execute {
            try {
                pdf = PdfRenderer(descriptor)
                require(pdf.pageCount in 1..500)
                val sizes = List(pdf.pageCount) { index ->
                    pdf.openPage(index).use { page ->
                        require(page.height.toFloat() / page.width in 0.1f..10f)
                        page.width to page.height
                    }
                }
                post {
                    if (!closed) {
                        naturalSizes.addAll(sizes)
                        repeat(sizes.size) { pages.add(RectF()) }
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
        if (width <= gutter * 2) return
        var top = gap
        for ((i, page) in pages.withIndex()) {
            val (w, h) = naturalSizes[i]
            // PDF points map to CSS pixels at 96/72. Never enlarge a small sheet at rest.
            val fitted = minOf(width - 2 * gutter, w * density * (96f / 72f))
            val left = (width - fitted) / 2
            page.set(left, top, left + fitted, top + fitted * h / w)
            top = page.bottom + gap
        }
        move(xOffset, yOffset)
    }

    override fun onSizeChanged(w: Int, h: Int, oldw: Int, oldh: Int) = layoutPages()

    override fun onDraw(canvas: Canvas) {
        if (pages.isEmpty()) {
            canvas.drawText("Loading preview…", width / 2f, height / 2f, label)
            return
        }
        var requested = false
        for ((i, rect) in pages.withIndex()) {
            if (rect.bottom * zoom < yOffset) continue
            if ((rect.top - gap) * zoom > yOffset + height) break
            if (rect.isEmpty) continue
            val caption = "Page ${i + 1} of ${pages.size}"
            val half = label.measureText(caption) / 2 + density * 9
            val y = rect.top * zoom - yOffset - 10 * density
            badge.set(width / 2f - half, y - badgeHeight, width / 2f + half, y)
            decoration.color = if (palette.dark) palette.container else palette.canvas
            decoration.setShadowLayer(density, 0f, 0f, palette.bezel)
            canvas.drawRoundRect(badge, 6 * density, 6 * density, decoration)
            canvas.drawText(caption, badge.centerX(), badge.centerY() - (label.ascent() + label.descent()) / 2, label)
            canvas.save()
            canvas.translate(-xOffset, -yOffset)
            canvas.scale(zoom, zoom)
            decoration.color = Color.WHITE
            decoration.setShadowLayer(9 * density, 0f, 4 * density, 0x29101828)
            canvas.drawRect(rect, decoration)
            decoration.clearShadowLayer()
            val bitmap = cache.get(i)
            if (bitmap != null) canvas.drawBitmap(bitmap, null, rect, ink)
            else canvas.drawText("Loading preview…", rect.centerX(), rect.centerY(), label)
            decoration.style = Paint.Style.STROKE
            decoration.strokeWidth = density / zoom
            decoration.color = 0x24101828
            canvas.drawRect(rect, decoration)
            decoration.style = Paint.Style.FILL
            canvas.restore()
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
                if (firstRender) {
                    firstRender = false
                    contentDescription = "Document, ${pages.size} pages"
                    ready()
                }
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

    override fun onInitializeAccessibilityNodeInfo(info: AccessibilityNodeInfo) {
        super.onInitializeAccessibilityNodeInfo(info)
        info.isScrollable = maxY > 0
        if (yOffset < maxY) info.addAction(AccessibilityNodeInfo.AccessibilityAction.ACTION_SCROLL_FORWARD)
        if (yOffset > 0) info.addAction(AccessibilityNodeInfo.AccessibilityAction.ACTION_SCROLL_BACKWARD)
        if (!firstRender) info.addAction(AccessibilityNodeInfo.AccessibilityAction(
            AccessibilityNodeInfo.ACTION_CLICK, if (zoom > 1f) "Fit page width" else "Zoom in"))
    }

    override fun performAccessibilityAction(action: Int, arguments: android.os.Bundle?): Boolean {
        when (action) {
            AccessibilityNodeInfo.ACTION_SCROLL_FORWARD -> if (yOffset < maxY) move(xOffset, yOffset + height * .9f) else return false
            AccessibilityNodeInfo.ACTION_SCROLL_BACKWARD -> if (yOffset > 0) move(xOffset, yOffset - height * .9f) else return false
            AccessibilityNodeInfo.ACTION_CLICK -> if (!firstRender) scale(if (zoom > 1f) 1f else 2f, width / 2f, height / 2f) else return false
            else -> return super.performAccessibilityAction(action, arguments)
        }
        fling.forceFinished(true)
        sendAccessibilityEvent(android.view.accessibility.AccessibilityEvent.TYPE_VIEW_SCROLLED)
        return true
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
