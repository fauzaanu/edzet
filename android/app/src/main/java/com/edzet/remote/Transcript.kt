package com.edzet.remote

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.graphics.Typeface
import android.view.Gravity
import android.view.View
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import androidx.core.graphics.ColorUtils
import androidx.core.view.doOnDetach
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale
import kotlin.math.roundToLong

internal class TranscriptScroll(context: Context, body: LinearLayout) : ScrollView(context) {
    private val unit = resources.displayMetrics.density
    var onScrollEdgeChanged: ((nearBottom: Boolean) -> Unit)? = null

    init {
        isFillViewport = true
        addView(body, FULL, WRAP)
    }

    fun nearBottom() = getChildAt(0).height - height - scrollY < 48 * unit

    override fun onScrollChanged(l: Int, t: Int, oldl: Int, oldt: Int) {
        super.onScrollChanged(l, t, oldl, oldt)
        onScrollEdgeChanged?.invoke(nearBottom())
    }

    override fun onMeasure(widthMeasureSpec: Int, heightMeasureSpec: Int) {
        val width = MeasureSpec.getSize(widthMeasureSpec)
        val gutter = maxOf((16 * unit).toInt(), (width - (720 * unit).toInt()) / 2)
        if (paddingLeft != gutter) setPadding(gutter, 0, gutter, 0)
        super.onMeasure(widthMeasureSpec, heightMeasureSpec)
    }

    // Keep the latest reply in view as the keyboard or composer changes height.
    private var followResize = false

    override fun onSizeChanged(w: Int, h: Int, oldw: Int, oldh: Int) {
        followResize = oldh > 0 && getChildAt(0).height - oldh - scrollY < 48 * unit
        super.onSizeChanged(w, h, oldw, oldh)
    }

    override fun onLayout(changed: Boolean, l: Int, t: Int, r: Int, b: Int) {
        super.onLayout(changed, l, t, r, b)
        if (followResize) scrollTo(0, getChildAt(0).height)
        followResize = false
        onScrollEdgeChanged?.invoke(nearBottom())
    }
}

private class TranscriptBubble(context: Context) : TextView(context) {
    override fun onMeasure(widthMeasureSpec: Int, heightMeasureSpec: Int) {
        val limit = MeasureSpec.getSize(widthMeasureSpec) * 4 / 5
        super.onMeasure(MeasureSpec.makeMeasureSpec(limit, MeasureSpec.AT_MOST), heightMeasureSpec)
    }
}

internal fun TextView.transcriptTypography(height: Float = 1.6f) {
    textSize = 14.5f
    includeFontPadding = false
    setLineHeight((textSize * height).toInt())
    textDirection = View.TEXT_DIRECTION_FIRST_STRONG
    textAlignment = View.TEXT_ALIGNMENT_TEXT_START
}

internal fun StudioUi.transcriptBubble(value: String): TextView = TranscriptBubble(ctx).apply {
    transcriptTypography(1.55f)
    includeFontPadding = true
    text = value
    setTextColor(p.ink)
    background = surface(ColorUtils.blendARGB(p.container, ctx.getColor(R.color.solid), .1f), 14, p.line).apply {
        cornerRadii = FloatArray(8) { dp(if (it in 4..5) 4 else 14).toFloat() }
    }
    setPadding(dp(14), dp(9), dp(14), dp(10))
    setTextIsSelectable(true)
    layoutParams = LinearLayout.LayoutParams(WRAP, WRAP).apply { gravity = Gravity.END }
}

internal fun StudioUi.transcriptEmpty() = column().apply {
    gravity = Gravity.CENTER
    inset(0, 8, 8)
    addView(icon(R.drawable.transcript_sparkles, p.accent, 36,
        ColorUtils.setAlphaComponent(ctx.getColor(R.color.solid), 26), 9))
    space(10)
    addView(text("Ask about this project", TypeScale.TitleMedium).apply {
        gravity = Gravity.CENTER
        textAlignment = View.TEXT_ALIGNMENT_CENTER
    }, WRAP, WRAP)
    space(4)
    addView(text("The open file is included as context for each message.", TypeScale.BodySmall, p.muted).apply {
        gravity = Gravity.CENTER
        textAlignment = View.TEXT_ALIGNMENT_CENTER
    }, WRAP, WRAP)
}

internal fun transcriptTime(at: Instant, now: Long = System.currentTimeMillis()): String {
    val seconds = ((now - at.toEpochMilli()) / 1000.0).roundToLong()
    if (seconds < 45) return "Just now"
    val minutes = (seconds / 60.0).roundToLong()
    if (minutes < 60) return "${minutes}m ago"
    val hours = (minutes / 60.0).roundToLong()
    if (hours < 24) return "${hours}h ago"
    val days = (hours / 24.0).roundToLong()
    if (days < 7) return "${days}d ago"
    return DateTimeFormatter.ofPattern("MMM d", Locale.ENGLISH).withZone(ZoneId.systemDefault()).format(at)
}

internal fun StudioUi.transcriptMarkdown(source: String): CharSequence {
    val reply = chatMarkdown(source)
    return android.text.SpannableString(reply.text).apply {
        for (range in reply.ranges) {
            fun span(value: Any) = setSpan(value, range.start, range.end, android.text.Spanned.SPAN_EXCLUSIVE_EXCLUSIVE)
            when (range.style) {
                ChatStyle.CODE -> {
                    span(android.text.style.TypefaceSpan("monospace"))
                    span(android.text.style.RelativeSizeSpan(if (range.level == 0) .84f else 12.5f / 14.5f))
                    span(android.text.style.BackgroundColorSpan(if (range.level == 0) p.pill else p.container))
                }
                ChatStyle.BOLD -> span(android.text.style.StyleSpan(Typeface.BOLD))
                ChatStyle.ITALIC -> span(android.text.style.StyleSpan(Typeface.ITALIC))
                ChatStyle.STRIKE -> span(android.text.style.StrikethroughSpan())
                ChatStyle.QUOTE -> {
                    span(android.text.style.QuoteSpan(p.fieldLine, dp(3), dp(10)))
                    span(android.text.style.ForegroundColorSpan(p.muted))
                }
                ChatStyle.HEADING -> {
                    span(android.text.style.StyleSpan(Typeface.BOLD))
                    span(android.text.style.RelativeSizeSpan(when (range.level) {
                        1 -> 1.3f
                        2 -> 1.18f
                        3 -> 1.06f
                        else -> 1f
                    }))
                }
            }
        }
    }
}

internal fun StudioUi.transcriptIdentity(
    harness: String, model: String, provider: ChatChoice?, date: String = "",
) = row().apply {
    minimumHeight = dp(20)
    val mark = if (harness.isBlank()) icon(R.drawable.transcript_sparkles, p.muted, 14)
        else providerIcon(harness, 16, source = provider?.source.orEmpty())
    val pad = if (harness.isBlank()) dp(3) else dp(2)
    mark.setPadding(pad, pad, pad, pad)
    addView(mark, LinearLayout.LayoutParams(dp(20), dp(20)).apply { marginEnd = dp(8) })
    val name = model.ifBlank { provider?.label.orEmpty().ifBlank { "Assistant" } }
    val label = text(name, TypeScale.LabelLarge, p.ink, 1).apply {
        typeface = Typeface.create(Typeface.DEFAULT, 500, false)
        letterSpacing = .024f
        textSize = 12.5f
    }
    // Shrink the model first while keeping the timestamp adjacent on short labels.
    addView(label, LinearLayout.LayoutParams(WRAP, WRAP, 1f))
    if (date.isNotEmpty()) {
        val instant = runCatching { Instant.parse(date) }.getOrNull()
        if (instant != null) {
            val stamp = text("  ·  " + transcriptTime(instant), TypeScale.BodySmall, p.quiet, 1)
            addView(stamp, WRAP, WRAP)
        }
    }
    layoutParams = LinearLayout.LayoutParams(WRAP, WRAP)
}

internal fun StudioUi.transcriptEarlier(load: () -> Unit) =
    button("Load earlier", 0, ButtonKind.Quiet, load).apply {
        textSize = 12f
        setTextColor(p.muted)
        layoutParams = LinearLayout.LayoutParams(WRAP, WRAP).apply { gravity = Gravity.CENTER_HORIZONTAL }
    }

// An empty activity slot must not double the gap before the reply.
internal class TranscriptActivitySpacing(private val slot: LinearLayout, private val gap: Int) :
    android.view.ViewGroup.OnHierarchyChangeListener {
    init { update() }
    private fun update() = slot.setPadding(0, if (slot.childCount == 0) 0 else gap, 0, 0)
    override fun onChildViewAdded(parent: View, child: View) = update()
    override fun onChildViewRemoved(parent: View, child: View) = update()
}

// Keep literal blocks LTR and separately selectable, even in a Thaana reply.
// Limit the number of views for generated transcripts with many short fences.
private val transcriptFence = Regex("(?m)^```[^\\r\\n]*$")

internal fun StudioUi.transcriptReply(source: String): View {
    fun prose(value: String) = text("").apply {
        transcriptTypography()
        text = transcriptMarkdown(value)
        setTextIsSelectable(true)
    }
    val fences = transcriptFence.findAll(source).take(33).toList()
    if (fences.size % 2 != 0) return prose(source)
    if (fences.isEmpty() && !source.contains("\n\n") && !source.contains('|')) return prose(source)
    if (source.count { it == '\n' } > 64) return prose(source)
    return column().apply {
        fun appendBlock(child: View) {
            if (childCount > 0) space(10)
            addView(child, FULL, WRAP)
        }
        fun appendProse(value: String) {
            for (part in value.split(Regex("\\r?\\n(?:\\r?\\n)+"))) {
                if (part.isNotEmpty()) appendBlock(chatTable(part) ?: prose(part))
            }
        }
        var offset = 0
        for ((open, close) in fences.chunked(2)) {
            val before = source.substring(offset, open.range.first).trim('\r', '\n')
            appendProse(before)
            val lang = source.substring(open.range.first + 3, open.range.last + 1).trim()
            val literal = source.substring(open.range.last + 1, close.range.first)
                .removePrefix("\r").removePrefix("\n").removeSuffix("\n").removeSuffix("\r")
            appendBlock(codeBlockView(literal, lang))
            offset = close.range.last + 1
        }
        val tail = source.substring(offset).trimStart('\r', '\n')
        appendProse(tail)
    }
}

private fun StudioUi.codeBlockView(literal: String, language: String): View = column().apply {
    layoutDirection = View.LAYOUT_DIRECTION_LTR
    background = surface(p.container, 10, p.line)
    val copyBtn = text("Copy", TypeScale.BodySmall, p.muted, 1).apply {
        typeface = Typeface.create(Typeface.DEFAULT, 500, false)
        gravity = Gravity.CENTER
        minHeight = dp(28)
        setPadding(dp(10), dp(4), dp(10), dp(4))
        background = surface(p.elevated, 6, p.line)
        foreground = feedback()
        contentDescription = "Copy code"
        tooltipText = "Copy code"
    }
    val revert = Runnable {
        copyBtn.text = "Copy"
        copyBtn.setTextColor(p.muted)
    }
    copyBtn.setOnClickListener {
        val clipboard = ctx.getSystemService(ClipboardManager::class.java)
        clipboard?.setPrimaryClip(ClipData.newPlainText("Code", literal))
        tapHaptic(it)
        copyBtn.text = "Copied"
        copyBtn.setTextColor(p.accent)
        copyBtn.removeCallbacks(revert)
        copyBtn.postDelayed(revert, 1500L)
    }
    copyBtn.doOnDetach { copyBtn.removeCallbacks(revert) }

    addView(row().apply {
        setPadding(dp(12), dp(6), dp(8), dp(4))
        fill(text(language.ifBlank { "code" }, TypeScale.BodySmall, p.quiet, 1).apply {
            typeface = Typeface.MONOSPACE
            textSize = 11f
        })
        addView(copyBtn, WRAP, WRAP)
    }, FULL, WRAP)
    addView(View(ctx).apply { setBackgroundColor(p.line) }, FULL, dp(1))
    addView(text(literal).apply {
        textSize = 12.5f
        typeface = Typeface.MONOSPACE
        textDirection = View.TEXT_DIRECTION_LTR
        setPadding(dp(14), dp(8), dp(14), dp(10))
        setTextIsSelectable(true)
    }, FULL, WRAP)
}

// Reuse the document tokenizer so escaped pipes and inline code survive.
// Fall back to selectable prose instead of building unbounded cell views.
private fun StudioUi.chatTable(part: String): View? {
    if ('|' !in part || part.length > 16000) return null
    val lines = part.lines()
    if (lines.size < 2 || lines.any { '|' !in it }) return null
    val parser = edzetPipeTable(lines[0], lines[1], false, false) ?: return null
    val table = EdzetMarkdownNode("table")
    var budget = 192
    parser.populate(table, listOf(lines.first()) + lines.drop(2)) { budget -= it; budget >= 0 }
    val cols = table.data.optInt("columns")
    if (cols !in 1..12 || budget < 0 || table.data.optBoolean("truncated")) return null
    val grid = EdzetMarkdownGrid(ctx, cols, table.children.size, false, true, p.line)
    for ((r, row) in table.children.withIndex()) {
        for ((c, cell) in row.children.withIndex()) {
            val label = text("").apply {
                transcriptTypography()
                textSize = 13f
                if (r == 0) typeface = Typeface.DEFAULT_BOLD
                setBackgroundColor(if (r == 0) p.container else p.canvas)
                setPadding(dp(8), dp(6), dp(8), dp(6))
                text = transcriptMarkdown(cell.source)
                textAlignment = when (cell.attrs.optString("align")) {
                    "center" -> View.TEXT_ALIGNMENT_CENTER
                    "right" -> View.TEXT_ALIGNMENT_VIEW_END
                    "left" -> View.TEXT_ALIGNMENT_VIEW_START
                    else -> View.TEXT_ALIGNMENT_TEXT_START
                }
                setTextIsSelectable(true)
            }
            grid.cell(label, r, c, 1, 1)
        }
    }
    return android.widget.HorizontalScrollView(ctx).apply {
        isFillViewport = true
        addView(grid)
    }
}

internal fun StudioUi.fileLabel(name: String) = row().apply {
    val image = name.substringAfterLast('.').lowercase() in setOf("png", "jpg", "jpeg", "gif", "webp")
    addView(icon(if (image) R.drawable.activity_image else R.drawable.activity_file_text, p.muted, 13))
    addView(text(name, TypeScale.BodySmall, p.muted, 1).apply {
        setPadding(dp(5), 0, 0, 0)
        maxWidth = dp(180)
        tooltipText = name
    })
}

internal fun StudioUi.transcriptFiles(message: ChatMessage) = column().apply {
    val prompt = transcriptBubble(message.text)
    background = prompt.background
    prompt.background = null
    prompt.setPadding(0, 0, 0, 0)
    layoutParams = LinearLayout.LayoutParams(WRAP, WRAP).apply { gravity = Gravity.END }
    setPadding(dp(14), dp(9), dp(14), dp(10))
    for (name in message.files) {
        addView(fileLabel(name).apply {
            background = surface(ColorUtils.setAlphaComponent(p.elevated, 153), 6)
            inset(6, 2, 2)
        }, WRAP, WRAP)
        space(4)
    }
    if (message.text.isNotEmpty()) addView(prompt, WRAP, WRAP)
}
