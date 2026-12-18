package com.edzet.remote

import org.json.JSONObject

// Parsing is local and read-only. URLs and asset paths remain inert strings.
// "structure" retains containers and list items, "blocks" is the reader projection.
internal fun parseEdzetMarkdown(body: String, layout: String): JSONObject =
    parseEdzetMarkdownInternal(body, layout, includeStructure = true)

// Lightweight direct-to-blocks path for runtime preview rendering (skips unused structure/inlines JSON trees).
internal fun parseEdzetMarkdownBlocks(body: String, layout: String): JSONObject =
    parseEdzetMarkdownInternal(body, layout, includeStructure = false)

private fun parseEdzetMarkdownInternal(body: String, layout: String, includeStructure: Boolean): JSONObject {
    val settings = runCatching { JSONObject(layout) }.getOrNull() ?: JSONObject()
    val rich = settings.optInt("dialect") == 2
    val parser = EdzetMarkdownParser(rich)
    // The transport bounds bytes, but a compact input can still expand into
    // hundreds of thousands of rows, items, or Android views.
    val lines = body.lineSequence().take(32769).toList()
    val roots = parser.blocks(lines.take(32768))
    val doc = EdzetMarkdownPreview(settings, parser.references, rich, includeStructure).document(roots, parser.notes)
    if (parser.truncated || lines.size > 32768) doc.put("truncated", true)
    return doc
}

internal class EdzetMarkdownNode(
    var kind: String,
    var source: String = "",
    val attrs: JSONObject = JSONObject(),
    val children: MutableList<EdzetMarkdownNode> = mutableListOf(),
) {
    val data = JSONObject()
    var inlines: List<EdzetMarkdownNode> = emptyList()
}

internal fun JSONObject.overlay(other: JSONObject?): JSONObject = apply {
    other?.keys()?.forEach { put(it, other.get(it)) }
}

private val attrItem = Regex("""([#.])([\p{L}\p{N}_-]{1,64})|([A-Za-z][A-Za-z0-9_-]{0,31})=("[^"\n\\]*+(?:\\.[^"\n\\]*+)*+"|[^ \t"{}\n]+)""")
private val unescapeAttr = Regex("""\\(.)""")
private val whitespaceRun = Regex("""\s+""")
private val trailingHashes = Regex("""(?:^|[ \t]+)#+$""")

// Return the first position after the closing brace. Quoted captions may contain braces.
internal fun edzetAttrs(s: String, start: Int = 0): Pair<JSONObject, Int>? {
    if (s.getOrNull(start) != '{') return null
    var i = start + 1
    val attrs = JSONObject()
    while (i < s.length) {
        if (s[i] == '}' && attrs.length() > 0) return attrs to i + 1
        if (s[i] == ' ' || s[i] == '\t') {
            i++
            continue
        }
        val match = attrItem.matchAt(s, i) ?: return null
        val (prefix, name, key, raw) = match.destructured
        val value = if (raw.startsWith('"')) raw.drop(1).dropLast(1).replace(unescapeAttr, "$1") else raw
        when (prefix) {
            "#" -> attrs.put("id", name)
            "." -> attrs.put("style", name)
            else -> attrs.put(key, when (key) {
                "weight", "start", "rowspan", "colspan", "depth", "headerRows" -> value.toIntOrNull() ?: value
                else -> value.toBooleanStrictOrNull() ?: value
            })
        }
        i += match.value.length
        if (s.getOrNull(i) !in listOf(' ', '\t', '}')) return null
    }
    return null
}

internal fun edzetLabel(s: String) = s.trim().lowercase().replace(whitespaceRun, " ")

private val heading = Regex("""^ {0,3}(#{1,6})(?:[ \t]+(.*))?$""")
private val setext = Regex("""^ {0,3}(=+|-+)[ \t]*$""")
private val quote = Regex("""^ {0,3}>[ \t]?""")
private val marker = Regex("""^( {0,3})([-+*]|\d{1,9}[.)])([ \t]+|$)""")
private val task = Regex("""^\[([ xX])\](?:[ \t]+|$)""")
private val fence = Regex("""^( {0,3})(`{3,}+[^`]*|~{3,}.*)$""")
private val container = Regex("""^ {0,3}:{3,}[ \t]*([A-Za-z][A-Za-z0-9-]*)[ \t]*(\{.*\})?[ \t]*$""")
private val close = Regex("""^ {0,3}:{3,}[ \t]*$""")
private val note = Regex("""^ {0,3}\[\^([^\]\s]{1,64})\]:(?:[ \t]+|$)""")
private val reference = Regex("""^ {0,3}\[([^\]^\\][^\]\\]{0,998})\]:[ \t]*(<[^>]*>|\S+)(?:[ \t]+("[^"]*"|'[^']*'|\([^)]*\)))?[ \t]*$""")
private val leaves = mapOf("pagebreak" to "pageBreak", "colbreak" to "columnBreak", "toc" to "toc", "list-of" to "listOf", "index" to "index")
private val groups = setOf("section", "columns", "callout", "box", "grid", "cell", "row", "keep", "table")

private fun rule(s: String): Boolean {
    val t = s.trimStart(' ')
    if (s.length - t.length > 3 || t.isEmpty() || t[0] !in "*-_") return false
    return t.all { it == t[0] || it == ' ' || it == '\t' } && t.count { it == t[0] } >= 3
}

private fun indent(s: String, initial: Int = 0): Int {
    var col = initial
    for (c in s) col += when (c) {
        ' ' -> 1
        '\t' -> 4 - col % 4
        else -> break
    }
    return col
}

private fun strip(s: String, width: Int): String {
    var cols = 0
    return s.dropWhile {
        if (cols >= width || (it != ' ' && it != '\t')) false
        else {
            cols += if (it == ' ') 1 else 4 - cols % 4
            true
        }
    }
}

private class EdzetMarkdownParser(private val rich: Boolean) {
    private var remaining = 8192
    var truncated = false
        private set

    private fun reserve(count: Int = 1): Boolean {
        if (remaining < count) {
            truncated = true
            return false
        }
        remaining -= count
        return true
    }

    val references = mutableMapOf<String, Pair<String, String>>()
    val notes = linkedMapOf<String, EdzetMarkdownNode>()

    private fun attrs(s: String): JSONObject? {
        if (!rich || indent(s) > 3) return null
        val t = s.trim()
        return edzetAttrs(t)?.takeIf { it.second == t.length }?.first
    }

    private fun starts(lines: List<String>, i: Int): Boolean {
        val s = lines[i]
        if (s.isBlank() || heading.matches(s) || quote.containsMatchIn(s) || rule(s) || fence.matches(s)) return true
        if (rich && (s.trim() == "$$" || close.matches(s) || container.matches(s) || note.containsMatchIn(s) ||
                (attrs(s) != null && !lines.getOrNull(i + 1).isNullOrBlank()))) return true
        val m = marker.find(s) ?: return false
        return m.value.length < s.length && (m.groupValues[2].dropLast(1).toIntOrNull() ?: 1) == 1
    }

    fun blocks(lines: List<String>, depth: Int = 0): MutableList<EdzetMarkdownNode> {
        if (depth > 8) return mutableListOf(EdzetMarkdownNode("paragraph", lines.joinToString("\n")))
        val root = EdzetMarkdownNode("root")
        val stack = mutableListOf(root)
        var pending = JSONObject()
        var i = 0
        while (i < lines.size) {
            val s = lines[i]
            if (s.isBlank()) {
                pending = JSONObject()
                i++
                continue
            }
            if (!reserve()) break
            val parent = stack.last()
            val a = pending
            pending = JSONObject()
            fun add(kind: String, text: String = "") = EdzetMarkdownNode(kind, text, a).also { parent.children.add(it) }
            val open = if (rich && ':' in s) container.matchEntire(s) else null
            val h = if ('#' in s) heading.matchEntire(s) else null
            val m = marker.find(s)
            val f = if ('`' in s || '~' in s) fence.matchEntire(s) else null
            val n = if (rich && "[^" in s) note.find(s) else null
            val ref = if (a.length() == 0 && '[' in s && ':' in s) reference.matchEntire(s) else null
            val attr = if (rich && '{' in s) attrs(s) else null
            when {
                f != null || rich && s.trim() == "$$" -> {
                    val t = s.trim()
                    val delimiter = t.takeWhile { it == t[0] }
                    val b = add(if (f == null) "math" else "code")
                    val info = t.drop(delimiter.length).trim().takeWhile { !it.isWhitespace() }
                    if (info.isNotEmpty()) b.data.put("name", info)
                    val content = mutableListOf<String>()
                    i++
                    while (i < lines.size) {
                        val line = lines[i++]
                        val trimmed = line.trim()
                        if (if (f == null) trimmed == "$$" else indent(line) <= 3 &&
                            trimmed.length >= delimiter.length && trimmed.all { it == delimiter[0] }) break
                        content.add(if (f == null) line else strip(line, indent(s)))
                    }
                    b.source = content.joinToString("\n")
                }
                rich && close.matches(s) -> {
                    if (stack.size > 1) stack.removeAt(stack.lastIndex)
                    i++
                }
                open != null -> {
                    val name = open.groupValues[1].lowercase()
                    a.overlay(attrs(open.groupValues[2]))
                    val kind = leaves[name] ?: name.takeIf { it in groups } ?: "unknown"
                    if (name !in leaves && (stack.size > 8 || name == "section" && stack.any { it.kind == name })) {
                        stack.add(parent)
                    } else {
                        val b = add(kind)
                        b.data.put("name", name)
                        if (name !in leaves) stack.add(b)
                    }
                    i++
                }
                attr != null && !lines.getOrNull(i + 1).isNullOrBlank() -> {
                    pending = a.overlay(attr)
                    i++
                }
                n != null -> {
                    val id = n.groupValues[1]
                    val inner = mutableListOf(s.drop(n.value.length))
                    edzetAttrs(inner[0])?.let { (props, end) ->
                        a.overlay(props)
                        inner[0] = inner[0].drop(end).trimStart()
                    }
                    i++
                    while (i < lines.size && (lines[i].isBlank() || indent(lines[i]) >= 2)) inner.add(strip(lines[i++], 4))
                    val b = EdzetMarkdownNode("footnote", attrs = a, children = blocks(inner, depth + 1))
                    b.data.put("id", id)
                    notes.putIfAbsent(id, b)
                }
                !rich && indent(s) >= 4 -> {
                    val content = mutableListOf<String>()
                    while (i < lines.size && (lines[i].isBlank() || indent(lines[i]) >= 4)) content.add(strip(lines[i++], 4))
                    add("code", content.dropLastWhile { it.isBlank() }.joinToString("\n"))
                }
                h != null -> {
                    var text = h.groupValues[2].trim().replace(trailingHashes, "")
                    if (rich && text.endsWith('}')) {
                        val k = text.indexOfLast { it == '{' }
                        if (k >= 0 && (k == 0 || text[k - 1].isWhitespace())) attrs(text.substring(k))?.let {
                            a.overlay(it)
                            text = text.take(k).trimEnd()
                        }
                    }
                    add("heading", text).data.put("level", h.groupValues[1].length)
                    i++
                }
                rule(s) -> {
                    add("rule")
                    i++
                }
                quote.containsMatchIn(s) -> {
                    val inner = mutableListOf<String>()
                    while (i < lines.size) {
                        val q = quote.find(lines[i])
                        if (q == null && (inner.last().isBlank() || starts(lines, i))) break
                        inner.add(lines[i++].drop(q?.value?.length ?: 0))
                    }
                    add("quote").children.addAll(blocks(inner, depth + 1))
                }
                m != null -> i = list(lines, i, m, depth, add("list"))
                ref != null -> {
                    val (label, href, title) = ref.destructured
                    references.putIfAbsent(edzetLabel(label), href.removeSurrounding("<", ">") to title.drop(1).dropLast(1))
                    i++
                }
                else -> {
                    val table = if ('|' in s && indent(s) <= 3 && i + 1 < lines.size)
                        edzetPipeTable(s, lines[i + 1], rich, parent.kind == "table") else null
                    if (table != null) {
                        val first = i
                        i += 2
                        while (i < lines.size && !starts(lines, i)) i++
                        val b = add("table")
                        table.populate(b, listOf(s) + lines.subList(first + 2, i), ::reserve)
                        if (parent.kind == "table") {
                            parent.children.removeAt(parent.children.lastIndex)
                            parent.children.addAll(b.children)
                            parent.attrs.overlay(b.attrs)
                            parent.data.overlay(b.data)
                        }
                        continue
                    }
                    val start = i++
                    while (i < lines.size && !setext.matches(lines[i]) && !starts(lines, i)) i++
                    val text = lines.subList(start, i).joinToString("\n") { if (rich) it.trimEnd(' ') else it.trim(' ', '\t') }
                    val underline = lines.getOrNull(i)?.let { setext.matchEntire(it) }
                    if (underline == null) add("paragraph", text)
                    else {
                        add("heading", text).data.put("level", if (underline.groupValues[1][0] == '=') 1 else 2)
                        i++
                    }
                }
            }
        }
        return root.children
    }

    private fun list(lines: List<String>, start: Int, first: MatchResult, depth: Int, b: EdzetMarkdownNode): Int {
        val symbol = first.groupValues[2]
        val number = symbol.dropLast(1).toIntOrNull()
        b.data.put("ordered", number != null).put("start", b.attrs.optInt("start", number ?: 1))
        var i = start
        while (i < lines.size) {
            val match = marker.find(lines[i]) ?: break
            if (match.groupValues[2].last() != symbol.last() || rule(lines[i])) break
            if (!reserve()) return lines.size
            val end = match.value.length - match.groupValues[3].length
            val width = indent(match.groupValues[3], end).takeIf { it <= end + 4 } ?: (end + 1)
            val inner = mutableListOf(lines[i++].drop(minOf(width, match.value.length)))
            val item = EdzetMarkdownNode("listItem")
            task.find(inner[0])?.let {
                item.data.put("checked", it.groupValues[1] != " ")
                inner[0] = inner[0].drop(it.value.length)
            }
            while (i < lines.size) {
                val line = lines[i]
                when {
                    line.isBlank() -> inner.add("")
                    indent(line) >= width -> inner.add(strip(line, width))
                    marker.containsMatchIn(line) || inner.last().isBlank() || starts(lines, i) -> break
                    else -> inner.add(line)
                }
                i++
            }
            item.children.addAll(blocks(inner, depth + 1))
            b.children.add(item)
            if (inner.last().isBlank() && i < lines.size && marker.find(lines[i])?.groupValues?.get(2)?.last() == symbol.last())
                b.data.put("loose", true)
        }
        return i
    }
}
