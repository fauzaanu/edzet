package com.edzet.remote

import org.json.JSONObject

private val placeholder = Regex("%([1-9])")
private val romanValues = mapOf(1000 to "M", 900 to "CM", 500 to "D", 400 to "CD", 100 to "C",
    90 to "XC", 50 to "L", 40 to "XL", 10 to "X", 9 to "IX", 5 to "V", 4 to "IV", 1 to "I")

internal class EdzetMarkdownNumbering(layout: JSONObject) {
    private val headings = layout.optJSONObject("numbering")?.optJSONObject("headings")
    private val arabic = layout.optJSONObject("defaults")?.optString("digits") == "arabic-indic"
    private val counters = IntArray(9)
    private val sections = IntArray(9)
    private val captions = layout.optJSONObject("numbering")?.optJSONObject("captions")
    private val notes = layout.optJSONObject("notes")
    private var figures = 0
    private var tables = 0
    private var footnotes = 0
    private var endnotes = 0
    private var last: Int? = null

    private fun format(n: Int, name: String): String {
        if (n < 1) return n.toString()
        if (name in listOf("thaana", "lower-alpha", "upper-alpha")) {
            val alphabet = when (name) {
                "thaana" -> "ހށނރބޅކއވމފދތލގޏސޑޒޓޔޕޖޗ"
                "upper-alpha" -> "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
                else -> "abcdefghijklmnopqrstuvwxyz"
            }
            val copies = (n - 1) / alphabet.length + 1
            if (copies > 128) return n.toString()
            return alphabet[(n - 1) % alphabet.length].toString().repeat(copies)
        }
        if (name in listOf("lower-roman", "upper-roman") && n <= 3999) {
            var left = n
            val roman = buildString {
                for ((value, symbol) in romanValues) while (left >= value) {
                    append(symbol)
                    left -= value
                }
            }
            return if (name == "lower-roman") roman.lowercase() else roman
        }
        if (name == "arabic-indic" || arabic) return n.toString().map { '٠' + (it - '0') }.joinToString("")
        return n.toString()
    }

    fun noteLabel(note: EdzetMarkdownNode): String {
        if (!note.data.has("label")) {
            val end = note.attrs.optString("note") == "end"
            val type = if (end) "endnoteFormat" else "footnoteFormat"
            note.data.put("label", format(if (end) ++endnotes else ++footnotes, notes?.optString(type).orEmpty()))
        }
        return note.data.getString("label")
    }

    fun caption(b: EdzetMarkdownNode): String {
        val text = b.attrs.optString("caption")
        if ("{n}" !in text) return text
        val figure = b.kind == "image"
        val key = if (figure) "figure" else "table"
        val pattern = captions?.optString(key).orEmpty().ifEmpty { if (figure) "Figure {n}" else "Table {n}" }
        val number = pattern.replace("{n}", format(if (figure) ++figures else ++tables, "decimal"))
        b.data.put("number", number)
        return text.replace("{n}", number)
    }

    fun assign(b: EdzetMarkdownNode, depth: Int = 0, inherited: JSONObject = JSONObject()) {
        if (b.kind == "heading" && headings?.optBoolean("enabled") == true) {
            val level = b.data.getInt("level") - 1
            sections[level]++
            sections.fill(0, level + 1)
            val pattern = headings.optJSONArray("levels")?.optString(level).orEmpty()
            if (pattern.isNotEmpty()) b.data.put("number", placeholder.replace(pattern) {
                format(sections[it.groupValues[1].toInt() - 1], headings.optString("format"))
            })
        }
        if (b.kind != "list") {
            b.children.forEach { assign(it, depth, inherited) }
            return
        }
        val index = depth.coerceAtMost(8)
        val definition = JSONObject().overlay(inherited).overlay(b.attrs)
        val formats = definition.optString("list").split(',')
        val markers = definition.optString("marker").split(',')
        val bullets = definition.optString("bullets", "•,◦,▪").split(',')
        fun formatAt(k: Int) = formats[minOf(k, formats.lastIndex)].ifEmpty {
            if (k == index && !b.data.optBoolean("ordered")) "bullet" else "decimal"
        }
        val type = formatAt(index)
        b.data.put("level", index + 1).put("format", type)
        val start = b.data.optInt("start", 1).coerceIn(0, 999999999)
        counters[index] = if (index == 0 && b.attrs.optBoolean("continue")) last ?: (start - 1) else start - 1
        val pattern = markers[minOf(index, markers.lastIndex)].ifEmpty { "%" + (index + 1) + "." }
        for (item in b.children) {
            counters[index]++
            counters.fill(0, index + 1)
            val label = if (type == "bullet") bullets[index % bullets.size] else placeholder.replace(pattern) {
                val k = it.groupValues[1].toInt() - 1
                format(counters[k], formatAt(k))
            }
            item.data.put("level", index + 1).put("number", label)
            assign(item, depth + 1, definition)
        }
        if (index == 0 && type != "bullet") last = counters[index]
    }
}
