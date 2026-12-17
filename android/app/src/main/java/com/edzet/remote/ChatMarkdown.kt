package com.edzet.remote

// Only style local text. Leave HTML, links and images inert, and preserve
// incomplete markup rather than swallowing the rest of a reply.
internal enum class ChatStyle { HEADING, BOLD, CODE }
internal data class ChatRange(val style: ChatStyle, val start: Int, val end: Int)
internal data class ChatMarkdown(val text: String, val ranges: List<ChatRange>)

private val heading = Regex("^#{1,6} +")
private val inline = Regex("""\*\*([^*\n]+)\*\*|`([^`\n]+)`""")

internal fun chatMarkdown(source: String): ChatMarkdown {
    val out = StringBuilder()
    val ranges = mutableListOf<ChatRange>()
    var code = false
    var first = true
    // Bound span work even for machine-generated code or markup.
    for (line in source.lineSequence()) {
        if (ranges.size > 1024) return ChatMarkdown(source, emptyList())
        if (line.startsWith("```")) {
            code = !code
            continue
        }
        if (!first) out.append('\n')
        first = false
        val start = out.length
        if (code) {
            out.append(line)
            if (line.isNotEmpty()) ranges.add(ChatRange(ChatStyle.CODE, start, out.length))
            continue
        }
        val prefix = heading.find(line)
        var pos = prefix?.value?.length ?: 0
        if (line.startsWith("- ") || line.startsWith("* ")) {
            out.append("• ")
            pos = 2
        }
        for (match in inline.findAll(line, pos)) {
            if (ranges.size >= 1024) return ChatMarkdown(source, emptyList())
            out.append(line, pos, match.range.first)
            val before = out.length
            val bold = match.groups[1] != null
            out.append(match.groupValues[if (bold) 1 else 2])
            ranges.add(ChatRange(if (bold) ChatStyle.BOLD else ChatStyle.CODE, before, out.length))
            pos = match.range.last + 1
        }
        out.append(line, pos, line.length)
        if (prefix != null && out.length > start) ranges.add(ChatRange(ChatStyle.HEADING, start, out.length))
    }
    if (code || ranges.size > 1024) return ChatMarkdown(source, emptyList())
    return ChatMarkdown(out.toString(), ranges)
}
