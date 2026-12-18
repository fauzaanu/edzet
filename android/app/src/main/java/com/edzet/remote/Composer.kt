package com.edzet.remote

import android.content.Context
import android.graphics.Canvas
import android.graphics.Paint
import android.graphics.drawable.Drawable
import android.graphics.drawable.InsetDrawable
import android.graphics.drawable.StateListDrawable
import android.text.InputType
import android.text.style.ReplacementSpan
import android.view.Gravity
import android.view.KeyEvent
import android.view.View
import android.view.inputmethod.BaseInputConnection
import android.widget.EditText
import android.widget.FrameLayout
import android.widget.LinearLayout

internal class ComposerMark(private val icon: Drawable, private val size: Int, var gap: Int) : ReplacementSpan() {
    override fun getSize(paint: Paint, text: CharSequence, start: Int, end: Int, fm: Paint.FontMetricsInt?) = size + gap

    override fun draw(canvas: Canvas, text: CharSequence, start: Int, end: Int, x: Float,
                      top: Int, y: Int, bottom: Int, paint: Paint) {
        val left = x.toInt()
        val offset = (top + bottom - size) / 2
        icon.setBounds(left, offset, left + size, offset + size)
        icon.draw(canvas)
    }
}

// Inset only the artwork so both actions expose their entire 48dp touch targets.
internal fun StudioUi.composerShell(color: Int, border: Int = 0, circle: Boolean = false): Drawable {
    val x = if (circle) dp(8) else 0
    val y = if (circle) dp(8) else dp(10)
    return InsetDrawable(surface(color, if (circle) 16 else 14, border), x, y, x, y)
}

internal fun StudioUi.composerFeedback(circle: Boolean = false) = StateListDrawable().apply {
    addState(intArrayOf(-android.R.attr.state_enabled), composerShell(0, circle = circle))
    addState(intArrayOf(android.R.attr.state_pressed), composerShell(p.pressed, circle = circle))
    // Leave a gap around the solid action so its focus ring stays visible.
    val focus = if (circle) InsetDrawable(surface(0, 19, p.focusRing), dp(5))
        else composerShell(0, p.focusRing)
    addState(intArrayOf(android.R.attr.state_focused), focus)
}

internal class ComposerAction(context: Context) : StudioButton(context, ButtonKind.Quiet) {
    private val ui = StudioUi(context)
    private var icon: Drawable? = null

    init {
        foreground = ui.composerFeedback(circle = true)
        setPadding(0, 0, 0, 0)
        maxLines = 1
        update(false, false, false, false)
    }

    fun update(running: Boolean, sending: Boolean, stopping: Boolean, ready: Boolean) {
        val action = when {
            sending -> "Sending…"
            stopping -> "Stopping…"
            running -> "Stop"
            else -> "Send"
        }
        val enabled = !sending && !stopping && (running || ready)
        if (text == action && enabled == isEnabled) return
        text = action
        contentDescription = action
        tooltipText = action
        isEnabled = enabled
        val fill = when {
            !enabled -> ui.p.container
            running -> ui.p.ink
            else -> context.getColor(R.color.solid)
        }
        background = ui.composerShell(fill, circle = true)
        icon = context.getDrawable(if (running) R.drawable.ic_stop else R.drawable.ic_send)!!.mutate().apply {
            setTint(when {
                !enabled -> ui.p.quiet
                running -> ui.p.paper
                else -> context.getColor(R.color.on_accent)
            })
            val size = ui.dp(if (running) 12 else 17)
            val offset = (ui.dp(48) - size) / 2
            setBounds(offset, offset, offset + size, offset + size)
        }
    }

    override fun onDraw(canvas: Canvas) {
        icon?.draw(canvas)
    }
}

internal fun StudioUi.composerField() = field("Ask about this project…").apply {
    background = null
    textSize = 14.5f
    setHintTextColor(p.quiet)
    setPadding(dp(2), dp(4), dp(2), dp(6))
    gravity = Gravity.TOP or Gravity.START
    textAlignment = View.TEXT_ALIGNMENT_TEXT_START
    textDirection = View.TEXT_DIRECTION_FIRST_STRONG_LTR
    inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_MULTI_LINE or
        InputType.TYPE_TEXT_FLAG_CAP_SENTENCES
    minHeight = dp(56)
    maxHeight = dp(168)
    setLineSpacing(textSize * 1.5f - paint.fontSpacing, 1f)
}

internal fun StudioUi.composerPanel(input: EditText, notice: View, retry: View,
                                    picker: ChatModelButton, submit: ComposerAction, tools: ComposerTools? = null): View {
    input.setOnKeyListener { _, key, event ->
        if (event.isShiftPressed || event.flags and KeyEvent.FLAG_SOFT_KEYBOARD != 0 ||
            BaseInputConnection.getComposingSpanStart(input.text) >= 0) return@setOnKeyListener false
        val action = when {
            key == KeyEvent.KEYCODE_SLASH && (event.isMetaPressed || event.isCtrlPressed) && !event.isAltPressed -> picker
            key == KeyEvent.KEYCODE_ENTER || key == KeyEvent.KEYCODE_NUMPAD_ENTER ->
                submit.takeIf { it.isEnabled && it.text == "Send" }
            else -> return@setOnKeyListener false
        }
        if (event.action == KeyEvent.ACTION_DOWN && event.repeatCount == 0 && action?.isEnabled == true)
            action.performClick()
        true
    }
    val card = column().apply {
        layoutDirection = View.LAYOUT_DIRECTION_LTR
        setPadding(dp(13), dp(10), dp(1), dp(1))
        background = surface(p.elevated, 12, p.bezel)
        elevation = dp(2).toFloat()
        val focus = View.OnFocusChangeListener { _, focused ->
            background = surface(p.elevated, 12, if (focused) p.fieldLine else p.bezel)
            elevation = dp(if (focused) 4 else 2).toFloat()
        }
        listOf(input, picker, submit, retry).forEach { it.onFocusChangeListener = focus }
        if (tools != null) addView(tools.tray, FULL, WRAP)
        addView(input, LinearLayout.LayoutParams(FULL, WRAP).apply { rightMargin = dp(8) })
        addView(row().apply {
            fill(notice)
            addView(retry)
        }, LinearLayout.LayoutParams(FULL, WRAP).apply { rightMargin = dp(8) })
        addView(row().apply {
            if (tools != null) addView(tools.clip)
            fill(FrameLayout(ctx).apply { addView(picker, WRAP, dp(48)) })
            if (tools != null) { addView(tools.settings); addView(tools.mic) }
            addView(submit, dp(48), dp(48))
        }, LinearLayout.LayoutParams(FULL, dp(48)).apply { topMargin = -dp(2); if (tools != null) leftMargin = -dp(5) })
    }
    return object : FrameLayout(ctx) {
        private val topPad = dp(6)
        private val bottomPad = dp(12)
        private val minSide = dp(16)
        private val maxContent = dp(720)

        init {
            setPadding(minSide, topPad, minSide, bottomPad)
        }

        override fun onMeasure(widthMeasureSpec: Int, heightMeasureSpec: Int) {
            val avail = MeasureSpec.getSize(widthMeasureSpec)
            val side = maxOf(minSide, (avail - maxContent) / 2)
            val childWidth = (avail - side * 2).coerceAtLeast(0)
            card.measure(
                MeasureSpec.makeMeasureSpec(childWidth, MeasureSpec.EXACTLY),
                MeasureSpec.makeMeasureSpec(MeasureSpec.getSize(heightMeasureSpec), MeasureSpec.UNSPECIFIED)
            )
            setMeasuredDimension(avail, card.measuredHeight + topPad + bottomPad)
        }

        override fun onLayout(changed: Boolean, left: Int, top: Int, right: Int, bottom: Int) {
            val side = ((right - left) - card.measuredWidth) / 2
            card.layout(side, topPad, side + card.measuredWidth, topPad + card.measuredHeight)
        }
    }.apply {
        addView(card, FrameLayout.LayoutParams(FULL, WRAP, Gravity.CENTER_HORIZONTAL))
    }
}
