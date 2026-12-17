package com.edzet.remote

import android.content.Context
import android.os.Handler
import android.os.Looper
import android.graphics.Typeface
import android.text.InputType
import android.text.TextUtils
import android.text.SpannableString
import android.text.Spanned
import android.text.style.RelativeSizeSpan
import android.text.style.StyleSpan
import android.text.style.TypefaceSpan
import android.view.View
import android.view.ViewGroup
import android.view.inputmethod.EditorInfo
import android.widget.ArrayAdapter
import android.widget.EditText
import android.widget.ListView
import android.widget.ScrollView
import androidx.appcompat.app.AlertDialog
import androidx.core.view.doOnPreDraw
import androidx.core.widget.doAfterTextChanged
import com.google.android.material.button.MaterialButton
import com.google.android.material.dialog.MaterialAlertDialogBuilder
import com.google.android.material.R as M
import org.json.JSONObject

// The weighted button gets the space left by Send, Stop or Stopping….
internal class ChatModelButton(context: Context) :
    MaterialButton(context, null, M.attr.materialButtonOutlinedStyle) {
    private var provider = ""
    private var model = ""
    private var effort = ""

    init {
        maxLines = 2
        val density = resources.displayMetrics.density
        minHeight = (52 * density).toInt()
        val side = (12 * density).toInt()
        setPaddingRelative(side, (4 * density).toInt(), side, (4 * density).toInt())
    }

    fun selection(source: String, name: String, level: String) {
        val suffix = if (level.isBlank()) "" else " · $level"
        if (provider == source && model == name && effort == suffix) return
        provider = source
        model = name
        effort = suffix
        contentDescription = if (source.isBlank()) "Choose provider" else "$source · $name$effort"
        requestLayout()
    }

    override fun onMeasure(widthMeasureSpec: Int, heightMeasureSpec: Int) {
        val available = MeasureSpec.getSize(widthMeasureSpec) - compoundPaddingLeft - compoundPaddingRight
        val full = contentDescription?.toString() ?: "Choose provider"
        fun fit(value: String, suffix: String = "") =
            TextUtils.ellipsize(value, paint, available - paint.measureText(suffix),
                TextUtils.TruncateAt.MIDDLE).toString() + suffix
        val label = when {
            provider.isBlank() || paint.measureText(full) <= available -> full
            paint.measureText(model + effort) <= available -> fit(provider) + "\n" + model + effort
            else -> fit(provider, effort) + "\n" + fit(model)
        }
        if (text.toString() != label) text = label
        super.onMeasure(widthMeasureSpec, heightMeasureSpec)
    }
}

// Only retained by the activity during reconnection to this same chat scope.
internal class ChatSnapshot(
    val projectId: String, val documentId: String?, val active: ChatThread,
    val drafts: Map<String, String>, val selections: Map<String, ChatSettings>,
    val labels: Map<Pair<String, String>, String>,
)

internal class ChatScreen(
    context: Context,
    private val remote: Remote,
    private val project: Project,
    private val file: Document?,
    private val back: () -> Unit,
    private val changed: () -> Unit,
) : StudioUi(context) {
    private val main = Handler(Looper.getMainLooper())
    private val poll = Runnable { loadMessages() }
    private val discovery = Runnable { discoverProviders() }
    private var closed = false
    private var pending = false
    private var resolving = false
    private var resolvedDefault: String? = null
    private var running = false
    private var stopping = false
    private var ready = false
    private var dialog: AlertDialog? = null
    private var thread = ""
    private var providers = emptyList<ChatChoice>()
    private var settings = ChatSettings("")
    private val modelLabels = mutableMapOf<Pair<String, String>, String>()
    private val selections = mutableMapOf<String, ChatSettings>()
    private val prefs = ctx.getSharedPreferences("edzet_chat_models", Context.MODE_PRIVATE)
    private val modelLabel get() = modelLabels[settings.harness to settings.model]
        ?: settings.model.ifEmpty { "Default" }
    private val provider get() = providers.find { it.id == settings.harness }
    private val drafts = mutableMapOf<String, String>()
    private var history = ChatHistory()
    private val bar = toolbar("New chat", back)
    private val body = column().apply { inset(16, 8, 16) }
    private val scroll = ScrollView(ctx).apply { addView(body, FULL, WRAP) }
    private val activity = column()
    private val live = text("", M.style.TextAppearance_Material3_BodyLarge).apply { visibility = View.GONE }
    private val notice = text("", color = p.danger).apply {
        accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
    }
    private val retry = button("Retry", R.drawable.ic_refresh, M.attr.materialButtonOutlinedStyle) {
        if (thread.isEmpty()) refreshChoices() else if (providers.none { it.available }) {
            request("threads", mapOf("cursor" to "")) { reply ->
                updateProviders(reply)
                ready = false
                loadMessages()
            }
        } else loadMessages()
    }
    private val composer = input("Message").apply {
        minLines = 2
        maxLines = 4
        inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_MULTI_LINE or
            InputType.TYPE_TEXT_FLAG_CAP_SENTENCES
    }
    private val picker = ChatModelButton(ctx).apply {
        setOnClickListener { if (isAttachedToWindow) showPicker() }
    }
    private val submit = button("Send", 0) {
        if (running) {
            stopping = true
            controls()
            if (!pending) stop()
        } else send()
    }

    private fun input(placeholder: String) = EditText(ctx).apply {
        hint = placeholder
        setTextColor(p.ink)
        setHintTextColor(p.muted)
        textDirection = View.TEXT_DIRECTION_FIRST_STRONG
        imeOptions = EditorInfo.IME_FLAG_NO_PERSONALIZED_LEARNING or EditorInfo.IME_FLAG_NO_EXTRACT_UI
        isSaveEnabled = false
        importantForAutofill = View.IMPORTANT_FOR_AUTOFILL_NO
    }

    fun snapshot() = ChatSnapshot(project.id, file?.id, ChatThread(thread, bar.title.toString(), settings),
        drafts + (thread to composer.text.toString()), selections.toMap(), modelLabels.toMap())

    fun view(resume: ChatSnapshot? = null): View = column().apply {
        setBackgroundColor(p.canvas)
        bar.subtitle = file?.title ?: project.name
        bar.action(R.drawable.tree_message_square, "Chat history") { showHistory() }
        bar.action(R.drawable.tree_plus, "New chat") { select(null) }
        addView(bar, FULL, WRAP)
        fill(scroll)
        addView(column().apply {
            setBackgroundColor(p.paper)
            inset(16, 6, 8)
            addView(row().apply { fill(notice); addView(retry) }, FULL, WRAP)
            addView(composer, FULL, WRAP)
            addView(row().apply { isBaselineAligned = false; fill(picker); addView(submit) }, FULL, WRAP)
        }, FULL, WRAP)
        if (resume != null && resume.projectId == project.id && resume.documentId == file?.id) {
            thread = resume.active.id
            bar.title = resume.active.label
            settings = resume.active.settings
            selections.putAll(resume.selections)
            modelLabels.putAll(resume.labels)
            drafts.putAll(resume.drafts)
            composer.setText(drafts.remove(thread).orEmpty())
            composer.setSelection(composer.length())
        }
        composer.doAfterTextChanged { controls() }
        error()
        refreshChoices()
    }

    fun close() {
        closed = true
        main.removeCallbacksAndMessages(null)
        dialog?.dismiss()
        drafts.clear()
        composer.text.clear()
    }

    private fun controls() {
        bar.menu.setGroupEnabled(0, !pending)
        picker.selection(provider?.label.orEmpty(), modelLabel, effortLabel(settings.effort))
        picker.isEnabled = ready && !pending && !running
        submit.text = when {
            stopping -> "Stopping…"
            running -> "Stop"
            else -> "Send"
        }
        submit.isEnabled = if (running) !stopping else
            ready && !pending && !resolving && composer.text.isNotBlank() && provider?.available == true
        notice.visibility = if (notice.text.isEmpty()) View.GONE else View.VISIBLE
        retry.isEnabled = !pending
    }

    private fun error(message: String = "", canRetry: Boolean = false) {
        notice.text = message
        retry.visibility = if (canRetry) View.VISIBLE else View.GONE
        controls()
    }

    private fun request(
        op: String, fields: Map<String, String>, owner: AlertDialog? = null, done: (JSONObject) -> Unit,
    ) {
        if (closed || pending) return
        main.removeCallbacks(poll)
        resolving = false
        // A dismissed picker can still have one page on the wire.
        if (remote.busy) {
            pending = true
            controls()
            remote.whenIdle {
                pending = false
                if (closed) return@whenIdle
                if (owner == null || (dialog === owner && owner.isShowing)) request(op, fields, owner, done)
                else {
                    controls()
                    if (stopping) stop() else if (running) schedule()
                }
            }
            return
        }
        pending = true
        controls()
        val contextFile = when (op) {
            "chatRename", "chatArchive", "chatRestore" -> null
            else -> file
        }
        remote.send(op, project, contextFile, fields = fields) { reply ->
            if (closed) return@send
            pending = false
            // Closing history abandons its page, including any error. A stop
            // tapped while that page was in flight still belongs to this chat.
            if (owner != null && (!owner.isShowing || dialog !== owner)) {
                controls()
                if (stopping) stop() else if (running) schedule()
                return@send
            }
            if (!reply.optBoolean("ok")) {
                if (!ready && thread.isEmpty()) body.removeAllViews()
                if (!ready && op == "messages") body.removeAllViews()
                stopping = false
                val message = when (reply.optString("error")) {
                    "busy" -> "A reply is already in progress."
                    "denied" -> if (op == "threads") "Update Edzet on your desktop to use Chat."
                        else "This chat or model is unavailable on desktop."
                    "too_large" -> "This chat is too large to load on the phone."
                    "invalid" -> "The desktop couldn’t read this request."
                    else -> when (op) {
                        "chatRename", "chatArchive", "chatRestore" -> "Couldn’t update this chat."
                        "send" -> "Couldn’t send. Check the provider on your desktop."
                        "stop" -> "Couldn’t stop the reply."
                        else -> "Couldn’t load chat. Check your desktop."
                    }
                }
                dialog?.dismiss()
                error(message, reply.optString("error") == "busy" || op in listOf("messages", "threads", "stop"))
                if (reply.optString("error") == "busy" && op == "send") loadMessages()
                else if (running && op != "messages") schedule()
            } else {
                error()
                done(reply)
            }
            controls()
        }
    }

    private fun refreshChoices() {
        body.removeAllViews()
        ready = false
        body.label("Loading chats…", color = p.muted)
        request("threads", mapOf("cursor" to "")) { reply ->
            updateProviders(reply)
            if (thread.isNotEmpty()) loadMessages() else {
                ready = true
                render()
                resolveSelection()
                scheduleDiscovery()
            }
        }
    }

    private fun updateProviders(reply: JSONObject) {
        val options = reply.getJSONArray("providers")
        providers = List(options.length()) {
            val item = options.getJSONObject(it)
            ChatChoice(item.getString("id"), item.optString("label").ifBlank { item.getString("id") },
                item.optBoolean("available", true), item.optString("source"), item.optString("reason"),
                item.optInt("quotaLeft", -1).takeIf { it in 0..100 }, item.optBoolean("defaultProvider"))
        }
        if (thread.isEmpty() && !settings.explicit && settings.model.isEmpty()) {
            settings = ChatSettings(providers.defaultChoice()?.id.orEmpty())
        }
    }

    // Resolve a new chat's saved desktop default, or just the label of an
    // existing thread. Never replace a thread or draft with a provider default.
    private fun resolveSelection() {
        val source = provider?.takeIf { it.available } ?: return
        val target = history
        val initial = settings
        val useDefault = thread.isEmpty() && !initial.explicit && initial.model.isEmpty()
        if (useDefault && source.id == resolvedDefault) return
        if (!useDefault && (initial.model.isEmpty() || (source.id to initial.model) in modelLabels)) return
        resolving = useDefault
        controls()
        val catalog = ChatCatalog(listOf(source))
        fun active() = !closed && target === history && settings == initial && !pending && dialog?.isShowing != true
        fun page() {
            if (!active()) return
            val cursor = catalog.request(source)?.second ?: return
            remote.send("chatSettings", project, null,
                fields = mapOf("harness" to source.id, "cursor" to cursor)) { reply ->
                if (!active()) return@send
                val rows = reply.chatModels(source.id)
                catalog.append(source, cursor, rows, reply.optString("cursor"))
                val selected = rows?.find { it.id == initial.model }
                if (selected != null) modelLabels[source.id to selected.id] = selected.label
                if ((useDefault || selected == null) && catalog.request(source) != null) {
                    page()
                    return@send
                }
                resolving = false
                if (useDefault) {
                    if (source !in catalog.failed) resolvedDefault = source.id
                    val saved = catalog.saved(source)
                    if (saved != null) {
                        val level = saved.preferred(initial)
                        settings = saved.choice(level)
                        modelLabels[source.id to settings.model] = saved.displayLabel(level)
                    } else if (source in catalog.failed) {
                        error("Couldn’t load saved models. Choose a model or use Default.")
                    }
                }
                controls()
            }
        }
        remote.whenIdle { page() }
    }

    private fun discoverProviders() {
        if (closed || pending || running || dialog != null || !ready || provider?.available == true) return
        val target = history
        remote.whenIdle {
            if (closed || pending || target !== history || dialog != null) return@whenIdle
            remote.send("threads", project, file, fields = mapOf("cursor" to "")) { reply ->
                if (closed || pending || target !== history || dialog != null) return@send
                if (reply.optBoolean("ok")) updateProviders(reply)
                if (provider?.available == true) {
                    error()
                    resolveSelection()
                } else scheduleDiscovery()
            }
        }
    }

    private fun scheduleDiscovery() {
        main.removeCallbacks(discovery)
        if (!closed && ready && !running && provider?.available != true && dialog == null)
            main.postDelayed(discovery, 3000)
    }

    private fun show(sheet: AlertDialog) {
        if (closed) return
        main.removeCallbacks(poll)
        dialog?.dismiss()
        dialog = sheet
        sheet.setOnDismissListener {
            if (dialog === sheet) {
                dialog = null
                scheduleDiscovery()
                if (!closed && !pending) {
                    if (running) schedule()
                    else if (ready && thread.isEmpty()) resolveSelection()
                }
            }
        }
        sheet.show()
    }

    private fun showPicker() {
        request("threads", mapOf("cursor" to "")) { reply ->
            updateProviders(reply)
            val models = ChatPicker(ctx, providers, settings, input("Search models"), ::chooseModel)
            show(models.sheet)
            var delay = 2500L
            fun active() = !closed && dialog === models.sheet && models.sheet.isShowing
            fun load() {
                if (!active()) return
                val next = models.catalog.request(models.preferred)
                if (next == null) {
                    main.postDelayed({
                        if (!active()) return@postDelayed
                        remote.send("threads", project, file, fields = mapOf("cursor" to "")) { update ->
                            if (!active()) return@send
                            if (update.optBoolean("ok")) {
                                updateProviders(update)
                                models.refresh(providers, settings)
                                if (provider?.available == true) error() else controls()
                            }
                            load()
                        }
                    }, delay)
                    delay = (delay * 2).coerceAtMost(30000L)
                    return
                }
                val (source, cursor) = next
                remote.send("chatSettings", project, null,
                    fields = mapOf("harness" to source.id, "cursor" to cursor)) { page ->
                    if (!active()) return@send
                    val rows = page.chatModels(source.id)
                    models.catalog.append(source, cursor, rows, page.optString("cursor"))
                    if (source.id == settings.harness) {
                        rows?.find { it.id == settings.model }?.let {
                            modelLabels[source.id to it.id] = it.label
                            controls()
                        }
                    }
                    models.render()
                    load()
                }
            }
            load()
        }
    }

    private fun chooseModel(option: ChatOption) {
        val model = option.model
        fun choose(level: String) {
            settings = option.choice(level)
            selections[thread] = settings
            modelLabels[settings.harness to settings.model] = option.displayLabel(level)
            prefs.edit().putString("effort:${option.key}", level)
                .putString("model:${settings.harness}", settings.model).apply()
            dialog?.dismiss()
            error()
        }
        if (model.efforts.isEmpty()) return choose("")
        val saved = prefs.getString("effort:${option.key}", null)
        val preferred = option.preferred(settings, saved)
        show(MaterialAlertDialogBuilder(ctx).setTitle("Thinking level")
            .setSingleChoiceItems(model.efforts.map(::effortLabel).toTypedArray(),
                model.efforts.indexOf(preferred)) { _, i -> choose(model.efforts[i]) }
            .setNegativeButton("Cancel", null).create())
    }

    private fun showHistory(archived: Boolean = false) {
        val choices = linkedMapOf<String, ChatThread>()
        val search = input("Search loaded chats").apply { setSingleLine() }
        val list = ListView(ctx)
        val empty = text("Loading chats…", color = p.muted)
        var cursor = ""
        lateinit var more: MaterialButton
        fun filter() {
            val visible = choices.values.filter { it.label.contains(search.text.trim(), ignoreCase = true) }
            list.adapter = object : ArrayAdapter<ChatThread>(ctx, android.R.layout.simple_list_item_1, visible) {
                override fun getView(position: Int, convertView: View?, parent: ViewGroup): View {
                    val choice = visible[position]
                    return row().apply {
                        minimumHeight = dp(52)
                        fill(text(choice.label, M.style.TextAppearance_Material3_BodyLarge, lines = 2))
                        if (!archived) addView(icon(R.drawable.tree_ellipsis, p.ink, 48, pad = 14).apply {
                            contentDescription = "More · ${choice.label}"
                            setBackgroundResource(android.R.drawable.list_selector_background)
                            setOnClickListener {
                                if (!pending && isAttachedToWindow) manage(choice)
                            }
                            isFocusable = false
                        })
                    }
                }
            }
            empty.text = when {
                choices.isNotEmpty() -> "No matching chats"
                archived -> "No archived chats"
                else -> "No chats yet"
            }
            empty.visibility = if (visible.isEmpty()) View.VISIBLE else View.GONE
            list.setOnItemClickListener { _, _, index, _ ->
                if (!pending) {
                    dialog?.dismiss()
                    if (archived) restore(visible[index]) else select(visible[index])
                }
            }
        }
        val sheet = MaterialAlertDialogBuilder(ctx).setTitle(if (archived) "Archived chats" else "Chat history")
            .setNeutralButton(if (archived) "Active" else "Archived") { _, _ -> showHistory(!archived) }
            .setNegativeButton("Close", null).create()
        fun load() {
            more.isEnabled = false
            sheet.getButton(AlertDialog.BUTTON_NEUTRAL).isEnabled = false
            request(if (archived) "chatArchived" else "threads", mapOf("cursor" to cursor), sheet) { reply ->
                sheet.getButton(AlertDialog.BUTTON_NEUTRAL).isEnabled = true
                if (!archived) updateProviders(reply)
                val items = reply.getJSONArray("items")
                for (i in 0 until items.length()) {
                    val item = items.getJSONObject(i)
                    val id = item.getString("id")
                    choices[id] = ChatThread(id, item.optString("title").ifBlank { "New chat" },
                        ChatSettings(item.optString("harness"), item.optString("model"), item.optString("effort")))
                }
                cursor = reply.optString("cursor")
                more.isEnabled = true
                more.visibility = if (cursor.isBlank()) View.GONE else View.VISIBLE
                val first = list.firstVisiblePosition
                filter()
                list.setSelection(first)
            }
        }
        more = button("Load more", 0, M.attr.materialButtonOutlinedStyle) { load() }
        search.doAfterTextChanged { filter() }
        sheet.setView(column().apply {
            inset(20)
            addView(search, FULL, WRAP)
            addView(empty, FULL, WRAP)
            addView(list, android.widget.LinearLayout.LayoutParams(FULL, dp(260), 1f))
            addView(more, FULL, WRAP)
        })
        show(sheet)
        load()
    }

    private fun manage(choice: ChatThread) {
        show(MaterialAlertDialogBuilder(ctx).setTitle(choice.label)
            .setItems(arrayOf("Rename", "Archive")) { _, index ->
                if (index == 0) rename(choice) else {
                    request("chatArchive", mapOf("thread" to choice.id)) {
                        changed()
                        if (thread == choice.id) select(null) else showHistory()
                    }
                }
            }.create())
    }

    private fun rename(choice: ChatThread) {
        val title = input("Chat title").apply {
            setSingleLine()
            setText(choice.label)
            selectAll()
        }
        val sheet = MaterialAlertDialogBuilder(ctx).setTitle("Rename chat")
            .setView(column().apply { inset(20); addView(title, FULL, WRAP) })
            .setNegativeButton("Cancel", null)
            .setPositiveButton("Save") { _, _ ->
                val name = title.text.toString().trim()
                request("chatRename", mapOf("thread" to choice.id, "message" to name)) {
                    if (thread == choice.id) bar.title = name
                    changed()
                    showHistory()
                }
            }.create()
        show(sheet)
        title.doAfterTextChanged {
            val name = it.toString().trim()
            sheet.getButton(AlertDialog.BUTTON_POSITIVE).isEnabled = validChatTitle(name)
        }
    }

    private fun restore(choice: ChatThread) {
        show(MaterialAlertDialogBuilder(ctx).setTitle("Restore chat?").setMessage(choice.label)
            .setNegativeButton("Cancel", null)
            .setPositiveButton("Restore") { _, _ ->
                request("chatRestore", mapOf("thread" to choice.id)) {
                    changed()
                    select(choice)
                }
            }.create())
    }

    private fun select(choice: ChatThread?) {
        if (closed || pending) return
        main.removeCallbacks(poll)
        drafts[thread] = composer.text.toString()
        thread = choice?.id.orEmpty()
        bar.title = choice?.label ?: "New chat"
        history = ChatHistory()
        resolvedDefault = null
        activity.removeAllViews()
        settings = selections[thread] ?: choice?.settings ?: ChatSettings("")
        running = false
        stopping = false
        ready = false
        composer.setText(drafts.remove(thread).orEmpty())
        composer.setSelection(composer.length())
        error()
        body.removeAllViews()
        if (choice == null) refreshChoices() else {
            body.label("Loading messages…", color = p.muted)
            loadMessages()
        }
    }

    private fun send() {
        if (closed || pending || resolving || !ready || provider?.available != true) return
        val selection = settings.fields()
        val message = composer.text.toString().trim()
        val wire = JSONObject().put("op", "send").put("projectId", project.id)
            .put("thread", thread.ifEmpty { "0".repeat(64) }).put("message", message)
        for ((key, value) in selection) wire.put(key, value)
        if (file != null) wire.put("documentId", file.id)
        if (wire.toString().encodeToByteArray().size > 64 * 1024) {
            error("Message too long. Shorten it and send again.")
            return
        }
        fun deliver() {
            request("send", selection + mapOf("thread" to thread, "message" to message)) {
                if (composer.text.toString().trim() == message) composer.text.clear()
                selections.remove(thread)
                running = true
                changed()
                loadMessages()
            }
        }
        if (thread.isNotEmpty()) deliver() else {
            request("newChat", selection) { reply ->
                thread = reply.getString("thread")
                selections.remove("")
                bar.title = message.lineSequence().first().take(64)
                changed()
                deliver()
            }
        }
    }

    private fun stop() {
        request("stop", mapOf("thread" to thread)) {
            stopping = false
            loadMessages()
        }
    }

    private fun schedule() {
        main.removeCallbacks(poll)
        if (!closed && !pending && dialog?.isShowing != true) main.postDelayed(poll, 750)
    }

    private fun loadMessages(earlier: Boolean = false) {
        val target = history
        val cursor = if (earlier) history.cursor else ""
        request("messages", mapOf("thread" to thread, "cursor" to cursor)) { reply ->
            val items = reply.getJSONArray("items")
            val page = List(items.length()) {
                val item = items.getJSONObject(it)
                ChatMessage(item.getString("role"), item.optString("text"), item.optString("status"))
            }.filter { it.role in listOf("assistant", "user", "tool") }
            val events = reply.optJSONArray("activity")
            val latest = buildList {
                if (events != null) for (i in 0 until events.length()) {
                    val event = events.optJSONObject(i) ?: continue
                    add(ChatActivity(event.optString("id"), event.optString("title"),
                        event.optString("status"), event.optString("summary")))
                }
            }
            if (!earlier) {
                val harness = reply.optString("harness", settings.harness)
                val previous = settings.takeIf { it.harness == harness }
                settings = selections[thread] ?: ChatSettings(harness,
                    reply.optString("model", previous?.model.orEmpty()),
                    reply.optString("effort", previous?.effort.orEmpty()))
                if (provider?.available != true) error("Choose an available provider to continue.")
            }
            val wasRunning = running
            // Only the latest page can carry the final assistant reply.
            // If it finished during pagination, fetch that page once more.
            running = reply.optBoolean("running") || (earlier && wasRunning)
            ready = true
            val redraw = history.update(page, reply.optString("cursor"), earlier)
            val follow = !earlier && !scroll.canScrollVertically(1)
            val oldHeight = body.height
            val oldY = scroll.scrollY
            if (history.updateActivity(latest, earlier)) {
                activity.removeAllViews()
                for (event in history.activity) {
                    activity.label(event.heading, M.style.TextAppearance_Material3_LabelLarge,
                        if (event.status == "failed") p.danger else p.ink)
                    if (event.summary.isNotBlank()) activity.label(event.summary, color = p.muted)
                    activity.space(8)
                }
            }
            if (redraw || wasRunning != running) render()
            val stream = reply.optString("stream").ifBlank { "Working…" }
            if (!earlier && live.text != stream) live.text = stream
            live.visibility = if (running) View.VISIBLE else View.GONE
            if (earlier || follow) scroll.doOnPreDraw {
                if (closed || target !== history) return@doOnPreDraw
                if (earlier) scroll.scrollTo(0, oldY + body.height - oldHeight)
                else scroll.scrollTo(0, body.height)
            }
            if (!running) {
                stopping = false
                scheduleDiscovery()
                if (!earlier) resolveSelection()
                if (wasRunning) changed()
            } else if (stopping) stop() else schedule()
        }
    }

    private fun formatted(source: String): CharSequence {
        val reply = chatMarkdown(source)
        return SpannableString(reply.text).apply {
            for (range in reply.ranges) {
                val span = when (range.style) {
                    ChatStyle.CODE -> TypefaceSpan("monospace")
                    ChatStyle.BOLD -> StyleSpan(Typeface.BOLD)
                    ChatStyle.HEADING -> RelativeSizeSpan(1.2f)
                }
                setSpan(span, range.start, range.end, Spanned.SPAN_EXCLUSIVE_EXCLUSIVE)
            }
        }
    }

    private fun render() {
        body.removeAllViews()
        if (history.cursor.isNotEmpty()) body.addView(button("Load earlier", 0,
            M.attr.materialButtonOutlinedStyle) { if (!pending) loadMessages(true) }, FULL, WRAP)
        if (history.messages.isEmpty() && !running) {
            body.space(20)
            body.label(if (file == null) "Chat about this project" else "Chat about this file",
                M.style.TextAppearance_Material3_TitleLarge)
            body.space(8)
            body.label("Start a conversation or open Chat history to continue one.", color = p.muted)
            if (thread.isEmpty() && providers.none { it.available }) error("No providers available on desktop.")
        }
        for (item in history.messages) {
            val message = column().apply {
                inset(16, 12, 14)
                label(listOf(item.speaker, item.outcome).filter { it.isNotEmpty() }.joinToString(" · "),
                    M.style.TextAppearance_Material3_LabelLarge, if (item.status == "failed") p.danger else p.accent)
                if (item.text.isNotEmpty()) {
                    space(4)
                    label("", M.style.TextAppearance_Material3_BodyLarge).apply {
                        text = if (item.role == "assistant") formatted(item.text) else item.text
                        setTextIsSelectable(true)
                    }
                }
            }
            body.addView(card(message).apply {
                if (item.role == "user") setCardBackgroundColor(p.tint)
            }, FULL, WRAP)
            body.space(12)
        }
        body.addView(activity, FULL, WRAP)
        body.addView(live, FULL, WRAP)
    }
}
