package com.edzet.remote

internal data class ChatChoice(
    val id: String, val label: String, val available: Boolean = true, val source: String = "",
    val reason: String = "", val quotaLeft: Int? = null, val defaultProvider: Boolean = false,
)
internal data class ChatThread(val id: String, val label: String, val settings: ChatSettings)

internal fun validChatTitle(name: String) =
    name.isNotBlank() && name.codePointCount(0, name.length) <= 200 && name.none(Char::isISOControl)

internal data class ChatSettings(
    val harness: String, val model: String = "", val effort: String = "", val explicit: Boolean = false,
) {
    // Omitted values preserve the desktop selection. Empty strings explicitly reset it.
    fun fields() = buildMap {
        put("harness", harness)
        if (explicit || model.isNotEmpty()) put("model", model)
        if (explicit || effort.isNotEmpty()) put("effort", effort)
    }
}

internal data class ChatModel(
    val id: String, val label: String, val efforts: List<String>,
    val baseId: String = "", val variant: String = "", val dhivehi: Boolean = false, val rank: String = "",
    val pinned: Boolean = false, val saved: Boolean = false, val picks: Set<String> = emptySet(),
    val savedEffort: String = "",
) {
    fun preferredEffort(current: ChatSettings, harness: String): String {
        if (current.harness == harness && current.model == id && current.effort in efforts)
            return current.effort
        return efforts.find { it.equals("low", ignoreCase = true) } ?: efforts.firstOrNull().orEmpty()
    }
}

internal data class ChatActivity(val id: String, val title: String, val status: String, val summary: String,
    val thought: Boolean = false, val seconds: Int? = null,
) {
    val heading get() = listOf(title.ifBlank { "Activity" }, when (status) {
        "running" -> "Running"
        "queued" -> "Queued"
        "completed", "done", "success" -> "Done"
        "failed", "error" -> "Failed"
        "cancelled" -> "Stopped"
        else -> ""
    }).filter { it.isNotBlank() }.joinToString(" · ")
}

internal data class ChatMessage(val role: String, val text: String, val status: String,
    val harness: String = "", val model: String = "", val createdAt: String = "",
    val activity: List<ChatActivity> = emptyList(),
    val files: List<String> = emptyList(),
) {
    val speaker get() = when (role) {
        "user" -> "You"
        "tool" -> "Tool result"
        else -> "Assistant"
    }
    val outcome get() = when (status) {
        "failed" -> "Failed"
        "cancelled" -> "Stopped"
        "running", "queued" -> "Working…"
        else -> ""
    }
}

// The server returns newest first and does not expose message IDs. Keep older
// pages only while their boundary is stable. Identical turns are legitimate.
internal class ChatHistory {
    var activity: List<ChatActivity> = emptyList()
        private set

    val expandedGroups = mutableSetOf<String>()
    private val thoughtStarts = mutableMapOf<String, Long>()
    private val durations = mutableMapOf<String, Int>()

    // Time only phases actually observed on this phone. A stored desktop
    // measurement takes precedence, including after a page reload.
    fun timed(events: List<ChatActivity>, now: Long): List<ChatActivity> = events.map { event ->
        if (!event.thought || event.seconds != null) return@map event
        if (event.status == "running") {
            thoughtStarts.putIfAbsent(event.id, now)
            return@map event
        }
        thoughtStarts.remove(event.id)?.let { start ->
            durations[event.id] = ((now - start + 500) / 1000).toInt().coerceAtLeast(1)
        }
        event.copy(seconds = durations[event.id])
    }

    fun updateActivity(events: List<ChatActivity>, earlier: Boolean): Boolean {
        if (earlier || events == activity) return false
        activity = events
        return true
    }

    var messages: List<ChatMessage> = emptyList()
        private set
    var cursor = ""
        private set
    private var latest: List<ChatMessage>? = null
    private var boundary = ""

    fun update(page: List<ChatMessage>, next: String, earlier: Boolean): Boolean {
        val chronological = page.asReversed()
        if (!earlier && chronological == latest && boundary == next) return false
        if (earlier) {
            messages = chronological + messages
        } else {
            messages = chronological
            latest = chronological
            boundary = next
        }
        cursor = next
        return true
    }
}

/**
 * Pure in-memory state for incremental chat_delta streaming & activity updates.
 * Allows appending streaming text and activity events without re-parsing or
 * tearing down the entire transcript on every poll.
 */
internal class ChatDeltaState {
    private val streamBuf = StringBuilder()
    var streamByteOffset: Int = 0
        private set
    var activity: List<ChatActivity> = emptyList()
        private set
    var lastMessageId: String = ""
        private set
    var lastMessageCount: Int = 0
        private set

    val streamOffset: Int get() = streamByteOffset
    val activityCount: Int get() = activity.size
    val streamText: String get() = streamBuf.toString()

    data class MergeResult(
        val streamChanged: Boolean,
        val activityChanged: Boolean,
        val stream: String,
        val activity: List<ChatActivity>,
    )

    fun reset() {
        streamBuf.setLength(0)
        streamByteOffset = 0
        activity = emptyList()
        lastMessageId = ""
        lastMessageCount = 0
    }

    fun updateMessageMarker(lastId: String, count: Int) {
        if (lastId.isNotEmpty()) lastMessageId = lastId
        if (count >= 0) lastMessageCount = count
    }

    fun merge(
        isDelta: Boolean,
        streamDelta: String? = null,
        fullStream: String? = null,
        serverStreamOffset: Int? = null,
        streamReset: Boolean = false,
        activityDelta: List<ChatActivity>? = null,
        fullActivity: List<ChatActivity>? = null,
    ): MergeResult {
        val oldStream = streamBuf.toString()
        val oldActivity = activity

        if (!isDelta) {
            streamBuf.setLength(0)
            if (fullStream != null) streamBuf.append(fullStream)
            streamByteOffset = serverStreamOffset ?: streamBuf.toString().toByteArray(Charsets.UTF_8).size
            if (fullActivity != null) activity = fullActivity
        } else {
            when {
                streamReset -> {
                    streamBuf.setLength(0)
                    if (streamDelta != null) streamBuf.append(streamDelta)
                    else if (fullStream != null) streamBuf.append(fullStream)
                }
                streamDelta != null -> streamBuf.append(streamDelta)
                fullStream != null -> {
                    streamBuf.setLength(0)
                    streamBuf.append(fullStream)
                }
            }
            streamByteOffset = serverStreamOffset ?: streamBuf.toString().toByteArray(Charsets.UTF_8).size
            if (fullActivity != null) {
                activity = fullActivity
            } else if (!activityDelta.isNullOrEmpty()) {
                val merged = activity.toMutableList()
                for (ev in activityDelta) {
                    val idx = if (ev.id.isNotEmpty()) merged.indexOfFirst { it.id == ev.id } else -1
                    if (idx >= 0) merged[idx] = ev else merged.add(ev)
                }
                activity = merged
            }
        }

        val nextStream = streamBuf.toString()
        return MergeResult(
            streamChanged = nextStream != oldStream,
            activityChanged = activity != oldActivity,
            stream = nextStream,
            activity = activity,
        )
    }
}
