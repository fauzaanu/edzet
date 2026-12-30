package com.edzet.remote

import android.app.Dialog
import android.content.Context
import android.graphics.Color
import android.graphics.Typeface
import android.graphics.drawable.ColorDrawable
import android.graphics.drawable.InsetDrawable
import android.view.Gravity
import android.view.MotionEvent
import android.view.View
import android.view.ViewGroup
import android.view.Window
import android.view.WindowManager
import android.view.inputmethod.EditorInfo
import android.widget.BaseAdapter
import android.widget.LinearLayout
import android.widget.ListView
import android.widget.TextView
import androidx.core.widget.doAfterTextChanged

/** The detached body and the dialog use the same chrome and content measurements. */
internal class BottomSheetHost(context: Context) : StudioUi(context) {
    private val phone get() = !WorkspaceState(width = ctx.resources.configuration.screenWidthDp).rail

    fun body(title: String, content: View, onClose: () -> Unit) = column().apply {
        layoutDirection = View.LAYOUT_DIRECTION_LTR
        accessibilityPaneTitle = title
        background = if (phone) surface(p.paper, 0).apply {
            val r = dp(20).toFloat()
            cornerRadii = floatArrayOf(r, r, r, r, 0f, 0f, 0f, 0f)
        } else surface(p.paper, 16, p.line)
        val header = column().apply {
            if (phone) {
                addView(View(ctx).apply { background = surface(p.bezel, 2) },
                    LinearLayout.LayoutParams(dp(36), dp(4)).apply {
                        gravity = Gravity.CENTER_HORIZONTAL
                        topMargin = dp(10)
                        bottomMargin = dp(2)
                    })
            } else space(6)
            addView(row().apply {
                setPadding(dp(16), 0, dp(6), 0)
                fill(text(title, TypeScale.TitleLarge, lines = 1).apply { isAccessibilityHeading = true })
                addView(historyAction(R.drawable.history_close, "Close", onClose).apply {
                    setPadding(dp(12), dp(12), dp(12), dp(12))
                }, dp(44), dp(44))
            }, FULL, dp(48))
        }
        if (phone) enablePullDown(header, this, onClose)
        addView(header, FULL, WRAP)
        addView(divider())
        addView(content, LinearLayout.LayoutParams(FULL, WRAP, 1f).apply {
            setMargins(dp(16), dp(16), dp(16), dp(16))
        })
    }

    // Only the header owns this gesture. Scrolling and selecting text in the body stay native.
    private fun enablePullDown(header: View, sheet: View, close: () -> Unit) {
        var start = 0f
        header.setOnTouchListener { _, event ->
            when (event.actionMasked) {
                MotionEvent.ACTION_DOWN -> {
                    sheet.animate().cancel()
                    start = event.rawY - sheet.translationY
                }
                MotionEvent.ACTION_MOVE -> sheet.translationY = (event.rawY - start).coerceAtLeast(0f)
                MotionEvent.ACTION_UP, MotionEvent.ACTION_CANCEL -> {
                    if (event.actionMasked == MotionEvent.ACTION_UP && sheet.translationY > minOf(dp(96).toFloat(), sheet.height * .3f)) {
                        close()
                    } else {
                        sheet.animate().translationY(0f).setDuration(160).start()
                    }
                }
            }
            true
        }
    }

    fun open(title: String, content: View): Dialog {
        val dialog = Dialog(ctx, R.style.EdzetDialog)
        dialog.requestWindowFeature(Window.FEATURE_NO_TITLE)
        dialog.setContentView(body(title, content, dialog::dismiss))
        dialog.setCanceledOnTouchOutside(true)
        dialog.window?.apply {
            setBackgroundDrawable(ColorDrawable(Color.TRANSPARENT))
            decorView.setPadding(0, 0, 0, 0)
            setGravity(if (phone) Gravity.BOTTOM else Gravity.CENTER)
            setLayout(if (phone) FULL else minOf(dp(620), dp(ctx.resources.configuration.screenWidthDp - 32)), WRAP)
            setSoftInputMode(WindowManager.LayoutParams.SOFT_INPUT_ADJUST_RESIZE)
            setDimAmount(if (p.dark) .44f else .22f)
        }
        dialog.show()
        return dialog
    }
}

/** Local filtering keeps the search editor, selection and IME mounted as remote results arrive. */
internal class QuickSwitcherView(
    context: Context,
    private val project: Project,
    recent: List<String>,
    private val onFile: (Document) -> Unit,
    private val onChat: (ChatThread) -> Unit,
    private val onProject: (DesktopProject) -> Unit,
    initial: Section = if (project.noProject) Section.PROJECTS else Section.RECENT,
) : LinearLayout(context) {
    enum class Section(val label: String) {
        RECENT("Recent"), FILES("Files"), CHATS("Chats"), PROJECTS("Projects")
    }

    private val ui = StudioUi(context)
    private val search = ui.field("Search files, chats and projects").apply {
        background = null
        minHeight = 0
        isSingleLine = true
        imeOptions = imeOptions or EditorInfo.IME_ACTION_SEARCH
        setPadding(ui.dp(9), 0, 0, 0)
    }
    private val clear = ui.historyAction(R.drawable.history_close, "Clear search", {
        search.text.clear()
        search.requestFocus()
    }).apply { setPadding(ui.dp(13), ui.dp(13), ui.dp(13), ui.dp(13)) }
    private val segments = ui.row()
    private val results = ListView(context)
    private val empty = ui.text("", color = ui.p.muted)
    private val files = project.files.map { doc ->
        val folder = project.folders[doc.folderId] ?: doc.folder
        val kind = doc.fileType
        val detail = listOf(kind.label, folder.ifBlank { doc.metric }).filter(String::isNotBlank).joinToString(" · ")
        Entry(doc.displayTitle, detail, kind.symbol, ui.fileColor(kind)) { onFile(doc) }
    }
    private val recentFiles = run {
        val index = project.files.indices.associateBy { project.files[it].id }
        (recent.mapNotNull(index::get) + project.files.indices.sortedByDescending { project.files[it].updatedAt })
            .distinct().take(12).map(files::get)
    }
    private var chats: List<Entry>? = null
    private var projects: List<Entry>? = null
    private var selected = initial
    private val adapter = ResultsAdapter()

    init {
        with(ui) {
            orientation = VERTICAL
            layoutDirection = LAYOUT_DIRECTION_LTR
            addView(row().apply {
                background = surface(p.surface, 10, p.line)
                setPadding(dp(12), 0, 0, 0)
                addView(icon(R.drawable.ic_search, p.muted, 18))
                addView(search, LayoutParams(0, FULL, 1f))
                addView(clear, dp(44), dp(44))
            }, FULL, dp(44))
            space(12)
            segments.background = surface(p.surface, 10)
            segments.inset(3, 3, 3)
            Section.entries.forEach { section ->
                segments.addView(text(section.label, TypeScale.LabelLarge, lines = 1).apply {
                    gravity = Gravity.CENTER
                    textAlignment = TEXT_ALIGNMENT_CENTER
                    foreground = feedback()
                    isFocusable = true
                    setOnClickListener { select(section) }
                }, LayoutParams(0, dp(36), 1f))
            }
            addView(segments, FULL, WRAP)
            space(8)
            empty.apply {
                gravity = Gravity.CENTER_HORIZONTAL
                textAlignment = TEXT_ALIGNMENT_CENTER
                accessibilityLiveRegion = ACCESSIBILITY_LIVE_REGION_POLITE
                setPadding(0, dp(32), 0, 0)
            }
            results.apply {
                divider = InsetDrawable(ColorDrawable(p.line), dp(44), dp(1), 0, dp(1))
                dividerHeight = dp(3)
                selector = feedback()
                isVerticalScrollBarEnabled = false
                emptyView = empty
                adapter = this@QuickSwitcherView.adapter
                setOnItemClickListener { _, _, position, _ -> this@QuickSwitcherView.adapter.getItem(position).open() }
            }
            // Keep the sheet stable as a query narrows or clears the results.
            addView(results, LayoutParams(FULL, dp(440), 1f))
            addView(empty, LayoutParams(FULL, dp(440), 1f))
            search.doAfterTextChanged { filter() }
            search.setOnEditorActionListener { _, action, _ ->
                if (action != EditorInfo.IME_ACTION_SEARCH || adapter.count == 0) false
                else {
                    adapter.getItem(0).open()
                    true
                }
            }
            select(initial)
        }
    }

    fun setChats(threads: List<ChatThread>) {
        chats = threads.map { thread ->
            val detail = listOf(thread.settings.harness, thread.settings.model)
                .filter(String::isNotBlank).joinToString(" · ").ifBlank { project.name }
            Entry(thread.label, detail, R.drawable.tree_message_square, ui.p.accent) { onChat(thread) }
        }
        if (selected == Section.CHATS || searchingAll()) filter()
    }

    fun setProjects(entries: List<DesktopProject>) {
        projects = entries.map { item ->
            val count = if (item.documents == 1) "1 file" else "${item.documents} files"
            Entry(item.name, if (item.active) "Active · $count" else count,
                if (item.active) R.drawable.project_card_folder_open else R.drawable.ic_folder,
                if (item.active) ui.p.accent else ui.p.muted) { onProject(item) }
        }
        if (selected == Section.PROJECTS || searchingAll()) filter()
    }

    fun select(section: Section) = with(ui) {
        selected = section
        search.hint = if (section == Section.RECENT) "Search files, chats and projects"
            else "Search ${section.label.lowercase()}"
        Section.entries.forEachIndexed { index, tab ->
            (segments.getChildAt(index) as TextView).apply {
                isSelected = tab == section
                background = if (isSelected) surface(p.elevated, 8, p.line) else null
                setTextColor(if (isSelected) p.ink else p.muted)
                typeface = Typeface.create(Typeface.DEFAULT, if (isSelected) 600 else 500, false)
            }
        }
        filter()
    }

    private fun searchingAll() = selected == Section.RECENT && search.text.isNotBlank()

    private fun filter() {
        val query = search.text.toString().trim()
        clear.visibility = if (search.text.isEmpty()) INVISIBLE else VISIBLE
        val entries = when (selected) {
            Section.RECENT -> if (query.isEmpty()) recentFiles else files + chats.orEmpty() + projects.orEmpty()
            Section.FILES -> files
            Section.CHATS -> chats
            Section.PROJECTS -> projects
        }
        empty.text = when {
            entries == null -> "Loading…"
            query.isNotEmpty() -> "No matches"
            selected == Section.RECENT -> "No recent files"
            else -> "No ${selected.label.lowercase()}"
        }
        adapter.items = if (query.isEmpty()) entries.orEmpty() else entries.orEmpty().filter {
            it.title.contains(query, true) || it.subtitle.contains(query, true)
        }
        adapter.notifyDataSetChanged()
        results.setSelection(0)
    }

    private class Entry(val title: String, val subtitle: String, val symbol: Int, val color: Int, val open: () -> Unit)

    private class ResultsAdapter : BaseAdapter() {
        var items = emptyList<Entry>()
        override fun getCount() = items.size
        override fun getItem(position: Int) = items[position]
        override fun getItemId(position: Int) = position.toLong()
        override fun getView(position: Int, convertView: View?, parent: ViewGroup): View {
            val row = convertView as? ShellRow ?: ShellRow(parent.context, 56)
            val item = getItem(position)
            row.bind(item.title, item.subtitle, item.symbol, item.color)
            return row
        }
    }
}
