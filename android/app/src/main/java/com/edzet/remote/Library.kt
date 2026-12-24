package com.edzet.remote

import android.content.Context
import android.text.InputType
import android.view.KeyEvent
import android.view.View
import android.view.inputmethod.EditorInfo
import android.view.inputmethod.InputMethodManager
import android.widget.EditText
import androidx.core.widget.doAfterTextChanged

internal class Library(
    context: Context,
    private var project: Project,
    private val filter: Filter,
    private val open: (Document) -> Unit,
    private val refresh: () -> Unit,
    private val connection: () -> Unit,
    private val action: (String, String, String) -> Unit = { _, _, _ -> },
    private val canSwitchProjects: Boolean = false,
    private val switchProjects: (View) -> Unit = {},
    private val online: Boolean = true,
    private val activate: (DesktopProject) -> Unit = {},
) : StudioUi(context) {
    private var sidebar = emptyMap<String, SidebarFile>()
    private var selectedId: String? = null
    private val activeId get() = selectedId ?: sidebar.entries.firstOrNull { it.value.active }?.key ?: project.activeId
    private val prefs = ctx.getSharedPreferences("edzet.files-view", Context.MODE_PRIVATE)
    private val pinKey = "files.${project.id}"
    private val projectKey = "project.${project.id}"
    private val pins = prefs.getStringSet(pinKey, emptySet()).orEmpty().toMutableSet()
    private val options = linkedMapOf("focus" to "Focus on active files", "compact" to "Compact rows",
        "summary" to "Show project counts", "details" to "Show content counts")
    private fun enabled(key: String) = prefs.getBoolean(key, key == "summary")
    private val others = column()
    private val panel = column()
    private val header = FilesHeaderBar(ctx, online, connection, onProjects = switchProjects.takeIf { canSwitchProjects })
    private var card: ProjectWorkspaceCard? = null
    private val files get() = card?.filePane
    private val freshness = text("", TypeScale.BodySmall, p.muted).apply {
        visibility = View.GONE
        text = "Live status unavailable · Showing saved files"
        maxLines = 2
        setPadding(dp(10), 0, dp(10), dp(6))
        accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
    }
    private val search = EditText(ctx)
    private val announcement = text("", TypeScale.BodySmall, p.accent)
    private var hits = emptyMap<String, String>()
    private var rows = emptyList<ProjectRow>()

    private val swipe = androidx.swiperefreshlayout.widget.SwipeRefreshLayout(ctx).apply {
        setColorSchemeColors(p.accent)
        setOnRefreshListener { refreshAll() }
    }
    private val quota = UsageFooterView(ctx) { usage(true) }.apply { visibility = View.GONE }

    private fun refreshAll() {
        val link = sidebarLink ?: return refreshed()
        refresh()
        usage(true)
        loadProjects(link)
    }

    fun disconnected() {
        sidebarLink = null
        refreshed()
        header.setConnected(false)
        swipe.isEnabled = false
    }
    fun refreshed() { swipe.isRefreshing = false }
    fun invalidateSidebar() { nextPoll = 0; pollSidebar() }

    private fun usage(refresh: Boolean) {
        val link = sidebarLink ?: return
        if (!link.supports("parity_v1")) return
        quota.loading()
        link.sendRich("usage", project, fields = mapOf("refresh" to refresh)) { reply ->
            if (sidebarLink === link) quota.render(reply.json)
        }
    }

    private fun loadProjects(link: Remote) {
        if (!canSwitchProjects || !link.supports("projects")) return
        link.send("projects", project, null) { reply ->
            if (sidebarLink !== link || !reply.optBoolean("ok")) return@send
            others.removeAllViews()
            reply.desktopProjects().filterNot { it.active || it.id == project.id }.forEach { other ->
                others.addView(InactiveProjectCard(ctx, other) {
                    if (sidebarLink === link) activate(it)
                })
            }
        }
    }

    private var sidebarLink: Remote? = null
    private var sidebarRev = ""
    private var expires = 0L
    private var nextPoll = 0L
    private var nextList = android.os.SystemClock.elapsedRealtime() + 6000

    fun replace(next: Project) {
        if (project == next) return
        val first = files?.firstVisiblePosition ?: filter.first
        project = next
        selectedId = selectedId?.takeIf { id -> next.files.any { it.id == id } }
        sidebar = emptyMap()
        card = null
        sidebarRev = ""
        nextPoll = 0
        hits = emptyMap()
        update(first)
        requestText()
    }

    fun watchSidebar(link: Remote) {
        sidebarLink = link
        header.setConnected(true)
        quota.visibility = if (link.supports("parity_v1")) View.VISIBLE else View.GONE
        usage(false)
        others.removeAllViews()
        loadProjects(link)
        swipe.isEnabled = true
        nextPoll = 0
        nextList = android.os.SystemClock.elapsedRealtime() + if (link.relay) 12000L else 6000L
    }

    fun selectFile(id: String) {
        if (selectedId == id) return
        selectedId = id
        update()
    }

    internal fun showSidebar(snapshot: Map<String, SidebarFile>?) {
        freshness.visibility = if (snapshot == null) View.VISIBLE else View.GONE
        if (snapshot == null) sidebarRev = ""
        if (sidebar == snapshot.orEmpty()) return
        sidebar = snapshot.orEmpty()
        update()
    }

    private fun pollSidebar() {
        val link = sidebarLink ?: return
        val now = android.os.SystemClock.elapsedRealtime()
        if (expires != 0L && now >= expires) {
            expires = 0
            showSidebar(null)
        }
        if (link.busy || !panel.isShown || panel.windowVisibility != View.VISIBLE) return
        val listInterval = if (link.supports("push")) 60000L else if (link.relay) 12000L else 6000L
        val pollInterval = if (link.supports("push")) 20000L else if (link.relay) 4000L else 2000L
        if (now >= nextList) {
            nextList = now + listInterval
            return refresh()
        }
        if (project.noProject || now < nextPoll) return
        nextPoll = now + pollInterval
        val fields = if (sidebarRev.isNotEmpty()) mapOf("rev" to sidebarRev) else emptyMap()
        link.send("sidebar", project, null, fields = fields) { reply ->
            if (!panel.isAttachedToWindow || link !== sidebarLink) return@send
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
            quota.tick(now)
            panel.postDelayed(this, 1000)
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
        setBackgroundColor(p.chrome)
        addView(header, FULL, dp(48))
        if (!project.noProject) addView(searchBar(), FULL, dp(48))
        announcement.apply {
            visibility = View.GONE
            maxLines = 4
            setPadding(dp(10), dp(3), dp(10), dp(6))
            accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
        }
        addView(announcement, FULL, WRAP)
        addView(freshness, FULL, WRAP)
        panel.addOnAttachStateChangeListener(object : View.OnAttachStateChangeListener {
            override fun onViewAttachedToWindow(v: View) { clock.run() }
            override fun onViewDetachedFromWindow(v: View) { v.removeCallbacks(clock) }
        })
        swipe.addView(androidx.core.widget.NestedScrollView(ctx).apply {
            addView(column().apply {
                inset(12, 6, 12)
                addView(panel, FULL, WRAP)
                addView(others, FULL, WRAP)
            }, FULL, WRAP)
        }, FULL, FULL)
        fill(swipe)
        addView(quota, FULL, WRAP)
        update(filter.first)
        requestText()
    }

    private fun searchBar() = row().apply {
        setPadding(dp(12), 0, dp(4), 0)
        val clear = historyAction(R.drawable.project_card_x, "Clear search", {
            search.text.clear()
            search.requestFocus()
        }, 16)
        clear.visibility = if (filter.query.isEmpty()) View.GONE else View.VISIBLE
        fill(row().apply {
            val field = this
            val magnifier = icon(R.drawable.ic_search, p.muted, 15)
            fun paintField(focused: Boolean) {
                val shape = if (focused) surface(p.paper, 18, p.focusRing) else surface(p.hover, 18)
                field.background = android.graphics.drawable.InsetDrawable(shape, 0, dp(6), 0, dp(6))
                field.setPadding(dp(12), 0, 0, 0)
            }
            paintField(false)
            addView(magnifier)
            addView(View(ctx), dp(8), 1)
            fill(search.apply {
                background = null
                minimumHeight = dp(48)
                setPadding(0, 0, 0, 0)
                textSize = 13f
                setOnFocusChangeListener { _, focused -> paintField(focused) }
                setHintTextColor(p.muted)
                setTextColor(p.ink)
                hint = "Search files"
                contentDescription = "Search file names and text"
                isSingleLine = true
                isSaveEnabled = false
                userText()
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
                        val pane = files ?: return@setOnKeyListener false
                        pane.setSelection(index)
                        pane.post { pane.getChildAt(index - pane.firstVisiblePosition)?.requestFocus() }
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
        addView(actionIcon(R.drawable.project_card_sliders_horizontal, "Files view", 48, ::viewMenu))
    }

    private fun hideKeyboard() {
        ctx.getSystemService(InputMethodManager::class.java).hideSoftInputFromWindow(search.windowToken, 0)
        search.clearFocus()
    }

    private fun select(doc: Document) {
        filter.first = files?.firstVisiblePosition ?: 0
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

    private fun update(start: Int = files?.firstVisiblePosition ?: 0) {
        if (project.noProject) {
            if (panel.childCount > 0) return
            panel.background = surface(p.paper, 17, p.line)
            panel.inset(16, 20, 20)
            panel.addView(column().apply {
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
            return
        }
        val active = card ?: ProjectWorkspaceCard(ctx, project, ::newMenu, ::projectMenu, ::select, ::fileMenu,
            showCounts = enabled("summary"),
            onShowAll = { setOption("focus", false) },
            onFolder = ::folderMenu,
            onToggle = { filter.collapsed = !filter.collapsed; update(0) },
            onCloseFolders = { filter.managingFolders = false; update(0) },
            pinned = enabled(projectKey),
        ).also {
            card = it
            panel.removeAllViews()
            panel.addView(it)
        }
        val working = sidebar.filterValues { it.startedAt != null }.keys
        val items = project.copy(activeId = activeId).rows(filter, pins, enabled("focus"), hits, working)
        rows = if (filter.query.isNotBlank() || filter.managingFolders || project.folders.isEmpty()) items
            else withFolders(items, working)
        others.visibility = if (filter.query.isNotBlank()) View.GONE else View.VISIBLE
        active.filePane.visibility = if (rows.isEmpty()) View.GONE else View.VISIBLE
        active.submitRows(rows, activeId, working, enabled("details"), compact = enabled("compact"), sidebar = sidebar)
        filter.first = start.coerceIn(0, rows.lastIndex.coerceAtLeast(0))
        active.filePane.setSelection(filter.first)
    }

    private fun withFolders(items: List<ProjectRow>, working: Set<String>): List<ProjectRow> = buildList {
        val groups = linkedMapOf<String, MutableList<ProjectRow.File>>()
        for (item in items) {
            if (item == ProjectRow.ShowAll) continue
            if (item is ProjectRow.File && item.doc.id !in pins && item.doc.id !in working &&
                item.doc.folderId in project.folders) {
                groups.getOrPut(item.doc.folderId) { mutableListOf() }.add(item)
            } else add(item)
        }
        for ((id, name) in project.folders) {
            val entries = groups[id] ?: continue
            add(ProjectRow.Folder(id, name))
            addAll(entries)
        }
        if (items.lastOrNull() == ProjectRow.ShowAll) add(ProjectRow.ShowAll)
    }

    private fun setOption(key: String, value: Boolean) {
        prefs.edit().putBoolean(key, value).apply()
        if (key == "summary" || key == projectKey) card = null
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

    private val mode get() = project.files.firstOrNull { it.id == activeId }?.fileType ?: ProjectFileType.DOC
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
        item("Refresh", R.drawable.ic_refresh) { refreshAll() }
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
}
