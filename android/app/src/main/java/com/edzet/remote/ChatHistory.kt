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

internal data class ChatActivity(val id: String, val title: String, val status: String, val summary: String) {
    val heading get() = listOf(title.ifBlank { "Activity" }, when (status) {
        "running" -> "Running"
        "queued" -> "Queued"
        "completed", "done", "success" -> "Done"
        "failed", "error" -> "Failed"
        "cancelled" -> "Stopped"
        else -> ""
    }).filter { it.isNotBlank() }.joinToString(" · ")
}

internal data class ChatMessage(val role: String, val text: String, val status: String) {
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
