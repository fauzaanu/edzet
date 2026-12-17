package com.edzet.remote

import android.content.Context
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.LinearGradient
import android.graphics.Path
import android.graphics.Paint
import android.graphics.Shader
import android.graphics.Typeface
import android.text.Layout
import android.text.StaticLayout
import android.text.TextPaint
import android.view.View
import android.view.ViewGroup.LayoutParams.MATCH_PARENT
import android.view.ViewGroup.LayoutParams.WRAP_CONTENT
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.FrameLayout
import android.widget.TextView
import org.json.JSONArray
import org.json.JSONObject
import kotlin.math.roundToInt

internal fun previewView(context: Context, doc: Document, reply: JSONObject): View =
    Preview(context).render(doc, reply)

private fun JSONObject.color(key: String, fallback: Int): Int {
    val raw = optString(key)
    if (raw.length != 7 || raw[0] != '#') return fallback
    return raw.drop(1).toIntOrNull(16)?.or(0xff000000.toInt()) ?: fallback
}

private fun JSONObject.style(): Int =
    (if (optBoolean("bold")) Typeface.BOLD else 0) or
        (if (optBoolean("italic")) Typeface.ITALIC else 0)

private class Preview(private val context: Context) {
    private val palette = Palette(context)
    private fun dp(n: Int) = (context.resources.displayMetrics.density * n).roundToInt()

    private fun column() = LinearLayout(context).apply { orientation = LinearLayout.VERTICAL }

    private fun textView(value: CharSequence, size: Int, color: Int = palette.ink) =
        TextView(context).apply {
            text = value
            textSize = size.toFloat()
            setTextColor(color)
            textDirection = View.TEXT_DIRECTION_FIRST_STRONG
            textAlignment = View.TEXT_ALIGNMENT_TEXT_START
        }

    private fun LinearLayout.card(content: View) {
        val panel = object : FrameLayout(context) {
            private val radius = dp(9).toFloat()
            // clipToOutline is hardware-only. Keep child fills inside the
            // card on software canvases, including Android view captures.
            private val mask = Path()
            override fun onSizeChanged(w: Int, h: Int, oldw: Int, oldh: Int) {
                super.onSizeChanged(w, h, oldw, oldh)
                mask.reset()
                mask.addRoundRect(0f, 0f, w.toFloat(), h.toFloat(), radius, radius, Path.Direction.CW)
            }
            override fun dispatchDraw(canvas: Canvas) {
                canvas.save()
                canvas.clipPath(mask)
                super.dispatchDraw(canvas)
                canvas.restore()
            }
        }.apply {
            background = StudioUi(context).surface(palette.paper, 9, palette.line)
            addView(content, MATCH_PARENT, WRAP_CONTENT)
        }
        addView(panel, LinearLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT).apply { bottomMargin = dp(8) })
    }

    fun render(doc: Document, reply: JSONObject): View {
        val body = column()
        when (reply.optString("format")) {
            "browser" -> return browserTrail(context, reply.getJSONArray("nodes"))
            "document" -> body.card(
                EdzetMarkdownReader(context, reply.optInt("dialect") == 2)
                    .document(reply.optJSONArray("blocks") ?: JSONArray())
            )
            "slides" -> {
                val slides = reply.optJSONArray("slides") ?: JSONArray()
                if (slides.length() > 0) {
                    return SlidePreview(context, slides, reply.optBoolean("truncated"))
                }
            }
            "sheets" -> return workbookPreviewView(context, reply).apply { contentDescription = doc.title }
        }
        if (body.childCount == 0) body.addView(caption("No saved content"))
        if (reply.optBoolean("truncated")) body.addView(caption("Showing part of this file"))
        return ScrollView(context).apply {
            contentDescription = doc.title
            addView(body, MATCH_PARENT, WRAP_CONTENT)
        }
    }

    private fun caption(label: String) = textView(label, 14, palette.muted).apply {
        typeface = Typeface.create("sans-serif-medium", Typeface.NORMAL)
        setPadding(dp(4), dp(4), dp(4), dp(8))
    }


}

// The desktop resolves theme roles, slide masters and slot geometry. Paint at
// the deck's coordinate scale so a phone never has to interpret slide Markdown.
internal class Slide(slide: JSONObject) {
    val units = slide.optInt("width", 1280).coerceIn(960, 1280)
    private val paint = Paint(Paint.ANTI_ALIAS_FLAG)
    private val parts = slide.optJSONArray("elements") ?: JSONArray()
    private val layouts = (0 until parts.length()).map { index ->
        val part = parts.getJSONObject(index)
        val text = part.optString("text")
        if (text.isEmpty()) return@map null
        val font = TextPaint(Paint.ANTI_ALIAS_FLAG or Paint.SUBPIXEL_TEXT_FLAG).apply {
            typeface = Typeface.create(Typeface.DEFAULT, part.style())
            textSize = part.optInt("size").takeIf { it > 0 }?.coerceIn(8, 200)?.toFloat() ?: 22f
            color = part.color("color", Color.BLACK)
        }
        val align = when (part.optString("align")) {
            "center" -> Layout.Alignment.ALIGN_CENTER
            "end" -> Layout.Alignment.ALIGN_OPPOSITE
            else -> Layout.Alignment.ALIGN_NORMAL
        }
        val boxWidth = (part.optInt("w") - .7f * font.textSize).roundToInt().coerceIn(1, 2560)
        // The simplified payload flattens paragraph styles but keeps hard breaks.
        val rtl = android.text.TextDirectionHeuristics.FIRSTSTRONG_LTR.isRtl(text, 0, text.length)
        val leading = font.textSize * (if (rtl) 1.65f else 1.48f) - font.fontSpacing
        StaticLayout.Builder.obtain(text, 0, text.length, font, boxWidth)
            .setAlignment(align).setIncludePad(false).setLineSpacing(leading, 1f)
            .setJustificationMode(if (part.optString("align") == "justify")
                Layout.JUSTIFICATION_MODE_INTER_WORD else Layout.JUSTIFICATION_MODE_NONE)
            .build()
    }
    private val backgroundPaint = Paint().apply {
        color = slide.color("background", Color.WHITE)
        if (slide.has("endColor")) {
            // CSS 135deg projects the opposite corners onto a diagonal axis.
            val offset = (units - 720) / 4f
            shader = LinearGradient(offset, -offset, units - offset, 720f + offset,
                color, slide.color("endColor", color), Shader.TileMode.CLAMP)
        }
    }
    val description = layouts.filterNotNull().joinToString("\n") { it.text }.trim()

    fun draw(canvas: Canvas, width: Int) {
        val scale = width.toFloat() / units
        canvas.save()
        canvas.scale(scale, scale)
        canvas.drawRect(0f, 0f, units.toFloat(), 720f, backgroundPaint)
        layouts.forEachIndexed { index, layout ->
            val part = parts.getJSONObject(index)
            val w = part.optDouble("w", 0.0).toFloat().coerceIn(1f, 2560f)
            val h = part.optDouble("h", 0.0).toFloat().coerceIn(1f, 1440f)
            canvas.save()
            canvas.translate(part.optDouble("x", 0.0).toFloat(), part.optDouble("y", 0.0).toFloat())
            canvas.clipRect(0f, 0f, w, h)
            paint.color = part.color("fill", Color.TRANSPARENT)
            when (part.optString("shape")) {
                "ellipse" -> canvas.drawOval(0f, 0f, w, h, paint)
                "roundRect" -> canvas.drawRoundRect(0f, 0f, w, h, 18f, 18f, paint)
                else -> canvas.drawRect(0f, 0f, w, h, paint)
            }
            if (layout != null) {
                val size = layout.paint.textSize
                canvas.translate(.35f * size, .2f * size + layout.spacingAdd / 2)
                layout.draw(canvas)
            }
            canvas.restore()
        }
        canvas.restore()
    }
}
