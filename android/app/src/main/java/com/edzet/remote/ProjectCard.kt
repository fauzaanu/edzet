package com.edzet.remote

import android.content.Context
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Paint
import android.graphics.Typeface
import android.graphics.drawable.GradientDrawable
import android.icu.text.BreakIterator
import android.text.SpannableString
import android.text.Spanned
import android.text.style.BackgroundColorSpan
import android.view.Gravity
import android.view.View
import android.widget.LinearLayout
import android.widget.TextView
import androidx.core.graphics.ColorUtils
import java.time.Instant

internal val ProjectFileType.symbol get() = when (this) {
    ProjectFileType.DOC -> R.drawable.tree_file_text
    ProjectFileType.PPT -> R.drawable.tree_presentation
    ProjectFileType.SHEET -> R.drawable.tree_sheet
    ProjectFileType.WEB -> R.drawable.tree_globe
    ProjectFileType.CANVAS -> R.drawable.tree_canvas
}

internal class ProjectCard(context: Context, var project: Project) : StudioUi(context) {
    val surface = p.activeProject
    val border = ColorUtils.setAlphaComponent(p.ink, 20)
    val fileSurface = ColorUtils.blendARGB(p.paper, p.activeProject, .10f)
    val secondary = ColorUtils.blendARGB(p.paper, p.ink, .66f)
    val narrow = ctx.resources.configuration.screenWidthDp <= 392
    private val tiny = ctx.resources.configuration.screenWidthDp <= 330

    var sidebar: Map<String, SidebarFile> = emptyMap()
    val activeId get() = sidebar.entries.firstOrNull { it.value.active }?.key ?: project.activeId

    private fun workingLabel(now: Long, start: Long): String {
        return "Working " + if (now - start < 60_000L) "now" else savedAge(now, start)
    }

    fun box(color: Int, radius: Int, line: Int = 0) = GradientDrawable().apply {
        setColor(color)
        cornerRadius = dp(radius).toFloat()
        if (line != 0) setStroke(dp(1), line)
    }

    fun caption(value: String, size: Float, color: Int = secondary, bold: Boolean = false) =
        TextView(ctx).apply {
            text = value
            textSize = size
            setTextColor(color)
            maxLines = 1
            ellipsize = android.text.TextUtils.TruncateAt.END
            textDirection = View.TEXT_DIRECTION_FIRST_STRONG
            gravity = Gravity.CENTER_VERTICAL
            userText()
            if (bold) typeface = Typeface.create("sans-serif-medium", Typeface.NORMAL)
        }

    fun tool(drawable: Int, title: String, width: Int = 44, click: (View) -> Unit) =
        icon(drawable, ColorUtils.blendARGB(p.paper, p.ink, .82f), maxOf(48, width), pad = (maxOf(48, width) - 14) / 2).apply {
            contentDescription = title
            tooltipText = title
            foreground = feedback()
            setOnClickListener { if (isAttachedToWindow) click(it) }
        }

    fun LinearLayout.gap(width: Int) = addView(View(ctx), dp(width), 1)

    fun glyph(resource: Int, size: Int, tint: Int) = ctx.getDrawable(resource)!!.mutate().apply {
        setBounds(0, 0, dp(size), dp(size))
        setTint(tint)
    }

    private fun summary(): TextView {
        val spans = android.text.SpannableStringBuilder()
        val labels = mutableListOf<String>()
        val color = ColorUtils.blendARGB(p.paper, p.ink, .72f)
        val size = if (tiny) 13 else 15
        fun addCount(resource: Int, count: Int, label: String) {
            if (count <= 0) return
            val divider = label == "chat" && spans.isNotEmpty()
            if (spans.isNotEmpty()) spans.append("\u200b")
            val image = glyph(resource, size, color)
            val gap = dp(if (tiny) 5 else if (narrow) 9 else 14)
            val number = count.toString()
            // A count and its icon are a single wrapping unit, including the chat divider.
            val span = object : android.text.style.ReplacementSpan() {
                val lead = if (divider) dp(if (tiny) 4 else if (narrow) 8 else 12) else 0
                val offset = lead + dp(size + if (tiny) 2 else 4)
                override fun getSize(paint: Paint, text: CharSequence?, start: Int, end: Int,
                                     fm: Paint.FontMetricsInt?) =
                    offset + kotlin.math.ceil(paint.measureText(number)).toInt() + if (divider) 0 else gap
                override fun draw(canvas: Canvas, text: CharSequence?, start: Int, end: Int, x: Float,
                                  top: Int, y: Int, bottom: Int, paint: Paint) {
                    val center = y + (paint.ascent() + paint.descent()) / 2
                    if (divider) {
                        val old = paint.color
                        paint.color = ColorUtils.setAlphaComponent(p.ink, 33)
                        canvas.drawRect(x, center - dp(8), x + dp(1), center + dp(8), paint)
                        paint.color = old
                    }
                    canvas.save()
                    canvas.translate(x + lead, center - dp(size) / 2f)
                    image.draw(canvas)
                    canvas.restore()
                    canvas.drawText(number, x + offset, y.toFloat(), paint)
                }
            }
            spans.append(number, span, Spanned.SPAN_EXCLUSIVE_EXCLUSIVE)
            labels += "$count $label" + if (count == 1) "" else "s"
        }
        val counts = project.files.groupingBy { it.fileType }.eachCount()
        ProjectFileType.entries.forEach { addCount(it.symbol, counts[it] ?: 0, it.label.lowercase()) }
        addCount(R.drawable.tree_message_square, project.chatCount, "chat")
        return caption("", if (tiny) EdzetUi.FS_11 else EdzetUi.FS_13, color).apply {
            maxLines = 6
            setLineHeight(dp(if (narrow) 19 else 21))
            text = spans
            contentDescription = labels.joinToString()
            visibility = if (spans.isEmpty()) View.GONE else View.VISIBLE
        }
    }

    fun heading(collapsed: Boolean, showCounts: Boolean, pinned: Boolean, toggle: () -> Unit,
                unpin: () -> Unit, more: (View) -> Unit, create: (View) -> Unit) =
        ProjectCardActions(ctx).apply {
            gravity = Gravity.CENTER_VERTICAL
            isBaselineAligned = false
            clipToPadding = false
            clipChildren = false
            setPadding(dp(14), dp(9), dp(4), dp(9))
            minimumHeight = dp(if (narrow) 60 else 64)
            val pin = tool(R.drawable.project_card_pin, "Unpin project", 19) { unpin() }.apply {
                setPadding(dp(3), dp(3), dp(3), dp(3))
                background = box(fileSurface, 10)
            }
            fill(row().apply {
                clipChildren = false
                val size = dp(38)
                addView(android.widget.FrameLayout(ctx).apply {
                    clipChildren = false
                    addView(monogram(project.name),
                        android.widget.FrameLayout.LayoutParams(size, size, Gravity.CENTER))
                    if (pinned) addView(pin, android.widget.FrameLayout.LayoutParams(dp(19), dp(19)).apply {
                        leftMargin = dp(if (narrow) -4 else -7)
                        topMargin = dp(-7)
                    })
                }, size, size)
                gap(if (narrow) 9 else 13)
                fill(column().apply {
                    addView(caption(project.name, if (narrow) EdzetUi.FS_17 else EdzetUi.FS_18, p.ink).apply {
                        minimumHeight = dp(25)
                        typeface = Typeface.create(Typeface.DEFAULT, 610, false)
                        if (!java.text.Bidi.requiresBidi(project.name.toCharArray(), 0, project.name.length))
                            letterSpacing = -.45f / textSize * resources.displayMetrics.density
                    }, FULL, WRAP)
                    if (showCounts) addView(summary().apply { setPadding(0, dp(1), 0, 0) }, FULL, WRAP)
                })
                foreground = feedback()
                setOnClickListener { toggle() }
                setOnLongClickListener { more(it); true }
                if (android.os.Build.VERSION.SDK_INT >= 30) stateDescription = if (collapsed) "Collapsed" else "Expanded"
            })
            gap(if (narrow) 5 else 9)
            val menu = tool(R.drawable.tree_ellipsis, "More · ${project.name}", 26, more)
            val newFile = row().apply {
                minimumWidth = dp(48)
                minimumHeight = dp(48)
                gravity = Gravity.CENTER
                inset(if (narrow) 6 else 8)
                background = android.graphics.drawable.InsetDrawable(box(fileSurface, 8, border), 0, dp(7), 0, dp(7))
                contentDescription = "New"
                tooltipText = "New file in ${project.name}"
                addView(caption("Add", EdzetUi.FS_13, p.ink, true))
                foreground = feedback()
                setOnClickListener { create(it) }
            }
            addView(newFile)
            addView(menu)
            actions = if (pinned) listOf(pin, menu, newFile) else listOf(menu, newFile)
        }

    private fun monogram(name: String) = caption("", EdzetUi.FS_13, p.ink).apply {
        gravity = Gravity.CENTER
        textAlignment = View.TEXT_ALIGNMENT_CENTER
        background = box(ColorUtils.setAlphaComponent(p.ink, 23), 10)
        typeface = Typeface.create(Typeface.DEFAULT, 650, false)
        text = run {
            val words = Regex("""[\p{L}\p{N}][\p{L}\p{M}\p{N}]*""").findAll(name).take(2).map { it.value }.toList()
            val iterator = BreakIterator.getCharacterInstance()
            words.ifEmpty { listOf(name.trim()) }.joinToString("") {
                iterator.setText(it)
                it.take(iterator.next().coerceAtLeast(0))
            }.uppercase()
        }
    }

    private fun highlight(value: String, needle: String): CharSequence {
        if (needle.isEmpty()) return value
        val marked = SpannableString(value)
        var at = value.indexOf(needle, ignoreCase = true)
        while (at >= 0) {
            marked.setSpan(BackgroundColorSpan(ColorUtils.setAlphaComponent(p.accentSolid, 46)), at, at + needle.length, Spanned.SPAN_EXCLUSIVE_EXCLUSIVE)
            at = value.indexOf(needle, at + needle.length, true)
        }
        return marked
    }

    inner class FileRow {
        private val title = caption("", EdzetUi.FS_18, p.ink, true)
        private val linked = caption("", EdzetUi.FS_12)
        private val chats = row().apply {
            addView(icon(R.drawable.tree_message_square, secondary, 14))
            gap(5)
            addView(linked)
            minimumHeight = dp(24)
            foreground = feedback()
        }
        private val more = tool(R.drawable.tree_ellipsis, "More", 26) {}.apply {
            layoutParams = LinearLayout.LayoutParams(dp(36), dp(40))
            setPadding(dp(10), dp(12), dp(10), dp(12))
        }
        private val type = icon(R.drawable.tree_file_text, secondary, 16)
        private val metric = caption("", EdzetUi.FS_12).apply { maxWidth = dp(if (tiny) 80 else 112) }
        private val language = caption("", EdzetUi.FS_10, secondary, true).apply {
            background = box(Color.TRANSPARENT, 5, ColorUtils.blendARGB(p.paper, p.ink, .14f))
            setPadding(dp(5), dp(2), dp(5), dp(2))
            letterSpacing = .055f
        }
        private val folder = caption("", EdzetUi.FS_11, p.muted, true).apply {
            compoundDrawablePadding = dp(3)
            val image = ctx.getDrawable(R.drawable.project_card_folder)!!.mutate()
            image.setTint(p.muted)
            image.setBounds(0, 0, dp(11), dp(11))
            setCompoundDrawables(image, null, null, null)
            background = box(p.hover, 5)
            setPadding(dp(5), dp(2), dp(5), dp(2))
        }
        private val age = caption("", EdzetUi.FS_12)
        private val snippet = caption("", EdzetUi.FS_12, p.muted).apply {
            maxLines = 2
            setLineSpacing(0f, 1.2f)
            textAlignment = View.TEXT_ALIGNMENT_TEXT_START
        }
        private val indicator = caption("", EdzetUi.FS_12, p.accent, true).apply {
            setPadding(dp(6), 0, 0, 0)
        }
        private val icons = row()
        private val iconSlots = List(3) {
            android.widget.ImageView(ctx).apply {
                visibility = View.GONE
                val lp = LinearLayout.LayoutParams(dp(13), dp(13)).apply { leftMargin = dp(4) }
                icons.addView(this, lp)
            }
        }
        private val cardFeedback = feedback()
        private val currentCardBg = box(ColorUtils.compositeColors(p.accentTint, fileSurface), 9)
        private val alertAgeBg = box(ColorUtils.setAlphaComponent(p.danger, 26), 5)
        private val activeTitleTypeface = Typeface.create(Typeface.DEFAULT, 620, false)
        private val idleTitleTypeface = Typeface.create(Typeface.DEFAULT, 480, false)
        private val checksGlyph = glyph(R.drawable.sidebar_alert, 14, secondary)
        private val heading = row().apply {
            addView(type)
            gap(9)
            title.setPadding(0, 0, dp(if (narrow) 4 else 8), 0)
            fill(title)
            addView(chats)
            addView(indicator)
            addView(icons)
            gap(4)
            addView(more)
        }
        private val info = row().apply {
            minimumHeight = dp(21)
            val gap = dp(if (ctx.resources.configuration.screenWidthDp <= 292) 4 else 9)
            for (view in listOf(metric, language)) {
                addView(view, LinearLayout.LayoutParams(WRAP, WRAP).apply { leftMargin = gap })
            }
            addView(android.widget.FrameLayout(ctx).apply { addView(folder, WRAP, WRAP) },
                LinearLayout.LayoutParams(0, WRAP, 1f).apply { leftMargin = gap; rightMargin = gap })
            addView(age)
        }
        private val card = ProjectCardActions(ctx).apply {
            orientation = LinearLayout.VERTICAL
            actions = listOf(chats, more)
            addView(heading, FULL, WRAP)
            addView(info, FULL, WRAP)
            addView(snippet, FULL, WRAP)
        }
        val view = column().apply {
            tag = this@FileRow
            addView(card, FULL, WRAP)
        }
        fun focus() = card.requestFocus()

        private var saved = 0L
        private var live: SidebarFile? = null
        fun tick(now: Long) {
            live?.startedAt?.let {
                val label = workingLabel(now, it)
                if (indicator.text != label) indicator.text = label
            }
            val stamp = live?.save?.takeIf { it.isNotEmpty() } ?: savedAge(now, saved)
            if (age.text != stamp) age.text = stamp
        }

        fun bind(item: ProjectRow.File, previous: ProjectRow.File?, compact: Boolean, details: Boolean,
                 query: String, select: () -> Unit, menu: (View) -> Unit, linkedChats: () -> Unit) {
            val doc = item.doc
            val current = doc.id == activeId
            view.inset(0, if (previous == null) 0 else if (compact) 4 else 8)
            card.apply {
                isFocusable = true
                isSelected = current
                if (foreground == null) foreground = cardFeedback
                background = when {
                    sidebar[doc.id]?.startedAt != null -> ProjectCardGlow(resources.displayMetrics.density, p,
                        if (current) fileSurface else Color.TRANSPARENT)
                    current -> currentCardBg
                    else -> null
                }
                setPadding(dp(10), 0, 0, 0)
                setOnClickListener { select() }
                setOnLongClickListener { menu(more); true }
            }
            heading.minimumHeight = dp(if (compact) 40 else 44)
            val thaana = doc.displayTitle.any { it in '\u0780'..'\u07bf' }
            title.textSize = when {
                thaana -> if (compact) EdzetUi.FS_16 else EdzetUi.FS_17
                else -> if (compact) EdzetUi.FS_14 else EdzetUi.FS_15
            }
            title.letterSpacing = if (thaana) 0f else -.35f * ctx.resources.displayMetrics.density / title.textSize
            title.typeface = if (current) activeTitleTypeface else idleTitleTypeface
            title.text = if (item.snippet.isNullOrEmpty()) highlight(doc.displayTitle, query) else doc.displayTitle
            val state = sidebar[doc.id]
            live = state
            val working = state?.startedAt != null
            val checks = state?.checks ?: 0
            indicator.visibility = if (working || checks > 0) View.VISIBLE else View.GONE
            indicator.text = checks.toString()
            indicator.setTextColor(if (working) p.success else secondary)
            indicator.compoundDrawablePadding = dp(5)
            indicator.setCompoundDrawables(if (working) null else checksGlyph,
                null, null, null)
            indicator.contentDescription = if (working) null else "Checks · $checks"
            val bitmaps = if (!working) state?.icons?.mapNotNull(::sidebarIcon).orEmpty() else emptyList()
            for (slotIdx in iconSlots.indices) {
                val slot = iconSlots[slotIdx]
                val bm = bitmaps.getOrNull(slotIdx)
                if (bm != null) {
                    slot.setImageBitmap(bm)
                    slot.visibility = View.VISIBLE
                } else {
                    slot.visibility = View.GONE
                }
            }
            chats.visibility = if (!working && doc.chats > 0) View.VISIBLE else View.GONE
            linked.text = doc.chats.toString()
            chats.contentDescription = "Linked chats · ${doc.chats}"
            chats.setOnClickListener { linkedChats() }
            more.contentDescription = "More · ${doc.displayTitle}"
            more.tooltipText = more.contentDescription
            more.setOnClickListener { menu(it) }
            val kind = doc.fileType
            type.setImageResource(kind.symbol)
            type.contentDescription = kind.label
            type.setColorFilter(fileColor(kind))
            metric.text = doc.metric
            metric.visibility = if (details && doc.metric.isNotBlank()) View.VISIBLE else View.GONE
            language.text = doc.language.uppercase()
            language.visibility = if (doc.language.isBlank()) View.GONE else View.VISIBLE
            folder.text = project.folders[doc.folderId] ?: doc.folder
            folder.visibility = if (folder.text.isBlank()) View.GONE else View.VISIBLE
            fun timestamp(value: String) = runCatching { Instant.parse(value).toEpochMilli() }.getOrDefault(0L)
            val stamp = listOf(doc.updatedAt, state?.updatedAt.orEmpty()).maxBy(::timestamp)
            saved = timestamp(stamp)
            val statusIcon = when (state?.save) {
                "Not saved", "Conflict" -> R.drawable.sidebar_alert
                "Unsaved" -> R.drawable.sidebar_pencil_line
                "Saving…" -> R.drawable.sidebar_loader_circle
                else -> null
            }
            info.visibility = if (details || statusIcon != null) View.VISIBLE else View.GONE
            info.setPadding(dp(16), 0, dp(10), dp(6))
            if (!details) {
                language.visibility = View.GONE
                folder.visibility = View.GONE
            }
            card.tooltipText = listOf(doc.displayTitle, folder.text).filter { it.isNotBlank() }.joinToString(" · ")
            age.setTextColor(when (state?.save) {
                "Not saved", "Conflict" -> p.danger
                null, "" -> secondary
                else -> p.muted
            })
            age.background = if (statusIcon == R.drawable.sidebar_alert) alertAgeBg else null
            val padding = if (age.background != null) dp(4) else 0
            age.setPadding(padding, 0, padding, 0)
            age.compoundDrawablePadding = dp(5)
            age.setCompoundDrawables(statusIcon?.let { glyph(it, 13, age.currentTextColor) }, null, null, null)
            if (statusIcon != null && ctx.resources.configuration.screenWidthDp <= 292) language.visibility = View.GONE
            age.tooltipText = state?.save?.takeIf { it.isNotEmpty() } ?: stamp
            tick(System.currentTimeMillis())
            snippet.visibility = if (item.snippet.isNullOrEmpty()) View.GONE else View.VISIBLE
            snippet.text = highlight(item.snippet.orEmpty(), query)
        }
    }
}
