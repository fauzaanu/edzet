package com.edzet.remote

import android.content.Context
import android.graphics.Color
import android.graphics.Typeface
import android.graphics.drawable.ColorDrawable
import android.graphics.drawable.InsetDrawable
import android.icu.text.BreakIterator
import android.text.SpannableStringBuilder
import android.text.Spanned
import android.text.style.ImageSpan
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.widget.BaseAdapter
import android.widget.LinearLayout
import android.widget.ListView
import android.widget.TextView
import androidx.core.graphics.ColorUtils

internal class FilesHeaderBar(
    context: Context,
    connected: Boolean,
    onConnection: () -> Unit,
    onSearch: (() -> Unit)? = null,
    onFilter: ((View) -> Unit)? = null,
    onProjects: ((View) -> Unit)? = null,
) : LinearLayout(context) {
    private val ui = StudioUi(context)
    private val status = ConnectionChip(context, connected, onConnection)

    init {
        with(ui) {
            layoutDirection = LAYOUT_DIRECTION_LTR
            gravity = Gravity.CENTER_VERTICAL
            isBaselineAligned = false
            inset(16)
            minimumHeight = dp(48)
            fill(text("Projects", TypeScale.TitleMedium, lines = 1).apply {
                isAccessibilityHeading = true
                if (onProjects != null) {
                    minimumHeight = dp(48)
                    gravity = Gravity.CENTER_VERTICAL
                    tooltipText = "Switch project"
                    setOnClickListener(onProjects)
                }
            })
            if (onSearch != null) addView(workspaceTool(R.drawable.ic_search, "Search files", onSearch))
            if (onFilter != null) addView(actionIcon(R.drawable.project_card_sliders_horizontal, "Files view", 48, onFilter))
            addView(status, WRAP, dp(48))
        }
    }

    fun setConnected(connected: Boolean) = status.setConnected(connected)
}

internal fun StudioUi.actionIcon(symbol: Int, label: String, size: Int, action: (View) -> Unit) =
    icon(symbol, p.muted, size, pad = (size - 18) / 2).apply {
        contentDescription = label
        tooltipText = label
        foreground = feedback()
        setOnClickListener(action)
    }

private fun StudioUi.countPill() = text("", TypeScale.LabelLarge, p.muted, 1).apply {
    textSize = EdzetUi.FS_11
    typeface = Typeface.create(Typeface.DEFAULT, 600, false)
    gravity = Gravity.CENTER
    textAlignment = View.TEXT_ALIGNMENT_CENTER
    minWidth = dp(22)
    minHeight = dp(18)
    setPadding(dp(5), 0, dp(5), 0)
    background = surface(ColorUtils.setAlphaComponent(p.ink, 26), 6)
    fontFeatureSettings = "tnum"
}

/** Append to the vertical project stack with its own 10dp separation. */
internal class InactiveProjectCard(
    context: Context,
    project: DesktopProject,
    onSwitch: (DesktopProject) -> Unit,
) : LinearLayout(context) {
    init {
        with(StudioUi(context)) {
            layoutParams = LayoutParams(FULL, dp(52)).apply { topMargin = dp(10) }
            layoutDirection = LAYOUT_DIRECTION_LTR
            gravity = Gravity.CENTER_VERTICAL
            isBaselineAligned = false
            inset(14)
            background = surface(ColorUtils.blendARGB(p.paper, p.ink, .035f), 17, ColorUtils.setAlphaComponent(p.ink, 20))
            clipToOutline = true
            foreground = feedback()
            addView(icon(R.drawable.ic_arrow_left_right, p.muted, 16))
            fill(text(project.name, TypeScale.TitleMedium, lines = 1).apply { setPadding(dp(12), 0, dp(10), 0) })
            addView(countPill().apply { text = project.documents.toString() })
            contentDescription = "Switch to ⁨${project.name}⁩, " +
                if (project.documents == 1) "1 file" else "${project.documents} files"
            setOnClickListener { onSwitch(project) }
        }
    }
}

// Match projectBadge() and keep Thaana marks and joined emoji on their base grapheme.
private val projectWords = Regex("""[\p{L}\p{N}][\p{L}\p{M}\p{N}]*""")

private fun StudioUi.monogram(name: String): TextView {
    val words = projectWords.findAll(name).take(2).map { it.value }.toList()
    val iterator = BreakIterator.getCharacterInstance()
    val initials = words.ifEmpty { listOf(name.trim()) }.joinToString("") {
        iterator.setText(it)
        it.take(iterator.next().coerceAtLeast(0))
    }.uppercase()
    return text(initials, TypeScale.LabelLarge, lines = 1).apply {
        gravity = Gravity.CENTER
        textAlignment = View.TEXT_ALIGNMENT_CENTER
        textSize = EdzetUi.FS_13
        typeface = Typeface.create(Typeface.DEFAULT, 650, false)
        background = surface(ColorUtils.setAlphaComponent(p.ink, 23), 10)
        importantForAccessibility = View.IMPORTANT_FOR_ACCESSIBILITY_NO
    }
}

private fun StudioUi.projectCounts(project: Project): TextView {
    val counts = project.files.filterNot { it.kind == "design" }.groupingBy { it.fileType }.eachCount()
    val summary = SpannableStringBuilder()
    val labels = mutableListOf<String>()
    fun count(symbol: Int, n: Int, label: String, chats: Boolean = false) {
        if (n <= 0) return
        if (summary.isNotEmpty()) {
            summary.append("\u2002 ")
            if (chats) {
                val rule = ColorDrawable(ColorUtils.setAlphaComponent(p.ink, 33))
                rule.setBounds(0, 0, dp(1), dp(13))
                summary.append("\ufffc", ImageSpan(rule, ImageSpan.ALIGN_CENTER), Spanned.SPAN_EXCLUSIVE_EXCLUSIVE)
                summary.append("\u00a0\u00a0")
            }
        }
        val glyph = ctx.getDrawable(symbol)!!.mutate().apply {
            setTint(p.muted)
            setBounds(0, 0, dp(14), dp(14))
        }
        summary.append("\ufffc", ImageSpan(glyph, ImageSpan.ALIGN_CENTER), Spanned.SPAN_EXCLUSIVE_EXCLUSIVE)
        summary.append("\u00a0$n")
        labels += "$n $label" + if (n == 1) "" else "s"
    }
    ProjectFileType.entries.forEach { count(it.symbol, counts[it] ?: 0, it.label.lowercase()) }
    count(R.drawable.ic_pen_tool, project.files.count { it.kind == "design" }, "design")
    count(R.drawable.tree_message_square, project.chatCount, "chat", chats = true)
    return text("", TypeScale.BodySmall, p.muted).apply {
        textSize = EdzetUi.FS_11_5
        fontFeatureSettings = "tnum"
        setPadding(0, dp(4), 0, 0)
        text = summary
        contentDescription = labels.joinToString()
        if (summary.isEmpty()) visibility = View.GONE
    }
}

private fun StudioUi.cardHeading(
    project: Project, showCounts: Boolean, onAdd: (View) -> Unit, onProjectMenu: (View) -> Unit,
    onToggle: (() -> Unit)?, pinned: Boolean,
) = ProjectCardActions(ctx).apply {
    minimumHeight = dp(68)
    inset(14, 13, 13)
    gravity = Gravity.CENTER_VERTICAL
    isBaselineAligned = false
    if (onToggle != null) setOnClickListener { onToggle() }
    addView(monogram(project.name), dp(38), dp(38))
    fill(column().apply {
        inset(10)
        addView(text(project.name, TypeScale.TitleMedium, lines = 1).apply {
            isAccessibilityHeading = true
        }, FULL, WRAP)
        if (showCounts) addView(projectCounts(project), FULL, WRAP)
    })
    if (pinned) addView(icon(R.drawable.project_card_pin, p.muted, 16).apply {
        contentDescription = "Pinned project"
    }, LinearLayout.LayoutParams(dp(16), dp(16)).apply { marginEnd = dp(8) })
    // ProjectCardActions extends both controls to 48dp without increasing the visible height.
    val add = text("Add", TypeScale.LabelLarge, lines = 1).apply {
        textSize = EdzetUi.FS_13
        gravity = Gravity.CENTER
        textAlignment = View.TEXT_ALIGNMENT_CENTER
        contentDescription = "New"
        tooltipText = "Add to ⁨${project.name}⁩"
        minimumWidth = dp(48)
        setPadding(dp(12), 0, dp(12), 0)
        background = surface(ColorUtils.setAlphaComponent(p.ink, 20), 16)
        foreground = feedback()
        setOnClickListener(onAdd)
    }
    val more = actionIcon(R.drawable.tree_ellipsis, "More · ${project.name}", 30, onProjectMenu)
    addView(add, WRAP, dp(32))
    addView(View(ctx), dp(10), 1)
    addView(more)
    actions = listOf(add, more)
}

/** Keep the header outside the scrolling pane. Pass Library's filtered rows to submitRows. */
internal class ProjectWorkspaceCard(
    context: Context,
    private val project: Project,
    onAdd: (View) -> Unit,
    onProjectMenu: (View) -> Unit,
    onOpen: (Document) -> Unit,
    onFileMenu: (View, Document) -> Unit,
    showCounts: Boolean = true,
    onShowAll: (() -> Unit)? = null,
    onFolder: ((View, ProjectRow.Folder) -> Unit)? = null,
    onToggle: (() -> Unit)? = null,
    onCloseFolders: (() -> Unit)? = null,
    pinned: Boolean = false,
) : LinearLayout(context) {
    private val ui = StudioUi(context)
    private val rows = FileRows(ui, onOpen, onFileMenu, onShowAll, onFolder, onCloseFolders)
    val filePane: ListView = FileListPane(ui).apply { adapter = rows }

    init {
        with(ui) {
            orientation = VERTICAL
            layoutDirection = LAYOUT_DIRECTION_LTR
            layoutParams = LayoutParams(FULL, WRAP)
            background = surface(p.activeProject, 17, ColorUtils.setAlphaComponent(p.ink, 20))
            addView(cardHeading(project, showCounts, onAdd, onProjectMenu, onToggle, pinned), FULL, WRAP)
            addView(filePane, LayoutParams(FULL, WRAP).apply { setMargins(dp(8), 0, dp(8), dp(8)) })
            submitRows(project.rows(Filter(), emptySet(), false, emptyMap()))
        }
    }

    fun submitRows(
        items: List<ProjectRow>,
        activeId: String = project.activeId,
        workingIds: Set<String> = emptySet(),
        showDetails: Boolean = false,
        tabCounts: Map<String, Int> = emptyMap(),
        compact: Boolean = false,
        sidebar: Map<String, SidebarFile> = emptyMap(),
    ) {
        rows.items = items
        rows.activeId = activeId
        rows.workingIds = workingIds
        rows.showDetails = showDetails
        rows.tabCounts = tabCounts
        rows.compact = compact
        rows.sidebar = sidebar
        rows.notifyDataSetChanged()
    }
}

private val StudioUi.paneFill get() = ColorUtils.blendARGB(p.paper, p.activeProject, .10f)

private class FileListPane(private val ui: StudioUi) : ListView(ui.ctx) {
    init {
        with(ui) {
            background = surface(paneFill, 12, ColorUtils.setAlphaComponent(p.ink, 28))
            setPadding(dp(6), dp(6), dp(6), dp(6))
            clipToOutline = true
            divider = ColorDrawable(Color.TRANSPARENT)
            dividerHeight = dp(4)
            selector = ColorDrawable(Color.TRANSPARENT)
            isNestedScrollingEnabled = true
            isScrollbarFadingEnabled = false
            scrollBarStyle = SCROLLBARS_INSIDE_OVERLAY
            isSaveEnabled = false
            setItemsCanFocus(true)
        }
    }

    override fun onMeasure(widthMeasureSpec: Int, heightMeasureSpec: Int) {
        // Library can host this card in an unbounded scroll container. Reserve space for switchers.
        val cap = ui.dp((resources.configuration.screenHeightDp - 320).coerceAtLeast(180))
        val available = if (MeasureSpec.getMode(heightMeasureSpec) == MeasureSpec.UNSPECIFIED) cap
            else minOf(cap, MeasureSpec.getSize(heightMeasureSpec))
        super.onMeasure(widthMeasureSpec, MeasureSpec.makeMeasureSpec(available, MeasureSpec.AT_MOST))
    }
}

private class FileRows(
    private val ui: StudioUi,
    private val onOpen: (Document) -> Unit,
    private val onFileMenu: (View, Document) -> Unit,
    private val onShowAll: (() -> Unit)?,
    private val onFolder: ((View, ProjectRow.Folder) -> Unit)?,
    private val onCloseFolders: (() -> Unit)?,
) : BaseAdapter() {
    var items = emptyList<ProjectRow>()
    var activeId = ""
    var workingIds = emptySet<String>()
    var showDetails = false
    var tabCounts = emptyMap<String, Int>()
    var compact = false
    var sidebar = emptyMap<String, SidebarFile>()

    override fun getCount() = items.size
    override fun getItem(position: Int) = items[position]
    override fun getItemId(position: Int) = position.toLong()
    override fun getItemViewType(position: Int) = if (items[position] is ProjectRow.File) 0 else IGNORE_ITEM_VIEW_TYPE

    override fun getView(position: Int, recycled: View?, parent: ViewGroup): View = with(ui) {
        when (val entry = items[position]) {
            is ProjectRow.File -> {
                val holder = recycled?.tag as? FileHolder ?: FileHolder()
                holder.bind(entry)
                holder.view
            }
            ProjectRow.Pinned -> section("Pinned", R.drawable.project_card_pin)
            ProjectRow.Folders -> section("Folders", R.drawable.project_card_folder).apply {
                if (onCloseFolders != null) addView(actionIcon(R.drawable.project_card_x, "Close folders", 44) {
                    onCloseFolders.invoke()
                })
            }
            is ProjectRow.Folder -> section(entry.name, R.drawable.project_card_folder_open).apply {
                if (onFolder != null) {
                    minimumHeight = dp(44)
                    foreground = feedback()
                    contentDescription = "More · ${entry.name}"
                    setOnClickListener { onFolder.invoke(it, entry) }
                }
            }
            ProjectRow.ShowAll -> section("Show all files", R.drawable.project_card_chevron_down).apply {
                isAccessibilityHeading = false
                minimumHeight = dp(44)
                foreground = feedback()
                if (onShowAll != null) setOnClickListener { onShowAll.invoke() }
            }
            is ProjectRow.Label -> text(entry.value, TypeScale.BodySmall, p.muted).apply {
                setPadding(dp(10), dp(7), dp(10), dp(7))
            }
        }
    }

    private fun StudioUi.section(name: String, symbol: Int) = row().apply {
        inset(10, 5, 5)
        isAccessibilityHeading = true
        addView(icon(symbol, p.muted, 13))
        addView(text(name, TypeScale.LabelLarge, p.muted, 1).apply {
            setPadding(dp(6), 0, dp(10), 0)
        })
        addView(View(ctx).apply { setBackgroundColor(p.line) }, LinearLayout.LayoutParams(0, dp(1), 1f))
    }

    private inner class FileHolder {
        private val type = ui.icon(R.drawable.tree_file_text, ui.p.muted, 16)
        private val title = ui.text("", lines = 1)
        private val detail = ui.text("", TypeScale.BodySmall, ui.p.muted, 1).apply {
            textSize = EdzetUi.FS_11_5
            maxWidth = ui.dp(80)
        }
        private val count = ui.countPill()
        private val open = with(ui) {
            row().apply {
                setPadding(dp(10), 0, 0, 0)
                addView(type)
                fill(title.apply { setPadding(dp(9), 0, dp(6), 0) })
                addView(detail)
                addView(count, LinearLayout.LayoutParams(WRAP, WRAP).apply { leftMargin = dp(5) })
                foreground = InsetDrawable(feedback(), 0, dp(4), 0, dp(4))
            }
        }
        private val menu = with(ui) {
            actionIcon(R.drawable.tree_ellipsis, "More", 44) { onFileMenu(it, document) }
        }
        private lateinit var document: Document
        val view = with(ui) {
            row().apply {
                tag = this@FileHolder
                addView(open, LinearLayout.LayoutParams(0, dp(44), 1f))
                addView(menu)
                open.setOnClickListener { onOpen(document) }
                open.setOnLongClickListener { onFileMenu(it, document); true }
            }
        }

        fun bind(entry: ProjectRow.File) = with(ui) {
            val doc = entry.doc
            val live = sidebar[doc.id]
            val height = dp(if (compact) 36 else 44)
            open.layoutParams.height = height
            menu.layoutParams.height = height
            val pad = (height - dp(18)) / 2
            menu.setPadding(dp(13), pad, dp(13), pad)
            document = doc
            val current = doc.id == activeId
            val working = doc.id in workingIds
            val fill = if (current) ColorUtils.blendARGB(paneFill, p.accentSolid, .10f) else paneFill
            val tint = when {
                working -> ProjectCardGlow(ctx.resources.displayMetrics.density, p, fill)
                current -> surface(fill, 9)
                else -> null
            }
            view.background = tint?.let { InsetDrawable(it, 0, dp(4), 0, dp(4)) }
            // InsetDrawable reports padding. Keep the hit areas at 44dp and inset only the paint.
            view.setPadding(0, 0, 0, 0)
            type.setImageResource(doc.fileSymbol)
            type.setColorFilter(fileColor(doc.fileType))
            title.text = doc.displayTitle
            title.textSize = if (doc.displayTitle.any { it in '\u0780'..'\u07bf' }) EdzetUi.FS_16 else EdzetUi.FS_CONTROL
            title.typeface = Typeface.create(Typeface.DEFAULT, if (current) 650 else 500, false)
            detail.text = when {
                working -> "Working"
                !live?.save.isNullOrBlank() -> live.save
                (live?.checks ?: 0) > 0 -> "Checks · ${live?.checks}"
                showDetails -> doc.metric
                else -> ""
            }
            detail.setTextColor(when {
                working -> p.success
                live?.save == "Not saved" || live?.save == "Conflict" -> p.danger
                else -> p.muted
            })
            detail.visibility = if (detail.text.isBlank()) View.GONE else View.VISIBLE
            val tabs = tabCounts[doc.id]
            val total = tabs ?: doc.chats
            count.text = total.toString()
            count.visibility = if (total > 0) View.VISIBLE else View.GONE
            open.isSelected = current
            open.contentDescription = buildList {
                add(doc.displayTitle)
                add(doc.fileLabel)
                entry.snippet?.let { add(it) }
                if (detail.text.isNotBlank()) add(detail.text.toString())
                if (total > 0) add("$total " + (if (tabs != null) "tab" else "chat") + if (total == 1) "" else "s")
            }.joinToString(", ")
            menu.contentDescription = "More · ${doc.displayTitle}"
            menu.tooltipText = menu.contentDescription
        }
    }
}
