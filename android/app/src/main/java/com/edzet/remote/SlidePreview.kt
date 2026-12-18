package com.edzet.remote

import android.content.Context
import android.graphics.Canvas
import android.graphics.Paint
import android.graphics.Path
import android.graphics.Typeface
import android.graphics.drawable.InsetDrawable
import android.view.GestureDetector
import android.view.Gravity
import android.view.KeyEvent
import android.view.MotionEvent
import android.view.View
import android.widget.FrameLayout
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import androidx.core.graphics.ColorUtils
import org.json.JSONArray
import kotlin.math.abs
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
    private val solid = context.getColor(R.color.solid)
    private val selectedRowBg = ui.surface(ColorUtils.setAlphaComponent(solid, 26), 6)
    private val selectedRingBg = ui.surface(solid, 5)
    private val unselectedRingBg = InsetDrawable(ui.surface(ui.p.line, 4), ui.dp(1))
    private val boldTypeface = Typeface.create(Typeface.DEFAULT, 600, false)
    private val normalTypeface = Typeface.create(Typeface.DEFAULT, 400, false)
    private val swipe = GestureDetector(context, object : GestureDetector.SimpleOnGestureListener() {
        override fun onDown(e: MotionEvent) = true
        override fun onFling(e1: MotionEvent?, e2: MotionEvent, velocityX: Float, velocityY: Float): Boolean {
            if (e1 == null) return false
            val dx = e2.x - e1.x
            val dy = e2.y - e1.y
            val threshold = ui.dp(36)
            if (abs(dx) > abs(dy) && (abs(dx) > threshold || abs(velocityX) > 300f)) {
                select(if (dx < 0) current + 1 else current - 1)
                return true
            }
            return false
        }
    })
    private val stage = object : FrameLayout(context) {
        private val dropShadow = Paint().apply {
            color = if (ui.p.dark) 0x44000000 else 0x1a101828
        }
        private val borderPaint = Paint().apply {
            color = ui.p.line
            style = Paint.Style.STROKE
            strokeWidth = ui.dp(1).toFloat()
        }

        override fun onDraw(canvas: Canvas) {
            val drop = ui.dp(3).toFloat()
            val edge = ui.dp(1).toFloat()
            canvas.drawRect(
                canvasView.left.toFloat() + edge,
                canvasView.top.toFloat() + drop,
                canvasView.right.toFloat() + edge,
                canvasView.bottom.toFloat() + drop,
                dropShadow,
            )
            canvas.drawRect(
                canvasView.left - edge * 0.5f,
                canvasView.top - edge * 0.5f,
                canvasView.right + edge * 0.5f,
                canvasView.bottom + edge * 0.5f,
                borderPaint,
            )
        }

        override fun onTouchEvent(event: MotionEvent): Boolean {
            return swipe.onTouchEvent(event) || super.onTouchEvent(event)
        }
    }
    private val dividerView = View(context).apply { setBackgroundColor(ui.p.line) }
    private var current = -1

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
                addView(ui.text("${index + 1}", TypeScale.BodySmall, ui.p.muted).apply {
                    textAlignment = TEXT_ALIGNMENT_GRAVITY
                    gravity = Gravity.END
                    typeface = normalTypeface
                    setPadding(0, ui.dp(2), ui.dp(5), 0)
                    importantForAccessibility = IMPORTANT_FOR_ACCESSIBILITY_NO
                }, ui.dp(26), WRAP)
                // Reserve the 2dp outline outside the 28dp gutter and slide bounds.
                addView(SlideImage(context, slide, ui.dp(2)).apply {
                    background = unselectedRingBg
                }, FULL, WRAP)
            }
            strip.addView(option, LayoutParams(FULL, WRAP).apply { bottomMargin = ui.dp(4) })
        }
        scroll.addView(strip, FULL, WRAP)
        pane.addView(scroll, LayoutParams(FULL, 0, 1f))
        if (truncated) pane.addView(ui.text("Showing part of this file", TypeScale.BodySmall, ui.p.muted).apply {
            setPadding(ui.dp(10), ui.dp(6), ui.dp(6), ui.dp(6))
        })
        addView(pane, ui.dp(124), FULL)
        addView(dividerView, ui.dp(1), FULL)
        stage.setBackgroundColor(if (ui.p.dark) 0xff141518.toInt() else 0xffebedf2.toInt())
        stage.setWillNotDraw(false)
        val initialInset = ui.dp(if (context.resources.configuration.screenWidthDp <= 560) 10 else 18)
        stage.setPadding(initialInset, initialInset, initialInset, initialInset)
        canvasView.accessibilityLiveRegion = ACCESSIBILITY_LIVE_REGION_POLITE
        stage.addView(canvasView, FrameLayout.LayoutParams(WRAP, WRAP, Gravity.CENTER))
        addView(stage, LayoutParams(0, FULL, 1f))
        select(0)
    }

    override fun onMeasure(widthMeasureSpec: Int, heightMeasureSpec: Int) {
        val width = MeasureSpec.getSize(widthMeasureSpec)
        val height = MeasureSpec.getSize(heightMeasureSpec)
        val rail = if (width <= ui.dp(440)) ui.dp(124)
            else (width * .23f).roundToInt().coerceIn(ui.dp(152), ui.dp(194))
        val dividerW = ui.dp(1)
        val paneW = (rail - dividerW).coerceAtLeast(0)
        val stageW = (width - rail).coerceAtLeast(0)
        val inset = ui.dp(if (width <= ui.dp(560)) 10 else 18)
        if (stage.paddingLeft != inset) {
            stage.setPadding(inset, inset, inset, inset)
        }
        val hSpec = MeasureSpec.makeMeasureSpec(height, MeasureSpec.getMode(heightMeasureSpec))
        pane.measure(MeasureSpec.makeMeasureSpec(paneW, MeasureSpec.EXACTLY), hSpec)
        dividerView.measure(MeasureSpec.makeMeasureSpec(dividerW, MeasureSpec.EXACTLY), hSpec)
        stage.measure(MeasureSpec.makeMeasureSpec(stageW, MeasureSpec.EXACTLY), hSpec)
        setMeasuredDimension(width, height)
    }

    override fun onLayout(changed: Boolean, l: Int, t: Int, r: Int, b: Int) {
        val h = b - t
        val paneW = pane.measuredWidth
        val divW = dividerView.measuredWidth
        pane.layout(0, 0, paneW, h)
        dividerView.layout(paneW, 0, paneW + divW, h)
        stage.layout(paneW + divW, 0, r - l, h)
    }

    private fun styleOption(i: Int, selected: Boolean) {
        if (i !in 0 until strip.childCount) return
        val option = strip.getChildAt(i) as LinearLayout
        option.isSelected = selected
        option.background = if (selected) selectedRowBg else null
        val number = option.getChildAt(0) as TextView
        number.setTextColor(if (selected) ui.p.accent else ui.p.muted)
        number.typeface = if (selected) boldTypeface else normalTypeface
        option.getChildAt(1).background = if (selected) selectedRingBg else unselectedRingBg
    }

    private fun select(index: Int) {
        val next = index.coerceIn(deck.indices)
        val prev = current
        if (next == prev) return
        current = next
        if (prev >= 0) styleOption(prev, false)
        styleOption(current, true)
        val option = strip.getChildAt(current)
        if (option.top < scroll.scrollY) scroll.scrollTo(0, option.top - ui.dp(10))
        else if (option.bottom > scroll.scrollY + scroll.height)
            scroll.scrollTo(0, option.bottom - scroll.height + ui.dp(10))
        canvasView.slide = deck[current]
        canvasView.contentDescription = "${option.contentDescription}\n${deck[current].description}".trim()
        canvasView.requestLayout()
        canvasView.invalidate()
        stage.invalidate()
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
