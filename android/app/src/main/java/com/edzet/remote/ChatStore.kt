package com.edzet.remote

import org.json.JSONObject

internal data class Queued(val id: String, val text: String, val createdAt: String)
internal data class AgentTask(val id: String, val title: String, val status: String, val summary: String,
    val role: String, val model: String, val elapsed: Long) {
    val running get() = status in setOf("running", "queued", "starting", "working", "pending")
    companion object {
        fun parse(row: JSONObject) = AgentTask(row.optString("taskId"), row.optString("title").ifBlank { "Sub-agent" },
            row.optString("status").ifBlank { row.optString("workState") },
            row.optString("summary").ifBlank { row.optString("error") }, row.optString("role"),
            row.optString("model").ifBlank { row.optString("harness") }, row.optLong("elapsedMs"))
    }
}
internal data class FollowUp(val id: String, val title: String, val dueAt: String, val paused: Boolean)

internal class ChatStore {
    val delta = ChatDeltaState()
    var queued = emptyList<Queued>()
        private set
    val tasks = linkedMapOf<String, AgentTask>()
    var schedules = emptyList<FollowUp>()
        private set
    var runId = ""
    var origin = ""
    val background = mutableSetOf<String>()
    fun queue(data: JSONObject) {
        if (data.has("queued")) queued = data.objects("queued").map {
            Queued(it.optString("id"), it.optString("text"), it.optString("createdAt"))
        }.filter { it.id.isNotEmpty() }
    }
    fun task(data: JSONObject) {
        val task = AgentTask.parse(data)
        if (task.id.isNotBlank()) tasks[task.id] = task
    }
    fun schedules(data: JSONObject, thread: String) {
        schedules = data.objects("items").filter { it.optString("threadId") == thread &&
            it.optString("status") !in setOf("cancelled", "fired", "completed") }.map {
            FollowUp(it.optString("id"), it.optString("title").ifBlank { it.optString("task") },
                it.optString("dueAt"), it.optBoolean("paused"))
        }
    }
    fun clearThread() {
        delta.reset()
        tasks.clear()
        queued = emptyList()
        schedules = emptyList()
        origin = ""
        runId = ""
    }

    // Offsets count UTF-8 bytes. Reject gaps instead of appending a partial reply.
    fun append(data: JSONObject, timed: (List<ChatActivity>) -> List<ChatActivity>): Boolean {
        val nextRun = data.optString("runId")
        if (nextRun.isNotEmpty() && runId.isNotEmpty() && nextRun != runId) return false
        val text = data.optString("streamDelta")
        val end = delta.streamOffset + text.toByteArray().size
        if (text.isNotEmpty() && data.optInt("streamOffset", end) != end) return false
        val events = data.optJSONArray("liveActivityDelta")
        if (events != null && data.optInt("activityOffset", delta.activityCount) > delta.activityCount + events.length()) return false
        if (nextRun.isNotEmpty()) runId = nextRun
        origin = data.optString("origin", origin)
        delta.merge(true, streamDelta = text, serverStreamOffset = end,
            activityDelta = events?.let { timed(parseActivity(it)) })
        return true
    }
}
