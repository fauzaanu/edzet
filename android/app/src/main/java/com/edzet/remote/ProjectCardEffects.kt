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

internal class ProjectCardGlow(private val density: Float, private val palette: Palette, private val fill: Int) : Drawable() {
    private val paint = Paint(Paint.ANTI_ALIAS_FLAG)
    private val area = RectF()
    private val radius = 9 * density
    private var rim: Shader? = null

    override fun onBoundsChange(bounds: Rect) {
        area.set(bounds)
        area.inset(density, density)
        val half = (area.width() * .866f + area.height() * .5f) / 2
        if (half <= 0f) return
        val dx = half * .866f
        val dy = half * .5f
        rim = android.graphics.LinearGradient(area.centerX() - dx, area.centerY() - dy,
            area.centerX() + dx, area.centerY() + dy,
            intArrayOf(palette.aiLime, palette.aiGreen, palette.aiTeal, palette.aiLime),
            floatArrayOf(0f, .35f, .65f, 1f), Shader.TileMode.CLAMP)
    }

    override fun draw(canvas: Canvas) {
        paint.shader = null
        paint.style = Paint.Style.FILL
        paint.color = androidx.core.graphics.ColorUtils.compositeColors(
            androidx.core.graphics.ColorUtils.setAlphaComponent(palette.aiHalo, 18), fill)
        canvas.drawRoundRect(area, radius, radius, paint)
        paint.style = Paint.Style.STROKE
        paint.color = Color.WHITE
        paint.strokeWidth = density * 1.5f
        paint.shader = rim
        canvas.drawRoundRect(area, radius, radius, paint)
    }

    override fun setAlpha(alpha: Int) = Unit
    override fun setColorFilter(colorFilter: ColorFilter?) = Unit
    @Deprecated("Deprecated in Android")
    override fun getOpacity() = android.graphics.PixelFormat.TRANSLUCENT
}
