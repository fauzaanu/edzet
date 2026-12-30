package com.edzet.remote

import android.content.Context
import android.graphics.Color
import android.graphics.Typeface
import android.text.SpannableStringBuilder
import android.text.Spanned
import android.text.style.*
import android.view.Gravity
import android.view.View
import android.view.ViewGroup.LayoutParams.MATCH_PARENT
import android.view.ViewGroup.LayoutParams.WRAP_CONTENT
import android.widget.HorizontalScrollView
import android.widget.LinearLayout
import android.widget.TextView
import androidx.core.graphics.ColorUtils
import org.json.JSONArray
import org.json.JSONObject

// Mirror the writing-preview rules in app.css. Source mode has no media
// transport. Render alt text and captions, never resolve src or href here.
internal class EdzetMarkdownReader(context: Context, private val rich: Boolean) : StudioUi(context) {
    private val bodySize = if (rich) EdzetUi.FS_16 else EdzetUi.FS_20

    fun document(blocks: JSONArray): View = column().apply {
        setPadding(dp(20), dp(18), dp(20), dp(22))
        val total = blocks.length()
        if (total == 0) {
            addView(note("No saved text"))
            return@apply
        }
        var previousList = false
        fun appendBlock(i: Int) {
            val block = blocks.getJSONObject(i)
            val kind = block.getString("kind")
            val level = block.optInt("listLevel")
            val gap = when {
                i == 0 -> 0
                level > 0 && previousList -> 4
                kind == "heading" -> if (rich) 18 else 26
                rich -> 8
                else -> 16
            }
            previousList = level > 0
            val caption = block.optString("caption")
            val content = when (kind) {
                "table" -> table(block)
                "rule" -> View(ctx).apply { setBackgroundColor(p.line) }
                else -> paragraph(block, kind)
            }
            val item = if (caption.isEmpty()) content else column().apply {
                if (kind == "table") addView(note(caption).apply {
                    gravity = Gravity.CENTER_HORIZONTAL
                    setTypeface(Typeface.DEFAULT, Typeface.ITALIC)
                }, MATCH_PARENT, WRAP_CONTENT)
                addView(content, MATCH_PARENT, WRAP_CONTENT)
                if (kind == "image") addView(note(caption))
            }
            addView(item, LinearLayout.LayoutParams(MATCH_PARENT, if (kind == "rule") dp(1) else WRAP_CONTENT).apply {
                topMargin = dp(gap)
            })
        }
        // Attach the first screen immediately; stream remaining blocks in chunks so large docs never freeze UI.
        val initial = if (total > 40) 30 else total
        for (i in 0 until initial) appendBlock(i)
        if (initial < total) {
            var nextIndex = initial
            val chunkPump = object : Runnable {
                override fun run() {
                    if (!isAttachedToWindow) return
                    val end = minOf(nextIndex + 30, total)
                    while (nextIndex < end) appendBlock(nextIndex++)
                    if (nextIndex < total) post(this)
                }
            }
            addOnAttachStateChangeListener(object : View.OnAttachStateChangeListener {
                override fun onViewAttachedToWindow(v: View) {
                    if (nextIndex < total) post(chunkPump)
                }
                override fun onViewDetachedFromWindow(v: View) {
                    removeCallbacks(chunkPump)
                }
            })
        }
    }

    private fun note(value: String) = TextView(ctx).apply {
        text = value
        textSize = EdzetUi.FS_14
        setTextColor(p.muted)
        textDirection = View.TEXT_DIRECTION_FIRST_STRONG
        textAlignment = View.TEXT_ALIGNMENT_TEXT_START
        setPadding(0, dp(4), 0, dp(4))
    }

    private fun size(block: JSONObject, kind: String): Float {
        block.points()?.let { return it }
        return when (kind) {
            "heading" -> {
                val scale = if (rich) floatArrayOf(26.67f, 21.33f, 18.67f, 17.33f, 16f, 16f)
                    else floatArrayOf(40f, 29f, 24f, 21f, 20f, 20f)
                scale[block.optInt("level").coerceIn(1, 6) - 1]
            }
            "code" -> bodySize * .85f
            "cell" -> if (rich) bodySize else bodySize * .875f
            else -> bodySize
        }
    }

    private fun paragraph(block: JSONObject, kind: String): View {
        val rtl = block.optBoolean("rtl")
        val marker = block.optString("marker")
        val heading = kind == "heading"
        val size = size(block, kind)
        val text = TextView(ctx).apply {
            textSize = size
            if (kind == "code" || kind == "math") literalText() else userText()
            if (kind == "math" || block.optString("align") in listOf("center", "right", "end", "left"))
                textAlignment = View.TEXT_ALIGNMENT_GRAVITY
            // The app keeps its chrome LTR. Mirror only the reading surface,
            // including in hosts without Android layout-direction support.
            val end = block.optString("align") in listOf("right", "end")
            gravity = Gravity.TOP or when {
                block.optString("align") == "center" || kind == "math" -> Gravity.CENTER_HORIZONTAL
                rtl != end -> Gravity.RIGHT
                else -> Gravity.LEFT
            }
            if (block.optString("align") == "justify") justificationMode = android.text.Layout.JUSTIFICATION_MODE_INTER_WORD
            val leading = when {
                heading && rtl -> 1.5
                heading -> if (block.optInt("level") == 1) 1.2 else 1.3
                kind == "code" -> 1.55
                rich || kind == "cell" -> 1.5
                else -> 1.85
            }
            val height = block.optDouble("lineHeight", leading).takeIf { it.isFinite() } ?: leading
            setLineHeight((textSize * height.coerceIn(1.0, 3.0)).toInt())
            includeFontPadding = false
            if (heading || block.optBoolean("header")) {
                typeface = Typeface.create(Typeface.DEFAULT, if (rich) 700 else 600, false)
                isAccessibilityHeading = heading
                if (heading && !rtl) letterSpacing = -.015f
            }
            val fill = block.rgb("fill") ?: if (kind == "code" || block.optBoolean("header")) p.container else p.paper
            val ink = if (kind == "quote" || kind == "image") p.muted else p.ink
            setTextColor(legible(ink, fill))
            text = runs(block, size, fill)
            setTextIsSelectable(true)
            when (kind) {
                "cell" -> {
                    setPadding(dp(12), dp(8), dp(12), dp(8))
                    setBackgroundColor(fill)
                }
                "code" -> {
                    setPadding(dp(18), dp(15), dp(18), dp(15))
                    background = surface(fill, 12)
                }
            }
        }
        val level = block.optInt("listLevel")
        if (kind != "quote" && level == 0) return text
        return row().apply {
            gravity = Gravity.TOP
            val body = LinearLayout.LayoutParams(0, WRAP_CONTENT, 1f)
            if (rtl) addView(text, body)
            val bar = View(ctx).apply { setBackgroundColor(p.fieldLine) }
            val barParams = LinearLayout.LayoutParams(dp(3), MATCH_PARENT).apply {
                if (rtl) leftMargin = dp(bodySize.toInt()) else rightMargin = dp(bodySize.toInt())
            }
            if (kind == "quote" && !rtl) addView(bar, barParams)
            if (level > 0) {
                val indent = dp(if (rich) 32 else 28)
                val inset = (level - 1).coerceAtMost(3) * indent
                setPadding(if (rtl) 0 else inset, 0, if (rtl) inset else 0, 0)
                addView(note(marker).apply {
                    textSize = size
                    includeFontPadding = false
                    setLineHeight(text.lineHeight)
                    textDirection = if (rtl) View.TEXT_DIRECTION_RTL else View.TEXT_DIRECTION_LTR
                    gravity = if (rtl) Gravity.LEFT else Gravity.RIGHT
                    setPadding(if (rtl) dp(7) else 0, 0, if (rtl) 0 else dp(7), 0)
                    minWidth = indent
                    maxWidth = dp(84)
                    if (marker == "☑") setTextColor(p.accent)
                })
            }
            if (kind == "quote" && rtl) addView(bar, barParams)
            if (!rtl) addView(text, body)
        }
    }

    private fun runs(block: JSONObject, size: Float, fill: Int): CharSequence {
        val runs = block.optJSONArray("runs") ?: return block.optString("text")
        val text = SpannableStringBuilder()
        for (i in (if (block.has("marker")) 1 else 0) until runs.length()) {
            val run = runs.getJSONObject(i)
            val isolate = when (run.optString("dir")) {
                "rtl" -> "\u2067"
                "ltr" -> "\u2066"
                else -> if (run.optBoolean("code")) "\u2066" else ""
            }
            text.append(isolate)
            val start = text.length
            text.append(run.optString("text"))
            fun span(value: Any) {
                if (text.length > start) text.setSpan(value, start, text.length, Spanned.SPAN_EXCLUSIVE_EXCLUSIVE)
            }
            if (run.optBoolean("bold")) span(StyleSpan(Typeface.BOLD))
            if (run.optBoolean("italic")) span(StyleSpan(Typeface.ITALIC))
            if (run.optBoolean("strike")) span(StrikethroughSpan())
            val link = run.has("href") && run.optString("kind") != "image"
            if (run.optBoolean("underline") || link ||
                run.optString("u") !in listOf("", "false", "none")) span(UnderlineSpan())
            val code = run.optBoolean("code")
            val bg = run.rgb("highlight") ?: run.rgb("bg") ?: when {
                run.optBoolean("highlight") -> ColorUtils.setAlphaComponent(p.warning, if (p.dark) 61 else 48)
                code -> p.container
                else -> null
            }
            if (bg != null) span(BackgroundColorSpan(bg))
            val color = run.rgb("color") ?: if (link) p.accent else null
            if (color != null || bg != null) span(ForegroundColorSpan(legible(color ?: p.ink,
                ColorUtils.compositeColors(bg ?: Color.TRANSPARENT, fill))))
            if (code) span(TypefaceSpan("monospace"))
            else {
                val en = run.optString("enFont", run.optString("font"))
                val dv = run.optString("dvFont", en)
                val dvSize = run.points("dvSize")
                if (en.isNotEmpty() || dv.isNotEmpty() || dvSize != null) {
                    var pos = start
                    while (pos < text.length) {
                        val thaana = text[pos] in '\u0780'..'\u07bf'
                        var end = pos + 1
                        while (end < text.length && (text[end] in '\u0780'..'\u07bf') == thaana) end++
                        val family = if (thaana) dv else en
                        if (family.isNotBlank() && family.length <= 80) {
                            text.setSpan(TypefaceSpan(family), pos, end, Spanned.SPAN_EXCLUSIVE_EXCLUSIVE)
                        }
                        if (thaana && dvSize != null) {
                            text.setSpan(RelativeSizeSpan(dvSize / (run.points() ?: size)), pos, end, Spanned.SPAN_EXCLUSIVE_EXCLUSIVE)
                        }
                        pos = end
                    }
                }
            }
            val script = run.optBoolean("sup") || run.optString("kind") == "footnoteRef"
            if (script) span(SuperscriptSpan()) else if (run.optBoolean("sub")) span(SubscriptSpan())
            val factor = when {
                script || run.optBoolean("sub") -> .75f
                code && block.optString("kind") != "code" -> .86f
                else -> 1f
            }
            val scale = (run.points() ?: size) / size * factor
            if (scale != 1f) span(RelativeSizeSpan(scale))
            if (isolate.isNotEmpty()) text.append('\u2069')
        }
        return text
    }

    private fun table(block: JSONObject): View {
        val rows = block.getJSONArray("rows")
        val columns = block.optInt("columns")
        if (columns == 0) return note("No saved cells")
        val rtl = block.optBoolean("rtl")
        val grid = EdzetMarkdownGrid(ctx, columns, rows.length(), rtl, rich,
            if (rich) ColorUtils.setAlphaComponent(p.ink, 89) else p.line)
        for (r in 0 until rows.length()) {
            val row = rows.getJSONArray(r)
            for (c in 0 until row.length()) {
                val cell = row.getJSONObject(c)
                if (!cell.optBoolean("covered")) grid.cell(paragraph(cell, "cell"), r, c,
                    cell.optInt("rowSpan", 1), cell.optInt("colSpan", 1))
            }
        }
        return HorizontalScrollView(ctx).apply {
            isFillViewport = true
            if (rtl) layoutDirection = View.LAYOUT_DIRECTION_RTL
            addView(grid)
        }
    }
}

private fun JSONObject.points(key: String = "size"): Float? {
    val raw = optString(key)
    val value = raw.removeSuffix("pt").removeSuffix("px").toFloatOrNull()?.takeIf { it.isFinite() } ?: return null
    return (if (raw.endsWith("px")) value else value * 4 / 3).coerceIn(8f, 96f)
}

private fun JSONObject.rgb(key: String): Int? {
    val raw = optString(key)
    if (raw.length != 7 || raw.first() != '#') return null
    return raw.drop(1).toIntOrNull(16)?.or(Color.BLACK)
}

private fun legible(color: Int, fill: Int): Int =
    if (ColorUtils.calculateContrast(color, fill) >= 3) color
    else if (Color.luminance(fill) > .18) Color.BLACK else Color.WHITE
