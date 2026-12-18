package com.edzet.remote

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Paint
import android.graphics.Rect
import android.graphics.RectF
import android.graphics.drawable.GradientDrawable
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.util.Base64
import android.view.GestureDetector
import android.view.Gravity
import android.view.HapticFeedbackConstants
import android.view.KeyEvent
import android.view.MotionEvent
import android.view.ScaleGestureDetector
import android.view.View
import android.view.inputmethod.EditorInfo
import android.view.inputmethod.InputMethodManager
import android.widget.EditText
import android.widget.FrameLayout
import android.widget.HorizontalScrollView
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.OverScroller
import android.widget.TextView
import androidx.core.graphics.ColorUtils
import java.util.concurrent.Executors
import java.util.concurrent.Future
import org.json.JSONObject

internal fun browserView(
    context: Context,
    remote: Remote,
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
        browserV2 = v2,
        fullscreen = onExit != null,
        busy = { remote.busy },
        onExit = onExit,
        onTrail = onTrail,
        onChat = onChat,
        onToggleSystemBars = onToggleSystemBars,
        onProjectChanged = onProjectChanged,
    ) { command, frameParams, done ->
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
    }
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
    private val page = BrowserPage(context, browserV2, fullscreen, ::act, ::onUserCanvasInteraction)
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
        setBackgroundColor(ui.p.paper)
        addView(message, FULL, WRAP)
        addView(retry, LinearLayout.LayoutParams(WRAP, WRAP).apply { topMargin = ui.dp(12) })
    }

    // Legacy docked top bar (only used when fullscreen == false)
    private val legacyControls = ui.row()

    // Fullscreen floating pill & IME input bar
    private val pillContainer = FrameLayout(context)
    private val collapsedPill = ui.row()
    private val expandedBar = ui.row()
    private val expandedScroll = HorizontalScrollView(context).apply {
        isHorizontalScrollBarEnabled = false
        addView(expandedBar)
    }
    private val statusDot = View(context)
    private val statusDotDrawable = GradientDrawable().apply { shape = GradientDrawable.OVAL }
    private val navButtons = mutableListOf<View>()
    private var mobileFitButton: ImageView? = null
    private var keyboardButton: ImageView? = null
    private var barsButton: ImageView? = null
    private var pillExpanded = false
    private var mobileFit = false
    private var systemBarsVisible = false
    private var inputVisible = false

    private val inputBar = ui.row()
    private val inputField = EditText(context)

    private var insetLeft = 0
    private var insetTop = 0
    private var insetRight = 0
    private var insetBottom = 0
    private var insetImeBottom = 0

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
            buildFullscreenLayout()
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

    private fun buildFullscreenLayout() = with(ui) {
        addView(page, FULL, FULL)
        addView(notice, FULL, FULL)

        val pillFill = if (p.dark) 0xd81c1e24.toInt() else 0xe6ffffff.toInt()
        val pillBorder = if (p.dark) 0x44ffffff else 0x26101828
        val pillBg = GradientDrawable().apply {
            setColor(pillFill)
            cornerRadius = dp(22).toFloat()
            setStroke(dp(1), pillBorder)
        }

        // Collapsed translucent pill: live dot + chevron/controls icon
        statusDotDrawable.setColor(p.muted)
        statusDot.background = statusDotDrawable
        collapsedPill.apply {
            gravity = Gravity.CENTER
            minimumWidth = dp(52)
            minimumHeight = dp(40)
            setPadding(dp(12), 0, dp(10), 0)
            background = pillBg
            elevation = dp(6).toFloat()
            contentDescription = "Browser controls"
            tooltipText = "Browser controls"
            foreground = feedback()
            addView(statusDot, LinearLayout.LayoutParams(dp(8), dp(8)).apply { marginEnd = dp(8) })
            addView(icon(R.drawable.tree_ellipsis, p.ink, 16))
            setOnClickListener { setPillExpanded(true) }
        }

        // Expanded floating translucent control bar
        val expandedBg = GradientDrawable().apply {
            setColor(pillFill)
            cornerRadius = dp(22).toFloat()
            setStroke(dp(1), pillBorder)
        }
        expandedBar.apply {
            gravity = Gravity.CENTER_VERTICAL
            setPadding(dp(4), dp(2), dp(4), dp(2))
        }
        fun pillAction(
            name: String,
            iconId: Int,
            mirror: Boolean = false,
            isNav: Boolean = false,
            click: () -> Unit,
        ): ImageView {
            return icon(iconId, p.ink, 36, pad = 9).apply {
                if (mirror) scaleX = -1f
                contentDescription = name
                tooltipText = name
                foreground = feedback()
                setOnClickListener {
                    scheduleAutoCollapse()
                    click()
                }
                if (isNav) navButtons.add(this)
                expandedBar.addView(this)
            }
        }

        pillAction("Back to files", R.drawable.workspace_panel_left_open) { onExit?.invoke() }
        pillAction("Back", R.drawable.ic_back, isNav = true) { act(BrowserCommand("back")) }
        pillAction("Forward", R.drawable.ic_back, mirror = true, isNav = true) { act(BrowserCommand("forward")) }
        pillAction("Reload", R.drawable.browser_reload, isNav = true) { act(BrowserCommand("reload")) }
        if (browserV2) {
            mobileFitButton = pillAction("Mobile Fit", R.drawable.ic_devices, isNav = true) { toggleMobileFit() }
            keyboardButton = pillAction("Keyboard", R.drawable.sidebar_pencil_line, isNav = true) { toggleInputBar() }
        }
        if (onTrail != null) {
            pillAction("Browser Trail", R.drawable.tree_book_open) { onTrail.invoke() }
        }
        if (onChat != null) {
            pillAction("Chat", R.drawable.tree_message_square) { onChat.invoke() }
        }
        if (onToggleSystemBars != null) {
            barsButton = pillAction("System bars", R.drawable.ic_monitor) {
                systemBarsVisible = !systemBarsVisible
                updateToggleBadges()
                onToggleSystemBars.invoke(systemBarsVisible)
            }
        }
        pillAction("Hide controls", R.drawable.project_card_x) { setPillExpanded(false) }

        expandedScroll.apply {
            background = expandedBg
            clipToOutline = true
            elevation = dp(6).toFloat()
            visibility = GONE
        }

        pillContainer.apply {
            addView(collapsedPill, LayoutParams(WRAP, dp(40), Gravity.END))
            addView(expandedScroll, LayoutParams(WRAP, dp(40), Gravity.END))
            addOnLayoutChangeListener { view, _, _, _, _, _, _, _, _ ->
                if (Build.VERSION.SDK_INT >= 29) {
                    view.systemGestureExclusionRects = listOf(Rect(0, 0, view.width, view.height))
                }
            }
        }
        addView(pillContainer, LayoutParams(WRAP, WRAP, Gravity.TOP or Gravity.END))

        // Floating compact IME input bar (bottom-anchored above soft keyboard)
        buildInputBar(pillFill, pillBorder)
        addView(inputBar, LayoutParams(FULL, WRAP, Gravity.BOTTOM))
        updateOverlayMargins()
    }

    private fun buildInputBar(fillColor: Int, borderColor: Int) = with(ui) {
        inputBar.apply {
            gravity = Gravity.CENTER_VERTICAL
            setPadding(dp(8), dp(4), dp(4), dp(4))
            background = GradientDrawable().apply {
                setColor(fillColor)
                cornerRadius = dp(18).toFloat()
                setStroke(dp(1), borderColor)
            }
            elevation = dp(8).toFloat()
            visibility = GONE
        }
        inputField.apply {
            hint = "Type into page…"
            setHintTextColor(p.muted)
            setTextColor(p.ink)
            textSize = 14f
            background = null
            setSingleLine(true)
            setPadding(dp(6), dp(8), dp(6), dp(8))
            imeOptions = EditorInfo.IME_ACTION_SEND or EditorInfo.IME_FLAG_NO_PERSONALIZED_LEARNING
            importantForAutofill = IMPORTANT_FOR_AUTOFILL_NO
            setOnEditorActionListener { _, actionId, _ ->
                if (actionId == EditorInfo.IME_ACTION_SEND || actionId == EditorInfo.IME_ACTION_DONE) {
                    sendTypedText(submitEnter = true)
                    true
                } else false
            }
            setOnKeyListener { _, keyCode, event ->
                if (event.action == KeyEvent.ACTION_DOWN && keyCode == KeyEvent.KEYCODE_ENTER) {
                    sendTypedText(submitEnter = true)
                    true
                } else false
            }
        }
        inputBar.addView(inputField, LinearLayout.LayoutParams(0, WRAP, 1f))

        fun quickKey(label: String, keyName: String, desc: String) {
            inputBar.addView(TextView(ctx).apply {
                text = label
                textSize = 12f
                setTextColor(p.ink)
                gravity = Gravity.CENTER
                minWidth = dp(32)
                minHeight = dp(34)
                setPadding(dp(6), 0, dp(6), 0)
                background = surface(p.container, 8, p.line)
                foreground = feedback()
                contentDescription = desc
                tooltipText = desc
                setOnClickListener {
                    act(BrowserCommand("input", extra = mapOf("key" to keyName)))
                }
            }, LinearLayout.LayoutParams(WRAP, dp(34)).apply { marginStart = dp(4) })
        }

        inputBar.addView(icon(R.drawable.ic_send, p.accent, 36, pad = 9).apply {
            contentDescription = "Send text"
            tooltipText = "Send text"
            foreground = feedback()
            setOnClickListener { sendTypedText(submitEnter = false) }
        })
        quickKey("↵", "Enter", "Enter")
        quickKey("⌫", "Backspace", "Backspace")
        quickKey("⇥", "Tab", "Tab")
        quickKey("Esc", "Escape", "Escape")
        inputBar.addView(icon(R.drawable.project_card_x, p.muted, 36, pad = 10).apply {
            contentDescription = "Close keyboard"
            tooltipText = "Close keyboard"
            foreground = feedback()
            setOnClickListener { hideInputBar() }
        })
    }

    private fun sendTypedText(submitEnter: Boolean) {
        val text = inputField.text.toString()
        if (text.isNotEmpty()) {
            val extra = mutableMapOf<String, Any>("text" to text)
            if (submitEnter) extra["key"] = "Enter"
            act(BrowserCommand("input", extra = extra))
            inputField.text.clear()
        } else if (submitEnter) {
            act(BrowserCommand("input", extra = mapOf("key" to "Enter")))
        }
    }

    private fun toggleInputBar() {
        if (inputVisible) hideInputBar() else showInputBar()
    }

    private fun showInputBar() {
        inputVisible = true
        inputBar.visibility = VISIBLE
        updateToggleBadges()
        inputField.requestFocus()
        post {
            context.getSystemService(InputMethodManager::class.java)
                ?.showSoftInput(inputField, InputMethodManager.SHOW_IMPLICIT)
        }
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
        inputBar.visibility = GONE
        updateToggleBadges()
        context.getSystemService(InputMethodManager::class.java)
            ?.hideSoftInputFromWindow(inputField.windowToken, 0)
        inputField.clearFocus()
    }

    private fun toggleMobileFit() {
        mobileFit = !mobileFit
        updateToggleBadges()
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

    private fun updateToggleBadges() = with(ui) {
        mobileFitButton?.apply {
            background = if (mobileFit) surface(p.tint, 18) else null
            imageTintList = android.content.res.ColorStateList.valueOf(if (mobileFit) p.accent else p.ink)
            contentDescription = if (mobileFit) "Desktop viewport" else "Mobile Fit"
        }
        keyboardButton?.apply {
            background = if (inputVisible) surface(p.tint, 18) else null
            imageTintList = android.content.res.ColorStateList.valueOf(if (inputVisible) p.accent else p.ink)
        }
        barsButton?.apply {
            background = if (systemBarsVisible) surface(p.tint, 18) else null
            imageTintList = android.content.res.ColorStateList.valueOf(if (systemBarsVisible) p.accent else p.ink)
        }
    }

    private fun setPillExpanded(expanded: Boolean) {
        if (!fullscreen) return
        pillExpanded = expanded
        main.removeCallbacks(autoCollapse)
        collapsedPill.visibility = if (expanded) GONE else VISIBLE
        expandedScroll.visibility = if (expanded) VISIBLE else GONE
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
        insetLeft = left
        insetTop = top
        insetRight = right
        insetBottom = bottom
        insetImeBottom = imeBottom
        updateOverlayMargins()
    }

    private fun updateOverlayMargins() {
        if (!fullscreen) return
        val margin = ui.dp(10)
        (pillContainer.layoutParams as? LayoutParams)?.let { lp ->
            lp.topMargin = insetTop + margin
            lp.marginEnd = insetRight + margin
            lp.marginStart = insetLeft + margin
            pillContainer.layoutParams = lp
        }
        (inputBar.layoutParams as? LayoutParams)?.let { lp ->
            lp.leftMargin = insetLeft + ui.dp(8)
            lp.rightMargin = insetRight + ui.dp(8)
            lp.bottomMargin = maxOf(insetBottom, insetImeBottom) + ui.dp(8)
            inputBar.layoutParams = lp
        }
    }

    private fun updateStatusDot(state: Int) {
        // 0=loading/offline, 1=live, 2=updating
        val color = when (state) {
            1 -> if (ui.p.dark) 0xff4ade80.toInt() else 0xff16a34a.toInt()
            2 -> if (ui.p.dark) 0xfffbbf24.toInt() else 0xffd97706.toInt()
            else -> ui.p.muted
        }
        statusDotDrawable.setColor(color)
        val label = status.text?.toString().orEmpty()
        collapsedPill.contentDescription = if (label.isNotEmpty()) "Browser controls · $label" else "Browser controls"
    }

    override fun onVisibilityAggregated(isVisible: Boolean) {
        super.onVisibilityAggregated(isVisible)
        if (isVisible && !active) {
            if (receivedFrame) resumeStreaming() else start()
        } else if (!isVisible && active) {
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
    }

    private fun resumeStreaming() {
        active = true
        generation++
        flight = null
        burstStep = -1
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
        for (button in navButtons) {
            button.isEnabled = enabled
            button.alpha = if (enabled) 1f else .4f
        }
    }

    private fun loading() {
        message.text = "Opening desktop browser…"
        retry.visibility = GONE
        navigation(false)
        status.text = "Opening…"
        updateStatusDot(0)
        page.visibility = GONE
        notice.visibility = VISIBLE
    }

    private fun start() {
        stop(clearCanvas = true)
        active = true
        staleRetries = 0
        loading()
        act(BrowserCommand("open"))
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
            act(BrowserCommand("open"))
            return
        }
        input.take()
        flight = null
        page.clear()
        lastHash = ""
        loading()
        status.text = "Unavailable"
        updateStatusDot(0)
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
        if (flight?.kind in listOf("tap", "back", "forward", "reload", "viewport", "input")) {
            if (command.kind != "viewport" && command.kind != "open") return
        }
        if (flight?.kind == "scroll" && command.kind == "tap") return
        input.offer(command)
        if (command.kind != "open") {
            status.text = "Updating…"
            updateStatusDot(2)
            burstStep = 0
        }
        if (input.pending != null && input.pending?.kind != "scroll") navigation(false)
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
            if (json.optBoolean("unchanged")) {
                flight = null
                staleRetries = 0
                navigation(input.pending == null || input.pending?.kind == "scroll")
                status.text = if (input.pending != null) "Updating…" else if (relay) "Live · Tunnel" else "Live"
                updateStatusDot(if (input.pending != null) 2 else 1)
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
                    status.text = if (input.pending != null) "Updating…" else if (relay) "Live · Tunnel" else "Live"
                    updateStatusDot(if (input.pending != null) 2 else 1)
                    schedule(nextPollDelay(wireSize))
                }
            }
        }
    }
}

private class BrowserPage(
    context: Context,
    private val browserV2: Boolean,
    private val doubleTapEnabled: Boolean,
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
            if (!doubleTapEnabled && !multiTouch) {
                onInteract()
                viewport.tap(e.x, e.y)?.let {
                    performHapticFeedback(HapticFeedbackConstants.CLOCK_TICK)
                    action(BrowserCommand("tap", it))
                }
            }
            return true
        }

        override fun onSingleTapConfirmed(e: MotionEvent): Boolean {
            if (doubleTapEnabled && !multiTouch) {
                onInteract()
                viewport.tap(e.x, e.y)?.let {
                    performHapticFeedback(HapticFeedbackConstants.CLOCK_TICK)
                    action(BrowserCommand("tap", it))
                }
            }
            return true
        }

        override fun onDoubleTap(e: MotionEvent): Boolean {
            if (doubleTapEnabled && !multiTouch) {
                scroller.forceFinished(true)
                onInteract()
                viewport.toggleDoubleTapZoom(e.x, e.y, 2.25f)
                invalidate()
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
    }).apply { setIsLongpressEnabled(false) }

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
