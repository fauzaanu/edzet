package com.edzet.remote

private val token = Regex("""\{(page|pages|sectionpages|title|date(?::iso|:long|:dv)?|check|checked|datefield|br|tab|blank:[^}\s]{1,16}|pageref:[\p{L}\p{N}_-]{1,64}|select:"(?:[^"\\\n]|\\.){1,500}")\}""")
private val footnote = Regex("""\[\^([^\]\s]{1,64})\]""")
private val autoLink = Regex("""<([A-Za-z][A-Za-z0-9+.-]{1,31}:[^\s<>]+|[^\s<>@]+@[^\s<>@]+)>""")
private val bareLink = Regex("""https?://[^\s<]+""")
private val titlePart = Regex("""\s*("[^"]*"|'[^']*'|\([^)]*\))?\s*\)""")
private val escape = Regex("""\\([!-\/:-@\[-`{-~])""")

private fun runEnd(s: String, start: Int): Int {
    var i = start + 1
    while (i < s.length && s[i] == s[start]) i++
    return i
}

private fun destination(s: String, start: Int): Triple<String, String, Int>? {
    var i = start + 1
    while (i < s.length && s[i].isWhitespace()) i++
    val begin = i
    if (s.getOrNull(i) == '<') {
        i = s.indexOf('>', i) + 1
        if (i == 0) return null
    } else {
        var depth = 0
        while (i < s.length && !s[i].isWhitespace()) {
            when (s[i]) {
                '(' -> depth++
                ')' -> if (depth-- == 0) break
                '\\' -> if (i + 1 < s.length) i++
            }
            i++
        }
    }
    val title = titlePart.matchAt(s, i) ?: return null
    val href = s.substring(begin, i).removeSurrounding("<", ">")
    return Triple(href.replace(escape, "$1"), title.groupValues[1].drop(1).dropLast(1).replace(escape, "$1"), title.range.last + 1)
}

internal class EdzetMarkdownInline(
    private val rich: Boolean,
    private val refs: Map<String, Pair<String, String>>,
) {
    // Bound unsuccessful delimiter searches on long, malformed Markdown.
    private var budget = 0
    private var remaining = 16384
    var truncated = false
        private set

    fun parse(s: String): List<EdzetMarkdownNode> {
        budget = 32 * s.length + 256
        return nodes(s, 0)
    }

    private fun closer(s: String, start: Int, size: Int): Int {
        val c = s[start]
        var i = start + size
        while (i < s.length && budget-- > 0) {
            when {
                s[i] == c -> {
                    val end = runEnd(s, i)
                    val n = end - i
                    if (c == '`' && n == size) return i
                    if (c != '`' && (n == size || n == 3 && c in "*_" && size < 3) &&
                        end - size > start + size && !s[end - size - 1].isWhitespace() &&
                        (c != '_' || s.getOrNull(end)?.isLetterOrDigit() != true)) return end - size
                    i = end
                }
                c != '`' && s[i] == '\\' -> i += 2
                c != '`' && s[i] == '`' -> {
                    val n = runEnd(s, i) - i
                    val close = closer(s, i, n)
                    i = (if (close == -1) i else close) + n
                }
                else -> i++
            }
        }
        return -1
    }

    private fun bracket(s: String, start: Int, depth: Int): Pair<EdzetMarkdownNode, Int>? {
        val image = s[start] == '!'
        val open = if (image) start + 1 else start
        if (s.getOrNull(open) != '[') return null
        if (rich && !image) footnote.matchAt(s, start)?.let {
            val b = EdzetMarkdownNode("footnoteRef", it.value)
            b.data.put("arg", it.groupValues[1])
            return b to it.range.last + 1
        }
        var i = open + 1
        var level = 1
        while (i < s.length && budget-- > 0) {
            when (s[i]) {
                '\\' -> i++
                '[' -> level++
                ']' -> if (--level == 0) break
            }
            i++
        }
        if (level != 0) return null
        val label = s.substring(open + 1, i++)
        if (rich && !image) edzetAttrs(s, i)?.let { (attrs, end) ->
            val span = EdzetMarkdownNode("span", attrs = attrs)
            span.children.addAll(nodes(label, depth + 1))
            return span to end
        }
        val link = if (s.getOrNull(i) == '(') destination(s, i) ?: return null else {
            var key = label
            if (s.getOrNull(i) == '[') {
                val end = s.indexOf(']', i + 1)
                if (end < 0) return null
                key = s.substring(i + 1, end).ifEmpty { label }
                i = end + 1
            }
            val ref = refs[edzetLabel(key)] ?: return null
            Triple(ref.first, ref.second, i)
        }
        i = link.third
        val b = EdzetMarkdownNode(if (image) "image" else "link")
        b.data.put("href", link.first)
        if (link.second.isNotEmpty()) b.data.put("title", link.second)
        val children = nodes(label, depth + 1)
        if (image) {
            b.source = children.joinToString("") { it.visible() }
            b.data.put("src", link.first).put("alt", b.source)
            if (rich) edzetAttrs(s, i)?.let { (attrs, end) -> b.attrs.overlay(attrs); i = end }
        } else b.children.addAll(children)
        return b to i
    }

    private fun field(s: String, i: Int): Pair<EdzetMarkdownNode, Int>? {
        if (s.startsWith("{{", i)) {
            val end = edzetMergeEnd(s, i)
            if (end < 0) return null
            val raw = s.substring(i, end)
            val name = raw.drop(2).dropLast(2).substringBefore('|').trim()
            if (name.isEmpty()) return null
            val b = EdzetMarkdownNode("field", "{{$name}}")
            b.data.put("field", "merge").put("arg", name).put("raw", raw)
            return b to end
        }
        val match = token.matchAt(s, i) ?: return null
        val name = match.groupValues[1].substringBefore(':')
        val arg = match.groupValues[1].substringAfter(':', "").removeSurrounding("\"")
        val b = when (name) {
            "br" -> EdzetMarkdownNode("break", "\n")
            "tab" -> EdzetMarkdownNode("tab", "\t")
            "check", "checked" -> EdzetMarkdownNode("check", if (name == "checked") "☑" else "☐").also {
                it.attrs.put("checked", name == "checked")
            }
            "blank" -> EdzetMarkdownNode("blank", "______").also { it.attrs.put("width", arg) }
            "select" -> EdzetMarkdownNode("select", arg.substringBefore('|'))
            else -> EdzetMarkdownNode("field", match.value).also { it.data.put("field", name) }
        }
        if (arg.isNotEmpty()) b.data.put("arg", arg)
        return b to match.range.last + 1
    }

    private fun nodes(s: String, depth: Int): List<EdzetMarkdownNode> {
        val result = mutableListOf<EdzetMarkdownNode>()
        val text = StringBuilder()
        var i = 0
        fun flush() {
            if (text.isNotEmpty()) {
                result.add(EdzetMarkdownNode("text", text.toString()))
                text.clear()
            }
        }
        fun emit(b: EdzetMarkdownNode, end: Int) {
            flush()
            result.add(b)
            remaining--
            i = end
        }
        while (i < s.length) {
            if (remaining <= 0) {
                truncated = true
                break
            }
            val c = s[i]
            val next = s.getOrNull(i + 1)
            val before = i
            when {
                c == '\\' && next == '\n' -> emit(EdzetMarkdownNode("break", "\n"), i + 2)
                c == '\\' && next != null && next in '!'..'~' && !next.isLetterOrDigit() -> {
                    text.append(next)
                    i += 2
                }
                c == '\n' || rich && c == '\t' -> emit(EdzetMarkdownNode(if (c == '\n') "break" else "tab", c.toString()), i + 1)
                depth < 16 && (c == '[' || c == '!') -> bracket(s, i, depth)?.let { emit(it.first, it.second) }
                rich && c == '{' -> field(s, i)?.let { emit(it.first, it.second) }
                rich && c == '$' -> {
                    val size = if (next == '$') 2 else 1
                    var j = i + size
                    if (size == 2 || next?.isWhitespace() == false) while (j < s.length && budget-- > 0) {
                        if (size == 1 && s[j] == '\n') break
                        if (s[j] == '$' && (if (size == 2) s.getOrNull(j + 1) == '$'
                            else !s[j - 1].isWhitespace() && s.getOrNull(j + 1)?.isDigit() != true)) {
                            val value = s.substring(i + size, j).trim()
                            if (value.isNotEmpty()) {
                                val b = EdzetMarkdownNode("math", value)
                                if (size == 2) b.data.put("field", "display")
                                emit(b, j + size)
                            }
                            break
                        }
                        j += if (s[j] == '\\') 2 else 1
                    }
                }
                c == '`' || depth < 16 && c in "*_~=" -> {
                    val end = runEnd(s, i)
                    val size = end - i
                    val valid = c == '`' || end < s.length && !s[end].isWhitespace() &&
                        (if (c in "~=") size == 2 else size <= 3) && (c != '_' || s.getOrNull(i - 1)?.isLetterOrDigit() != true)
                    val close = if (valid) closer(s, i, size) else -1
                    if (close < 0) {
                        text.append(s, i, end)
                        i = end
                    } else if (c == '`') {
                        val v = s.substring(end, close).replace('\n', ' ')
                        emit(EdzetMarkdownNode("code", if (v.isBlank()) v else v.removeSurrounding(" ")), close + size)
                    } else {
                        val kind = when {
                            c == '~' -> "strike"
                            c == '=' -> "highlight"
                            size == 1 -> "emph"
                            else -> "strong"
                        }
                        val b = EdzetMarkdownNode(kind)
                        val inner = if (size == 3) EdzetMarkdownNode("emph").also { b.children.add(it) } else b
                        inner.children.addAll(nodes(s.substring(end, close), depth + 1))
                        emit(b, close + size)
                    }
                }
                c == '<' || c == 'h' && s.getOrNull(i - 1)?.isLetterOrDigit() != true -> {
                    val match = if (c == '<') autoLink.matchAt(s, i) else bareLink.matchAt(s, i)
                    if (match != null) {
                        val url = if (c == '<') match.groupValues[1] else match.value.trimEnd('.', ',', ';', ':', '?', '!')
                        val b = EdzetMarkdownNode("link")
                        b.data.put("href", if (':' in url) url else "mailto:$url")
                        b.children.add(EdzetMarkdownNode("text", url))
                        emit(b, i + url.length + if (c == '<') 2 else 0)
                    }
                }
            }
            if (before == i) text.append(s[i++])
        }
        flush()
        return result
    }
}

internal fun EdzetMarkdownNode.visible(): String =
    if (children.isEmpty()) source else children.joinToString("") { it.visible() }
