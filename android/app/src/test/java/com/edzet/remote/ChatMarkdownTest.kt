package com.edzet.remote

import org.junit.Assert.*
import org.junit.Test

class ChatMarkdownTest {
    @Test fun formatsMixedScriptAndKeepsCodeLiteral() {
        val result = chatMarkdown("# ދިވެހި\n- **Example** `x`\n```kt\n**literal**\n```")
        assertEquals("ދިވެހި\n• Example x\n**literal**", result.text)
        assertEquals(listOf("ދިވެހި", "Example", "x", "**literal**"),
            result.ranges.map { result.text.substring(it.start, it.end) })
        assertEquals(listOf(ChatStyle.HEADING, ChatStyle.BOLD, ChatStyle.CODE, ChatStyle.CODE),
            result.ranges.map { it.style })
    }

    @Test fun excessiveFormattingFallsBackToPlainText() {
        val text = "**a** ".repeat(1025)
        assertEquals(ChatMarkdown(text, emptyList()), chatMarkdown(text))
    }

    @Test fun keepsMarkupAndLinksInert() {
        val text = "<b>text</b> [link](file:///example)\n**unfinished"
        assertEquals(ChatMarkdown(text, emptyList()), chatMarkdown(text))
    }
}
