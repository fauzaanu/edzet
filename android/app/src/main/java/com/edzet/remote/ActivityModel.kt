package com.edzet.remote

import org.json.JSONArray

// Mirror the static Edzet catalog in internal/remote/chat_activity.go.
// Do not display arbitrary names, titles, summaries or payloads from the wire.
private val activityTools = """
add_sheet add_slide apply_template batch browser_act browser_add_annotation browser_close
browser_dialog browser_download browser_evaluate browser_list_annotations browser_navigate
browser_open browser_resize browser_set_appearance browser_snapshot browser_status
browser_wait_for call_plugin_tool call_tool cancel_scheduled_task check_dhivehi check_updates
configure_merge convert_to_merge_fields create_document create_folder create_plugin
create_presentation create_skill create_snapshot create_spreadsheet create_template
delegate_task delete_document delete_folder delete_media delete_sheet delete_skill delete_slide
delete_template disable_plugin duplicate_document edit_document_blocks enable_plugin
export_document export_mail_merge export_presentation export_spreadsheet get_document
get_document_blocks get_document_design get_document_meta get_document_report
get_document_syntax get_folder get_mcp_context get_plugin get_presentation get_project
get_revision get_scheduled_task get_settings get_slide get_template get_update_status
get_workspace import_document import_media import_spreadsheet inspect_merge_fields
list_chat_threads list_deck_designs list_document_kinds list_documents list_folders list_fonts
list_media list_open_folders list_plugin_tools list_plugins list_presentations list_projects
list_revisions list_sheets list_skills list_spreadsheets list_templates lookup_dhivehi
move_document move_folder orchestrator_capabilities read_attachment read_chat_thread
read_plugin_file read_range read_skill read_skill_file reload_plugins rename_sheet
reorder_documents reorder_folders reorder_slides restore_revision save_deck_design schedule_task
search_dhivehi_dictionary search_documents search_tools set_document_meta
set_presentation_sections set_sheet_rtl set_slide set_slide_notes task_cancel task_status
toggle_skill update_document update_document_design update_document_layout update_folder
update_plugin_file update_presentation_theme update_project update_settings update_skill
update_template write_range
""".trim().split(Regex("\\s+")).mapTo(mutableSetOf()) { "edzet_$it" }

private val activityLabels = setOf(
    "Web search", "Fetch page", "Find in page", "Command", "Command output", "Read file",
    "View image", "Write file", "Edit files", "Delete file", "Move file", "Search files",
    "Subagent", "Update plan", "Image", "Tool call", "Read document", "Search documents",
    "List documents", "Create document", "Update document", "Create presentation", "Read presentation",
    "Update presentation", "Create spreadsheet", "Read spreadsheet", "Update spreadsheet",
    "Read attachment", "Search tools", "Generate image", "Update file",
)

internal fun parseActivity(rows: JSONArray?): List<ChatActivity> = buildList {
    if (rows == null) return@buildList
    for (i in 0 until minOf(rows.length(), 2048)) {
        val event = rows.optJSONObject(i) ?: continue
        val name = event.optString("name", event.optString("title"))
        val status = when (event.optString("status")) {
            "done", "completed", "success" -> "done"
            "failed", "error" -> "failed"
            "cancelled" -> "cancelled"
            "queued", "running" -> "running"
            else -> continue
        }
        val thought = name == "thinking"
        val label = if (name in activityTools || name in activityLabels) name else "Tool call"
        add(ChatActivity(event.optString("id"), label, status, "", thought,
            event.optInt("seconds").takeIf { thought && it in 1..86400 }))
    }
}

internal fun activityGroups(events: List<ChatActivity>): List<List<ChatActivity>> = buildList {
    var start = 0
    for ((index, event) in events.withIndex()) {
        if (!event.thought && event.title != "edzet_delegate_task") continue
        if (index > start) add(events.subList(start, index))
        add(listOf(event))
        start = index + 1
    }
    if (events.size > start) add(events.subList(start, events.size))
}

internal class ActivitySummary(calls: List<ChatActivity>) {
    private val active = calls.lastOrNull { it.status == "running" }
    private val failed = calls.count { it.status == "failed" }
    val label = if (calls.size == 1) calls.first().title else "${calls.size} tool calls"
    val detail = active?.title ?: calls.map { it.title }.distinct().joinToString(", ")
    val badge = when {
        active != null -> "Running"
        failed == calls.size -> "Failed"
        failed > 0 -> "$failed failed"
        calls.any { it.status == "cancelled" } -> "Stopped"
        else -> "Done"
    }
}

internal data class CompactGroup(val thought: ChatActivity?, val calls: List<ChatActivity>) {
    val failures = calls.count { it.status == "failed" }
    val active = calls.any { it.status == "running" }
}

internal fun compactGroups(events: List<ChatActivity>): List<CompactGroup> = buildList {
    var thought: ChatActivity? = null
    var calls = mutableListOf<ChatActivity>()
    fun flush() {
        if (thought != null || calls.isNotEmpty()) add(CompactGroup(thought, calls))
        calls = mutableListOf()
    }
    events.forEach {
        if (it.thought) { flush(); thought = it } else calls.add(it)
    }
    flush()
}
