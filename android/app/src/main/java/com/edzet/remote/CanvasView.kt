package com.edzet.remote

import android.animation.ValueAnimator
import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.DashPathEffect
import android.graphics.Paint
import android.graphics.Path
import android.graphics.RectF
import android.graphics.Typeface
import android.os.Build
import android.text.Layout
import android.text.SpannableString
import android.text.Spanned
import android.text.StaticLayout
import android.text.TextDirectionHeuristics
import android.text.TextPaint
import android.text.TextUtils
import android.text.style.StrikethroughSpan
import android.text.style.StyleSpan
import android.text.style.TypefaceSpan
import android.util.Base64
import android.util.LruCache
import android.view.GestureDetector
import android.view.HapticFeedbackConstants
import android.view.MotionEvent
import android.view.ScaleGestureDetector
import android.view.View
import android.view.animation.DecelerateInterpolator
import android.widget.OverScroller
import com.caverock.androidsvg.SVG
import java.util.concurrent.Executors
import kotlin.math.abs
import kotlin.math.ceil
import kotlin.math.cos
import kotlin.math.floor
import kotlin.math.max
import kotlin.math.min
import kotlin.math.sin

internal class CanvasView(context: Context) : View(context) {
    private val density = resources.displayMetrics.density
    private val dark = Palette.of(context).dark
    private val theme = canvasThemeColors(dark)

    private var board: CanvasBoard = CanvasBoard()
    private var frames: List<CanvasObject> = emptyList()
    private var connectors: List<CanvasObject> = emptyList()
    private var shapes: List<CanvasObject> = emptyList()
    private var notesAndTexts: List<CanvasObject> = emptyList()
    private var cards: List<CanvasObject> = emptyList()
    private var strokes: List<CanvasObject> = emptyList()

    private var cam = CanvasCamera()
    private var hasFittedOnce = false
    private var cameraAnimator: ValueAnimator? = null
    private val scroller = OverScroller(context)
    private var lastFlingX = 0
    private var lastFlingY = 0
    private var multiTouch = false
    private var activePointers = 0

    var selectedObjectId: String? = null
        set(value) {
            if (field != value) {
                field = value
                invalidate()
            }
        }

    var onObjectTap: ((CanvasObject) -> Unit)? = null
    var onCameraChanged: ((CanvasCamera) -> Unit)? = null
    var onGestureStateChanged: ((Boolean) -> Unit)? = null

    val isGesturing: Boolean
        get() = activePointers > 0 || pinch.isInProgress || !scroller.isFinished

    // Pre-allocated drawing state (zero allocations in onDraw)
    private val fillPaint = Paint(Paint.ANTI_ALIAS_FLAG).apply { style = Paint.Style.FILL }
    private val strokePaint = Paint(Paint.ANTI_ALIAS_FLAG).apply {
        style = Paint.Style.STROKE
        strokeCap = Paint.Cap.ROUND
        strokeJoin = Paint.Join.ROUND
    }
    private val gridPaint = Paint(Paint.ANTI_ALIAS_FLAG)
    private val bitmapPaint = Paint(Paint.ANTI_ALIAS_FLAG or Paint.FILTER_BITMAP_FLAG)
    private val uiTextPaint = TextPaint(Paint.ANTI_ALIAS_FLAG).apply {
        typeface = Typeface.create("sans-serif", Typeface.NORMAL)
    }
    private val boldTextPaint = TextPaint(Paint.ANTI_ALIAS_FLAG).apply {
        typeface = Typeface.create("sans-serif-medium", Typeface.BOLD)
    }
    private val monoTypeface = Typeface.MONOSPACE
    private val serifTypeface = Typeface.SERIF
    private val sansTypeface = Typeface.SANS_SERIF
    private val rectF = RectF()
    private val rectF2 = RectF()
    private val rectF3 = RectF()
    private val workPath = Path()
    private val arrowPath = Path()
    private val dashCache = HashMap<Long, DashPathEffect>()
    private val strokePathCache = HashMap<String, Path>()
    private val connectorCache = HashMap<String, ResolvedConnector>()
    private val boundsCache = HashMap<String, CanvasBounds>()
    private val layoutCache = LruCache<String, StaticLayout>(256)

    // Decoded card thumbnails (12 MiB bounded cache, decoded off UI thread)
    private val thumbCache = object : LruCache<String, Bitmap>(12 shl 20) {
        override fun sizeOf(key: String, value: Bitmap): Int = value.byteCount
    }
    private val pendingThumbs = HashSet<String>()
    private val failedThumbs = HashSet<String>()
    // Rasterized SVG chart bitmaps (24 MiB bounded cache, decoded off UI thread)
    private val chartCache = object : LruCache<String, Bitmap>(24 shl 20) {
        override fun sizeOf(key: String, value: Bitmap): Int = value.byteCount
    }
    private val pendingCharts = HashSet<String>()
    private val failedCharts = HashSet<String>()
    private val thumbExecutor = Executors.newSingleThreadExecutor()

    init {
        setBackgroundColor(theme.background)
        if (Build.VERSION.SDK_INT >= 29) isForceDarkAllowed = false
    }

    fun camera(): CanvasCamera = cam

    fun setBoard(next: CanvasBoard, preserveCamera: Boolean = false) {
        val hadContent = board.objects.isNotEmpty()
        board = next
        rebuildBuckets()
        if (!preserveCamera || !hasFittedOnce) {
            if (width > 0 && height > 0) {
                if (!preserveCamera || !hadContent) {
                    fitToContent(animated = false)
                }
            } else {
                hasFittedOnce = false
            }
        }
        invalidate()
    }

    private fun rebuildBuckets() {
        val f = ArrayList<CanvasObject>()
        val c = ArrayList<CanvasObject>()
        val sh = ArrayList<CanvasObject>()
        val nt = ArrayList<CanvasObject>()
        val cd = ArrayList<CanvasObject>()
        val st = ArrayList<CanvasObject>()
        strokePathCache.clear()
        connectorCache.clear()
        boundsCache.clear()
        layoutCache.evictAll()

        for (obj in board.objects) {
            when (obj.type) {
                "frame" -> f.add(obj)
                "connector" -> {
                    c.add(obj)
                    resolveConnectorEndpoints(obj, board.byId)?.let { connectorCache[obj.id] = it }
                }
                "shape" -> sh.add(obj)
                "note", "text" -> nt.add(obj)
                "card" -> cd.add(obj)
                "stroke" -> {
                    st.add(obj)
                    strokePathCache[obj.id] = buildSmoothStrokePath(obj)
                }
            }
            boundsCache[obj.id] = obj.effectiveBounds(board.byId)
        }
        frames = f
        connectors = c
        shapes = sh
        notesAndTexts = nt
        cards = cd
        strokes = st
    }

    private fun buildSmoothStrokePath(obj: CanvasObject): Path {
        val path = Path()
        val pts = obj.points
        if (pts.isEmpty()) return path
        val ox = obj.x
        val oy = obj.y
        path.moveTo(ox + pts[0].x, oy + pts[0].y)
        if (pts.size == 1) {
            path.lineTo(ox + pts[0].x + 0.1f, oy + pts[0].y + 0.1f)
            return path
        }
        for (i in 1 until pts.size - 1) {
            val currX = ox + pts[i].x
            val currY = oy + pts[i].y
            val nextX = ox + pts[i + 1].x
            val nextY = oy + pts[i + 1].y
            path.quadTo(currX, currY, (currX + nextX) * 0.5f, (currY + nextY) * 0.5f)
        }
        val last = pts.last()
        path.lineTo(ox + last.x, oy + last.y)
        return path
    }

    fun setCamera(target: CanvasCamera, animated: Boolean = false) {
        cameraAnimator?.cancel()
        scroller.forceFinished(true)
        val clamped = target.copy(zoom = target.zoom.coerceIn(CANVAS_MIN_ZOOM, CANVAS_MAX_ZOOM))
        if (!animated || !ValueAnimator.areAnimatorsEnabled()) {
            cam = clamped
            hasFittedOnce = true
            onCameraChanged?.invoke(cam)
            invalidate()
            return
        }
        val start = cam
        cameraAnimator = ValueAnimator.ofFloat(0f, 1f).apply {
            duration = 220L
            interpolator = DecelerateInterpolator(2f)
            addUpdateListener { anim ->
                val t = anim.animatedValue as Float
                cam = CanvasCamera(
                    tx = start.tx + (clamped.tx - start.tx) * t,
                    ty = start.ty + (clamped.ty - start.ty) * t,
                    zoom = start.zoom + (clamped.zoom - start.zoom) * t,
                )
                hasFittedOnce = true
                onCameraChanged?.invoke(cam)
                invalidate()
            }
            start()
        }
    }

    fun fitToContent(animated: Boolean = true) {
        if (width <= 0 || height <= 0) {
            hasFittedOnce = false
            return
        }
        val pad = 44f * density
        val target = fitCamera(board.computedBounds(), width.toFloat(), height.toFloat(), pad)
        setCamera(target, animated)
    }

    fun zoomBy(factor: Float, animated: Boolean = true) {
        if (width <= 0 || height <= 0) return
        val target = zoomCameraAt(cam, cam.zoom * factor, width / 2f, height / 2f)
        setCamera(target, animated)
    }

    fun zoomTo(nextZoom: Float, animated: Boolean = true) {
        if (width <= 0 || height <= 0) return
        val target = zoomCameraAt(cam, nextZoom, width / 2f, height / 2f)
        setCamera(target, animated)
    }

    fun focusObject(id: String, animated: Boolean = true) {
        val obj = board.byId[id] ?: return
        selectedObjectId = obj.id
        if (width <= 0 || height <= 0) return
        val target = focusObjectCamera(obj, width.toFloat(), height.toFloat(), board.byId, 56f * density)
        setCamera(target, animated)
    }

    override fun onSizeChanged(w: Int, h: Int, oldw: Int, oldh: Int) {
        super.onSizeChanged(w, h, oldw, oldh)
        if (!hasFittedOnce && w > 0 && h > 0) {
            fitToContent(animated = false)
        }
    }

    private fun updateGestureState() {
        onGestureStateChanged?.invoke(isGesturing)
    }

    private val pinch = ScaleGestureDetector(context, object : ScaleGestureDetector.SimpleOnScaleGestureListener() {
        override fun onScaleBegin(detector: ScaleGestureDetector): Boolean {
            cameraAnimator?.cancel()
            scroller.forceFinished(true)
            updateGestureState()
            return true
        }

        override fun onScale(detector: ScaleGestureDetector): Boolean {
            cam = zoomCameraAt(cam, cam.zoom * detector.scaleFactor, detector.focusX, detector.focusY)
            onCameraChanged?.invoke(cam)
            invalidate()
            return true
        }

        override fun onScaleEnd(detector: ScaleGestureDetector) {
            updateGestureState()
            invalidate()
        }
    }).apply { isQuickScaleEnabled = false }

    private val gestures = GestureDetector(context, object : GestureDetector.SimpleOnGestureListener() {
        override fun onDown(e: MotionEvent): Boolean {
            cameraAnimator?.cancel()
            scroller.forceFinished(true)
            return true
        }

        override fun onScroll(e1: MotionEvent?, e2: MotionEvent, distanceX: Float, distanceY: Float): Boolean {
            if (multiTouch || pinch.isInProgress) return true
            cam = cam.copy(tx = cam.tx - distanceX, ty = cam.ty - distanceY)
            onCameraChanged?.invoke(cam)
            invalidate()
            return true
        }

        override fun onFling(e1: MotionEvent?, e2: MotionEvent, velocityX: Float, velocityY: Float): Boolean {
            if (multiTouch || pinch.isInProgress) return false
            lastFlingX = 0
            lastFlingY = 0
            scroller.fling(0, 0, velocityX.toInt(), velocityY.toInt(), -40000, 40000, -40000, 40000)
            updateGestureState()
            postInvalidateOnAnimation()
            return true
        }

        override fun onSingleTapConfirmed(e: MotionEvent): Boolean {
            if (multiTouch) return false
            val wx = cam.screenToWorldX(e.x)
            val wy = cam.screenToWorldY(e.y)
            val hit = board.hitTest(wx, wy)
            selectedObjectId = hit?.id
            if (hit != null) {
                performHapticFeedback(HapticFeedbackConstants.CLOCK_TICK)
                onObjectTap?.invoke(hit)
            }
            return true
        }

        override fun onDoubleTap(e: MotionEvent): Boolean {
            if (multiTouch) return false
            val wx = cam.screenToWorldX(e.x)
            val wy = cam.screenToWorldY(e.y)
            val hit = board.hitTest(wx, wy)
            performHapticFeedback(HapticFeedbackConstants.CLOCK_TICK)
            if (hit != null) {
                selectedObjectId = hit.id
                val target = focusObjectCamera(hit, width.toFloat(), height.toFloat(), board.byId, 52f * density)
                val alreadyClose = abs(cam.zoom - target.zoom) < 0.08f &&
                    abs(cam.tx - target.tx) < 24f * density &&
                    abs(cam.ty - target.ty) < 24f * density
                if (alreadyClose) fitToContent(animated = true) else setCamera(target, animated = true)
            } else {
                fitToContent(animated = true)
            }
            return true
        }
    })

    override fun computeScroll() {
        if (scroller.computeScrollOffset()) {
            val dx = (scroller.currX - lastFlingX).toFloat()
            val dy = (scroller.currY - lastFlingY).toFloat()
            lastFlingX = scroller.currX
            lastFlingY = scroller.currY
            if (dx != 0f || dy != 0f) {
                cam = cam.copy(tx = cam.tx + dx, ty = cam.ty + dy)
                onCameraChanged?.invoke(cam)
            }
            postInvalidateOnAnimation()
            if (scroller.isFinished) updateGestureState()
        }
    }

    override fun onTouchEvent(event: MotionEvent): Boolean {
        when (event.actionMasked) {
            MotionEvent.ACTION_DOWN -> {
                multiTouch = false
                activePointers = 1
                parent?.requestDisallowInterceptTouchEvent(true)
                updateGestureState()
            }
            MotionEvent.ACTION_POINTER_DOWN -> {
                multiTouch = true
                activePointers = event.pointerCount
            }
            MotionEvent.ACTION_UP, MotionEvent.ACTION_CANCEL -> {
                activePointers = 0
                parent?.requestDisallowInterceptTouchEvent(false)
                updateGestureState()
            }
        }
        if (event.pointerCount > 1) multiTouch = true
        pinch.onTouchEvent(event)
        gestures.onTouchEvent(event)
        return true
    }

    override fun onDraw(canvas: Canvas) {
        val w = width.toFloat()
        val h = height.toFloat()
        if (w <= 0f || h <= 0f) return

        drawBackgroundGrid(canvas, w, h)

        val worldLeft = cam.screenToWorldX(0f) - 48f / cam.zoom
        val worldTop = cam.screenToWorldY(0f) - 48f / cam.zoom
        val worldRight = cam.screenToWorldX(w) + 48f / cam.zoom
        val worldBottom = cam.screenToWorldY(h) + 48f / cam.zoom

        canvas.save()
        canvas.translate(cam.tx, cam.ty)
        canvas.scale(cam.zoom, cam.zoom)

        // 1. Frames
        for (i in frames.indices) {
            val obj = frames[i]
            if (inViewport(obj, worldLeft, worldTop, worldRight, worldBottom, extraTop = 36f)) {
                drawFrame(canvas, obj)
            }
        }
        // 2. Connectors
        for (i in connectors.indices) {
            val obj = connectors[i]
            if (inViewport(obj, worldLeft, worldTop, worldRight, worldBottom)) {
                drawConnector(canvas, obj)
            }
        }
        // 3. Shapes
        for (i in shapes.indices) {
            val obj = shapes[i]
            if (inViewport(obj, worldLeft, worldTop, worldRight, worldBottom)) {
                drawShape(canvas, obj)
            }
        }
        // 4. Notes & Text
        for (i in notesAndTexts.indices) {
            val obj = notesAndTexts[i]
            if (inViewport(obj, worldLeft, worldTop, worldRight, worldBottom)) {
                if (obj.type == "note") drawNote(canvas, obj) else drawTextObj(canvas, obj)
            }
        }
        // 5. Cards
        for (i in cards.indices) {
            val obj = cards[i]
            if (inViewport(obj, worldLeft, worldTop, worldRight, worldBottom)) {
                drawCard(canvas, obj)
            }
        }
        // 6. Strokes
        for (i in strokes.indices) {
            val obj = strokes[i]
            if (inViewport(obj, worldLeft, worldTop, worldRight, worldBottom)) {
                drawStroke(canvas, obj)
            }
        }
        // 7. Selection ring
        val selId = selectedObjectId
        if (selId != null) {
            val sel = board.byId[selId]
            if (sel != null && inViewport(sel, worldLeft, worldTop, worldRight, worldBottom)) {
                drawSelectionRing(canvas, sel)
            }
        }

        canvas.restore()
    }

    private fun inViewport(
        obj: CanvasObject,
        wl: Float,
        wt: Float,
        wr: Float,
        wb: Float,
        extraTop: Float = 0f,
    ): Boolean {
        val b = boundsCache[obj.id] ?: obj.effectiveBounds(board.byId)
        return b.x + b.width >= wl && b.x <= wr && b.y + b.height >= wt && (b.y - extraTop) <= wb
    }

    private fun drawBackgroundGrid(canvas: Canvas, viewW: Float, viewH: Float) {
        val kind = board.meta.background.lowercase()
        if (kind == "none" || kind == "plain" || kind == "solid") return
        val baseStep = board.meta.gridSize.coerceIn(12, 96).toFloat()
        var stepWorld = baseStep
        val minScreenStep = 18f * density
        while (stepWorld * cam.zoom < minScreenStep && stepWorld < 4096f) {
            stepWorld *= 2f
        }
        val stepScreen = stepWorld * cam.zoom
        if (stepScreen < 10f) return

        val startWorldX = floor(cam.screenToWorldX(0f) / stepWorld) * stepWorld
        val endWorldX = ceil(cam.screenToWorldX(viewW) / stepWorld) * stepWorld
        val startWorldY = floor(cam.screenToWorldY(0f) / stepWorld) * stepWorld
        val endWorldY = ceil(cam.screenToWorldY(viewH) / stepWorld) * stepWorld

        if (kind == "grid" || kind == "lines") {
            gridPaint.style = Paint.Style.STROKE
            gridPaint.color = theme.gridLineColor
            gridPaint.strokeWidth = max(1f, density * 0.75f)
            var wx = startWorldX
            while (wx <= endWorldX) {
                val sx = cam.worldToScreenX(wx)
                canvas.drawLine(sx, 0f, sx, viewH, gridPaint)
                wx += stepWorld
            }
            var wy = startWorldY
            while (wy <= endWorldY) {
                val sy = cam.worldToScreenY(wy)
                canvas.drawLine(0f, sy, viewW, sy, gridPaint)
                wy += stepWorld
            }
        } else {
            gridPaint.style = Paint.Style.FILL
            gridPaint.color = theme.dotColor
            val dotRadius = (1.25f * density).coerceAtMost(stepScreen * 0.14f)
            var wy = startWorldY
            while (wy <= endWorldY) {
                val sy = cam.worldToScreenY(wy)
                var wx = startWorldX
                while (wx <= endWorldX) {
                    val sx = cam.worldToScreenX(wx)
                    canvas.drawCircle(sx, sy, dotRadius, gridPaint)
                    wx += stepWorld
                }
                wy += stepWorld
            }
        }
    }

    private fun drawFrame(canvas: Canvas, obj: CanvasObject) {
        val w = obj.width.coerceAtLeast(40f)
        val h = obj.height.coerceAtLeast(40f)
        val radius = if (obj.style.cornerRadius >= 0f) obj.style.cornerRadius else 14f
        rectF.set(obj.x, obj.y, obj.x + w, obj.y + h)

        fillPaint.color = parseCanvasColor(obj.style.fillColor) ?: theme.frameFill
        applyOpacity(fillPaint, obj.style.opacity)
        canvas.drawRoundRect(rectF, radius, radius, fillPaint)

        strokePaint.color = parseCanvasColor(obj.style.strokeColor) ?: theme.frameBorder
        strokePaint.strokeWidth = max(1.25f, obj.style.strokeWidth)
        strokePaint.pathEffect = dashEffect(obj.style.dash, strokePaint.strokeWidth)
        applyOpacity(strokePaint, obj.style.opacity)
        canvas.drawRoundRect(rectF, radius, radius, strokePaint)
        strokePaint.pathEffect = null

        val label = obj.title.ifBlank { "Frame" }
        if (cam.zoom >= 0.15f) {
            boldTextPaint.textSize = 13f
            boldTextPaint.color = theme.ink
            val maxPillW = max(90f, w)
            val measured = boldTextPaint.measureText(label)
            val pillW = min(maxPillW, measured + 22f)
            val pillH = 24f
            rectF2.set(obj.x, obj.y - pillH - 6f, obj.x + pillW, obj.y - 6f)
            fillPaint.color = theme.frameHeaderFill
            canvas.drawRoundRect(rectF2, 7f, 7f, fillPaint)
            strokePaint.color = theme.frameBorder
            strokePaint.strokeWidth = 1f
            canvas.drawRoundRect(rectF2, 7f, 7f, strokePaint)
            val shown = TextUtils.ellipsize(label, boldTextPaint, pillW - 18f, TextUtils.TruncateAt.END).toString()
            val ty = rectF2.centerY() - (boldTextPaint.ascent() + boldTextPaint.descent()) * 0.5f
            canvas.drawText(shown, rectF2.left + 9f, ty, boldTextPaint)
        }
    }

    private fun drawConnector(canvas: Canvas, obj: CanvasObject) {
        val resolved = connectorCache[obj.id] ?: return
        val sw = if (obj.style.strokeWidth > 0f) obj.style.strokeWidth else 2f
        val color = parseCanvasColor(obj.style.strokeColor) ?: theme.connectorDefault
        strokePaint.color = color
        strokePaint.strokeWidth = sw
        strokePaint.pathEffect = dashEffect(obj.style.dash, sw)
        applyOpacity(strokePaint, obj.style.opacity)

        workPath.reset()
        if (resolved.routing == "curved") {
            workPath.moveTo(resolved.startX, resolved.startY)
            workPath.cubicTo(
                resolved.c1x, resolved.c1y,
                resolved.c2x, resolved.c2y,
                resolved.endX, resolved.endY,
            )
        } else if (resolved.polyline.isNotEmpty()) {
            val first = resolved.polyline[0]
            workPath.moveTo(first.first, first.second)
            for (i in 1 until resolved.polyline.size) {
                val p = resolved.polyline[i]
                workPath.lineTo(p.first, p.second)
            }
        }
        canvas.drawPath(workPath, strokePaint)
        strokePaint.pathEffect = null

        val arrowSize = max(9f, sw * 4.2f)
        if (obj.startArrow.isNotEmpty() && obj.startArrow != "none") {
            drawArrowHead(canvas, resolved.startX, resolved.startY, resolved.startAngle, arrowSize, color, obj.startArrow)
        }
        if (obj.endArrow.isNotEmpty() && obj.endArrow != "none") {
            drawArrowHead(canvas, resolved.endX, resolved.endY, resolved.endAngle, arrowSize, color, obj.endArrow)
        }

        if (obj.label.isNotBlank() && cam.zoom >= 0.22f) {
            uiTextPaint.textSize = 12f
            uiTextPaint.typeface = sansTypeface
            uiTextPaint.color = theme.ink
            val tw = uiTextPaint.measureText(obj.label)
            val ph = 22f
            val pw = tw + 16f
            rectF2.set(resolved.labelX - pw / 2f, resolved.labelY - ph / 2f, resolved.labelX + pw / 2f, resolved.labelY + ph / 2f)
            fillPaint.color = theme.cardFill
            canvas.drawRoundRect(rectF2, 11f, 11f, fillPaint)
            strokePaint.color = theme.cardBorder
            strokePaint.strokeWidth = 1f
            canvas.drawRoundRect(rectF2, 11f, 11f, strokePaint)
            val ty = rectF2.centerY() - (uiTextPaint.ascent() + uiTextPaint.descent()) * 0.5f
            canvas.drawText(obj.label, rectF2.left + 8f, ty, uiTextPaint)
        }
    }

    private fun drawArrowHead(
        canvas: Canvas,
        tipX: Float,
        tipY: Float,
        angleRad: Float,
        size: Float,
        color: Int,
        kind: String,
    ) {
        if (kind == "dot" || kind == "circle") {
            fillPaint.color = color
            canvas.drawCircle(tipX, tipY, size * 0.35f, fillPaint)
            return
        }
        val spread = 0.45f
        val x1 = tipX - size * cos(angleRad - spread)
        val y1 = tipY - size * sin(angleRad - spread)
        val x2 = tipX - size * cos(angleRad + spread)
        val y2 = tipY - size * sin(angleRad + spread)
        arrowPath.reset()
        arrowPath.moveTo(tipX, tipY)
        arrowPath.lineTo(x1, y1)
        if (kind == "triangle" || kind == "arrow" || kind == "filled") {
            arrowPath.lineTo(x2, y2)
            arrowPath.close()
            fillPaint.color = color
            canvas.drawPath(arrowPath, fillPaint)
        } else {
            arrowPath.moveTo(tipX, tipY)
            arrowPath.lineTo(x2, y2)
            strokePaint.color = color
            strokePaint.strokeWidth = max(1.75f, size * 0.18f)
            canvas.drawPath(arrowPath, strokePaint)
        }
    }

    private fun drawShape(canvas: Canvas, obj: CanvasObject) {
        val w = obj.width.coerceAtLeast(16f)
        val h = obj.height.coerceAtLeast(16f)
        val swatch = resolveCanvasShapeSwatch(obj.style, dark)
        val sw = if (obj.style.strokeWidth > 0f) obj.style.strokeWidth else 1.75f
        val radius = if (obj.style.cornerRadius >= 0f) obj.style.cornerRadius else 12f

        val rotated = abs(obj.rotation) > 0.01f
        if (rotated) {
            canvas.save()
            canvas.rotate(obj.rotation, obj.x + w / 2f, obj.y + h / 2f)
        }

        rectF.set(obj.x, obj.y, obj.x + w, obj.y + h)
        fillPaint.color = swatch.fill
        applyOpacity(fillPaint, obj.style.opacity)
        strokePaint.color = swatch.border
        strokePaint.strokeWidth = sw
        strokePaint.pathEffect = dashEffect(obj.style.dash, sw)
        applyOpacity(strokePaint, obj.style.opacity)

        when (obj.shape.lowercase()) {
            "ellipse", "circle" -> {
                if (Color.alpha(swatch.fill) > 0) canvas.drawOval(rectF, fillPaint)
                if (Color.alpha(swatch.border) > 0) canvas.drawOval(rectF, strokePaint)
            }
            "diamond" -> {
                workPath.reset()
                workPath.moveTo(obj.x + w / 2f, obj.y)
                workPath.lineTo(obj.x + w, obj.y + h / 2f)
                workPath.lineTo(obj.x + w / 2f, obj.y + h)
                workPath.lineTo(obj.x, obj.y + h / 2f)
                workPath.close()
                if (Color.alpha(swatch.fill) > 0) canvas.drawPath(workPath, fillPaint)
                if (Color.alpha(swatch.border) > 0) canvas.drawPath(workPath, strokePaint)
            }
            "triangle" -> {
                workPath.reset()
                workPath.moveTo(obj.x + w / 2f, obj.y)
                workPath.lineTo(obj.x + w, obj.y + h)
                workPath.lineTo(obj.x, obj.y + h)
                workPath.close()
                if (Color.alpha(swatch.fill) > 0) canvas.drawPath(workPath, fillPaint)
                if (Color.alpha(swatch.border) > 0) canvas.drawPath(workPath, strokePaint)
            }
            "rect", "rectangle" -> {
                val r = if (obj.style.cornerRadius >= 0f) obj.style.cornerRadius else 3f
                if (Color.alpha(swatch.fill) > 0) canvas.drawRoundRect(rectF, r, r, fillPaint)
                if (Color.alpha(swatch.border) > 0) canvas.drawRoundRect(rectF, r, r, strokePaint)
            }
            else -> {
                if (Color.alpha(swatch.fill) > 0) canvas.drawRoundRect(rectF, radius, radius, fillPaint)
                if (Color.alpha(swatch.border) > 0) canvas.drawRoundRect(rectF, radius, radius, strokePaint)
            }
        }
        strokePaint.pathEffect = null

        val caption = obj.label.ifBlank { obj.text }
        if (caption.isNotBlank() && cam.zoom >= 0.22f) {
            val pad = 12f
            val availW = (w - pad * 2f).toInt().coerceAtLeast(16)
            val fontSize = if (obj.style.fontSize > 0f) obj.style.fontSize else 14f
            val layout = cachedLayout(
                key = "sh:${obj.id}:$availW:$fontSize:${swatch.text}:$caption",
                text = caption,
                widthPx = availW,
                fontSize = fontSize,
                color = swatch.text,
                fontFamily = obj.style.fontFamily,
                align = Layout.Alignment.ALIGN_CENTER,
                rtl = obj.isRtl(),
                maxLines = 6,
            )
            canvas.save()
            canvas.clipRect(obj.x + 4f, obj.y + 4f, obj.x + w - 4f, obj.y + h - 4f)
            val topY = obj.y + (h - layout.height) * 0.5f
            canvas.translate(obj.x + pad, max(obj.y + 6f, topY))
            layout.draw(canvas)
            canvas.restore()
        }

        if (rotated) canvas.restore()
    }

    private fun drawNote(canvas: Canvas, obj: CanvasObject) {
        val w = obj.width.coerceAtLeast(48f)
        val h = obj.height.coerceAtLeast(40f)
        val swatch = resolveCanvasNoteSwatch(
            noteColor = obj.style.noteColor,
            dark = dark,
            customFill = obj.style.fillColor,
            customStroke = obj.style.strokeColor,
            customText = obj.style.textColor,
        )
        val radius = if (obj.style.cornerRadius >= 0f) obj.style.cornerRadius else 10f

        val rotated = abs(obj.rotation) > 0.01f
        if (rotated) {
            canvas.save()
            canvas.rotate(obj.rotation, obj.x + w / 2f, obj.y + h / 2f)
        }

        // Soft drop shadow
        rectF2.set(obj.x + 1f, obj.y + 3.5f, obj.x + w + 1f, obj.y + h + 3.5f)
        fillPaint.color = theme.noteShadow
        canvas.drawRoundRect(rectF2, radius, radius, fillPaint)

        // Note body
        rectF.set(obj.x, obj.y, obj.x + w, obj.y + h)
        fillPaint.color = swatch.fill
        applyOpacity(fillPaint, obj.style.opacity)
        canvas.drawRoundRect(rectF, radius, radius, fillPaint)

        strokePaint.color = swatch.border
        strokePaint.strokeWidth = 1.2f
        applyOpacity(strokePaint, obj.style.opacity)
        canvas.drawRoundRect(rectF, radius, radius, strokePaint)

        val pad = 14f
        if (cam.zoom < 0.22f) {
            drawLodLines(canvas, obj.x + pad, obj.y + pad, w - pad * 2f, h - pad * 2f, swatch.text)
        } else if (obj.text.isNotBlank()) {
            val availW = (w - pad * 2f).toInt().coerceAtLeast(24)
            val fontSize = if (obj.style.fontSize > 0f) obj.style.fontSize else 14.5f
            val align = resolveTextAlign(obj.style.textAlign)
            val layout = cachedLayout(
                key = "nt:${obj.id}:$availW:$fontSize:${swatch.text}:${obj.style.fontFamily}:${obj.style.textAlign}:${obj.text.hashCode()}",
                text = obj.text,
                widthPx = availW,
                fontSize = fontSize,
                color = swatch.text,
                fontFamily = obj.style.fontFamily,
                align = align,
                rtl = obj.isRtl(),
                maxLines = 24,
                markdown = true,
            )
            canvas.save()
            canvas.clipRect(obj.x + 4f, obj.y + 4f, obj.x + w - 4f, obj.y + h - 4f)
            canvas.translate(obj.x + pad, obj.y + pad)
            layout.draw(canvas)
            canvas.restore()
        }

        if (rotated) canvas.restore()
    }

    private fun drawTextObj(canvas: Canvas, obj: CanvasObject) {
        val w = obj.width.coerceAtLeast(40f)
        val h = obj.height.coerceAtLeast(24f)
        val textColor = parseCanvasColor(obj.style.textColor) ?: theme.ink

        val rotated = abs(obj.rotation) > 0.01f
        if (rotated) {
            canvas.save()
            canvas.rotate(obj.rotation, obj.x + w / 2f, obj.y + h / 2f)
        }

        if (cam.zoom < 0.22f) {
            drawLodLines(canvas, obj.x + 4f, obj.y + 4f, w - 8f, h - 8f, textColor)
        } else if (obj.text.isNotBlank()) {
            val pad = 6f
            val availW = (w - pad * 2f).toInt().coerceAtLeast(24)
            val fontSize = if (obj.style.fontSize > 0f) obj.style.fontSize else 16f
            val layout = cachedLayout(
                key = "tx:${obj.id}:$availW:$fontSize:$textColor:${obj.style.fontFamily}:${obj.style.textAlign}:${obj.text.hashCode()}",
                text = obj.text,
                widthPx = availW,
                fontSize = fontSize,
                color = textColor,
                fontFamily = obj.style.fontFamily,
                align = resolveTextAlign(obj.style.textAlign),
                rtl = obj.isRtl(),
                maxLines = 24,
                markdown = true,
            )
            canvas.save()
            canvas.clipRect(obj.x, obj.y, obj.x + w, obj.y + h + 8f)
            canvas.translate(obj.x + pad, obj.y + pad)
            layout.draw(canvas)
            canvas.restore()
        }

        if (rotated) canvas.restore()
    }

    private fun drawCard(canvas: Canvas, obj: CanvasObject) {
        val w = obj.width.coerceAtLeast(120f)
        val h = obj.height.coerceAtLeast(72f)
        val radius = if (obj.style.cornerRadius >= 0f) obj.style.cornerRadius else 12f
        val info = obj.card
        val accent = resolveCanvasCardAccent(obj.cardKind, info?.fileKind.orEmpty(), dark)

        // Elevated shadow
        rectF2.set(obj.x + 1f, obj.y + 4f, obj.x + w + 1f, obj.y + h + 4f)
        fillPaint.color = theme.cardShadow
        canvas.drawRoundRect(rectF2, radius, radius, fillPaint)

        // Card surface
        rectF.set(obj.x, obj.y, obj.x + w, obj.y + h)
        fillPaint.color = theme.cardFill
        canvas.drawRoundRect(rectF, radius, radius, fillPaint)

        // Full-bleed image-fill parity for media image cards (matches desktop object-fit: cover)
        val fullBleedBmp = if (
            obj.cardKind == "media" &&
            info != null &&
            info.mediaKind == "image" &&
            info.thumbData.isNotEmpty()
        ) {
            resolveThumbnail(obj.id, info.thumbData)
        } else {
            null
        }

        // Card content clipped to rounded card bounds
        canvas.save()
        workPath.reset()
        workPath.addRoundRect(rectF, radius, radius, Path.Direction.CW)
        canvas.clipPath(workPath)

        if (fullBleedBmp != null) {
            drawBitmapCenterCrop(canvas, fullBleedBmp, rectF)
        } else {
            fillPaint.color = accent
            canvas.drawRect(obj.x, obj.y, obj.x + w, obj.y + 4f, fillPaint)

            val pad = 12f
            if (cam.zoom < 0.22f) {
                drawLodLines(canvas, obj.x + pad, obj.y + 16f, w - pad * 2f, h - 24f, theme.muted)
            } else {
                var cursorY = obj.y + 13f

                // Kind chip + optional target pill
                val kindLabel = if (info?.isChart == true) {
                    "CHART"
                } else {
                    cardKindLabel(obj.cardKind, info?.fileKind.orEmpty(), info?.host.orEmpty())
                }
                boldTextPaint.textSize = 10.5f
                val chipTw = boldTextPaint.measureText(kindLabel)
                val chipH = 18f
                val chipW = min(w - pad * 2f, chipTw + 14f)
                rectF3.set(obj.x + pad, cursorY, obj.x + pad + chipW, cursorY + chipH)
                fillPaint.color = withAlpha(accent, if (dark) 44 else 28)
                canvas.drawRoundRect(rectF3, 5f, 5f, fillPaint)
                boldTextPaint.color = accent
                val chipTy = rectF3.centerY() - (boldTextPaint.ascent() + boldTextPaint.descent()) * 0.5f
                canvas.drawText(
                    TextUtils.ellipsize(kindLabel, boldTextPaint, chipW - 10f, TextUtils.TruncateAt.END).toString(),
                    rectF3.left + 7f,
                    chipTy,
                    boldTextPaint,
                )

                val targetPill = info?.targetLabel?.ifBlank {
                    when {
                        info.slideCount > 0 -> "${info.slideCount} slides"
                        info.sheetName.isNotBlank() && info.rangeRef.isNotBlank() -> "${info.sheetName} · ${info.rangeRef}"
                        info.sheetName.isNotBlank() -> info.sheetName
                        info.host.isNotBlank() -> info.host
                        else -> ""
                    }
                }.orEmpty()
                if (targetPill.isNotBlank()) {
                    val pillStart = rectF3.right + 6f
                    val availPill = obj.x + w - pad - pillStart
                    if (availPill > 44f) {
                        uiTextPaint.textSize = 10.5f
                        uiTextPaint.typeface = sansTypeface
                        uiTextPaint.color = theme.muted
                        val pillText = TextUtils.ellipsize(targetPill, uiTextPaint, availPill - 12f, TextUtils.TruncateAt.END).toString()
                        val pillW = min(availPill, uiTextPaint.measureText(pillText) + 12f)
                        rectF3.set(pillStart, cursorY, pillStart + pillW, cursorY + chipH)
                        fillPaint.color = theme.frameHeaderFill
                        canvas.drawRoundRect(rectF3, 5f, 5f, fillPaint)
                        val ptY = rectF3.centerY() - (uiTextPaint.ascent() + uiTextPaint.descent()) * 0.5f
                        canvas.drawText(pillText, rectF3.left + 6f, ptY, uiTextPaint)
                    }
                }
                cursorY += chipH + 8f

                // Rendered live spreadsheet chart inside crisp white plot container
                val chartSvg = info?.chartSvg.orEmpty()
                val chartBmp = if (chartSvg.isNotEmpty()) resolveChartBitmap(obj.id, chartSvg) else null
                val chartPlotH = (obj.y + h - pad) - cursorY
                if (chartBmp != null && chartPlotH >= 24f) {
                    rectF3.set(obj.x + pad, cursorY, obj.x + w - pad, obj.y + h - pad)
                    fillPaint.color = 0xffffffff.toInt()
                    canvas.drawRoundRect(rectF3, 6f, 6f, fillPaint)
                    strokePaint.color = theme.cardBorder
                    strokePaint.strokeWidth = 1f
                    canvas.drawRoundRect(rectF3, 6f, 6f, strokePaint)
                    val inset = min(4f, min(rectF3.width(), rectF3.height()) * 0.08f)
                    rectF3.inset(inset, inset)
                    drawBitmapFitCenter(canvas, chartBmp, rectF3)
                } else {
                    // Bold card title
                    val titleStr = obj.primaryTitle()
                    val availW = (w - pad * 2f).toInt().coerceAtLeast(32)
                    val titleLayout = cachedLayout(
                        key = "ct:${obj.id}:$availW:${titleStr.hashCode()}",
                        text = titleStr,
                        widthPx = availW,
                        fontSize = 14f,
                        color = theme.ink,
                        fontFamily = "sans",
                        align = Layout.Alignment.ALIGN_NORMAL,
                        rtl = obj.isRtl(),
                        maxLines = 2,
                        bold = true,
                    )
                    canvas.save()
                    canvas.translate(obj.x + pad, cursorY)
                    titleLayout.draw(canvas)
                    canvas.restore()
                    cursorY += titleLayout.height + 6f

                    // Optional thumbnail
                    val thumbData = info?.thumbData.orEmpty()
                    val remainingH = (obj.y + h - pad) - cursorY
                    if (thumbData.isNotEmpty() && remainingH >= 36f) {
                        val bmp = resolveThumbnail(obj.id, thumbData)
                        if (bmp != null) {
                            val thumbH = min(remainingH, if (info?.excerpt.isNullOrBlank()) remainingH else remainingH * 0.58f)
                            rectF3.set(obj.x + pad, cursorY, obj.x + w - pad, cursorY + thumbH)
                            fillPaint.color = theme.frameFill
                            canvas.drawRoundRect(rectF3, 6f, 6f, fillPaint)
                            drawBitmapCenterCrop(canvas, bmp, rectF3)
                            cursorY += thumbH + 6f
                        }
                    }

                    // 3-line excerpt / description
                    val excerpt = info?.excerpt?.ifBlank { obj.description }.orEmpty().ifBlank { obj.description }
                    val leftH = (obj.y + h - pad) - cursorY
                    if (excerpt.isNotBlank() && leftH >= 16f) {
                        val excerptLayout = cachedLayout(
                            key = "ce:${obj.id}:$availW:${excerpt.hashCode()}",
                            text = excerpt,
                            widthPx = availW,
                            fontSize = 12f,
                            color = theme.muted,
                            fontFamily = "sans",
                            align = Layout.Alignment.ALIGN_NORMAL,
                            rtl = detectCanvasRtl(excerpt),
                            maxLines = 3,
                        )
                        canvas.save()
                        canvas.clipRect(obj.x + pad, cursorY, obj.x + w - pad, obj.y + h - pad)
                        canvas.translate(obj.x + pad, cursorY)
                        excerptLayout.draw(canvas)
                        canvas.restore()
                    }
                }
            }
        }
        canvas.restore()

        // Crisp card border
        strokePaint.color = theme.cardBorder
        strokePaint.strokeWidth = 1.15f
        canvas.drawRoundRect(rectF, radius, radius, strokePaint)
    }

    private fun drawBitmapCenterCrop(canvas: Canvas, bmp: Bitmap, dst: RectF) {
        val bw = bmp.width.toFloat()
        val bh = bmp.height.toFloat()
        if (bw <= 0f || bh <= 0f || dst.width() <= 0f || dst.height() <= 0f) return
        val scale = max(dst.width() / bw, dst.height() / bh)
        val drawW = bw * scale
        val drawH = bh * scale
        val left = dst.centerX() - drawW / 2f
        val top = dst.centerY() - drawH / 2f
        rectF2.set(left, top, left + drawW, top + drawH)
        canvas.save()
        canvas.clipRect(dst)
        canvas.drawBitmap(bmp, null, rectF2, bitmapPaint)
        canvas.restore()
    }

    private fun drawBitmapFitCenter(canvas: Canvas, bmp: Bitmap, dst: RectF) {
        val bw = bmp.width.toFloat()
        val bh = bmp.height.toFloat()
        if (bw <= 0f || bh <= 0f || dst.width() <= 0f || dst.height() <= 0f) return
        val scale = min(dst.width() / bw, dst.height() / bh)
        val drawW = bw * scale
        val drawH = bh * scale
        val left = dst.centerX() - drawW / 2f
        val top = dst.centerY() - drawH / 2f
        rectF2.set(left, top, left + drawW, top + drawH)
        canvas.save()
        canvas.clipRect(dst)
        canvas.drawBitmap(bmp, null, rectF2, bitmapPaint)
        canvas.restore()
    }

    private fun resolveChartBitmap(objectId: String, rawSvg: String): Bitmap? {
        val key = "chart:$objectId:${rawSvg.length}:${rawSvg.hashCode()}"
        chartCache.get(key)?.let { return it }
        if (key in pendingCharts || key in failedCharts) return null
        pendingCharts.add(key)
        thumbExecutor.execute {
            val decoded = try {
                val normalized = normalizeChartSvgForAndroid(rawSvg)
                if (normalized.isEmpty()) {
                    null
                } else {
                    val svg = SVG.getFromString(normalized)
                    val vb = svg.documentViewBox
                    val srcW = when {
                        vb != null && vb.width() > 0f -> vb.width()
                        svg.documentWidth > 0f -> svg.documentWidth
                        else -> 840f
                    }
                    val srcH = when {
                        vb != null && vb.height() > 0f -> vb.height()
                        svg.documentHeight > 0f -> svg.documentHeight
                        else -> 560f
                    }
                    if (vb == null) {
                        svg.setDocumentViewBox(0f, 0f, srcW, srcH)
                    }
                    val targetW = 1260
                    val targetH = ((targetW.toFloat() * srcH / srcW) + 0.5f).toInt().coerceIn(320, 1800)
                    svg.setDocumentWidth(targetW.toFloat())
                    svg.setDocumentHeight(targetH.toFloat())
                    val bmp = Bitmap.createBitmap(targetW, targetH, Bitmap.Config.ARGB_8888)
                    val bmpCanvas = Canvas(bmp)
                    bmpCanvas.drawColor(Color.WHITE)
                    svg.renderToCanvas(bmpCanvas)
                    bmp
                }
            } catch (_: Throwable) {
                null
            }
            post {
                pendingCharts.remove(key)
                if (decoded != null) {
                    chartCache.put(key, decoded)
                    invalidate()
                } else {
                    failedCharts.add(key)
                }
            }
        }
        return null
    }

    private fun resolveThumbnail(objectId: String, raw: String): Bitmap? {
        val key = "$objectId:${raw.hashCode()}"
        thumbCache.get(key)?.let { return it }
        if (key in pendingThumbs || key in failedThumbs) return null
        pendingThumbs.add(key)
        thumbExecutor.execute {
            val decoded = runCatching {
                val payload = if (raw.startsWith("data:")) raw.substringAfter("base64,", "") else raw
                if (payload.isEmpty() || payload.length > 4 * 1024 * 1024) return@runCatching null
                val bytes = Base64.decode(payload, Base64.DEFAULT)
                val opts = BitmapFactory.Options().apply { inJustDecodeBounds = true }
                BitmapFactory.decodeByteArray(bytes, 0, bytes.size, opts)
                if (opts.outWidth <= 0 || opts.outHeight <= 0) return@runCatching null
                var sample = 1
                while (max(opts.outWidth, opts.outHeight) / sample > 640) sample *= 2
                val decodeOpts = BitmapFactory.Options().apply {
                    inSampleSize = sample
                    inPreferredConfig = Bitmap.Config.RGB_565
                }
                BitmapFactory.decodeByteArray(bytes, 0, bytes.size, decodeOpts)
            }.getOrNull()
            post {
                pendingThumbs.remove(key)
                if (decoded != null) {
                    thumbCache.put(key, decoded)
                    invalidate()
                } else {
                    failedThumbs.add(key)
                }
            }
        }
        return null
    }

    private fun drawStroke(canvas: Canvas, obj: CanvasObject) {
        val path = strokePathCache[obj.id] ?: return
        strokePaint.color = parseCanvasColor(obj.style.strokeColor) ?: theme.ink
        strokePaint.strokeWidth = max(1.5f, if (obj.style.strokeWidth > 0f) obj.style.strokeWidth else 2.5f)
        strokePaint.pathEffect = null
        applyOpacity(strokePaint, obj.style.opacity)
        canvas.drawPath(path, strokePaint)
    }

    private fun drawSelectionRing(canvas: Canvas, obj: CanvasObject) {
        val b = boundsCache[obj.id] ?: obj.effectiveBounds(board.byId)
        val pad = 4f / cam.zoom.coerceIn(0.35f, 2f)
        rectF.set(b.x - pad, b.y - pad, b.x + b.width + pad, b.y + b.height + pad)
        val radius = 12f
        fillPaint.color = theme.selectionFill
        canvas.drawRoundRect(rectF, radius, radius, fillPaint)
        strokePaint.color = theme.accentSolid
        strokePaint.strokeWidth = max(1.5f, 2.2f / cam.zoom.coerceIn(0.35f, 2.5f))
        strokePaint.pathEffect = null
        canvas.drawRoundRect(rectF, radius, radius, strokePaint)
    }

    private fun drawLodLines(canvas: Canvas, x: Float, y: Float, w: Float, h: Float, tint: Int) {
        if (w <= 8f || h <= 8f) return
        fillPaint.color = withAlpha(tint, 70)
        val barH = 5f
        val gap = 9f
        var cy = y
        var row = 0
        while (cy + barH <= y + h && row < 4) {
            val frac = when (row) {
                0 -> 0.72f
                1 -> 0.92f
                2 -> 0.84f
                else -> 0.54f
            }
            rectF3.set(x, cy, x + w * frac, cy + barH)
            canvas.drawRoundRect(rectF3, 2.5f, 2.5f, fillPaint)
            cy += barH + gap
            row++
        }
    }

    private fun cachedLayout(
        key: String,
        text: String,
        widthPx: Int,
        fontSize: Float,
        color: Int,
        fontFamily: String,
        align: Layout.Alignment,
        rtl: Boolean,
        maxLines: Int,
        bold: Boolean = false,
        markdown: Boolean = false,
    ): StaticLayout {
        layoutCache.get(key)?.let { return it }
        val tp = TextPaint(Paint.ANTI_ALIAS_FLAG).apply {
            textSize = fontSize
            this.color = color
            typeface = when {
                bold -> Typeface.create("sans-serif-medium", Typeface.BOLD)
                fontFamily == "mono" -> monoTypeface
                fontFamily == "serif" -> serifTypeface
                else -> sansTypeface
            }
        }
        val content: CharSequence = if (markdown) formatCanvasMarkdown(text) else text
        val dir = if (rtl) TextDirectionHeuristics.RTL else TextDirectionHeuristics.FIRSTSTRONG_LTR
        val built = StaticLayout.Builder.obtain(content, 0, content.length, tp, widthPx)
            .setAlignment(align)
            .setTextDirection(dir)
            .setLineSpacing(0f, 1.24f)
            .setMaxLines(maxLines)
            .setEllipsize(TextUtils.TruncateAt.END)
            .build()
        layoutCache.put(key, built)
        return built
    }

    private fun formatCanvasMarkdown(source: String): CharSequence {
        val parsed = chatMarkdown(source)
        if (parsed.ranges.isEmpty()) return parsed.text
        return SpannableString(parsed.text).apply {
            for (r in parsed.ranges) {
                val start = r.start.coerceIn(0, length)
                val end = r.end.coerceIn(start, length)
                if (start >= end) continue
                val span: Any = when (r.style) {
                    ChatStyle.BOLD, ChatStyle.HEADING -> StyleSpan(Typeface.BOLD)
                    ChatStyle.ITALIC -> StyleSpan(Typeface.ITALIC)
                    ChatStyle.STRIKE -> StrikethroughSpan()
                    ChatStyle.CODE -> TypefaceSpan("monospace")
                    ChatStyle.QUOTE -> StyleSpan(Typeface.ITALIC)
                }
                setSpan(span, start, end, Spanned.SPAN_EXCLUSIVE_EXCLUSIVE)
            }
        }
    }

    private fun resolveTextAlign(align: String): Layout.Alignment = when (align.lowercase()) {
        "center" -> Layout.Alignment.ALIGN_CENTER
        "right", "end" -> Layout.Alignment.ALIGN_OPPOSITE
        else -> Layout.Alignment.ALIGN_NORMAL
    }

    private fun dashEffect(dash: String, strokeWidth: Float): DashPathEffect? {
        val mode = when (dash.lowercase()) {
            "dashed" -> 1
            "dotted" -> 2
            else -> return null
        }
        val bucket = (strokeWidth * 2f).toInt().coerceIn(1, 40)
        val key = (mode.toLong() shl 32) or bucket.toLong()
        return dashCache.getOrPut(key) {
            if (mode == 1) DashPathEffect(floatArrayOf(max(8f, strokeWidth * 3.5f), max(5f, strokeWidth * 2.2f)), 0f)
            else DashPathEffect(floatArrayOf(max(2f, strokeWidth), max(5f, strokeWidth * 2.5f)), 0f)
        }
    }

    private fun applyOpacity(paint: Paint, opacity: Float) {
        if (opacity < 0.999f) {
            paint.alpha = (paint.alpha * opacity.coerceIn(0f, 1f)).toInt()
        }
    }

    private fun withAlpha(color: Int, alpha: Int): Int =
        (alpha.coerceIn(0, 255) shl 24) or (color and 0x00ffffff)

    private fun cardKindLabel(cardKind: String, fileKind: String, host: String): String =
        when (cardKind.ifBlank { fileKind }.lowercase()) {
            "document", "note" -> "DOCUMENT"
            "presentation", "slides" -> "SLIDES"
            "spreadsheet", "sheet" -> "SHEET"
            "browser" -> "BROWSER"
            "canvas" -> "CANVAS"
            "url", "link" -> if (host.isNotBlank()) "LINK" else "URL"
            "media", "image" -> "MEDIA"
            else -> "CARD"
        }

    override fun onDetachedFromWindow() {
        cameraAnimator?.cancel()
        scroller.forceFinished(true)
        thumbCache.evictAll()
        chartCache.evictAll()
        layoutCache.evictAll()
        thumbExecutor.shutdownNow()
        super.onDetachedFromWindow()
    }
}
