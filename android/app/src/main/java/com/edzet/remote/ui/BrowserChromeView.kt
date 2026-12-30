package com.edzet.remote

import android.content.Context
import android.content.res.ColorStateList
import android.graphics.drawable.Drawable
import android.graphics.drawable.InsetDrawable
import android.graphics.drawable.RippleDrawable
import android.view.Gravity
import android.view.KeyEvent
import android.view.View
import android.view.inputmethod.EditorInfo
import android.view.inputmethod.InputMethodManager
import android.widget.FrameLayout
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.TextView
import androidx.core.graphics.ColorUtils

internal enum class BrowserLiveStatus { Live, Updating, Paused }

internal data class BrowserChromeState(
    val status: BrowserLiveStatus = BrowserLiveStatus.Live,
    val expanded: Boolean = false,
    val title: String = "",
    val host: String = "",
    val canBack: Boolean = false,
    val canForward: Boolean = false,
    val mobileFit: Boolean = false,
    val keyboardOpen: Boolean = false,
    val systemBarsVisible: Boolean = false,
    val navigationEnabled: Boolean = true,
    val browserV2: Boolean = true,
)

internal enum class BrowserChromeAction {
    Expand, Collapse, Files, Back, Forward, Reload, MobileFit, Keyboard, Trail, Chat, SystemBars, CloseKeyboard,
}

private fun StudioUi.glass(radius: Int) =
    surface(ColorUtils.setAlphaComponent(p.paper, 235), radius, p.line)

// InsetDrawable supplies its own padding. Keep the icon at 20dp when toggling fills.
private fun ImageView.setButtonFill(fill: Drawable?) {
    val pad = paddingLeft
    background = fill
    setPadding(pad, pad, pad, pad)
}

private fun StudioUi.actionIcon(name: String, resource: Int, click: () -> Unit) =
    icon(resource, p.ink, 44, pad = 12).apply {
        contentDescription = name
        tooltipText = name
        foreground = InsetDrawable(feedback(), dp(4))
        setOnClickListener { if (isEnabled) click() }
    }

/** Full-size layer over the remote frame. Only the visible controls consume touches. */
internal class BrowserChromeView(
    context: Context,
    onAction: (BrowserChromeAction) -> Unit,
    onInput: (BrowserCommand) -> Unit,
) : FrameLayout(context) {
    private val ui = StudioUi(context)
    private val pill = BrowserStatusPill(context) { onAction(BrowserChromeAction.Expand) }
    private val controls = BrowserControlBar(context, onAction)
    val input = BrowserInputBar(context, onInput) { onAction(BrowserChromeAction.CloseKeyboard) }

    init {
        layoutDirection = LAYOUT_DIRECTION_LTR
        clipToPadding = false
        addView(pill, LayoutParams(WRAP, WRAP, Gravity.TOP or Gravity.END))
        addView(controls, LayoutParams(ui.dp(456), WRAP, Gravity.TOP or Gravity.CENTER_HORIZONTAL))
        addView(input, LayoutParams(ui.dp(520), WRAP, Gravity.BOTTOM or Gravity.CENTER_HORIZONTAL))
        applyInsets(0, 0, 0, 0, 0)
        render(BrowserChromeState())
    }

    fun applyInsets(left: Int, top: Int, right: Int, bottom: Int, imeBottom: Int) {
        val gap = ui.dp(12)
        setPadding(left + gap, top + gap, right + gap, maxOf(bottom, imeBottom) + gap)
    }

    override fun onMeasure(widthMeasureSpec: Int, heightMeasureSpec: Int) {
        val available = (MeasureSpec.getSize(widthMeasureSpec) - paddingLeft - paddingRight).coerceAtLeast(0)
        controls.layoutParams.width = minOf(ui.dp(456), available)
        input.layoutParams.width = minOf(ui.dp(520), available)
        super.onMeasure(widthMeasureSpec, heightMeasureSpec)
    }

    fun render(state: BrowserChromeState) {
        pill.visibility = if (state.expanded) GONE else VISIBLE
        controls.visibility = if (state.expanded) VISIBLE else GONE
        controls.render(state)
        if (!state.expanded) pill.render(state.status)
        val show = state.keyboardOpen && state.browserV2
        if (show != (input.visibility == VISIBLE)) {
            input.visibility = if (show) VISIBLE else GONE
            if (show) {
                input.field.requestFocus()
                input.field.post {
                    if (input.field.isShown) context.getSystemService(InputMethodManager::class.java)
                        ?.showSoftInput(input.field, InputMethodManager.SHOW_IMPLICIT)
                }
            } else if (input.field.hasFocus()) {
                context.getSystemService(InputMethodManager::class.java)?.hideSoftInputFromWindow(windowToken, 0)
                input.field.clearFocus()
            }
        }
    }
}

internal class BrowserStatusPill(context: Context, expand: () -> Unit) : LinearLayout(context) {
    private val ui = StudioUi(context)
    private val symbol = ui.icon(R.drawable.tree_globe, ui.p.muted, 14)
    private val label = ui.text("", TypeScale.LabelLarge, lines = 1)

    init {
        with(ui) {
            gravity = Gravity.CENTER
            minimumHeight = dp(44)
            setPadding(dp(14), 0, dp(12), 0)
            background = glass(22)
            elevation = dp(6).toFloat()
            clipToOutline = true
            foreground = feedback()
            accessibilityLiveRegion = ACCESSIBILITY_LIVE_REGION_POLITE
            addView(symbol)
            addView(label.apply {
                textSize = EdzetUi.FS_13
                setPadding(dp(7), 0, dp(7), 0)
            })
            addView(icon(R.drawable.ic_down, p.muted, 16))
            tooltipText = "Show browser controls"
            setOnClickListener { expand() }
            render(BrowserLiveStatus.Live)
        }
    }

    fun render(status: BrowserLiveStatus) {
        if (label.text == status.name) return
        symbol.setImageResource(if (status == BrowserLiveStatus.Updating) R.drawable.browser_reload else R.drawable.tree_globe)
        label.text = status.name
        contentDescription = "Browser controls · ${status.name}"
    }
}

internal class BrowserControlBar(
    context: Context,
    private val onAction: (BrowserChromeAction) -> Unit,
) : LinearLayout(context) {
    private val ui = StudioUi(context)
    private val title = ui.text("", TypeScale.LabelLarge, lines = 1)
    private val host = ui.text("", TypeScale.BodySmall, ui.p.muted, 1)
    private val globe = ui.icon(R.drawable.tree_globe, ui.p.muted, 14)

    private fun action(name: String, resource: Int, action: BrowserChromeAction) =
        ui.actionIcon(name, resource) { onAction(action) }

    private val back = action("Back", R.drawable.ic_back, BrowserChromeAction.Back)
    private val forward = action("Forward", R.drawable.ic_back, BrowserChromeAction.Forward).apply { scaleX = -1f }
    private val reload = action("Reload", R.drawable.browser_reload, BrowserChromeAction.Reload)
    private val fit = action("Mobile Fit", R.drawable.ic_devices, BrowserChromeAction.MobileFit)
    private val keyboard = action("Keyboard", R.drawable.sidebar_pencil_line, BrowserChromeAction.Keyboard)
    private val bars = action("System bars", R.drawable.ic_monitor, BrowserChromeAction.SystemBars)

    init {
        with(ui) {
            orientation = VERTICAL
            isClickable = true
            background = glass(22)
            elevation = dp(6).toFloat()
            inset(6, 4, 4)
            addView(row().apply {
                addView(action("Back to files", R.drawable.workspace_panel_left_open, BrowserChromeAction.Files))
                fill(row().apply {
                    background = surface(p.surface, 12, p.line)
                    inset(10, 3, 3)
                    addView(globe)
                    addView(View(ctx), dp(8), 1)
                    fill(column().apply {
                        addView(title, FULL, WRAP)
                        addView(host, FULL, WRAP)
                    })
                })
                addView(action("Browser Trail", R.drawable.tree_book_open, BrowserChromeAction.Trail))
                addView(action("Chat", R.drawable.tree_message_square, BrowserChromeAction.Chat))
                addView(action("Hide controls", R.drawable.project_card_x, BrowserChromeAction.Collapse))
            }, FULL, WRAP)
            // Keep all actions visible at phone widths, with a fixed 44dp hit box per icon.
            addView(row().apply {
                for (button in listOf(back, forward, reload, fit, keyboard, bars)) {
                    if (button == fit) addView(View(ctx).apply { setBackgroundColor(p.line) }, dp(1), dp(18))
                    fill(FrameLayout(ctx).apply {
                        addView(button, FrameLayout.LayoutParams(dp(44), dp(44), Gravity.CENTER))
                    })
                }
            }, FULL, WRAP)
            render(BrowserChromeState())
        }
    }

    fun render(state: BrowserChromeState) = with(ui) {
        val name = state.title.ifBlank { state.host }.ifBlank { state.status.name }
        if (title.text != name) title.text = name
        val subtitle = state.host.takeIf { it.isNotBlank() && it != name }.orEmpty()
        if (host.text != subtitle) host.text = subtitle
        host.visibility = if (subtitle.isEmpty()) GONE else VISIBLE
        globe.setImageResource(if (state.status == BrowserLiveStatus.Updating) R.drawable.browser_reload else R.drawable.tree_globe)

        fun ImageView.enable(enabled: Boolean) {
            isEnabled = enabled
            alpha = if (enabled) 1f else .36f
        }
        fun ImageView.toggle(active: Boolean) {
            if (isSelected == active) return
            isSelected = active
            setButtonFill(if (active) InsetDrawable(surface(p.accentTint, 12), dp(4)) else null)
            imageTintList = ColorStateList.valueOf(if (active) p.accent else p.ink)
        }
        back.enable(state.navigationEnabled && state.canBack)
        forward.enable(state.navigationEnabled && state.canForward)
        reload.enable(state.navigationEnabled)
        for (button in listOf(fit, keyboard)) {
            (button.parent as View).visibility = if (state.browserV2) VISIBLE else GONE
            button.enable(state.navigationEnabled)
        }
        fit.toggle(state.mobileFit)
        keyboard.toggle(state.keyboardOpen)
        bars.toggle(state.systemBarsVisible)
    }
}

internal class BrowserInputBar(
    context: Context,
    private val onInput: (BrowserCommand) -> Unit,
    onClose: () -> Unit,
) : LinearLayout(context) {
    private val ui = StudioUi(context)
    val field = ui.studioInput("Type into page…", EdzetUi.FS_15, singleLine = true, hintColor = ui.p.muted).apply {
        minHeight = ui.dp(44)
        setPadding(ui.dp(8), ui.dp(6), ui.dp(8), ui.dp(6))
        imeOptions = imeOptions or EditorInfo.IME_ACTION_SEND
        setOnEditorActionListener { _, action, event ->
            when {
                event?.keyCode == KeyEvent.KEYCODE_ENTER -> {
                    if (event.action == KeyEvent.ACTION_DOWN && event.repeatCount == 0) submit(enter = true)
                    true
                }
                action == EditorInfo.IME_ACTION_SEND || action == EditorInfo.IME_ACTION_DONE -> {
                    submit(enter = true)
                    true
                }
                else -> false
            }
        }
    }

    init {
        with(ui) {
            orientation = VERTICAL
            background = glass(16)
            isClickable = true
            elevation = dp(8).toFloat()
            inset(8, 4, 4)
            addView(row().apply {
                fill(field)
                addView(actionIcon("Send text", R.drawable.ic_send) { submit(enter = false) }.apply {
                    imageTintList = ColorStateList.valueOf(p.onAccent)
                    setButtonFill(InsetDrawable(surface(p.accentSolid, 18), dp(4)))
                })
            }, FULL, WRAP)
            addView(row().apply {
                for ((symbol, key) in listOf("↵" to "Enter", "⌫" to "Backspace", "⇥" to "Tab", "Esc" to "Escape")) {
                    addView(text(symbol, TypeScale.LabelLarge).apply {
                        gravity = Gravity.CENTER
                        textAlignment = TEXT_ALIGNMENT_GRAVITY
                        textSize = if (key == "Escape") EdzetUi.FS_13 else EdzetUi.FS_18
                        includeFontPadding = false
                        contentDescription = key
                        tooltipText = key
                        background = InsetDrawable(surface(p.surface, 17, p.line), dp(4), dp(5), dp(4), dp(5))
                        foreground = InsetDrawable(feedback(), dp(4), dp(5), dp(4), dp(5))
                        setOnClickListener { onInput(BrowserCommand("input", extra = mapOf("key" to key))) }
                    }, LayoutParams(0, dp(44), 1f))
                }
                addView(actionIcon("Close keyboard", R.drawable.project_card_x, onClose))
            }, FULL, WRAP)
        }
    }

    private fun submit(enter: Boolean) {
        val extra = mutableMapOf<String, Any>()
        if (field.text.isNotEmpty()) extra["text"] = field.text.toString()
        if (enter) extra["key"] = "Enter"
        if (extra.isNotEmpty()) onInput(BrowserCommand("input", extra = extra))
    }

    /** A late desktop reply must never erase a newer draft. */
    fun acknowledge(sent: String) {
        if (field.text.toString() == sent) field.text.clear()
    }
}

internal class BrowserOverlayCard(
    context: Context,
    code: String,
    onRetry: () -> Unit,
    onTrail: (() -> Unit)?,
) : LinearLayout(context) {
    private val ui = StudioUi(context)
    private val retry: TextView
    private val gap = View(context)
    private val heading = ui.text("", TypeScale.HeadlineSmall)
    private val guidance = ui.text("", TypeScale.BodyMedium, ui.p.muted)

    init {
        with(ui) {
            orientation = VERTICAL
            gravity = Gravity.CENTER_HORIZONTAL
            background = surface(p.paper, 16, p.line)
            isClickable = true
            inset(24, 24, 24)
            addView(icon(R.drawable.tree_globe, p.accent, 48, pad = 12).apply {
                background = surface(p.accentTint, 14)
            })
            space(16)
            addView(heading.apply {
                isAccessibilityHeading = true
                accessibilityLiveRegion = ACCESSIBILITY_LIVE_REGION_POLITE
            }, FULL, WRAP)
            space(6)
            guidance.textSize = EdzetUi.FS_13
            addView(guidance, FULL, WRAP)
            for (line in listOf(heading, guidance)) {
                line.gravity = Gravity.CENTER
                line.textAlignment = TEXT_ALIGNMENT_GRAVITY
            }
            space(16)
            fun pill(name: String, primary: Boolean, click: () -> Unit) =
                text(name, TypeScale.LabelLarge, if (primary) p.onAccent else p.ink).apply {
                    gravity = Gravity.CENTER
                    textAlignment = TEXT_ALIGNMENT_GRAVITY
                    textSize = EdzetUi.FS_13
                    minHeight = dp(48)
                    maxLines = 1
                    includeFontPadding = false
                    val fill = if (primary) p.accentSolid else p.surface
                    val shape = surface(fill, 20, if (primary) 0 else p.line)
                    background = InsetDrawable(RippleDrawable(ColorStateList.valueOf(p.pressed), shape, null),
                        0, dp(7), 0, dp(7))
                    setPadding(dp(14), 0, dp(14), 0)
                    setOnClickListener { click() }
                }
            retry = pill("Try again", true, onRetry)
            val trail = onTrail?.let { pill("Browser Trail", false, it) }
            addView(object : LinearLayout(ctx) {
                init {
                    gravity = Gravity.CENTER
                    addView(retry)
                    if (trail != null) {
                        addView(gap, dp(8), dp(8))
                        addView(trail)
                    }
                }

                override fun onMeasure(widthMeasureSpec: Int, heightMeasureSpec: Int) {
                    val required = if (retry.visibility == GONE || trail == null) 0f else
                        retry.paint.measureText(retry.text.toString()) + trail.paint.measureText(trail.text.toString()) + dp(66)
                    orientation = if (required > MeasureSpec.getSize(widthMeasureSpec)) VERTICAL else HORIZONTAL
                    super.onMeasure(widthMeasureSpec, heightMeasureSpec)
                }
            }, FULL, WRAP)
            render(code)
        }
    }

    override fun onMeasure(widthMeasureSpec: Int, heightMeasureSpec: Int) {
        val limit = minOf(MeasureSpec.getSize(widthMeasureSpec), ui.dp(456))
        super.onMeasure(MeasureSpec.makeMeasureSpec(limit, MeasureSpec.EXACTLY), heightMeasureSpec)
    }

    fun render(code: String) {
        retry.visibility = if (code == "opening" || code == "offline") GONE else VISIBLE
        gap.visibility = retry.visibility
        val (title, note) = when (code) {
            "opening" -> "Opening desktop browser…" to "The page will appear here when it’s ready."
            "no_page" -> "No page open" to "Open a page in this browser on your desktop."
            "offline" -> "Offline · Reconnecting…" to "Check your phone and desktop connections."
            "stale" -> "Desktop page changed" to "Try again to see the current page."
            "blocked" -> "Action blocked" to "Check the browser on your desktop."
            "denied" -> "Access denied" to "Check that this browser is shared in Edzet."
            "invalid" -> "Update needed" to "Update Edzet on your desktop."
            "too_large" -> "Page too large" to "Make the desktop browser window smaller."
            else -> "Browser unavailable" to "Check that Edzet is open on your desktop."
        }
        heading.text = title
        guidance.text = note
    }
}
