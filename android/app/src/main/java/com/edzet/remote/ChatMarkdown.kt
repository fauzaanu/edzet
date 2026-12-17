package com.edzet.remote

// Only style local text. Leave HTML, links and images inert, and preserve
// incomplete markup rather than swallowing the rest of a reply.
internal enum class ChatStyle { HEADING, BOLD, CODE, ITALIC, STRIKE, QUOTE }
internal data class ChatRange(val style: ChatStyle, val start: Int, val end: Int, val level: Int = 0)
internal data class ChatMarkdown(val text: String, val ranges: List<ChatRange>)

private val heading = Regex("^#{1,6} +")
private val inline = Regex("""\*\*([^*\n]+)\*\*|`([^`\n]+)`|~~([^~\n]+)~~|(?<!\*)\*([^*\n]+)\*(?!\*)|(?<!\w)_([^_\n]+)_(?!\w)""")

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
            if (line.isNotEmpty()) ranges.add(ChatRange(ChatStyle.CODE, start, out.length, 1))
            continue
        }
        val prefix = heading.find(line)
        var pos = prefix?.value?.length ?: 0
        val quote = line.startsWith("> ")
        if (quote) pos = 2
        if (line.startsWith("- ") || line.startsWith("* ") || line.startsWith("+ ")) {
            out.append("• ")
            pos = 2
        }
        for (match in inline.findAll(line, pos)) {
            if (ranges.size >= 1024) return ChatMarkdown(source, emptyList())
            out.append(line, pos, match.range.first)
            val before = out.length
            val group = (1 until match.groups.size).first { match.groups[it] != null }
            val style = when (group) {
                1 -> ChatStyle.BOLD
                2 -> ChatStyle.CODE
                3 -> ChatStyle.STRIKE
                else -> ChatStyle.ITALIC
            }
            out.append(match.groupValues[group])
            ranges.add(ChatRange(style, before, out.length))
            pos = match.range.last + 1
        }
        out.append(line, pos, line.length)
        if (quote && out.length > start) ranges.add(ChatRange(ChatStyle.QUOTE, start, out.length))
        if (prefix != null && out.length > start)
            ranges.add(ChatRange(ChatStyle.HEADING, start, out.length, prefix.value.trim().length))
    }
    if (code || ranges.size > 1024) return ChatMarkdown(source, emptyList())
    return ChatMarkdown(out.toString(), ranges)
}
