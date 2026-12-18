package com.edzet.remote

import org.json.JSONArray
import org.json.JSONObject

private fun direction(text: String): String {
    for (c in text) {
        if (c in '\u0780'..'\u07bf') return "rtl"
        if (c.isLetter()) return when (Character.getDirectionality(c)) {
            Character.DIRECTIONALITY_RIGHT_TO_LEFT, Character.DIRECTIONALITY_RIGHT_TO_LEFT_ARABIC -> "rtl"
            else -> "ltr"
        }
    }
    return ""
}

private fun EdzetMarkdownNode.metadata(): JSONObject {
    data.put("kind", kind)
    if (attrs.length() > 0) data.put("attrs", attrs)
    for (key in listOf("style", "id", "align")) if (attrs.has(key)) data.put(key, attrs.get(key))
    return data
}

private fun JSONArray.objects() = (0 until length()).asSequence().map { getJSONObject(it) }

private val runKeys = listOf("bold", "italic", "underline", "u", "strike", "highlight", "code", "color", "bg",
    "size", "font", "enFont", "dvFont", "dvSize", "weight", "dir", "sup", "sub", "href", "style")
private val headingStyleRegex = Regex("Heading[1-6]")

internal class EdzetMarkdownPreview(
    private val layout: JSONObject,
    refs: Map<String, Pair<String, String>>,
    private val rich: Boolean,
    private val includeStructure: Boolean = true,
) {
    private val inline = EdzetMarkdownInline(rich, refs)
    private val blocks = JSONArray()
    private val numbering = EdzetMarkdownNumbering(layout)
    private val anchors = mutableMapOf<String, String>()
    private val crossReferences = mutableListOf<EdzetMarkdownNode>()
    private var truncated = false

    fun document(roots: List<EdzetMarkdownNode>, notes: Map<String, EdzetMarkdownNode>): JSONObject {
        val tree = JSONArray()
        val footnotes = JSONObject()
        val explicit = layout.optString("direction").takeIf { it == "rtl" || it == "ltr" }.orEmpty()
        for (node in roots + notes.values) {
            numbering.assign(node)
            collect(node, notes)
        }
        for (link in crossReferences) {
            val id = link.data.getString("href").drop(1)
            link.children.add(EdzetMarkdownNode("text", anchors[id].orEmpty().ifEmpty { id }))
        }
        fun finish(node: EdzetMarkdownNode) {
            prepare(node, JSONObject())
            resolve(node, explicit, "ltr")
            project(node)
        }
        for (node in roots) {
            finish(node)
            if (includeStructure) tree.put(node.data)
        }
        for ((id, node) in notes) {
            finish(node)
            if (includeStructure) footnotes.put(id, node.data)
        }
        val out = JSONObject().put("ok", true).put("format", "document").put("dialect", if (rich) 2 else 1)
            .put("blocks", blocks).put("truncated", truncated || inline.truncated)
        if (includeStructure) {
            out.put("structure", tree).put("layout", layout).put("footnotes", footnotes)
        }
        return out
    }

    private fun style(base: JSONObject, attrs: JSONObject, fallback: String = ""): JSONObject {
        val props = JSONObject().overlay(base)
        val styles = layout.optJSONObject("styles")
        fun apply(name: String, depth: Int) {
            if (depth >= 8 || name.isEmpty()) return
            val named = styles?.optJSONObject(name)
            if (name == "Title" || headingStyleRegex.matches(name)) props.put("bold", true)
            if (name == "Subtitle" || name == "Heading6" || name == "Caption") props.put("italic", true)
            if (named != null) {
                apply(named.optString("basedOn"), depth + 1)
                props.overlay(named)
            }
        }
        apply(attrs.optString("style", fallback), 0)
        props.overlay(attrs)
        if (props.optInt("weight") >= 600 && !attrs.has("bold")) props.put("bold", true)
        return props
    }

    private fun run(node: EdzetMarkdownNode, parent: JSONObject, runs: JSONArray): JSONObject {
        val obj = node.metadata()
        val props = style(parent, node.attrs)
        when (node.kind) {
            "strong" -> props.put("bold", true)
            "emph" -> props.put("italic", true)
            "highlight", "strike", "code" -> props.put(node.kind, true)
            "link" -> props.put("href", obj.optString("href"))
            "image" -> props.put("italic", true)
            "math" -> props.put("code", true)
        }
        if (node.children.isNotEmpty()) {
            if (includeStructure) {
                obj.put("children", JSONArray(node.children.map { run(it, props, runs) }))
            } else {
                for (child in node.children) run(child, props, runs)
            }
        } else {
            obj.put("text", node.source)
            val r = JSONObject().overlay(obj)
            for (key in runKeys) if (props.has(key)) r.put(key, props.get(key))
            if (props.has("strike")) r.put("strike", props.optBoolean("strike") || props.optString("strike") in listOf("single", "double"))
            if (node.kind == "footnoteRef") r.put("text", "[" + node.source + "]")
            if (node.kind == "image" && node.source.isEmpty()) r.put("text", "Image")
            if (r.optString("text").isNotEmpty()) runs.put(r)
        }
        return obj
    }

    // Resolve inlines after all definitions have been collected, including forward references.
    private fun collect(b: EdzetMarkdownNode, notes: Map<String, EdzetMarkdownNode>) {
        val content = when (b.kind) {
            "heading", "paragraph" -> inline.parse(b.source)
            "cell" -> if (b.children.isEmpty()) inline.parse(b.source) else emptyList()
            "code", "math" -> listOf(EdzetMarkdownNode(b.kind, b.source))
            else -> emptyList()
        }
        if (b.kind == "paragraph" && content.singleOrNull()?.kind == "image") {
            b.kind = "image"
            b.attrs.overlay(content.first().attrs)
            b.data.overlay(content.first().data)
        }
        b.inlines = content
        if (b.kind == "image" || b.kind == "table") {
            val caption = numbering.caption(b)
            if (caption.isNotEmpty()) b.data.put("caption", caption)
        }
        val id = b.attrs.optString("id")
        if (id.isNotEmpty()) {
            val number = b.data.optString("number")
            val label = if (b.kind == "heading") (number + " " + content.joinToString("") { it.visible() }).trim() else number
            anchors.putIfAbsent(id, label)
        }
        fun visit(node: EdzetMarkdownNode) {
            when (node.kind) {
                "footnoteRef" -> {
                    val note = notes[node.data.optString("arg")]
                    if (note == null) {
                        node.kind = "text"
                        node.data.remove("arg")
                    } else node.source = numbering.noteLabel(note)
                }
                "link" -> if (node.children.isEmpty() && node.data.optString("href").startsWith('#')) crossReferences.add(node)
                "span" -> if (node.attrs.has("id")) anchors.putIfAbsent(node.attrs.getString("id"), node.visible())
            }
            node.children.forEach(::visit)
        }
        content.forEach(::visit)
        b.children.forEach { collect(it, notes) }
    }

    private fun prepare(b: EdzetMarkdownNode, inherited: JSONObject): String {
        val content = b.inlines
        val obj = b.metadata()
        if (obj.optBoolean("truncated")) truncated = true
        val defaultStyle = when (b.kind) {
            "heading" -> "Heading" + obj.getInt("level")
            "paragraph" -> "Normal"
            "code" -> "Code"
            "quote" -> "Quote"
            else -> ""
        }
        val props = style(JSONObject().overlay(layout.optJSONObject("defaults")).overlay(inherited), b.attrs, defaultStyle)
        for (key in listOf("align", "lineHeight", "size", "fill")) {
            if (props.has(key)) obj.put(key, props.get(key))
        }
        val runs = JSONArray()
        if (b.kind == "code" || b.kind == "math") obj.put("literal", b.source)
        if (content.isNotEmpty()) {
            if (includeStructure) {
                val inlines = JSONArray(content.map { run(it, props, runs) })
                if (b.kind !in listOf("code", "math", "image")) obj.put("inlines", inlines)
            } else {
                for (child in content) run(child, props, runs)
            }
            obj.put("runs", runs)
        }
        var detected = if (b.kind == "code" || b.kind == "math") "" else direction(content.joinToString("") {
            if (it.kind in listOf("field", "footnoteRef")) "" else it.visible()
        })
        if (b.children.isNotEmpty()) {
            val children = JSONArray()
            for (child in b.children) {
                val d = prepare(child, props)
                if (detected.isEmpty()) detected = d
                children.put(child.data)
            }
            obj.put("children", children)
        }
        if (b.kind == "cell") {
            obj.put("text", if (b.children.isEmpty()) runs.objects().joinToString("") { it.getString("text") }
                else b.children.joinToString("\n") { plain(it) })
            for (key in listOf("row", "col")) {
                val span = b.attrs.optInt(key + "span", 1)
                if (span > 1) obj.put(key + "Span", span)
            }
        }
        if (b.kind == "table") table(b)
        obj.put("dir", detected)
        return detected
    }

    private fun plain(b: EdzetMarkdownNode): String = b.data.optJSONArray("runs")?.objects()
        ?.joinToString("") { it.getString("text") } ?: b.children.joinToString("\n") { plain(it) }

    private fun resolve(b: EdzetMarkdownNode, inherited: String, parent: String) {
        val explicit = b.attrs.optString("dir").takeIf { it == "rtl" || it == "ltr" } ?: inherited
        val dir = when {
            b.kind == "code" || b.kind == "math" -> "ltr"
            explicit.isNotEmpty() -> explicit
            else -> b.data.optString("dir").ifEmpty { parent }
        }
        b.data.put("dir", dir).put("rtl", dir == "rtl")
        b.children.forEach { resolve(it, explicit, dir) }
    }

    private fun table(b: EdzetMarkdownNode) {
        val rows = JSONArray()
        val occupied = IntArray(64)
        var width = 0
        val headers = b.attrs.optInt("headerRows", b.children.count { it.attrs.optBoolean("header") })
        val pipe = b.data.has("form")
        for ((r, row) in b.children.filter { it.kind == "row" }.withIndex()) {
            val cells = JSONArray()
            var col = 0
            for (cell in row.children.filter { it.kind == "cell" }) {
                if (!pipe) while (col < occupied.size && occupied[col] > r) {
                    cells.put(JSONObject().put("covered", true).put("text", ""))
                    col++
                }
                val data = cell.data
                if (if (pipe) r < headers else row.attrs.optBoolean("header")) data.put("header", true).put("bold", true)
                cells.put(data)
                val span = if (pipe) 1 else data.optInt("colSpan", 1).coerceIn(1, 64)
                for (k in col until minOf(col + span, occupied.size)) {
                    occupied[k] = r + data.optInt("rowSpan", 1).coerceIn(1, 2000)
                    if (k > col) cells.put(JSONObject().put("covered", true).put("text", ""))
                }
                col += span
            }
            width = maxOf(width, col)
            rows.put(cells)
        }
        b.data.put("rows", rows).put("columns", width).put("headerRows", headers)
        if (!pipe) b.data.put("form", "blocks")
    }

    private fun project(b: EdzetMarkdownNode, quoted: Boolean = false, prefix: String = "", level: Int = 0) {
        if (blocks.length() >= 1024) {
            truncated = true
            return
        }
        val data = b.data
        val marker = when (b.kind) {
            "listItem" -> when {
                data.has("checked") -> if (data.getBoolean("checked")) "☑" else "☐"
                else -> data.optString("number")
            }
            "heading" -> data.optString("number")
            "footnote" -> "[" + data.optString("label", data.getString("id")) + "]"
            else -> ""
        }
        val label = prefix + if (marker.isEmpty()) "" else "$marker  "
        val depth = if (b.kind == "listItem") data.optInt("level") else level
        val quote = quoted || b.kind in listOf("quote", "callout", "box")
        if (b.children.isNotEmpty() && b.kind != "table") {
            b.children.forEachIndexed { i, child -> project(child, quote, if (i == 0) label else "", depth) }
            return
        }
        val out = JSONObject().overlay(data)
        out.remove("children")
        out.put("sourceKind", b.kind)
        if (depth > 0) out.put("listLevel", depth)
        when {
            b.kind == "table" -> Unit
            b.kind in listOf("pageBreak", "columnBreak") -> out.put("kind", "rule").put(b.kind, true)
            quote && b.kind == "paragraph" -> out.put("kind", "quote")
            b.kind in listOf("toc", "index", "listOf") -> out.put("runs", JSONArray().put(
                JSONObject().put("text", b.attrs.optString("title", b.data.optString("name"))).put("bold", true)))
        }
        if (label.isNotEmpty()) {
            val markerText = "  ".repeat((depth - 1).coerceAtLeast(0)) + label
            if (depth > 0) out.put("marker", label.trimEnd())
            val runs = JSONArray().put(JSONObject().put("text", markerText))
            out.optJSONArray("runs")?.objects()?.forEach { runs.put(it) }
            out.put("runs", runs)
        }
        if (out.has("runs") || out.optString("kind") in listOf("rule", "table")) blocks.put(out)
    }
}
