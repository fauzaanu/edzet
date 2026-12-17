package com.edzet.remote

import android.content.Context
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Paint
import android.graphics.Path
import android.graphics.Typeface
import android.view.Gravity
import android.view.KeyEvent
import android.view.View
import android.widget.FrameLayout
import android.widget.LinearLayout
import android.widget.ScrollView
import androidx.core.graphics.ColorUtils
import org.json.JSONArray
import kotlin.math.min
import kotlin.math.roundToInt

/** Read-only counterpart of PresentationWorkspace. Both views share resolved layouts. */
internal class SlidePreview(context: Context, slides: JSONArray, truncated: Boolean) : LinearLayout(context) {
    private val ui = StudioUi(context)
    private val deck = List(slides.length()) { Slide(slides.getJSONObject(it)) }
    private val pane = ui.column()
    private val strip = ui.column()
    private val scroll = ScrollView(context)
    private val canvasView = SlideImage(context, deck.first())
    private val stage = object : FrameLayout(context) {
        private val shadow = Paint().apply {
            color = ui.p.line
            setShadowLayer(ui.dp(10).toFloat(), 0f, ui.dp(5).toFloat(),
                if (ui.p.dark) 0x66000000 else 0x33101828)
        }

        override fun onDraw(canvas: Canvas) {
            val edge = ui.dp(1).toFloat()
            canvas.drawRect(canvasView.left - edge, canvasView.top - edge,
                canvasView.right + edge, canvasView.bottom + edge, shadow)
        }
    }
    private val solid = context.getColor(R.color.solid)
    private var current = 0

    init {
        layoutDirection = LAYOUT_DIRECTION_LTR
        orientation = HORIZONTAL
        setBackgroundColor(ui.p.canvas)
        pane.addView(ui.text(if (deck.size == 1) "1 slide" else "${deck.size} slides",
            TypeScale.BodySmall, ui.p.muted).apply {
            setPadding(ui.dp(10), ui.dp(8), ui.dp(6), ui.dp(8))
        })
        pane.addView(View(context).apply { setBackgroundColor(ui.p.line) }, FULL, ui.dp(1))
        strip.setPadding(ui.dp(5), ui.dp(9), ui.dp(6), ui.dp(19))
        deck.forEachIndexed { index, slide ->
            val option = ui.row().apply {
                gravity = Gravity.TOP
                minimumHeight = ui.dp(48)
                setPadding(0, ui.dp(3), ui.dp(4), ui.dp(3))
                contentDescription = "Slide ${index + 1} of ${deck.size}"
                isFocusable = true
                foreground = ui.feedback()
                setOnClickListener { select(index) }
                addView(ui.text("${index + 1}", TypeScale.BodySmall).apply {
                    textAlignment = TEXT_ALIGNMENT_GRAVITY
                    gravity = Gravity.END
                    setPadding(0, ui.dp(2), ui.dp(5), 0)
                    importantForAccessibility = IMPORTANT_FOR_ACCESSIBILITY_NO
                }, ui.dp(26), WRAP)
                // Reserve the 2dp outline outside the 28dp gutter and slide bounds.
                addView(SlideImage(context, slide, ui.dp(2)), FULL, WRAP)
            }
            strip.addView(option, LayoutParams(FULL, WRAP).apply { bottomMargin = ui.dp(4) })
        }
        scroll.addView(strip, FULL, WRAP)
        pane.addView(scroll, LayoutParams(FULL, 0, 1f))
        if (truncated) pane.addView(ui.text("Showing part of this file", TypeScale.BodySmall, ui.p.muted).apply {
            setPadding(ui.dp(10), ui.dp(6), ui.dp(6), ui.dp(6))
        })
        addView(pane, ui.dp(124), FULL)
        addView(View(context).apply { setBackgroundColor(ui.p.line) }, ui.dp(1), FULL)
        stage.setBackgroundColor(if (ui.p.dark) 0xff141518.toInt() else 0xffebedf2.toInt())
        stage.setWillNotDraw(false)
        canvasView.accessibilityLiveRegion = ACCESSIBILITY_LIVE_REGION_POLITE
        stage.addView(canvasView, FrameLayout.LayoutParams(WRAP, WRAP, Gravity.CENTER))
        addView(stage, LayoutParams(0, FULL, 1f))
        select(0)
    }

    override fun onMeasure(widthMeasureSpec: Int, heightMeasureSpec: Int) {
        val width = MeasureSpec.getSize(widthMeasureSpec)
        val rail = if (width <= ui.dp(440)) ui.dp(124)
            else (width * .23f).roundToInt().coerceIn(ui.dp(152), ui.dp(194))
        pane.layoutParams.width = rail - ui.dp(1)
        val inset = ui.dp(if (width <= ui.dp(560)) 10 else 18)
        stage.setPadding(inset, inset, inset, inset)
        super.onMeasure(widthMeasureSpec, heightMeasureSpec)
    }

    private fun select(index: Int) {
        current = index.coerceIn(deck.indices)
        deck.indices.forEach { i ->
            val option = strip.getChildAt(i) as LinearLayout
            val selected = current == i
            option.isSelected = selected
            option.background = if (selected) ui.surface(ColorUtils.setAlphaComponent(solid, 26), 6) else null
            val number = option.getChildAt(0) as android.widget.TextView
            number.setTextColor(if (selected) ui.p.accent else ui.p.muted)
            number.typeface = Typeface.create(Typeface.DEFAULT, if (selected) 600 else 400, false)
            option.getChildAt(1).background = if (selected) ui.surface(solid, 5)
                else android.graphics.drawable.InsetDrawable(ui.surface(ui.p.line, 4), ui.dp(1))
        }
        val option = strip.getChildAt(current)
        if (option.top < scroll.scrollY) scroll.scrollTo(0, option.top - ui.dp(10))
        else if (option.bottom > scroll.scrollY + scroll.height)
            scroll.scrollTo(0, option.bottom - scroll.height + ui.dp(10))
        canvasView.slide = deck[current]
        canvasView.contentDescription = "${option.contentDescription}\n${deck[current].description}".trim()
        canvasView.requestLayout()
        canvasView.invalidate()
    }

    override fun dispatchKeyEvent(event: KeyEvent): Boolean {
        if (event.action == KeyEvent.ACTION_DOWN && event.hasNoModifiers()) {
            val target = when (event.keyCode) {
                KeyEvent.KEYCODE_DPAD_LEFT, KeyEvent.KEYCODE_DPAD_UP, KeyEvent.KEYCODE_PAGE_UP -> current - 1
                KeyEvent.KEYCODE_DPAD_RIGHT, KeyEvent.KEYCODE_DPAD_DOWN, KeyEvent.KEYCODE_PAGE_DOWN -> current + 1
                KeyEvent.KEYCODE_MOVE_HOME -> 0
                KeyEvent.KEYCODE_MOVE_END -> deck.lastIndex
                else -> return super.dispatchKeyEvent(event)
            }
            select(target)
            strip.getChildAt(current).requestFocus()
            return true
        }
        return super.dispatchKeyEvent(event)
    }

    private class SlideImage(context: Context, var slide: Slide, private val ring: Int = 0) : View(context) {
        private val mask = Path()

        override fun onSizeChanged(w: Int, h: Int, oldw: Int, oldh: Int) {
            val radius = resources.displayMetrics.density * 3
            mask.reset()
            mask.addRoundRect(ring.toFloat(), ring.toFloat(), (w - ring).toFloat(), (h - ring).toFloat(),
                radius, radius, Path.Direction.CW)
        }

        override fun onMeasure(widthMeasureSpec: Int, heightMeasureSpec: Int) {
            val maxWidth = MeasureSpec.getSize(widthMeasureSpec)
            val width = if (MeasureSpec.getMode(heightMeasureSpec) == MeasureSpec.UNSPECIFIED) maxWidth
                else min(maxWidth, (MeasureSpec.getSize(heightMeasureSpec) * slide.units / 720f).roundToInt())
            setMeasuredDimension(width, ((width - 2 * ring) * 720f / slide.units).roundToInt() + 2 * ring)
        }

        override fun onDraw(canvas: Canvas) {
            canvas.save()
            if (ring > 0) {
                canvas.clipPath(mask)
                canvas.translate(ring.toFloat(), ring.toFloat())
            }
            slide.draw(canvas, width - 2 * ring)
            canvas.restore()
        }
    }
}
