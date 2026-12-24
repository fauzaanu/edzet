package com.edzet.remote

import android.content.Context
import android.os.SystemClock
import androidx.appcompat.app.AlertDialog
import org.json.JSONObject

internal class SubagentInspector(context: Context, private val remote: Remote, private val project: Project,
    private val thread: String, task: AgentTask) : StudioUi(context) {
    private var current = task
    private var updatedAt = SystemClock.elapsedRealtime()
    private var parentTitle = "Chat"
    private var provider = ChatChoice("", "")
    private var onChange: (JSONObject) -> Unit = {}
    private val transcript = ChatHistory()
    private var stream: ChatMessage? = null
    private var cancelling = false
    private var loading = false
    private var cancelError = ""
    private val footer = column()
    private lateinit var dialog: AlertDialog
    private val inspector = SubagentInspectorView(ctx, { dialog.dismiss() }, ::cancel)
    private val refresh = Runnable { load("") }

    fun open(): AlertDialog = open(parentTitle, provider, {})

    fun open(parent: String, choice: ChatChoice, changed: (JSONObject) -> Unit): AlertDialog {
        parentTitle = parent
        provider = choice
        onChange = changed
        val body = column().apply {
            fill(inspector)
            addView(footer, FULL, WRAP)
        }
        val sheets = SheetHost(ctx)
        dialog = sheets.create(body)
        dialog.setOnDismissListener { inspector.removeCallbacks(refresh) }
        bind()
        sheets.show(dialog)
        load("")
        return dialog
    }

    fun dismiss() = dialog.dismiss()

    fun update(task: AgentTask) {
        if (!dialog.isShowing || task.id != current.id || task == current) return
        val finished = current.running && !task.running
        current = task
        updatedAt = SystemClock.elapsedRealtime()
        bind()
        if (finished && !loading) load("")
    }

    private fun bind() {
        val live = current.running && current.status !in setOf("queued", "pending")
        val elapsed = current.elapsed + if (live) SystemClock.elapsedRealtime() - updatedAt else 0
        inspector.bind(current.copy(elapsed = elapsed), parentTitle, provider, "",
            transcript.messages + listOfNotNull(stream), cancelling, cancelError)
    }

    private fun cancel(task: AgentTask) {
        if (cancelling || !current.running) return
        cancelling = true
        cancelError = ""
        bind()
        remote.send("cancelSubagent", project, null, fields = mapOf(
            "thread" to thread, "taskId" to task.id,
        )) { reply ->
            cancelling = false
            val result = reply.optJSONObject("task")?.takeIf { reply.optBoolean("ok") }
            if (result != null) onChange(result)
            if (!dialog.isShowing) return@send
            if (result == null) cancelError = "Couldn’t confirm cancellation. Check the desktop."
            else update(AgentTask.parse(result))
            bind()
        }
    }

    private fun load(cursor: String) {
        if (loading || !dialog.isShowing) return
        loading = true
        inspector.removeCallbacks(refresh)
        footer.removeAllViews()
        if (transcript.messages.isEmpty() && stream == null) footer.label("Loading messages…")
        remote.send("subagentMessages", project, null, fields = mapOf(
            "thread" to thread, "taskId" to current.id, "cursor" to cursor
        )) { reply ->
            loading = false
            if (!dialog.isShowing) return@send
            footer.removeAllViews()
            if (!reply.optBoolean("ok")) {
                footer.addView(button("Retry", R.drawable.ic_refresh, ButtonKind.Secondary) { load(cursor) })
                return@send
            }
            val activity = reply.optJSONObject("activityByItem")
            val page = reply.objects("items").mapIndexed { index, item ->
                ChatMessage(item.optString("role"), item.optString("text"), item.optString("status"),
                    activity = parseActivity(activity?.optJSONArray(index.toString())))
            }
            val changed = transcript.update(page, reply.optString("cursor"), cursor.isNotEmpty())
            val previous = stream
            if (cursor.isEmpty()) {
                stream = ChatMessage("assistant", reply.optString("stream"), "running",
                    activity = parseActivity(reply.optJSONArray("activity")))
                    .takeIf { it.text.isNotBlank() || it.activity.isNotEmpty() }
            }
            if (changed || previous != stream) bind()
            if (transcript.cursor.isNotEmpty()) footer.addView(transcriptEarlier { load(transcript.cursor) })
            if (current.running || reply.optBoolean("running")) inspector.postDelayed(refresh, 1500)
        }
    }
}
