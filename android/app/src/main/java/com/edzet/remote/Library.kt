package com.edzet.remote

import android.content.Context
import android.text.InputType
import android.view.KeyEvent
import android.view.View
import android.view.ViewGroup
import android.view.inputmethod.EditorInfo
import android.view.inputmethod.InputMethodManager
import android.widget.BaseAdapter
import android.widget.EditText
import android.widget.ListView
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
    private val canSwitchProjects: Boolean = false,
    private val switchProjects: (View) -> Unit = {},
    private val online: Boolean = true,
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
        text = "Live status unavailable · Showing saved files"
        maxLines = 2
        setPadding(dp(10), 0, dp(10), dp(6))
        accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
    }
    private val search = EditText(ctx)
    private var searchBarView: View? = null
    private var topBarTitle: android.widget.TextView? = null
    private var topBarChat: View? = null
    private val announcement = ui.caption("", 13, p.accent)
    private var hits = emptyMap<String, String>()
    private var rows = emptyList<ProjectRow>()
    private val adapter = FilesAdapter()

    private var sidebarLink: Remote? = null
    private var sidebarRev = ""
    private var expires = 0L
    private var nextPoll = 0L
    private var nextList = android.os.SystemClock.elapsedRealtime() + 6000

    fun replace(next: Project) {
        if (project == next) return
        project = next
        ui.project = next
        ui.sidebar = emptyMap()
        sidebarRev = ""
        nextPoll = 0
        hits = emptyMap()
        update()
        requestText()
    }

    fun watchSidebar(link: Remote) {
        sidebarLink = link
        nextList = android.os.SystemClock.elapsedRealtime() + if (link.relay) 12000L else 6000L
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

    internal fun showSidebar(snapshot: Map<String, SidebarFile>?) {
        freshness.visibility = if (snapshot == null) View.VISIBLE else View.GONE
        applySidebar(snapshot.orEmpty())
        ui.updateAge(age, System.currentTimeMillis(), filter.openedAt)
    }

    private fun pollSidebar() {
        val link = sidebarLink ?: return
        val now = android.os.SystemClock.elapsedRealtime()
        if (expires != 0L && now >= expires) {
            expires = 0
            showSidebar(null)
        }
        if (link.busy || !panel.isShown || panel.windowVisibility != View.VISIBLE) return
        val listInterval = if (link.relay) 12000L else 6000L
        val pollInterval = if (link.relay) 4000L else 2000L
        if (now >= nextList) {
            nextList = now + listInterval
            return refresh()
        }
        if (project.noProject || now < nextPoll) return
        nextPoll = now + pollInterval
        val fields = if (sidebarRev.isNotEmpty()) mapOf("rev" to sidebarRev) else emptyMap()
        link.send("sidebar", project, null, fields = fields) { reply ->
            if (!files.isAttachedToWindow || link !== sidebarLink) return@send
            val err = reply.optString("error")
            if (err == "project_changed") {
                sidebarRev = ""
                nextList = android.os.SystemClock.elapsedRealtime() + listInterval
                refresh()
                return@send
            }
            if (err == "invalid") nextPoll = Long.MAX_VALUE
            val ok = reply.optBoolean("ok")
            if (ok && reply.optBoolean("unchanged")) {
                expires = android.os.SystemClock.elapsedRealtime() + pollInterval * 3
                freshness.visibility = View.GONE
                return@send
            }
            val rev = reply.optString("rev")
            if (ok && rev.isNotEmpty()) sidebarRev = rev
            val live = ok && reply.optString("projectId") == project.id && reply.optJSONArray("rows") != null
            expires = if (live) android.os.SystemClock.elapsedRealtime() + pollInterval * 3 else 0
            showSidebar(if (live) project.sidebar(reply) else null)
        }
    }

    private val clock = object : Runnable {
        override fun run() {
            val now = System.currentTimeMillis()
            pollSidebar()
            ui.updateAge(age, now, filter.openedAt)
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
        setBackgroundColor(p.canvas)
        inset(0, 0, 12)
        addView(row().apply {
            setPadding(dp(14), 0, dp(4), 0)
            val title = ui.caption(
                if (canSwitchProjects) project.name.ifBlank { "Projects" } else "Projects",
                14,
                p.ink,
            ).apply {
                typeface = android.graphics.Typeface.create(android.graphics.Typeface.DEFAULT, 600, false)
                letterSpacing = -.01f
                isAccessibilityHeading = true
            }
            topBarTitle = title
            if (canSwitchProjects) {
                fill(row().apply {
                    minimumHeight = dp(40)
                    contentDescription = "Switch project"
                    tooltipText = "Switch project"
                    foreground = feedback()
                    addView(title, android.widget.LinearLayout.LayoutParams(WRAP, WRAP))
                    addView(View(ctx), dp(4), 1)
                    addView(icon(R.drawable.project_card_chevron_down, p.muted, 14))
                    setOnClickListener { if (isAttachedToWindow) switchProjects(it) }
                })
            } else {
                fill(title)
            }
            val chatTool = ui.tool(R.drawable.tree_message_square, "Chat", 44) { chat() }
            chatTool.visibility = if (project.noProject) View.GONE else View.VISIBLE
            topBarChat = chatTool
            addView(chatTool)
            val connBtn = ui.tool(R.drawable.ic_monitor, "Connection", 44) { connection() }
            val connWrapper = android.widget.FrameLayout(ctx).apply {
                addView(connBtn, android.widget.FrameLayout.LayoutParams(dp(44), dp(40), android.view.Gravity.CENTER))
                if (online) {
                    val dot = View(ctx).apply {
                        background = android.graphics.drawable.GradientDrawable().apply {
                            shape = android.graphics.drawable.GradientDrawable.OVAL
                            setColor(if (p.dark) 0xff4ade80.toInt() else 0xff16a34a.toInt())
                            setStroke(dp(1), p.canvas)
                        }
                    }
                    addView(dot, android.widget.FrameLayout.LayoutParams(dp(8), dp(8), android.view.Gravity.TOP or android.view.Gravity.END).apply {
                        topMargin = dp(8)
                        marginEnd = dp(9)
                    })
                }
            }
            addView(connWrapper, dp(44), dp(40))
        }, FULL, dp(40))
        addView(View(ctx).apply { setBackgroundColor(p.line) }, FULL, dp(1))
        val bar = searchBar()
        searchBarView = bar
        addView(bar, FULL, dp(40))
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
            adapter = this@Library.adapter
            addOnAttachStateChangeListener(object : View.OnAttachStateChangeListener {
                override fun onViewAttachedToWindow(v: View) { clock.run() }
                override fun onViewDetachedFromWindow(v: View) { v.removeCallbacks(clock) }
            })
        }
        panel.addView(header, FULL, WRAP)
        panel.addView(files, android.widget.LinearLayout.LayoutParams(FULL, 0, 1f))
        addView(panel, android.widget.LinearLayout.LayoutParams(FULL, 0, 1f).apply {
            leftMargin = dp(6)
            rightMargin = dp(6)
        })
        update(filter.first)
        requestText()
    }

    private fun searchBar() = with(ui) {
        row().apply {
            setPadding(dp(8), dp(3), dp(1), 0)
            val clear = tool(R.drawable.project_card_x, "Clear search", 32) {
                search.text.clear()
                search.requestFocus()
            }
            clear.visibility = if (filter.query.isEmpty()) View.GONE else View.VISIBLE
            fill(row().apply {
                val field = this
                val magnifier = icon(R.drawable.ic_search, p.quiet, 14)
                fun paintField(focused: Boolean) {
                    val ring = androidx.core.graphics.ColorUtils.blendARGB(p.fieldLine, p.focusRing, .6f)
                    val shape = if (focused) box(p.paper, 6, ring) else box(p.hover, 6)
                    field.background = android.graphics.drawable.InsetDrawable(shape, 0, dp(6), 0, dp(6))
                    field.setPadding(dp(9), 0, 0, 0)
                    magnifier.setColorFilter(if (focused) p.muted else p.quiet)
                }
                paintField(false)
                addView(magnifier)
                gap(6)
                fill(search.apply {
                    background = null
                    minimumHeight = dp(44)
                    setPadding(0, 0, 0, 0)
                    textSize = 13f
                    setOnFocusChangeListener { _, focused -> paintField(focused) }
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
                        if (event.action != KeyEvent.ACTION_DOWN ||
                            android.view.inputmethod.BaseInputConnection.getComposingSpanStart(text) >= 0) return@setOnKeyListener false
                        if (key == KeyEvent.KEYCODE_DPAD_DOWN && rows.isNotEmpty()) {
                            val index = rows.indexOfFirst { it is ProjectRow.File }
                            if (index < 0) return@setOnKeyListener false
                            files.setSelection(index)
                            files.post {
                                (files.getChildAt(index - files.firstVisiblePosition)?.tag as? ProjectCard.FileRow)
                                    ?.focus()
                            }
                            true
                        } else if (key == KeyEvent.KEYCODE_ESCAPE && text.isNotEmpty()) {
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
            addView(tool(R.drawable.project_card_sliders_horizontal, "Files view", 44, ::viewMenu).apply {
                setColorFilter(p.muted)
                setPadding(dp(14), dp(12), dp(14), dp(12))
            })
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
        topBarTitle?.text = if (canSwitchProjects) project.name.ifBlank { "Projects" } else "Projects"
        topBarChat?.visibility = if (project.noProject) View.GONE else View.VISIBLE
        searchBarView?.visibility = if (project.noProject) View.GONE else View.VISIBLE
        if (project.noProject) {
            rows = emptyList()
            header.removeAllViews()
            panel.background = ui.box(ui.surface, 17, ui.border)
            panel.inset(16, 20, 20)
            header.addView(column().apply {
                gravity = android.view.Gravity.CENTER_HORIZONTAL
                addView(icon(R.drawable.project_card_folder_open, p.muted, 24))
                space(10)
                addView(text("No project open on desktop", TypeScale.TitleMedium, p.ink).apply {
                    gravity = android.view.Gravity.CENTER
                    textAlignment = View.TEXT_ALIGNMENT_CENTER
                }, FULL, WRAP)
                space(4)
                addView(text("Choose a project to open it on your desktop and browse its files here.", TypeScale.BodySmall, p.muted).apply {
                    gravity = android.view.Gravity.CENTER
                    textAlignment = View.TEXT_ALIGNMENT_CENTER
                }, FULL, WRAP)
                if (canSwitchProjects) {
                    space(14)
                    lateinit var chooseBtn: View
                    chooseBtn = button("Choose project", R.drawable.project_card_folder_open, ButtonKind.Primary) {
                        switchProjects(chooseBtn)
                    }
                    addView(chooseBtn, WRAP, WRAP)
                }
            }, FULL, WRAP)
            files.visibility = View.GONE
            adapter.notifyDataSetChanged()
            return
        }
        val searching = filter.query.isNotBlank()
        rows = project.copy(activeId = ui.activeId).rows(filter, pins, enabled("focus"), hits, workingIds())
        header.removeAllViews()
        panel.background = if (searching) null else ui.box(ui.surface, 17, ui.border)
        val gutter = if (searching) 0 else dp(10)
        files.setPadding(gutter, 0, gutter, 0)
        panel.inset(0, 0, if (searching || filter.collapsed) 0 else 10)
        ui.updateAge(age, System.currentTimeMillis(), filter.openedAt)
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

    private var visibleMenu: MenusPopup? = null

    private fun menu(anchor: View, style: MenusStyle = MenusStyle.Context, build: MenusPopup.() -> Unit) {
        visibleMenu?.dismiss()
        visibleMenu = MenusPopup(anchor, style).apply(build).also { it.show() }
    }

    private fun viewMenu(anchor: View) = menu(anchor, MenusStyle.ViewOptions) {
        options.forEach { (key, label) -> item(label, checked = enabled(key)) { setOption(key, !enabled(key)) } }
    }

    private val mode get() = project.files.firstOrNull { it.id == ui.activeId }?.fileType ?: ProjectFileType.DOC
    private fun create(kind: String, folder: String = "") {
        filter.collapsed = false
        action("create", folder, kind)
    }

    private fun newMenu(anchor: View) = menu(anchor, MenusStyle.New) {
        ProjectFileType.entries.forEach { type ->
            item(type.label, if (type == ProjectFileType.DOC) R.drawable.menus_file_plus else type.symbol) { create(type.kind) }
            if (type == ProjectFileType.PPT) item("From starter", type.symbol, false, subtype = true)
        }
        item("Folder", R.drawable.project_card_folder_plus) { create("folder") }
        divider()
        item("Import", R.drawable.project_card_file_up, false)
    }

    private fun projectMenu(anchor: View) = menu(anchor) {
        if (canSwitchProjects) {
            item("Switch project", R.drawable.project_card_folder_open) { switchProjects(anchor) }
            divider()
        }
        val type = mode
        item("New ${type.label.lowercase()}", R.drawable.menus_file_plus) { create(type.kind) }
        item("New folder", R.drawable.project_card_folder_plus) { create("folder") }
        item("Manage folders", R.drawable.project_card_folder_open, project.folders.isNotEmpty()) {
            filter.collapsed = false
            filter.managingFolders = true
            update(0)
        }
        item("Import…", R.drawable.project_card_file_up, false)
        item("Refresh", R.drawable.ic_refresh) { refresh() }
        divider()
        val pinned = enabled(projectKey)
        item(if (pinned) "Unpin project" else "Pin project",
            if (pinned) R.drawable.menus_pin_off else R.drawable.project_card_pin) { setOption(projectKey, !pinned) }
        item("Remove from sidebar", R.drawable.menus_folder_minus, false)
    }

    private fun current(doc: Document): Boolean {
        if (project.files.find { it.id == doc.id }?.version == doc.version) return true
        notice("The file changed. Check the latest version and try again.")
        return false
    }

    private fun fileMenu(anchor: View, doc: Document) = menu(anchor) {
        item("Open", R.drawable.tree_file_text, key = "↩") { if (current(doc)) select(doc) }
        val pinned = doc.id in pins
        item(if (pinned) "Unpin file" else "Pin file",
            if (pinned) R.drawable.menus_pin_off else R.drawable.project_card_pin) {
            if (!pins.add(doc.id)) pins.remove(doc.id)
            prefs.edit().putStringSet(pinKey, pins.toSet()).apply()
            update(0)
        }
        item("Rename", R.drawable.menus_pencil, key = "F2") {
            if (current(doc)) rename(doc.id, doc.title, false)
        }
        item("Duplicate", R.drawable.menus_copy, key = "Ctrl+D") {
            if (current(doc)) action("duplicate", doc.id, "")
        }
        item("Save as template", R.drawable.menus_layout_template, false)
        item("Move to…", R.drawable.menus_folder_input) { if (current(doc)) move(doc) }
        divider()
        item("Export", R.drawable.menus_file_down, false)
        divider()
        item("Linked chats", R.drawable.tree_message_square) { action("chats", doc.id, "") }
        if (doc.fileType == ProjectFileType.PPT) item("Design checks", R.drawable.menus_list_checks, false)
        if (doc.fileType == ProjectFileType.DOC) item("Document checks", R.drawable.menus_list_checks, false)
        divider()
        item("Delete", R.drawable.menus_trash, false, "⌫")
    }

    private fun folderMenu(anchor: View, folder: ProjectRow.Folder) = menu(anchor) {
        val type = mode
        val version = project.folderVersions[folder.id]
        fun valid(): Boolean {
            if (version != null && version == project.folderVersions[folder.id]) return true
            notice("The folder changed. Check the latest version and try again.")
            return false
        }
        item("New ${type.label.lowercase()}", R.drawable.menus_file_plus) {
            if (valid()) create(type.kind, folder.id)
        }
        item("Rename", R.drawable.menus_pencil, key = "F2") {
            if (valid()) rename(folder.id, folder.name, true)
        }
        item("Reorder…", R.drawable.menus_arrow_down, project.folders.size > 1) {
            if (valid()) MenusDialog(panel, "Manage folder").manage(folder.name,
                project.folders.keys.indexOf(folder.id), project.folders.size, { direction ->
                    if (valid()) action("reorderFolder", folder.id, direction)
                })
        }
        divider()
        item("Delete", R.drawable.menus_trash, false, "⌫")
    }

    private fun rename(id: String, old: String, folder: Boolean) {
        fun version() = if (folder) project.folderVersions[id] else project.files.find { it.id == id }?.version
        val expected = version()
        MenusDialog(panel, "Rename").name(old) { name ->
            if (expected == null || version() != expected) notice("The name may have changed. Check it and try again.")
            else action(if (folder) "renameFolder" else "rename", id, name)
        }
    }

    private fun move(doc: Document) {
        val siblings = project.files.filter { it.folderId == doc.folderId }
        val versions = project.folderVersions
        MenusDialog(panel, "Manage document").manage(doc.displayTitle, siblings.indexOf(doc), siblings.size,
            { direction -> if (current(doc)) action("reorder", doc.id, direction) }, doc, project.folders) { id ->
            if (current(doc)) {
                if (id.isNotEmpty() && (id !in project.folders || versions[id] != project.folderVersions[id]))
                    notice("The folder changed. Check the latest version and try again.")
                else if (id != doc.folderId) action("move", doc.id, id)
            }
        }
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
                        { select(doc) }, { fileMenu(it, doc) }, { action("chats", doc.id, "") },
                        groupStart = filter.query.isBlank() && doc.id !in pins &&
                            (rows.getOrNull(position - 1) as? ProjectRow.File)?.doc?.id in pins)
                    holder.view
                }
                is ProjectRow.Label -> {
                    val group = entry.value == "Titles" || entry.value == "In text"
                    val count = position == 0 && filter.query.isNotBlank()
                    caption(entry.value, if (group || count) 12 else 13, p.quiet, group).apply {
                        maxLines = 3
                        isAccessibilityHeading = group
                        if (count) accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
                        val pad = dp(if (filter.query.isBlank()) 14 else 8)
                        setPadding(pad, dp(if (count) 2 else 8), pad, dp(if (group) 4 else if (count) 6 else 8))
                    }
                }
                ProjectRow.Folders -> ProjectCardActions(ctx).apply {
                    gravity = android.view.Gravity.CENTER_VERTICAL
                    setPadding(dp(10), 0, dp(3), 0)
                    fill(caption("Folders", 12, p.muted))
                    val close = tool(R.drawable.project_card_x, "Close folders", 22) {
                        filter.managingFolders = false
                        update(0)
                    }
                    addView(close)
                    actions = listOf(close)
                }
                is ProjectRow.Folder -> ProjectCardActions(ctx).apply {
                    gravity = android.view.Gravity.CENTER_VERTICAL
                    val lastFolder = rows.getOrNull(position + 1) !is ProjectRow.Folder
                    val gapAfter = if (lastFolder) 7 else 0
                    minimumHeight = dp((if (enabled("compact")) 24 else 29) + gapAfter)
                    setPadding(dp(10), 0, dp(3), dp(gapAfter))
                    addView(icon(R.drawable.project_card_folder_open, p.muted, 14))
                    gap(6)
                    fill(caption(entry.name, 12, p.muted, true))
                    foreground = feedback()
                    setOnClickListener { folderMenu(it, entry) }
                    val new = tool(R.drawable.tree_plus, "New ${mode.label.lowercase()} · ${entry.name}", 22) {
                        create(mode.kind, entry.id)
                    }
                    val more = tool(R.drawable.tree_ellipsis, "More · ${entry.name}", 22) { folderMenu(it, entry) }
                    addView(new)
                    addView(more)
                    actions = listOf(new, more)
                }
                ProjectRow.Pinned -> row().apply {
                    inset(10, 5, 5)
                    addView(icon(R.drawable.project_card_pin, p.muted, 12))
                    gap(5)
                    addView(caption("Pinned", 12, p.muted))
                }
                ProjectRow.ShowAll -> row().apply {
                    inset(9, 7, 7)
                    addView(icon(R.drawable.project_card_chevron_down, p.muted, 14))
                    gap(6)
                    addView(caption("Show all files", 12, p.muted))
                    foreground = feedback()
                    setOnClickListener { setOption("focus", false) }
                }
            }
        }
    }
}
