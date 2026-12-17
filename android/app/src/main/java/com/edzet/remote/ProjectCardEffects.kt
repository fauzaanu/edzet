package com.edzet.remote

import android.content.Context
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.ColorFilter
import android.graphics.Matrix
import android.graphics.Paint
import android.graphics.RadialGradient
import android.graphics.Rect
import android.graphics.RectF
import android.graphics.Shader
import android.graphics.drawable.Drawable
import android.view.MotionEvent
import android.view.TouchDelegate
import android.view.View
import android.widget.LinearLayout

/** Extend compact desktop actions into the surrounding padding. Nearest centre wins overlaps. */
internal class ProjectCardActions(context: Context) : LinearLayout(context) {
    var actions = emptyList<View>()
    private val hit = Rect()
    private val radius = (24 * resources.displayMetrics.density).toInt()
    private var delegate: TouchDelegate? = null

    override fun dispatchTouchEvent(event: MotionEvent): Boolean {
        if (event.actionMasked == MotionEvent.ACTION_DOWN) {
            var best = Int.MAX_VALUE
            delegate = null
            for (action in actions) {
                if (!action.isShown || !action.isEnabled) continue
                action.getDrawingRect(hit)
                offsetDescendantRectToMyCoords(action, hit)
                val dx = event.x.toInt() - hit.centerX()
                val dy = event.y.toInt() - hit.centerY()
                hit.inset(minOf(0, hit.width() / 2 - radius), minOf(0, hit.height() / 2 - radius))
                val distance = dx * dx + dy * dy
                if (hit.contains(event.x.toInt(), event.y.toInt()) && distance < best) {
                    best = distance
                    delegate = TouchDelegate(Rect(hit), action)
                }
            }
        }
        val handled = delegate?.onTouchEvent(event) == true
        if (event.actionMasked == MotionEvent.ACTION_UP || event.actionMasked == MotionEvent.ACTION_CANCEL) delegate = null
        return handled || super.dispatchTouchEvent(event)
    }
}

/** Stationary inner glow from AIIndicator.svelte. Rebuild shaders only when the row changes size. */
internal class ProjectCardGlow(private val density: Float, private val fill: Int) : Drawable() {
    private val paint = Paint(Paint.ANTI_ALIAS_FLAG)
    private val area = RectF()
    private val radius = 10 * density
    private var lights = emptyList<Shader>()

    override fun onBoundsChange(bounds: Rect) {
        area.set(bounds)
        fun light(x: Float, y: Float, spread: Float, color: Int): Shader {
            val w = area.width() * 1.55f
            val h = area.height() * 1.30f
            return RadialGradient(0f, 0f, 1f, color, Color.TRANSPARENT, Shader.TileMode.CLAMP).apply {
                setLocalMatrix(Matrix().apply {
                    val r = spread * 1.4142f
                    setScale(w * maxOf(x, 1 - x) * r, h * maxOf(y, 1 - y) * r)
                    postTranslate(w * x + if (x > .5f) area.width() - w else 0f,
                        h * y + if (y > .5f) area.height() - h else 0f)
                })
            }
        }
        lights = listOf(light(.42f, 1.08f, .34f, 0x30b2f96b), light(.84f, 1.05f, .43f, 0x5238edd5),
            light(.14f, 0f, .44f, 0x5861f7b5))
    }

    override fun draw(canvas: Canvas) {
        paint.style = Paint.Style.FILL
        paint.color = fill
        canvas.drawRoundRect(area, radius, radius, paint)
        paint.color = Color.WHITE
        for (light in lights) {
            paint.shader = light
            canvas.drawRoundRect(area, radius, radius, paint)
        }
        paint.shader = null
        paint.style = Paint.Style.STROKE
        for (i in 0..10) {
            val inset = (i + .5f) * density
            area.inset(inset, inset)
            paint.strokeWidth = density
            paint.color = if (i == 0) 0x802bc990.toInt() else ((11 - i) * 4 shl 24) or 0x14ed96
            canvas.drawRoundRect(area, maxOf(0f, radius - inset), maxOf(0f, radius - inset), paint)
            area.inset(-inset, -inset)
        }
    }

    override fun setAlpha(alpha: Int) = Unit
    override fun setColorFilter(colorFilter: ColorFilter?) = Unit
    @Deprecated("Deprecated in Android")
    override fun getOpacity() = android.graphics.PixelFormat.TRANSLUCENT
}
