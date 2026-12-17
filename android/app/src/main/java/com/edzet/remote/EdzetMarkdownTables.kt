package com.edzet.remote

import org.json.JSONObject

internal fun edzetMergeEnd(s: String, start: Int): Int {
    var quoted = false
    var i = start + 2
    while (i < s.length - 1 && i - start <= 4096) {
        when (s[i]) {
            '\n' -> return -1
            '\\' -> i++
            '"' -> quoted = !quoted
            '}' -> if (!quoted && s[i + 1] == '}') return i + 2
        }
        i++
    }
    return -1
}

private fun cells(line: String, rich: Boolean): List<String> {
    val s = line.trim().removePrefix("|")
    val result = mutableListOf<String>()
    var start = 0
    var i = 0
    while (i < s.length) {
        when {
            s[i] == '\\' -> i++
            rich && s.startsWith("{{", i) -> {
                val end = edzetMergeEnd(s, i)
                if (end > 0) i = end - 1
            }
            s[i] == '|' -> {
                result.add(s.substring(start, i).trim())
                start = i + 1
            }
        }
        i++
    }
    if (start < s.length || result.isEmpty()) result.add(s.substring(start).trim())
    return result
}

private val divider = Regex(":?-+:?")

internal fun edzetPipeTable(first: String, second: String, rich: Boolean, wrapped: Boolean): EdzetPipeTable? {
    val columns = cells(second, false)
    if (!columns.all { divider.matches(it) } || cells(first, rich).size != columns.size) return null
    return EdzetPipeTable(columns, rich, wrapped)
}

internal class EdzetPipeTable(private val columns: List<String>, private val rich: Boolean, private val wrapped: Boolean) {
    private data class Origin(val cell: EdzetMarkdownNode, val row: Int, val col: Int)

    fun populate(table: EdzetMarkdownNode, lines: List<String>, reserve: (Int) -> Boolean) {
        val width = columns.size.coerceAtMost(64)
        table.data.put("columns", width).put("form", if (wrapped) "pipe" else "gfm")
        if (width < columns.size || lines.size > 2000) table.data.put("truncated", true)
        val owners = arrayOfNulls<Origin>(width)
        lines.take(2000).forEachIndexed { r, line ->
            if (!reserve(width + 1)) return
            val row = EdzetMarkdownNode("row")
            if (r == 0) row.attrs.put("header", true)
            table.children.add(row)
            val values = cells(line, rich)
            for (c in 0 until width) {
                val delim = columns[c]
                val a = JSONObject()
                when {
                    delim.startsWith(':') && delim.endsWith(':') -> a.put("align", "center")
                    delim.startsWith(':') -> a.put("align", "left")
                    delim.endsWith(':') -> a.put("align", "right")
                }
                var s = values.getOrElse(c) { "" }
                if (wrapped) edzetAttrs(s)?.let { (props, end) ->
                    if (end == s.length || s[end].isWhitespace()) {
                        a.overlay(props)
                        s = s.substring(end).trimStart()
                    }
                }
                val cell = EdzetMarkdownNode("cell", s, a)
                row.children.add(cell)
                // Earlier entries belong to this row, the remainder to the row above.
                val left = owners.getOrNull(c - 1)
                val owner = when {
                    !wrapped -> null
                    s == "<" -> left?.takeIf { it.row == r || it.col + it.cell.data.optInt("colSpan", 1) > c }
                    s == "^" -> owners[c]?.takeIf { it.col == c || it === left }
                    else -> null
                }
                if (owner == null) owners[c] = Origin(cell, r, c)
                else {
                    if (owner.row == r) owner.cell.data.put("colSpan", c - owner.col + 1)
                    if (owner.col == c) owner.cell.data.put("rowSpan", r - owner.row + 1)
                    owners[c] = owner
                    cell.data.put("covered", true)
                    cell.source = ""
                }
            }
        }
    }
}
