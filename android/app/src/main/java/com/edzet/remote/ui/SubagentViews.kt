package com.edzet.remote

import android.content.Context
import android.graphics.drawable.InsetDrawable
import android.os.SystemClock
import android.view.KeyEvent
import android.view.View
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import androidx.core.graphics.ColorUtils

private val AgentTask.roleLabel get() = role.ifBlank { "General" }.replaceFirstChar { it.uppercase() }

private fun StudioUi.statusBadge(task: AgentTask) = row().apply {
    val (word, color, mark) = when (task.status) {
        "done", "completed", "success" -> Triple("Done", p.success, R.drawable.activity_check)
        "failed", "error" -> Triple("Failed", p.danger, R.drawable.activity_x)
        "cancelled", "canceled", "stopped" -> Triple("Cancelled", p.muted, R.drawable.ic_error)
        "running", "working", "starting" -> Triple("Running", p.accent, 0)
        else -> Triple("Queued", p.muted, R.drawable.project_card_clock)
    }
    minimumHeight = dp(24)
    inset(7, 2, 2)
    background = surface(ColorUtils.setAlphaComponent(color, if (p.dark) 34 else 23), 12)
    addView(if (mark == 0) chatSpinner() else icon(mark, color, 13))
    addView(text(word, TypeScale.LabelLarge, color, 1).apply {
        textSize = EdzetUi.FS_11_5
        setPadding(dp(4), 0, 0, 0)
    })
}

private fun StudioUi.elapsedLabel(task: AgentTask): TextView =
    text("", TypeScale.BodySmall, p.muted, 1).apply {
        fontFeatureSettings = "tnum"
        val start = SystemClock.elapsedRealtime()
        val live = task.running && task.status !in setOf("queued", "pending")
        val tick = object : Runnable {
            override fun run() {
                val ms = task.elapsed.coerceAtLeast(0L) + if (live) SystemClock.elapsedRealtime() - start else 0L
                val seconds = ms / 1000
                text = when {
                    seconds < 60 -> "${seconds}s"
                    seconds < 3600 -> "${seconds / 60}m ${seconds % 60}s"
                    else -> "${seconds / 3600}h ${seconds / 60 % 60}m"
                }
                if (live && isAttachedToWindow) postDelayed(this, 1000L - ms % 1000)
            }
        }
        tick.run()
        if (live) addOnAttachStateChangeListener(object : View.OnAttachStateChangeListener {
            override fun onViewAttachedToWindow(v: View) = tick.run()
            override fun onViewDetachedFromWindow(v: View) { v.removeCallbacks(tick) }
        })
    }

/** Provider is supplied separately because AgentTask carries the displayed model only. */
internal class SubagentGroupView(
    context: Context,
    private val provider: (AgentTask) -> ChatChoice,
    private val onInspect: (AgentTask) -> Unit,
) : LinearLayout(context) {
    private val ui = StudioUi(context)

    init {
        orientation = VERTICAL
        layoutDirection = LAYOUT_DIRECTION_LTR
        background = ui.surface(ui.p.paper, 12, ui.p.line)
        clipToOutline = true
        visibility = GONE
    }

    fun bind(tasks: List<AgentTask>) = with(ui) {
        removeAllViews()
        visibility = if (tasks.isEmpty()) GONE else VISIBLE
        for (task in tasks) {
            if (childCount > 0) addView(View(ctx).apply { setBackgroundColor(p.line) },
                LayoutParams(FULL, dp(1)).apply {
                    topMargin = dp(1)
                    bottomMargin = dp(1)
                })
            val choice = provider(task)
            addView(row().apply {
                minimumHeight = dp(56)
                setPadding(dp(12), dp(8), dp(12), dp(8))
                foreground = InsetDrawable(feedback(), dp(4), dp(1), dp(4), dp(1))
                isFocusable = true
                addView(providerIcon(choice.id, 18, source = choice.source, tint = p.ink).apply {
                    contentDescription = choice.label
                })
                fill(column().apply {
                    inset(8)
                    label(task.title.ifBlank { "Sub-agent" }, TypeScale.TitleMedium, p.ink, 1).textSize = EdzetUi.FS_CONTROL
                    label(task.roleLabel, TypeScale.BodySmall, p.muted, 1).textSize = EdzetUi.FS_11_5
                })
                addView(elapsedLabel(task), LayoutParams(WRAP, WRAP).apply { rightMargin = dp(8) })
                addView(statusBadge(task))
                addView(icon(R.drawable.activity_chevron_right, p.quiet, 16),
                    LayoutParams(dp(16), dp(16)).apply { leftMargin = dp(5) })
                setOnClickListener { onInspect(task) }
            }, FULL, WRAP)
        }
    }
}

internal class SubagentInspectorView(
    context: Context,
    private val onBack: () -> Unit,
    private val onCancel: (AgentTask) -> Unit,
) : LinearLayout(context) {
    private val ui = StudioUi(context)
    private val heading = ui.text("", TypeScale.TitleMedium, ui.p.ink, 1)
    private val body = ui.column()
    private val scroll = ScrollView(context)
    private val expanded = mutableSetOf<String>()
    private var taskId: String? = null

    init {
        orientation = VERTICAL
        layoutDirection = LAYOUT_DIRECTION_LTR
        with(ui) {
            setBackgroundColor(p.chrome)
            addView(row().apply {
                setPadding(dp(4), 0, dp(16), 0)
                addView(chatIcon(R.drawable.ic_back, "Back to parent chat", action = onBack))
                heading.setPadding(dp(2), 0, dp(8), 0)
                fill(heading)
                addView(row().apply {
                    inset(8, 4, 4)
                    background = surface(p.surface, 9, p.line)
                    addView(icon(R.drawable.ic_lock, p.muted, 13))
                    addView(text(" Read-only", TypeScale.LabelLarge, p.muted, 1))
                }, WRAP, WRAP)
            }, FULL, dp(48))
            addView(View(ctx).apply { setBackgroundColor(p.line) }, FULL, dp(1))
            body.inset(16, 16, 24)
            scroll.addView(body, FULL, WRAP)
            fill(scroll)
        }
    }

    /** Messages are in chronological order, including any current streaming reply. */
    fun bind(
        task: AgentTask,
        parentTitle: String,
        provider: ChatChoice,
        delegation: String,
        messages: List<ChatMessage>,
        cancelling: Boolean = false,
        error: String = "",
    ) = with(ui) {
        val changed = task.id != taskId
        val follow = !changed && body.height - scroll.height - scroll.scrollY < dp(48)
        if (changed) {
            expanded.clear()
            taskId = task.id
            scroll.scrollTo(0, 0)
        }
        heading.text = task.title.ifBlank { "Sub-agent" }
        body.removeAllViews()
        body.addView(metadata(task, parentTitle, provider, cancelling), FULL, WRAP)
        if (delegation.isNotBlank()) {
            body.space(18)
            body.addView(transcriptBubble(delegation))
        }
        for ((index, message) in messages.withIndex()) {
            if (index == 0 && message.role == "user" && message.text.trim() == delegation.trim()) continue
            body.space(16)
            if (message.role == "user") {
                body.addView(transcriptBubble(message.text))
                continue
            }
            for (group in compactGroups(message.activity)) {
                val key = group.calls.firstOrNull()?.id ?: group.thought?.id.orEmpty()
                body.addView(CompactToolGroupView(ctx, group, key in expanded) { open ->
                    if (open) expanded.add(key) else expanded.remove(key)
                }, FULL, WRAP)
            }
            if (message.text.isNotBlank()) {
                if (message.activity.isNotEmpty()) body.space(8)
                body.addView(transcriptReply(message.text), FULL, WRAP)
            }
        }
        if (messages.none { it.role == "assistant" && it.text.isNotBlank() } && task.summary.isNotBlank()) {
            body.space(16)
            body.addView(transcriptReply(task.summary), FULL, WRAP)
        }
        if (error.isNotBlank()) {
            body.space(12)
            body.label(error, TypeScale.BodyMedium, p.danger).apply {
                accessibilityLiveRegion = ACCESSIBILITY_LIVE_REGION_POLITE
                setTextIsSelectable(true)
            }
        }
        if (follow) scroll.post { if (taskId == task.id) scroll.scrollTo(0, body.height) }
    }

    private fun metadata(task: AgentTask, parentTitle: String, provider: ChatChoice, cancelling: Boolean) =
        with(ui) {
            column().apply {
                background = surface(p.surface, 12, p.line)
                elevation = dp(1).toFloat()
                inset(12, 12, 12)
                addView(row().apply {
                    addView(icon(R.drawable.tree_message_square, p.muted, 15))
                    fill(column().apply {
                        inset(8)
                        label("Parent chat", TypeScale.BodySmall, p.muted)
                        label(parentTitle.ifBlank { "New chat" }, TypeScale.TitleMedium, p.accent, 1).textSize = EdzetUi.FS_CONTROL
                        foreground = feedback()
                        isFocusable = true
                        setOnClickListener { onBack() }
                    })
                    addView(text(task.roleLabel, TypeScale.LabelLarge, p.muted, 1).apply {
                        maxWidth = dp(110)
                        background = surface(p.paper, 14, p.line)
                        setPadding(dp(10), dp(4), dp(10), dp(4))
                    })
                }, FULL, WRAP)
                space(8)
                addView(View(ctx).apply { setBackgroundColor(p.line) }, FULL, dp(1))
                space(8)
                addView(row().apply {
                    addView(providerIcon(provider.id, 18, source = provider.source, tint = p.ink))
                    val model = listOf(provider.label, task.model).filter { it.isNotBlank() }
                        .distinct().joinToString(" · ")
                    fill(text(model, TypeScale.BodyMedium, p.ink, 2).apply {
                        textSize = EdzetUi.FS_CONTROL
                        setPadding(dp(8), 0, dp(8), 0)
                    })
                    addView(icon(R.drawable.project_card_clock, p.quiet, 14))
                    addView(elapsedLabel(task).apply { setPadding(dp(5), 0, 0, 0) })
                }, FULL, WRAP)
                space(8)
                addView(row().apply {
                    addView(statusBadge(task))
                    fill(View(ctx))
                    if (task.running) {
                        val tint = ColorUtils.setAlphaComponent(p.danger, if (p.dark) 34 else 24)
                        addView(chatAction(if (cancelling) "Cancelling…" else "Cancel", p.danger, tint) {
                            onCancel(task)
                        }.apply {
                            contentDescription = if (cancelling) "Cancelling sub-agent" else "Cancel sub-agent"
                            isEnabled = !cancelling
                        })
                    }
                }, FULL, WRAP)
            }
        }

    override fun dispatchKeyEvent(event: KeyEvent): Boolean {
        if (event.keyCode != KeyEvent.KEYCODE_ESCAPE) return super.dispatchKeyEvent(event)
        if (event.action == KeyEvent.ACTION_UP) onBack()
        return true
    }
}
