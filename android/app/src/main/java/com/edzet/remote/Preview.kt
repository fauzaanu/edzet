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
import android.text.SpannableStringBuilder
import android.text.Spanned
import android.text.StaticLayout
import android.text.TextPaint
import android.text.style.StrikethroughSpan
import android.text.style.StyleSpan
import android.text.style.TypefaceSpan
import android.view.Gravity
import android.view.View
import android.view.ViewGroup.LayoutParams.MATCH_PARENT
import android.view.ViewGroup.LayoutParams.WRAP_CONTENT
import android.widget.HorizontalScrollView
import android.widget.LinearLayout
import android.widget.ScrollView
import com.google.android.material.card.MaterialCardView
import com.google.android.material.textview.MaterialTextView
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
        MaterialTextView(context).apply {
            text = value
            textSize = size.toFloat()
            setTextColor(color)
            textDirection = View.TEXT_DIRECTION_FIRST_STRONG
            textAlignment = View.TEXT_ALIGNMENT_TEXT_START
        }

    private fun LinearLayout.card(content: View) {
        val panel = object : MaterialCardView(context) {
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
            radius = dp(16).toFloat()
            cardElevation = 0f
            setCardBackgroundColor(palette.paper)
            strokeColor = palette.line
            strokeWidth = dp(1)
            addView(content, MATCH_PARENT, WRAP_CONTENT)
        }
        addView(panel, LinearLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT).apply { bottomMargin = dp(16) })
    }

    fun render(doc: Document, reply: JSONObject): View {
        val body = column()
        when (reply.optString("format")) {
            "browser" -> {
                val nodes = reply.getJSONArray("nodes")
                body.addView(caption("Trail"))
                if (nodes.length() == 0) body.addView(caption("No pages yet"))
                for (i in 0 until nodes.length()) {
                    val node = nodes.getJSONObject(i)
                    val parent = node.optInt("parent")
                    val active = node.optBoolean("active")
                    body.card(column().apply {
                        setPadding(dp(16), dp(12), dp(16), dp(14))
                        val label = buildString {
                            append("Page ${i + 1}")
                            if (parent > 0) append("  ·  From page $parent")
                            if (active) append("  ·  Active")
                        }
                        addView(textView(label, 12, if (active) palette.accent else palette.muted))
                        addView(textView(node.getString("title"), 17, palette.ink))
                    })
                }
            }
            "document" -> body.card(document(reply.optJSONArray("blocks") ?: JSONArray()))
            "slides" -> {
                val slides = reply.optJSONArray("slides") ?: JSONArray()
                for (i in 0 until slides.length()) {
                    body.addView(caption("Slide ${i + 1} of ${slides.length()}"))
                    body.card(Slide(context, slides.getJSONObject(i)))
                }
            }
            "sheets" -> {
                val sheets = reply.optJSONArray("sheets") ?: JSONArray()
                for (i in 0 until sheets.length()) {
                    val sheet = sheets.getJSONObject(i)
                    body.addView(caption(sheet.getString("name")))
                    val rows = sheet.optJSONArray("rows") ?: JSONArray()
                    body.card(grid(rows, addresses = true, rtl = sheet.optBoolean("rtl")))
                }
            }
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

    private fun document(blocks: JSONArray): View {
        val page = column().apply { setPadding(dp(20), dp(18), dp(20), dp(22)) }
        if (blocks.length() == 0) page.addView(caption("No saved text"))
        for (i in 0 until blocks.length()) {
            val block = blocks.getJSONObject(i)
            val kind = block.getString("kind")
            val view = when (kind) {
                "table" -> grid(block.getJSONArray("rows"), addresses = false, rtl = false)
                "rule" -> View(context).apply { setBackgroundColor(palette.line) }
                else -> paragraph(block, kind)
            }
            page.addView(view, LinearLayout.LayoutParams(MATCH_PARENT, if (kind == "rule") dp(1) else WRAP_CONTENT).apply {
                topMargin = if (i == 0) 0 else dp(if (kind == "heading") 20 else 12)
            })
        }
        return page
    }

    private fun paragraph(block: JSONObject, kind: String): View {
        val text = SpannableStringBuilder()
        val runs = block.optJSONArray("runs") ?: JSONArray()
        for (i in 0 until runs.length()) {
            val run = runs.getJSONObject(i)
            val start = text.length
            text.append(run.getString("text"))
            fun span(value: Any) = text.setSpan(value, start, text.length, Spanned.SPAN_EXCLUSIVE_EXCLUSIVE)
            if (run.style() != Typeface.NORMAL) span(StyleSpan(run.style()))
            if (run.optBoolean("strike")) span(StrikethroughSpan())
            if (run.optBoolean("code")) span(TypefaceSpan("monospace"))
        }
        val size = when (kind) {
            "heading" -> when (block.optInt("level")) { 1 -> 26; 2 -> 22; else -> 19 }
            "code" -> 14
            else -> 17
        }
        return textView(text, size).apply {
            setLineSpacing(dp(4).toFloat(), 1f)
            setTextIsSelectable(true)
            if (kind == "heading") {
                typeface = Typeface.create("sans-serif-medium", Typeface.NORMAL)
                isAccessibilityHeading = true
            }
            when (block.optString("align")) {
                "center" -> textAlignment = View.TEXT_ALIGNMENT_CENTER
                "end" -> textAlignment = View.TEXT_ALIGNMENT_TEXT_END
            }
            if (kind in listOf("quote", "code", "image")) {
                setPadding(dp(12), dp(10), dp(12), dp(10))
                setBackgroundColor(if (kind == "quote") palette.tint else palette.container)
                if (kind == "quote") setTextColor(palette.onTint)
            }
        }
    }

    // Cells contain the desktop evaluator's display values only. A shared
    // row height and fixed column widths keep wrapped cells aligned.
    private fun grid(rows: JSONArray, addresses: Boolean, rtl: Boolean): View {
        val table = column().apply {
            setBackgroundColor(palette.line)
            if (rtl) layoutDirection = View.LAYOUT_DIRECTION_RTL
        }
        val first = if (addresses) -1 else 0
        val cols = (0 until rows.length()).maxOfOrNull { rows.getJSONArray(it).length() } ?: 0
        if (cols == 0) return caption("No saved cells").apply { setPadding(dp(16), dp(16), dp(16), dp(16)) }
        for (r in first until rows.length()) {
            val row = LinearLayout(context).apply { orientation = LinearLayout.HORIZONTAL }
            for (c in first until cols) {
                val index = r < 0 || c < 0
                val cell = rows.optJSONArray(r)?.optJSONObject(c) ?: JSONObject()
                val value = when {
                    r < 0 && c < 0 -> ""
                    r < 0 -> ('A' + c).toString()
                    c < 0 -> (r + 1).toString()
                    else -> cell.optString("text")
                }
                val header = index || r == 0
                val fill = cell.color("fill", if (header) palette.container else palette.paper)
                val ink = cell.color("color", if (Color.luminance(fill) < .35f) Color.WHITE else Color.rgb(25, 34, 53))
                val view = textView(value, if (index) 12 else 14, ink).apply {
                    setBackgroundColor(fill)
                    setPadding(dp(8), dp(7), dp(8), dp(7))
                    minHeight = dp(if (index) 32 else 40)
                    textAlignment = View.TEXT_ALIGNMENT_GRAVITY
                    gravity = Gravity.CENTER_VERTICAL or when {
                        index || cell.optString("align") == "center" -> Gravity.CENTER_HORIZONTAL
                        cell.optString("align") == "right" || value.toDoubleOrNull() != null -> Gravity.RIGHT
                        cell.optString("align") == "left" -> Gravity.LEFT
                        else -> Gravity.START
                    }
                    setTypeface(Typeface.DEFAULT, if (header) Typeface.BOLD else cell.style())
                }
                row.addView(view, LinearLayout.LayoutParams(dp(if (c < 0) 36 else 112), MATCH_PARENT).apply {
                    if (c >= 0) weight = 1f
                    marginEnd = 1
                })
            }
            table.addView(row, LinearLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT).apply { bottomMargin = 1 })
        }
        return HorizontalScrollView(context).apply {
            isFillViewport = true
            if (rtl) layoutDirection = View.LAYOUT_DIRECTION_RTL
            addView(table)
        }
    }
}

// The desktop resolves theme roles, slide masters and slot geometry. Paint at
// the deck's coordinate scale so a phone never has to interpret slide Markdown.
private class Slide(context: Context, slide: JSONObject) : View(context) {
    private val units = slide.getInt("width").coerceIn(960, 1280)
    private val paint = Paint(Paint.ANTI_ALIAS_FLAG)
    private val parts = slide.optJSONArray("elements") ?: JSONArray()
    private val layouts = (0 until parts.length()).map { index ->
        val part = parts.getJSONObject(index)
        val text = part.optString("text")
        val font = TextPaint(Paint.ANTI_ALIAS_FLAG).apply {
            typeface = Typeface.create(Typeface.DEFAULT, part.style())
            textSize = part.optInt("size").takeIf { it > 0 }?.coerceIn(8, 200)?.toFloat() ?: 32f
            color = part.color("color", Color.BLACK)
        }
        val align = when (part.optString("align")) {
            "center" -> Layout.Alignment.ALIGN_CENTER
            "end" -> Layout.Alignment.ALIGN_OPPOSITE
            else -> Layout.Alignment.ALIGN_NORMAL
        }
        val boxWidth = part.optInt("w").coerceIn(1, 2560)
        // On a narrow phone, a sparse title/content slide has room for
        // larger type. Keep authored sizes on dense or graphical layouts.
        if (parts.length() <= 2 && text.isNotEmpty() && text.length <= 140) {
            val size = font.textSize
            font.textSize = (size * 1.75f).coerceAtMost(76f).coerceAtLeast(size)
            val lines = text.lines()
            if (lines.any { font.measureText(it) > boxWidth } ||
                lines.size * font.fontSpacing > part.optInt("h")) font.textSize = size
        }
        StaticLayout.Builder.obtain(text, 0, text.length, font, boxWidth)
            .setAlignment(align).setIncludePad(false).build()
    }
    private val backgroundPaint = Paint().apply {
        color = slide.color("background", Color.WHITE)
        if (slide.has("endColor")) {
            shader = LinearGradient(0f, 0f, units.toFloat(), 720f,
                color, slide.color("endColor", color), Shader.TileMode.CLAMP)
        }
    }

    init {
        contentDescription = layouts.joinToString("\n") { it.text }.trim()
    }

    override fun onMeasure(widthMeasureSpec: Int, heightMeasureSpec: Int) {
        val width = MeasureSpec.getSize(widthMeasureSpec)
        setMeasuredDimension(width, width * 720 / units)
    }

    override fun onDraw(canvas: Canvas) {
        val scale = width.toFloat() / units
        canvas.scale(scale, scale)
        canvas.drawRect(0f, 0f, units.toFloat(), 720f, backgroundPaint)
        layouts.forEachIndexed { index, layout ->
            val part = parts.getJSONObject(index)
            val w = part.optInt("w").coerceIn(1, 2560).toFloat()
            val h = part.optInt("h").coerceIn(1, 1440).toFloat()
            canvas.save()
            canvas.translate(part.optInt("x").toFloat(), part.optInt("y").toFloat())
            canvas.clipRect(0f, 0f, w, h)
            paint.color = part.color("fill", Color.TRANSPARENT)
            when (part.optString("shape")) {
                "ellipse" -> canvas.drawOval(0f, 0f, w, h, paint)
                "roundRect" -> canvas.drawRoundRect(0f, 0f, w, h, 20f, 20f, paint)
                else -> canvas.drawRect(0f, 0f, w, h, paint)
            }
            if (layout.text.isNotEmpty()) layout.draw(canvas)
            canvas.restore()
        }
    }
}
