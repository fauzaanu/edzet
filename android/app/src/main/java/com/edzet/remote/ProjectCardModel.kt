package com.edzet.remote

import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter

internal class Filter(var query: String = "", var first: Int = 0) {
    var collapsed = false
    var managingFolders = false
    var openedAt = System.currentTimeMillis()
    var projectId = ""
}

internal enum class ProjectFileType(val label: String, val kind: String) {
    DOC("Document", "note"), PPT("Presentation", "presentation"),
    SHEET("Spreadsheet", "spreadsheet"), WEB("Browser", "browser"),
    CANVAS("Canvas", "canvas")
}

internal val Document.fileType get() = ProjectFileType.entries.firstOrNull { it.kind == kind } ?: ProjectFileType.DOC
internal val Document.displayTitle get() = title.ifBlank { "Untitled" }

internal fun Document.description(): String {
    val date = runCatching {
        val local = Instant.parse(updatedAt).atZone(ZoneId.systemDefault()).toLocalDate()
        local.format(DateTimeFormatter.ofPattern("MMM d, yyyy"))
    }.getOrNull()
    return listOfNotNull(fileType.label, date).joinToString("  ·  ")
}

internal fun savedAge(now: Long, saved: Long): String {
    if (saved <= 0 || saved > now) return ""
    val seconds = (now - saved) / 1000
    return when {
        seconds == 0L -> "now"
        seconds < 60 -> "${seconds}s"
        seconds < 3600 -> "${seconds / 60}m"
        seconds < 86400 -> "${seconds / 3600}h"
        else -> "${seconds / 86400}d"
    }
}

internal sealed interface ProjectRow {
    data class File(val doc: Document, val snippet: String? = null) : ProjectRow
    data class Label(val value: String) : ProjectRow
    data class Folder(val id: String, val name: String) : ProjectRow
    data object Folders : ProjectRow
    data object Pinned : ProjectRow
    data object ShowAll : ProjectRow
}

internal fun Project.rows(filter: Filter, pins: Set<String>, focus: Boolean, hits: Map<String, String>,
                          working: Set<String> = emptySet()): List<ProjectRow> = buildList {
    val query = filter.query.trim()
    if (query.isNotEmpty()) {
        val titles = files.filter { it.displayTitle.contains(query, ignoreCase = true) }
        // JSON object key order is unrelated to project order.
        val body = files.mapNotNull { doc ->
            val snippet = hits[doc.id] ?: return@mapNotNull null
            if (doc.displayTitle.contains(query, ignoreCase = true)) null else ProjectRow.File(doc, projectExcerpt(snippet, query))
        }
        val count = titles.size + body.size
        add(ProjectRow.Label(if (count == 1) "1 result" else "$count results"))
        if (titles.isNotEmpty()) {
            add(ProjectRow.Label("Titles"))
            titles.forEach { add(ProjectRow.File(it)) }
        }
        if (body.isNotEmpty()) {
            add(ProjectRow.Label("In text"))
            addAll(body)
        }
        if (count == 0) add(ProjectRow.Label("No matches for “\u2068$query\u2069”"))
        return@buildList
    }
    if (filter.collapsed) return@buildList
    if (filter.managingFolders && folders.isNotEmpty()) {
        add(ProjectRow.Folders)
        folders.forEach { (id, name) -> add(ProjectRow.Folder(id, name)) }
    }
    val (pinned, rest) = files.partition { it.id in pins }
    if (pinned.isNotEmpty()) {
        add(ProjectRow.Pinned)
        pinned.forEach { add(ProjectRow.File(it)) }
    }
    val (busy, remaining) = rest.partition { it.id in working }
    busy.forEach { add(ProjectRow.File(it)) }
    val focused = focus && (pinned.isNotEmpty() || busy.isNotEmpty() || remaining.any { it.id == activeId })
    remaining.forEach { if (!focused || it.id == activeId) add(ProjectRow.File(it)) }
    if (focused) add(ProjectRow.ShowAll)
    if (files.isEmpty()) add(ProjectRow.Label("No files yet"))
}

internal fun projectAge(now: Long, opened: Long, zone: ZoneId = ZoneId.systemDefault()): String {
    if (now - opened < 60000) return "Just now"
    val yesterday = Instant.ofEpochMilli(now).atZone(zone).toLocalDate().minusDays(1)
    if (Instant.ofEpochMilli(opened).atZone(zone).toLocalDate() == yesterday) return "Yesterday"
    return savedAge(now, opened) + " ago"
}

private val markdownLink = Regex("""!?\[([^\]]*)\]\([^)]*\)""")
private val markdownPrefix = Regex("""(^|\s)(?:#{1,6}|>+|[-*+]|\d+[.)]|\[[ xX]\])(?=\s)""")
private val markdownStyle = Regex("""\*\*|__|~~|`+""")
private val whitespace = Regex("""[\s|]+""")

internal fun projectExcerpt(raw: String, query: String): String {
    val text = raw.replace(markdownLink, "$1").replace(markdownPrefix, "$1")
        .replace(markdownStyle, "").replace(whitespace, " ").trim()
    val at = text.indexOf(query, ignoreCase = true)
    if (at < 0) return text
    var start = (at - 40).coerceAtLeast(0)
    var end = (at + query.length + 40).coerceAtMost(text.length)
    if (start > 0) {
        val space = text.indexOf(' ', start)
        if (space in start until at) start = space + 1
        else if (text[start].isLowSurrogate()) start--
    }
    if (end < text.length) {
        val space = text.lastIndexOf(' ', end)
        if (space > at + query.length) end = space
        else if (text[end].isLowSurrogate()) end++
    }
    return (if (start > 0) "…" else "") + text.substring(start, end) + (if (end < text.length) "…" else "")
}
