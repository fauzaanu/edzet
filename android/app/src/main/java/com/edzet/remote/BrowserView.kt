package com.edzet.remote

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.Canvas
import android.graphics.Paint
import android.graphics.RectF
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.util.Base64
import android.view.GestureDetector
import android.view.Gravity
import android.view.MotionEvent
import android.view.ScaleGestureDetector
import android.view.View
import android.widget.LinearLayout
import java.util.concurrent.Executors
import java.util.concurrent.Future
import org.json.JSONObject

internal fun browserView(context: Context, remote: Remote, project: Project, doc: Document): View =
    BrowserPanel(context, remote.relay, { remote.busy }) { command, done ->
        remote.send("browser", project, doc,
            fields = mapOf("kind" to command.kind, "value" to command.value), done = done)
    }

private val decoder = Executors.newSingleThreadExecutor()

private fun decodeFrame(encoded: String, width: Int, height: Int): Bitmap? {
    if (encoded.length !in 1..MAX_MESSAGE) return null
    val bytes = Base64.decode(encoded, Base64.DEFAULT)
    val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
    BitmapFactory.decodeByteArray(bytes, 0, bytes.size, bounds)
    if (bounds.outMimeType !in listOf("image/png", "image/jpeg") ||
        bounds.outWidth != width || bounds.outHeight != height ||
        bounds.outWidth.toLong() * bounds.outHeight > 32L * 1024 * 1024) return null
    // Large, mostly blank desktop frames can compress below the wire limit.
    bounds.inJustDecodeBounds = false
    bounds.inSampleSize = 1
    while (maxOf(bounds.outWidth, bounds.outHeight) / bounds.inSampleSize > 4096 ||
        bounds.outWidth * bounds.outHeight / bounds.inSampleSize / bounds.inSampleSize > 4 * 1024 * 1024) {
        bounds.inSampleSize *= 2
    }
    return BitmapFactory.decodeByteArray(bytes, 0, bytes.size, bounds)
}

internal class BrowserPanel(
    context: Context,
    private val relay: Boolean,
    private val busy: () -> Boolean,
    private val send: (BrowserCommand, (JSONObject) -> Unit) -> Unit,
) : LinearLayout(context) {
    private val ui = StudioUi(context)
    private val main = Handler(Looper.getMainLooper())
    private val input = BrowserInput()
    private val page = BrowserPage(context, ::act)
    private val status = ui.text("", lines = 1).apply {
        textSize = 13f
        accessibilityLiveRegion = ACCESSIBILITY_LIVE_REGION_POLITE
    }
    private val message = ui.text("", TypeScale.BodySmall, ui.p.muted).apply {
        gravity = Gravity.CENTER
        textAlignment = TEXT_ALIGNMENT_GRAVITY
        setPadding(ui.dp(20), 0, ui.dp(20), 0)
    }
    private val retry = ui.button("Try again", R.drawable.browser_reload, ButtonKind.Secondary) { start() }
    private val notice = ui.column().apply {
        gravity = Gravity.CENTER
        addView(message, FULL, WRAP)
        addView(retry, LayoutParams(WRAP, WRAP).apply { topMargin = ui.dp(12) })
    }
    private val controls = ui.row()
    private var receivedFrame = false
    private var active = false
    private var generation = 0
    private var decoding: Future<*>? = null
    private var flight: BrowserCommand? = null
    private var lastScroll = 0L
    private val pump = Runnable { request() }

    init {
        orientation = VERTICAL
        setBackgroundColor(ui.p.paper)
        with(ui) {
            controls.inset(4)
            fun control(name: String, kind: String, iconId: Int) {
                controls.addView(icon(iconId, p.ink, 48, pad = 17).apply {
                    if (kind == "forward") scaleX = -1f
                    contentDescription = name
                    foreground = feedback()
                    setOnClickListener { act(BrowserCommand(kind)) }
                })
            }
            control("Back", "back", R.drawable.ic_back)
            control("Forward", "forward", R.drawable.ic_back)
            control("Reload", "reload", R.drawable.browser_reload)
            // Frames carry no origin or history. Never imply HTTPS or expose an address.
            controls.fill(row().apply {
                background = surface(p.container, 8, p.line)
                minimumHeight = dp(28)
                inset(8)
                addView(icon(R.drawable.tree_globe, p.muted, 13))
                status.setPaddingRelative(dp(5), 0, 0, 0)
                fill(status)
            })
            addView(controls, FULL, WRAP)
            addView(View(ctx).apply { setBackgroundColor(p.line) }, FULL, dp(1))
            fill(page)
            fill(notice)
        }
        loading()
    }

    override fun onVisibilityAggregated(isVisible: Boolean) {
        super.onVisibilityAggregated(isVisible)
        if (isVisible && !active) start() else if (!isVisible && active) stop()
    }

    override fun onDetachedFromWindow() {
        stop()
        super.onDetachedFromWindow()
    }

    private fun stop() {
        active = false
        generation++
        main.removeCallbacks(pump)
        decoding?.cancel(true)
        decoding = null
        input.take()
        flight = null
        page.clear()
    }

    private fun navigation(enabled: Boolean) {
        for (i in 0 until controls.childCount) {
            val button = controls.getChildAt(i)
            if (!button.isClickable) continue
            button.isEnabled = enabled
            button.alpha = if (enabled) 1f else .4f
        }
    }

    private fun loading() {
        message.text = "Opening desktop browser…"
        retry.visibility = GONE
        navigation(false)
        status.text = "Opening…"
        page.visibility = GONE
        notice.visibility = VISIBLE
    }

    private fun start() {
        stop()
        active = true
        loading()
        act(BrowserCommand("open"))
    }

    private fun error(code: String) {
        input.take()
        flight = null
        page.clear()
        loading()
        status.text = "Unavailable"
        message.text = when (code) {
            "no_page" -> "Open a page in this browser on your desktop."
            "stale" -> "The desktop page changed. Reconnect to continue."
            "blocked" -> "The desktop blocked this browser action."
            "invalid" -> "Update Edzet on your desktop to use the live browser."
            "too_large" -> "Make the desktop browser window smaller and try again."
            "denied" -> if (receivedFrame) "The desktop no longer allows access to this browser."
                else "Desktop access denied. Check that this browser is shared. If you use an older version of Edzet, update it on your desktop."
            else -> "The desktop browser is unavailable."
        }
        retry.visibility = VISIBLE
    }

    private fun act(command: BrowserCommand) {
        if (!active || (command.kind != "open" && page.visibility != VISIBLE)) return
        if (flight?.kind in listOf("tap", "back", "forward", "reload")) return
        if (flight?.kind == "scroll" && command.kind == "tap") return
        input.offer(command)
        if (command.kind != "open") status.text = "Updating…"
        if (input.pending != null && input.pending?.kind != "scroll") navigation(false)
        main.removeCallbacks(pump)
        request()
    }

    private fun schedule(delay: Long) {
        main.removeCallbacks(pump)
        if (active && flight == null) main.postDelayed(pump, delay)
    }

    private fun request() {
        if (!active || flight != null) return
        // Yield to foreground work without filling Remote's idle queue with polls.
        if (busy()) return schedule(if (input.pending == null) 100 else 16)
        val command = input.pending ?: BrowserCommand("frame")
        val now = SystemClock.uptimeMillis()
        if (command.kind == "scroll") {
            val remaining = lastScroll + (if (relay) 100 else 48) - now
            if (remaining > 0) return schedule(remaining)
        }
        input.take()
        flight = command
        if (command.kind == "scroll") lastScroll = now
        val token = generation
        send(command) { reply ->
            if (generation != token) return@send
            val width = reply.optInt("width")
            val height = reply.optInt("height")
            if (!reply.optBoolean("ok") || reply.optString("format") != "browser" ||
                width !in 1..32768 || height !in 1..32768) {
                error(reply.optString("error"))
                return@send
            }
            val encoded = reply.optString("image")
            decoding = decoder.submit {
                val bitmap = try { decodeFrame(encoded, width, height) } catch (_: IllegalArgumentException) { null }
                main.post {
                    if (generation != token) return@post
                    flight = null
                    if (bitmap == null) return@post error("unavailable")
                    receivedFrame = true
                    page.show(bitmap, height)
                    notice.visibility = GONE
                    navigation(input.pending == null || input.pending?.kind == "scroll")
                    page.visibility = VISIBLE
                    status.text = if (input.pending != null) "Updating…" else if (relay) "Live · Relay" else "Live"
                    // Budget idle traffic by encoded size, with slower polling on relay.
                    val interval = if (relay) maxOf(2500L, encoded.length / 100L)
                        else maxOf(800L, encoded.length / 500L)
                    schedule(if (input.pending != null) 0 else interval)
                }
            }
        }
    }
}

private class BrowserPage(context: Context, val action: (BrowserCommand) -> Unit) : View(context) {
    private val viewport = BrowserViewport()
    private var bitmap: Bitmap? = null
    private var cssHeight = 0
    private val paint = Paint(Paint.FILTER_BITMAP_FLAG)
    private val rect = RectF()
    private var multiTouch = false
    private val pinch = ScaleGestureDetector(context, object : ScaleGestureDetector.SimpleOnScaleGestureListener() {
        override fun onScale(detector: ScaleGestureDetector): Boolean {
            viewport.scale(detector.scaleFactor, detector.focusX, detector.focusY)
            invalidate()
            return true
        }
    }).apply { isQuickScaleEnabled = false }
    private val gestures = GestureDetector(context, object : GestureDetector.SimpleOnGestureListener() {
        override fun onDown(e: MotionEvent) = true
        override fun onSingleTapUp(e: MotionEvent): Boolean {
            if (!multiTouch) viewport.tap(e.x, e.y)?.let { action(BrowserCommand("tap", it)) }
            return true
        }
        override fun onScroll(e1: MotionEvent?, e2: MotionEvent, distanceX: Float, distanceY: Float): Boolean {
            if (multiTouch) return true
            val delta = viewport.drag(distanceX, distanceY, cssHeight).coerceIn(-4096, 4096)
            if (delta != 0) action(BrowserCommand("scroll", delta.toString()))
            invalidate()
            return true
        }
    }).apply { setIsLongpressEnabled(false) }

    override fun onTouchEvent(event: MotionEvent): Boolean {
        if (event.actionMasked == MotionEvent.ACTION_DOWN) {
            multiTouch = false
            parent?.requestDisallowInterceptTouchEvent(true)
        }
        if (event.pointerCount > 1) multiTouch = true
        pinch.onTouchEvent(event)
        gestures.onTouchEvent(event)
        if (event.actionMasked == MotionEvent.ACTION_UP || event.actionMasked == MotionEvent.ACTION_CANCEL)
            parent?.requestDisallowInterceptTouchEvent(false)
        return true
    }

    fun clear() {
        bitmap = null
        invalidate()
    }

    fun show(frame: Bitmap, heightCss: Int) {
        if (bitmap?.width != frame.width || bitmap?.height != frame.height)
            viewport.fit(width, height, frame.width, frame.height)
        bitmap = frame
        cssHeight = heightCss
        invalidate()
    }

    override fun onSizeChanged(w: Int, h: Int, oldw: Int, oldh: Int) {
        bitmap?.let { viewport.fit(w, h, it.width, it.height) }
    }

    override fun onDraw(canvas: Canvas) {
        val frame = bitmap ?: return
        with(viewport) { rect.set(left, top, left + pageWidth, top + pageHeight) }
        canvas.drawBitmap(frame, null, rect, paint)
    }
}
