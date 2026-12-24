package com.edzet.remote

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Paint
import android.graphics.RectF
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.util.Base64
import android.view.GestureDetector
import android.view.Gravity
import android.view.HapticFeedbackConstants
import android.view.MotionEvent
import android.view.ScaleGestureDetector
import android.view.View
import android.widget.FrameLayout
import android.widget.ScrollView
import android.widget.OverScroller
import java.util.concurrent.Executors
import java.util.concurrent.Future
import org.json.JSONObject

internal fun browserView(
    context: Context,
    remote: Remote,
    currentLink: () -> Remote? = { remote },
    openOnShow: Boolean = true,
    project: Project,
    doc: Document,
    onExit: (() -> Unit)? = null,
    onTrail: (() -> Unit)? = null,
    onChat: (() -> Unit)? = null,
    onToggleSystemBars: ((Boolean) -> Unit)? = null,
    onProjectChanged: (() -> Unit)? = null,
): BrowserPanel {
    val v2 = remote.supports("browser_v2")
    return BrowserPanel(
        context = context,
        relay = remote.relay,
        openOnShow = openOnShow,
        browserV2 = v2,
        fullscreen = onExit != null,
        busy = { currentLink()?.busy != false },
        onExit = onExit,
        onTrail = onTrail,
        onChat = onChat,
        onToggleSystemBars = onToggleSystemBars,
        onProjectChanged = onProjectChanged,
    ) { command, frameParams, done ->
        val remote = currentLink() ?: return@BrowserPanel
        val fields = mutableMapOf<String, Any>("kind" to command.kind)
        if (!v2) {
            fields["value"] = command.value
            remote.sendRich("browser", project, doc, fields = fields) { reply -> done(reply) }
            return@BrowserPanel
        }
        when (command.kind) {
            "tap" -> fields["value"] = command.value
            "scroll" -> {
                val parts = command.value.split(',')
                if (parts.size == 4) {
                    fields["x"] = parts[0].toDouble()
                    fields["y"] = parts[1].toDouble()
                    fields["dx"] = parts[2].toDouble()
                    fields["dy"] = parts[3].toDouble()
                } else {
                    fields["value"] = command.value
                }
            }
            "viewport", "input" -> {
                for ((k, v) in command.extra) fields[k] = v
            }
            else -> {
                if (command.value.isNotEmpty()) fields["value"] = command.value
            }
        }
        fields["format"] = "webp"
        if (frameParams.maxWidth > 0) fields["maxWidth"] = frameParams.maxWidth
        if (frameParams.maxHeight > 0) fields["maxHeight"] = frameParams.maxHeight
        if (frameParams.quality > 0) fields["quality"] = frameParams.quality
        if (command.kind == "frame" && frameParams.lastHash.isNotEmpty()) {
            fields["lastHash"] = frameParams.lastHash
        }
        remote.sendRich("browser", project, doc, fields = fields) { reply -> done(reply) }
    }.also { it.documentTitle = doc.displayTitle }
}

internal data class BrowserFrameParams(
    val maxWidth: Int = 0,
    val maxHeight: Int = 0,
    val quality: Int = 78,
    val lastHash: String = "",
)

private val decoder = Executors.newSingleThreadExecutor()

// Triple-buffered mutable RGB_565 bitmap pool. Tracks the currently displayed
// UI bitmap so background decoding never reuses a bitmap being drawn on the UI thread.
private class FrameBitmapPool {
    private val slots = arrayOfNulls<Bitmap>(3)
    private var nextSlot = 0
    @Volatile private var displayed: Bitmap? = null

    fun setDisplayed(bitmap: Bitmap?) {
        displayed = bitmap
    }

    fun decode(bytes: ByteArray, expectedWidth: Int, expectedHeight: Int): Bitmap? {
        if (bytes.isEmpty() || bytes.size > MAX_MESSAGE) return null
        val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        BitmapFactory.decodeByteArray(bytes, 0, bytes.size, bounds)
        if (bounds.outMimeType !in listOf("image/webp", "image/jpeg", "image/png") ||
            bounds.outWidth != expectedWidth || bounds.outHeight != expectedHeight ||
            bounds.outWidth.toLong() * bounds.outHeight > 32L * 1024 * 1024) return null

        var sample = 1
        while (maxOf(bounds.outWidth, bounds.outHeight) / sample > 4096 ||
            bounds.outWidth * bounds.outHeight / sample / sample > 4 * 1024 * 1024) {
            sample *= 2
        }
        val outW = bounds.outWidth / sample
        val outH = bounds.outHeight / sample

        val pinned = displayed
        var slotIndex = nextSlot
        for (attempt in slots.indices) {
            val candidate = (nextSlot + attempt) % slots.size
            if (slots[candidate] !== pinned) {
                slotIndex = candidate
                break
            }
        }
        nextSlot = (slotIndex + 1) % slots.size
        val reusable = slots[slotIndex]?.takeIf {
            it !== pinned && !it.isRecycled && it.isMutable && it.config == Bitmap.Config.RGB_565 &&
                it.width == outW && it.height == outH
        }

        val opts = BitmapFactory.Options().apply {
            inSampleSize = sample
            inPreferredConfig = Bitmap.Config.RGB_565
            inMutable = true
            if (reusable != null) inBitmap = reusable
        }
        val decoded = try {
            BitmapFactory.decodeByteArray(bytes, 0, bytes.size, opts)
        } catch (_: IllegalArgumentException) {
            // Fallback without inBitmap if platform decoder refuses reuse for this encoding.
            opts.inBitmap = null
            runCatching { BitmapFactory.decodeByteArray(bytes, 0, bytes.size, opts) }.getOrNull()
        }
        if (decoded != null) {
            slots[slotIndex] = decoded
        }
        return decoded
    }

    fun clear() {
        displayed = null
        slots.fill(null)
    }
}

internal class BrowserPanel(
    context: Context,
    private val relay: Boolean,
    private val browserV2: Boolean,
    private val fullscreen: Boolean,
    private val busy: () -> Boolean,
    private val onExit: (() -> Unit)?,
    private val onTrail: (() -> Unit)?,
    private val onChat: (() -> Unit)?,
    private val onToggleSystemBars: ((Boolean) -> Unit)?,
    private val onProjectChanged: (() -> Unit)? = null,
    private var openOnShow: Boolean = true,
    private val sendRich: (BrowserCommand, BrowserFrameParams, (Reply) -> Unit) -> Unit,
) : FrameLayout(context) {

    // Legacy-compatible constructor for existing instrumented tests.
    constructor(
        context: Context,
        relay: Boolean,
        busy: () -> Boolean,
        send: (BrowserCommand, (JSONObject) -> Unit) -> Unit,
    ) : this(
        context = context,
        relay = relay,
        browserV2 = false,
        fullscreen = false,
        busy = busy,
        onExit = null,
        onTrail = null,
        onChat = null,
        onToggleSystemBars = null,
        onProjectChanged = null,
        sendRich = { cmd, _, done -> send(cmd) { json -> done(Reply(json, null)) } },
    )

    private val ui = StudioUi(context)
    private val main = Handler(Looper.getMainLooper())
    private val input = BrowserInput()
    private val bitmapPool = FrameBitmapPool()
    private val page = BrowserPage(context, browserV2, ::act, ::onUserCanvasInteraction)
    private val status = ui.text("", lines = 1).apply {
        textSize = 13f
        accessibilityLiveRegion = ACCESSIBILITY_LIVE_REGION_POLITE
    }
    var documentTitle = ""
    private val legacyControls = ui.row()
    private val navButtons = mutableListOf<View>()
    private val history = BrowserHistory()
    private var online = true
    private var pillExpanded = false
    private var mobileFit = false
    private var systemBarsVisible = false
    private var inputVisible = false
    private var navigationEnabled = false
    private var liveStatus = BrowserLiveStatus.Paused
    private val chrome = if (fullscreen) BrowserChromeView(context, ::onAction, ::act) else null
    private val overlayCard = BrowserOverlayCard(context, "opening",
        onRetry = { if (online) start(openDesktop = true) },
        onTrail = onTrail)
    private val notice = ScrollView(context).apply {
        setBackgroundColor(ui.p.frame)
        addView(ui.column().apply {
            gravity = Gravity.CENTER
            setPadding(ui.dp(20), ui.dp(12), ui.dp(20), ui.dp(12))
            addView(overlayCard, FULL, WRAP)
        }, FULL, WRAP)
        // Leave the card scrollable on short landscape screens.
        isFillViewport = true
    }

    private var receivedFrame = false
    private var active = false
    private var generation = 0
    private var decoding: Future<*>? = null
    private var flight: BrowserCommand? = null
    private var lastScroll = 0L
    private var lastHash = ""
    private var staleRetries = 0
    private var burstStep = -1
    private val lanBurst = longArrayOf(100L, 180L, 300L, 500L)
    private val relayBurst = longArrayOf(200L, 400L, 700L)
    private val pump = Runnable { request() }
    private val autoCollapse = Runnable { setPillExpanded(false) }

    init {
        setBackgroundColor(if (fullscreen) Color.BLACK else ui.p.paper)
        if (fullscreen) {
            addView(page, FULL, FULL)
            addView(notice, FULL, FULL)
            addView(requireNotNull(chrome), FULL, FULL)
            applyInsets(0, 0, 0, 0, 0)
        } else {
            buildDockedLayout()
        }
        loading()
    }

    private fun buildDockedLayout() = with(ui) {
        val container = column()
        legacyControls.inset(4)
        fun control(name: String, kind: String, iconId: Int) {
            val btn = icon(iconId, p.ink, 48, pad = 17).apply {
                if (kind == "forward") scaleX = -1f
                contentDescription = name
                foreground = feedback()
                setOnClickListener { act(BrowserCommand(kind)) }
            }
            navButtons.add(btn)
            legacyControls.addView(btn)
        }
        control("Back", "back", R.drawable.ic_back)
        control("Forward", "forward", R.drawable.ic_back)
        control("Reload", "reload", R.drawable.browser_reload)
        legacyControls.fill(row().apply {
            background = surface(p.container, 8, p.line)
            minimumHeight = dp(28)
            inset(8)
            addView(icon(R.drawable.tree_globe, p.muted, 13))
            status.setPaddingRelative(dp(5), 0, 0, 0)
            fill(status)
        })
        container.addView(legacyControls, FULL, WRAP)
        container.addView(View(ctx).apply { setBackgroundColor(p.line) }, FULL, dp(1))
        container.fill(page)
        container.fill(notice)
        addView(container, FULL, FULL)
    }

    private fun onAction(action: BrowserChromeAction) {
        when (action) {
            BrowserChromeAction.Expand -> setPillExpanded(true)
            BrowserChromeAction.Collapse -> setPillExpanded(false)
            BrowserChromeAction.Files -> onExit?.invoke()
            BrowserChromeAction.Trail -> onTrail?.invoke()
            BrowserChromeAction.Chat -> onChat?.invoke()
            BrowserChromeAction.Back -> act(BrowserCommand("back"))
            BrowserChromeAction.Forward -> act(BrowserCommand("forward"))
            BrowserChromeAction.Reload -> act(BrowserCommand("reload"))
            BrowserChromeAction.MobileFit -> toggleMobileFit()
            BrowserChromeAction.Keyboard -> {
                inputVisible = !inputVisible
                renderChrome()
            }
            BrowserChromeAction.CloseKeyboard -> hideInputBar()
            BrowserChromeAction.SystemBars -> {
                systemBarsVisible = !systemBarsVisible
                renderChrome()
                onToggleSystemBars?.invoke(systemBarsVisible)
            }
        }
        scheduleAutoCollapse()
    }

    private fun renderChrome() {
        val layer = chrome ?: return
        val state = BrowserChromeState(
            status = liveStatus, expanded = pillExpanded, title = documentTitle,
            canBack = history.canBack, canForward = history.canForward,
            mobileFit = mobileFit, keyboardOpen = inputVisible, systemBarsVisible = systemBarsVisible,
            navigationEnabled = navigationEnabled, browserV2 = browserV2,
        )
        layer.render(state)
    }

    val isSystemBarsVisible: Boolean get() = systemBarsVisible

    fun consumeBack(): Boolean {
        if (inputVisible) {
            hideInputBar()
            return true
        }
        if (pillExpanded) {
            setPillExpanded(false)
            return true
        }
        return false
    }

    private fun hideInputBar() {
        if (!inputVisible) return
        inputVisible = false
        renderChrome()
    }

    private fun toggleMobileFit() {
        mobileFit = !mobileFit
        renderChrome()
        if (mobileFit) {
            val dm = resources.displayMetrics
            val w = (if (width > 0) width else dm.widthPixels) / dm.density
            val h = (if (height > 0) height else dm.heightPixels) / dm.density
            act(BrowserCommand(
                kind = "viewport",
                extra = mapOf(
                    "width" to w.toInt().coerceIn(280, 1200),
                    "height" to h.toInt().coerceIn(320, 1600),
                    "dpr" to dm.density.toDouble().coerceIn(1.0, 3.0),
                    "mobile" to true,
                ),
            ))
        } else {
            act(BrowserCommand("viewport", extra = mapOf("reset" to true)))
        }
    }

    private fun setPillExpanded(expanded: Boolean) {
        if (!fullscreen) return
        pillExpanded = expanded
        main.removeCallbacks(autoCollapse)
        renderChrome()
        if (expanded) scheduleAutoCollapse()
    }

    private fun scheduleAutoCollapse() {
        main.removeCallbacks(autoCollapse)
        if (pillExpanded) main.postDelayed(autoCollapse, 2500L)
    }

    private fun onUserCanvasInteraction() {
        if (pillExpanded) setPillExpanded(false)
    }

    fun applyInsets(left: Int, top: Int, right: Int, bottom: Int, imeBottom: Int) {
        chrome?.applyInsets(left, top, right, bottom, imeBottom)
        notice.setPadding(left, top + ui.dp(60), right, maxOf(bottom, imeBottom))
    }

    private fun updateStatus(state: BrowserLiveStatus) {
        liveStatus = state
        status.text = state.name
        status.setTextColor(ui.p.muted)
        renderChrome()
    }

    fun connected(value: Boolean) {
        online = value
        if (!value) {
            mobileFit = false
            openOnShow = false
            stop(clearCanvas = true)
            receivedFrame = false
            loading("offline")
        } else if (isShown) start()
    }

    override fun onVisibilityAggregated(isVisible: Boolean) {
        super.onVisibilityAggregated(isVisible)
        if (isVisible && online && !active) {
            if (receivedFrame) resumeStreaming() else start()
        } else if (!isVisible && active) {
            if (mobileFit && browserV2 && online) {
                mobileFit = false
                sendRich(BrowserCommand("viewport", extra = mapOf("reset" to true)), BrowserFrameParams()) {}
                renderChrome()
            }
            pauseStreaming()
        }
    }

    override fun onDetachedFromWindow() {
        if (mobileFit && browserV2) {
            mobileFit = false
            sendRich(BrowserCommand("viewport", extra = mapOf("reset" to true)), BrowserFrameParams()) {}
        }
        stop(clearCanvas = true)
        hideInputBar()
        super.onDetachedFromWindow()
    }

    private fun pauseStreaming() {
        // Keep last valid bitmap visible across transient pauses!
        active = false
        generation++
        main.removeCallbacks(pump)
        main.removeCallbacks(autoCollapse)
        decoding?.cancel(true)
        decoding = null
        input.take()
        flight = null
        navigation(false)
        updateStatus(BrowserLiveStatus.Paused)
    }

    private fun resumeStreaming() {
        active = true
        generation++
        flight = null
        burstStep = -1
        updateStatus(BrowserLiveStatus.Updating)
        schedule(0L)
    }

    private fun stop(clearCanvas: Boolean) {
        pauseStreaming()
        if (clearCanvas) {
            bitmapPool.setDisplayed(null)
            page.clear()
            bitmapPool.clear()
            lastHash = ""
        }
    }

    private fun navigation(enabled: Boolean) {
        navigationEnabled = enabled
        for (button in navButtons) {
            button.isEnabled = enabled && history.permits(button.contentDescription.toString())
            button.alpha = if (button.isEnabled) 1f else .4f
        }
    }

    private fun loading(code: String = "opening") {
        hideInputBar()
        navigation(false)
        updateStatus(if (code == "opening") BrowserLiveStatus.Updating else BrowserLiveStatus.Paused)
        page.visibility = GONE
        overlayCard.render(code)
        notice.visibility = VISIBLE
    }

    private fun start(openDesktop: Boolean = openOnShow) {
        stop(clearCanvas = true)
        active = true
        receivedFrame = false
        staleRetries = 0
        loading()
        // A fresh tap may ask the desktop to open the document. Reattachment
        // and transport recovery can only read its currently visible frame.
        openOnShow = false
        if (openDesktop) act(BrowserCommand("open")) else request()
    }

    private fun error(code: String) {
        if (code == "project_changed") {
            stop(clearCanvas = true)
            onProjectChanged?.invoke()
            return
        }
        if (code == "stale" && receivedFrame && staleRetries < 2) {
            // Do NOT wipe canvas on transient epoch change — refresh cleanly!
            staleRetries++
            flight = null
            lastHash = ""
            input.take()
            schedule(150)
            return
        }
        input.take()
        flight = null
        page.clear()
        lastHash = ""
        receivedFrame = false
        loading(code)
    }

    private fun act(command: BrowserCommand) {
        val blocked = !active || !online || (command.kind != "open" && page.visibility != VISIBLE) ||
            (flight?.kind in listOf("tap", "back", "forward", "reload", "viewport", "input"))
        if (blocked || !input.offer(command)) {
            if (command.kind != "scroll") android.widget.Toast.makeText(context,
                "Browser busy · Try again", android.widget.Toast.LENGTH_SHORT).show()
            return
        }
        if (command.kind != "open") {
            updateStatus(BrowserLiveStatus.Updating)
            burstStep = 0
        }
        if (input.pending != null && input.pending?.kind != "scroll") {
            navigation(false)
            renderChrome()
        }
        main.removeCallbacks(pump)
        request()
    }

    private fun schedule(delay: Long) {
        main.removeCallbacks(pump)
        if (active && flight == null) main.postDelayed(pump, delay)
    }

    private fun currentFrameParams(command: BrowserCommand): BrowserFrameParams {
        val dm = resources.displayMetrics
        val viewW = (if (page.width > 0) page.width else dm.widthPixels).coerceIn(320, 2048)
        val viewH = (if (page.height > 0) page.height else dm.heightPixels).coerceIn(320, 2048)
        val interactive = relay || command.kind == "scroll" || burstStep >= 0
        val quality = if (interactive) 58 else 78
        return BrowserFrameParams(
            maxWidth = viewW,
            maxHeight = viewH,
            quality = quality,
            lastHash = if (command.kind == "frame") lastHash else "",
        )
    }

    private fun nextPollDelay(encodedBytes: Int): Long {
        if (input.pending != null) return 0L
        val schedule = if (relay) relayBurst else lanBurst
        if (burstStep in schedule.indices) {
            return schedule[burstStep++]
        }
        burstStep = -1
        return if (relay) maxOf(1800L, encodedBytes / 100L)
        else maxOf(700L, encodedBytes / 500L)
    }

    private fun request() {
        if (!active || flight != null) return
        // Yield to foreground work without filling Remote's idle queue with polls.
        if (busy()) return schedule(if (input.pending == null) 100 else 16)
        val command = input.pending ?: BrowserCommand("frame")
        val now = SystemClock.uptimeMillis()
        if (command.kind == "scroll") {
            val remaining = lastScroll + (if (relay) 80 else 36) - now
            if (remaining > 0) return schedule(remaining)
        }
        input.take()
        flight = command
        if (command.kind == "scroll") lastScroll = now
        val token = generation
        val params = currentFrameParams(command)
        sendRich(command, params) { reply ->
            if (generation != token) return@sendRich
            val json = reply.json
            if (!json.optBoolean("ok")) {
                error(json.optString("error"))
                return@sendRich
            }
            history.applyFrame(json)
            val sent = command.extra["text"] as? String
            if (sent != null) chrome?.input?.acknowledge(sent)
            if (json.optBoolean("unchanged")) {
                flight = null
                staleRetries = 0
                navigation(input.pending == null || input.pending?.kind == "scroll")
                updateStatus(if (input.pending != null) BrowserLiveStatus.Updating else BrowserLiveStatus.Live)
                schedule(nextPollDelay(0))
                return@sendRich
            }
            val width = json.optInt("width")
            val height = json.optInt("height")
            if (json.optString("format") != "browser" || width !in 1..32768 || height !in 1..32768) {
                error(json.optString("error"))
                return@sendRich
            }
            val cssWidth = json.optInt("cssWidth", width).takeIf { it > 0 } ?: width
            val cssHeight = json.optInt("cssHeight", height).takeIf { it > 0 } ?: height
            val hash = json.optString("hash")
            val rawBinary = reply.binary
            val encodedBase64 = if (rawBinary == null) json.optString("image") else ""
            val wireSize = rawBinary?.size ?: encodedBase64.length

            decoding = decoder.submit {
                val bitmap = try {
                    val bytes = rawBinary ?: Base64.decode(encodedBase64, Base64.DEFAULT)
                    bitmapPool.decode(bytes, width, height)
                } catch (_: IllegalArgumentException) {
                    null
                }
                main.post {
                    if (generation != token) return@post
                    flight = null
                    if (bitmap == null) return@post error("unavailable")
                    receivedFrame = true
                    staleRetries = 0
                    if (hash.isNotEmpty()) lastHash = hash
                    bitmapPool.setDisplayed(bitmap)
                    page.show(bitmap, cssWidth, cssHeight)
                    notice.visibility = GONE
                    navigation(input.pending == null || input.pending?.kind == "scroll")
                    page.visibility = VISIBLE
                    updateStatus(if (input.pending != null) BrowserLiveStatus.Updating else BrowserLiveStatus.Live)
                    schedule(nextPollDelay(wireSize))
                }
            }
        }
    }
}

private class BrowserPage(
    context: Context,
    private val browserV2: Boolean,
    val action: (BrowserCommand) -> Unit,
    val onInteract: () -> Unit,
) : View(context) {
    private val viewport = BrowserViewport()
    private var bitmap: Bitmap? = null
    private var cssWidth = 0
    private var cssHeight = 0
    private val paint = Paint(Paint.FILTER_BITMAP_FLAG)
    private val rect = RectF()
    private var multiTouch = false
    private val scroller = OverScroller(context)
    private var lastFlingX = 0
    private var lastFlingY = 0
    private var flingTouchX = 0f
    private var flingTouchY = 0f

    private val pinch = ScaleGestureDetector(context, object : ScaleGestureDetector.SimpleOnScaleGestureListener() {
        override fun onScaleBegin(detector: ScaleGestureDetector): Boolean {
            scroller.forceFinished(true)
            onInteract()
            return true
        }
        override fun onScale(detector: ScaleGestureDetector): Boolean {
            viewport.scale(detector.scaleFactor, detector.focusX, detector.focusY)
            invalidate()
            return true
        }
    }).apply { isQuickScaleEnabled = false }

    private val gestures = GestureDetector(context, object : GestureDetector.SimpleOnGestureListener() {
        override fun onDown(e: MotionEvent): Boolean {
            scroller.forceFinished(true)
            return true
        }

        override fun onSingleTapUp(e: MotionEvent): Boolean {
            if (!multiTouch) {
                onInteract()
                viewport.tap(e.x, e.y)?.let {
                    performHapticFeedback(HapticFeedbackConstants.CLOCK_TICK)
                    action(BrowserCommand("tap", it))
                }
            }
            return true
        }

        override fun onScroll(e1: MotionEvent?, e2: MotionEvent, distanceX: Float, distanceY: Float): Boolean {
            if (multiTouch) return true
            onInteract()
            dispatchScroll(distanceX, distanceY, e2.x, e2.y)
            return true
        }

        override fun onFling(e1: MotionEvent?, e2: MotionEvent, velocityX: Float, velocityY: Float): Boolean {
            if (multiTouch) return false
            flingTouchX = e2.x
            flingTouchY = e2.y
            lastFlingX = 0
            lastFlingY = 0
            scroller.fling(0, 0, (-velocityX).toInt(), (-velocityY).toInt(), -8000, 8000, -16000, 16000)
            postInvalidateOnAnimation()
            return true
        }
    }).apply { setIsLongpressEnabled(false); setOnDoubleTapListener(null) }

    fun zoom() {
        viewport.toggleDoubleTapZoom(width / 2f, height / 2f, 2.25f)
        invalidate()
    }

    private fun dispatchScroll(distanceX: Float, distanceY: Float, touchX: Float, touchY: Float) {
        if (browserV2) {
            val delta = viewport.drag2D(distanceX, distanceY, touchX, touchY, cssWidth, cssHeight)
            if (delta != null) {
                action(BrowserCommand("scroll", "${delta.u},${delta.v},${delta.dx},${delta.dy}"))
            }
        } else {
            val delta = viewport.drag(distanceX, distanceY, cssHeight).coerceIn(-4096, 4096)
            if (delta != 0) action(BrowserCommand("scroll", delta.toString()))
        }
        invalidate()
    }

    override fun computeScroll() {
        if (scroller.computeScrollOffset()) {
            val currX = scroller.currX
            val currY = scroller.currY
            val dx = (currX - lastFlingX).toFloat()
            val dy = (currY - lastFlingY).toFloat()
            lastFlingX = currX
            lastFlingY = currY
            if (dx != 0f || dy != 0f) {
                dispatchScroll(dx, dy, flingTouchX, flingTouchY)
            }
            postInvalidateOnAnimation()
        }
    }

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
        scroller.forceFinished(true)
        bitmap = null
        invalidate()
    }

    fun show(frame: Bitmap, widthCss: Int, heightCss: Int) {
        val firstFrame = bitmap == null
        bitmap = frame
        cssWidth = widthCss
        cssHeight = heightCss
        if (firstFrame) {
            viewport.fit(width, height, frame.width, frame.height)
        } else {
            viewport.updateFrameSize(width, height, frame.width, frame.height)
        }
        invalidate()
    }

    override fun onSizeChanged(w: Int, h: Int, oldw: Int, oldh: Int) {
        val frame = bitmap ?: return
        if (oldw == 0 || oldh == 0) {
            viewport.fit(w, h, frame.width, frame.height)
        } else {
            viewport.resizeView(w, h)
        }
    }

    override fun onDraw(canvas: Canvas) {
        val frame = bitmap ?: return
        with(viewport) { rect.set(left, top, left + pageWidth, top + pageHeight) }
        canvas.drawBitmap(frame, null, rect, paint)
    }
}
