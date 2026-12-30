package com.edzet.remote

import android.animation.ValueAnimator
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
import android.view.animation.DecelerateInterpolator
import android.widget.OverScroller
import androidx.core.graphics.ColorUtils
import java.util.concurrent.Executors
import kotlin.math.sqrt

// Only the worker touches the renderer. Keep one render in flight and
// prioritize the current viewport again after each page or gesture.
internal class PageReader private constructor(
    context: Context,
    private val ready: () -> Unit,
    private val failed: () -> Unit,
) : View(context) {

    // Legacy full-PDF descriptor mode
    constructor(
        context: Context,
        descriptor: ParcelFileDescriptor,
        ready: () -> Unit = {},
        failed: () -> Unit,
    ) : this(context, ready, failed) {
        initFullPdf(descriptor)
    }

    // Progressive pages_v2 mode (immediate Page 0 mount + on-demand per-page fetch & prefetch)
    constructor(
        context: Context,
        pageSizes: List<Pair<Int, Int>>,
        pageZeroBytes: ByteArray,
        getCachedPage: (Int) -> ByteArray?,
        fetchPage: (Int, (ByteArray?) -> Unit) -> Long,
        cancelRequest: (Long) -> Unit,
        ready: () -> Unit = {},
        failed: () -> Unit,
    ) : this(context, ready, failed) {
        this.progressive = true
        this.getCachedPage = getCachedPage
        this.fetchPage = fetchPage
        this.cancelRequest = cancelRequest
        initProgressive(pageSizes, pageZeroBytes)
    }

    private val worker = Executors.newSingleThreadExecutor()
    private var pdf: PdfRenderer? = null
    private var progressive = false
    private var getCachedPage: ((Int) -> ByteArray?)? = null
    private var fetchPage: ((Int, (ByteArray?) -> Unit) -> Long)? = null
    private var cancelRequest: ((Long) -> Unit)? = null
    private val pageBytes = object : LinkedHashMap<Int, ByteArray>(8, .75f, true) {
        override fun removeEldestEntry(eldest: MutableMap.MutableEntry<Int, ByteArray>?) = size > 6
    }
    private val fetchingPages = HashSet<Int>()
    private val failedPages = HashSet<Int>()
    private val inFlightRids = HashMap<Int, Long>()

    private val naturalSizes = mutableListOf<Pair<Int, Int>>()
    private val pages = mutableListOf<RectF>()
    private val ink = Paint(Paint.FILTER_BITMAP_FLAG)
    // RGB_565 bitmaps use 2 bytes/px — doubles cached page capacity in RAM.
    private val cache = object : LruCache<Int, Bitmap>(32 shl 20) {
        override fun sizeOf(key: Int, value: Bitmap) = value.byteCount
    }
    // Single reusable ARGB_8888 scratch buffer on worker (PdfRenderer requires ARGB_8888).
    private var renderScratch: Bitmap? = null

    private val density = resources.displayMetrics.density
    private val palette = Palette.of(context)
    private val gutter = density * 20
    private val bottom = density * 8
    private val label = Paint(Paint.ANTI_ALIAS_FLAG).apply {
        color = palette.muted
        textSize = android.util.TypedValue.applyDimension(
            android.util.TypedValue.COMPLEX_UNIT_SP, EdzetUi.FS_12, resources.displayMetrics
        )
        typeface = android.graphics.Typeface.create(android.graphics.Typeface.DEFAULT, 500, false)
        textAlign = Paint.Align.CENTER
        fontFeatureSettings = "tnum"
    }
    private val badgeHeight = maxOf(22 * density, label.descent() - label.ascent() + 4 * density)
    private val gap = 24 * density + badgeHeight
    private val badge = RectF()
    private val pillRect = RectF()
    private val shadowRect = RectF()
    private val skeletonRect = RectF()

    // Pre-allocated paints — zero allocations and zero setShadowLayer() in onDraw().
    private val badgeFill = Paint(Paint.ANTI_ALIAS_FLAG).apply {
        color = if (palette.dark) palette.container else palette.canvas
    }
    private val pillFill = Paint(Paint.ANTI_ALIAS_FLAG).apply {
        color = palette.paper
    }
    private val pillBorder = Paint(Paint.ANTI_ALIAS_FLAG).apply {
        style = Paint.Style.STROKE
        strokeWidth = density
        color = palette.bezel
    }
    private val pillText = Paint(Paint.ANTI_ALIAS_FLAG).apply {
        color = palette.ink
        textSize = android.util.TypedValue.applyDimension(
            android.util.TypedValue.COMPLEX_UNIT_SP, EdzetUi.FS_12, resources.displayMetrics
        )
        typeface = android.graphics.Typeface.create(android.graphics.Typeface.DEFAULT, 600, false)
        textAlign = Paint.Align.CENTER
        fontFeatureSettings = "tnum"
    }
    private val badgeBorder = Paint(Paint.ANTI_ALIAS_FLAG).apply {
        style = Paint.Style.STROKE
        strokeWidth = density
        color = palette.bezel
    }
    private val pageShadow = Paint().apply {
        color = if (palette.dark) ColorUtils.setAlphaComponent(context.getColor(R.color.overlay), 68) else palette.line
    }
    private val pageFill = Paint().apply { color = palette.paper }
    private val pageBorder = Paint().apply {
        style = Paint.Style.STROKE
        color = palette.bezel
    }
    private val skeletonBar = Paint(Paint.ANTI_ALIAS_FLAG).apply {
        color = palette.pill
    }

    private var firstRender = true
    private var zoom = 1f
    private var xOffset = 0f
    private var yOffset = 0f
    private var rendering = false
    private var closed = false
    private var zoomAnimator: ValueAnimator? = null
    private var scrollPillAlpha = 0f
    private var scrollPillFade: ValueAnimator? = null
    private val hideScrollPill = Runnable { fadeOutScrollPill() }
    private val fling = OverScroller(context)
    private val maxX get() = width * (zoom - 1)
    private val maxY get() = maxOf(0f, (pages.lastOrNull()?.bottom ?: 0f) * zoom + bottom - height)

    init {
        setBackgroundColor(palette.frame)
        if (Build.VERSION.SDK_INT >= 29) isForceDarkAllowed = false
    }

    private fun initFullPdf(descriptor: ParcelFileDescriptor) {
        worker.execute {
            try {
                val renderer = PdfRenderer(descriptor)
                pdf = renderer
                val count = renderer.pageCount
                require(count in 1..500)
                // Open Page 0 first so it lays out and renders immediately before scanning pages 1..N-1.
                val first = renderer.openPage(0).use { p ->
                    require(p.height.toFloat() / p.width in 0.1f..10f)
                    p.width to p.height
                }
                val provisional = List(count) { first }
                post {
                    if (!closed) {
                        naturalSizes.clear()
                        naturalSizes.addAll(provisional)
                        pages.clear()
                        repeat(count) { pages.add(RectF()) }
                        layoutPages()
                    }
                }
                if (count > 1 && !closed) {
                    val actual = MutableList(count) { first }
                    var changed = false
                    for (index in 1 until count) {
                        if (closed) break
                        val size = renderer.openPage(index).use { p ->
                            require(p.height.toFloat() / p.width in 0.1f..10f)
                            p.width to p.height
                        }
                        actual[index] = size
                        if (size != first) changed = true
                    }
                    if (changed && !closed) {
                        post {
                            if (!closed) {
                                naturalSizes.clear()
                                naturalSizes.addAll(actual)
                                layoutPages()
                            }
                        }
                    }
                }
            } catch (_: Exception) {
                if (pdf == null) runCatching { descriptor.close() }
                post { if (!closed) failed() }
            }
        }
    }

    private fun initProgressive(pageSizes: List<Pair<Int, Int>>, pageZeroBytes: ByteArray) {
        require(pageSizes.size in 1..500)
        pageBytes[0] = pageZeroBytes
        naturalSizes.addAll(pageSizes)
        repeat(pageSizes.size) { pages.add(RectF()) }
        layoutPages()
    }

    private fun layoutPages() {
        if (width <= gutter * 2 || pages.isEmpty()) return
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
        var lastVisible = -1
        for ((i, rect) in pages.withIndex()) {
            if (rect.bottom * zoom < yOffset) continue
            if ((rect.top - gap) * zoom > yOffset + height) break
            if (rect.isEmpty) continue
            lastVisible = i

            val caption = "Page ${i + 1} of ${pages.size}"
            val half = label.measureText(caption) / 2 + density * 9
            val y = rect.top * zoom - yOffset - 10 * density
            badge.set(width / 2f - half, y - badgeHeight, width / 2f + half, y)
            canvas.drawRoundRect(badge, 6 * density, 6 * density, badgeFill)
            canvas.drawRoundRect(badge, 6 * density, 6 * density, badgeBorder)
            canvas.drawText(caption, badge.centerX(), badge.centerY() - (label.ascent() + label.descent()) / 2, label)

            canvas.save()
            canvas.translate(-xOffset, -yOffset)
            canvas.scale(zoom, zoom)

            // Lightweight drop-offset shadow (avoids setShadowLayer software blur overhead).
            val drop = 2f * density / zoom
            shadowRect.set(rect.left + drop * 0.5f, rect.top + drop, rect.right + drop * 0.5f, rect.bottom + drop)
            canvas.drawRect(shadowRect, pageShadow)
            canvas.drawRect(rect, pageFill)

            val bitmap = cache.get(i)
            if (bitmap != null) {
                canvas.drawBitmap(bitmap, null, rect, ink)
            } else {
                drawPlaceholder(canvas, rect, i)
            }

            pageBorder.strokeWidth = density / zoom
            canvas.drawRect(rect, pageBorder)
            canvas.restore()

            val (w, h) = targetSize(rect)
            if (i !in failedPages && !requested && !rendering && !closed && !pinch.isInProgress &&
                (bitmap == null || bitmap.width < w)) {
                if (progressive) {
                    val bytes = resolveProgressiveBytes(i)
                    if (bytes != null) {
                        requested = true
                        renderProgressive(i, bytes, w, h)
                    } else {
                        ensurePageFetched(i)
                    }
                } else {
                    requested = true
                    renderFullPdf(i, w, h)
                }
            }
        }

        // Prefetch adjacent page (lastVisible + 1) once visible pages are satisfied.
        val next = lastVisible + 1
        if (!requested && !rendering && !closed && !pinch.isInProgress && next in pages.indices && next !in failedPages) {
            val rect = pages[next]
            if (!rect.isEmpty) {
                val (w, h) = targetSize(rect)
                val cached = cache.get(next)
                if (cached == null || cached.width < w) {
                    if (progressive) {
                        val bytes = resolveProgressiveBytes(next)
                        if (bytes != null) renderProgressive(next, bytes, w, h)
                        else ensurePageFetched(next)
                    } else {
                        renderFullPdf(next, w, h)
                    }
                }
            }
        }

        // Subtle floating "Page X / N" pill during scroll
        if (scrollPillAlpha > 0.01f && pages.size > 1) {
            val activePage = currentViewportPage()
            val text = "Page ${activePage + 1} / ${pages.size}"
            val tw = pillText.measureText(text)
            val pw = tw + 24f * density
            val ph = 28f * density
            val topY = 12f * density
            pillRect.set((width - pw) / 2f, topY, (width + pw) / 2f, topY + ph)
            val a = (scrollPillAlpha * 255f).toInt().coerceIn(0, 255)
            pillFill.alpha = (a * 0.90f).toInt()
            pillBorder.alpha = (a * 0.45f).toInt()
            pillText.alpha = a
            canvas.drawRoundRect(pillRect, ph / 2f, ph / 2f, pillFill)
            canvas.drawRoundRect(pillRect, ph / 2f, ph / 2f, pillBorder)
            canvas.drawText(text, pillRect.centerX(), pillRect.centerY() - (pillText.ascent() + pillText.descent()) / 2f, pillText)
        }
    }

    fun jump() {
        if (pages.isEmpty()) return
        val field = StudioUi(context).field("Page 1–${pages.size}").apply {
            inputType = android.text.InputType.TYPE_CLASS_NUMBER
            literalText()
            setText((currentViewportPage() + 1).toString())
            selectAll()
        }
        studioDialog(context).setTitle("Go to page")
            .setView(StudioUi(context).fieldPanel(field)).setNegativeButton("Cancel", null)
            .setPositiveButton("Go") { _, _ ->
                val page = (field.text.toString().toIntOrNull() ?: return@setPositiveButton).coerceIn(1, pages.size)
                fling.forceFinished(true)
                move(xOffset, (pages[page - 1].top - gap) * zoom)
                pokeScrollPill()
            }.show()
    }

    private fun currentViewportPage(): Int {
        val midWorldY = (yOffset + height * 0.4f) / zoom
        for ((i, rect) in pages.withIndex()) {
            if (midWorldY <= rect.bottom + gap * 0.5f) return i
        }
        return (pages.size - 1).coerceAtLeast(0)
    }

    private fun pokeScrollPill() {
        if (pages.size <= 1) return
        scrollPillFade?.cancel()
        scrollPillAlpha = 1f
        removeCallbacks(hideScrollPill)
        postDelayed(hideScrollPill, 1100L)
    }

    private fun fadeOutScrollPill() {
        scrollPillFade?.cancel()
        if (!ValueAnimator.areAnimatorsEnabled()) {
            scrollPillAlpha = 0f
            invalidate()
            return
        }
        scrollPillFade = ValueAnimator.ofFloat(scrollPillAlpha, 0f).apply {
            duration = 240L
            addUpdateListener {
                scrollPillAlpha = it.animatedValue as Float
                invalidate()
            }
            start()
        }
    }

    private fun drawPlaceholder(canvas: Canvas, rect: RectF, index: Int) {
        val padX = rect.width() * 0.1f
        val barH = (rect.height() * 0.022f).coerceIn(6f, 18f)
        val topStart = rect.top + rect.height() * 0.14f
        val widths = floatArrayOf(0.52f, 0.80f, 0.76f, 0.68f, 0.80f, 0.44f)
        for ((row, frac) in widths.withIndex()) {
            val y = topStart + row * barH * 2.4f
            if (y + barH > rect.bottom - rect.height() * 0.25f) break
            skeletonRect.set(rect.left + padX, y, rect.left + padX + (rect.width() - 2 * padX) * frac, y + barH)
            canvas.drawRoundRect(skeletonRect, barH / 2f, barH / 2f, skeletonBar)
        }
        val text = if (index in failedPages) "Page ${index + 1} · Tap to retry" else "Loading page ${index + 1}…"
        canvas.drawText(text, rect.centerX(), rect.centerY() + rect.height() * 0.12f, label)
    }

    private fun targetSize(rect: RectF): Pair<Int, Int> {
        val scale = minOf(zoom, sqrt(3_000_000f / (rect.width() * rect.height()).coerceAtLeast(1f)))
        val w = (rect.width() * scale).toInt().coerceAtLeast(1)
        val h = (rect.height() * scale).toInt().coerceAtLeast(1)
        return w to h
    }

    private fun resolveProgressiveBytes(index: Int): ByteArray? {
        if (index in fetchingPages || index in failedPages) return null
        pageBytes[index]?.let { return it }
        val fromCache = getCachedPage?.invoke(index)
        if (fromCache != null) {
            pageBytes[index] = fromCache
            return fromCache
        }
        return null
    }

    private fun ensurePageFetched(index: Int) {
        if (closed || index in fetchingPages || index in failedPages) return
        val fetcher = fetchPage ?: return
        fetchingPages.add(index)
        val rid = fetcher(index) { bytes ->
            if (closed) return@fetcher
            fetchingPages.remove(index)
            inFlightRids.remove(index)
            if (bytes != null) {
                pageBytes[index] = bytes
            } else {
                failedPages.add(index)
            }
            invalidate()
        }
        if (rid > 0L) inFlightRids[index] = rid
    }

    private fun renderPageToRgb565(page: PdfRenderer.Page, w: Int, h: Int): Bitmap {
        var scratch = renderScratch
        if (scratch == null || scratch.isRecycled || scratch.width != w || scratch.height != h) {
            scratch?.recycle()
            scratch = Bitmap.createBitmap(w, h, Bitmap.Config.ARGB_8888)
            renderScratch = scratch
        }
        scratch.eraseColor(Color.WHITE)
        page.render(scratch, null, null, PdfRenderer.Page.RENDER_MODE_FOR_DISPLAY)
        val rgb = Bitmap.createBitmap(w, h, Bitmap.Config.RGB_565)
        Canvas(rgb).drawBitmap(scratch, 0f, 0f, null)
        return rgb
    }

    private fun renderFullPdf(index: Int, w: Int, h: Int) {
        rendering = true
        worker.execute {
            val image = runCatching {
                val renderer = pdf ?: return@runCatching null
                renderer.openPage(index).use { page -> renderPageToRgb565(page, w, h) }
            }.getOrNull()
            post {
                if (closed) return@post
                rendering = false
                if (image == null) { failedPages.add(index); invalidate(); return@post }
                publishBitmap(index, image)
            }
        }
    }

    private fun renderProgressive(index: Int, bytes: ByteArray, w: Int, h: Int) {
        rendering = true
        worker.execute {
            val image = runCatching {
                memoryPdf(context, bytes).use { fd ->
                    PdfRenderer(fd).use { renderer ->
                        require(renderer.pageCount >= 1)
                        renderer.openPage(0).use { page -> renderPageToRgb565(page, w, h) }
                    }
                }
            }.getOrNull()
            post {
                if (closed) return@post
                rendering = false
                if (image == null) {
                    failedPages.add(index)
                    invalidate()
                    return@post
                }
                publishBitmap(index, image)
            }
        }
    }

    private fun publishBitmap(index: Int, image: Bitmap) {
        cache.put(index, image)
        if (firstRender) {
            firstRender = false
            contentDescription = "Document, ${pages.size} pages"
            ready()
        }
        invalidate()
    }

    private fun move(x: Float, y: Float, animate: Boolean = false) {
        xOffset = x.coerceIn(0f, maxX)
        yOffset = y.coerceIn(0f, maxY)
        if (animate) postInvalidateOnAnimation() else invalidate()
    }

    private fun scale(value: Float, x: Float, y: Float) {
        val next = value.coerceIn(1f, 4f)
        val factor = next / zoom
        zoom = next
        move((xOffset + x) * factor - x, (yOffset + y) * factor - y)
    }

    private fun animateScale(targetZoom: Float, focusX: Float, focusY: Float) {
        zoomAnimator?.cancel()
        val endZoom = targetZoom.coerceIn(1f, 4f)
        if (!ValueAnimator.areAnimatorsEnabled()) {
            scale(endZoom, focusX, focusY)
            return
        }
        val startZoom = zoom
        val startX = xOffset
        val startY = yOffset
        val factor = endZoom / startZoom
        val endX = ((startX + focusX) * factor - focusX).coerceIn(0f, width * (endZoom - 1f))
        val endMaxY = maxOf(0f, (pages.lastOrNull()?.bottom ?: 0f) * endZoom + bottom - height)
        val endY = ((startY + focusY) * factor - focusY).coerceIn(0f, endMaxY)
        zoomAnimator = ValueAnimator.ofFloat(0f, 1f).apply {
            duration = 220L
            interpolator = DecelerateInterpolator(2f)
            addUpdateListener { anim ->
                val t = anim.animatedValue as Float
                zoom = startZoom + (endZoom - startZoom) * t
                move(startX + (endX - startX) * t, startY + (endY - startY) * t, animate = true)
            }
            start()
        }
    }

    private val pinch = ScaleGestureDetector(context, object : ScaleGestureDetector.SimpleOnScaleGestureListener() {
        override fun onScaleBegin(detector: ScaleGestureDetector): Boolean {
            zoomAnimator?.cancel()
            return true
        }
        override fun onScale(d: ScaleGestureDetector): Boolean {
            scale(zoom * d.scaleFactor, d.focusX, d.focusY)
            return true
        }
        override fun onScaleEnd(d: ScaleGestureDetector) = invalidate()
    }).apply { isQuickScaleEnabled = false }

    private val gestures = GestureDetector(context, object : GestureDetector.SimpleOnGestureListener() {
        override fun onDown(e: MotionEvent): Boolean {
            zoomAnimator?.cancel()
            fling.forceFinished(true)
            return true
        }
        override fun onSingleTapConfirmed(e: MotionEvent): Boolean {
            val index = pages.indexOfFirst { it.contains((xOffset + e.x) / zoom, (yOffset + e.y) / zoom) }
            if (failedPages.remove(index)) {
                pageBytes.remove(index)
                if (progressive) ensurePageFetched(index)
                invalidate()
                return true
            }
            return false
        }
        override fun onDoubleTap(e: MotionEvent): Boolean {
            animateScale(if (zoom > 1.05f) 1f else 2f, e.x, e.y)
            return true
        }
        override fun onScroll(e: MotionEvent?, end: MotionEvent, dx: Float, dy: Float): Boolean {
            if (!pinch.isInProgress) {
                pokeScrollPill()
                move(xOffset + dx, yOffset + dy)
            }
            return true
        }
        override fun onFling(e: MotionEvent?, end: MotionEvent, vx: Float, vy: Float): Boolean {
            pokeScrollPill()
            fling.fling(xOffset.toInt(), yOffset.toInt(), -vx.toInt(), -vy.toInt(), 0, maxX.toInt(), 0, maxY.toInt())
            postInvalidateOnAnimation()
            return true
        }
    })

    override fun computeScroll() {
        if (fling.computeScrollOffset()) {
            pokeScrollPill()
            move(fling.currX.toFloat(), fling.currY.toFloat(), animate = true)
        }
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
        zoomAnimator?.cancel()
        scrollPillFade?.cancel()
        removeCallbacks(hideScrollPill)
        val cancel = cancelRequest
        if (cancel != null) {
            for (rid in inFlightRids.values) cancel(rid)
        }
        inFlightRids.clear()
        fetchingPages.clear()
        pageBytes.clear()
        cache.evictAll()
        worker.execute {
            runCatching { pdf?.close() }
            pdf = null
            renderScratch?.recycle()
            renderScratch = null
        }
        worker.shutdown()
        super.onDetachedFromWindow()
    }
}
