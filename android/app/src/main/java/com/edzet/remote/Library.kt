package com.edzet.remote

import android.content.Context
import android.text.InputType
import android.view.Gravity
import android.view.KeyEvent
import android.view.View
import android.view.ViewGroup
import android.view.inputmethod.EditorInfo
import android.view.inputmethod.InputMethodManager
import android.widget.BaseAdapter
import android.widget.EditText
import android.widget.ListView
import androidx.appcompat.widget.PopupMenu
import androidx.core.widget.doAfterTextChanged

internal class Library(
    context: Context,
    private var project: Project,
    private val filter: Filter,
    private val open: (Document) -> Unit,
    private val refresh: () -> Unit,
    private val connection: () -> Unit,
    private val chat: () -> Unit = {},
    private val action: (String, String, String) -> Unit = { _, _, _ -> },
) : StudioUi(context) {
    private val ui = ProjectCard(ctx, project)
    private val prefs = ctx.getSharedPreferences("edzet.files-view", Context.MODE_PRIVATE)
    private val pinKey = "files.${project.id}"
    private val projectKey = "project.${project.id}"
    private val pins = prefs.getStringSet(pinKey, emptySet()).orEmpty().toMutableSet()
    private val options = linkedMapOf("focus" to "Focus on active files", "compact" to "Compact rows",
        "summary" to "Show project counts", "details" to "Show content counts")
    private fun enabled(key: String) = prefs.getBoolean(key, key == "summary" || key == "details")
    private val files = ListView(ctx)
    private val panel = column()
    private val header = column()
    private val age = ui.caption("", if (ui.narrow) 11 else 12)
    private val freshness = ui.caption("", 12, p.muted).apply {
        visibility = View.GONE
        setPadding(dp(10), 0, dp(10), dp(6))
        accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
    }
    private val search = EditText(ctx)
    private val announcement = ui.caption("", 13, p.accent)
    private var hits = emptyMap<String, String>()
    private var rows = emptyList<ProjectRow>()
    private val adapter = FilesAdapter()

    private var sidebarLink: Remote? = null
    private var expires = 0L
    private var nextPoll = 0L
    private var nextList = android.os.SystemClock.elapsedRealtime() + 6000

    fun replace(next: Project) {
        if (project == next) return
        project = next
        ui.project = next
        ui.sidebar = emptyMap()
        nextPoll = 0
        hits = emptyMap()
        update()
        requestText()
    }

    fun watchSidebar(link: Remote) {
        sidebarLink = link
    }

    private fun workingIds() = ui.sidebar.filterValues { it.startedAt != null }.keys

    private fun applySidebar(snapshot: Map<String, SidebarFile>) {
        if (snapshot == ui.sidebar) return
        val previous = ui.activeId
        val working = workingIds()
        ui.sidebar = snapshot
        if (working != workingIds() || enabled("focus") && previous != ui.activeId) update()
        else adapter.notifyDataSetChanged()
    }

    private fun pollSidebar() {
        val link = sidebarLink ?: return
        val now = android.os.SystemClock.elapsedRealtime()
        if (expires != 0L && now >= expires) {
            applySidebar(emptyMap())
            freshness.text = "Live status unavailable · Showing saved files"
            freshness.visibility = View.VISIBLE
        }
        if (link.busy || !panel.isShown || panel.windowVisibility != View.VISIBLE) return
        if (now >= nextList) {
            nextList = now + 6000
            return refresh()
        }
        if (now < nextPoll) return
        nextPoll = now + 2000
        link.send("sidebar", project, null) { reply ->
            if (!files.isAttachedToWindow || link !== sidebarLink) return@send
            if (reply.optString("error") == "invalid") nextPoll = Long.MAX_VALUE
            val live = reply.optBoolean("ok") && reply.optString("projectId") == project.id && reply.has("rows")
            expires = if (live) android.os.SystemClock.elapsedRealtime() + 6000 else 1
            if (live) freshness.visibility = View.GONE
            applySidebar(project.sidebar(reply))
        }
    }

    private val clock = object : Runnable {
        override fun run() {
            val now = System.currentTimeMillis()
            pollSidebar()
            val label = ui.activity(now) ?: projectAge(now, filter.openedAt)
            if (age.text != label) age.text = label
            for (i in 0 until files.childCount) (files.getChildAt(i).tag as? ProjectCard.FileRow)?.tick(now)
            files.postDelayed(this, 1000)
        }
    }

    fun view(): View = column().apply {
        if (filter.projectId != project.id) {
            if (filter.projectId.isNotEmpty()) {
                filter.query = ""
                filter.first = 0
                filter.collapsed = false
                filter.managingFolders = false
            }
            filter.projectId = project.id
            filter.openedAt = System.currentTimeMillis()
        }
        layoutDirection = View.LAYOUT_DIRECTION_LTR
        inset(6, 9, 12)
        addView(searchBar(), FULL, WRAP)
        announcement.apply {
            visibility = View.GONE
            maxLines = 4
            setPadding(dp(10), dp(3), dp(10), dp(6))
            accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
        }
        addView(announcement, FULL, WRAP)
        addView(freshness, FULL, WRAP)
        files.apply {
            divider = null
            isSaveEnabled = false
            setItemsCanFocus(true)
            setPadding(dp(9), 0, dp(9), 0)
            adapter = this@Library.adapter
            addOnAttachStateChangeListener(object : View.OnAttachStateChangeListener {
                override fun onViewAttachedToWindow(v: View) { clock.run() }
                override fun onViewDetachedFromWindow(v: View) { v.removeCallbacks(clock) }
            })
        }
        panel.addView(header, FULL, WRAP)
        panel.addView(files, FULL, WRAP)
        addView(panel, FULL, WRAP)
        update(filter.first)
        requestText()
    }

    private fun searchBar() = with(ui) {
        row().apply {
            inset(2, 0, 6)
            val clear = tool(R.drawable.project_card_x, "Clear search", 32) { search.text.clear() }
            clear.visibility = if (filter.query.isEmpty()) View.GONE else View.VISIBLE
            fill(row().apply {
                inset(9)
                background = box(p.paper, 9, p.line)
                addView(icon(R.drawable.ic_search, p.muted, 16))
                gap(7)
                fill(search.apply {
                    background = null
                    minimumHeight = dp(44)
                    setPadding(0, 0, 0, 0)
                    textSize = 14f
                    setHintTextColor(p.muted)
                    setTextColor(p.ink)
                    hint = "Search files"
                    contentDescription = "Search file names and text"
                    isSingleLine = true
                    isSaveEnabled = false
                    textDirection = View.TEXT_DIRECTION_FIRST_STRONG
                    inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS
                    imeOptions = EditorInfo.IME_ACTION_SEARCH or EditorInfo.IME_FLAG_NO_PERSONALIZED_LEARNING
                    setOnEditorActionListener { _, _, _ ->
                        hideKeyboard()
                        if (filter.query.isNotBlank()) rows.filterIsInstance<ProjectRow.File>().firstOrNull()?.let { select(it.doc) }
                        true
                    }
                    setOnKeyListener { _, key, event ->
                        if (event.action == KeyEvent.ACTION_DOWN && key == KeyEvent.KEYCODE_ESCAPE && text.isNotEmpty()) {
                            text.clear()
                            true
                        } else false
                    }
                    setText(filter.query)
                    setSelection(filter.query.length)
                    doAfterTextChanged {
                        filter.query = it.toString()
                        hits = emptyMap()
                        clear.visibility = if (filter.query.isEmpty()) View.GONE else View.VISIBLE
                        update(0)
                        requestText()
                    }
                })
                addView(clear)
            })
            addView(tool(R.drawable.project_card_sliders_horizontal, "Files view", 44, ::viewMenu))
            addView(tool(R.drawable.tree_message_square, "Chat", 44) { chat() })
            addView(tool(R.drawable.ic_monitor, "Connection", 44) { connection() })
        }
    }

    private fun hideKeyboard() {
        ctx.getSystemService(InputMethodManager::class.java).hideSoftInputFromWindow(search.windowToken, 0)
        search.clearFocus()
    }

    private fun select(doc: Document) {
        filter.first = files.firstVisiblePosition
        filter.managingFolders = false
        filter.collapsed = false
        hideKeyboard()
        open(doc)
    }

    private fun requestText() {
        if (filter.query.trim().length in 2..200) action("search", "", filter.query)
    }

    fun searchResults(query: String, snippets: Map<String, String>) {
        if (filter.query != query) return
        hits = snippets
        update()
    }

    fun notice(message: String) {
        announcement.visibility = if (message.isBlank()) View.GONE else View.VISIBLE
        announcement.text = message
    }

    private fun update(start: Int = files.firstVisiblePosition) {
        val searching = filter.query.isNotBlank()
        rows = project.copy(activeId = ui.activeId).rows(filter, pins, enabled("focus"), hits, workingIds())
        header.removeAllViews()
        panel.background = if (searching) null else ui.box(ui.surface, 12, p.line)
        panel.inset(0, 0, if (searching || filter.collapsed) 0 else 9)
        if (!searching) {
            (age.parent as? ViewGroup)?.removeView(age)
            header.addView(ui.heading(filter.collapsed, enabled("summary"), enabled(projectKey),
                { filter.collapsed = !filter.collapsed; update(0) },
                { setOption(projectKey, false) }, ::projectMenu, ::newMenu, age), FULL, WRAP)
        }
        files.visibility = if (rows.isEmpty()) View.GONE else View.VISIBLE
        adapter.notifyDataSetChanged()
        filter.first = start.coerceIn(0, rows.lastIndex.coerceAtLeast(0))
        files.setSelection(filter.first)
    }

    private fun setOption(key: String, value: Boolean) {
        prefs.edit().putBoolean(key, value).apply()
        update(0)
    }

    private inner class Menu(anchor: View) {
        private val popup = PopupMenu(ctx, anchor, Gravity.END)
        fun item(label: String, available: Boolean = true, symbol: Int = 0,
                 checked: Boolean? = null, click: () -> Unit = {}) {
            popup.menu.add(label).apply {
                isEnabled = available
                if (symbol != 0) {
                    popup.setForceShowIcon(true)
                    setIcon(symbol)
                    icon?.mutate()?.apply { setTint(p.ink); alpha = if (available) 255 else 100 }
                }
                if (checked != null) {
                    isCheckable = true
                    isChecked = checked
                }
                setOnMenuItemClickListener { if (panel.isAttachedToWindow) click(); true }
            }
        }
        fun show() = popup.show()
    }

    private fun viewMenu(anchor: View) = Menu(anchor).apply {
        options.forEach { (key, label) -> item(label, checked = enabled(key)) { setOption(key, !enabled(key)) } }
    }.show()

    private val mode get() = project.files.firstOrNull { it.id == ui.activeId }?.fileType ?: ProjectFileType.DOC
    private fun create(kind: String, folder: String = "") {
        filter.collapsed = false
        action("create", folder, kind)
    }

    private fun newMenu(anchor: View) = Menu(anchor).apply {
        ProjectFileType.entries.forEach { type ->
            item(type.label, symbol = type.symbol) { create(type.kind) }
            if (type == ProjectFileType.PPT) item("From starter", false, type.symbol)
        }
        item("Folder", symbol = R.drawable.project_card_folder_plus) { create("folder") }
        item("Import", false, R.drawable.project_card_file_up)
    }.show()

    private fun projectMenu(anchor: View) = Menu(anchor).apply {
        item("New ${mode.label.lowercase()}") { create(mode.kind) }
        item("New folder") { create("folder") }
        item("Manage folders", project.folders.isNotEmpty()) {
            filter.collapsed = false
            filter.managingFolders = true
            update(0)
        }
        item("Import…", false)
        item("Refresh") { refresh() }
        item(if (enabled(projectKey)) "Unpin project" else "Pin project") { setOption(projectKey, !enabled(projectKey)) }
        item("Remove from sidebar", false)
    }.show()

    private fun fileMenu(anchor: View, doc: Document) = Menu(anchor).apply {
        item("Open") { select(doc) }
        item(if (doc.id in pins) "Unpin file" else "Pin file") {
            if (!pins.add(doc.id)) pins.remove(doc.id)
            prefs.edit().putStringSet(pinKey, pins.toSet()).apply()
            update(0)
        }
        item("Rename") { rename(doc.id, doc.title, false) }
        item("Duplicate") { action("duplicate", doc.id, "") }
        val siblings = project.files.filter { it.folderId == doc.folderId }
        item("Reorder…", siblings.size > 1) {
            val index = siblings.indexOf(doc)
            Menu(anchor).apply {
                item("Move up", index > 0) { action("reorder", doc.id, "-1") }
                item("Move down", index in 0 until siblings.lastIndex) { action("reorder", doc.id, "1") }
            }.show()
        }
        item("Save as template", false)
        item("Move to…") { move(doc) }
        item("Export", false)
        item("Linked chats") { action("chats", doc.id, "") }
        if (doc.fileType == ProjectFileType.PPT) item("Design checks", false)
        if (doc.fileType == ProjectFileType.DOC) item("Document checks", false)
        item("Delete", false)
    }.show()

    private fun folderMenu(anchor: View, folder: ProjectRow.Folder) = Menu(anchor).apply {
        item("New ${mode.label.lowercase()}") { create(mode.kind, folder.id) }
        item("Rename") { rename(folder.id, folder.name, true) }
        item("Reorder…", project.folders.size > 1) {
            val index = project.folders.keys.indexOf(folder.id)
            Menu(anchor).apply {
                item("Move up", index > 0) { action("reorderFolder", folder.id, "-1") }
                item("Move down", index < project.folders.size - 1) { action("reorderFolder", folder.id, "1") }
            }.show()
        }
        item("Delete", false)
    }.show()

    private fun dismissOnExit(dialog: android.app.Dialog) {
        val listener = object : View.OnAttachStateChangeListener {
            override fun onViewAttachedToWindow(v: View) = Unit
            override fun onViewDetachedFromWindow(v: View) = dialog.dismiss()
        }
        panel.addOnAttachStateChangeListener(listener)
        dialog.setOnDismissListener { panel.removeOnAttachStateChangeListener(listener) }
    }

    private fun rename(id: String, old: String, folder: Boolean) {
        val input = field("Name").apply {
            isSingleLine = true
            isSaveEnabled = false
            setText(old)
            selectAll()
        }
        val version = if (folder) project.folderVersions[id] else project.files.find { it.id == id }?.version
        val dialog = androidx.appcompat.app.AlertDialog.Builder(ctx).setTitle("Rename").setView(fieldPanel(input))
            .setNegativeButton("Cancel", null).setPositiveButton("Rename") { _, _ ->
                val name = input.text.toString().trim()
                val latest = if (folder) project.folderVersions[id] else project.files.find { it.id == id }?.version
                if (latest != version) notice("The name may have changed. Check it and try again.")
                else if (name.isNotEmpty() && old != name) action(if (folder) "renameFolder" else "rename", id, name)
            }.show()
        dismissOnExit(dialog)
    }

    private fun move(doc: Document) {
        val ids = listOf("") + project.folders.keys
        val names = (listOf("Project root") + project.folders.values).toTypedArray()
        val picker = androidx.appcompat.app.AlertDialog.Builder(ctx).setTitle("Move to…")
            .setSingleChoiceItems(names, ids.indexOf(doc.folderId)) { dialog, index ->
                dialog.dismiss()
                if (project.files.find { it.id == doc.id }?.version != doc.version) {
                    notice("The file changed. Check its folder and try again.")
                } else if (ids[index] != doc.folderId) action("move", doc.id, ids[index])
            }.setNegativeButton("Cancel", null).show()
        dismissOnExit(picker)
    }

    private inner class FilesAdapter : BaseAdapter() {
        override fun getCount() = rows.size
        override fun getItem(position: Int) = rows[position]
        override fun getItemId(position: Int) = position.toLong()
        override fun getViewTypeCount() = 2
        override fun getItemViewType(position: Int) = if (rows[position] is ProjectRow.File) 1 else 0
        override fun getView(position: Int, recycled: View?, parent: ViewGroup): View = with(ui) {
            when (val entry = rows[position]) {
                is ProjectRow.File -> {
                    val holder = (recycled?.tag as? ProjectCard.FileRow) ?: FileRow()
                    val doc = entry.doc
                    holder.bind(entry, rows.getOrNull(position - 1) as? ProjectRow.File,
                        enabled("compact"), enabled("details"), filter.query.trim(),
                        { select(doc) }, { fileMenu(it, doc) }, { action("chats", doc.id, "") })
                    holder.view
                }
                is ProjectRow.Label -> caption(entry.value, 12).apply {
                    maxLines = 3
                    setPadding(dp(6), dp(8), dp(6), dp(6))
                }
                ProjectRow.Folders -> row().apply {
                    inset(10)
                    fill(caption("Folders", 12))
                    addView(tool(R.drawable.project_card_x, "Close folders") {
                        filter.managingFolders = false
                        update(0)
                    })
                }
                is ProjectRow.Folder -> row().apply {
                    inset(10)
                    addView(icon(R.drawable.project_card_folder_open, p.muted, 14))
                    gap(6)
                    fill(caption(entry.name, 13))
                    setOnClickListener { folderMenu(it, entry) }
                    addView(tool(R.drawable.tree_plus, "New ${mode.label.lowercase()} · ${entry.name}") {
                        create(mode.kind, entry.id)
                    })
                    addView(tool(R.drawable.tree_ellipsis, "More · ${entry.name}") { folderMenu(it, entry) })
                }
                ProjectRow.Pinned -> row().apply {
                    inset(10, 5, 5)
                    addView(icon(R.drawable.project_card_pin, p.muted, 12))
                    gap(5)
                    addView(caption("Pinned", 12))
                }
                ProjectRow.ShowAll -> row().apply {
                    inset(9, 12, 12)
                    addView(icon(R.drawable.project_card_chevron_down, p.muted, 14))
                    gap(6)
                    addView(caption("Show all files", 12))
                    setOnClickListener { setOption("focus", false) }
                }
            }
        }
    }
}
