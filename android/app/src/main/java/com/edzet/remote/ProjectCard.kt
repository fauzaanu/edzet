package com.edzet.remote

import android.content.Context
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Paint
import android.graphics.Path
import android.graphics.Typeface
import android.graphics.drawable.GradientDrawable
import android.icu.text.BreakIterator
import android.text.SpannableString
import android.text.Spanned
import android.text.style.BackgroundColorSpan
import android.text.style.ImageSpan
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
}

internal class ProjectCard(context: Context, var project: Project) : StudioUi(context) {
    val surface = p.container
    val fileSurface = p.elevated
    val secondary = ColorUtils.blendARGB(p.paper, p.ink, .66f)
    val narrow = ctx.resources.configuration.screenWidthDp <= 392
    private val tiny = ctx.resources.configuration.screenWidthDp <= 330

    var sidebar: Map<String, SidebarFile> = emptyMap()
    val activeId get() = sidebar.entries.firstOrNull { it.value.active }?.key ?: project.activeId

    fun activity(now: Long): String? = sidebar.values.mapNotNull { it.startedAt }.minOrNull()?.let {
        workingLabel(now, it)
    }

    private fun workingLabel(now: Long, start: Long): String {
        val seconds = (now - start) / 1000
        return if (now < start) "Working" else "Working ${seconds / 60}:${(seconds % 60).toString().padStart(2, '0')}"
    }

    fun box(color: Int, radius: Int, line: Int = 0) = GradientDrawable().apply {
        setColor(color)
        cornerRadius = dp(radius).toFloat()
        if (line != 0) setStroke(dp(1), line)
    }

    fun caption(value: String, size: Int, color: Int = secondary, bold: Boolean = false) =
        TextView(ctx).apply {
            text = value
            textSize = size.toFloat()
            setTextColor(color)
            maxLines = 1
            ellipsize = android.text.TextUtils.TruncateAt.END
            textDirection = View.TEXT_DIRECTION_FIRST_STRONG
            gravity = Gravity.CENTER_VERTICAL or Gravity.LEFT
            includeFontPadding = false
            if (bold) typeface = Typeface.create("sans-serif-medium", Typeface.NORMAL)
        }

    fun tool(drawable: Int, title: String, width: Int = 44, click: (View) -> Unit) =
        icon(drawable, p.ink, width, pad = (width - 17) / 2).apply {
            contentDescription = title
            tooltipText = title
            foreground = feedback()
            setOnClickListener { if (isAttachedToWindow) click(it) }
        }

    fun LinearLayout.gap(width: Int) = addView(View(ctx), dp(width), 1)

    private fun summary(): TextView {
        val spans = android.text.SpannableStringBuilder()
        val labels = mutableListOf<String>()
        val size = dp(if (tiny) 13 else 15)
        fun addCount(resource: Int, count: Int, label: String) {
            if (count <= 0) return
            if (spans.isNotEmpty()) spans.append(if (label == "chat") "  │ " else if (tiny) "  " else "   ")
            val drawable = ctx.getDrawable(resource)!!.mutate().apply {
                setBounds(0, 0, size, size)
                setTint(secondary)
            }
            spans.append("\uFFFC", ImageSpan(drawable, ImageSpan.ALIGN_BASELINE), Spanned.SPAN_EXCLUSIVE_EXCLUSIVE)
            spans.append("\u00a0$count")
            labels += "$count $label" + if (count == 1) "" else "s"
        }
        addCount(R.drawable.project_card_files, project.files.size, "file")
        val counts = project.files.groupingBy { it.fileType }.eachCount()
        ProjectFileType.entries.forEach { addCount(it.symbol, counts[it] ?: 0, it.label.lowercase()) }
        addCount(R.drawable.tree_message_square, project.chatCount, "chat")
        return caption("", if (tiny) 11 else 13).apply {
            maxLines = 6
            setLineSpacing(dp(3).toFloat(), 1f)
            text = spans
            contentDescription = labels.joinToString()
            visibility = if (spans.isEmpty()) View.GONE else View.VISIBLE
        }
    }

    fun heading(collapsed: Boolean, showCounts: Boolean, pinned: Boolean, toggle: () -> Unit,
                unpin: () -> Unit, more: (View) -> Unit, create: (View) -> Unit, age: TextView) = row().apply {
        inset(if (narrow) 11 else 14, 12, 12)
        minimumHeight = dp(if (narrow) 71 else 75)
        fill(row().apply {
            val size = dp(if (narrow) 39 else 48)
            addView(Monogram(project.id, project.name).apply { rotation = if (collapsed) 0f else -5f }, size, size)
            gap(if (narrow) 9 else 13)
            fill(column().apply {
                addView(caption(project.name, if (narrow) 17 else 18, p.ink, true).apply {
                    minimumHeight = dp(25)
                }, FULL, WRAP)
                if (showCounts) addView(summary().apply { setPadding(0, dp(5), 0, 0) }, FULL, WRAP)
            })
            foreground = feedback()
            setOnClickListener { toggle() }
            setOnLongClickListener { more(it); true }
            if (android.os.Build.VERSION.SDK_INT >= 30) stateDescription = if (collapsed) "Collapsed" else "Expanded"
        })
        gap(5)
        addView(column().apply {
            gravity = Gravity.END
            addView(row().apply {
                if (pinned) addView(tool(R.drawable.project_card_pin, "Unpin project", 40) { unpin() })
                addView(tool(R.drawable.tree_ellipsis, "More · ${project.name}", 44, more))
                addView(row().apply {
                    minimumWidth = dp(44)
                    minimumHeight = dp(44)
                    gravity = Gravity.CENTER
                    inset(7, 6, 6)
                    background = box(fileSurface, 8, p.line)
                    contentDescription = "New"
                    addView(icon(R.drawable.tree_plus, p.ink, 16))
                    if (!narrow) {
                        gap(3)
                        addView(caption("New", 13, p.ink, true))
                    }
                    foreground = feedback()
                    setOnClickListener { create(it) }
                })
            })
            addView(row().apply {
                inset(4, 3)
                addView(icon(R.drawable.project_card_clock, secondary, 13))
                gap(5)
                addView(age)
            })
        })
    }

    private inner class Monogram(id: String, name: String) : View(ctx) {
        private val tones = listOf(0xc6b6ff to 0x46318c, 0xa4e3d8 to 0x165c58, 0xb2d7ff to 0x285381,
            0xffcba8 to 0x803f20, 0xf6bedb to 0x80305c, 0xc7e7ac to 0x345b24)
        private val hash = id.codePoints().reduce(2166136261L.toInt()) { h, c -> (h xor c) * 16777619 }
        private val tone = tones[Integer.remainderUnsigned(hash, tones.size)]
        private val paint = Paint(Paint.ANTI_ALIAS_FLAG).apply {
            textAlign = Paint.Align.CENTER
            typeface = Typeface.DEFAULT_BOLD
            textSize = if (narrow) 16f else 14f
        }
        private val shape = Path().apply {
            moveTo(1f,11f); quadTo(1f,5f,8f,5f); lineTo(18f,5f); quadTo(21f,5f,24f,9f)
            lineTo(26f,10f); lineTo(40f,10f); quadTo(47f,10f,47f,17f); lineTo(47f,36f)
            quadTo(47f,44f,39f,44f); lineTo(9f,44f); quadTo(1f,44f,1f,36f); close()
        }
        private val initials = run {
            val words = Regex("""[\p{L}\p{N}][\p{L}\p{M}\p{N}]*""").findAll(name).take(2).map { it.value }.toList()
            val iterator = BreakIterator.getCharacterInstance()
            words.ifEmpty { listOf(name.trim()) }.joinToString("") {
                iterator.setText(it)
                it.take(iterator.next().coerceAtLeast(0))
            }.uppercase()
        }
        override fun onDraw(canvas: Canvas) {
            canvas.scale(width / 48f, height / 48f)
            paint.color = tone.first or Color.BLACK
            canvas.drawPath(shape, paint)
            paint.color = 0xe6ffffff.toInt()
            canvas.drawRoundRect(5f,13f,43f,35f,4f,4f,paint)
            paint.color = ColorUtils.blendARGB(tone.first or Color.BLACK, Color.WHITE, .29f)
            canvas.drawRoundRect(0f,16f,48f,45f,7f,7f,paint)
            paint.color = tone.second or Color.BLACK
            canvas.drawText(initials, 24f, 29f - (paint.ascent() + paint.descent()) / 2, paint)
        }
    }

    private fun highlight(value: String, needle: String): CharSequence {
        if (needle.isEmpty()) return value
        val marked = SpannableString(value)
        var at = value.indexOf(needle, ignoreCase = true)
        while (at >= 0) {
            marked.setSpan(BackgroundColorSpan(p.tint), at, at + needle.length, Spanned.SPAN_EXCLUSIVE_EXCLUSIVE)
            at = value.indexOf(needle, at + needle.length, true)
        }
        return marked
    }

    inner class FileRow {
        private val title = caption("", 18, p.ink, true)
        private val linked = caption("", 12)
        private val chats = row().apply {
            addView(icon(R.drawable.tree_message_square, secondary, 14))
            gap(5)
            addView(linked)
            minimumHeight = dp(38)
            foreground = feedback()
        }
        private val more = tool(R.drawable.tree_ellipsis, "More", 42) {}
        private val type = icon(R.drawable.tree_file_text, secondary, 16)
        private val metric = caption("", 12).apply { maxWidth = dp(if (tiny) 80 else 112) }
        private val language = caption("", 10, secondary, true).apply {
            background = box(Color.TRANSPARENT, 5, ColorUtils.blendARGB(p.paper, p.ink, .14f))
            setPadding(dp(5), dp(2), dp(5), dp(2))
            letterSpacing = .055f
        }
        private val folder = caption("", 11, p.muted, true).apply {
            compoundDrawablePadding = dp(3)
            val image = ctx.getDrawable(R.drawable.project_card_folder)!!.mutate()
            image.setTint(p.muted)
            image.setBounds(0, 0, dp(11), dp(11))
            setCompoundDrawables(image, null, null, null)
            background = box(ColorUtils.blendARGB(p.paper, p.ink, .08f), 5)
            setPadding(dp(5), dp(2), dp(5), dp(2))
        }
        private val age = caption("", 12)
        private val snippet = caption("", 13).apply { maxLines = 2 }
        private val indicator = caption("", 12, p.accent, true).apply {
            setPadding(dp(6), 0, 0, 0)
        }
        private val icons = row()
        private val heading = row().apply {
            fill(title)
            addView(chats)
            addView(indicator)
            addView(icons)
            addView(more)
        }
        private val info = row().apply {
            minimumHeight = dp(21)
            val gap = dp(if (tiny) 5 else 9)
            addView(type)
            for (view in listOf(metric, language)) {
                addView(view, LinearLayout.LayoutParams(WRAP, WRAP).apply { leftMargin = gap })
            }
            addView(android.widget.FrameLayout(ctx).apply { addView(folder, WRAP, WRAP) },
                LinearLayout.LayoutParams(0, WRAP, 1f).apply { leftMargin = gap; rightMargin = gap })
            addView(age)
        }
        private val card = column().apply {
            addView(heading, FULL, WRAP)
            addView(info, FULL, WRAP)
            addView(snippet, FULL, WRAP)
        }
        private val rule = View(ctx).apply { setBackgroundColor(ColorUtils.blendARGB(p.paper, p.ink, .07f)) }
        val view = column().apply {
            tag = this@FileRow
            addView(rule, LinearLayout.LayoutParams(FULL, dp(1)).apply {
                setMargins(dp(12), dp(3), dp(12), dp(3))
            })
            addView(card, FULL, WRAP)
        }
        private var saved = 0L
        private var live: SidebarFile? = null
        fun tick(now: Long) {
            live?.startedAt?.let { indicator.text = workingLabel(now, it) }
            val stamp = live?.save?.takeIf { it.isNotEmpty() } ?: savedAge(now, saved)
            if (age.text != stamp) age.text = stamp
        }

        fun bind(item: ProjectRow.File, previous: ProjectRow.File?, compact: Boolean, details: Boolean,
                 query: String, select: () -> Unit, menu: (View) -> Unit, linkedChats: () -> Unit) {
            val doc = item.doc
            val current = doc.id == activeId
            rule.visibility = when {
                previous == null -> View.GONE
                current || previous.doc.id == activeId -> View.INVISIBLE
                else -> View.VISIBLE
            }
            card.apply {
                isSelected = current
                foreground = feedback()
                background = when {
                    sidebar[doc.id]?.startedAt != null -> box(fileSurface, 10, ctx.getColor(R.color.success))
                    current -> box(fileSurface, 10, p.line)
                    else -> null
                }
                val vertical = if (compact) 2 else 6
                inset(if (narrow) 10 else 12, vertical, vertical)
                setOnClickListener { select() }
                setOnLongClickListener { menu(more); true }
            }
            heading.minimumHeight = dp(if (compact) 26 else 31)
            more.layoutParams.height = dp(40)
            info.setPadding(0, 0, 0, 0)
            info.minimumHeight = dp(if (compact) 21 else 26)
            val thaana = doc.displayTitle.any { it in '\u0780'..'\u07bf' }
            title.textSize = when {
                compact -> if (thaana) 16f else 14f
                thaana -> 18f
                narrow -> 15f
                else -> 16f
            }
            title.typeface = Typeface.create(Typeface.DEFAULT, if (current) 620 else 480, false)
            title.text = if (item.snippet == null) highlight(doc.displayTitle, query) else doc.displayTitle
            val state = sidebar[doc.id]
            live = state
            val working = state?.startedAt != null
            val checks = state?.checks ?: 0
            indicator.visibility = if (working || checks > 0) View.VISIBLE else View.GONE
            indicator.text = if (checks == 1) "1 issue" else "$checks issues"
            icons.removeAllViews()
            if (!working) state?.icons?.mapNotNull(::sidebarIcon)?.forEach { bitmap ->
                icons.gap(4)
                icons.addView(android.widget.ImageView(ctx).apply { setImageBitmap(bitmap) }, dp(14), dp(14))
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
            type.setColorFilter(Color.parseColor(when (kind) {
                ProjectFileType.DOC -> if (p.dark) "#bbadff" else "#6654bf"
                ProjectFileType.PPT -> if (p.dark) "#f8b58e" else "#a14820"
                ProjectFileType.SHEET -> if (p.dark) "#d7ccc8" else "#635446"
                ProjectFileType.WEB -> if (p.dark) "#6ad9ec" else "#08768e"
            }))
            metric.text = doc.metric
            metric.visibility = if (details && doc.metric.isNotBlank()) View.VISIBLE else View.GONE
            language.text = doc.language.uppercase()
            language.visibility = if (doc.language.isBlank()) View.GONE else View.VISIBLE
            folder.text = project.folders[doc.folderId] ?: doc.folder
            folder.visibility = if (folder.text.isBlank()) View.GONE else View.VISIBLE
            val stamp = state?.updatedAt?.takeIf { it.isNotBlank() } ?: doc.updatedAt
            saved = runCatching { Instant.parse(stamp).toEpochMilli() }.getOrDefault(0L)
            age.setTextColor(when (state?.save) {
                "Not saved", "Conflict" -> p.danger
                null, "" -> secondary
                else -> p.accent
            })
            age.tooltipText = state?.save?.takeIf { it.isNotEmpty() } ?: stamp
            tick(System.currentTimeMillis())
            snippet.visibility = if (item.snippet.isNullOrEmpty()) View.GONE else View.VISIBLE
            snippet.text = highlight(item.snippet.orEmpty(), query)
        }
    }
}
