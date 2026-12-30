package com.edzet.remote

import android.content.Context
import android.os.Handler
import android.os.Looper
import android.graphics.Typeface
import android.text.TextUtils
import android.text.SpannableString
import android.text.Spanned
import android.view.View
import android.widget.LinearLayout
import androidx.appcompat.app.AlertDialog
import androidx.core.widget.doAfterTextChanged
import org.json.JSONObject

internal class ChatModelButton(context: Context) : StudioButton(context, ButtonKind.Quiet) {
    private val ui = StudioUi(context)
    private val chevron = context.getDrawable(R.drawable.composer_down)!!.mutate()
    private val small = android.graphics.Paint(paint).apply {
        textSize = android.util.TypedValue.applyDimension(android.util.TypedValue.COMPLEX_UNIT_SP, EdzetUi.FS_11, resources.displayMetrics)
        typeface = Typeface.create(Typeface.DEFAULT, 500, false)
    }
    private var choice: ChatChoice? = null
    private var model = ""
    private var effort = ""
    private var quota = ""
    private var compact = false
    private var showQuota = false
    private var currentMark: ComposerMark? = null

    init {
        maxLines = 1
        ellipsize = TextUtils.TruncateAt.END
        textSize = EdzetUi.FS_13
        typeface = small.typeface
        letterSpacing = .016f
        gravity = android.view.Gravity.LEFT or android.view.Gravity.CENTER_VERTICAL
        layoutDirection = View.LAYOUT_DIRECTION_LTR
        textDirection = View.TEXT_DIRECTION_FIRST_STRONG
        background = ui.composerShell(ui.p.container, ui.p.line)
        foreground = ui.composerFeedback()
        chevron.setTint(ui.p.quiet)
    }

    fun selection(provider: ChatChoice?, name: String, level: String) {
        if (choice == provider && model == name && effort == level) return
        choice = provider
        model = name
        effort = level
        quota = provider?.quotaLeft?.takeIf { it in 0..20 }?.let { "$it% left" }.orEmpty()
        contentDescription = if (provider == null) "Choose provider" else
            listOf(provider.label, name, level, quota).filter { it.isNotBlank() }.joinToString(" · ")
        tooltipText = contentDescription
        refreshLabel()
    }

    private fun refreshLabel() {
        val color = if (isEnabled) ui.p.ink else ui.p.quiet
        setTextColor(color)
        val provider = choice
        if (provider == null) {
            currentMark = null
            text = "Choose provider"
            return
        }
        val mark = ui.providerIcon(provider.id, source = provider.source, tint = color).drawable
        val span = ComposerMark(mark, ui.dp(14), gap)
        currentMark = span
        // Replace just the provider prefix. TalkBack retains the full selection
        // while Android handles bidi layout and end ellipsis for the model.
        val prefix = provider.label + " · "
        text = SpannableString(prefix + model).apply {
            setSpan(span, 0, prefix.length, Spanned.SPAN_EXCLUSIVE_EXCLUSIVE)
        }
    }

    private val gap get() = ui.dp(if (compact) 4 else 6)

    override fun setEnabled(enabled: Boolean) {
        if (enabled == isEnabled) return
        super.setEnabled(enabled)
        refreshLabel()
    }

    override fun onMeasure(widthMeasureSpec: Int, heightMeasureSpec: Int) {
        val width = MeasureSpec.getSize(widthMeasureSpec)
        // Reserve the provider mark and enough model text to identify the
        // selection. The full quota and effort stay in the accessible label.
        val effortWidth = if (effort.isEmpty()) 0 else badgeWidth() + ui.dp(11)
        val narrow = width < maxOf(ui.dp(146), ui.dp(108) + effortWidth)
        if (narrow != compact) {
            compact = narrow
            currentMark?.gap = gap
        }
        var end = ui.dp(if (compact) 7 else 9) + ui.dp(13) + gap
        if (!compact) end += effortWidth
        val quotaWidth = small.measureText(quota).toInt() + gap
        showQuota = !compact && quota.isNotEmpty() && width - end - quotaWidth >= ui.dp(84)
        if (showQuota) end += quotaWidth
        val startPad = ui.dp(if (compact) 7 else 10)
        if (paddingLeft != startPad || paddingRight != end) {
            setPadding(startPad, 0, end, 0)
        }
        super.onMeasure(MeasureSpec.makeMeasureSpec(minOf(width, ui.dp(266)), MeasureSpec.AT_MOST), heightMeasureSpec)
    }

    private fun badgeWidth() = kotlin.math.ceil(small.measureText(effort)).toInt() + ui.dp(12)

    override fun onDraw(canvas: android.graphics.Canvas) {
        super.onDraw(canvas)
        val center = height / 2
        var x = width - ui.dp(if (compact) 7 else 9) - ui.dp(13)
        val y = (height - ui.dp(13)) / 2
        chevron.setBounds(x, y, x + ui.dp(13), y + ui.dp(13))
        chevron.draw(canvas)
        if (compact) return
        val baseline = center - (small.ascent() + small.descent()) / 2
        if (showQuota) {
            x -= gap + small.measureText(quota).toInt()
            small.color = if ((choice?.quotaLeft ?: 100) <= 5) ui.p.danger else ui.p.warning
            canvas.drawText(quota, x.toFloat(), baseline, small)
        }
        if (effort.isNotEmpty()) {
            x -= gap + badgeWidth()
            small.color = ui.p.ink
            small.alpha = 15
            val r = ui.dp(6).toFloat()
            val h = ui.dp(17) / 2f
            canvas.drawRoundRect(x.toFloat(), center - h, (x + badgeWidth()).toFloat(), center + h, r, r, small)
            small.color = ui.p.muted
            canvas.drawText(effort, x + r, baseline, small)
        }
    }
}

// Only retained by the activity during reconnection to this same chat scope.
internal class ChatSnapshot(
    val projectId: String, val documentId: String?, val active: ChatThread,
    val drafts: Map<String, String>, val selections: Map<String, ChatSettings>,
    val labels: Map<Pair<String, String>, String>,
    val extras: Map<String, ComposerDraft> = emptyMap(),
)

internal class ChatScreen(
    context: Context,
    private var remote: Remote,
    private val project: Project,
    private var file: Document?,
    private val back: () -> Unit,
    private val changed: () -> Unit,
    private val getCachedCatalog: () -> ChatCatalog? = { null },
    private val saveCachedCatalog: (ChatCatalog) -> Unit = {},
    private val onProjectChanged: () -> Unit = {},
    private val openTarget: (String) -> Unit = {},
) : StudioUi(context) {
    private val main = Handler(Looper.getMainLooper())
    private var dirty = false
    private val invalidateChat = Runnable { dirty = false; loadMessages() }
    private val poll = Runnable { loadMessages() }
    private val discovery = Runnable { discoverProviders() }
    private var closed = false
    private var online = true
    private var reading = false
    private var refreshRequired = false
    private var subscribed: String? = null
    private var follow = true
    private val store = ChatStore()
    private val controller = ComposerController()
    private val sheets = SheetHost(ctx)
    private val parity get() = remote.supports("parity_v1")
    private var inspector: SubagentInspector? = null
    private val harnesses = mutableMapOf<String, String>()
    private var resolving = false
    private var resolvedDefault: String? = null
    private var running = false
    private var stopping = false
    private var sending = false
    private var sendingFile: Document? = null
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
    private val deltaState get() = store.delta
    private var threadTitle = "New chat"
    private val bar = HistoryHeader(
        context = ctx,
        project = file?.displayTitle?.takeIf { it.isNotBlank() } ?: project.name,
        history = { showHistory() },
        fresh = { select(null) },
        close = back,
        contextIcon = file?.fileSymbol ?: R.drawable.ic_folder,
        contextKind = file?.fileType?.label ?: "Project",
        follow = {
            follow = !follow
            toast.removeAllViews()
            subscribe(true)
            controls()
        },
    ).apply {
        split(false)
        onAgents = {
            when {
                store.tasks.values.any { it.running } -> scroll.scrollToPosition(agentPosition)
                store.background.isNotEmpty() -> showHistory()
                else -> timeline.latest()
            }
        }
    }
    private var agentPosition = 0
    private val timeline = TimelineAdapter(ctx)
    private val scroll = timeline.list
    private val jumpToBottom = icon(R.drawable.ic_down, p.ink, 48, pad = 14).apply {
        background = surface(p.elevated, 18, p.line)
        elevation = dp(4).toFloat()
        foreground = feedback()
        contentDescription = "Scroll to latest message"
        tooltipText = "Scroll to latest"
        visibility = View.GONE
        setOnClickListener {
            tapHaptic(it)
            timeline.latest()
            visibility = View.GONE
        }
    }
    private fun activityView(events: List<ChatActivity>) =
        ActivityViews(ctx, history.expandedGroups).render(events)
    private val live = text("", TypeScale.BodyLarge)
    private val markdown = LiveMarkdown(this, live) {
        if (!scroll.canScrollVertically(1)) timeline.latest()
    }
    private val toast = column()
    private val queued = QueuedMessagesView(ctx, ::steerQueued, ::removeQueued)
    private val actions = ActiveRunActionsView(ctx, ::queue) { send(true) }
    private val notice = text("", color = p.danger).apply {
        textSize = EdzetUi.FS_13
        setPadding(dp(2), dp(6), dp(2), dp(2))
        accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
    }
    private val retry = button("Retry", R.drawable.ic_refresh, ButtonKind.Secondary) {
        if (thread.isEmpty()) refreshChoices() else if (providers.none { it.available }) {
            request("threads", mapOf("cursor" to "")) { reply ->
                updateProviders(reply)
                ready = false
                loadMessages()
            }
        } else loadMessages()
    }
    private val composer = composerField()
    private val extras = mutableMapOf<String, ComposerDraft>()
    private val draft get() = extras.getOrPut(thread) { ComposerDraft() }
    private var skills = emptyList<String>()
    private var supported = false
    private var defaults: JSONObject? = null
    private val tools = ComposerTools(ctx, ::attach, ::options, ::dictate, ::cancelVoice)
    private val voice = Dictation(ctx, tools::voice, ::voiceResult)

    private fun voiceResult(words: String?, problem: String?) {
        if (!closed) {
            if (words != null) {
                val start = minOf(composer.selectionStart, composer.selectionEnd).coerceAtLeast(0)
                val end = maxOf(composer.selectionStart, composer.selectionEnd).coerceAtLeast(start)
                val space = if (start > 0 && !composer.text[start - 1].isWhitespace()) " " else ""
                composer.text.replace(start, end, space + words)
                composer.setSelection(start + space.length + words.length)
            }
            error(problem.orEmpty())
        }
    }

    fun cancelVoice() {
        if (voice.active) {
            voice.cancel()
            controls()
        }
    }

    private fun dictate() {
        if (voice.active) return voice.stop()
        val owner = draft
        (ctx as? MainActivity)?.microphoneAccess { allowed ->
            if (closed || draft !== owner || !composer.isAttachedToWindow) return@microphoneAccess
            if (allowed) voice.start() else error("Allow microphone access to dictate.")
            controls()
        }
    }

    private fun attach() {
        draft.problem = ""
        (ctx as? MainActivity)?.pickFiles(draft)
        tools.display(draft)
        controls()
    }

    private fun options() {
        val panel = optionsPanel(skills, draft.options ?: defaults, { dialog?.dismiss() }) {
            draft.options = it
            dialog?.dismiss()
        }
        show(sheets.create(panel))
        dialog?.window?.apply {
            setBackgroundDrawable(surface(p.elevated, EdzetUi.RADIUS_MODAL))
            setLayout(minOf(dp(620), composer.rootView.width - dp(32)), WRAP)
            val dim = android.util.TypedValue()
            ctx.resources.getValue(R.dimen.dialog_dim, dim, true)
            setDimAmount(dim.float)
        }
    }

    private fun bindDraft() {
        draft.changed = {
            tools.display(draft)
            controls()
        }
        draft.changed?.invoke()
    }

    private val picker = ChatModelButton(ctx).apply {
        setOnClickListener { if (isAttachedToWindow && isEnabled) showPicker() }
    }
    private val submit = ComposerAction(ctx).apply {
        setOnClickListener {
            if (!isAttachedToWindow || !isEnabled) return@setOnClickListener
            if (running) {
                stopping = true
                controls()
                stop()
            } else send()
        }
    }

    fun split(active: Boolean) = bar.split(active)

    fun snapshot() = ChatSnapshot(project.id, file?.id, ChatThread(thread, threadTitle, settings),
        drafts + (thread to composer.text.toString()), selections.toMap(), modelLabels.toMap(), extras.toMap())

    fun view(resume: ChatSnapshot? = null): View = column().apply {
        setBackgroundColor(p.canvas)
        addView(bar.view, FULL, WRAP)
        val transcriptFrame = android.widget.FrameLayout(ctx).apply {
            addView(scroll, android.widget.FrameLayout.LayoutParams(FULL, FULL))
            addView(jumpToBottom, android.widget.FrameLayout.LayoutParams(dp(48), dp(48), android.view.Gravity.BOTTOM or android.view.Gravity.END).apply {
                marginEnd = dp(14)
                bottomMargin = dp(12)
            })
        }
        scroll.addOnScrollListener(object : androidx.recyclerview.widget.RecyclerView.OnScrollListener() {
            override fun onScrolled(view: androidx.recyclerview.widget.RecyclerView, dx: Int, dy: Int) {
                jumpToBottom.visibility = if (scroll.canScrollVertically(1)) View.VISIBLE else View.GONE
            }
        })
        fill(transcriptFrame)
        addView(toast, FULL, WRAP)
        addView(queued, LinearLayout.LayoutParams(FULL, WRAP).apply {
            setMargins(dp(16), dp(8), dp(16), 0)
        })
        addView(actions, LinearLayout.LayoutParams(FULL, WRAP).apply {
            setMargins(dp(16), dp(8), dp(16), 0)
        })
        addView(composerPanel(composer, notice, retry, picker, submit, tools), FULL, WRAP)
        if (resume != null && resume.projectId == project.id && resume.documentId == file?.id) {
            thread = resume.active.id
            threadTitle = resume.active.label
            settings = resume.active.settings
            selections.putAll(resume.selections)
            modelLabels.putAll(resume.labels)
            drafts.putAll(resume.drafts)
            extras.putAll(resume.extras)
            composer.setText(drafts.remove(thread).orEmpty())
            composer.setSelection(composer.length())
        }
        bindDraft()
        composer.doAfterTextChanged { controls() }
        error()
        refreshChoices()
    }

    fun close() {
        closed = true
        markdown.reset()
        inspector?.dismiss()
        voice.cancel()
        draft.changed = null
        main.removeCallbacksAndMessages(null)
        dialog?.dismiss()
        drafts.clear()
        composer.text.clear()
    }

    private fun controls() {
        val editable = online && !sending && !voice.active && !draft.reading
        tools.clip.visibility = if (supported) View.VISIBLE else View.GONE
        tools.settings.visibility = tools.clip.visibility
        tools.clip.isEnabled = editable && draft.files.size < 8
        tools.mic.alpha = if (online) 1f else .6f
        tools.settings.isEnabled = editable && ready
        tools.lockFiles(sending)
        tools.mic.isEnabled = online && !sending && !draft.reading && ready
        bar.actions(editable, thread.isNotEmpty())
        picker.selection(provider, modelLabel, effortLabel(settings.effort))
        picker.isEnabled = ready && editable
        submit.update(running, sending, stopping,
            ready && editable && !resolving && (composer.text.isNotBlank() || draft.files.isNotEmpty()) && provider?.available == true)
        notice.visibility = if (notice.text.isEmpty()) View.GONE else View.VISIBLE
        if (!online) submit.isEnabled = false
        retry.isEnabled = online && !reading
        val activeThread = parity && thread.isNotEmpty()
        val canSend = editable && ready && !resolving && !stopping
        actions.bind(activeThread && running,
            canSend && controller.canQueue(composer.text.toString(), draft.files.size, draft.options != null),
            canSend && provider?.available == true && (composer.text.isNotBlank() || draft.files.isNotEmpty()))
        queued.bind(if (activeThread) store.queued else emptyList(), running && !stopping, editable)
        bar.following(parity && remote.supports("push"), online, follow)
        val agents = store.tasks.values.count { it.running }
        val count = store.background.size + agents + if (running) 1 else 0
        bar.bind(if (thread.isEmpty()) "Chat" else threadTitle, count, settings.harness)
    }

    private fun error(message: String = "", canRetry: Boolean = false) {
        notice.text = message
        retry.visibility = if (canRetry) View.VISIBLE else View.GONE
        controls()
    }

    private fun request(
        op: String, fields: Map<String, String>, owner: AlertDialog? = null, done: (JSONObject) -> Unit,
    ) {
        if (closed || !online) return
        val target = history
        val contextFile = when (op) {
            "send", "steer", "chatUpload", "newChat" -> sendingFile
            "threads" -> if (owner == null) file else null
            "chatArchived", "chatRename", "chatArchive", "chatRestore", "stop", "queue",
            "cancelQueued", "cancelSchedule", "cancelSubagent" -> null
            else -> file
        }
        remote.send(op, project, contextFile, fields = fields) { reply ->
            if (closed || target !== history || !online) return@send
            if (owner != null && (!owner.isShowing || dialog !== owner)) return@send
            if (!reply.optBoolean("ok")) {
                if (reply.optString("error") == "project_changed") {
                    dialog?.dismiss()
                    close()
                    onProjectChanged()
                    return@send
                }
                if (op == "stop") stopping = false
                if (op in listOf("send", "newChat", "chatUpload", "queue", "steer", "cancelQueued")) sending = false
                val message = if (op == "chatUpload" || (op == "send" && draft.files.isNotEmpty())) "Couldn’t send files. Check the file types and try again." else when (reply.optString("error")) {
                    "timeout" -> "No confirmation · Check desktop before trying again."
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
        ready = false
        loading("Loading chats…")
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
        supported = reply.optInt("attachmentLimit") == MAX_FILES_BYTES
        skills = reply.optJSONArray("skills")?.let { values -> List(values.length()) { values.getString(it) } }.orEmpty()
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
        fun active() = !closed && target === history && settings == initial && online && dialog?.isShowing != true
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
        if (closed || !online || running || dialog != null || !ready || provider?.available == true) return
        val target = history
        remote.whenIdle {
            if (closed || !online || target !== history || dialog != null) return@whenIdle
            remote.send("threads", project, file, fields = mapOf("cursor" to "")) { reply ->
                if (closed || !online || target !== history || dialog != null) return@send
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
        dialog?.dismiss()
        dialog = sheet
        sheet.setOnDismissListener {
            if (dialog === sheet) {
                dialog = null
                scheduleDiscovery()
                if (!closed && online) {
                    if (running) schedule()
                    else if (ready && thread.isEmpty()) resolveSelection()
                }
            }
        }
        sheets.show(sheet)
    }

    private fun showPicker() {
        val cached = getCachedCatalog()
        fun openSheet(initial: ChatCatalog?) {
            val models = ChatPicker(ctx, providers, settings, field("Search models"), initial, ::chooseModel)
            models.trigger = picker
            show(models.sheet)
            var delay = 2500L
            fun active() = !closed && dialog === models.sheet && models.sheet.isShowing
            fun load() {
                if (!active()) return
                val next = models.catalog.request(models.preferred)
                if (next == null) {
                    saveCachedCatalog(models.catalog)
                    fun refresh(manual: Boolean) {
                        if (!active() || models.onRefresh == null) return
                        models.onRefresh = null
                        if (manual) models.beginRefresh()
                        remote.send("threads", project, null, fields = mapOf("cursor" to "")) { update ->
                            if (!active()) return@send
                            val ok = update.optBoolean("ok")
                            if (ok) updateProviders(update)
                            models.refresh(providers, settings, force = manual, failed = !ok)
                            saveCachedCatalog(models.catalog)
                            if (ok && provider?.available == true) error() else controls()
                            load()
                        }
                    }
                    val retry = Runnable { refresh(false) }
                    models.onRefresh = {
                        main.removeCallbacks(retry)
                        refresh(true)
                    }
                    main.postDelayed(retry, delay)
                    delay = (delay * 2).coerceAtMost(30000L)
                    return
                }
                val (source, cursor) = next
                remote.send("chatSettings", project, null,
                    fields = mapOf("harness" to source.id, "cursor" to cursor)) { page ->
                    if (!active()) return@send
                    val rows = page.chatModels(source.id)
                    models.catalog.append(source, cursor, rows, page.optString("cursor"))
                    saveCachedCatalog(models.catalog)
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
        if (cached != null && providers.isNotEmpty()) {
            openSheet(cached)
            return
        }
        request("threads", mapOf("cursor" to "")) { reply ->
            updateProviders(reply)
            openSheet(cached)
        }
    }

    private fun chooseModel(option: ChatOption, level: String) {
        settings = option.choice(level)
        selections[thread] = settings
        modelLabels[settings.harness to settings.model] = option.displayLabel(level)
        prefs.edit().putString("effort:${option.key}", level)
            .putString("model:${settings.harness}", settings.model).apply()
        error()
    }

    private fun showHistory() {
        if (closed || !online || sending) return
        lateinit var sheet: AlertDialog
        val panel = HistoryPanel(ctx, thread, running,
            model = { choice ->
                val key = choice.settings
                modelLabels[key.harness to key.model] ?: key.model.ifBlank {
                    providers.find { it.id == key.harness }?.label ?: key.harness
                }
            },
            close = { sheet.dismiss() },
            open = { choice ->
                sheet.dismiss()
                select(choice)
            },
            fetch = { op, cursor, accept ->
                if (sheet.isShowing) request(op, mapOf("cursor" to cursor), sheet) { reply ->
                    if (op == "threads") updateProviders(reply)
                    accept(reply)
                }
            },
            change = { op, choice, name, accept ->
                val fields = mutableMapOf("thread" to choice.id)
                if (name != null) fields["message"] = name
                // A successful write still applies if Back dismissed the dialog.
                request(op, fields) {
                    if (name != null && thread == choice.id) threadTitle = name
                    changed()
                    if (op == "chatArchive" && thread == choice.id) {
                        sheet.dismiss()
                        select(null)
                    } else if (sheet.isShowing) accept()
                    else if (running) schedule()
                }
            })
        sheet = sheets.create(panel.view)
        show(sheet)
        panel.fit(sheet)
        panel.load()
    }

    private fun select(choice: ChatThread?) {
        if (closed || !online || sending) return
        main.removeCallbacks(poll)
        controller.remember(thread, composer.selectionStart, composer.selectionEnd)
        drafts[thread] = composer.text.toString()
        draft.changed = null
        defaults = null
        if (running) store.background.add(thread)
        thread = choice?.id.orEmpty()
        bindDraft()
        threadTitle = choice?.label ?: "New chat"
        history = ChatHistory()
        store.background.remove(thread)
        inspector?.dismiss()
        inspector = null
        queued.expanded = false
        harnesses.clear()
        store.clearThread()
        subscribed = null
        reading = false
        refreshRequired = false
        markdown.reset()
        toast.removeAllViews()
        resolvedDefault = null
        settings = selections[thread] ?: choice?.settings ?: ChatSettings("")
        running = false
        stopping = false
        ready = false
        composer.setText(drafts.remove(thread).orEmpty())
        controller.cursor(thread, composer.length()).let { composer.setSelection(it.first, it.second) }
        error()
        resolving = false
        if (choice == null || providers.isEmpty()) refreshChoices() else {
            loading("Loading messages…")
            loadMessages()
        }
    }

    private fun send(steer: Boolean = false) {
        val op = if (steer) "steer" else "send"
        if (closed || !online || resolving || !ready || running != steer || sending || voice.active || draft.reading || (composer.text.isBlank() && draft.files.isEmpty()) || provider?.available != true) return
        val selection = settings.fields().toMutableMap()
        val files = draft.files.toList()
        if (!supported && (files.isNotEmpty() || draft.options != null)) return error("Update Edzet on desktop to send this draft.")
        draft.options?.let { selection["options"] = it.toString() }
        val message = composer.text.toString().trim()
        val wire = JSONObject().put("op", op).put("projectId", project.id)
            .put("thread", thread.ifEmpty { "0".repeat(64) }).put("message", message)
        for ((key, value) in selection) wire.put(key, value)
        if (files.isNotEmpty()) wire.put("upload", "0".repeat(36))
        file?.let { wire.put("documentId", it.id) }
        if (wire.toString().encodeToByteArray().size > 64 * 1024) {
            error("Message too long. Shorten it and send again.")
            return
        }
        draft.problem = ""
        tools.display(draft)
        sendingFile = file
        sending = true
        controls()
        fun submitTurn() {
            request(op, selection + mapOf("thread" to thread, "message" to message)) {
                if (composer.text.toString().trim() == message) composer.text.clear()
                sending = false
                draft.files.removeAll(files.toSet())
                defaults = draft.options ?: defaults
                draft.options = null
                tools.display(draft)
                selections.remove(thread)
                running = true
                changed()
                loadMessages()
            }
        }
        fun deliver() {
            if (files.isEmpty()) return submitTurn()
            request("chatUpload", mapOf("thread" to thread, "value" to files.manifest())) { reply ->
                val token = reply.getString("upload")
                selection["upload"] = token
                fun part(index: Int, start: Int, offset: Int) {
                    if (index == files.size) return submitTurn()
                    val data = files[index].bytes
                    if (remote.supports("bin")) {
                        val size = minOf(256 * 1024, data.size - start)
                        val chunk = data.copyOfRange(start, start + size)
                        if (closed || !online) return
                        controls()
                        remote.sendRich(
                            op = "chatUpload",
                            project = project,
                            file = sendingFile,
                            fields = mapOf("thread" to thread, "upload" to token, "offset" to offset, "binary" to true),
                            binary = chunk,
                        ) { reply ->
                            if (closed) return@sendRich
                            if (!reply.json.optBoolean("ok")) {
                                sending = false
                                error("Couldn’t send files. Check the file types and try again.")
                                controls()
                                return@sendRich
                            }
                            controls()
                            val end = start + size == data.size
                            part(if (end) index + 1 else index, if (end) 0 else start + size, offset + size)
                        }
                    } else {
                        val size = minOf(21 * 1024, data.size - start)
                        val encoded = android.util.Base64.encodeToString(data, start, size, android.util.Base64.NO_WRAP)
                        request("chatUpload", mapOf("thread" to thread, "upload" to token,
                            "offset" to offset.toString(), "value" to encoded)) {
                            val end = start + size == data.size
                            part(if (end) index + 1 else index, if (end) 0 else start + size, offset + size)
                        }
                    }
                }
                part(0, 0, 0)
            }
        }
        if (thread.isNotEmpty()) deliver() else {
            request("newChat", settings.fields()) { reply ->
                val original = extras.remove("")
                thread = reply.getString("thread")
                if (original != null) extras[thread] = original
                selections.remove("")
                threadTitle = message.lineSequence().first().take(64)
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
        if (!closed && online && thread.isNotEmpty()) main.postDelayed(poll, when {
            subscribed == thread -> 15000L
            !running -> 3000L
            remote.relay -> 350L
            else -> 160L
        })
    }

    private fun loadMessages(earlier: Boolean = false) {
        if (closed || !online || thread.isEmpty()) return
        if (reading) { refreshRequired = true; return }
        subscribe()
        val target = history
        val cursor = if (earlier) history.cursor else ""
        val useDelta = remote.supports("chat_delta") && !earlier && ready && !refreshRequired
        refreshRequired = false
        val typedFields = mutableMapOf<String, Any>("thread" to thread, "cursor" to cursor)
        if (useDelta) {
            typedFields["streamOffset"] = deltaState.streamOffset
            typedFields["activityCount"] = deltaState.activityCount
            if (deltaState.lastMessageId.isNotEmpty()) typedFields["lastMessageId"] = deltaState.lastMessageId
            if (deltaState.lastMessageCount > 0) typedFields["lastMessageCount"] = deltaState.lastMessageCount
        }
        fun handleReply(reply: JSONObject) {
            val now = android.os.SystemClock.elapsedRealtime()
            val isDelta = reply.optBoolean("delta", false) && !earlier
            val itemsUnchanged = isDelta && (reply.optBoolean("itemsUnchanged", false) || !reply.has("items"))
            val items = reply.optJSONArray("items")
            val previousActivity = reply.optJSONObject("activityByItem")
            val page = if (items != null && !itemsUnchanged) {
                List(items.length()) { index ->
                    val item = items.getJSONObject(index)
                    ChatMessage(item.getString("role"), item.optString("text"), item.optString("status"),
                        harness = item.optString("harness"), model = item.optString("model"),
                        createdAt = item.optString("createdAt"),
                        files = reply.optJSONObject("filesByItem")?.optJSONArray(index.toString())?.let { names ->
                            List(minOf(8, names.length())) { names.getString(it) }
                        }.orEmpty(),
                        activity = history.timed(parseActivity(previousActivity?.optJSONArray(index.toString())), now))
                }.filter { it.role in listOf("assistant", "user", "tool") }
            } else null

            if (!earlier && !isDelta) {
                reply.optJSONObject("options")?.let { defaults = it }
                val harness = reply.optString("harness", settings.harness)
                val previous = settings.takeIf { it.harness == harness }
                settings = selections[thread] ?: ChatSettings(harness,
                    reply.optString("model", previous?.model.orEmpty()),
                    reply.optString("effort", previous?.effort.orEmpty()))
                if (provider?.available != true) error("Choose an available provider to continue.")
                val lastId = reply.optString("lastMessageId").ifEmpty {
                    items?.takeIf { it.length() > 0 }?.optJSONObject(0)?.optString("id").orEmpty()
                }
                val totalCount = reply.optInt("messageCount", page?.size ?: deltaState.lastMessageCount)
                deltaState.updateMessageMarker(lastId, totalCount)
            }
            val wasRunning = running
            running = reply.optBoolean("running") || (earlier && wasRunning)
            ready = true
            val redraw = if (page != null) history.update(page, reply.optString("cursor"), earlier) else false
            if (!earlier) {
                store.queue(reply)
                store.runId = reply.optString("runId", store.runId)
                store.origin = reply.optString("origin", store.origin)
                val streamDelta = if (reply.has("streamDelta")) reply.optString("streamDelta") else null
                val fullStream = if (reply.has("stream")) reply.optString("stream") else null
                val serverStreamOffset = if (reply.has("streamOffset")) reply.optInt("streamOffset") else null
                val streamReset = reply.optBoolean("streamReset", false)
                val activityDeltaArr = reply.optJSONArray("liveActivityDelta") ?: reply.optJSONArray("activityDelta")
                val fullActivityArr = reply.optJSONArray("activity")
                val merged = deltaState.merge(
                    isDelta = isDelta,
                    streamDelta = streamDelta,
                    fullStream = fullStream,
                    serverStreamOffset = serverStreamOffset,
                    streamReset = streamReset,
                    activityDelta = activityDeltaArr?.let { history.timed(parseActivity(it), now) },
                    fullActivity = fullActivityArr?.let { history.timed(parseActivity(it), now) },
                )
                val stream = merged.stream
                val latest = merged.activity
                val waiting = running && stream.isBlank() && latest.isEmpty()
                val events = if (waiting) listOf(ChatActivity("", "", "running", "", thought = true)) else latest
                val activityChanged = history.updateActivity(events, false)
                if (merged.streamChanged && running) markdown.offer(stream)
                if (redraw || activityChanged || wasRunning != running || !useDelta ||
                    (merged.streamChanged && !timeline.hasLive)) render()
            } else render(false)
            if (!running) {
                stopping = false
                if (!earlier) { deltaState.reset(); markdown.reset() }
                scheduleDiscovery()
                if (!earlier) resolveSelection()
                if (wasRunning) changed()
            }
            schedule()
        }
        reading = true
        main.removeCallbacks(poll)
        remote.sendRich("messages", project, file, fields = typedFields) { reply ->
            if (closed || !online || target !== history) return@sendRich
            reading = false
            if (!reply.json.optBoolean("ok")) {
                if (reply.json.optString("error") == "project_changed") return@sendRich onProjectChanged()
                error("Couldn’t load chat. Check your desktop.", true)
                if (ready) schedule()
                return@sendRich
            }
            handleReply(reply.json)
            controls()
            if (refreshRequired) loadMessages()
        }
    }

    fun contextFile(doc: Document) {
        file = doc
        bar.context(doc.displayTitle, doc.fileSymbol, doc.fileType.label)
    }

    fun openThread(choice: ChatThread) {
        if (sending) return error("Wait for the message to finish sending.")
        select(choice)
    }

    fun disconnected() {
        online = false
        cancelVoice()
        toast.removeAllViews()
        dirty = false
        reading = false
        resolving = false
        subscribed = null
        main.removeCallbacksAndMessages(null)
        dialog?.dismiss()
        inspector?.dismiss()
        if (sending || stopping) error("Action unconfirmed · Check desktop before trying again.")
        sending = false
        stopping = false
        controls()
    }

    fun rebind(link: Remote) {
        remote = link
        online = true
        refreshRequired = true
        store.background.clear()
        if (thread.isEmpty() || providers.isEmpty()) refreshChoices() else loadMessages()
        controls()
    }

    private fun subscribe(force: Boolean = false) {
        if (!parity || thread.isEmpty() || (!force && subscribed == thread)) return
        val target = history
        if (remote.supports("push")) {
            subscribed = thread
            remote.sendRich("subscribe", project, fields = mapOf("thread" to thread, "follow" to follow)) {
                if (history === target && !it.json.optBoolean("ok")) {
                    subscribed = null
                    schedule()
                }
            }
        }
        refreshCards()
    }

    private var cardVersion = 0
    private fun refreshCards() {
        if (!online || !parity || thread.isBlank()) return
        val target = history
        val version = ++cardVersion
        for (op in listOf("subagents", "schedules")) {
            remote.send(op, project, null, fields = mapOf("thread" to thread)) { reply ->
                if (closed || !online || history !== target || version != cardVersion || !reply.optBoolean("ok")) return@send
                if (op == "subagents") {
                    store.tasks.clear()
                    harnesses.clear()
                    reply.objects("items").forEach(::updateTask)
                } else store.schedules(reply, thread)
                controls()
                if (ready) render()
            }
        }
    }

    fun push(event: RemotePush) {
        if (closed || !online) return
        val data = event.data
        val id = data.optString("threadId")
        if (event.resync) {
            refreshRequired = true
            refreshCards()
            loadMessages()
            return
        }
        when (event.topic) {
            Topic.FOLLOW -> if (follow && parity) {
                val target = data.optString("documentId")
                if (target.isBlank()) return
                toast.removeAllViews()
                val doc = project.files.find { it.id == target }
                val type = doc?.fileType ?: ProjectFileType.entries.find { it.kind == data.optString("kind") }
                toast.addView(FollowToastView(ctx, data.optString("label").ifBlank { doc?.displayTitle.orEmpty() },
                    onOpen = {
                        toast.removeAllViews()
                        openTarget(target)
                    },
                    onDismiss = { toast.removeAllViews() },
                    created = data.optBoolean("created"),
                    fileIcon = if (data.optString("kind") == "design" || doc?.kind == "design")
                        R.drawable.ic_pen_tool else type?.symbol ?: R.drawable.tree_file_text))
            }
            Topic.SUBAGENT -> if (data.optString("parentThreadId") == thread) {
                data.optJSONObject("task")?.let(::updateTask)
                render()
                controls()
            }
            Topic.SCHEDULE -> if (id == thread) refreshCards()
            Topic.CHAT -> {
                // A coalesced event without byte offsets is only an invalidation.
                // Fetch the authoritative delta instead of appending an ambiguous suffix.
                if (thread.isNotEmpty() && (id.isEmpty() || id == thread &&
                        data.optString("event") == "delta" && !data.has("streamOffset"))) {
                    if (!dirty) { dirty = true; main.postDelayed(invalidateChat, 70L) }
                    return
                }
                if (id != thread || thread.isEmpty()) {
                    if (data.optBoolean("running")) store.background.add(id) else store.background.remove(id)
                    controls()
                    return
                }
                store.queue(data)
                if (data.optString("event") == "queue") return controls()
                if (reading || !ready || !running || data.optString("event") == "committed" ||
                    !data.optBoolean("running", running) ||
                    !store.append(data) { history.timed(it, android.os.SystemClock.elapsedRealtime()) }) {
                    refreshRequired = true
                    loadMessages()
                    return
                }
                if (history.updateActivity(deltaState.activity, false) ||
                    (deltaState.streamOffset > 0 && !timeline.hasLive)) render()
                if (data.optString("streamDelta").isNotEmpty()) markdown.offer(deltaState.streamText)
                if (data.has("queued") || data.optString("event") != "delta") controls()
            }
            else -> Unit
        }
    }

    private fun queue() {
        val message = composer.text.toString()
        if (!running || !parity || sending || !online || !controller.canQueue(message, draft.files.size, draft.options != null)) return
        sending = true
        controls()
        request("queue", mapOf("thread" to thread, "message" to message)) {
            sending = false
            store.queue(it)
            if (controller.acknowledged(message, composer.text.toString())) composer.text.clear()
        }
    }

    private fun removeQueued(item: Queued) {
        if (!online || sending || item !in store.queued) return
        sending = true
        controls()
        request("cancelQueued", mapOf("thread" to thread, "queueId" to item.id)) {
            sending = false
            store.queue(it)
        }
    }

    private fun steerQueued(item: Queued) {
        if (!online || sending || !running || stopping || item !in store.queued) return
        // Steering does not consume the queue entry on the desktop. Keep the original
        // until the desktop accepts the steer, and leave the current composer untouched.
        sending = true
        sendingFile = file
        controls()
        request("steer", settings.fields() + mapOf("thread" to thread, "message" to item.text)) {
            sending = false
            removeQueued(item)
            loadMessages()
        }
    }

    private fun updateTask(row: JSONObject) {
        store.task(row)
        val id = row.optString("taskId")
        val task = store.tasks[id] ?: return
        row.optString("harness").takeIf { it.isNotBlank() }?.let { harnesses[id] = it }
        inspector?.update(task)
    }

    private fun agentProvider(task: AgentTask): ChatChoice {
        val id = harnesses[task.id] ?: settings.harness
        return providers.find { it.id == id } ?: ChatChoice(id, id)
    }

    private fun inspect(task: AgentTask) {
        if (!online || closed) return
        val owner = history
        inspector?.dismiss()
        val sheet = SubagentInspector(ctx, remote, project, thread, task)
        inspector = sheet
        sheet.open(threadTitle, agentProvider(task)) { result ->
            if (!closed && history === owner) {
                updateTask(result)
                controls()
                render()
            }
        }
    }

    private fun loading(stage: String) {
        timeline.replace(listOf(TimelineRow("loading", stage) { skeletonChatList(stage) }))
    }

    private fun render(autoFollow: Boolean = !scroll.canScrollVertically(1)) {
        val rows = mutableListOf<TimelineRow>()
        if (history.cursor.isNotEmpty()) rows += TimelineRow("earlier", history.cursor) {
            transcriptEarlier { if (!reading) loadMessages(true) }
        }
        if (history.messages.isEmpty() && !running && history.cursor.isEmpty()) {
            rows += TimelineRow("empty", true) { transcriptEmpty() }
            if (thread.isEmpty() && providers.none { it.available }) error("No providers available on desktop.")
        }
        val owner = history
        history.messages.forEachIndexed { index, item ->
            val events = if (!running && index == history.messages.lastIndex && item.role == "assistant" &&
                history.activity.isNotEmpty()) history.activity else item.activity
            rows += TimelineRow("message:${history.messages.lastIndex - index}", Triple(owner, item, events)) {
                column().apply {
                    if (item.role == "user") {
                        addView(if (item.files.isEmpty()) transcriptBubble(item.text) else transcriptFiles(item))
                    } else {
                        if (item.role == "assistant") addView(transcriptIdentity(item.harness,
                            modelLabels[item.harness to item.model] ?: item.model,
                            providers.find { it.id == item.harness }, item.createdAt))
                        else label(item.speaker, TypeScale.LabelLarge)
                        if (events.isNotEmpty()) addView(activityView(events), FULL, WRAP)
                        if (item.text.isNotEmpty()) {
                            space(8)
                            if (item.role == "assistant") addView(transcriptReply(item.text), FULL, WRAP)
                            else label(item.text).setTextIsSelectable(true)
                        }
                        if (item.outcome.isNotEmpty()) label(item.outcome, TypeScale.BodySmall,
                            if (item.status == "failed") p.danger else p.muted)
                    }
                }
            }
        }
        if (running) {
            rows += TimelineRow("identity", settings to store.origin) {
                transcriptIdentity(settings.harness, modelLabel, provider)
            }
            rows += TimelineRow("activity", owner to history.activity) { activityView(owner.activity) }
        }
        val tasks = store.tasks.values.toList()
        agentPosition = rows.size
        if (tasks.isNotEmpty()) rows += TimelineRow("agents", owner to tasks) {
            SubagentGroupView(ctx, ::agentProvider) { task ->
                if (history === owner) inspect(task)
            }.apply { bind(tasks) }
        }
        if (running && deltaState.streamOffset > 0) rows += TimelineRow("live", owner) {
            live.apply { visibility = View.VISIBLE; transcriptTypography(); setTextIsSelectable(true) }
        }
        for (schedule in store.schedules) rows += TimelineRow("schedule:${schedule.id}", owner to schedule) {
            ScheduledFollowupView(ctx, schedule) {
                if (history === owner) request("cancelSchedule", mapOf("thread" to thread,
                    "scheduleId" to it.id)) { refreshCards() }
            }
        }
        timeline.replace(rows, autoFollow)
    }
}
