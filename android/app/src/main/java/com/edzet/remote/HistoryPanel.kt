package com.edzet.remote

import android.content.Context
import android.graphics.Typeface
import android.text.SpannableStringBuilder
import android.text.Spanned
import android.text.style.ForegroundColorSpan
import android.view.Gravity
import android.view.KeyEvent
import android.view.View
import android.view.WindowManager
import android.view.inputmethod.EditorInfo
import android.widget.LinearLayout
import android.widget.ScrollView
import androidx.appcompat.app.AlertDialog
import androidx.core.widget.doAfterTextChanged
import org.json.JSONObject

/** The remote protocol pages active and archived titles separately. */
internal class HistoryPanel(
    context: Context,
    private val current: String,
    private val running: Boolean,
    private val model: (ChatThread) -> String,
    private val close: () -> Unit,
    private val open: (ChatThread?) -> Unit,
    private val fetch: (String, String, (JSONObject) -> Unit) -> Unit,
    private val change: (String, ChatThread, String?, () -> Unit) -> Unit,
) : StudioUi(context) {
    private data class Entry(val chat: ChatThread, val archived: Boolean, val metadata: String)
    private val entries = linkedMapOf<String, Entry>()
    private var activeCursor = ""
    private var archivedCursor: String? = null
    private var busy = false
    private var includeArchived = false
    private val search = input("Search chats").apply {
        background = null
        setPadding(0, 0, 0, 0)
        imeOptions = imeOptions or EditorInfo.IME_ACTION_SEARCH
    }
    private val clear = historyAction(R.drawable.history_close, "Clear search", { search.text.clear() }, 12).apply {
        visibility = View.GONE
        layoutParams = LinearLayout.LayoutParams(dp(48), dp(48))
        setPadding(dp(10), dp(10), dp(10), dp(10))
    }
    private val rows = column().apply {
        background = surface(p.paper, 10, p.line)
        inset(4, 4, 4)
    }
    private val note = text("", color = p.muted).apply {
        textSize = EdzetUi.FS_13
        accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
    }
    private val more = link("Load more", 0, p.muted) { load() }
    private val toggle = link("Show archived", R.drawable.history_archive, p.ink) {
        includeArchived = !includeArchived
        refresh()
        if (includeArchived && archivedCursor == null) load()
    }
    private val fresh = link("New chat", R.drawable.ic_new_chat, p.accent) { open(null) }
    private val filter = Runnable { refresh() }
    private var editing: LinearLayout? = null
    val view = column().apply {
        layoutDirection = View.LAYOUT_DIRECTION_LTR
        background = surface(p.elevated, 14)
        isFocusableInTouchMode = true
        addView(row().apply {
            minimumHeight = dp(52)
            setPadding(dp(20), 0, dp(8), 0)
            fill(text("Chat history", lines = 1).apply {
                typeface = Typeface.create(Typeface.DEFAULT, 600, false)
                textSize = EdzetUi.FS_15
                isAccessibilityHeading = true
            })
            addView(fresh)
            addView(historyAction(R.drawable.history_close, "Close", close, 16))
        }, FULL, WRAP)
        addView(ScrollView(ctx).apply {
            addView(column().apply {
                inset(20, 4, 22)
                addView(row().apply {
                    setPadding(dp(10), 0, 0, 0)
                    minimumHeight = dp(48)
                    background = surface(p.container, 8, p.line)
                    addView(icon(R.drawable.history_search, p.muted, 14))
                    addView(View(ctx), dp(7), 1)
                    fill(search)
                    addView(clear)
                    search.setOnFocusChangeListener { _, focused ->
                        background = surface(if (focused) p.paper else p.container, 8, if (focused) p.fieldLine else p.line)
                    }
                }, FULL, WRAP)
                space(4)
                addView(toggle, WRAP, WRAP)
                space(8)
                addView(note, FULL, WRAP)
                addView(rows, FULL, WRAP)
                addView(more, LinearLayout.LayoutParams(WRAP, WRAP).apply { gravity = Gravity.CENTER_HORIZONTAL })
            }, FULL, WRAP)
        }, FULL, WRAP)
        search.doAfterTextChanged {
            clear.visibility = if (it.isNullOrEmpty()) View.GONE else View.VISIBLE
            search.removeCallbacks(filter)
            search.postDelayed(filter, 180)
        }
    }

    fun fit(sheet: AlertDialog) {
        sheet.window?.apply {
            setBackgroundDrawable(surface(p.elevated, 14))
            setLayout(minOf(dp(620), ctx.resources.displayMetrics.widthPixels - dp(32)), WRAP)
            if (android.os.Build.VERSION.SDK_INT >= 30) {
                setSoftInputMode(WindowManager.LayoutParams.SOFT_INPUT_STATE_ALWAYS_HIDDEN)
            } else {
                @Suppress("DEPRECATION")
                setSoftInputMode(WindowManager.LayoutParams.SOFT_INPUT_ADJUST_RESIZE)
            }
        }
    }

    private fun input(label: String) = field(label).apply {
        setSingleLine()
        minHeight = dp(48)
        textSize = EdzetUi.FS_13
        setPadding(dp(10), 0, dp(10), 0)
        contentDescription = label
    }

    private fun link(label: String, symbol: Int, color: Int, click: () -> Unit) =
        text(label, color = color).apply {
            textSize = if (label == "Show archived") EdzetUi.FS_12 else EdzetUi.FS_13
            minHeight = dp(48)
            gravity = Gravity.CENTER
            setPadding(dp(7), 0, dp(7), 0)
            if (symbol != 0) {
                val image = ctx.getDrawable(symbol)!!.mutate()
                image.setTint(color)
                image.setBounds(0, 0, dp(14), dp(14))
                setCompoundDrawables(image, null, null, null)
                compoundDrawablePadding = dp(5)
            }
            isFocusable = true
            foreground = feedback()
            setOnClickListener { if (!busy) click() }
        }

    fun load() {
        if (busy) return
        val archived = includeArchived && (archivedCursor == null || activeCursor.isEmpty())
        busy = true
        refresh()
        fetch(if (archived) "chatArchived" else "threads",
            if (archived) archivedCursor.orEmpty() else activeCursor) { reply ->
            val items = reply.getJSONArray("items")
            for (i in 0 until items.length()) {
                val item = items.getJSONObject(i)
                val id = item.getString("id")
                entries[id] = Entry(ChatThread(id, item.optString("title").trim().ifEmpty { "New chat" },
                    ChatSettings(item.optString("harness"), item.optString("model"), item.optString("effort"))), archived, historyMetadata(item))
            }
            if (archived) archivedCursor = reply.optString("cursor") else activeCursor = reply.optString("cursor")
            busy = false
            refresh()
        }
    }

    private fun refresh() {
        val query = search.text.toString().trim()
        val hasMore = activeCursor.isNotEmpty() || (includeArchived && !archivedCursor.isNullOrEmpty())
        toggle.isSelected = includeArchived
        toggle.setTextColor(if (includeArchived) p.accent else p.ink)
        toggle.compoundDrawables[0]?.setTint(toggle.currentTextColor)
        toggle.background = if (includeArchived) surface(p.tint, 7) else null
        toggle.isEnabled = !busy
        fresh.isEnabled = !busy
        more.isEnabled = !busy
        more.visibility = if (hasMore) View.VISIBLE else View.GONE
        editing = null
        rows.removeAllViews()
        for (entry in entries.values) {
            if ((!includeArchived && entry.archived) || !entry.chat.label.contains(query, ignoreCase = true)) continue
            if (rows.childCount > 0) rows.space(2)
            rows.addView(item(entry), FULL, WRAP)
        }
        // Walk the protocol's cursors when a title is absent from the first page.
        if (!busy && query.isNotEmpty() && rows.childCount == 0 && hasMore) {
            load()
            return
        }
        rows.visibility = if (rows.childCount == 0) View.GONE else View.VISIBLE
        note.visibility = if (rows.childCount == 0) View.VISIBLE else View.GONE
        note.text = when {
            busy -> "Loading chats…"
            hasMore -> "No matches in loaded chats."
            query.isNotEmpty() -> "No chats match this search."
            includeArchived -> "No chats here yet."
            else -> "No chats here yet. Archived chats are hidden."
        }
    }

    private fun item(entry: Entry) = row().apply {
        val chat = entry.chat
        val active = current == chat.id
        val working = active && running
        setPadding(0, 0, dp(4), 0)
        if (active) background = surface(p.tint, 8)
        fill(column().apply {
            inset(10, 7, 7)
            foreground = feedback()
            isFocusable = true
            setOnClickListener { if (!busy) open(chat) }
            isEnabled = !busy && !entry.archived
            addView(text(chat.label, color = if (entry.archived) p.muted else p.ink, lines = 1).apply {
                textSize = EdzetUi.FS_13
                typeface = Typeface.create(Typeface.DEFAULT, 500, false)
            }, WRAP, WRAP)
            val meta = SpannableStringBuilder(listOf(model(chat), entry.metadata).filter { it.isNotBlank() }.joinToString("  "))
            for (flag in listOfNotNull("Open now".takeIf { active }, "Working".takeIf { working },
                    "Archived".takeIf { entry.archived })) {
                if (meta.isNotEmpty()) meta.append("  ")
                meta.append(flag.replace(' ', '\u00a0'), ForegroundColorSpan(p.accent), Spanned.SPAN_EXCLUSIVE_EXCLUSIVE)
            }
            if (meta.isNotEmpty()) {
                space(2)
                addView(row().apply {
                    if (chat.settings.harness.isNotEmpty()) {
                        addView(providerIcon(chat.settings.harness, 13))
                        addView(View(ctx), dp(8), 1)
                    }
                    fill(text("", TypeScale.BodySmall, p.muted).apply { text = meta })
                }, FULL, WRAP)
            }
        })
        fun action(symbol: Int, label: String, click: () -> Unit) {
            addView(historyAction(symbol, "$label ${chat.label}", click).apply {
                isEnabled = !busy && !working
                if (working) alpha = .45f
            })
        }
        if (entry.archived) action(R.drawable.history_restore, "Unarchive") { write(entry, "chatRestore") }
        else {
            action(R.drawable.history_pencil, "Rename") { rename(this, entry) }
            action(R.drawable.history_archive, "Archive") { write(entry, "chatArchive") }
        }
    }

    private fun rename(row: LinearLayout, entry: Entry) {
        search.removeCallbacks(filter)
        editing?.let { previous ->
            val index = rows.indexOfChild(previous)
            rows.removeViewAt(index)
            rows.addView(item(previous.tag as Entry), index, LinearLayout.LayoutParams(FULL, WRAP))
        }
        editing = row
        row.tag = entry
        val title = input("Chat title").apply {
            setText(entry.chat.label)
            background = surface(p.elevated, 8, p.fieldLine)
            imeOptions = imeOptions or EditorInfo.IME_ACTION_DONE
        }
        fun save() {
            val name = title.text.toString().trim()
            if (name.isBlank() || name == entry.chat.label) refresh()
            else if (validChatTitle(name)) write(entry, "chatRename", name)
        }
        val submit = historyAction(R.drawable.history_check, "Save title", ::save)
        title.doAfterTextChanged {
            submit.isEnabled = validChatTitle(it.toString().trim())
            submit.alpha = if (submit.isEnabled) 1f else .45f
        }
        title.setOnEditorActionListener { _, action, event ->
            val done = action == EditorInfo.IME_ACTION_DONE ||
                (event?.keyCode == KeyEvent.KEYCODE_ENTER && event.action == KeyEvent.ACTION_DOWN)
            if (done) save()
            done
        }
        title.setOnKeyListener { _, key, event ->
            if (key != KeyEvent.KEYCODE_ESCAPE) false else {
                if (event.action == KeyEvent.ACTION_UP) refresh()
                true
            }
        }
        row.removeAllViews()
        row.setPadding(dp(8), 0, dp(4), 0)
        row.fill(title)
        row.addView(submit)
        row.addView(historyAction(R.drawable.history_close, "Cancel rename", ::refresh))
        title.requestFocus()
        title.selectAll()
    }

    private fun write(entry: Entry, op: String, name: String? = null) {
        if (busy) return
        busy = true
        refresh()
        change(op, entry.chat, name) {
            entries[entry.chat.id] = if (name != null) entry.copy(chat = entry.chat.copy(label = name))
                else entry.copy(archived = op == "chatArchive")
            busy = false
            refresh()
        }
    }
}

private fun historyMetadata(item: org.json.JSONObject): String {
    val count = item.optInt("count", -1)
    if (count < 0) return ""
    val label = if (count == 1) "1 message" else "$count messages"
    val at = runCatching { java.time.Instant.parse(item.optString("at")) }.getOrNull() ?: return label
    val minutes = Math.round((System.currentTimeMillis() - at.toEpochMilli()) / 60000.0)
    val hours = Math.round(minutes / 60.0)
    val days = Math.round(hours / 24.0)
    val time = when {
        minutes < 1 -> "Just now"
        minutes < 60 -> "${minutes}m ago"
        hours < 24 -> "${hours}h ago"
        days < 7 -> "${days}d ago"
        else -> java.time.format.DateTimeFormatter.ofPattern("MMM d, yyyy", java.util.Locale.ENGLISH)
            .withZone(java.time.ZoneId.systemDefault()).format(at)
    }
    return label.replace(' ', '\u00a0') + "  " + time.replace(' ', '\u00a0')
}
